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
import { ListBox } from '@/components/Form.jsx'
import { errorText, resultText } from '@/lib/messages'
import { pt } from '@/lib/i18n'

// Mirrors LuCI "Network → Firewall": General Settings (zones) / Port Forwards / Traffic Rules.
// Traffic rules only handle traffic entering the device; port forwards DNAT wan traffic to a hotspot client
const POLICIES = ['ACCEPT', 'REJECT', 'DROP']
const PROTOS = ['tcp', 'udp', 'icmp', 'igmp', 'esp']

function PolicySelect({ value, onChange }) {
  const { t } = useTranslation()
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)}>
      {POLICIES.map((p) => <option key={p} value={p}>{t(p.toLowerCase())}</option>)}
    </select>
  )
}

function ZoneBadge({ name }) {
  return <span className={'pill zone-' + name}>{name}</span>
}

function RuleForm({ initial, onSave, onCancel }) {
  const { t } = useTranslation()
  const [f, setF] = useState({ name: '', enabled: true, src: 'wan', family: '', proto: ['tcp'], srcIp: [], destPort: '', icmpType: [], limit: '', target: 'ACCEPT', ...initial })
  const set = (k) => (v) => setF({ ...f, [k]: v })
  const toggleProto = (p) => set('proto')(f.proto.includes(p) ? f.proto.filter((x) => x !== p) : [...f.proto, p])
  const ports = f.proto.some((p) => p === 'tcp' || p === 'udp')
  return (
    <Section title={initial?.id ? t('Edit') : t('Add')}>
      <Check label={t('Enable')} checked={f.enabled} onChange={set('enabled')} />
      <Field label={t('Name')}><input value={f.name} onChange={(e) => set('name')(e.target.value)} placeholder={t('Unnamed rule')} /></Field>
      <Field label={t('Restrict to address family')}>
        <select value={f.family} onChange={(e) => set('family')(e.target.value)}>
          <option value="">{t('IPv4 and IPv6')}</option><option value="ipv4">{t('IPv4 only')}</option><option value="ipv6">{t('IPv6 only')}</option>
        </select>
      </Field>
      <Field label={t('Protocol')} desc={f.proto.length === 0 ? t('Any') : null}>
        <div className="checks">
          {PROTOS.map((p) => (
            <label key={p} className="check"><input type="checkbox" checked={f.proto.includes(p)} onChange={() => toggleProto(p)} /> {p.toUpperCase()}</label>
          ))}
        </div>
      </Field>
      <Field label={t('Source zone')}>
        <select value={f.src} onChange={(e) => set('src')(e.target.value)}><option value="lan">lan</option><option value="wan">wan</option></select>
      </Field>
      <Field label={t('Source address')}><ListBox rows={2} className="short" value={f.srcIp} onChange={set('srcIp')} placeholder={t('Any')} /></Field>
      {ports && <Field label={t('Destination port')}><input className="mono" value={f.destPort} onChange={(e) => set('destPort')(e.target.value)} placeholder="22 8000-8100" /></Field>}
      {f.proto.includes('icmp') && <Field label={t('Match ICMP type')}><ListBox rows={3} value={f.icmpType} onChange={set('icmpType')} placeholder="echo-request" /></Field>}
      <Field label={t('Action')}><PolicySelect value={f.target} onChange={set('target')} /></Field>
      <Actions>
        <button className="btn ghost" onClick={onCancel}>{t('Cancel')}</button>
        <button className="btn" onClick={() => onSave({ ...f, name: f.name.trim() || t('Unnamed rule') })}>{t('Save')}</button>
      </Actions>
    </Section>
  )
}

const CUSTOM = '__custom'
const isMac = (s) => /^([0-9a-f]{2}[:-]){5}[0-9a-f]{2}$/i.test(s || '')

