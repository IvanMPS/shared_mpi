package hub

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	sendWait  = 5 * time.Second
	writeWait = 10 * time.Second
)

// Envelope is the message format between relay and bridge (server.exe).
// relay→bridge: wraps any message coming from an agent.
// bridge→relay: targets a specific agent by AgentID.
type Envelope struct {
	AgentID      string          `json:"agent_id"`
	AgentName    string          `json:"agent_name,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
	Disconnected bool            `json:"disconnected,omitempty"`
}

type agentEntry struct {
	conn        *conn
	name        string
	registerRaw []byte // original REGISTER frame, replayed verbatim to bridge on reconnect
}

// Hub routes WebSocket messages between one bridge (server.exe) and N agents.
type Hub struct {
	bridge   *conn
	bridgeMu sync.RWMutex

	agents   map[string]*agentEntry
	agentsMu sync.RWMutex

	tobridge chan []byte // serialised Envelope bytes
}

type conn struct {
	ws         *websocket.Conn
	send       chan []byte
	done       chan struct{}
	closeOnce  sync.Once
	sendOnce   sync.Once
	sendMu     sync.Mutex
	sendClosed bool
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func New() *Hub {
	return &Hub{
		agents:   make(map[string]*agentEntry),
		tobridge: make(chan []byte, 2048),
	}
}

// Run forwards agent→bridge messages.
func (h *Hub) Run() {
	for raw := range h.tobridge {
		h.bridgeMu.RLock()
		b := h.bridge
		h.bridgeMu.RUnlock()
		if b != nil {
			if !b.enqueue(raw, sendWait) {
				log.Printf("relay: bridge queue timeout — closing bridge")
				b.close()
			}
		}
	}
}

// ServeAgent handles WebSocket connections from agent.exe.
// Agent connects exactly like it did to server.exe — no changes needed on agent side.
func (h *Hub) ServeAgent(w http.ResponseWriter, r *http.Request) {
	remoteAddr := r.RemoteAddr
	log.Printf("relay: agent WS handshake from %s", remoteAddr)

	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("relay: agent upgrade FAILED from %s: %v", remoteAddr, err)
		return
	}

	c := newConn(ws, 1024)

	// First frame must be REGISTER so we learn the agent_id.
	ws.SetReadDeadline(time.Now().Add(15 * time.Second))
	_, raw, err := ws.ReadMessage()
	if err != nil {
		log.Printf("relay: agent %s did not send REGISTER within 15s: %v", remoteAddr, err)
		ws.Close()
		return
	}
	ws.SetReadDeadline(time.Time{})

	agentID, agentName, ok := extractRegister(raw)
	if !ok {
		log.Printf("relay: agent %s first message was not REGISTER (got: %.120s)", remoteAddr, string(raw))
		ws.Close()
		return
	}

	h.agentsMu.Lock()
	h.agents[agentID] = &agentEntry{conn: c, name: agentName, registerRaw: raw}
	h.agentsMu.Unlock()
	log.Printf("relay: agent REGISTERED  id=%.8s…  name=%s  addr=%s", agentID, agentName, remoteAddr)

	// Tell bridge about the new agent (forward the REGISTER frame).
	h.forwardToBridge(agentID, agentName, raw)

	go c.writePump()

	defer func() {
		h.agentsMu.Lock()
		delete(h.agents, agentID)
		h.agentsMu.Unlock()
		c.close()
		c.closeSend()
		log.Printf("relay: agent disconnected  id=%s", agentID)

		// Notify bridge.
		disc, _ := json.Marshal(Envelope{AgentID: agentID, Disconnected: true})
		h.bridgeMu.RLock()
		b := h.bridge
		h.bridgeMu.RUnlock()
		if b != nil {
			if !b.enqueue(disc, sendWait) {
				b.close()
			}
		}
	}()

	setReadDeadline(ws)
	ws.SetPongHandler(func(string) error { setReadDeadline(ws); return nil })

	for {
		mt, frame, err := ws.ReadMessage()
		if err != nil {
			return
		}
		if mt == websocket.BinaryMessage {
			h.forwardBinaryToBridge(agentID, frame)
		} else {
			h.forwardToBridge(agentID, agentName, frame)
		}
	}
}

// ServeBridge handles the WebSocket connection from server.exe.
// server.exe connects outbound; relay forwards agent messages to it
// and routes its replies back to the correct agent.
func (h *Hub) ServeBridge(w http.ResponseWriter, r *http.Request) {
	remoteAddr := r.RemoteAddr
	log.Printf("relay: bridge WS handshake from %s", remoteAddr)

	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("relay: bridge upgrade FAILED from %s: %v", remoteAddr, err)
		return
	}

	c := newConn(ws, 2048)

	h.bridgeMu.Lock()
	h.bridge = c
	h.bridgeMu.Unlock()

	h.agentsMu.RLock()
	agentCount := len(h.agents)
	h.agentsMu.RUnlock()
	log.Printf("relay: bridge CONNECTED  addr=%s  (sending %d existing agents)", remoteAddr, agentCount)

	// Send currently-connected agents to the bridge as synthetic REGISTER envelopes.
	h.sendExistingAgentsToBridge(c)

	go c.writePump()

	defer func() {
		h.bridgeMu.Lock()
		if h.bridge == c {
			h.bridge = nil
		}
		h.bridgeMu.Unlock()
		c.close()
		c.closeSend()
		log.Printf("relay: bridge DISCONNECTED  addr=%s", remoteAddr)
	}()

	setReadDeadline(ws)
	ws.SetPongHandler(func(string) error { setReadDeadline(ws); return nil })

	for {
		mt, raw, err := ws.ReadMessage()
		if err != nil {
			return
		}
		if mt == websocket.BinaryMessage {
			// Binary relay envelope: [agentID(36)][binary frame]
			if len(raw) < 36 {
				continue
			}
			agentID := string(raw[:36])
			frame := raw[36:]
			h.agentsMu.RLock()
			entry, ok := h.agents[agentID]
			h.agentsMu.RUnlock()
			if ok {
				if !entry.conn.enqueue(frame, sendWait) {
					log.Printf("relay: agent queue timeout id=%.8s — closing agent", agentID)
					entry.conn.close()
				}
			}
			continue
		}
		var env Envelope
		if err := json.Unmarshal(raw, &env); err != nil || env.AgentID == "" {
			continue
		}
		if len(env.Data) == 0 {
			continue
		}
		h.agentsMu.RLock()
		entry, ok := h.agents[env.AgentID]
		h.agentsMu.RUnlock()
		if ok {
			if !entry.conn.enqueue([]byte(env.Data), sendWait) {
				log.Printf("relay: agent queue timeout id=%.8s — closing agent", env.AgentID)
				entry.conn.close()
			}
		}
	}
}

func (h *Hub) forwardToBridge(agentID, agentName string, data []byte) {
	env, _ := json.Marshal(Envelope{AgentID: agentID, AgentName: agentName, Data: data})
	select {
	case h.tobridge <- env:
	case <-time.After(sendWait):
		h.closeAgent(agentID)
	}
}

// forwardBinaryToBridge wraps a binary TUNNEL_DATA frame with a 36-byte agentID prefix
// and queues it for the bridge. The bridge identifies it as binary because the first byte
// is a hex digit, never '{' (which all JSON envelopes start with).
func (h *Hub) forwardBinaryToBridge(agentID string, frame []byte) {
	msg := make([]byte, 36+len(frame))
	copy(msg[:36], agentID)
	copy(msg[36:], frame)
	select {
	case h.tobridge <- msg:
	case <-time.After(sendWait):
		h.closeAgent(agentID)
	}
}

func (h *Hub) sendExistingAgentsToBridge(b *conn) {
	h.agentsMu.RLock()
	defer h.agentsMu.RUnlock()
	for agentID, entry := range h.agents {
		// Replay the original REGISTER frame so ALL fields (including usb_bus_id) reach the bridge.
		env, _ := json.Marshal(Envelope{AgentID: agentID, AgentName: entry.name, Data: entry.registerRaw})
		if !b.enqueue(env, sendWait) {
			b.close()
			return
		}
	}
}

func (c *conn) writePump() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case data, ok := <-c.send:
			if !ok {
				_ = c.write(websocket.CloseMessage, nil)
				return
			}
			// JSON frames always start with '{'; anything else is binary tunnel data.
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

func newConn(ws *websocket.Conn, queue int) *conn {
	return &conn{
		ws:   ws,
		send: make(chan []byte, queue),
		done: make(chan struct{}),
	}
}

func (c *conn) enqueue(data []byte, timeout time.Duration) bool {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	if c.sendClosed {
		return false
	}
	// Быстрый путь: канал свободен — не создаём таймер.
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

func (c *conn) write(mt int, data []byte) error {
	if err := c.ws.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
		return err
	}
	return c.ws.WriteMessage(mt, data)
}

func (c *conn) close() {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.ws.Close()
	})
}

func (c *conn) closeSend() {
	c.sendOnce.Do(func() {
		c.sendMu.Lock()
		defer c.sendMu.Unlock()
		c.sendClosed = true
		close(c.send)
	})
}

func (h *Hub) closeAgent(agentID string) {
	h.agentsMu.RLock()
	entry, ok := h.agents[agentID]
	h.agentsMu.RUnlock()
	if ok {
		log.Printf("relay: queue timeout id=%.8s — closing agent", agentID)
		entry.conn.close()
	}
}

func setReadDeadline(ws *websocket.Conn) {
	ws.SetReadDeadline(time.Now().Add(120 * time.Second))
}

type registerPayload struct {
	AgentID string `json:"agent_id"`
	Name    string `json:"name"`
}

func extractRegister(raw []byte) (agentID, name string, ok bool) {
	var msg struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil || msg.Type != "REGISTER" {
		return
	}
	var p registerPayload
	if err := json.Unmarshal(msg.Payload, &p); err != nil || p.AgentID == "" {
		return
	}
	return p.AgentID, p.Name, true
}
