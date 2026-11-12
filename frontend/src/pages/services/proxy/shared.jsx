// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React from 'react'
import { useTranslation } from 'react-i18next'
import { ListBox, lines, text } from '@/components/Form.jsx'

export { ListBox, lines, text }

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
