import React from 'react'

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
