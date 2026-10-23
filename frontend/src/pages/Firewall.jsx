import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { TbArrowUp, TbArrowDown } from 'react-icons/tb'
import { api } from '../api'
import { useToast } from '../components/Toast.jsx'
import { Field, Check, Section, Actions } from '../components/Form.jsx'
import Tabs from '../components/Tabs.jsx'
import Table from '../components/Table.jsx'
import RootGate from '../components/RootGate.jsx'
import { ListBox } from './proxy/shared.jsx'
import { errorText, resultText } from '../messages'
import { pt } from '../i18n'

// Mirrors LuCI "Network → Firewall": General Settings (zones) / Traffic Rules. Only handles traffic entering the device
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

// "Match" summary of a rule: address family · protocol (ICMP type) · source → port
const brief = (l) => (l.length > 2 ? `${l.slice(0, 2).join(', ')} +${l.length - 2}` : l.join(', '))
function matchText(t, r) {
  const fam = r.family === 'ipv4' ? 'IPv4' : r.family === 'ipv6' ? 'IPv6' : 'IPv4/IPv6'
  const proto = (r.proto || []).length ? r.proto.map((p) => p.toUpperCase()).join('/') : t('Any')
  const icmp = (r.icmpType || []).length ? ` ${brief(r.icmpType)}` : ''
  const src = (r.srcIp || []).length ? `${r.src} ${brief(r.srcIp)}` : r.src
  return `${fam} · ${proto}${icmp} · ${src}${r.destPort ? ` → :${r.destPort}` : ''}`
}

export default function Firewall() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [d, setD] = useState(null)
  const [cfg, setCfg] = useState(null)
  const [editing, setEditing] = useState(null)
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

  if (editing) return <RuleForm initial={editing} onSave={saveRule} onCancel={() => setEditing(null)} />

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
    <RootGate root={status?.root} label={t('Requires root')}>
      <Tabs tabs={[
        { id: 'general', title: t('General Settings'), render: general },
        { id: 'rules', title: t('Traffic Rules'), render: traffic },
      ]} />
    </RootGate>
  )
}
