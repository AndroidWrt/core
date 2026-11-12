// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { TbArrowUp, TbArrowDown } from 'react-icons/tb'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import Tabs from '@/components/Tabs.jsx'
import Table from '@/components/Table.jsx'
import Gate from '@/components/Gate.jsx'
import RichText from '@/components/RichText.jsx'
import { printf } from '@/lib/i18n'
import { fmtTime } from '@/lib/format'
import { errorText, resultText } from '@/lib/messages'

// Mirrors luci-app-upnp ("Services → UPnP IGD & PCP"): active port maps, service settings and the access control list
const PROTOS = '<abbr title="UPnP Internet Gateway Device (Control Protocol)">UPnP IGD</abbr>, <abbr title="Port Control Protocol">PCP</abbr>, <abbr title="NAT Port Mapping Protocol">NAT-PMP</abbr>'

function AclTable({ rules, onChange }) {
  const { t } = useTranslation()
  const set = (i, k, v) => onChange(rules.map((r, j) => (j === i ? { ...r, [k]: v } : r)))
  const move = (i, d) => {
    const l = [...rules]; const j = i + d
    if (j < 0 || j >= l.length) return
    ;[l[i], l[j]] = [l[j], l[i]]
    onChange(l)
  }
  const cell = (i, k, ph) => <input className="mono" value={rules[i][k]} placeholder={ph} onChange={(e) => set(i, k, e.target.value)} />
  return (
    <div className="acl-table"><Table rows={rules} rowKey={(r, i) => i} empty={t('No entries available')} cols={[
      { title: t('Comment'), render: (r) => cell(rules.indexOf(r), 'comment') },
      { title: t('Client Address'), render: (r) => cell(rules.indexOf(r), 'intAddr', '0.0.0.0/0') },
      { title: t('Client Port'), render: (r) => cell(rules.indexOf(r), 'intPorts', '1024-65535') },
      { title: t('External Port'), render: (r) => cell(rules.indexOf(r), 'extPorts', '1024-65535') },
      { title: t('Action'), render: (r) => (
        <select value={r.action} onChange={(e) => set(rules.indexOf(r), 'action', e.target.value)}>
          <option value="allow">{t('Allow')}</option><option value="deny">{t('Deny')}</option>
        </select>) },
      { title: '', end: true, render: (r) => {
        const i = rules.indexOf(r)
        return (
          <span className="row-actions nowrap">
            <button className="iconbtn sm" title="↑" disabled={i === 0} onClick={() => move(i, -1)}><TbArrowUp size={15} /></button>
            <button className="iconbtn sm" title="↓" disabled={i === rules.length - 1} onClick={() => move(i, 1)}><TbArrowDown size={15} /></button>
            <button className="btn ghost sm" onClick={() => onChange(rules.filter((_, j) => j !== i))}>{t('Delete')}</button>
          </span>)
      } },
    ]} /></div>
  )
}

