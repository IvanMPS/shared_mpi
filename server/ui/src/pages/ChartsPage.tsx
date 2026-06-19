import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import ReactECharts from 'echarts-for-react'
import { getTags, getTagValues } from '../shared/api/client'

export default function ChartsPage() {
  const tags = useQuery({ queryKey: ['tags'], queryFn: getTags })
  const [selectedTag, setSelectedTag] = useState('')
  const [range, setRange] = useState('1h')

  const rangeMap: Record<string, number> = { '15m': 15, '1h': 60, '6h': 360, '24h': 1440 }

  const now = new Date()
  const from = new Date(now.getTime() - rangeMap[range] * 60 * 1000)

  const values = useQuery({
    queryKey: ['tag-values', selectedTag, range],
    queryFn: () => getTagValues(selectedTag, from.toISOString(), now.toISOString()),
    enabled: !!selectedTag,
    refetchInterval: 10000,
  })

  const option = {
    backgroundColor: 'transparent',
    tooltip: { trigger: 'axis', axisPointer: { type: 'cross' } },
    grid: { left: 60, right: 20, top: 20, bottom: 40 },
    xAxis: {
      type: 'time',
      axisLabel: { color: '#94a3b8' },
      axisLine: { lineStyle: { color: '#2e3350' } },
      splitLine: { lineStyle: { color: '#2e3350' } },
    },
    yAxis: {
      type: 'value',
      axisLabel: { color: '#94a3b8' },
      splitLine: { lineStyle: { color: '#2e3350' } },
    },
    series: [{
      type: 'line',
      data: values.data?.map(v => [v.timestamp, v.value]) ?? [],
      smooth: true,
      symbol: 'none',
      lineStyle: { color: '#4f8ef7', width: 2 },
      areaStyle: { color: { type: 'linear', x: 0, y: 0, x2: 0, y2: 1, colorStops: [{ offset: 0, color: 'rgba(79,142,247,0.3)' }, { offset: 1, color: 'rgba(79,142,247,0)' }] } },
    }],
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 24 }}>
      <h1 style={{ fontSize: 20, fontWeight: 700 }}>Charts</h1>

      <div style={{ display: 'flex', gap: 12, alignItems: 'center' }}>
        <select style={{ width: 200 }} value={selectedTag} onChange={e => setSelectedTag(e.target.value)}>
          <option value="">— select tag —</option>
          {tags.data?.map(t => <option key={t.id} value={t.id}>{t.name}</option>)}
        </select>
        <div style={{ display: 'flex', gap: 4 }}>
          {Object.keys(rangeMap).map(r => (
            <button key={r}
              className={range === r ? 'btn-primary' : 'btn-ghost'}
              style={{ padding: '4px 12px' }}
              onClick={() => setRange(r)}>
              {r}
            </button>
          ))}
        </div>
      </div>

      {selectedTag ? (
        <div className="card" style={{ padding: 20 }}>
          <ReactECharts option={option} style={{ height: 400 }} />
        </div>
      ) : (
        <p style={{ color: 'var(--text2)' }}>Select a tag to display its chart.</p>
      )}
    </div>
  )
}
