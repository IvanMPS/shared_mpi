package ws

import "encoding/json"

type MsgType string

const (
	MsgRegister      MsgType = "REGISTER"
	MsgTunnelData    MsgType = "TUNNEL_DATA"
	MsgTagValues     MsgType = "TAG_VALUES"
	MsgAdapterConf   MsgType = "ADAPTER_CONF"
	MsgPing          MsgType = "PING"
	MsgPong          MsgType = "PONG"
	MsgError         MsgType = "ERROR"
	MsgUsbConnect    MsgType = "USB_CONNECT"    // server→agent: vhci connected, dial stub now
	MsgUsbDisconnect MsgType = "USB_DISCONNECT" // server→agent: vhci disconnected, close stub
)

type Message struct {
	Type      MsgType         `json:"type"`
	AdapterID string          `json:"adapter_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

type RegisterPayload struct {
	AgentID  string `json:"agent_id"`
	Name     string `json:"name"`
	UsbBusID string `json:"usb_bus_id,omitempty"` // busid of bound Siemens adapter, e.g. "2-1"
}

type TunnelDataPayload struct {
	Data []byte `json:"data"`
}

type TagValueEntry struct {
	TagID     string  `json:"tag_id"`
	Value     float64 `json:"value"`
	Timestamp int64   `json:"timestamp"`
	Error     string  `json:"error,omitempty"`
}

type TagValuesPayload struct {
	Values []TagValueEntry `json:"values"`
}

type AdapterConfPayload struct {
	AdapterID      string  `json:"adapter_id"`
	Type           string  `json:"type"`
	ConnectionType string  `json:"connection_type"`
	PlcIP          string  `json:"plc_ip"`
	Port           string  `json:"port"`
	BaudRate       int     `json:"baud_rate"`
	DataBits       int     `json:"data_bits"`
	Parity         string  `json:"parity"`
	StopBits       float32 `json:"stop_bits"`
	Host           string  `json:"host"`
	TCPPort        int     `json:"tcp_port"`
}
