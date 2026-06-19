package plc

import (
	"log"
	"sync"
	"time"

	"plc-bridge/server/domain"
)

// Poller polls S7 Ethernet adapters and saves tag values to storage.
// One worker goroutine per adapter; workers reconnect automatically on TCP errors.
type Poller struct {
	adapterRepo  domain.AdapterRepository
	tagRepo      domain.TagRepository
	tagValueRepo domain.TagValueRepository

	mu      sync.Mutex
	workers map[string]*worker
}

// New creates a Poller. Call Start() to launch workers for existing adapters.
func New(
	adapterRepo domain.AdapterRepository,
	tagRepo domain.TagRepository,
	tagValueRepo domain.TagValueRepository,
) *Poller {
	return &Poller{
		adapterRepo:  adapterRepo,
		tagRepo:      tagRepo,
		tagValueRepo: tagValueRepo,
		workers:      make(map[string]*worker),
	}
}

// Start loads all S7-ethernet adapters and launches a polling worker for each.
func (p *Poller) Start() {
	adapters, err := p.adapterRepo.FindAll()
	if err != nil {
		log.Printf("[plc/poller] load adapters: %v", err)
		return
	}
	count := 0
	for _, a := range adapters {
		if isEthernetS7(a) {
			p.startWorker(a)
			count++
		}
	}
	log.Printf("[plc/poller] started %d S7-ethernet worker(s)", count)
}

// RefreshAdapter stops the existing worker for adapterID (if any) and starts
// a new one. Call this after creating, updating or deleting an adapter or its tags.
func (p *Poller) RefreshAdapter(adapterID string) {
	p.mu.Lock()
	if w, ok := p.workers[adapterID]; ok {
		w.stop()
		delete(p.workers, adapterID)
	}
	p.mu.Unlock()

	a, err := p.adapterRepo.FindByID(adapterID)
	if err != nil || a == nil {
		return
	}
	if isEthernetS7(a) {
		p.startWorker(a)
	}
}

// Stop shuts down all workers.
func (p *Poller) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, w := range p.workers {
		w.stop()
	}
	p.workers = make(map[string]*worker)
}

func (p *Poller) startWorker(a *domain.Adapter) {
	tags, err := p.tagRepo.FindByAdapterID(a.ID)
	if err != nil {
		log.Printf("[plc/poller] load tags adapter=%s: %v", a.ID[:8], err)
		return
	}
	if len(tags) == 0 {
		log.Printf("[plc/poller] adapter=%s ip=%s no tags configured, skipping", a.ID[:8], a.PlcIP)
		return
	}
	w := newWorker(a, tags, p.tagValueRepo)
	p.mu.Lock()
	p.workers[a.ID] = w
	p.mu.Unlock()
	go w.run()
	log.Printf("[plc/poller] worker started adapter=%s ip=%s tags=%d", a.ID[:8], a.PlcIP, len(tags))
}

func isEthernetS7(a *domain.Adapter) bool {
	return a.Type == domain.SiemensS7 && a.ConnectionType == "ethernet"
}

// ─── worker ──────────────────────────────────────────────────────────────────

type worker struct {
	adapter      *domain.Adapter
	tags         []*domain.Tag
	tagValueRepo domain.TagValueRepository
	done         chan struct{}
	once         sync.Once
}

func newWorker(a *domain.Adapter, tags []*domain.Tag, tvr domain.TagValueRepository) *worker {
	return &worker{
		adapter:      a,
		tags:         tags,
		tagValueRepo: tvr,
		done:         make(chan struct{}),
	}
}

func (w *worker) stop() {
	w.once.Do(func() { close(w.done) })
}

type tagState struct {
	tag      *domain.Tag
	interval time.Duration
	nextPoll time.Time
}

func (w *worker) run() {
	a := w.adapter
	short := a.ID
	if len(short) > 8 {
		short = short[:8]
	}

	ip := a.PlcIP
	// S7-300/400: rack=0, slot=2. S7-1200/1500: rack=0, slot=1.
	conn := newS7Conn(ip, 0, 2)
	defer conn.close()

	// Build per-tag poll schedule.
	states := make([]tagState, len(w.tags))
	now := time.Now()
	for i, t := range w.tags {
		iv := time.Duration(t.PollInterval) * time.Millisecond
		if iv <= 0 {
			iv = 1000 * time.Millisecond
		}
		states[i] = tagState{tag: t, interval: iv, nextPoll: now}
	}

	var connected bool
	retryDelay := 5 * time.Second

	for {
		// Non-blocking done check.
		select {
		case <-w.done:
			return
		default:
		}

		if !connected {
			if err := conn.connect(); err != nil {
				log.Printf("[plc/worker] adapter=%s connect %s: %v — retry in %s", short, ip, err, retryDelay)
				select {
				case <-time.After(retryDelay):
				case <-w.done:
					return
				}
				if retryDelay < 60*time.Second {
					retryDelay *= 2
				}
				continue
			}
			connected = true
			retryDelay = 5 * time.Second
			log.Printf("[plc/worker] adapter=%s connected to %s", short, ip)
		}

		// Sleep until the next tag needs polling.
		now = time.Now()
		minWait := 1 * time.Second
		for i := range states {
			if wait := states[i].nextPoll.Sub(now); wait < minWait {
				minWait = wait
			}
		}
		if minWait > 0 {
			select {
			case <-time.After(minWait):
			case <-w.done:
				return
			}
		}

		now = time.Now()
		for i := range states {
			if now.Before(states[i].nextPoll) {
				continue
			}
			states[i].nextPoll = now.Add(states[i].interval)

			val, err := conn.readTag(states[i].tag)
			tv := &domain.TagValue{
				TagID:     states[i].tag.ID,
				Value:     val,
				Timestamp: now,
			}
			if err != nil {
				tv.Error = err.Error()
				log.Printf("[plc/worker] adapter=%s tag=%q: %v", short, states[i].tag.Name, err)
				conn.close()
				connected = false
			}
			if saveErr := w.tagValueRepo.Save(tv); saveErr != nil {
				log.Printf("[plc/worker] adapter=%s save tag=%q: %v", short, states[i].tag.Name, saveErr)
			}
		}
	}
}
