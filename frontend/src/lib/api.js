// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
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
  platform: () => req('/api/platform'),
  reboot: () => post('/api/reboot', {}),
  wireless: () => req('/api/wireless'),
  upnp: () => req('/api/upnp'),
  ddns: () => req('/api/ddns'),
  diag: (d) => post('/api/diag', d),
  procs: () => req('/api/procs'),
  procSignal: (pid, signal) => post('/api/procs/signal', { pid, signal }),
  dmesg: () => req('/api/dmesg'),
  fwStatus: () => req('/api/firewall/status'),
  crontab: () => req('/api/crontab'),
  saveCrontab: (text) => post('/api/crontab', { text }),
  lite: () => req('/api/lite'),
  saveLite: (c) => post('/api/lite', c),
  liteCheck: () => post('/api/lite/check', {}),
  liteInstall: () => post('/api/lite/install', {}),
  saveDdns: (l) => post('/api/ddns', l),
  updateDdns: (id) => post('/api/ddns/update', { id }),
  saveUpnp: (c) => post('/api/upnp', c),
  deleteUpnp: (m) => post('/api/upnp/delete', m),
  saveWireless: (c) => post('/api/wireless', c),
  cellular: () => req('/api/cellular'),
  cellularAct: (body) => post('/api/cellular', body),
  apns: (subId) => req('/api/cellular/apn?subId=' + subId),
  apnAct: (body) => post('/api/cellular/apn', body),
  sms: () => req('/api/sms'),
  smsAct: (body) => post('/api/sms', body),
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
  ethPortMode: (mode) => post('/api/netctl/ethport', { mode }),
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
    const blob = await r.blob()
    if (window.AndroidWrtApp?.saveFile) {
      // Inside the Lite app's WebView, which ignores blob: download links: the app saves it (PanelActivity.Bridge)
      const b64 = await new Promise((ok, fail) => {
        const fr = new FileReader()
        fr.onload = () => ok(String(fr.result).split(',')[1] || '')
        fr.onerror = () => fail(fr.error)
        fr.readAsDataURL(blob)
      })
      window.AndroidWrtApp.saveFile(name, blob.type || 'application/gzip', b64)
      return
    }
    const url = URL.createObjectURL(blob)
    const a = Object.assign(document.createElement('a'), { href: url, download: name })
    document.body.appendChild(a); a.click(); a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 10000)
  },
  logs: (name) => {
    const tok = getToken()
    return fetch('/api/logs?name=' + name, { headers: tok ? { Authorization: 'Bearer ' + tok } : {} }).then((r) => r.text())
  },
}
