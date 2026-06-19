import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { getAdapters, getTags, createTag, deleteTag } from '../shared/api/client'
import type { Tag, TagType, S7Area, S7DataType } from '../shared/types'

const MODBUS_TYPES: TagType[] = ['coil', 'discrete_input', 'holding_register', 'input_register', 'float32']

const S7_AREAS: { value: S7Area; label: string }[] = [
  { value: 'db', label: 'DB — Data Blocks' },
  { value: 'i',  label: 'I — Inputs' },
  { value: 'q',  label: 'Q — Outputs' },
  { value: 'm',  label: 'M — Merkers (Flags)' },
  { value: 't',  label: 'T — Timers' },
  { value: 'c',  label: 'C — Counters' },
]

const S7_TYPES: { value: S7DataType; label: string }[] = [
  { value: 'bool',  label: 'Bool (bit)' },
  { value: 'byte',  label: 'Byte (8-bit)' },
  { value: 'word',  label: 'Word (16-bit)' },
  { value: 'dword', label: 'DWord (32-bit)' },
  { value: 'int',   label: 'Int (16-bit signed)' },
  { value: 'dint',  label: 'DInt (32-bit signed)' },
  { value: 'real',  label: 'Real (32-bit float)' },
]

// Format S7 address for display in table
function s7Address(area: string, dbNumber: number, s7Type: string, byteOffset: number, bitOffset: number) {
  const typeCode: Record<string, string> = {
    bool: 'X', byte: 'B', word: 'W', dword: 'D', int: 'W', dint: 'D', real: 'D',
  }
  const tc = typeCode[s7Type] ?? ''
  if (area === 'db') {
    if (s7Type === 'bool') return `DB${dbNumber}.DBX${byteOffset}.${bitOffset}`
    return `DB${dbNumber}.DB${tc}${byteOffset}`
  }
  if (area === 't') return `T${byteOffset}`
  if (area === 'c') return `C${byteOffset}`
  const areaUpper = area.toUpperCase()
  if (s7Type === 'bool') return `${areaUpper}${byteOffset}.${bitOffset}`
  if (tc === 'B' || s7Type === 'byte') return `${areaUpper}B${byteOffset}`
  if (tc === 'W') return `${areaUpper}W${byteOffset}`
  if (tc === 'D') return `${areaUpper}D${byteOffset}`
  return `${areaUpper}${byteOffset}`
}

const lbl = (s: string) => (
  <label style={{ display: 'block', marginBottom: 4, color: 'var(--text2)', fontSize: 12 }}>{s}</label>
)

