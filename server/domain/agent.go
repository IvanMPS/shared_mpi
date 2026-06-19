package domain

import "time"

type AgentStatus string

const (
	AgentConnected    AgentStatus = "connected"
	AgentDisconnected AgentStatus = "disconnected"
)

type Agent struct {
	ID          string
	Name        string
	Status      AgentStatus
	ConnectedAt time.Time
}
