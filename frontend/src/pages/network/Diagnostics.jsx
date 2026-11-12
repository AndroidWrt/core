// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Section } from '@/components/Form.jsx'
import { CapButton } from '@/components/Gate.jsx'
import { errorText } from '@/lib/messages'

// Mirrors LuCI "Network → Diagnostics": ping, traceroute and nslookup with their output below
function Tool({ title, tools, cap, withServer, onRun, busy }) {
  const { t } = useTranslation()
  const [host, setHost] = useState('openwrt.org')
  const [tool, setTool] = useState(tools[0].v)
  const [server, setServer] = useState('')
  const c = cap(tool)
  return (
    <div className="diag-tool">
      <div className="diag-title">{title}</div>
      <div className="combo">
        <input className="mono" value={host} onChange={(e) => setHost(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && c?.ok && onRun(tool, host, server)} />
        {tools.length > 1 && (
          <select value={tool} onChange={(e) => setTool(e.target.value)}>
            {tools.map((x) => <option key={x.v} value={x.v}>{x.label}</option>)}
          </select>
        )}
        {withServer && <input className="mono" value={server} placeholder={t('DNS server (optional)')} onChange={(e) => setServer(e.target.value)} />}
        <CapButton cap={c} className="btn sec" disabled={busy || !host.trim()} onClick={() => onRun(tool, host, server)}>{title}</CapButton>
      </div>
    </div>
  )
}

export default function Diagnostics() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [out, setOut] = useState('')
  const [busy, setBusy] = useState(false)
  const caps = status?.caps || {}
  const run = async (tool, host, server) => {
    setBusy(true)
    setOut(t('Collecting data...'))
    try { setOut((await api.diag({ tool, host: host.trim(), server })).output) } catch (e) { setOut(''); toast(errorText(t, e), 'err') }
    setBusy(false)
  }
  return (
    <>
      <Section title={t('Diagnostics')} sub={t('Check the connection and name resolution to other hosts from this device.')}>
        <div className="diag-grid">
          <Tool title={t('Ping')} busy={busy} onRun={run} cap={(v) => caps[v]} tools={[{ v: 'ping', label: 'IPv4' }, { v: 'ping6', label: 'IPv6' }]} />
          <Tool title={t('Traceroute')} busy={busy} onRun={run} cap={(v) => caps.traceroute} tools={[{ v: 'traceroute', label: 'IPv4' }, { v: 'traceroute6', label: 'IPv6' }]} />
          <Tool title={t('Nslookup')} busy={busy} onRun={run} cap={() => ({ ok: true })} withServer tools={[{ v: 'nslookup', label: '' }]} />
        </div>
      </Section>
      {out && <pre className="log">{out}</pre>}
    </>
  )
}
