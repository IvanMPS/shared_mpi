package tunnel

import (
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"plc-bridge/server/domain"
	serialinfra "plc-bridge/server/infrastructure/serial"
	usbinfra "plc-bridge/server/infrastructure/usb"
	infraws "plc-bridge/server/infrastructure/ws"
)

// Service manages active COM and USB tunnels.
type Service struct {
	repo              domain.TunnelRepository
	hub               *infraws.Hub
	monitors          map[string]*serialinfra.Monitor      // tunnelID → monitor
	usbListeners      map[string]*usbinfra.Listener        // tunnelID → usb listener
	usbAdapterIndex   map[string]*usbinfra.Listener        // adapterID → usb listener
	fromAgentChans    map[string]chan serialinfra.TunnelMsg // adapterID → chan
	mu                sync.Mutex
}

func NewService(repo domain.TunnelRepository, hub *infraws.Hub) *Service {
	svc := &Service{
		repo:            repo,
		hub:             hub,
		monitors:        make(map[string]*serialinfra.Monitor),
		usbListeners:    make(map[string]*usbinfra.Listener),
		usbAdapterIndex: make(map[string]*usbinfra.Listener),
		fromAgentChans:  make(map[string]chan serialinfra.TunnelMsg),
	}
	go svc.routeIncoming()
	return svc
}

// routeIncoming forwards data coming from agents to the correct serial monitor or USB listener.
// Uses a short timeout instead of default: to avoid silently dropping USB/IP packets,
// which would corrupt the protocol and cause session resets.
func (s *Service) routeIncoming() {
	for msg := range s.hub.TunnelIn {
		s.mu.Lock()
		ch, ok := s.fromAgentChans[msg.AdapterID]
		s.mu.Unlock()
		if !ok {
			continue
		}
		select {
		case ch <- serialinfra.TunnelMsg{AdapterID: msg.AdapterID, AgentID: msg.AgentID, Data: msg.Data}:
		case <-time.After(500 * time.Millisecond):
			var listener *usbinfra.Listener
			var staleTunnelID string
			s.mu.Lock()
			if l, ok := s.usbAdapterIndex[msg.AdapterID]; ok {
				listener = l
				delete(s.usbAdapterIndex, msg.AdapterID)
				delete(s.fromAgentChans, msg.AdapterID)
				for tid, candidate := range s.usbListeners {
					if candidate == l {
						staleTunnelID = tid
						delete(s.usbListeners, tid)
						break
					}
				}
			}
			s.mu.Unlock()
			if listener != nil {
				log.Printf("[tunnel] inbound queue full for USB adapter %s — closing corrupted session", shortID(msg.AdapterID))
				listener.Stop()
				if staleTunnelID != "" {
					_ = s.repo.UpdateStatus(staleTunnelID, domain.TunnelStopped)
				}
			} else {
				log.Printf("[tunnel] routeIncoming: channel full for adapter %s", shortID(msg.AdapterID))
			}
		}
	}
}

// Start creates and activates a COM tunnel.
func (s *Service) Start(adapterID, agentID, virtualPort, internalPort string, baudRate int) (*domain.Tunnel, error) {
	t := &domain.Tunnel{
		ID:           uuid.NewString(),
		AdapterID:    adapterID,
		VirtualPort:  virtualPort,
		InternalPort: internalPort,
		Status:       domain.TunnelActive,
		CreatedAt:    time.Now(),
	}

	fromAgentCh := make(chan serialinfra.TunnelMsg, 256)

	toAgentCh := make(chan serialinfra.TunnelMsg, 256)
	go func() {
		for msg := range toAgentCh {
			s.hub.TunnelOut <- infraws.TunnelMsg{
				AgentID:   agentID,
				AdapterID: msg.AdapterID,
				Data:      msg.Data,
			}
		}
	}()

	mon := serialinfra.NewMonitor(adapterID, agentID, internalPort, baudRate, toAgentCh, fromAgentCh)
	if err := mon.Start(); err != nil {
		return nil, fmt.Errorf("open internal COM port %s: %w", internalPort, err)
	}

	if err := s.repo.Save(t); err != nil {
		mon.Stop()
		return nil, err
	}

	s.mu.Lock()
	s.monitors[t.ID] = mon
	s.fromAgentChans[adapterID] = fromAgentCh
	s.mu.Unlock()

	return t, nil
}

