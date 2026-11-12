// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { printf } from '@/lib/i18n'
import { fmtBytes, fmtRate } from '@/lib/format'
import Tabs from '@/components/Tabs.jsx'
import Table from '@/components/Table.jsx'
import { Section } from '@/components/Form.jsx'
import LineChart, { ChartStats } from '@/components/LineChart.jsx'

// Mirrors LuCI "Status → Realtime Graphs": Load / Bandwidth / Connections.
// rebornd samples every 3 seconds only while this page is open, so the graphs fill in from the right after it opens.
const COLORS = ['var(--series-1)', 'var(--series-2)', 'var(--series-3)']
const POLL_MS = 3000

function Window({ d }) {
  const { t } = useTranslation()
  return <p className="lc-window">{printf(t('(%d minute window, %d second interval)'), d.window / 60, d.step)}</p>
}

// fmt formats tooltip values (one line); fmtStat, when given, formats the values in the table below the graph
function Graph({ d, series, fmt, fmtStat, fmtAxis, scale, area, label }) {
  const { t } = useTranslation()
  if (!d.time?.length) return <div className="lchart-empty muted">{t('Collecting data...')}</div>
  return (
    <>
      <LineChart series={series} times={d.time} windowSec={d.window} scale={scale} fmt={fmt} fmtAxis={fmtAxis} area={area} label={label} />
      <Window d={d} />
      <ChartStats series={series} fmt={fmtStat || fmt} t={t} />
    </>
  )
}

// Like LuCI's rate(n, true): bit/s on the first line, B/s below it
const rateStat = (bits) => {
  const [b, B] = fmtRate(bits / 8).split(' (')
  return <>{b}<br /><span className="muted small">({B}</span></>
}

const axisRate = (v, sc) => `${+(v / sc.div).toFixed(2)} ${sc.prefix}bit/s`
const axisNum = (v) => `${+v.toFixed(2)}`

function LoadTab({ d }) {
  const { t } = useTranslation()
  const series = [t('1 Minute Load:'), t('5 Minute Load:'), t('15 Minute Load:')].map((label, i) => ({
    key: 'l' + i, label, color: COLORS[i], values: (d.load || []).map((l) => l[i]),
  }))
  return (
    <Section title={t('System load')} sub={t('Load Average is a metric that is used by Linux to keep track of system resources.')}>
      <Graph d={d} series={series} fmt={(v) => v.toFixed(2)} fmtAxis={axisNum} scale={{ base: 1, minTop: 1 }} label={t('System load')} />
    </Section>
  )
}

// Interfaces worth graphing first: the uplink, then the hotspot, then everything else by name
const ORDER = { wifi: 1, cellular: 2, ethernet: 3, usb: 4, ap: 5, vpn: 6, other: 7 }

function BandwidthTab({ d, uplink }) {
  const { t } = useTranslation()
  const names = Object.keys(d.ifaces || {}).sort((a, b) =>
    (b === uplink) - (a === uplink) || (ORDER[d.ifaces[a].type] || 9) - (ORDER[d.ifaces[b].type] || 9) || a.localeCompare(b))
  const [sel, setSel] = useState('')
  const cur = names.includes(sel) ? sel : names[0]
  const ifc = cur && d.ifaces[cur]
  const bits = (vs) => (vs || []).map((v) => (v == null ? null : v * 8))
  const series = ifc ? [
    { key: 'rx', label: t('Inbound:'), color: COLORS[0], values: bits(ifc.rx) },
    { key: 'tx', label: t('Outbound:'), color: COLORS[1], values: bits(ifc.tx) },
  ] : []
  return (
    <Section title={t('Bandwidth')} sub={t('This page displays the bandwidth used for all available physical interfaces.')}
      extra={names.length > 0 && (
        <select className="lc-ifsel" value={cur} aria-label={t('Interface')} onChange={(e) => setSel(e.target.value)}>
          {names.map((n) => <option key={n} value={n}>{n}</option>)}
        </select>
      )}>
      {ifc
        ? <Graph d={d} series={series} fmt={(v) => fmtRate(v / 8)} fmtStat={rateStat} fmtAxis={axisRate} scale={{ base: 1024, minTop: 1024 }} area label={`${t('Bandwidth')} ${cur}`} />
        : <div className="lchart-empty muted">{d.time?.length ? t('No information available') : t('Collecting data...')}</div>}
    </Section>
  )
}

const hostPort = (addr, port) => (port ? (addr.includes(':') ? `[${addr}]:${port}` : `${addr}:${port}`) : addr)

function ConnectionsTab({ d }) {
  const { t } = useTranslation()
  const [list, setList] = useState(null)
  useEffect(() => {
    let alive = true
    const load = () => api.conntrack().then((x) => alive && setList(x)).catch(() => {})
    load()
    const tm = setInterval(load, POLL_MS)
    return () => { alive = false; clearInterval(tm) }
  }, [])
  const conn = d.conn || []
  const available = conn.some((c) => c != null)
  // LuCI order: UDP, TCP, Other (the backend sends tcp, udp, other)
  const series = [[t('UDP:'), 1], [t('TCP:'), 0], [t('Other:'), 2]].map(([label, j], i) => ({
    key: 'c' + j, label, color: COLORS[i], values: conn.map((c) => (c ? c[j] : null)),
  }))
  const rows = list?.list || []
  return (
    <>
      <Section title={t('Connections')} sub={t('This page displays the active connections via this device.')}>
        {available || !d.time?.length
          ? <Graph d={d} series={series} fmt={(v) => String(Math.round(v))} fmtAxis={axisNum} scale={{ minTop: 10, integer: true }} label={t('Connections')} />
          : <div className="lchart-empty muted">{t('No information available')}</div>}
      </Section>
      <Section title={t('Active Connections')}
        sub={list && list.total > rows.length ? printf(t('Showing the %d connections with the most traffic out of %d.'), rows.length, list.total) : null}>
        <Table rows={rows} rowKey={(c, i) => i} empty={list ? t('No information available') : t('Collecting data...')} cols={[
          { title: t('Network'), render: (c) => (c.family === 'ipv6' ? 'IPv6' : 'IPv4') },
          { title: t('Protocol'), render: (c) => c.proto.toUpperCase() },
          { title: t('Source'), mono: true, render: (c) => hostPort(c.src, c.sport) },
          { title: t('Destination'), mono: true, render: (c) => hostPort(c.dst, c.dport) },
          { title: t('Transfer'), end: true, render: (c) => `${fmtBytes(c.bytes)} (${c.packets} ${t('Pkts.')})` },
        ]} />
      </Section>
    </>
  )
}

export default function Realtime() {
  const { t } = useTranslation()
  const { status } = useOutletContext()
  const [d, setD] = useState(null)
  const [tab, setTab] = useState('load')
  useEffect(() => {
    let alive = true
    const load = () => api.realtime().then((x) => alive && setD(x)).catch(() => {})
    load()
    const tm = setInterval(load, POLL_MS)
    return () => { alive = false; clearInterval(tm) }
  }, [])
  if (!d) return <div className="muted">{t('Loading view…')}</div>
  return (
    <Tabs initial={tab} onChange={setTab} tabs={[
      { id: 'load', title: t('Load'), render: () => <LoadTab d={d} /> },
      { id: 'bandwidth', title: t('Bandwidth'), render: () => <BandwidthTab d={d} uplink={status?.uplinkIface} /> },
      { id: 'connections', title: t('Connections'), render: () => <ConnectionsTab d={d} /> },
    ]} />
  )
}
