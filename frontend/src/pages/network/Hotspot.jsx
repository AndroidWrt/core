// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import Table from '@/components/Table.jsx'
import Gate, { CapButton } from '@/components/Gate.jsx'
import RichText from '@/components/RichText.jsx'
import { ListBox } from '@/components/Form.jsx'
import { errorText, resultText } from '@/lib/messages'
import { N_ } from '@/lib/i18n'

// Mirrors LuCI "Network → Wireless": overview, the access point's settings and the associated stations.
// The settings are Android's SoftAP configuration, changed through the AndroidWrt Lite app; without it the form stays greyed out.
const SECURITY = [
  { v: 'open', label: N_('No Encryption'), tr: true },
  { v: 'wpa2', label: 'WPA2-PSK' },
  { v: 'wpa3', label: 'WPA3-SAE' },
  { v: 'wpa3-transition', label: 'WPA2-PSK/WPA3-SAE' },
]
const BAND_LABEL = { '2g': '2.4 GHz', '5g': '5 GHz', '6g': '6 GHz' }

// The band choices of this device (cfg.caps from the Lite app): each supported band, "auto" when there is a choice,
// and both at once where Android runs a bridged access point (12+, driver support). Without caps, every single band.
function bandOptions(caps, current) {
  const bands = caps?.bands?.length ? caps.bands : ['2g', '5g', '6g']
  const opts = bands.length > 1 ? [{ v: 'any', label: N_('auto'), tr: true }] : []
  bands.forEach((b) => opts.push({ v: b, label: BAND_LABEL[b] || b }))
  if (caps?.dual) opts.push({ v: 'dual', label: N_('2.4 GHz and 5 GHz at the same time'), tr: true })
  if (current && !opts.some((o) => o.v === current)) opts.push({ v: current, label: BAND_LABEL[current] || current })
  return opts
}

function ApForm({ cap, cfg, setCfg, onSave }) {
  const { t } = useTranslation()
  const f = cfg || { ssid: '', passphrase: '', security: 'wpa2', band: 'any', channel: 0, channels: {}, hidden: false, maxClients: 0, autoShutdown: false, blocked: [] }
  const caps = cfg?.caps
  const set = (k) => (v) => setCfg({ ...f, [k]: v })
  const valid = f.ssid.length > 0 && (f.security === 'open' || (f.passphrase.length >= 8 && f.passphrase.length <= 63))
  return (
    <Gate cap={cap}>
      <Section title={t('Wireless Security')}>
        <Field label={<RichText s={t('<abbr title="Extended Service Set Identifier">ESSID</abbr>')} />}>
          <input value={f.ssid} maxLength={32} onChange={(e) => set('ssid')(e.target.value)} />
        </Field>
        <Field label={t('Encryption')}>
          <select value={f.security} onChange={(e) => set('security')(e.target.value)}>
            {SECURITY.map((s) => <option key={s.v} value={s.v}>{s.tr ? t(s.label) : s.label}</option>)}
          </select>
        </Field>
        {f.security !== 'open' && (
          <Field label={t('Key')}>
            <input type="password" autoComplete="new-password" value={f.passphrase} maxLength={63} onChange={(e) => set('passphrase')(e.target.value)} />
          </Field>
        )}
        <Field label={t('Band')}
          desc={caps && !caps.dual && caps.bands?.length > 1 ? t('This device runs the hotspot on one band at a time.') : null}>
          <select value={f.band} onChange={(e) => set('band')(e.target.value)}>
            {bandOptions(caps, f.band).map((b) => <option key={b.v} value={b.v}>{b.tr ? t(b.label) : b.label}</option>)}
          </select>
        </Field>
        {f.band === 'dual' ? (
          <>
            {['2g', '5g'].map((b) => (
              <Field key={b} label={`${t('Channel')} · ${BAND_LABEL[b]}`}>
                <input type="number" min={0} value={f.channels?.[b] || ''} placeholder={t('auto')}
                  onChange={(e) => set('channels')({ ...(f.channels || {}), [b]: +e.target.value || 0 })} />
              </Field>
            ))}
            <p className="cbi-desc">{t('Both bands share the network name and the password: Android cannot set them per band.')}</p>
          </>
        ) : (
          <Field label={t('Channel')}>
            <input type="number" min={0} value={f.channel || ''} placeholder={t('auto')} onChange={(e) => set('channel')(+e.target.value || 0)} />
          </Field>
        )}
        <Check label={<RichText s={t('Hide <abbr title="Extended Service Set Identifier">ESSID</abbr>')} />} checked={f.hidden} onChange={set('hidden')} />
        <Field label={t('Maximum number of clients')}>
          <input type="number" min={0} value={f.maxClients || ''} placeholder={t('unlimited')} onChange={(e) => set('maxClients')(+e.target.value || 0)} />
        </Field>
        <Check label={t('Turn off when idle')} desc={t('Android turns the hotspot off after a while without connected clients.')}
          checked={f.autoShutdown} onChange={set('autoShutdown')} />
        <Field label={t('MAC-Filter')} desc={t('Allow all except listed')}>
          <ListBox rows={3} className="short" value={f.blocked} onChange={set('blocked')} placeholder="aa:bb:cc:dd:ee:ff" />
        </Field>
        <p className="cbi-desc">{t('Changing the ESSID, encryption or band restarts the hotspot, so connected clients drop and reconnect.')}</p>
      </Section>
      <Actions><button className="btn" disabled={!valid} onClick={() => onSave(f)}>{t('Save & Apply')}</button></Actions>
    </Gate>
  )
}