/** Internal host: a client currently on the hotspot (followed by MAC address) or a custom IPv4 address */
function HostSelect({ clients, ip, mac, onChange }) {
  const { t } = useTranslation()
  const [custom, setCustom] = useState(!mac && !!ip && !clients.some((c) => c.ip === ip))
  const known = clients.some((c) => c.mac.toLowerCase() === (mac || '').toLowerCase())
  const value = custom ? CUSTOM : (mac || '')
  const pick = (v) => {
    if (v === CUSTOM) { setCustom(true); onChange({ ip, mac: '' }); return }
    setCustom(false)
    const c = clients.find((x) => x.mac === v)
    onChange(c ? { ip: c.ip, mac: c.mac } : { ip, mac: v })
  }
  return (
    <div className="combo">
      <select value={value} onChange={(e) => pick(e.target.value)}>
        {!value && <option value="">—</option>}
        {clients.map((c) => <option key={c.mac} value={c.mac}>{c.ip}{c.name ? ` (${c.name})` : ''} · {c.mac}</option>)}
        {mac && !known && <option value={mac}>{ip || '?'} · {mac}</option>}
        <option value={CUSTOM}>{t('-- custom --')}</option>
      </select>
      {custom && <input className="mono" value={ip} placeholder="192.168.43.10" onChange={(e) => onChange({ ip: e.target.value.trim(), mac: '' })} />}
    </div>
  )
}

function RedirectForm({ initial, clients, onSave, onCancel }) {
  const { t } = useTranslation()
  const [f, setF] = useState({ name: '', enabled: true, proto: ['tcp', 'udp'], srcIp: [], srcDport: '', destIp: '', destMac: '', destPort: '', ...initial })
  const set = (k) => (v) => setF({ ...f, [k]: v })
  const toggleProto = (p) => set('proto')(f.proto.includes(p) ? f.proto.filter((x) => x !== p) : [...f.proto, p])
  const valid = f.proto.length > 0 && /^\d{1,5}([-:]\d{1,5})?$/.test(f.srcDport) && (f.destIp || isMac(f.destMac))
  return (
    <Section title={initial?.id ? t('Edit') : t('Add')}>
      <Check label={t('Enable')} checked={f.enabled} onChange={set('enabled')} />
      <Field label={t('Name')}><input value={f.name} onChange={(e) => set('name')(e.target.value)} placeholder={t('Unnamed forward')} /></Field>
      <Field label={t('Protocol')}>
        <div className="checks">
          {['tcp', 'udp'].map((p) => (
            <label key={p} className="check"><input type="checkbox" checked={f.proto.includes(p)} onChange={() => toggleProto(p)} /> {p.toUpperCase()}</label>
          ))}
        </div>
      </Field>
      <Field label={t('Source zone')}><div className="cbi-static"><ZoneBadge name="wan" /></div></Field>
      <Field label={t('Source IP address')} desc={t('Only match incoming traffic from this IP or range.')}>
        <ListBox rows={2} className="short" value={f.srcIp} onChange={set('srcIp')} placeholder={t('any')} />
      </Field>
      <Field label={t('External port')} desc={t('Match incoming traffic directed at the given destination port or port range on this host')}>
        <input className="mono" value={f.srcDport} onChange={(e) => set('srcDport')(e.target.value.trim())} placeholder="8080 / 8000-8100" />
      </Field>
      <Field label={t('Internal zone')}><div className="cbi-static"><ZoneBadge name="lan" /></div></Field>
      <Field label={t('Internal IP address')} desc={<>
        {t('Redirect matched incoming traffic to the specified internal host')}
        {f.destMac && <><br />{t('Android hands out hotspot addresses without static leases, so a forward to a listed client follows its MAC address when its IP address changes.')}</>}
      </>}>
        <HostSelect clients={clients} ip={f.destIp} mac={f.destMac} onChange={({ ip, mac }) => setF({ ...f, destIp: ip, destMac: mac })} />
      </Field>
      <Field label={t('Internal port')} desc={t('Redirect matched incoming traffic to the given port on the internal host')}>
        <input className="mono" value={f.destPort} onChange={(e) => set('destPort')(e.target.value.trim())} placeholder={t('any')} />
      </Field>
      <Actions>
        <button className="btn ghost" onClick={onCancel}>{t('Cancel')}</button>
        <button className="btn" disabled={!valid} onClick={() => onSave({ ...f, name: f.name.trim() || t('Unnamed forward') })}>{t('Save')}</button>
      </Actions>
    </Section>
  )
}

