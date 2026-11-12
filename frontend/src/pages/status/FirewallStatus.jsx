// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import Tabs from '@/components/Tabs.jsx'
import Gate from '@/components/Gate.jsx'
import { Section } from '@/components/Form.jsx'

// Mirrors LuCI "Status → Firewall": the live iptables tables with packet / byte counters.
// Android installs dozens of its own chains (netd, tethering), so by default only AndroidWrt's chains are listed.
const OWN = /^(AWRT_|REBORN)/

// splitChains turns `iptables -L -n -v -x` output into [{ name, head, rules }]
function splitChains(text) {
  const out = []
  let cur = null
  for (const line of (text || '').split('\n')) {
    const m = line.match(/^Chain (\S+) (.*)$/)
    if (m) { cur = { name: m[1], head: m[2], lines: [] }; out.push(cur); continue }
    if (cur && line.trim() && !/^\s*pkts\s+bytes/.test(line)) cur.lines.push(line)
  }
  return out
}

function TableView({ text, ownOnly, showEmpty }) {
  const { t } = useTranslation()
  const chains = splitChains(text).filter((c) => (!ownOnly || OWN.test(c.name) || c.lines.some((l) => OWN.test(l.trim().split(/\s+/)[2] || ''))) && (showEmpty || c.lines.length))
  if (!chains.length) return <p className="muted">{t('No entries available')}</p>
  return chains.map((c) => (
    <div key={c.name} className="fw-chain">
      <div className="fw-chain-h"><b className="mono">{c.name}</b> <span className="muted small">{c.head}</span></div>
      {c.lines.length > 0 && <pre className="log">{'    pkts      bytes target     prot opt in     out     source               destination\n' + c.lines.join('\n')}</pre>}
    </div>
  ))
}

export default function FirewallStatus() {
  const { t } = useTranslation()
  const { status } = useOutletContext()
  const cap = status?.caps?.firewall
  const [d, setD] = useState(null)
  const [ownOnly, setOwnOnly] = useState(true)
  const [showEmpty, setShowEmpty] = useState(false)
  const load = () => api.fwStatus().then(setD).catch(() => setD({}))
  useEffect(() => { if (cap?.ok) load() }, [cap?.ok])
  const family = (fam) => () => (
    <>
      {['filter', 'nat', 'mangle', 'raw'].filter((tb) => d?.[`${fam}/${tb}`] !== undefined).map((tb) => (
        <Section key={tb} title={`${t('Table')}: ${tb}`}>
          <TableView text={d[`${fam}/${tb}`]} ownOnly={ownOnly} showEmpty={showEmpty} />
        </Section>
      ))}
    </>
  )
  return (
    <Gate cap={cap}>
      <div className="toolbar">
        <label className="check"><input type="checkbox" checked={ownOnly} onChange={(e) => setOwnOnly(e.target.checked)} /> {t('Only AndroidWrt chains')}</label>
        <button className="btn sec sm" onClick={() => setShowEmpty(!showEmpty)}>{showEmpty ? t('Hide empty chains') : t('Show empty chains')}</button>
        <button className="btn sec sm" onClick={load}>{t('Reload')}</button>
      </div>
      {d ? (
        <Tabs tabs={[
          { id: 'v4', title: t('IPv4 Firewall'), render: family('ipv4') },
          { id: 'v6', title: t('IPv6 Firewall'), render: family('ipv6') },
        ]} />
      ) : <div className="muted">{t('Loading view…')}</div>}
    </Gate>
  )
}
