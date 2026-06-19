import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import {
  getAgents, getAdapters, createAdapter, deleteAdapter,
  getTunnels, createTunnel, stopTunnel,
  getComPairs, createComPair,
  testConnection,
} from '../shared/api/client'
import type { AdapterType, ConnectionType } from '../shared/types'

const isSerial = (t: AdapterType) => t === 'modbus_rtu'
const isTCP = (t: AdapterType) => t === 'modbus_tcp' || t === 'opc_ua'
const isSiemens = (t: AdapterType) => t === 'siemens_s7'

const label = (s: string) => (
  <label style={{ display: 'block', marginBottom: 4, color: 'var(--text2)', fontSize: 12 }}>{s}</label>
)

export default function AdaptersPage() {
  const qc = useQueryClient()
  const agents = useQuery({ queryKey: ['agents'], queryFn: getAgents })
  const adapters = useQuery({ queryKey: ['adapters'], queryFn: getAdapters })
  const tunnels = useQuery({ queryKey: ['tunnels'], queryFn: getTunnels })
  const comPairs = useQuery({ queryKey: ['com-pairs'], queryFn: getComPairs })

  const [form, setForm] = useState({
    agent_id: '', name: '',
    type: 'siemens_s7' as AdapterType,
    connection_type: 'usb' as ConnectionType,
    plc_ip: '',
    port: '', baud_rate: 9600, data_bits: 8, parity: 'N', stop_bits: 1,
    host: '', tcp_port: 502,
  })
  const [newPair, setNewPair] = useState({ port1: 'COM20', port2: 'COM21' })
  const [tunnelForm, setTunnelForm] = useState({ adapter_id: '', virtual_port: '', internal_port: '' })
  const [testResults, setTestResults] = useState<Record<string, { ok: boolean; message: string }>>({})
  const [testingId, setTestingId] = useState<string | null>(null)

  const addAdapter = useMutation({
    mutationFn: createAdapter,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['adapters'] }),
  })
  const rmAdapter = useMutation({
    mutationFn: deleteAdapter,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['adapters'] }),
  })
  const addPair = useMutation({
    mutationFn: ({ p1, p2 }: { p1: string; p2: string }) => createComPair(p1, p2),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['com-pairs'] }),
  })
  const addTunnel = useMutation({
    mutationFn: createTunnel,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['tunnels'] }),
  })
  const rmTunnel = useMutation({
    mutationFn: stopTunnel,
    onSuccess: () => qc.invalidateQueries({ queryKey: ['tunnels'] }),
  })

  async function handleTest(id: string) {
    setTestingId(id)
    try {
      const res = await testConnection(id)
      setTestResults(prev => ({ ...prev, [id]: res }))
    } catch (e: any) {
      setTestResults(prev => ({ ...prev, [id]: { ok: false, message: e.message } }))
    } finally {
      setTestingId(null)
    }
  }

  const serial = isSerial(form.type)
  const tcp = isTCP(form.type)
  const siemens = isSiemens(form.type)

  const connLabel = (a: NonNullable<typeof adapters.data>[0]) => {
    if (isSiemens(a.type as AdapterType)) {
      return a.connection_type === 'usb' ? 'USB (MPI)' : `Ethernet — ${a.plc_ip || '—'}`
    }
    if (isSerial(a.type as AdapterType)) return `${a.port} @ ${a.baud_rate}`
    return `${a.host}:${a.tcp_port}`
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 24 }}>
      <h1 style={{ fontSize: 20, fontWeight: 700 }}>Adapters</h1>

      {/* Add adapter */}
      <div className="card" style={{ padding: 20 }}>
        <h2 style={{ marginBottom: 16, fontSize: 15, fontWeight: 600 }}>Add adapter</h2>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3,1fr)', gap: 12 }}>
          <div>
            {label('Agent')}
            <select value={form.agent_id} onChange={e => setForm(f => ({ ...f, agent_id: e.target.value }))}>
              <option value="">— select agent —</option>
              {agents.data?.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </select>
          </div>
          <div>
            {label('Name')}
            <input value={form.name} onChange={e => setForm(f => ({ ...f, name: e.target.value }))} placeholder="PLC-1" />
          </div>
          <div>
            {label('PLC type')}
            <select value={form.type} onChange={e => setForm(f => ({ ...f, type: e.target.value as AdapterType }))}>
              <option value="siemens_s7">Siemens S7</option>
              <option value="modbus_rtu">Modbus RTU</option>
              <option value="modbus_tcp">Modbus TCP</option>
              <option value="opc_ua">OPC-UA</option>
            </select>
          </div>

          {/* Siemens S7: USB or Ethernet */}
          {siemens && (
            <>
              <div style={{ gridColumn: '1 / -1' }}>
                {label('Connection type')}
                <div style={{ display: 'flex', gap: 8 }}>
                  {(['usb', 'ethernet'] as ConnectionType[]).map(ct => (
                    <button
                      key={ct}
                      onClick={() => setForm(f => ({ ...f, connection_type: ct }))}
                      style={{
                        padding: '6px 18px', borderRadius: 6, cursor: 'pointer', fontSize: 13,
                        border: form.connection_type === ct ? '2px solid var(--accent)' : '2px solid var(--border)',
                        background: form.connection_type === ct ? 'var(--accent)' : 'transparent',
                        color: form.connection_type === ct ? '#fff' : 'var(--text)',
                        fontWeight: form.connection_type === ct ? 600 : 400,
                      }}
                    >
                      {ct === 'usb' ? 'USB (MPI/DP via PC Adapter)' : 'Ethernet (IP)'}
                    </button>
                  ))}
                </div>
              </div>

              {form.connection_type === 'ethernet' && (
                <div>
                  {label('PLC IP address')}
                  <input value={form.plc_ip} onChange={e => setForm(f => ({ ...f, plc_ip: e.target.value }))} placeholder="192.168.1.10" />
                </div>
              )}

              {form.connection_type === 'usb' && (
                <div style={{ gridColumn: '1 / -1' }}>
                  <p style={{ fontSize: 12, color: 'var(--text2)', margin: 0 }}>
                    USB tunnel via usbip — agent will export the PC Adapter USB device over the network.
                    Install <strong>usbip-win</strong> drivers on both machines before starting.
                  </p>
                </div>
              )}
            </>
          )}

          {/* Modbus RTU: serial fields */}
          {serial && (
            <>
              <div>
                {label('COM Port')}
                <input value={form.port} onChange={e => setForm(f => ({ ...f, port: e.target.value }))} placeholder="COM3" />
              </div>
              <div>
                {label('Baud rate')}
                <input type="number" value={form.baud_rate} onChange={e => setForm(f => ({ ...f, baud_rate: +e.target.value }))} />
              </div>
              <div>
                {label('Parity')}
                <select value={form.parity} onChange={e => setForm(f => ({ ...f, parity: e.target.value }))}>
                  <option value="N">None</option><option value="E">Even</option><option value="O">Odd</option>
                </select>
              </div>
            </>
          )}

          {/* Modbus TCP / OPC-UA: host + port */}
          {tcp && (
            <>
              <div>
                {label('Host / IP')}
                <input value={form.host} onChange={e => setForm(f => ({ ...f, host: e.target.value }))} placeholder="192.168.1.10" />
              </div>
              <div>
                {label('TCP Port')}
                <input type="number" value={form.tcp_port} onChange={e => setForm(f => ({ ...f, tcp_port: +e.target.value }))} />
              </div>
            </>
          )}
        </div>

        <button className="btn-primary" style={{ marginTop: 16 }}
          disabled={!form.agent_id || !form.name || addAdapter.isPending}
          onClick={() => addAdapter.mutate(form)}>
          Add adapter
        </button>
        {addAdapter.error && (
          <p style={{ marginTop: 8, color: 'var(--danger)', fontSize: 12 }}>{(addAdapter.error as Error).message}</p>
        )}
      </div>

      {/* Adapter list */}
      <div className="card">
        <table>
          <thead>
            <tr><th>Name</th><th>Type</th><th>Connection</th><th>Agent</th><th>Status</th><th></th></tr>
          </thead>
          <tbody>
            {adapters.data?.map(a => {
              const tr = testResults[a.id]
              return (
                <tr key={a.id}>
                  <td>{a.name}</td>
                  <td><code style={{ fontSize: 12 }}>{a.type}</code></td>
                  <td style={{ fontSize: 12, color: 'var(--text2)' }}>{connLabel(a)}</td>
                  <td style={{ fontSize: 12, color: 'var(--text2)', fontFamily: 'monospace' }}>{a.agent_id.slice(0, 8)}…</td>
                  <td style={{ minWidth: 180 }}>
                    {tr && (
                      <span style={{ fontSize: 12, color: tr.ok ? 'var(--success, #22c55e)' : 'var(--danger, #ef4444)' }}>
                        {tr.ok ? '✓' : '✗'} {tr.message}
                      </span>
                    )}
                  </td>
                  <td style={{ display: 'flex', gap: 6 }}>
                    <button className="btn-ghost" style={{ fontSize: 12 }}
                      disabled={testingId === a.id}
                      onClick={() => handleTest(a.id)}>
                      {testingId === a.id ? '…' : 'Test'}
                    </button>
                    <button className="btn-danger" onClick={() => rmAdapter.mutate(a.id)}>Remove</button>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>

      {/* com0com pairs */}
      <div className="card" style={{ padding: 20 }}>
        <h2 style={{ marginBottom: 4, fontSize: 15, fontWeight: 600 }}>Virtual COM pairs (com0com)</h2>
        <p style={{ marginBottom: 12, fontSize: 12, color: 'var(--text2)' }}>
          Only needed for COM tunnel mode (Modbus RTU / legacy). Not required for USB or Ethernet adapters.
        </p>
        <div style={{ display: 'flex', gap: 8, marginBottom: 12 }}>
          <input style={{ width: 90 }} value={newPair.port1} onChange={e => setNewPair(p => ({ ...p, port1: e.target.value }))} placeholder="COM20" />
          <input style={{ width: 90 }} value={newPair.port2} onChange={e => setNewPair(p => ({ ...p, port2: e.target.value }))} placeholder="COM21" />
          <button className="btn-ghost" onClick={() => addPair.mutate({ p1: newPair.port1, p2: newPair.port2 })}>Create pair</button>
        </div>
        {comPairs.data?.length ? (
          <table>
            <thead><tr><th>#</th><th>Port 1 (TIA Portal)</th><th>Port 2 (server internal)</th></tr></thead>
            <tbody>
              {comPairs.data.map(p => (
                <tr key={p.Index}>
                  <td>{p.Index}</td><td><strong>{p.Port1}</strong></td><td>{p.Port2}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <p style={{ color: 'var(--text2)', fontSize: 13 }}>No pairs yet.</p>
        )}
      </div>

      {/* COM Tunnels */}
      <div className="card" style={{ padding: 20 }}>
        <h2 style={{ marginBottom: 4, fontSize: 15, fontWeight: 600 }}>COM Tunnels</h2>
        <p style={{ marginBottom: 12, fontSize: 12, color: 'var(--text2)' }}>
          Bridges a virtual COM pair to a remote agent's serial port.
        </p>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(3,1fr)', gap: 12, marginBottom: 12 }}>
          <div>
            {label('Adapter')}
            <select value={tunnelForm.adapter_id} onChange={e => setTunnelForm(f => ({ ...f, adapter_id: e.target.value }))}>
              <option value="">— select —</option>
              {adapters.data?.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </select>
          </div>
          <div>
            {label('Virtual port (TIA Portal)')}
            <input value={tunnelForm.virtual_port} onChange={e => setTunnelForm(f => ({ ...f, virtual_port: e.target.value }))} placeholder="COM20" />
          </div>
          <div>
            {label('Internal port (server)')}
            <input value={tunnelForm.internal_port} onChange={e => setTunnelForm(f => ({ ...f, internal_port: e.target.value }))} placeholder="COM21" />
          </div>
        </div>
        <button className="btn-primary"
          disabled={!tunnelForm.adapter_id || !tunnelForm.virtual_port || !tunnelForm.internal_port || addTunnel.isPending}
          onClick={() => addTunnel.mutate(tunnelForm)}>
          Start tunnel
        </button>

        {tunnels.data?.length ? (
          <table style={{ marginTop: 16 }}>
            <thead><tr><th>Adapter</th><th>Virtual port</th><th>Internal port</th><th>Status</th><th></th></tr></thead>
            <tbody>
              {tunnels.data.map(t => (
                <tr key={t.id}>
                  <td style={{ fontSize: 12 }}>{adapters.data?.find(a => a.id === t.adapter_id)?.name ?? t.adapter_id.slice(0, 8)}</td>
                  <td><strong>{t.virtual_port}</strong></td>
                  <td>{t.internal_port}</td>
                  <td><span className={`badge ${t.status === 'active' ? 'badge-green' : 'badge-gray'}`}>{t.status}</span></td>
                  <td>
                    {t.status === 'active' && (
                      <button className="btn-danger" onClick={() => rmTunnel.mutate(t.id)}>Stop</button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : null}
      </div>
    </div>
  )
}
