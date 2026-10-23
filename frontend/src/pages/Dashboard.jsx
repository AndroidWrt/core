import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { fmtTime, fmtBytes, fmtLoad, fmtDate, pct } from '../format'
import Table from '../components/Table.jsx'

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

export default function Overview() {
  const { t } = useTranslation()
  const { status: s } = useOutletContext()
  const [si, setSi] = useState(null)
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

      <div className="card">
        <h3>{t('Network')}</h3>
        <KV rows={[
          [t('IPv4 Upstream'), s.uplinkIface ? <span className="pill on">{t('Connected')}</span> : <span className="pill off">{t('Not connected')}</span>],
          [t('Device'), s.uplinkIface || '-'],
          [t('Address'), s.uplinkAddr || '-'],
        ]} />
      </div>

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
