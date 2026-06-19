package command

import (
	"time"

	"github.com/google/uuid"
	"plc-bridge/server/domain"
)

type CreateTagCmd struct {
	AdapterID    string
	Name         string
	Type         domain.TagType
	Address      int
	Area         string
	DBNumber     int
	S7Type       string
	BitOffset    int
	PollInterval int
}

type CreateTagHandler struct {
	repo domain.TagRepository
}

func NewCreateTagHandler(repo domain.TagRepository) *CreateTagHandler {
	return &CreateTagHandler{repo: repo}
}

func (h *CreateTagHandler) Handle(cmd CreateTagCmd) (*domain.Tag, error) {
	t := &domain.Tag{
		ID:           uuid.NewString(),
		AdapterID:    cmd.AdapterID,
		Name:         cmd.Name,
		Type:         cmd.Type,
		Address:      cmd.Address,
		Area:         cmd.Area,
		DBNumber:     cmd.DBNumber,
		S7Type:       cmd.S7Type,
		BitOffset:    cmd.BitOffset,
		PollInterval: cmd.PollInterval,
		CreatedAt:    time.Now(),
	}
	return t, h.repo.Save(t)
}

type DeleteTagHandler struct {
	repo domain.TagRepository
}

func NewDeleteTagHandler(repo domain.TagRepository) *DeleteTagHandler {
	return &DeleteTagHandler{repo: repo}
}

func (h *DeleteTagHandler) Handle(id string) error {
	return h.repo.Delete(id)
}
