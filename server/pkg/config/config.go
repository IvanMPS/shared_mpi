package config

import (
	"encoding/json"
	"os"
)

type Config struct {
	HTTPPort   int    `json:"http_port"`
	DBPath     string `json:"db_path"`
	SetupcPath string `json:"setupc_path"`
	// RelayURL — если задан, server.exe подключается к relay.exe как мост (outbound).
	// Пример: "ws://relay.example.com:9090/bridge"
	// Если пустой — server.exe сам принимает WS-соединения от агентов.
	RelayURL string `json:"relay_url"`
}

func Load(path string) (*Config, error) {
	cfg := &Config{
		HTTPPort:   8080,
		DBPath:     "plc-bridge.db",
		SetupcPath: "setupc.exe",
	}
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
