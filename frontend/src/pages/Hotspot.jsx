import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { Section } from '../components/Form.jsx'
import Table from '../components/Table.jsx'

// Mirrors the LuCI "Network → Wireless" overview + associated stations
export default function Wireless() {
  const { t } = useTranslation()
  const { status } = useOutletContext()
  const [h, setH] = useState(null)
  useEffect(() => {
    const load = () => api.hotspot().then(setH).catch(() => {})
    load(); const tm = setInterval(load, 4000); return () => clearInterval(tm)
  }, [])
  const clients = status?.clients || []
  if (!h) return <div className="muted">{t('Loading view…')}</div>

  return (
    <>
      <Section title={t('Wireless Overview')}>
        <table className="kv">
          <tbody>
            <tr><td>{t('Mode')}</td><td>{t('Access Point')}</td></tr>
            <tr><td>{t('Status')}</td><td><span className={'pill ' + (h.active ? 'on' : 'off')}>{h.active ? t('Enabled') : t('Disabled')}</span></td></tr>
            <tr><td>{t('SSID')}</td><td>{h.ssid || '-'}</td></tr>
            <tr><td>{t('Interface')}</td><td className="mono">{h.iface || '-'}</td></tr>
            <tr><td>{t('IPv4 address')}</td><td className="mono">{h.addr || '-'}</td></tr>
          </tbody>
        </table>
        <p className="cbi-desc">{t('SSID, password and band are managed by Android. Change them in the system settings; this page shows the status and connected stations.')}</p>
      </Section>

      <Section title={t('Associated Stations')} sub={String(clients.length)}>
        <Table rows={clients} rowKey={(c) => c.mac} empty={t('No information available')} cols={[
          { title: t('Hostname'), render: (c) => c.name || '?' },
          { title: t('IPv4 address'), mono: true, render: (c) => c.ip },
          { title: t('MAC address'), mono: true, render: (c) => c.mac },
        ]} />
      </Section>
    </>
  )
}
