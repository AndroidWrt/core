// AndroidWrt frontend API client (with login auth)
const TOKEN_KEY = 'awrt_token'
export const getToken = () => localStorage.getItem(TOKEN_KEY) || ''
export const setToken = (t) => (t ? localStorage.setItem(TOKEN_KEY, t) : localStorage.removeItem(TOKEN_KEY))

// Session-expired callback (registered by App, sends the user back to the login page)
let onUnauth = () => {}
export const setUnauthHandler = (fn) => (onUnauth = fn)

/** Backend error: code is translated by the frontend, detail carries technical details */
export class ApiError extends Error {
  constructor(status, code, detail) {
    super(code || `HTTP ${status}`)
    this.status = status
    this.code = code
    this.detail = detail || ''
  }
}

async function req(path, opts = {}) {
  const headers = { ...(opts.headers || {}) }
  const tok = getToken()
  if (tok) headers['Authorization'] = 'Bearer ' + tok
  if (opts.body && !headers['Content-Type']) headers['Content-Type'] = 'application/json'
  let r
  try {
    r = await fetch(path, { ...opts, headers })
  } catch (e) {
    throw new ApiError(0, 'network', e.message)
  }
  const ct = r.headers.get('content-type') || ''
  const body = ct.includes('json') ? await r.json() : await r.text()
  if (!r.ok) {
    const code = body && typeof body === 'object' ? body.error : ''
    const err = new ApiError(r.status, code, body && typeof body === 'object' ? body.detail : '')
    // Classify by error code instead of guessing from the text
    if (code === 'unauthorized') { setToken(''); onUnauth() }
    throw err
  }
  return body
}
const post = (path, data) => req(path, { method: 'POST', body: JSON.stringify(data || {}) })

export const api = {
  ui: () => req('/api/ui'),
  system: () => req('/api/system'),
  saveSystem: (s) => post('/api/system', s),
  login: (user, pass) => post('/api/login', { user, pass }),
  logout: () => post('/api/logout', {}),
  authCheck: () => req('/api/auth/check'),
  changePassword: (d) => post('/api/password', d),
  status: () => req('/api/status'),
  sysinfo: () => req('/api/sysinfo'),
  realtime: () => req('/api/realtime'),
  conntrack: () => req('/api/realtime/conntrack'),
  getConfig: () => req('/api/config'),
  saveConfig: (c) => post('/api/config', c),
  toggle: (enabled) => post('/api/toggle', { enabled }),
  apply: () => post('/api/apply', {}),
  nodes: () => req('/api/nodes'),
  saveNode: (n) => post('/api/nodes', n),
  activateNode: (id) => post('/api/nodes/active', { id }),
  deleteNode: (id) => post('/api/nodes/delete', { id }),
  importNodes: (text, url) => post('/api/nodes/import', { text, url }),
  pingNodes: (ids) => post('/api/nodes/ping', { ids }),
  updateSubs: (id) => post('/api/subs/update', { id }),
  deleteSubNodes: (id) => post('/api/subs/delete-nodes', { id }),
  updateRules: (items, viaProxy) => post('/api/rules/update', { items, viaProxy }),
  rulesInfo: () => req('/api/rules/info'),
  netctl: () => req('/api/netctl'),
  netctlApply: (wan, execute) => post('/api/netctl/apply', { wan, execute }),
  interfaces: () => req('/api/interfaces'),
  routes: () => req('/api/routes'),
  hotspot: () => req('/api/hotspot'),
  updateCheck: (proxy) => req('/api/update/check?proxy=' + (proxy ? '1' : '0')),
  doUpdate: (component, viaProxy) => post('/api/update', { component, viaProxy }),
  firewall: () => req('/api/firewall'),
  saveFirewall: (c) => post('/api/firewall', c),
  ssh: () => req('/api/ssh'),
  saveSSH: (c) => post('/api/ssh', c),
  sshKeys: () => req('/api/ssh/keys'),
  sshKeyAdd: (key) => post('/api/ssh/keys', { action: 'add', key }),
  sshKeyDelete: (key) => post('/api/ssh/keys', { action: 'delete', key }),
  restoreCheck: (file) => req('/api/backup/check', { method: 'POST', body: file, headers: { 'Content-Type': 'application/gzip' } }),
  restoreApply: () => post('/api/backup/restore', {}),
  reset: () => post('/api/backup/reset', {}),
  /** Download a backup: fetch it with the auth header, then let the browser save it; the file name comes from Content-Disposition */
  downloadBackup: async () => {
    const tok = getToken()
    const r = await fetch('/api/backup', { headers: tok ? { Authorization: 'Bearer ' + tok } : {} })
    if (!r.ok) {
      const b = await r.json().catch(() => ({}))
      throw new ApiError(r.status, b.error, b.detail)
    }
    const name = /filename="([^"]+)"/.exec(r.headers.get('content-disposition') || '')?.[1] || 'backup.tar.gz'
    const url = URL.createObjectURL(await r.blob())
    const a = Object.assign(document.createElement('a'), { href: url, download: name })
    document.body.appendChild(a); a.click(); a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 10000)
  },
  logs: (name) => {
    const tok = getToken()
    return fetch('/api/logs?name=' + name, { headers: tok ? { Authorization: 'Bearer ' + tok } : {} }).then((r) => r.text())
  },
}
