package plc

import (
	"fmt"
	"strings"
	"time"

	"github.com/robinson/gos7"
	"plc-bridge/server/domain"
)

// s7Conn holds an active connection to a Siemens S7 PLC over TCP (ISO-on-TCP, port 102).
type s7Conn struct {
	handler *gos7.TCPClientHandler
	client  gos7.Client
	ip      string
	rack    int
	slot    int
}

func newS7Conn(ip string, rack, slot int) *s7Conn {
	return &s7Conn{ip: ip, rack: rack, slot: slot}
}

func (c *s7Conn) connect() error {
	c.handler = gos7.NewTCPClientHandler(c.ip, c.rack, c.slot)
	c.handler.Timeout = 10 * time.Second
	c.handler.IdleTimeout = 20 * time.Second
	if err := c.handler.Connect(); err != nil {
		return fmt.Errorf("s7 connect %s rack=%d slot=%d: %w", c.ip, c.rack, c.slot, err)
	}
	c.client = gos7.NewClient(c.handler)
	return nil
}

func (c *s7Conn) close() {
	if c.handler != nil {
		c.handler.Close()
		c.handler = nil
		c.client = nil
	}
}

// readTag reads a single tag value from the PLC and returns it as float64.
// bool → 0.0 or 1.0; all numeric types → float64 representation.
func (c *s7Conn) readTag(t *domain.Tag) (float64, error) {
	size := s7TypeBytes(t.S7Type)
	buf := make([]byte, size)

	var err error
	switch strings.ToLower(t.Area) {
	case "db":
		err = c.client.AGReadDB(t.DBNumber, t.Address, size, buf)
	case "m":
		err = c.client.AGReadMB(t.Address, size, buf)
	case "i", "e": // Process inputs: I (IEC) or E (German naming)
		err = c.client.AGReadEB(t.Address, size, buf)
	case "q", "a": // Process outputs: Q (IEC) or A (German naming)
		err = c.client.AGReadAB(t.Address, size, buf)
	default:
		return 0, fmt.Errorf("unsupported S7 area %q (supported: db, m, i, q)", t.Area)
	}
	if err != nil {
		return 0, fmt.Errorf("read area=%s db=%d offset=%d: %w", t.Area, t.DBNumber, t.Address, err)
	}

	return extractValue(buf, t.S7Type, t.BitOffset)
}

// extractValue converts raw bytes to float64 using gos7.Helper for endianness.
func extractValue(buf []byte, s7Type string, bitOffset int) (float64, error) {
	var helper gos7.Helper
	switch strings.ToLower(s7Type) {
	case "bool":
		if len(buf) == 0 {
			return 0, fmt.Errorf("empty buffer for bool")
		}
		if (buf[0]>>uint(bitOffset))&1 != 0 {
			return 1, nil
		}
		return 0, nil
	case "byte":
		var v uint8
		helper.GetValueAt(buf, 0, &v)
		return float64(v), nil
	case "word":
		var v uint16
		helper.GetValueAt(buf, 0, &v)
		return float64(v), nil
	case "dword":
		var v uint32
		helper.GetValueAt(buf, 0, &v)
		return float64(v), nil
	case "int":
		var v int16
		helper.GetValueAt(buf, 0, &v)
		return float64(v), nil
	case "dint":
		var v int32
		helper.GetValueAt(buf, 0, &v)
		return float64(v), nil
	case "real":
		var v float32
		helper.GetValueAt(buf, 0, &v)
		return float64(v), nil
	default:
		return 0, fmt.Errorf("unsupported s7_type %q (supported: bool, byte, word, dword, int, dint, real)", s7Type)
	}
}

func s7TypeBytes(s7Type string) int {
	switch strings.ToLower(s7Type) {
	case "bool", "byte":
		return 1
	case "word", "int":
		return 2
	case "dword", "dint", "real":
		return 4
	default:
		return 2
	}
}
