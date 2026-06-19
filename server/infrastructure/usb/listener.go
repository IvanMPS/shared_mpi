package usb

import (
	"log"
	"net"
	"sync"
	"sync/atomic"
	"time"

	serialinfra "plc-bridge/server/infrastructure/serial"
	infraws "plc-bridge/server/infrastructure/ws"
)

// Stats holds live diagnostics for a USB tunnel session.
type Stats struct {
	Connected   bool
	ConnectedAt time.Time
	LastActive  time.Time
	BytesIn     int64 // vhci → agent (upstream)
	BytesOut    int64 // agent → vhci (downstream)
}

// Listener accepts TCP connections from the local usbip_vhci driver and
// relays data to/from the remote USB/IP stub via the WebSocket hub.
type Listener struct {
	adapterID    string
	agentID      string
	localPort    string // e.g. "3240"
	hub          *infraws.Hub
	fromAgent    chan serialinfra.TunnelMsg // filled by TunnelService.routeIncoming
	ln           net.Listener
	done         chan struct{}
	stopOnce     sync.Once
	onSessionEnd func() // called after each VHCI session ends, used for auto re-attach

	// live stats — written atomically where possible, guarded by mu otherwise
	mu          sync.RWMutex
	connected   bool
	connectedAt time.Time
	lastActive  time.Time
	bytesIn     atomic.Int64
	bytesOut    atomic.Int64
}

// SetOnSessionEnd registers a callback invoked (in a goroutine) after each VHCI
// session ends. Use it to trigger usbip re-attach.
func (l *Listener) SetOnSessionEnd(fn func()) { l.onSessionEnd = fn }

// NewListener creates a Listener. fromAgent is the channel that TunnelService
// routes inbound agent data into for this adapter.
func NewListener(adapterID, agentID, localPort string, hub *infraws.Hub, fromAgent chan serialinfra.TunnelMsg) *Listener {
	return &Listener{
		adapterID: adapterID,
		agentID:   agentID,
		localPort: localPort,
		hub:       hub,
		fromAgent: fromAgent,
		done:      make(chan struct{}),
	}
}

// Start opens the TCP listener and begins accepting connections.
func (l *Listener) Start() error {
	ln, err := net.Listen("tcp", "127.0.0.1:"+l.localPort)
	if err != nil {
		return err
	}
	l.ln = ln
	short := l.adapterID
	if len(short) > 8 {
		short = short[:8]
	}
	log.Printf("[usb] listening on 127.0.0.1:%s  adapter=%s", l.localPort, short)
	go l.acceptLoop()
	return nil
}

// Port returns the local TCP port this listener is bound to.
func (l *Listener) Port() string { return l.localPort }

// AdapterID returns the adapter this listener serves.
func (l *Listener) AdapterID() string { return l.adapterID }

// Stats returns a snapshot of the current tunnel diagnostics.
func (l *Listener) Stats() Stats {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return Stats{
		Connected:   l.connected,
		ConnectedAt: l.connectedAt,
		LastActive:  l.lastActive,
		BytesIn:     l.bytesIn.Load(),
		BytesOut:    l.bytesOut.Load(),
	}
}

func (l *Listener) setConnected(v bool) {
	l.mu.Lock()
	l.connected = v
	if v {
		l.connectedAt = time.Now()
	}
	l.mu.Unlock()
}

func (l *Listener) touch() {
	l.mu.Lock()
	l.lastActive = time.Now()
	l.mu.Unlock()
}

// Stop shuts down the listener and any active session.
func (l *Listener) Stop() {
	l.stopOnce.Do(func() {
		close(l.done)
		if l.ln != nil {
			l.ln.Close()
		}
	})
}

func (l *Listener) acceptLoop() {
	short := l.adapterID
	if len(short) > 8 {
		short = short[:8]
	}
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			select {
			case <-l.done:
				return
			default:
				log.Printf("[usb] accept error adapter=%s: %v", short, err)
				return
			}
		}
		if tc, ok := conn.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		log.Printf("[usb] vhci connected from %s  adapter=%s", conn.RemoteAddr(), short)
		l.setConnected(true)
		log.Printf("[usb] → signalling agent to dial stub  adapter=%s", short)
		l.hub.SendUSBConnect(l.agentID, l.adapterID)
		go l.handleSession(conn)
	}
}

func (l *Listener) handleSession(conn net.Conn) {
	short := l.adapterID
	if len(short) > 8 {
		short = short[:8]
	}
	readDone := make(chan struct{})

	// TCP (vhci) → hub.TunnelOut (to agent)
	go func() {
		defer close(readDone)
		buf := make([]byte, 32768)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			if n > 0 {
				l.bytesIn.Add(int64(n))
				l.touch()
				data := make([]byte, n)
				copy(data, buf[:n])
				select {
				case l.hub.TunnelOut <- infraws.TunnelMsg{
					AgentID:   l.agentID,
					AdapterID: l.adapterID,
					Data:      data,
				}:
				case <-l.done:
					return
				}
			}
		}
	}()

	log.Printf("[usb] relay session started  adapter=%s  agent=%s", short, l.agentID[:8])
	defer func() {
		conn.Close()
		l.setConnected(false)
		st := l.Stats()
		log.Printf("[usb] session ended  adapter=%s  bytes_in=%d  bytes_out=%d  duration=%s",
			short, st.BytesIn, st.BytesOut, time.Since(st.ConnectedAt).Round(time.Second))
		l.hub.SendUSBDisconnect(l.agentID, l.adapterID)
		// Trigger auto re-attach unless the listener was explicitly stopped.
		if fn := l.onSessionEnd; fn != nil {
			select {
			case <-l.done:
				// Listener stopped intentionally — skip re-attach.
			default:
				go fn()
			}
		}
	}()

	// fromAgent → TCP (vhci)
	for {
		select {
		case msg, ok := <-l.fromAgent:
			if !ok {
				conn.Close()
				<-readDone
				return
			}
			l.bytesOut.Add(int64(len(msg.Data)))
			l.touch()
			if _, err := conn.Write(msg.Data); err != nil {
				<-readDone
				return
			}
		case <-readDone:
			return
		case <-l.done:
			conn.Close()
			<-readDone
			return
		}
	}
}
