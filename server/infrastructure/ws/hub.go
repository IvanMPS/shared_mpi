package ws

import (
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"plc-bridge/server/domain"
)

const (
	sendWait  = 5 * time.Second
	writeWait = 10 * time.Second
)

// TunnelMsg is a raw bytes packet received from / sent to an agent for a specific adapter.
type TunnelMsg struct {
	AgentID   string
	AdapterID string
	Data      []byte
}

// Hub manages all connected agent WebSocket connections.
type Hub struct {
	agents     map[string]*AgentConn
	mu         sync.RWMutex
	Register   chan *AgentConn
	Unregister chan *AgentConn
	// TunnelIn receives data coming FROM agent (agent read from real COM).
	TunnelIn chan TunnelMsg
	// TunnelOut receives data TO be sent to agent (server read from virtual COM).
	TunnelOut chan TunnelMsg

	onRegister   func(agent *domain.Agent)
	onUnregister func(agentID string)
}

func NewHub(onRegister func(*domain.Agent), onUnregister func(string)) *Hub {
	return &Hub{
		agents:       make(map[string]*AgentConn),
		Register:     make(chan *AgentConn, 16),
		Unregister:   make(chan *AgentConn, 16),
		TunnelIn:     make(chan TunnelMsg, 1024),
		TunnelOut:    make(chan TunnelMsg, 1024),
		onRegister:   onRegister,
		onUnregister: onUnregister,
	}
}

func (h *Hub) Run() {
	for {
		select {
		case c := <-h.Register:
			h.mu.Lock()
			h.agents[c.agentID] = c
			h.mu.Unlock()
			if h.onRegister != nil {
				h.onRegister(&domain.Agent{
					ID:          c.agentID,
					Name:        c.name,
					Status:      domain.AgentConnected,
					ConnectedAt: time.Now(),
				})
			}
			log.Printf("agent registered: %s (%s)", c.agentID, c.name)

	case c := <-h.Unregister:
		h.mu.Lock()
		if cur, ok := h.agents[c.agentID]; ok && cur == c {
			delete(h.agents, c.agentID)
		}
		h.mu.Unlock()
		c.close()
		c.closeSend()
		if h.onUnregister != nil {
			h.onUnregister(c.agentID)
		}
			log.Printf("agent disconnected: %s", c.agentID)

		case msg := <-h.TunnelOut:
			h.mu.RLock()
			c, ok := h.agents[msg.AgentID]
			h.mu.RUnlock()
			if ok {
				// Binary TUNNEL_DATA frame: [0x01][adapterID(36)][data...]
				frame := make([]byte, 1+36+len(msg.Data))
				frame[0] = 0x01
				copy(frame[1:], msg.AdapterID)
				copy(frame[37:], msg.Data)
				if !c.enqueue(frame, sendWait) {
					log.Printf("[hub] send buffer full  agent=%s  adapter=%s — closing session", shortID(msg.AgentID), shortID(msg.AdapterID))
					c.close()
				}
			}
		}
	}
}

// SendAdapterConf pushes adapter configuration to agent.
func (h *Hub) SendAdapterConf(agentID string, conf AdapterConfPayload) {
	h.mu.RLock()
	c, ok := h.agents[agentID]
	h.mu.RUnlock()
	if !ok {
		return
	}
	payload, _ := json.Marshal(conf)
	raw, _ := json.Marshal(Message{
		Type:      MsgAdapterConf,
		AdapterID: conf.AdapterID,
		Payload:   payload,
	})
	if !c.enqueue(raw, sendWait) {
		log.Printf("[hub] adapter config queue timeout  agent=%s — closing session", shortID(agentID))
		c.close()
	}
}

// SendUSBConnect signals the agent to dial the USB/IP stub for this adapter.
func (h *Hub) SendUSBConnect(agentID, adapterID string) {
	h.mu.RLock()
	c, ok := h.agents[agentID]
	h.mu.RUnlock()
	if !ok {
		log.Printf("[hub] SendUSBConnect: agent %s not connected", agentID)
		return
	}
	raw, _ := json.Marshal(Message{
		Type:      MsgUsbConnect,
		AdapterID: adapterID,
	})
	if c.enqueue(raw, sendWait) {
		log.Printf("[hub] → USB_CONNECT sent  agent=%s  adapter=%s", agentID[:8], adapterID[:8])
	} else {
		log.Printf("[hub] USB_CONNECT queue timeout  agent=%s — closing session", shortID(agentID))
		c.close()
	}
}

