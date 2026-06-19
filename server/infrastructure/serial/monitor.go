package serial

import (
	"log"
	"sync"
	"time"

	goserial "go.bug.st/serial"
)

// TunnelMsg carries raw bytes between serial port and WebSocket hub.
type TunnelMsg struct {
	AdapterID string
	AgentID   string
	Data      []byte
}

// Monitor opens a virtual COM port (internal half of com0com pair)
// and bridges data to/from a WebSocket hub.
type Monitor struct {
	adapterID    string
	agentID      string
	portName     string
	baudRate     int
	port         goserial.Port
	toAgent      chan<- TunnelMsg
	fromAgent    <-chan TunnelMsg
	done         chan struct{}
	once         sync.Once
}

func NewMonitor(
	adapterID, agentID, portName string,
	baudRate int,
	toAgent chan<- TunnelMsg,
	fromAgent <-chan TunnelMsg,
) *Monitor {
	return &Monitor{
		adapterID: adapterID,
		agentID:   agentID,
		portName:  portName,
		baudRate:  baudRate,
		toAgent:   toAgent,
		fromAgent: fromAgent,
		done:      make(chan struct{}),
	}
}

func (m *Monitor) Start() error {
	mode := &goserial.Mode{
		BaudRate: m.baudRate,
		DataBits: 8,
		Parity:   goserial.NoParity,
		StopBits: goserial.OneStopBit,
	}
	port, err := goserial.Open(m.portName, mode)
	if err != nil {
		return err
	}
	m.port = port
	go m.readLoop()
	go m.writeLoop()
	return nil
}

func (m *Monitor) Stop() {
	m.once.Do(func() {
		close(m.done)
		if m.port != nil {
			m.port.Close()
		}
	})
}

func (m *Monitor) readLoop() {
	buf := make([]byte, 4096)
	for {
		select {
		case <-m.done:
			return
		default:
		}
		m.port.SetReadTimeout(100 * time.Millisecond)
		n, err := m.port.Read(buf)
		if err != nil {
			log.Printf("serial monitor read (%s): %v", m.portName, err)
			time.Sleep(200 * time.Millisecond)
			continue
		}
		if n == 0 {
			continue
		}
		data := make([]byte, n)
		copy(data, buf[:n])
		select {
		case m.toAgent <- TunnelMsg{AdapterID: m.adapterID, AgentID: m.agentID, Data: data}:
		case <-m.done:
			return
		}
	}
}

func (m *Monitor) writeLoop() {
	for {
		select {
		case <-m.done:
			return
		case msg := <-m.fromAgent:
			if _, err := m.port.Write(msg.Data); err != nil {
				log.Printf("serial monitor write (%s): %v", m.portName, err)
			}
		}
	}
}