// "Match" summary of a rule: address family · protocol (ICMP type) · source → port
const brief = (l) => (l.length > 2 ? `${l.slice(0, 2).join(', ')} +${l.length - 2}` : l.join(', '))
function matchText(t, r) {
  const fam = r.family === 'ipv4' ? 'IPv4' : r.family === 'ipv6' ? 'IPv6' : 'IPv4/IPv6'
  const proto = (r.proto || []).length ? r.proto.map((p) => p.toUpperCase()).join('/') : t('Any')
  const icmp = (r.icmpType || []).length ? ` ${brief(r.icmpType)}` : ''
  const src = (r.srcIp || []).length ? `${r.src} ${brief(r.srcIp)}` : r.src
  return `${fam} · ${proto}${icmp} · ${src}${r.destPort ? ` → :${r.destPort}` : ''}`
}
function fwdMatchText(r) {
  const proto = (r.proto || []).map((p) => p.toUpperCase()).join('/')
  const src = (r.srcIp || []).length ? `wan ${brief(r.srcIp)}` : 'wan'
  return `IPv4 · ${proto} · ${src} → :${r.srcDport}`
}

export default function Firewall() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [d, setD] = useState(null)
  const [cfg, setCfg] = useState(null)
  const [editing, setEditing] = useState(null)
  const [editingFwd, setEditingFwd] = useState(null)
  const [tab, setTab] = useState('general')
  const load = () => api.firewall().then((x) => { setD(x); setCfg(x.config) }).catch((e) => toast(errorText(t, e), 'err'))
  useEffect(() => { load() }, [])
  if (!cfg) return <div className="muted">{t('Loading view…')}</div>

  const save = async (next) => {
    try { toast(resultText(t, await api.saveFirewall(next || cfg)), 'ok') } catch (e) { toast(errorText(t, e), 'err') }
    load()
  }
  const rules = cfg.rules || []
  const setRules = (list) => setCfg({ ...cfg, rules: list })
  const move = (i, dlt) => {
    const list = [...rules]; const j = i + dlt
    if (j < 0 || j >= list.length) return
    ;[list[i], list[j]] = [list[j], list[i]]
    setRules(list)
  }
  const saveRule = (r) => {
    const list = r.id ? rules.map((x) => (x.id === r.id ? r : x)) : [...rules, r]
    setEditing(null)
    save({ ...cfg, rules: list })
  }

  const redirects = cfg.redirects || []
  const setRedirects = (list) => setCfg({ ...cfg, redirects: list })
  const saveRedirect = (r) => {
    const list = r.id ? redirects.map((x) => (x.id === r.id ? r : x)) : [...redirects, r]
    setEditingFwd(null)
    save({ ...cfg, redirects: list })
  }

  if (editing) return <RuleForm initial={editing} onSave={saveRule} onCancel={() => setEditing(null)} />
  if (editingFwd) return <RedirectForm initial={editingFwd} clients={d.clients || []} onSave={saveRedirect} onCancel={() => setEditingFwd(null)} />

  const general = () => (
    <>
      <Section title={t('General Settings')} sub={t('The firewall creates zones over your network interfaces to control network traffic flow.')}>
        <Check label={t('Enable SYN-flood protection')} checked={cfg.synFlood} onChange={(v) => setCfg({ ...cfg, synFlood: v })} />
        <Check label={t('Drop invalid packets')} checked={cfg.dropInvalid} onChange={(v) => setCfg({ ...cfg, dropInvalid: v })} />
      </Section>
      <Section title={t('Zones')}>
        <Table rows={cfg.zones} rowKey={(z) => z.name} cols={[
          { title: t('Name'), render: (z) => <ZoneBadge name={z.name} /> },
          { title: t('Covered devices'), mono: true, render: (z) => (d.devices?.[z.name] || []).join(', ') || '-' },
          { title: pt('firewall input', 'Input'), render: (z) => (
            <PolicySelect value={z.input} onChange={(v) => setCfg({ ...cfg, zones: cfg.zones.map((x) => (x.name === z.name ? { ...x, input: v } : x)) })} />) },
        ]} />
        <p className="cbi-desc">{t('Only traffic addressed to this device is filtered here; forwarding and NAT for hotspot clients are handled by Android tethering. Interfaces outside both zones, such as the IMS network used for SMS and VoLTE, are not filtered.')}</p>
        {d.errors?.length > 0 && <p className="cbi-desc err-text">{d.errors.join('; ')}</p>}
      </Section>
      <Actions><button className="btn" onClick={() => save()}>{t('Save & Apply')}</button></Actions>
    </>
  )

  const forwards = () => (
    <>
      <Section title={t('Port Forwards')} sub={t('Port forwarding allows remote computers on the Internet to connect to a specific computer or service within the private LAN.')}
        extra={<button className="btn sm" onClick={() => setEditingFwd({})}>{t('Add')}</button>}>
        <Table rows={redirects} rowKey={(r) => r.id || r.name} empty={t('No entries available')} cols={[
          { title: t('Name'), render: (r) => <b>{r.name}</b> },
          { title: t('Match'), render: (r) => <span className="muted small">{fwdMatchText(r)}</span> },
          { title: t('Internal IP address'), mono: true, render: (r) => {
            const ip = d.targets?.[r.id] || r.destIp || '?'
            return <>{ip}{r.destPort ? `:${r.destPort}` : ''}{r.destMac && <span className="muted small"> · {r.destMac}</span>}</>
          } },
          { title: t('Enable'), render: (r) => (
            <label className="switch sm"><input type="checkbox" checked={!!r.enabled} onChange={(e) => setRedirects(redirects.map((x) => (x === r ? { ...x, enabled: e.target.checked } : x)))} /><span className="slider" /></label>) },
          { title: '', end: true, render: (r) => (
            <span className="row-actions">
              <button className="btn ghost sm" onClick={() => setEditingFwd(r)}>{t('Edit')}</button>
              <button className="btn ghost sm" onClick={() => setRedirects(redirects.filter((x) => x !== r))}>{t('Delete')}</button>
            </span>) },
        ]} />
        <p className="cbi-desc">{t('Forwards apply to connections arriving from the wan zone. There is no NAT loopback: from the hotspot side, connect to the internal address directly.')}</p>
      </Section>
      <Actions><button className="btn" onClick={() => save()}>{t('Save & Apply')}</button></Actions>
    </>
  )

  const traffic = () => (
    <>
      <Section sub={t('Traffic rules define policies for packets travelling between different zones, for example to reject traffic between certain hosts or to open WAN ports on the router.')}
        title={t('Traffic Rules')} extra={<button className="btn sm" onClick={() => setEditing({})}>{t('Add')}</button>}>
        <Table rows={rules} rowKey={(r) => r.id || r.name} empty={t('No entries available')} cols={[
          { title: t('Name'), render: (r) => <b>{r.name}</b> },
          { title: t('Match'), render: (r) => <span className="muted small">{matchText(t, r)}</span> },
          { title: t('Action'), render: (r) => <span className={'pill ' + (r.target === 'ACCEPT' ? 'on' : 'warn')}>{t(r.target.toLowerCase())}</span> },
          { title: t('Enable'), render: (r) => (
            <label className="switch sm"><input type="checkbox" checked={!!r.enabled} onChange={(e) => setRules(rules.map((x) => (x === r ? { ...x, enabled: e.target.checked } : x)))} /><span className="slider" /></label>) },
          { title: '', end: true, render: (r) => {
            const i = rules.indexOf(r)
            return (
              <span className="row-actions">
                <button className="iconbtn sm" title="↑" disabled={i === 0} onClick={() => move(i, -1)}><TbArrowUp size={15} /></button>
                <button className="iconbtn sm" title="↓" disabled={i === rules.length - 1} onClick={() => move(i, 1)}><TbArrowDown size={15} /></button>
                <button className="btn ghost sm" onClick={() => setEditing(r)}>{t('Edit')}</button>
                <button className="btn ghost sm" onClick={() => setRules(rules.filter((x) => x !== r))}>{t('Delete')}</button>
              </span>)
          } },
        ]} />
      </Section>
      <Actions><button className="btn" onClick={() => save()}>{t('Save & Apply')}</button></Actions>
    </>
  )

  return (
    <Gate cap={status?.caps?.firewall}>
      <Tabs initial={tab} onChange={setTab} tabs={[
        { id: 'general', title: t('General Settings'), render: general },
        { id: 'forwards', title: t('Port Forwards'), render: forwards },
        { id: 'rules', title: t('Traffic Rules'), render: traffic },
      ]} />
    </Gate>
  )
}
