// SPDX-License-Identifier: LicenseRef-AndroidWrt AND Apache-2.0
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
//
// fmtTime, fmtBytes and fmtPrefix are ported from String.prototype.format in OpenWrt LuCI
// (https://github.com/openwrt/luci, licensed under the Apache License, Version 2.0;
// Copyright Jo-Philipp Wich and OpenWrt contributors). See NOTICE.

/** LuCI '%t': seconds → "1d 2h 3m 4s" / "2h 3m 4s" */
export function fmtTime(sec) {
  let td = 0, th = 0, tm = 0
  let ts = sec || 0
  if (ts > 59) { tm = Math.floor(ts / 60); ts = ts % 60 }
  if (tm > 59) { th = Math.floor(tm / 60); tm = tm % 60 }
  if (th > 23) { td = Math.floor(th / 24); th = th % 24 }
  ts = Math.floor(ts)
  return td > 0 ? `${td}d ${th}h ${tm}m ${ts}s` : `${th}h ${tm}m ${ts}s`
}

/** LuCI '%1024.2mB': bytes → "1.23 GiB" */
export function fmtBytes(n, mf = 1024, pr = 2) {
  const units = [' ', ' K', ' M', ' G', ' T', ' P', ' E']
  let i = 0
  let val = +n || 0
  for (i = 0; i < units.length && val > mf; i++) val /= mf
  return (i ? val.toFixed(pr) + units[i] + (mf === 1024 ? 'i' : '') : val + ' ') + 'B'
}

/** LuCI '%1024.2m' without the unit: 1536 → "1.50 Ki"; values below the first step are rounded ("512 ") */
export function fmtPrefix(n, mf = 1024, pr = 2) {
  const units = ['', ' K', ' M', ' G', ' T', ' P', ' E']
  let i = 0
  let val = +n || 0
  for (i = 0; i < units.length - 1 && val > mf; i++) val /= mf
  return i ? val.toFixed(pr) + units[i] + (mf === 1024 ? 'i' : '') : Math.round(val) + ' '
}

/** Bandwidth as LuCI's realtime graph shows it: "1.50 Mibit/s (192.00 KiB/s)" */
export const fmtRate = (bytesPerSec) => `${fmtPrefix(bytesPerSec * 8)}bit/s (${fmtPrefix(bytesPerSec)}B/s)`

/**
 * Axis scale from 0 with about four clean steps (1 / 2 / 5 × 10ⁿ). base 1024 steps through Ki / Mi / Gi first,
 * so byte and bit ticks land on round binary values the way LuCI's graphs do.
 */
export function niceScale(max, { base = 1000, minTop = 0, integer = false } = {}) {
  let m = Math.max(+max || 0, minTop)
  if (!(m > 0)) m = 1
  let k = 0
  if (base > 1) while (k < 6 && m / base ** (k + 1) >= 1) k++
  const div = base > 1 ? base ** k : 1
  const raw = m / div / 4
  const p = 10 ** Math.floor(Math.log10(raw))
  const f = raw / p
  let step = (f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10) * p
  if (integer && div === 1) step = Math.max(1, Math.round(step))
  const top = Math.ceil(m / div / step - 1e-9) * step
  const ticks = []
  for (let i = 0; i * step <= top + step / 2; i++) ticks.push(i * step * div)
  return { top: top * div, ticks, div, prefix: ['', 'K', 'M', 'G', 'T', 'P', 'E'][k] + (k && base === 1024 ? 'i' : '') }
}

/** Load Average in the LuCI overview: two decimals, comma-separated */
export function fmtLoad(load) {
  return (load || []).map((v) => (+v || 0).toFixed(2)).join(', ')
}

/** Local Time in the LuCI overview: YYYY-MM-DD HH:MM:SS */
export function fmtDate(unix) {
  if (!unix) return '-'
  const d = new Date(unix * 1000)
  const p = (x) => String(x).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`
}

/** Percentage (the LuCI progress bar text is also an integer percentage) */
export function pct(a, b) {
  return b ? Math.round((a / b) * 100) : 0
}
