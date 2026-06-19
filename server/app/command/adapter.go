package command

import (
	"time"

	"github.com/google/uuid"
	"plc-bridge/server/domain"
)

type CreateAdapterCmd struct {
	AgentID        string
	Name           string
	Type           domain.AdapterType
	ConnectionType string
	PlcIP          string
	Port           string
	BaudRate       int
	DataBits       int
	Parity         string
	StopBits       float32
	Host           string
	TCPPort        int
}

type CreateAdapterHandler struct {
	repo domain.AdapterRepository
}

func NewCreateAdapterHandler(repo domain.AdapterRepository) *CreateAdapterHandler {
	return &CreateAdapterHandler{repo: repo}
}

func (h *CreateAdapterHandler) Handle(cmd CreateAdapterCmd) (*domain.Adapter, error) {
	a := &domain.Adapter{
		ID:             uuid.NewString(),
		AgentID:        cmd.AgentID,
		Name:           cmd.Name,
		Type:           cmd.Type,
		ConnectionType: cmd.ConnectionType,
		PlcIP:          cmd.PlcIP,
		Port:           cmd.Port,
		BaudRate:       cmd.BaudRate,
		DataBits:       cmd.DataBits,
		Parity:         cmd.Parity,
		StopBits:       cmd.StopBits,
		Host:           cmd.Host,
		TCPPort:        cmd.TCPPort,
		CreatedAt:      time.Now(),
	}
	return a, h.repo.Save(a)
}

type DeleteAdapterHandler struct {
	repo domain.AdapterRepository
}

func NewDeleteAdapterHandler(repo domain.AdapterRepository) *DeleteAdapterHandler {
	return &DeleteAdapterHandler{repo: repo}
}

func (h *DeleteAdapterHandler) Handle(id string) error {
	return h.repo.Delete(id)
}

type UpdateAdapterHandler struct {
	repo domain.AdapterRepository
}

func NewUpdateAdapterHandler(repo domain.AdapterRepository) *UpdateAdapterHandler {
	return &UpdateAdapterHandler{repo: repo}
}

func (h *UpdateAdapterHandler) Handle(a *domain.Adapter) error {
	return h.repo.Update(a)
}
