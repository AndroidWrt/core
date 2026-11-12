// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import Tabs from '@/components/Tabs.jsx'
import Table from '@/components/Table.jsx'
import { N_ } from '@/lib/i18n'
import { fmtDate } from '@/lib/format'
import { errorText, resultText } from '@/lib/messages'

// Mirrors luci-app-ddns ("Services → Dynamic DNS"): service overview, and per service Basic / Advanced / Timer settings + log
// Credential labels: product terms (AccessKey ID, SecretId) stay as they are, generic ones are translated (tr)
const PROVIDERS = [
  { v: 'cloudflare', label: 'Cloudflare', pass: { s: N_('API token'), tr: true } },
  { v: 'aliyun', label: 'Alibaba Cloud DNS (aliyun.com)', user: { s: 'AccessKey ID' }, pass: { s: 'AccessKey Secret' } },
  { v: 'dnspod', label: 'DNSPod (Tencent Cloud)', user: { s: 'SecretId' }, pass: { s: 'SecretKey' } },
  { v: 'duckdns', label: 'DuckDNS', pass: { s: N_('Token'), tr: true } },
  { v: 'custom', label: N_('Custom update-URL'), tr: true, user: { s: N_('Username'), tr: true }, pass: { s: N_('Password'), tr: true } },
]
const NEW = { name: '', enabled: true, provider: 'cloudflare', domain: '', zone: '', username: '', password: '', updateUrl: '', ipv6: false, ipSource: 'web', ipUrl: '', interface: 'auto', checkInterval: 10, forceInterval: 72, viaProxy: false }
const lbl = (t, l) => (l.tr ? t(l.s) : l.s)

function ServiceForm({ initial, status, ifaces, onSave, onCancel }) {
  const { t } = useTranslation()
  const [f, setF] = useState({ ...NEW, ...initial })
  const set = (k) => (v) => setF({ ...f, [k]: v })
  const p = PROVIDERS.find((x) => x.v === f.provider) || PROVIDERS[0]
  const basic = () => (
    <>
      <Check label={t('Enabled')} desc={t('If this service section is disabled it will not be started.')} checked={f.enabled} onChange={set('enabled')} />
      <Field label={t('Name')}><input value={f.name} onChange={(e) => set('name')(e.target.value)} placeholder="home" /></Field>
      <Field label={t('IP address version')}>
        <select value={f.ipv6 ? '6' : '4'} onChange={(e) => set('ipv6')(e.target.value === '6')}>
          <option value="4">{t('IPv4-Address')}</option><option value="6">{t('IPv6-Address')}</option>
        </select>
      </Field>
      <Field label={t('DDNS Service provider')}>
        <select value={f.provider} onChange={(e) => set('provider')(e.target.value)}>
          {PROVIDERS.map((x) => <option key={x.v} value={x.v}>{x.tr ? t(x.label) : x.label}</option>)}
        </select>
      </Field>
      <Field label={t('Lookup Hostname')} desc={t('Hostname/FQDN to validate, whether an IP update is necessary')}>
        <input className="mono" value={f.domain} onChange={(e) => set('domain')(e.target.value.trim())} placeholder={f.provider === 'duckdns' ? 'myhome.duckdns.org' : 'home.example.com'} />
      </Field>
      {['cloudflare', 'aliyun', 'dnspod'].includes(f.provider) && (
        <Field label={t('Domain')} desc={t('The registered domain (zone) that contains the host name. Leave empty to use its last two labels; set it for names like example.com.cn.')}>
          <input className="mono" value={f.zone} onChange={(e) => set('zone')(e.target.value.trim())} placeholder="example.com" />
        </Field>
      )}
      {f.provider === 'custom' && (
        <Field label={t('Update URL')} desc={<ul className="desc-list">
          <li>{t('Replaces [USERNAME] in Update-URL (URL-encoded)')}</li>
          <li>{t('Replaces [PASSWORD] in Update-URL (URL-encoded)')}</li>
          <li>{t('Replaces [DOMAIN] in Update-URL (URL-encoded)')}</li>
          <li>{t('The current address replaces [IP].')}</li>
        </ul>}>
          <input className="mono" value={f.updateUrl} onChange={(e) => set('updateUrl')(e.target.value.trim())} placeholder="https://[USERNAME]:[PASSWORD]@dynupdate.no-ip.com/nic/update?hostname=[DOMAIN]&myip=[IP]" />
        </Field>
      )}
      {p.user && <Field label={lbl(t, p.user)}><input value={f.username} autoComplete="off" onChange={(e) => set('username')(e.target.value.trim())} /></Field>}
      <Field label={lbl(t, p.pass)}><input type="password" value={f.password} autoComplete="new-password" onChange={(e) => set('password')(e.target.value.trim())} /></Field>
    </>
  )
  const advanced = () => (
    <>
      <Field label={t('IP address source')} desc={t('Method used to determine the system IP-Address to send in updates')}>
        <select value={f.ipSource} onChange={(e) => set('ipSource')(e.target.value)}>
          <option value="web">{t('URL')}</option><option value="interface">{t('Interface')}</option>
        </select>
      </Field>
      {f.ipSource === 'web' ? (
        <Field label={t('URL to detect')}><input className="mono" value={f.ipUrl} placeholder={f.ipv6 ? 'https://api6.ipify.org' : 'https://api.ipify.org'} onChange={(e) => set('ipUrl')(e.target.value.trim())} /></Field>
      ) : (
        <Field label={t('Interface')} desc={t('Defines the interface to read systems IP-Address from')}>
          <select value={f.interface} onChange={(e) => set('interface')(e.target.value)}>
            <option value="auto">{t('auto')}</option>
            {ifaces.map((i) => <option key={i} value={i}>{i}</option>)}
          </select>
        </Field>
      )}
      <Check label={t('PROXY-Server')} desc={t('Send address detection and updates through the local Xray proxy (socks).')} checked={f.viaProxy} onChange={set('viaProxy')} />
    </>
  )
  const timer = () => (
    <>
      <Field label={t('Check Interval')} desc={t('Minutes')}><input type="number" min={1} max={1440} value={f.checkInterval} onChange={(e) => set('checkInterval')(+e.target.value)} /></Field>
      <Field label={t('Force Interval')} desc={`${t('Interval to force an update at the DDNS Provider')} (${t('hours; 0 = only when the address changes')})`}>
        <input type="number" min={0} max={720} value={f.forceInterval} onChange={(e) => set('forceInterval')(+e.target.value)} />
      </Field>
    </>
  )
  const logs = () => (
    <pre className="log">{(status?.log || []).join('\n') || t('No information available')}</pre>
  )
  return (
    <Section title={initial?.id ? t('Edit') : t('Create service')}>
      <Tabs tabs={[
        { id: 'basic', title: t('Basic Settings'), render: basic },
        { id: 'advanced', title: t('Advanced Settings'), render: advanced },
        { id: 'timer', title: t('Timer Settings'), render: timer },
        ...(initial?.id ? [{ id: 'log', title: t('Log File Viewer'), render: logs }] : []),
      ]} />
      <Actions>
        <button className="btn ghost" onClick={onCancel}>{t('Cancel')}</button>
        <button className="btn" disabled={!f.domain || !f.password && f.provider !== 'custom'} onClick={() => onSave({ ...f, name: f.name.trim() || f.domain })}>{t('Save')}</button>
      </Actions>
    </Section>
  )
}

