package config

import (
	"encoding/json"
	"os"

	"github.com/google/uuid"
)

type Config struct {
	AgentID   string `json:"agent_id"`
	Name      string `json:"name"`
	ServerURL string `json:"server_url"`
	UsbBusID  string `json:"usb_bus_id,omitempty"` // manual override: bus-id of Siemens adapter, e.g. "2-1"
}

func Load(path string) (*Config, error) {
	cfg := &Config{
		AgentID:   uuid.NewString(),
		Name:      "Agent-1",
		ServerURL: "ws://150.228.48.49:6100/ws",
		UsbBusID:  "1-9",
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, saveDefault(path, cfg)
		}
		return nil, err
	}
	defer f.Close()
	return cfg, json.NewDecoder(f).Decode(cfg)
}

func saveDefault(path string, cfg *Config) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(cfg)
}