// SendUSBDisconnect signals the agent to close the USB/IP stub connection for this adapter.
func (h *Hub) SendUSBDisconnect(agentID, adapterID string) {
	h.mu.RLock()
	c, ok := h.agents[agentID]
	h.mu.RUnlock()
	if !ok {
		return
	}
	raw, _ := json.Marshal(Message{
		Type:      MsgUsbDisconnect,
		AdapterID: adapterID,
	})
	if c.enqueue(raw, sendWait) {
		log.Printf("[hub] → USB_DISCONNECT sent  agent=%s  adapter=%s", agentID[:8], adapterID[:8])
	} else {
		log.Printf("[hub] USB_DISCONNECT queue timeout  agent=%s — closing session", shortID(agentID))
		c.close()
	}
}

// RegisterVirtual adds an agent that communicates through a relay instead of a direct
// WebSocket connection. Returns the send channel — caller reads from it and forwards
// bytes to the relay wrapped in an envelope.
func (h *Hub) RegisterVirtual(agentID, name string) chan []byte {
	send := make(chan []byte, 1024)
	h.mu.Lock()
	h.agents[agentID] = &AgentConn{agentID: agentID, name: name, send: send, hub: h, done: make(chan struct{})}
	h.mu.Unlock()
	if h.onRegister != nil {
		h.onRegister(&domain.Agent{
			ID:          agentID,
			Name:        name,
			Status:      domain.AgentConnected,
			ConnectedAt: time.Now(),
		})
	}
	log.Printf("agent registered (relay): %s (%s)", agentID, name)
	return send
}

// UnregisterVirtual removes a relay-connected agent.
func (h *Hub) UnregisterVirtual(agentID string) {
	h.mu.Lock()
	if c, ok := h.agents[agentID]; ok {
		c.closeSend()
		delete(h.agents, agentID)
	}
	h.mu.Unlock()
	if h.onUnregister != nil {
		h.onUnregister(agentID)
	}
	log.Printf("agent disconnected (relay): %s", agentID)
}

// HandleFromVirtual processes a raw ws.Message arriving from a relay-connected agent.
func (h *Hub) HandleFromVirtual(agentID string, raw []byte) {
	var msg Message
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	switch msg.Type {
	case MsgRegister:
		var p RegisterPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return
		}
		if p.UsbBusID != "" {
			h.mu.Lock()
			if c, ok := h.agents[agentID]; ok {
				c.usbBusID = p.UsbBusID
			}
			h.mu.Unlock()
			log.Printf("[hub] relay agent %s registered with usb_bus_id=%s", agentID[:8], p.UsbBusID)
		}

	case MsgTunnelData:
		var p TunnelDataPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return
		}
		h.TunnelIn <- TunnelMsg{AgentID: agentID, AdapterID: msg.AdapterID, Data: p.Data}

	case MsgPing:
		h.mu.RLock()
		c, ok := h.agents[agentID]
		h.mu.RUnlock()
		if ok {
			pong, _ := json.Marshal(Message{Type: MsgPong})
			if !c.enqueue(pong, sendWait) {
				c.close()
			}
		}
	}
}

// AgentBusID returns the USB bus-id reported by the agent on registration.
// Empty string if agent is not connected or did not report a bus-id.
func (h *Hub) AgentBusID(agentID string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if c, ok := h.agents[agentID]; ok {
		return c.usbBusID
	}
	return ""
}

// Agents returns snapshot of connected agent IDs → names.
func (h *Hub) Agents() map[string]string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[string]string, len(h.agents))
	for id, c := range h.agents {
		out[id] = c.name
	}
	return out
}

