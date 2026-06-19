package domain

import "time"

type AdapterType string

const (
	ModbusRTU AdapterType = "modbus_rtu"
	ModbusTCP AdapterType = "modbus_tcp"
	SiemensS7 AdapterType = "siemens_s7"
	OPCUA     AdapterType = "opc_ua"
)

type Adapter struct {
	ID             string      `json:"id"`
	AgentID        string      `json:"agent_id"`
	Name           string      `json:"name"`
	Type           AdapterType `json:"type"`
	ConnectionType string      `json:"connection_type"`
	PlcIP          string      `json:"plc_ip"`
	Port           string      `json:"port"`
	BaudRate       int         `json:"baud_rate"`
	DataBits       int         `json:"data_bits"`
	Parity         string      `json:"parity"`
	StopBits       float32     `json:"stop_bits"`
	Host           string      `json:"host"`
	TCPPort        int         `json:"tcp_port"`
	CreatedAt      time.Time   `json:"created_at"`
}
