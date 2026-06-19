package config

import (
	"encoding/json"
	"os"
)

type Config struct {
	Port string `json:"port"`
}

func Load(path string) (*Config, error) {
	cfg := &Config{Port: "6100"}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}
	defer f.Close()
	return cfg, json.NewDecoder(f).Decode(cfg)
}