export default function Ddns() {
  const { t } = useTranslation()
  const toast = useToast()
  const [d, setD] = useState(null)
  const [editing, setEditing] = useState(null)
  const [busy, setBusy] = useState('')
  const [ifaces, setIfaces] = useState([])
  const load = () => api.ddns().then(setD).catch((e) => toast(errorText(t, e), 'err'))
  useEffect(() => {
    load()
    api.interfaces().then((l) => setIfaces(l.filter((i) => i.up && i.type !== 'loopback').map((i) => i.name))).catch(() => {})
    const tm = setInterval(load, 10000)
    return () => clearInterval(tm)
  }, [])
  if (!d) return <div className="muted">{t('Loading view…')}</div>
  const list = d.services || []
  const save = async (next) => {
    try { toast(resultText(t, await api.saveDdns(next)), 'ok'); setEditing(null) } catch (e) { toast(errorText(t, e), 'err') }
    load()
  }
  const saveOne = (s) => save(s.id ? list.map((x) => (x.id === s.id ? s : x)) : [...list, s])
  const update = async (s) => {
    setBusy(s.id)
    try {
      const st = await api.updateDdns(s.id)
      toast(st.error ? st.error : `${s.domain} → ${st.ip}`, st.error ? 'err' : 'ok')
    } catch (e) { toast(errorText(t, e), 'err') }
    setBusy('')
    load()
  }
  if (editing) return <ServiceForm initial={editing} status={d.status?.[editing.id]} ifaces={ifaces} onSave={saveOne} onCancel={() => setEditing(null)} />

  return (
    <>
      <p className="pagedesc">{t('Dynamic DNS keeps a host name pointing at this device’s changing public address, so port forwards and UPnP maps stay reachable by name.')}</p>
      <Section title={t('Services')} extra={<button className="btn sm" onClick={() => setEditing({})}>{t('Add new services...')}</button>}>
        <Table rows={list} rowKey={(s) => s.id} empty={t('There is no service configured.')} cols={[
          { title: t('Lookup Hostname'), render: (s) => <><b>{s.domain}</b><div className="muted small">{s.name} · {PROVIDERS.find((p) => p.v === s.provider)?.label}</div></> },
          { title: t('Registered IP'), mono: true, render: (s) => d.status?.[s.id]?.ip || '-' },
          { title: t('Last Update'), render: (s) => (d.status?.[s.id]?.lastUpdate ? fmtDate(d.status[s.id].lastUpdate) : t('Never')) },
          { title: t('Next Update'), render: (s) => (s.enabled && d.status?.[s.id]?.nextCheck ? fmtDate(d.status[s.id].nextCheck) : '-') },
          { title: t('Status'), render: (s) => {
            const st = d.status?.[s.id]
            if (!s.enabled) return <span className="pill off">{t('Stopped')}</span>
            if (st?.error) return <span className="pill warn" title={st.error}>{t('Error')}</span>
            return <span className="pill on">{t('Running')}</span>
          } },
          { title: '', end: true, render: (s) => (
            <span className="row-actions">
              <button className="btn ghost sm" disabled={busy === s.id || !s.enabled} onClick={() => update(s)}>{t('Reload')}</button>
              <button className="btn ghost sm" onClick={() => setEditing(s)}>{t('Edit')}</button>
              <button className="btn ghost sm" onClick={() => save(list.filter((x) => x.id !== s.id))}>{t('Delete')}</button>
            </span>) },
        ]} />
        {list.some((s) => d.status?.[s.id]?.error) && (
          <p className="cbi-desc err-text">{list.filter((s) => d.status?.[s.id]?.error).map((s) => `${s.name}: ${d.status[s.id].error}`).join(' · ')}</p>
        )}
      </Section>
    </>
  )
}
