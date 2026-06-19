package usbip

import (
	"log"
	"net"
	"sync"
	"time"

	"plc-bridge/client/infrastructure/ws"
)

// Connector dials the local usbip_stub TCP port and relays data to/from
// the server via the WebSocket connection.
type Connector struct {
	adapterID string
	stubPort  string // e.g. "3240"
	wsConn    *ws.Connection
	fromConn  chan ws.TunnelMsg // data from server to write to stub
	done      chan struct{}
	stopOnce  sync.Once
	onDone    func() // called when Start() exits (stub disconnected or Stop() called)
}

// SetOnDone registers a callback invoked when Start() exits for any reason.
// Use it to remove the connector from the active map and reset usbipd state.
func (c *Connector) SetOnDone(fn func()) { c.onDone = fn }

// NewConnector creates a Connector for the given adapter.
func NewConnector(adapterID, stubPort string, wsConn *ws.Connection) *Connector {
	return &Connector{
		adapterID: adapterID,
		stubPort:  stubPort,
		wsConn:    wsConn,
		fromConn:  make(chan ws.TunnelMsg, 8192),
		done:      make(chan struct{}),
	}
}

// FromConn returns the channel that receives data from the server for this adapter.
func (c *Connector) FromConn() chan ws.TunnelMsg { return c.fromConn }

// Start dials the usbip stub and relays data until Stop() or stub disconnects.
// Calls onDone (if set) when it returns, regardless of reason.
// Should be called in a goroutine.
func (c *Connector) Start() {
	defer func() {
		if fn := c.onDone; fn != nil {
			fn()
		}
	}()
	short := c.adapterID
	if len(short) > 8 {
		short = short[:8]
	}
	addr := "localhost:" + c.stubPort
	log.Printf("[usbip] dialing stub at %s  adapter=%s", addr, short)

	var stubConn net.Conn
	for {
		var err error
		stubConn, err = net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			log.Printf("[usbip] stub not ready: %v -- retry in 2s", err)
			select {
			case <-c.done:
				return
			case <-time.After(2 * time.Second):
				continue
			}
		}
		break
	}
	if tc, ok := stubConn.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
	}
	defer stubConn.Close()
	log.Printf("[usbip] connected to stub  adapter=%s", short)

	readDone := make(chan struct{})

	// stub → wsConn.TunnelIn
	go func() {
		defer close(readDone)
		buf := make([]byte, 32768)
		var totalRead int64
		for {
			n, err := stubConn.Read(buf)
			if err != nil {
				if totalRead == 0 {
					log.Printf("[usbip] stub closed before any data  adapter=%s err=%v", short, err)
				}
				return
			}
			if n > 0 {
				// Логируем первый ответ usbipd — содержит статус OP_REP_IMPORT (байты 4-7).
				if totalRead == 0 {
					hdr := n
					if hdr > 8 {
						hdr = 8
					}
					log.Printf("[usbip] first stub response: %d bytes  header=%x  adapter=%s", n, buf[:hdr], short)
				}
				totalRead += int64(n)
				data := make([]byte, n)
				copy(data, buf[:n])
				select {
				case c.wsConn.TunnelIn <- ws.TunnelMsg{AdapterID: c.adapterID, Data: data}:
				case <-c.done:
					return
				}
			}
		}
	}()

	// fromConn → stub
	for {
		select {
		case msg, ok := <-c.fromConn:
			if !ok {
				stubConn.Close()
				<-readDone
				return
			}
			if _, err := stubConn.Write(msg.Data); err != nil {
				<-readDone
				return
			}
		case <-readDone:
			return
		case <-c.done:
			stubConn.Close()
			<-readDone
			return
		}
	}
}

// Stop signals the connector to close its stub connection and stop.
func (c *Connector) Stop() {
	c.stopOnce.Do(func() { close(c.done) })
}
