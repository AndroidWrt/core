// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useRef, useState, useLayoutEffect } from 'react'
import { niceScale } from '@/lib/format'

// Realtime line chart (LuCI "Realtime Graphs"): time runs left → right across a fixed window that ends at the
// latest sample, one y-axis from 0. Plain SVG, no chart library.
// series: [{ key, label, color, values: (number | null)[] }] — values line up with times (unix ms); null leaves a gap.
// scale: options for niceScale; fmtAxis(tick, scale) labels gridlines; fmt(value) formats tooltip values.
const AXIS_H = 20
const PAD_T = 10

function paths(values, x, y) {
  let line = '', area = '', run = []
  const flush = () => {
    if (run.length > 1) {
      line += run.map(([px, py], i) => `${i ? 'L' : 'M'}${px},${py}`).join('')
      area += `M${run[0][0]},${y(0)}` + run.map(([px, py]) => `L${px},${py}`).join('') + `L${run[run.length - 1][0]},${y(0)}Z`
    }
    run = []
  }
  values.forEach((v, i) => (v == null ? flush() : run.push([x(i), y(v)])))
  flush()
  return { line, area }
}

const clock = (ms) => new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })

export default function LineChart({ series, times, windowSec, scale, fmtAxis, fmt, height = 220, area = false, label }) {
  const box = useRef(null)
  const [w, setW] = useState(0)
  const [hover, setHover] = useState(null)
  useLayoutEffect(() => {
    const ro = new ResizeObserver(([e]) => setW(Math.floor(e.contentRect.width)))
    ro.observe(box.current)
    return () => ro.disconnect()
  }, [])

  const n = times.length
  const end = n ? times[n - 1] : 0
  const span = windowSec * 1000
  const plotH = height - AXIS_H - PAD_T
  let max = 0
  for (const s of series) for (const v of s.values) if (v != null && v > max) max = v
  const sc = niceScale(max, scale)
  const x = (i) => Math.round(((times[i] - (end - span)) / span) * (w - 1) * 10) / 10
  const y = (v) => Math.round((PAD_T + plotH - (v / sc.top) * plotH) * 10) / 10
  const idx = hover == null ? null : Math.min(hover, n - 1)

  const nearest = (px) => {
    let best = 0
    for (let i = 1; i < n; i++) if (Math.abs(x(i) - px) < Math.abs(x(best) - px)) best = i
    return best
  }
  const onMove = (e) => {
    if (!n) return
    const r = e.currentTarget.getBoundingClientRect()
    setHover(nearest(e.clientX - r.left))
  }
  const onKey = (e) => {
    if (!n) return
    if (e.key === 'ArrowLeft') setHover(Math.max(0, (idx ?? n - 1) - 1))
    else if (e.key === 'ArrowRight') setHover(Math.min(n - 1, (idx ?? n - 2) + 1))
    else return
    e.preventDefault()
  }

  const minutes = []
  for (let m = 1; m * 60 < windowSec + 1; m++) minutes.push(m)
  const tipLeft = idx == null ? 0 : Math.min(Math.max(x(idx) + 12, 0), Math.max(w - 190, 0))

  return (
    <div className="lchart" ref={box} style={{ height }}>
      {w > 0 && (
        <svg width={w} height={height} role="img" aria-label={label} tabIndex={0}
          onPointerMove={onMove} onPointerLeave={() => setHover(null)} onFocus={() => setHover(n ? n - 1 : null)} onBlur={() => setHover(null)} onKeyDown={onKey}>
          {sc.ticks.map((tk) => (
            <g key={tk}>
              <line className={tk === 0 ? 'lc-base' : 'lc-grid'} x1={0} x2={w} y1={y(tk)} y2={y(tk)} />
              {tk > 0 && <text className="lc-ylab" x={4} y={y(tk) - 4}>{fmtAxis(tk, sc)}</text>}
            </g>
          ))}
          {minutes.map((m) => {
            const px = Math.round(((span - m * 60000) / span) * (w - 1))
            return (
              <g key={m}>
                <line className="lc-grid" x1={px} x2={px} y1={PAD_T} y2={PAD_T + plotH} />
                <text className="lc-xlab" x={px} y={height - 6} textAnchor={px < 16 ? 'start' : 'middle'}>{`-${m}m`}</text>
              </g>
            )
          })}
          {series.map((s) => {
            const p = paths(s.values, x, y)
            return (
              <g key={s.key}>
                {area && <path d={p.area} fill={s.color} opacity={0.1} />}
                <path d={p.line} fill="none" stroke={s.color} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
              </g>
            )
          })}
          {idx == null && series.map((s) => {
            let i = s.values.length - 1
            while (i >= 0 && s.values[i] == null) i--
            return i >= 0 && <circle key={s.key} className="lc-dot" cx={x(i)} cy={y(s.values[i])} r={4} fill={s.color} />
          })}
          {idx != null && (
            <g>
              <line className="lc-cross" x1={x(idx)} x2={x(idx)} y1={PAD_T} y2={PAD_T + plotH} />
              {series.map((s) => s.values[idx] != null &&
                <circle key={s.key} className="lc-dot" cx={x(idx)} cy={y(s.values[idx])} r={4} fill={s.color} />)}
            </g>
          )}
        </svg>
      )}
      {idx != null && (
        <div className="lc-tip" style={{ insetInlineStart: tipLeft }}>
          <div className="lc-tip-t">{clock(times[idx])}</div>
          {series.map((s) => (
            <div className="lc-tip-r" key={s.key}>
              <span className="lc-key" style={{ background: s.color }} />
              <b>{s.values[idx] == null ? '-' : fmt(s.values[idx])}</b>
              <span className="muted">{s.label.replace(/\s*[:\uFF1A]\s*$/, '')}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

/** LuCI's legend table under each graph: current value, average and peak of every series over the window */
export function ChartStats({ series, fmt, t }) {
  return (
    <div className="lc-stats">
      {series.map((s) => {
        const vs = s.values.filter((v) => v != null)
        const cur = vs.length ? vs[vs.length - 1] : null
        const avg = vs.length ? vs.reduce((a, b) => a + b, 0) / vs.length : null
        const peak = vs.length ? Math.max(...vs) : null
        const f = (v) => (v == null ? '-' : fmt(v))
        return (
          <div className="lc-srow" key={s.key}>
            <div className="lc-sname"><span className="lc-key" style={{ background: s.color }} />{s.label}</div>
            <div className="lc-sval"><b>{f(cur)}</b></div>
            <div className="lc-sval"><span className="muted">{t('Average:')}</span> {f(avg)}</div>
            <div className="lc-sval"><span className="muted">{t('Peak:')}</span> {f(peak)}</div>
          </div>
        )
      })}
    </div>
  )
}
