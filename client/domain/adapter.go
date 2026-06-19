package domain

type AdapterType string

const (
	ModbusRTU AdapterType = "modbus_rtu"
	ModbusTCP AdapterType = "modbus_tcp"
	SiemensS7 AdapterType = "siemens_s7"
	OPCUA     AdapterType = "opc_ua"
)

type Adapter struct {
	ID       string
	Type     AdapterType
	Port     string
	BaudRate int
	DataBits int
	Parity   string
	StopBits float32
	Host     string
	TCPPort  int
}
