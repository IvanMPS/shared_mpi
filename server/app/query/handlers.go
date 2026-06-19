package query

import (
	"time"

	"plc-bridge/server/domain"
)

type GetAdaptersHandler struct {
	repo domain.AdapterRepository
}

func NewGetAdaptersHandler(repo domain.AdapterRepository) *GetAdaptersHandler {
	return &GetAdaptersHandler{repo: repo}
}

func (h *GetAdaptersHandler) Handle() ([]*domain.Adapter, error) {
	return h.repo.FindAll()
}

type GetTagsHandler struct {
	repo domain.TagRepository
}

func NewGetTagsHandler(repo domain.TagRepository) *GetTagsHandler {
	return &GetTagsHandler{repo: repo}
}

func (h *GetTagsHandler) Handle() ([]*domain.Tag, error) {
	return h.repo.FindAll()
}

type GetTagValuesQuery struct {
	TagID string
	From  time.Time
	To    time.Time
}

type GetTagValuesHandler struct {
	repo domain.TagValueRepository
}

func NewGetTagValuesHandler(repo domain.TagValueRepository) *GetTagValuesHandler {
	return &GetTagValuesHandler{repo: repo}
}

func (h *GetTagValuesHandler) Handle(q GetTagValuesQuery) ([]*domain.TagValue, error) {
	return h.repo.FindByTagID(q.TagID, q.From, q.To)
}

type GetLatestValuesHandler struct {
	repo domain.TagValueRepository
}

func NewGetLatestValuesHandler(repo domain.TagValueRepository) *GetLatestValuesHandler {
	return &GetLatestValuesHandler{repo: repo}
}

func (h *GetLatestValuesHandler) Handle(adapterID string) ([]*domain.TagValue, error) {
	return h.repo.FindLatest(adapterID)
}
