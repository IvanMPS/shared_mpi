package domain

import "time"

type AdapterRepository interface {
	Save(a *Adapter) error
	FindAll() ([]*Adapter, error)
	FindByID(id string) (*Adapter, error)
	Update(a *Adapter) error
	Delete(id string) error
}

type TagRepository interface {
	Save(t *Tag) error
	FindAll() ([]*Tag, error)
	FindByAdapterID(adapterID string) ([]*Tag, error)
	FindByID(id string) (*Tag, error)
	Delete(id string) error
}

type TagValueRepository interface {
	Save(v *TagValue) error
	FindByTagID(tagID string, from, to time.Time) ([]*TagValue, error)
	FindLatest(adapterID string) ([]*TagValue, error)
}

type TunnelRepository interface {
	Save(t *Tunnel) error
	FindAll() ([]*Tunnel, error)
	FindByID(id string) (*Tunnel, error)
	UpdateStatus(id string, status TunnelStatus) error
	Delete(id string) error
}