// AgentConn represents a single agent WebSocket connection.
type AgentConn struct {
	agentID  string
	name     string
	usbBusID string // bus-id of bound Siemens adapter (e.g. "2-1"), sent on REGISTER
	conn     *websocket.Conn
	send     chan []byte
	hub      *Hub
	done     chan struct{}
	closeOnce sync.Once
	sendOnce  sync.Once
	sendMu    sync.Mutex
	sendClosed bool
}

func NewAgentConn(conn *websocket.Conn, hub *Hub) *AgentConn {
	return &AgentConn{
		conn: conn,
		send: make(chan []byte, 1024),
		hub:  hub,
		done: make(chan struct{}),
	}
}

func (c *AgentConn) ReadPump() {
	defer func() {
		c.hub.Unregister <- c
		c.close()
	}()
	c.conn.SetReadDeadline(time.Now().Add(120 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(120 * time.Second))
		return nil
	})

	for {
		mt, raw, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		if mt == websocket.BinaryMessage {
			c.handleBinary(raw)
			continue
		}
		var msg Message
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		c.handle(msg)
	}
}

// handleBinary decodes a binary TUNNEL_DATA frame: [0x01][adapterID(36)][data...]
func (c *AgentConn) handleBinary(raw []byte) {
	if len(raw) < 37 || raw[0] != 0x01 {
		return
	}
	adapterID := string(raw[1:37])
	data := make([]byte, len(raw)-37)
	copy(data, raw[37:])
	c.hub.TunnelIn <- TunnelMsg{AgentID: c.agentID, AdapterID: adapterID, Data: data}
}

func (c *AgentConn) WritePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer func() {
		ticker.Stop()
		c.close()
	}()
	for {
		select {
		case data, ok := <-c.send:
			if !ok {
				_ = c.write(websocket.CloseMessage, []byte{})
				return
			}
			mt := websocket.TextMessage
			if len(data) > 0 && data[0] != '{' {
				mt = websocket.BinaryMessage
			}
			if err := c.write(mt, data); err != nil {
				return
			}
		case <-ticker.C:
			if err := c.write(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *AgentConn) enqueue(data []byte, timeout time.Duration) bool {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	if c.sendClosed {
		return false
	}
	if timeout <= 0 {
		select {
		case c.send <- data:
			return true
		case <-c.done:
			return false
		}
	}
	// Быстрый путь: канал свободен — не создаём таймер (экономим аллокацию в hot path).
	select {
	case c.send <- data:
		return true
	case <-c.done:
		return false
	default:
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case c.send <- data:
		return true
	case <-timer.C:
		return false
	case <-c.done:
		return false
	}
}

func (c *AgentConn) write(mt int, data []byte) error {
	if c.conn == nil {
		return nil
	}
	if err := c.conn.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
		return err
	}
	return c.conn.WriteMessage(mt, data)
}

func (c *AgentConn) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		if c.conn != nil {
			_ = c.conn.Close()
		}
	})
}

func (c *AgentConn) closeSend() {
	c.sendOnce.Do(func() {
		c.sendMu.Lock()
		defer c.sendMu.Unlock()
		c.sendClosed = true
		close(c.send)
	})
}

func (c *AgentConn) handle(msg Message) {
	switch msg.Type {
	case MsgRegister:
		var p RegisterPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return
		}
		c.agentID = p.AgentID
		c.name = p.Name
		c.usbBusID = p.UsbBusID
		if p.UsbBusID != "" {
			log.Printf("[hub] agent %s registered with usb_bus_id=%s", p.AgentID[:8], p.UsbBusID)
		}
		c.hub.Register <- c

	case MsgTunnelData:
		var p TunnelDataPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return
		}
		c.hub.TunnelIn <- TunnelMsg{
			AgentID:   c.agentID,
			AdapterID: msg.AdapterID,
			Data:      p.Data,
		}

	case MsgTagValues:
		var p TagValuesPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return
		}
		// handled by tag value store — see main wiring
		_ = p

	case MsgPing:
		pong, _ := json.Marshal(Message{Type: MsgPong})
		if !c.enqueue(pong, sendWait) {
			c.close()
		}
	}
}

func shortID(s string) string {
	if len(s) <= 8 {
		return s
	}
	return s[:8]
}