export default function TagsPage() {
  const qc = useQueryClient()
  const adapters = useQuery({ queryKey: ['adapters'], queryFn: getAdapters })
  const tags = useQuery<Tag[]>({ queryKey: ['tags'], queryFn: getTags })

  const [form, setForm] = useState({
    adapter_id: '', name: '',
    // Modbus fields
    type: 'holding_register' as TagType,
    address: 0,
    // S7 fields
    area: 'db' as S7Area,
    db_number: 1,
    s7_type: 'word' as S7DataType,
    byte_offset: 0,
    bit_offset: 0,
    poll_interval: 5,
  })

  const add = useMutation({ mutationFn: createTag, onSuccess: () => qc.invalidateQueries({ queryKey: ['tags'] }) })
  const rm  = useMutation({ mutationFn: deleteTag,  onSuccess: () => qc.invalidateQueries({ queryKey: ['tags'] }) })

  const selectedAdapter = adapters.data?.find(a => a.id === form.adapter_id)
  const isSiemens = selectedAdapter?.type === 'siemens_s7'
  const needsDB = isSiemens && form.area === 'db'
  const needsBit = isSiemens && form.s7_type === 'bool'
  const isTimerCounter = isSiemens && (form.area === 't' || form.area === 'c')

  const adapterName = (id: string) => adapters.data?.find(a => a.id === id)?.name ?? id.slice(0, 8)

  function handleSubmit() {
    if (isSiemens) {
      add.mutate({
        adapter_id: form.adapter_id,
        name: form.name,
        type: 'siemens_s7',
        poll_interval: form.poll_interval,
        area: form.area,
        db_number: needsDB ? form.db_number : 0,
        s7_type: isTimerCounter ? 'word' : form.s7_type,
        address: form.byte_offset,
        bit_offset: needsBit ? form.bit_offset : 0,
      })
    } else {
      add.mutate({
        adapter_id: form.adapter_id,
        name: form.name,
        type: form.type,
        address: form.address,
        poll_interval: form.poll_interval,
      })
    }
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 24 }}>
      <h1 style={{ fontSize: 20, fontWeight: 700 }}>Tags</h1>

      <div className="card" style={{ padding: 20 }}>
        <h2 style={{ marginBottom: 16, fontSize: 15, fontWeight: 600 }}>Add tag</h2>
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, 1fr)', gap: 12 }}>

          {/* Adapter */}
          <div>
            {lbl('Adapter')}
            <select value={form.adapter_id}
              onChange={e => setForm(f => ({ ...f, adapter_id: e.target.value }))}>
              <option value="">— select —</option>
              {adapters.data?.map(a => <option key={a.id} value={a.id}>{a.name}</option>)}
            </select>
          </div>

          {/* Name */}
          <div>
            {lbl('Tag name')}
            <input value={form.name}
              onChange={e => setForm(f => ({ ...f, name: e.target.value }))}
              placeholder="Temperature" />
          </div>

          {/* Poll interval */}
          <div>
            {lbl('Poll interval (s)')}
            <input type="number" value={form.poll_interval}
              onChange={e => setForm(f => ({ ...f, poll_interval: +e.target.value }))} />
          </div>

          {/* Siemens S7 fields */}
          {isSiemens ? (
            <>
              {/* Area */}
              <div>
                {lbl('Memory area')}
                <select value={form.area}
                  onChange={e => setForm(f => ({ ...f, area: e.target.value as S7Area }))}>
                  {S7_AREAS.map(a => <option key={a.value} value={a.value}>{a.label}</option>)}
                </select>
              </div>

              {/* DB number — only for DB area */}
              {needsDB && (
                <div>
                  {lbl('DB number')}
                  <input type="number" value={form.db_number}
                    onChange={e => setForm(f => ({ ...f, db_number: +e.target.value }))} />
                </div>
              )}

              {/* Byte offset / number */}
              <div>
                {lbl(isTimerCounter ? 'Timer / Counter №' : 'Byte offset')}
                <input type="number" value={form.byte_offset}
                  onChange={e => setForm(f => ({ ...f, byte_offset: +e.target.value }))} />
              </div>

              {/* Data type — not for timers/counters */}
              {!isTimerCounter && (
                <div>
                  {lbl('Data type')}
                  <select value={form.s7_type}
                    onChange={e => setForm(f => ({ ...f, s7_type: e.target.value as S7DataType }))}>
                    {S7_TYPES.map(t => <option key={t.value} value={t.value}>{t.label}</option>)}
                  </select>
                </div>
              )}

              {/* Bit offset — only for Bool */}
              {needsBit && (
                <div>
                  {lbl('Bit offset (0–7)')}
                  <input type="number" min={0} max={7} value={form.bit_offset}
                    onChange={e => setForm(f => ({ ...f, bit_offset: Math.min(7, Math.max(0, +e.target.value)) }))} />
                </div>
              )}
            </>
          ) : (
            <>
              {/* Modbus type */}
              <div>
                {lbl('Type')}
                <select value={form.type}
                  onChange={e => setForm(f => ({ ...f, type: e.target.value as TagType }))}>
                  {MODBUS_TYPES.map(t => <option key={t} value={t}>{t}</option>)}
                </select>
              </div>

              {/* Modbus address */}
              <div>
                {lbl('Address')}
                <input type="number" value={form.address}
                  onChange={e => setForm(f => ({ ...f, address: +e.target.value }))} />
              </div>
            </>
          )}
        </div>

        {/* Preview of S7 address */}
        {isSiemens && form.name && (
          <p style={{ marginTop: 10, fontSize: 12, color: 'var(--text2)' }}>
            Address:&nbsp;
            <code style={{ fontSize: 13 }}>
              {s7Address(form.area, form.db_number, isTimerCounter ? 'word' : form.s7_type, form.byte_offset, form.bit_offset)}
            </code>
          </p>
        )}

        <button className="btn-primary" style={{ marginTop: 16 }}
          disabled={!form.adapter_id || !form.name || add.isPending}
          onClick={handleSubmit}>
          Add tag
        </button>
        {add.error && (
          <p style={{ marginTop: 8, color: 'var(--danger)', fontSize: 12 }}>{(add.error as Error).message}</p>
        )}
      </div>

      {/* Tag list */}
      <div className="card">
        <table>
          <thead>
            <tr>
              <th>Name</th><th>Adapter</th><th>Type</th><th>Address</th><th>Poll (s)</th><th></th>
            </tr>
          </thead>
          <tbody>
            {tags.data?.map(t => {
              const adapter = adapters.data?.find(a => a.id === t.adapter_id)
              const isS7 = t.type === 'siemens_s7' || adapter?.type === 'siemens_s7'
              const addrStr = isS7
                ? s7Address(t.area, t.db_number, t.s7_type || 'word', t.address, t.bit_offset)
                : String(t.address)
              return (
                <tr key={t.id}>
                  <td>{t.name}</td>
                  <td style={{ fontSize: 12, color: 'var(--text2)' }}>{adapterName(t.adapter_id)}</td>
                  <td>
                    <code style={{ fontSize: 12 }}>
                      {isS7 ? (t.s7_type || 'word') : t.type}
                    </code>
                  </td>
                  <td><code style={{ fontSize: 12 }}>{addrStr}</code></td>
                  <td>{t.poll_interval}</td>
                  <td>
                    <button className="btn-danger" onClick={() => rm.mutate(t.id)}>Remove</button>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}
