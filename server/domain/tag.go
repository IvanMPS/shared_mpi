package domain

import "time"

type TagType string

const (
	TagCoil            TagType = "coil"
	TagDiscreteInput   TagType = "discrete_input"
	TagHoldingRegister TagType = "holding_register"
	TagInputRegister   TagType = "input_register"
	TagFloat32         TagType = "float32"
)

type Tag struct {
	ID           string    `json:"id"`
	AdapterID    string    `json:"adapter_id"`
	Name         string    `json:"name"`
	Type         TagType   `json:"type"`
	Address      int       `json:"address"`    // Modbus: register address; S7: byte offset (or timer/counter number)
	Area         string    `json:"area"`       // S7: "db"|"i"|"q"|"m"|"t"|"c"
	DBNumber     int       `json:"db_number"`  // S7: DB number when area="db"
	S7Type       string    `json:"s7_type"`    // S7: "bool"|"byte"|"word"|"dword"|"int"|"dint"|"real"
	BitOffset    int       `json:"bit_offset"` // S7: bit position 0-7 when s7_type="bool"
	PollInterval int       `json:"poll_interval"`
	CreatedAt    time.Time `json:"created_at"`
}

type TagValue struct {
	TagID     string    `json:"tag_id"`
	Value     float64   `json:"value"`
	Error     string    `json:"error"`
	Timestamp time.Time `json:"timestamp"`
}
