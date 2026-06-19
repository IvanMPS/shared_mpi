export interface Agent {
  id: string
  name: string
}

export type AdapterType = 'modbus_rtu' | 'modbus_tcp' | 'siemens_s7' | 'opc_ua'

export type ConnectionType = 'usb' | 'ethernet'

export interface Adapter {
  id: string
  agent_id: string
  name: string
  type: AdapterType
  connection_type: ConnectionType
  plc_ip: string
  port: string
  baud_rate: number
  data_bits: number
  parity: string
  stop_bits: number
  host: string
  tcp_port: number
  created_at: string
}

export interface TestResult {
  ok: boolean
  message: string
}

export interface AdapterStatus {
  agent_connected: boolean
  tunnel_active: boolean
  vhci_connected: boolean
  bytes_in: number
  bytes_out: number
  connected_sec: number
  last_active_sec: number
  note: string
}

export type TagType = 'coil' | 'discrete_input' | 'holding_register' | 'input_register' | 'float32' | 'siemens_s7'
export type S7Area = 'db' | 'i' | 'q' | 'm' | 't' | 'c'
export type S7DataType = 'bool' | 'byte' | 'word' | 'dword' | 'int' | 'dint' | 'real'

export interface Tag {
  id: string
  adapter_id: string
  name: string
  type: TagType
  address: number
  area: S7Area | ''
  db_number: number
  s7_type: S7DataType | ''
  bit_offset: number
  poll_interval: number
  created_at: string
}

export interface TagValue {
  tag_id: string
  value: number
  error: string
  timestamp: string
}

export interface Tunnel {
  id: string
  adapter_id: string
  virtual_port: string
  internal_port: string
  status: 'active' | 'stopped' | 'error'
  created_at: string
}

export interface ComPair {
  Index: number
  Port1: string
  Port2: string
}
