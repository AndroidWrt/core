// Number formatting, ported verbatim from String.prototype.format in LuCI's cbi.js so the output matches OpenWrt.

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
