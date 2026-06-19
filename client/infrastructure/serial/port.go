package serial

import (
	"sync"
	"time"

	goserial "go.bug.st/serial"
	"plc-bridge/client/domain"
)

type Port struct {
	port goserial.Port
	mu   sync.Mutex
}

func Open(portName string, baudRate, dataBits int, parity string, stopBits float32) (*Port, error) {
	mode := &goserial.Mode{
		BaudRate: baudRate,
		DataBits: dataBits,
		Parity:   parseParity(parity),
		StopBits: parseStopBits(stopBits),
	}
	p, err := goserial.Open(portName, mode)
	if err != nil {
		return nil, err
	}
	p.SetReadTimeout(50 * time.Millisecond)
	return &Port{port: p}, nil
}

func (p *Port) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.port.Write(data)
}

func (p *Port) Read(buf []byte) (int, error) {
	return p.port.Read(buf)
}

func (p *Port) Close() error {
	return p.port.Close()
}

var _ domain.SerialPort = (*Port)(nil)

func parseParity(s string) goserial.Parity {
	switch s {
	case "E":
		return goserial.EvenParity
	case "O":
		return goserial.OddParity
	default:
		return goserial.NoParity
	}
}

func parseStopBits(v float32) goserial.StopBits {
	switch v {
	case 2:
		return goserial.TwoStopBits
	default:
		return goserial.OneStopBit
	}
}
