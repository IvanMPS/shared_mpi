package relay

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	infraws "plc-bridge/server/infrastructure/ws"
)

const writeWait = 10 * time.Second

// Envelope is the relay wire format (matches relay/hub/hub.go).
type Envelope struct {
	AgentID      string          `json:"agent_id"`
	AgentName    string          `json:"agent_name,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
	Disconnected bool            `json:"disconnected,omitempty"`
}

// writeMsg is a queued outgoing WebSocket frame.
type writeMsg struct {
	mt   int
	data []byte
}

// BridgeClient connects server.exe outbound to relay.exe and
// acts as a transparent proxy between the relay and the Hub.
type BridgeClient struct {
	relayURL string
	hub      *infraws.Hub

	conn   *websocket.Conn
	connMu sync.Mutex

	// writeCh serialises ws.WriteMessage calls — gorilla allows only one concurrent writer.
	// Per-agent goroutines enqueue here; a single writePump drains per connection.
	writeCh chan writeMsg

	// sendChans maps agentID → send channel returned by hub.RegisterVirtual.
	sendChans   map[string]chan []byte
	sendChansMu sync.Mutex

	// onReconnect is called when the bridge reconnects and an agent was already registered.
	// Use it to restart USB tunnels whose sessions may have been disrupted.
	onReconnect func(agentID string)

	done chan struct{}
}

// SetOnReconnect registers a callback invoked (in a goroutine) for each agent
// when the bridge WS reconnects. Typically used to re-trigger VHCI attach.
func (b *BridgeClient) SetOnReconnect(fn func(agentID string)) {
	b.onReconnect = fn
}

func NewBridgeClient(relayURL string, hub *infraws.Hub) *BridgeClient {
	return &BridgeClient{
		relayURL:  relayURL,
		hub:       hub,
		sendChans: make(map[string]chan []byte),
		writeCh:   make(chan writeMsg, 4096),
		done:      make(chan struct{}),
	}
}

// Run connects to relay and reconnects on failure.
func (b *BridgeClient) Run() {
	attempt := 0
	for {
		select {
		case <-b.done:
			return
		default:
		}
		attempt++
		log.Printf("[bridge] attempt #%d  relay=%s", attempt, b.relayURL)
		if err := b.connect(); err != nil {
			log.Printf("[bridge] connection failed: %v", err)
			log.Printf("[bridge] retrying in 5s…  (check: relay running? port open? url correct?)")
			time.Sleep(5 * time.Second)
		}
	}
}

func (b *BridgeClient) Stop() { close(b.done) }

func (b *BridgeClient) connect() error {
	dialer := &websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		NetDialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			nc, err := (&net.Dialer{}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			if tc, ok := nc.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
			}
			return nc, nil
		},
	}

	ws, resp, err := dialer.Dial(b.relayURL, nil)
	if err != nil {
		if resp != nil {
			log.Printf("[bridge] relay returned HTTP %d (expected 101)", resp.StatusCode)
		}
		return err
	}
	b.connMu.Lock()
	b.conn = ws
	b.connMu.Unlock()
	log.Printf("[bridge] connected to relay  url=%s", b.relayURL)

	errCh := make(chan error, 2)
	stopWrite := make(chan struct{})
	go func() { errCh <- b.writePump(ws, stopWrite) }()
	go func() { errCh <- b.readPump(ws) }()
	err = <-errCh
	close(stopWrite)

	b.connMu.Lock()
	if b.conn == ws {
		b.conn = nil
	}
	b.connMu.Unlock()
	ws.Close()
	if secondErr := <-errCh; err == nil && secondErr != nil {
		err = secondErr
	}
	if dropped := b.drainWriteQueue(); dropped > 0 {
		log.Printf("[bridge] discarded %d stale queued frames after disconnect", dropped)
	}
	log.Printf("[bridge] session ended: %v", err)
	return nil
}

// writePump is the single goroutine that writes to ws; it exits with the connection.
func (b *BridgeClient) writePump(ws *websocket.Conn, stop <-chan struct{}) error {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case msg, ok := <-b.writeCh:
			if !ok {
				return nil
			}
			if err := ws.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
				return err
			}
			if err := ws.WriteMessage(msg.mt, msg.data); err != nil {
				return err
			}
		case <-ticker.C:
			b.connMu.Lock()
			cur := b.conn
			b.connMu.Unlock()
			if cur != ws {
				return nil
			}
			if err := ws.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
				return err
			}
			if err := ws.WriteMessage(websocket.PingMessage, nil); err != nil {
				return err
			}
		case <-b.done:
			return nil
		case <-stop:
			return nil
		}
	}
}

// readPump receives Envelopes from relay and dispatches them.
func (b *BridgeClient) readPump(ws *websocket.Conn) error {
	ws.SetReadDeadline(time.Now().Add(120 * time.Second))
	ws.SetPongHandler(func(string) error {
		ws.SetReadDeadline(time.Now().Add(120 * time.Second))
		return nil
	})

	for {
		mt, raw, err := ws.ReadMessage()
		if err != nil {
			return err
		}
		if mt == websocket.BinaryMessage {
			// Binary relay envelope: [agentID(36)][0x01][adapterID(36)][data...]
			if len(raw) < 73 || raw[36] != 0x01 {
				continue
			}
			agentID := string(raw[:36])
			adapterID := string(raw[37:73])
			data := make([]byte, len(raw)-73)
			copy(data, raw[73:])
			b.hub.TunnelIn <- infraws.TunnelMsg{AgentID: agentID, AdapterID: adapterID, Data: data}
			continue
		}
		var env Envelope
		if err := json.Unmarshal(raw, &env); err != nil || env.AgentID == "" {
			continue
		}

		if env.Disconnected {
			b.removeAgent(env.AgentID)
			continue
		}

		if len(env.Data) == 0 {
			continue
		}

		// Check if this is a REGISTER message → register virtual agent.
		if isRegister(env.Data) {
			b.ensureAgent(env.AgentID, env.AgentName)
		}

		b.hub.HandleFromVirtual(env.AgentID, env.Data)
	}
}

func (b *BridgeClient) ensureAgent(agentID, agentName string) {
	b.sendChansMu.Lock()
	defer b.sendChansMu.Unlock()
	if _, exists := b.sendChans[agentID]; exists {
		// Bridge reconnected — agent was already registered.
		// Trigger USB re-attach: the VHCI session state may be corrupted from the outage.
		if fn := b.onReconnect; fn != nil {
			go fn(agentID)
		}
		return
	}
	sendCh := b.hub.RegisterVirtual(agentID, agentName)
	b.sendChans[agentID] = sendCh

	// Queue outgoing messages into writeCh — writePump is the sole WS writer.
	go func() {
		for data := range sendCh {
			var msg writeMsg
			if len(data) > 0 && data[0] != '{' {
				// Binary TUNNEL_DATA: relay envelope = [agentID(36)][binary frame]
				env := make([]byte, 36+len(data))
				copy(env[:36], agentID)
				copy(env[36:], data)
				msg = writeMsg{mt: websocket.BinaryMessage, data: env}
			} else {
				env, _ := json.Marshal(Envelope{AgentID: agentID, Data: data})
				msg = writeMsg{mt: websocket.TextMessage, data: env}
			}
			select {
			case b.writeCh <- msg:
			case <-b.done:
				return
			}
		}
	}()
}

func (b *BridgeClient) removeAgent(agentID string) {
	b.sendChansMu.Lock()
	delete(b.sendChans, agentID)
	b.sendChansMu.Unlock()
	b.hub.UnregisterVirtual(agentID)
}

func isRegister(raw json.RawMessage) bool {
	var msg struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(raw, &msg) == nil && msg.Type == "REGISTER"
}

func (b *BridgeClient) drainWriteQueue() int {
	n := 0
	for {
		select {
		case <-b.writeCh:
			n++
		default:
			return n
		}
	}
}
