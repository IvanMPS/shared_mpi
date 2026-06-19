package ws

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const writeWait = 10 * time.Second

// TunnelMsg carries raw COM bytes between agent and server.
type TunnelMsg struct {
	AdapterID string
	Data      []byte
}

// Connection manages the persistent WebSocket connection to the server.
type Connection struct {
	serverURL    string
	agentID      string
	agentName    string
	usbBusID     string // bound USB bus-id, sent to server on REGISTER
	conn         *websocket.Conn
	mu           sync.Mutex
	TunnelOut    chan TunnelMsg
	TunnelIn     chan TunnelMsg
	adapterConf  chan AdapterConfPayload
	usbConnect   chan string // emits adapterID when USB_CONNECT received
	usbDisconnect chan string // emits adapterID when USB_DISCONNECT received
	done         chan struct{}
	stopOnce     sync.Once
}

func NewConnection(serverURL, agentID, agentName string) *Connection {
	return &Connection{
		serverURL:     serverURL,
		agentID:       agentID,
		agentName:     agentName,
		TunnelOut:     make(chan TunnelMsg, 1024),
		TunnelIn:      make(chan TunnelMsg, 1024),
		adapterConf:   make(chan AdapterConfPayload, 16),
		usbConnect:    make(chan string, 8),
		usbDisconnect: make(chan string, 8),
		done:          make(chan struct{}),
	}
}

// AdapterConf returns the channel that emits new adapter configurations from server.
func (c *Connection) AdapterConf() <-chan AdapterConfPayload { return c.adapterConf }

// UsbConnect returns the channel that emits adapter IDs when the server signals a USB connect.
func (c *Connection) UsbConnect() <-chan string { return c.usbConnect }

// UsbDisconnect returns the channel that emits adapter IDs when the server signals a USB disconnect.
func (c *Connection) UsbDisconnect() <-chan string { return c.usbDisconnect }

// Run connects and reconnects indefinitely.
func (c *Connection) Run() {
	attempt := 0
	for {
		select {
		case <-c.done:
			return
		default:
		}
		attempt++
		log.Printf("[ws] attempt #%d  url=%s", attempt, c.serverURL)
		if err := c.connect(); err != nil {
			log.Printf("[ws] connection failed: %v", err)
			log.Printf("[ws] retrying in 5s...  (check: relay running? port open? url correct?)")
			time.Sleep(5 * time.Second)
		}
	}
}

func (c *Connection) Stop() {
	c.stopOnce.Do(func() { close(c.done) })
}

func (c *Connection) connect() error {
	dialer := &websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
		// TCP_NODELAY: отключаем алгоритм Nagle — USB/IP работает короткими пакетами,
		// задержка Nagle (200 мс) накапливается на каждом round-trip и даёт 1–2 с лага.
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

	log.Printf("[ws] dialing %s", c.serverURL)
	conn, resp, err := dialer.Dial(c.serverURL, nil)
	if err != nil {
		if resp != nil {
			log.Printf("[ws] server returned HTTP %d (expected 101 Switching Protocols)", resp.StatusCode)
		}
		return err
	}
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	log.Printf("[ws] connected  url=%s", c.serverURL)

	if err := c.register(); err != nil {
		conn.Close()
		log.Printf("[ws] REGISTER failed: %v", err)
		return err
	}
	log.Printf("[ws] registered as agent_id=%s  name=%s", c.agentID, c.agentName)

	errCh := make(chan error, 2)
	go func() { errCh <- c.readPump() }()
	go func() { errCh <- c.writePump() }()
	err = <-errCh
	conn.Close()
	c.mu.Lock()
	if c.conn == conn {
		c.conn = nil
	}
	c.mu.Unlock()
	log.Printf("[ws] session ended: %v", err)
	return nil
}

// SetUsbBusID stores the bound USB bus-id to include in the REGISTER message.
func (c *Connection) SetUsbBusID(busID string) { c.usbBusID = busID }

func (c *Connection) register() error {
	payload, _ := json.Marshal(RegisterPayload{
		AgentID:  c.agentID,
		Name:     c.agentName,
		UsbBusID: c.usbBusID,
	})
	if c.usbBusID != "" {
		log.Printf("[ws] registering with usb_bus_id=%s", c.usbBusID)
	}
	msg, _ := json.Marshal(Message{Type: MsgRegister, Payload: payload})
	return c.write(websocket.TextMessage, msg)
}

func (c *Connection) readPump() error {
	c.conn.SetReadDeadline(time.Now().Add(120 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(120 * time.Second))
		return nil
	})
	for {
		mt, raw, err := c.conn.ReadMessage()
		if err != nil {
			return err
		}
		if mt == websocket.BinaryMessage {
			c.handleBinary(raw)
			continue
		}
		var msg Message
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		c.handleMessage(msg)
	}
}

// handleBinary decodes a binary TUNNEL_DATA frame: [0x01][adapterID(36)][data...]
func (c *Connection) handleBinary(raw []byte) {
	if len(raw) < 37 || raw[0] != 0x01 {
		return
	}
	adapterID := string(raw[1:37])
	data := make([]byte, len(raw)-37)
	copy(data, raw[37:])
	select {
	case c.TunnelOut <- TunnelMsg{AdapterID: adapterID, Data: data}:
	case <-c.done:
	}
}

func (c *Connection) writePump() error {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return nil
		case tm := <-c.TunnelIn:
			// Binary TUNNEL_DATA frame: [0x01][adapterID(36)][data...]
			frame := make([]byte, 1+36+len(tm.Data))
			frame[0] = 0x01
			copy(frame[1:], tm.AdapterID)
			copy(frame[37:], tm.Data)
			if err := c.write(websocket.BinaryMessage, frame); err != nil {
				return err
			}
		case <-ticker.C:
			if err := c.write(websocket.PingMessage, nil); err != nil {
				return err
			}
		}
	}
}

func (c *Connection) write(mt int, data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return websocket.ErrCloseSent
	}
	if err := c.conn.SetWriteDeadline(time.Now().Add(writeWait)); err != nil {
		return err
	}
	return c.conn.WriteMessage(mt, data)
}

func (c *Connection) handleMessage(msg Message) {
	switch msg.Type {
	case MsgTunnelData:
		var p TunnelDataPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return
		}
		select {
		case c.TunnelOut <- TunnelMsg{AdapterID: msg.AdapterID, Data: p.Data}:
		case <-c.done:
		}

	case MsgAdapterConf:
		var p AdapterConfPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return
		}
		select {
		case c.adapterConf <- p:
		default:
		}

	case MsgUsbConnect:
		select {
		case c.usbConnect <- msg.AdapterID:
		default:
		}

	case MsgUsbDisconnect:
		select {
		case c.usbDisconnect <- msg.AdapterID:
		default:
		}

	case MsgPing:
		pong, _ := json.Marshal(Message{Type: MsgPong})
		_ = c.write(websocket.TextMessage, pong)
	}
}
