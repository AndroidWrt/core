// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React from 'react'

// Responsive table (same approach as LuCI's data-title): a normal table on wide screens;
// on narrow screens each row becomes a block with the column title before each cell, so squeezed columns don't break words or misalign.
// cols: [{ title, render(row), mono, end, width }]
export default function Table({ cols, rows, empty, rowKey }) {
  return (
    <table className="rtable">
      <thead>
        <tr>{cols.map((c, i) => <th key={i} style={c.width ? { width: c.width } : undefined} className={c.end ? 'ta-end' : ''}>{c.title}</th>)}</tr>
      </thead>
      <tbody>
        {(!rows || rows.length === 0) && (
          <tr className="rt-empty"><td colSpan={cols.length}>{empty}</td></tr>
        )}
        {(rows || []).map((r, ri) => (
          <tr key={rowKey ? rowKey(r, ri) : ri}>
            {cols.map((c, ci) => (
              <td key={ci} data-title={c.title} className={[c.mono && 'mono', c.end && 'ta-end'].filter(Boolean).join(' ') || undefined}>
                <span className="v">{c.render(r)}</span>
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  )
}
