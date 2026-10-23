import React, { useState, useEffect } from 'react'
import { useTranslation } from 'react-i18next'

export const lines = (s) => (s || '').split('\n').map((x) => x.trim()).filter((x) => x !== '')
export const text = (a) => (a || []).join('\n')

/** Node dropdown grouped by group; extras are special options pinned to the top [{value, label}] */
export function NodeSelect({ nodes, value, onChange, extras = [], allowEmpty }) {
  const { t } = useTranslation()
  const groups = {}
  for (const n of nodes || []) (groups[n.group || ''] ||= []).push(n)
  const names = Object.keys(groups).sort((a, b) => (a === '' ? -1 : b === '' ? 1 : a.localeCompare(b)))
  return (
    <select value={value || ''} onChange={(e) => onChange(e.target.value)}>
      {allowEmpty && <option value="">{allowEmpty}</option>}
      {extras.map((x) => <option key={x.value} value={x.value}>{x.label}</option>)}
      {names.map((g) => (
        <optgroup key={g} label={g || t('default')}>
          {groups[g].map((n) => <option key={n.id} value={n.id}>{n.name || n.address}</option>)}
        </optgroup>
      ))}
    </select>
  )
}

/** One-item-per-line list editor. Keeps the raw input (including blank lines being typed) and passes only the parsed array up */
export function ListBox({ value, onChange, placeholder, rows = 6, className = '' }) {
  const [raw, setRaw] = useState(text(value))
  // Sync when the external value changes (reload, backup restore); self-triggered changes parse to the same result, so the raw text is not overwritten
  useEffect(() => { if (text(value) !== text(lines(raw))) setRaw(text(value)) }, [value])
  return <textarea className={'mono ' + className} rows={rows} placeholder={placeholder} value={raw}
    onChange={(e) => { setRaw(e.target.value); onChange(lines(e.target.value)) }} />
}

/** Port policy: presets + custom */
export function PortSelect({ value, onChange, presets, placeholder = '80,443,1000:2000' }) {
  const { t } = useTranslation()
  const isPreset = presets.some((p) => p.value === value)
  return (
    <div className="combo">
      <select value={isPreset ? value : '__custom'} onChange={(e) => onChange(e.target.value === '__custom' ? '' : e.target.value)}>
        {presets.map((p) => <option key={p.value} value={p.value}>{p.label}</option>)}
        <option value="__custom">{t('custom')}</option>
      </select>
      {!isPreset && <input className="mono" value={value} placeholder={placeholder} onChange={(e) => onChange(e.target.value)} />}
    </div>
  )
}


/** Multi-select rule sources (matches LuCI DynamicList + presets): tick presets individually, enter other URLs one per line */
export function UrlList({ value, onChange, presets }) {
  const v = value || []
  const known = new Set(presets.map((p) => p.value))
  const custom = v.filter((u) => !known.has(u))
  const toggle = (u, on) => onChange(on ? [...v, u] : v.filter((x) => x !== u))
  return (
    <>
      <div className="urllist">
        {presets.map((p) => (
          <label key={p.value} className="check" title={p.value}>
            <input type="checkbox" checked={v.includes(p.value)} onChange={(e) => toggle(p.value, e.target.checked)} /> {p.label}
          </label>
        ))}
      </div>
      <ListBox rows={2} className="short" value={custom} placeholder="https://" onChange={(c) => onChange([...v.filter((u) => known.has(u)), ...c])} />
    </>
  )
}