// Stop deactivates a COM tunnel.
func (s *Service) Stop(tunnelID string) error {
	s.mu.Lock()
	mon, ok := s.monitors[tunnelID]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("tunnel %s not found", tunnelID)
	}
	mon.Stop()

	s.mu.Lock()
	delete(s.monitors, tunnelID)
	s.mu.Unlock()

	return s.repo.UpdateStatus(tunnelID, domain.TunnelStopped)
}

// StartUSB creates and activates a USB/IP tunnel.
// If another listener is already bound to the same port, it is stopped first.
func (s *Service) StartUSB(adapterID, agentID, localPort string) (*domain.Tunnel, error) {
	var oldTunnelIDs []string
	s.mu.Lock()
	for tid, existing := range s.usbListeners {
		if existing.Port() == localPort || existing == s.usbAdapterIndex[adapterID] {
			short := tid
			if len(short) > 8 {
				short = short[:8]
			}
			log.Printf("[usb] replacing old USB listener tunnel=%s port=%s adapter=%s", short, existing.Port(), shortID(adapterID))
			existing.Stop()
			delete(s.usbListeners, tid)
			oldTunnelIDs = append(oldTunnelIDs, tid)
		}
	}
	delete(s.usbAdapterIndex, adapterID)
	delete(s.fromAgentChans, adapterID)
	s.mu.Unlock()

	for _, tid := range oldTunnelIDs {
		_ = s.repo.UpdateStatus(tid, domain.TunnelStopped)
	}

	t := &domain.Tunnel{
		ID:           uuid.NewString(),
		AdapterID:    adapterID,
		VirtualPort:  "usb:" + localPort,
		InternalPort: "127.0.0.1:" + localPort,
		Status:       domain.TunnelActive,
		CreatedAt:    time.Now(),
	}

	fromAgentCh := make(chan serialinfra.TunnelMsg, 2048)
	listener := usbinfra.NewListener(adapterID, agentID, localPort, s.hub, fromAgentCh)
	if err := listener.Start(); err != nil {
		return nil, fmt.Errorf("start USB listener on port %s: %w", localPort, err)
	}

	if err := s.repo.Save(t); err != nil {
		listener.Stop()
		return nil, err
	}

	s.mu.Lock()
	s.usbListeners[t.ID] = listener
	s.usbAdapterIndex[adapterID] = listener
	s.fromAgentChans[adapterID] = fromAgentCh
	s.mu.Unlock()

	return t, nil
}

// SetOnUSBSessionEnd registers a callback on the listener for adapterID.
// It is called (in a goroutine) each time a VHCI session ends — use it for auto re-attach.
func (s *Service) SetOnUSBSessionEnd(adapterID string, fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.usbAdapterIndex[adapterID]; ok {
		l.SetOnSessionEnd(fn)
	}
}

// USBStatus returns live diagnostics for the USB tunnel of the given adapter.
// Returns nil if no USB tunnel is active for that adapter.
func (s *Service) USBStatus(adapterID string) *usbinfra.Stats {
	s.mu.Lock()
	l, ok := s.usbAdapterIndex[adapterID]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	st := l.Stats()
	return &st
}

// StopUSB deactivates a USB/IP tunnel.
func (s *Service) StopUSB(tunnelID string) error {
	s.mu.Lock()
	listener, ok := s.usbListeners[tunnelID]
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("USB tunnel %s not found", tunnelID)
	}
	listener.Stop()

	s.mu.Lock()
	delete(s.usbListeners, tunnelID)
	if s.usbAdapterIndex[listener.AdapterID()] == listener {
		delete(s.usbAdapterIndex, listener.AdapterID())
		delete(s.fromAgentChans, listener.AdapterID())
	}
	s.mu.Unlock()

	return s.repo.UpdateStatus(tunnelID, domain.TunnelStopped)
}

func shortID(s string) string {
	if len(s) <= 8 {
		return s
	}
	return s[:8]
}
