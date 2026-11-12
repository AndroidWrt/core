// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'

// Unified form layout (matches LuCI's cbi-value: title column + value column + description).
// Two aligned columns on desktop; on narrow screens it becomes "title on top, full-width control". All pages use only these components to avoid misalignment.

export function Field({ label, desc, children, wide }) {
  return (
    <div className={'cbi-row' + (wide ? ' wide' : '')}>
      <div className="cbi-title">{label}</div>
      <div className="cbi-field">
        {children}
        {desc && <div className="cbi-desc">{desc}</div>}
      </div>
    </div>
  )
}

/** Checkbox: same grid as Field, with the switch + text in the control column */
export function Check({ label, desc, checked, onChange, disabled }) {
  return (
    <Field label={label} desc={desc}>
      <label className="cbi-check">
        <span className="switch sm">
          <input type="checkbox" checked={!!checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
          <span className="slider" />
        </span>
      </label>
    </Field>
  )
}

/** Card section */
export function Section({ title, sub, extra, children }) {
  return (
    <section className="card">
      {(title || extra) && (
        <div className="card-h">
          <h3>{title}{sub && <span className="sub">{sub}</span>}</h3>
          {extra && <div className="card-x">{extra}</div>}
        </div>
      )}
      {children}
    </section>
  )
}

/** Page action bar at the bottom (matches LuCI's cbi-page-actions, right-aligned) */
export function Actions({ children }) {
  return <div className="cbi-actions">{children}</div>
}

export const lines = (s) => (s || '').split('\n').map((x) => x.trim()).filter((x) => x !== '')
export const text = (a) => (a || []).join('\n')

/** One-item-per-line list editor. Keeps the raw input (including blank lines being typed) and passes only the parsed array up */
export function ListBox({ value, onChange, placeholder, rows = 6, className = '' }) {
  const [raw, setRaw] = useState(text(value))
  // Sync when the external value changes (reload, backup restore); self-triggered changes parse to the same result, so the raw text is not overwritten
  useEffect(() => { if (text(value) !== text(lines(raw))) setRaw(text(value)) }, [value])
  return <textarea className={'mono ' + className} rows={rows} placeholder={placeholder} value={raw}
    onChange={(e) => { setRaw(e.target.value); onChange(lines(e.target.value)) }} />
}
