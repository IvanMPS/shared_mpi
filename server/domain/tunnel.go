package domain

import "time"

type TunnelStatus string

const (
	TunnelActive  TunnelStatus = "active"
	TunnelStopped TunnelStatus = "stopped"
	TunnelError   TunnelStatus = "error"
)

type Tunnel struct {
	ID           string       `json:"id"`
	AdapterID    string       `json:"adapter_id"`
	VirtualPort  string       `json:"virtual_port"`
	InternalPort string       `json:"internal_port"`
	Status       TunnelStatus `json:"status"`
	CreatedAt    time.Time    `json:"created_at"`
}
