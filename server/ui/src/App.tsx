import { BrowserRouter, NavLink, Route, Routes } from 'react-router-dom'
import DashboardPage from './pages/DashboardPage'
import AdaptersPage from './pages/AdaptersPage'
import TagsPage from './pages/TagsPage'
import MonitorPage from './pages/MonitorPage'
import ChartsPage from './pages/ChartsPage'

const nav = [
  { to: '/', label: 'Dashboard' },
  { to: '/adapters', label: 'Adapters' },
  { to: '/tags', label: 'Tags' },
  { to: '/monitor', label: 'Monitor' },
  { to: '/charts', label: 'Charts' },
]

export default function App() {
  return (
    <BrowserRouter>
      <div style={{ display: 'flex', height: '100vh' }}>
        <aside style={{
          width: 200, background: 'var(--surface)', borderRight: '1px solid var(--border)',
          padding: '24px 0', flexShrink: 0, display: 'flex', flexDirection: 'column', gap: 4,
        }}>
          <div style={{ padding: '0 20px 20px', fontWeight: 700, fontSize: 15, color: 'var(--accent)' }}>
            PLC Bridge
          </div>
          {nav.map(({ to, label }) => (
            <NavLink key={to} to={to} end={to === '/'}
              style={({ isActive }) => ({
                display: 'block', padding: '8px 20px', borderRadius: 'var(--radius)',
                margin: '0 8px', color: isActive ? 'var(--accent)' : 'var(--text2)',
                background: isActive ? 'var(--surface2)' : 'transparent',
                fontWeight: isActive ? 600 : 400,
              })}>
              {label}
            </NavLink>
          ))}
        </aside>
        <main style={{ flex: 1, overflow: 'auto', padding: 24 }}>
          <Routes>
            <Route path="/" element={<DashboardPage />} />
            <Route path="/adapters" element={<AdaptersPage />} />
            <Route path="/tags" element={<TagsPage />} />
            <Route path="/monitor" element={<MonitorPage />} />
            <Route path="/charts" element={<ChartsPage />} />
          </Routes>
        </main>
      </div>
    </BrowserRouter>
  )
}
