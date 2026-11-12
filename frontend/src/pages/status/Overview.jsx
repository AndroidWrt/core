// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { usePlatform } from '@/lib/hooks'
import { N_ } from '@/lib/i18n'
import { fmtTime, fmtBytes, fmtLoad, fmtDate, pct } from '@/lib/format'
import Table from '@/components/Table.jsx'
import Gate from '@/components/Gate.jsx'
import { Bars, rsrpQuality } from '@/pages/network/Cellular.jsx'

// Mirrors LuCI "Status → Overview": System / Memory / Network / Active DHCPv4 Leases
function KV({ rows }) {
  return (
    <table className="kv">
      <tbody>{rows.map(([k, v]) => <tr key={k}><td>{k}</td><td>{v ?? '-'}</td></tr>)}</tbody>
    </table>
  )
}

function Bar({ label, used, total }) {
  const p = pct(used, total)
  return (
    <div className="barrow">
      <div className="barlabel">{label}</div>
      <div className="bar"><div style={{ width: p + '%' }} /><span>{fmtBytes(used)} / {fmtBytes(total)} ({p}%)</span></div>
    </div>
  )
}

// Battery states as the kernel / BatteryManager report them
const BAT_STATUS = { Charging: N_('Charging'), Discharging: N_('Discharging'), Full: N_('Full'), 'Not charging': N_('Not charging'), Unknown: N_('Unknown') }
const BAT_PLUG = { ac: N_('AC adapter'), usb: 'USB', wireless: N_('Wireless charger') }

function BatteryCard({ t, b, cap }) {
  const v = b || {}
  return (
    <div className="card">
      <h3>{t('Battery')}</h3>
      <Gate cap={cap}>
        <div className="barrow">
          <div className="barlabel">{t('Level')}</div>
          <div className="bar"><div style={{ width: (v.level || 0) + '%' }} /><span>{v.level ?? '-'}%</span></div>
        </div>
        <KV rows={[
          [t('Status'), v.status ? t(BAT_STATUS[v.status] || v.status) : '-'],
          [t('Power source'), v.plugged ? t(BAT_PLUG[v.plugged]) : t('Battery')],
          [t('Temperature'), v.temp ? `${v.temp.toFixed(1)} °C` : '-'],
          [t('Voltage'), v.voltage ? `${(v.voltage / 1000).toFixed(2)} V` : '-'],
        ]} />
      </Gate>
    </div>
  )
}

function CellularCard({ t, c, cap }) {
  const v = c || {}
  const rsrp = v.nr?.rsrp ?? v.lte?.rsrp
  const q = rsrpQuality(rsrp)
  return (
    <div className="card">
      <div className="card-h">
        <h3>{t('Cellular Network')}</h3>
        {q && <div className="card-x"><Bars level={v.level} /><span className={'pill ' + q.cls}>{t(q.k)}</span></div>}
      </div>
      <Gate cap={cap}>
        <KV rows={[
          [t('Operator'), v.operator || '-'],
          [t('Network'), v.network ? `${v.network}${v.registered ? '' : ` · ${t('Not connected')}`}` : '-'],
          [t('Signal'), rsrp != null ? `${rsrp} dBm` : '-'],
          [t('Mobile Data'), v.data ? `↓ ${fmtBytes(v.data.rx)} · ↑ ${fmtBytes(v.data.tx)}` : '-'],
        ]} />
      </Gate>
    </div>
  )
}

export default function Overview() {
  const { t } = useTranslation()
  const { status: s } = useOutletContext()
  const [si, setSi] = useState(null)
  const plat = usePlatform()
  useEffect(() => {
    const load = () => api.sysinfo().then(setSi).catch(() => {})
    load(); const tm = setInterval(load, 5000); return () => clearInterval(tm)
  }, [])
  if (!s || !si) return <div className="muted">{t('Loading view…')}</div>
  const leases = s.clients || []
  const m = si.mem

  return (
    <>
      <div className="card">
        <div className="card-h">
          <h3>{t('System')}</h3>
          <div className="card-x">
            <span className={'pill ' + (s.root ? 'on' : 'warn')}>{s.root ? t('Root') : t('No root')}</span>
          </div>
        </div>
        <KV rows={[
          [t('Hostname'), si.hostname],
          [t('Model'), si.model],
          [t('Architecture'), si.architecture],
          [t('Target Platform'), si.targetPlatform],
          [t('Firmware Version'), `${si.firmware} · ${si.android.split(' / ')[0]}`],
          [t('Kernel Version'), si.kernel],
          [t('Local Time'), fmtDate(si.localTime)],
          [t('Uptime'), fmtTime(si.uptime)],
          [t('Load Average'), fmtLoad(si.load)],
        ]} />
      </div>

      <div className="card">
        <h3>{t('Memory')}</h3>
        <Bar label={t('Total Available')} used={m.available} total={m.total} />
        <Bar label={t('Used')} used={m.total - m.available} total={m.total} />
        <Bar label={t('Buffered')} used={m.buffered} total={m.total} />
        <Bar label={t('Cached')} used={m.cached} total={m.total} />
      </div>

      <div className="card">
        <h3>{t('Storage')}</h3>
        <Bar label="/data" used={si.storage.used} total={si.storage.total} />
      </div>

      <BatteryCard t={t} b={plat?.battery} cap={s.caps?.battery} />

      <div className="card">
        <h3>{t('Network')}</h3>
        <KV rows={[
          [t('IPv4 Upstream'), s.uplinkIface ? <span className="pill on">{t('Connected')}</span> : <span className="pill off">{t('Not connected')}</span>],
          [t('Device'), s.uplinkIface || '-'],
          [t('Address'), s.uplinkAddr || '-'],
        ]} />
      </div>

      <CellularCard t={t} c={plat?.cellular} cap={s.caps?.cellular} />

      <div className="card">
        <h3>{t('Active DHCPv4 Leases')}</h3>
        <Table rows={leases} rowKey={(c) => c.mac} empty={t('No active leases found')} cols={[
          { title: t('Hostname'), render: (c) => c.name || '?' },
          { title: t('IPv4 address'), mono: true, render: (c) => c.ip },
          { title: t('MAC address'), mono: true, render: (c) => c.mac },
          { title: t('Remaining time'), render: () => '-' },
        ]} />
      </div>

      <div className="card">
        <h3>{t('Services')}</h3>
        <table className="kv">
          <tbody>
            <tr>
              <td>{t('Proxy')}</td>
              <td><span className={'pill ' + (s.xray.running ? 'on' : 'off')}>{s.xray.running ? t('Running') : t('Stopped')}</span>
                {s.xray.running && <span className="muted"> · {fmtTime(s.xray.uptime)} · {s.activeNode || t('No node selected')}</span>}</td>
            </tr>
            <tr>
              <td>{t('SmartDNS')}</td>
              <td><span className={'pill ' + (s.smartdns.running ? 'on' : 'off')}>{s.smartdns.running ? t('Running') : t('Stopped')}</span>
                {s.smartdns.running && <span className="muted"> · {fmtTime(s.smartdns.uptime)}</span>}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </>
  )
}
