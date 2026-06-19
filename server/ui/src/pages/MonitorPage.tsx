import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getAdapters, getTagsByAdapter, getLatestValues, getAdapterStatus } from '../shared/api/client'

function fmt(n: number): string {
  if (n >= 1_000_000) return (n / 1_000_000).toFixed(1) + ' MB'
  if (n >= 1_000) return (n / 1_000).toFixed(1) + ' KB'
  return n + ' B'
}

function StatusDot({ ok, dim }: { ok: boolean; dim?: boolean }) {
  return (
    <span style={{
      display: 'inline-block', width: 10, height: 10, borderRadius: '50%',
      background: dim ? 'var(--text2)' : ok ? '#22c55e' : '#ef4444',
      marginRight: 6, flexShrink: 0,
    }} />
  )
}

export default function MonitorPage() {
  const adapters = useQuery({ queryKey: ['adapters'], queryFn: getAdapters })
  const [selectedAdapter, setSelectedAdapter] = useState('')

  const selectedAdapterObj = adapters.data?.find(a => a.id === selectedAdapter)
  const isUSB = selectedAdapterObj?.connection_type === 'usb'

  const status = useQuery({
    queryKey: ['adapter-status', selectedAdapter],
    queryFn: () => getAdapterStatus(selectedAdapter),
    enabled: !!selectedAdapter && isUSB,
    refetchInterval: 3000,
  })

  const tags = useQuery({
    queryKey: ['tags', selectedAdapter],
    queryFn: () => getTagsByAdapter(selectedAdapter),
    enabled: !!selectedAdapter,
  })

  const values = useQuery({
    queryKey: ['latest-values', selectedAdapter],
    queryFn: () => getLatestValues(selectedAdapter),
    enabled: !!selectedAdapter,
    refetchInterval: 2000,
  })

  const valueMap = Object.fromEntries((values.data ?? []).map(v => [v.tag_id, v]))
  const st = status.data

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 24 }}>
      <h1 style={{ fontSize: 20, fontWeight: 700 }}>Monitor</h1>

      <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
        <label style={{ color: 'var(--text2)' }}>Adapter:</label>
        <select style={{ width: 200 }} value={selectedAdapter} onChange={e => setSelectedAdapter(e.target.value)}>
          <option value="">— select —</option>
          {adapters.data?.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
        </select>
        {values.isFetching && <span style={{ color: 'var(--text2)', fontSize: 12 }}>refreshing…</span>}
      </div>

      {/* USB tunnel status panel */}
      {selectedAdapter && isUSB && (
        <div className="card" style={{ padding: '14px 18px', display: 'flex', flexDirection: 'column', gap: 8 }}>
          <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 2 }}>USB Tunnel Status</div>
          <div style={{ display: 'flex', gap: 24, flexWrap: 'wrap', fontSize: 13 }}>
            <span style={{ display: 'flex', alignItems: 'center' }}>
              <StatusDot ok={!!st?.agent_connected} dim={!st} />
              Agent {st?.agent_connected ? 'online' : 'offline'}
            </span>
            <span style={{ display: 'flex', alignItems: 'center' }}>
              <StatusDot ok={!!st?.tunnel_active} dim={!st} />
              Listener {st?.tunnel_active ? 'active (port 3240)' : 'not started'}
            </span>
            <span style={{ display: 'flex', alignItems: 'center' }}>
              <StatusDot ok={!!st?.vhci_connected} dim={!st} />
              vhci {st?.vhci_connected
                ? `connected (${fmt(st.bytes_in ?? 0)} ↑ / ${fmt(st.bytes_out ?? 0)} ↓)`
                : 'waiting — open PC Adapter USB (Auto) in TIA Portal'}
            </span>
          </div>
          {st?.note && (
            <div style={{ fontSize: 12, color: 'var(--text2)', marginTop: 4 }}>{st.note}</div>
          )}
          {st?.tunnel_active && !st?.vhci_connected && (
            <div style={{ fontSize: 12, color: '#f59e0b', marginTop: 2 }}>
              To start data flow: in TIA Portal → Online → Go Online → interface: PC Adapter USB (Auto)
            </div>
          )}
        </div>
      )}

      {selectedAdapter && (
        <div className="card">
          <table>
            <thead>
              <tr>
                <th>Tag</th>
                <th>Address</th>
                <th>Value</th>
                <th>Updated</th>
                <th>Error</th>
              </tr>
            </thead>
            <tbody>
              {tags.isLoading && (
                <tr><td colSpan={5} style={{ color: 'var(--text2)', padding: 20 }}>Loading tags…</td></tr>
              )}
              {!tags.isLoading && tags.data?.length === 0 && (
                <tr><td colSpan={5} style={{ color: 'var(--text2)', padding: 20 }}>No tags. Add tags on the Tags page.</td></tr>
              )}
              {tags.data?.map(tag => {
                const v = valueMap[tag.id]
                return (
                  <tr key={tag.id}>
                    <td>{tag.name}</td>
                    <td style={{ color: 'var(--text2)' }}>{tag.address ?? '—'}</td>
                    <td>
                      <strong style={{ color: v?.error ? 'var(--danger)' : 'var(--accent2)', fontSize: 16 }}>
                        {v ? (v.error ? '—' : v.value) : '—'}
                      </strong>
                    </td>
                    <td style={{ fontSize: 12, color: 'var(--text2)' }}>
                      {v ? new Date(v.timestamp).toLocaleTimeString() : '—'}
                    </td>
                    <td style={{ color: 'var(--danger)', fontSize: 12 }}>{v?.error || '—'}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