export default function Wireless() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const cap = status?.caps?.hotspotSet
  const [h, setH] = useState(null)
  const [cfg, setCfg] = useState(null)
  useEffect(() => {
    const load = () => api.hotspot().then(setH).catch(() => {})
    load(); const tm = setInterval(load, 4000); return () => clearInterval(tm)
  }, [])
  const loadCfg = () => api.wireless().then(setCfg).catch((e) => toast(errorText(t, e), 'err'))
  useEffect(() => { if (cap?.ok) loadCfg() }, [cap?.ok])
  const save = async (next) => {
    try { toast(resultText(t, await api.saveWireless(next)), 'ok') } catch (e) { toast(errorText(t, e), 'err') }
    loadCfg()
  }
  const block = (mac) => cfg && save({ ...cfg, blocked: [...(cfg.blocked || []).filter((m) => m !== mac), mac] })
  const clients = status?.clients || []
  if (!h) return <div className="muted">{t('Loading view…')}</div>

  return (
    <>
      <Section title={t('Wireless Overview')}>
        <table className="kv">
          <tbody>
            <tr><td>{t('Mode')}</td><td>{t('Access Point')}</td></tr>
            <tr><td>{t('Status')}</td><td><span className={'pill ' + (h.active ? 'on' : 'off')}>{h.active ? t('Enabled') : t('Disabled')}</span></td></tr>
            <tr><td>{t('SSID')}</td><td>{cfg?.ssid || h.ssid || '-'}</td></tr>
            <tr><td>{t('Interface')}</td><td className="mono">{h.iface || '-'}</td></tr>
            <tr><td>{t('IPv4 address')}</td><td className="mono">{h.addr || '-'}</td></tr>
          </tbody>
        </table>
      </Section>

      <ApForm cap={cap} cfg={cfg} setCfg={setCfg} onSave={save} />

      <Section title={t('Associated Stations')} sub={String(clients.length)}>
        <Table rows={clients} rowKey={(c) => c.mac} empty={t('No information available')} cols={[
          { title: t('Hostname'), render: (c) => c.name || '?' },
          { title: t('IPv4 address'), mono: true, render: (c) => c.ip },
          { title: t('MAC address'), mono: true, render: (c) => c.mac },
          { title: '', end: true, render: (c) => (
            <CapButton cap={cap} className="btn ghost sm" disabled={!cfg} onClick={() => block(c.mac)}>{t('Block')}</CapButton>) },
        ]} />
      </Section>
    </>
  )
}