export default function Upnp() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [d, setD] = useState(null)
  const [cfg, setCfg] = useState(null)
  const load = (keepForm) => api.upnp().then((x) => { setD(x); if (!keepForm) setCfg(x.config) }).catch((e) => toast(errorText(t, e), 'err'))
  useEffect(() => {
    load(false)
    const tm = setInterval(() => load(true), 5000)
    return () => clearInterval(tm)
  }, [])
  if (!cfg) return <div className="muted">{t('Loading view…')}</div>
  const set = (k) => (v) => setCfg({ ...cfg, [k]: v })
  const save = async () => {
    try { toast(resultText(t, await api.saveUpnp(cfg)), 'ok') } catch (e) { toast(errorText(t, e), 'err') }
    load(false)
  }
  const del = async (m) => {
    try { await api.deleteUpnp(m ? { proto: m.proto, extPort: m.extPort } : { all: true }) } catch (e) { toast(errorText(t, e), 'err') }
    load(true)
  }
  const now = Date.now() / 1000
  const maps = d.maps || []

  const setup = () => (
    <>
      <Check label={t('Start service')} desc={t('Start autonomous port mapping service')} checked={cfg.enabled} onChange={set('enabled')} />
      <Check label={t('Enable UPnP IGD protocol')} checked={cfg.enableUpnp} onChange={set('enableUpnp')} />
      <Check label={t('Enable PCP/NAT-PMP protocols')} checked={cfg.enableNatpmp} onChange={set('enableNatpmp')} />
      <Check label={t('Allow private IPv4')} desc={t('Enable forwarding for private/reserved IPv4 address')} checked={cfg.allowPrivate} onChange={set('allowPrivate')} />
    </>
  )
  const advanced = () => (
    <>
      <Check label={t('Enable secure mode')} desc={t('Allow adding port maps for requesting IP addresses only')} checked={cfg.secureMode} onChange={set('secureMode')} />
      <Field label={t('Notify interval')} desc={<RichText s={printf(t('A 900s interval will result in %s notifications with the minimum max-age of 1800s'), '<abbr title="Simple Service Discovery Protocol">SSDP</abbr>')} />}>
        <input type="number" min={10} value={cfg.notifyInterval} onChange={(e) => set('notifyInterval')(+e.target.value)} />
      </Field>
      <Field label={t('SOAP/HTTP port')}><input type="number" min={1} max={65535} value={cfg.port} onChange={(e) => set('port')(+e.target.value)} /></Field>
      <Field label={t('Device UUID')}><div className="cbi-static mono">{cfg.uuid}</div></Field>
    </>
  )

  return (
    <Gate cap={status?.caps?.upnp}>
      <p className="pagedesc"><RichText s={printf(t('The %s protocols allow clients on the local network to configure port maps/forwards on the router autonomously.'), PROTOS)} /></p>
      {d.private && !cfg.allowPrivate && cfg.enabled &&
        <p className="warnbox">{t('The uplink address {{ip}} is private (carrier-grade NAT), so port maps cannot be reached from the Internet and new ones are refused.', { ip: d.externalIp })}</p>}
      {d.error && <p className="warnbox">{d.error}</p>}

      <Section title={t('Active Service Port Maps')} sub={d.externalIp ? `${t('External IP address')}: ${d.externalIp}` : null}
        extra={maps.length > 0 && <button className="btn ghost sm" onClick={() => del(null)}>{t('Delete all')}</button>}>
        <Table rows={maps} rowKey={(m) => m.proto + m.extPort} empty={t('There are no active port maps.')} cols={[
          { title: t('Client Name'), render: (m) => m.host || t('Unknown') },
          { title: t('Client Address'), mono: true, render: (m) => m.intIp },
          { title: t('Client Port'), render: (m) => m.intPort },
          { title: t('External Port'), render: (m) => m.extPort },
          { title: t('Protocol'), render: (m) => m.proto.toUpperCase() },
          { title: t('Expires'), render: (m) => (m.expires ? fmtTime(Math.max(0, m.expires - now)) : '-') },
          { title: t('Description'), render: (m) => <span className="muted small">{m.desc || '-'}</span> },
          { title: '', end: true, render: (m) => <button className="btn ghost sm" onClick={() => del(m)}>{t('Delete')}</button> },
        ]} />
      </Section>

      <Section title={t('Service Settings')}>
        <Tabs tabs={[
          { id: 'setup', title: t('Service Setup'), render: setup },
          { id: 'advanced', title: t('Advanced Settings'), render: advanced },
        ]} />
      </Section>

      <Section title={t('Service Access Control List')} sub={t('ACL specify which client addresses and ports can be mapped, IPv6 always allowed.')}
        extra={<button className="btn sm" onClick={() => set('rules')([...(cfg.rules || []), { action: 'allow', extPorts: '1024-65535', intAddr: '0.0.0.0/0', intPorts: '1024-65535', comment: '' }])}>{t('Add')}</button>}>
        <AclTable rules={cfg.rules || []} onChange={set('rules')} />
      </Section>
      <Actions><button className="btn" onClick={save}>{t('Save & Apply')}</button></Actions>
    </Gate>
  )
}
