import type { Adapter, AdapterType, AdapterStatus, ConnectionType, Tag, TagType, S7Area, S7DataType, TagValue, Tunnel, ComPair, Agent, TestResult } from '../types'

const BASE = '/api'

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(BASE + path, {
    headers: { 'Content-Type': 'application/json' },
    ...init,
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }))
    throw new Error(err.error ?? res.statusText)
  }
  if (res.status === 204) return undefined as T
  return res.json()
}

// Agents
export const getAgents = () => request<Agent[]>('/agents')

// Adapters
export const getAdapters = () => request<Adapter[]>('/adapters')
export const createAdapter = (body: {
  agent_id: string; name: string; type: AdapterType
  connection_type?: ConnectionType; plc_ip?: string
  port?: string; baud_rate?: number; data_bits?: number; parity?: string; stop_bits?: number
  host?: string; tcp_port?: number
}) => request<Adapter>('/adapters', { method: 'POST', body: JSON.stringify(body) })
export const updateAdapter = (id: string, body: Partial<Adapter>) =>
  request<Adapter>(`/adapters/${id}`, { method: 'PUT', body: JSON.stringify(body) })
export const deleteAdapter = (id: string) =>
  request<void>(`/adapters/${id}`, { method: 'DELETE' })
export const testConnection = (id: string) =>
  request<TestResult>(`/adapters/${id}/test`, { method: 'POST' })
export const getLatestValues = (adapterId: string) =>
  request<TagValue[]>(`/adapters/${adapterId}/values`)
export const getAdapterStatus = (adapterId: string) =>
  request<AdapterStatus>(`/adapters/${adapterId}/status`)

// Tags
export const getTags = () => request<Tag[]>('/tags')
export const getTagsByAdapter = (adapterId: string) => request<Tag[]>(`/tags?adapter_id=${adapterId}`)
export const createTag = (body: {
  adapter_id: string; name: string; type: TagType; poll_interval: number
  address?: number
  area?: S7Area; db_number?: number; s7_type?: S7DataType; bit_offset?: number
}) => request<Tag>('/tags', { method: 'POST', body: JSON.stringify(body) })
export const deleteTag = (id: string) =>
  request<void>(`/tags/${id}`, { method: 'DELETE' })
export const getTagValues = (id: string, from: string, to: string) =>
  request<TagValue[]>(`/tags/${id}/values?from=${from}&to=${to}`)

// Tunnels
export const getTunnels = () => request<Tunnel[]>('/tunnels')
export const createTunnel = (body: { adapter_id: string; virtual_port: string; internal_port: string }) =>
  request<Tunnel>('/tunnels', { method: 'POST', body: JSON.stringify(body) })
export const stopTunnel = (id: string) =>
  request<void>(`/tunnels/${id}`, { method: 'DELETE' })

// com0com
export const getComcomStatus = () => request<{ installed: boolean }>('/comcom/status')
export const getComPairs = () => request<ComPair[]>('/comcom/pairs')
export const createComPair = (port1: string, port2: string) =>
  request<{ port1: string; port2: string }>('/comcom/pairs', { method: 'POST', body: JSON.stringify({ port1, port2 }) })
export const deleteComPair = (index: number) =>
  request<void>(`/comcom/pairs/${index}`, { method: 'DELETE' })
