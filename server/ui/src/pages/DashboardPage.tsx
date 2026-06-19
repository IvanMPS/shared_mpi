import { useQuery } from '@tanstack/react-query'
import { getAgents, getAdapters, getTunnels, getComcomStatus } from '../shared/api/client'

export default function DashboardPage() {
  const agents = useQuery({ queryKey: ['agents'], queryFn: getAgents })
  const adapters = useQuery({ queryKey: ['adapters'], queryFn: getAdapters })
  const tunnels = useQuery({ queryKey: ['tunnels'], queryFn: getTunnels })
  const comcom = useQuery({ queryKey: ['comcom-status'], queryFn: getComcomStatus })

  const stats = [
    { label: 'Agents online', value: agents.data?.length ?? 0, color: 'var(--success)' },
    { label: 'Adapters', value: adapters.data?.length ?? 0, color: 'var(--accent)' },
    { label: 'Active tunnels', value: tunnels.data?.filter(t => t.status === 'active').length ?? 0, color: 'var(--accent2)' },
    {
      label: 'com0com',
      value: comcom.data?.installed ? 'Installed' : 'Not found',
      color: comcom.data?.installed ? 'var(--success)' : 'var(--danger)',
    },
  ]

  return (
    <div>
      <h1 style={{ marginBottom: 24, fontSize: 20, fontWeight: 700 }}>Dashboard</h1>

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4,1fr)', gap: 16, marginBottom: 32 }}>
        {stats.map(s => (
          <div key={s.label} className="card" style={{ padding: 20 }}>
            <div style={{ color: 'var(--text2)', fontSize: 12, marginBottom: 8 }}>{s.label}</div>
            <div style={{ fontSize: 28, fontWeight: 700, color: s.color }}>{s.value}</div>
          </div>
        ))}
      </div>

      {!comcom.data?.installed && (
        <div className="card" style={{ padding: 16, marginBottom: 24, borderColor: 'var(--warning)' }}>
          <strong style={{ color: 'var(--warning)' }}>com0com not detected.</strong>{' '}
          Download from{' '}
          <a href="https://sourceforge.net/projects/com0com/" target="_blank" rel="noreferrer">
            sourceforge.net/projects/com0com
          </a>
          , install, then restart the server.
        </div>
      )}

      <h2 style={{ marginBottom: 12, fontSize: 16, fontWeight: 600 }}>Connected agents</h2>
      <div className="card">
        {agents.data?.length ? (
          <table>
            <thead><tr><th>ID</th><th>Name</th><th>Status</th></tr></thead>
            <tbody>
              {agents.data.map(a => (
                <tr key={a.id}>
                  <td style={{ color: 'var(--text2)', fontFamily: 'monospace', fontSize: 12 }}>{a.id}</td>
                  <td>{a.name}</td>
                  <td><span className="badge badge-green">online</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <p style={{ padding: 20, color: 'var(--text2)' }}>No agents connected. Start agent.exe on the machine next to the PLC.</p>
        )}
      </div>
    </div>
  )
}
