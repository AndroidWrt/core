// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { usePlatform } from '@/lib/hooks'
import { fmtBytes, pct } from '@/lib/format'
import { N_ } from '@/lib/i18n'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import Table from '@/components/Table.jsx'
import Tabs from '@/components/Tabs.jsx'
import Modal from '@/components/Modal.jsx'
import Gate from '@/components/Gate.jsx'
import { useToast } from '@/components/Toast.jsx'
import { errorText } from '@/lib/messages'

// Network → Cellular Network.
//   Status     the serving cell of the data SIM (mirrors the "Network Registration" / "Signal Quality" blocks of LuCI's
//              ModemManager status), read from the Android telephony registry
//   SIM Cards  one block per slot (a single-SIM device shows one), the data SIM, mobile data and roaming switches
//   APN        the APNs of a SIM, as in Android's APN list
//   Data Usage a plan per SIM: allowance per cycle, warning, cut-off; counted by rebornd (reborn/cellular.go)
const dbm = (v, unit = 'dBm') => (v == null ? '-' : `${v} ${unit}`)
const GiB = 1024 ** 3
const MiB = 1024 ** 2

// RSRP bands as carriers usually grade them
export function rsrpQuality(rsrp) {
  if (rsrp == null) return null
  if (rsrp >= -80) return { k: N_('Excellent'), cls: 'on' }
  if (rsrp >= -90) return { k: N_('Good'), cls: 'on' }
  if (rsrp >= -100) return { k: N_('Fair'), cls: 'warn' }
  return { k: N_('Poor'), cls: 'warn' }
}

export function Bars({ level }) {
  return (
    <span className="sigbars" aria-label={`${level}/4`}>
      {[1, 2, 3, 4].map((i) => <i key={i} className={i <= level ? 'on' : ''} style={{ height: 3 + i * 3 }} />)}
    </span>
  )
}

function KV({ rows }) {
  return (
    <table className="kv">
      <tbody>{rows.map(([k, v]) => <tr key={k}><td>{k}</td><td>{v ?? '-'}</td></tr>)}</tbody>
    </table>
  )
}

const SIM_STATES = {
  READY: N_('Ready'), LOADED: N_('Ready'), ABSENT: N_('No SIM card'), PIN_REQUIRED: N_('PIN required'),
  PUK_REQUIRED: N_('PUK required'), NETWORK_LOCKED: N_('Network locked'), NOT_READY: N_('Not ready'),
  PERM_DISABLED: N_('Disabled'), CARD_IO_ERROR: N_('Card error'), CARD_RESTRICTED: N_('Card restricted'),
  PRESENT: N_('Not ready'), UNKNOWN: N_('Unknown'),
}
const simTitle = (t, s) => t('SIM {{n}}', { n: s.slot + 1 }) + (s.name ? ` · ${s.name}` : '')
const day = (unix) => {
  const d = new Date(unix * 1000)
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

function StatusTab({ t, cap }) {
  const p = usePlatform()
  const c = p?.cellular
  const q = rsrpQuality(c?.nr?.rsrp ?? c?.lte?.rsrp)
  const cell = c || { bands: [], bandwidths: [], data: {} }
  return (
    <Gate cap={cap}>
      <Section title={t('Network Registration')}>
        <KV rows={[
          ['SIM', cell.sim || '-'],
          [t('Operator'), cell.operator || '-'],
          [t('Status'), <span className={'pill ' + (cell.registered ? 'on' : 'off')}>{cell.registered ? t('Connected') : t('Not connected')}</span>],
          [t('Network'), cell.network ? `${cell.network}${cell.roaming ? ` · ${t('Roaming')}` : ''}` : '-'],
          [t('Band'), cell.bands.length ? cell.bands.map((b) => (cell.network?.startsWith('NR') ? `n${b}` : `B${b}`)).join(' + ') : '-'],
          [t('Channel'), cell.channel > 0 ? cell.channel : '-'],
          [t('Bandwidth'), cell.bandwidths.length ? cell.bandwidths.map((w) => `${w / 1000} MHz`).join(' + ') : '-'],
          ['PCI', cell.pci > 0 ? cell.pci : '-'],
        ]} />
      </Section>
      <Section title={t('Signal Quality')} extra={q && <><Bars level={cell.level} /><span className={'pill ' + q.cls}>{t(q.k)}</span></>}>
        <KV rows={[
          ['LTE RSRP', dbm(cell.lte?.rsrp)],
          ['LTE RSRQ', dbm(cell.lte?.rsrq, 'dB')],
          ['LTE SINR', dbm(cell.lte?.rssnr, 'dB')],
          ['LTE RSSI', dbm(cell.lte?.rssi)],
          ['NR RSRP', dbm(cell.nr?.rsrp)],
          ['NR RSRQ', dbm(cell.nr?.rsrq, 'dB')],
          ['NR SINR', dbm(cell.nr?.sinr, 'dB')],
        ]} />
      </Section>
      <Section title={t('Mobile Data')} sub={t('Traffic of the cellular interfaces since boot.')}>
        <KV rows={[
          [t('Received Data'), fmtBytes(cell.data?.rx)],
          [t('Transmitted Data'), fmtBytes(cell.data?.tx)],
        ]} />
      </Section>
    </Gate>
  )
}

// One block per slot. The data SIM can be chosen only when more than one SIM is active.
function SimTab({ t, cell, act }) {
  const sims = cell?.sims || []
  const active = sims.filter((s) => s.subId >= 0)
  if (!cell) return <Section title={t('SIM {{n}}', { n: 1 })}><div className="muted">{t('Loading view…')}</div></Section>
  return sims.map((s) => (
    <Section key={s.slot} title={simTitle(t, s)}
      extra={<>{s.default && active.length > 1 && <span className="pill on">{t('Data SIM')}</span>}
        <span className={'pill ' + (s.subId >= 0 ? 'on' : 'off')}>{t(SIM_STATES[s.state] || s.state)}</span></>}>
      {s.subId < 0 ? <div className="muted">{t('No SIM card')}</div> : (
        <>
          <KV rows={[
            [t('Operator'), s.name || '-'],
            [t('Network name'), s.carrier || '-'],
            [t('Mobile Number'), s.number || '-'],
            ['MCC / MNC', s.numeric ? `${s.numeric.slice(0, 3)} / ${s.numeric.slice(3)}` : '-'],
            ['ICCID', <span className="mono">{s.iccid || '-'}</span>],
          ]} />
          <Check label={t('Mobile Data')} checked={s.dataEnabled}
            onChange={(v) => act({ action: 'data', subId: s.subId, enabled: v })} />
          <Check label={t('Data roaming')} desc={t('Use mobile data while roaming. Your carrier may charge for it.')} checked={s.roaming}
            onChange={(v) => act({ action: 'roaming', subId: s.subId, enabled: v })} />
          {active.length > 1 && !s.default && (
            <Actions><button className="btn sec" onClick={() => act({ action: 'dataSim', subId: s.subId })}>{t('Use for mobile data')}</button></Actions>
          )}
        </>
      )}
    </Section>
  ))
}

// The SIM a tab works on: the data SIM first, any other active SIM by choice
function useSimChoice(cell) {
  const active = (cell?.sims || []).filter((s) => s.subId >= 0)
  const [sub, setSub] = useState(null)
  const cur = active.find((s) => s.subId === sub) || active.find((s) => s.default) || active[0]
  return [cur, active, setSub]
}

function SimPicker({ t, cur, active, setSub }) {
  if (active.length < 2) return null
  return (
    <Field label={t('SIM card')}>
      <select value={cur?.subId} onChange={(e) => setSub(+e.target.value)}>
        {active.map((s) => <option key={s.subId} value={s.subId}>{simTitle(t, s)}</option>)}
      </select>
    </Field>
  )
}

const EMPTY_APN = { id: 0, name: '', apn: '', user: '', password: '', authType: -1, type: 'default,supl', protocol: 'IPV4V6',
  roamingProtocol: 'IPV4V6', proxy: '', port: '', mmsc: '', mmsProxy: '', mmsPort: '', server: '', mvnoType: '', mvnoMatch: '' }
const PROTOCOLS = [{ v: 'IPV4V6', k: N_('IPv4+IPv6') }, { v: 'IP', k: N_('IPv4 only') }, { v: 'IPV6', k: N_('IPv6 only') }]
const AUTH = [{ v: -1, k: N_('Default') }, { v: 0, k: N_('None') }, { v: 1, k: 'PAP' }, { v: 2, k: 'CHAP' }, { v: 3, k: 'PAP / CHAP' }]
const MVNO = [{ v: '', k: N_('None') }, { v: 'spn', k: 'SPN' }, { v: 'imsi', k: 'IMSI' }, { v: 'gid', k: 'GID' }, { v: 'iccid', k: 'ICCID' }]

function ApnEditor({ t, apn, onSave, onClose }) {
  const [a, setA] = useState(apn)
  const [more, setMore] = useState(!!(apn.proxy || apn.mmsc || apn.server || apn.mvnoType))
  const set = (k) => (e) => setA({ ...a, [k]: e.target.value })
  const valid = a.name.trim() && /^[A-Za-z0-9._-]+$/.test(a.apn.trim())
  const sel = (k, opts, num) => (
    <select value={a[k]} onChange={(e) => setA({ ...a, [k]: num ? +e.target.value : e.target.value })}>
      {opts.map((o) => <option key={o.v} value={o.v}>{/^[A-Z /]+$/.test(o.k) ? o.k : t(o.k)}</option>)}
    </select>
  )
  return (
    <Modal title={a.id ? t('Edit') + ' · ' + a.name : t('Add') + ' APN'} onClose={onClose}>
      <div>
        <Field label={t('Name')}><input value={a.name} maxLength={64} onChange={set('name')} /></Field>
        <Field label={t('APN')}><input value={a.apn} maxLength={100} onChange={set('apn')} placeholder="internet" /></Field>
        <Field label={t('PAP/CHAP username')}><input value={a.user} onChange={set('user')} autoComplete="off" /></Field>
        <Field label={t('PAP/CHAP password')}><input type="password" value={a.password} onChange={set('password')} autoComplete="new-password" /></Field>
        <Field label={t('Authentication Type')}>{sel('authType', AUTH, true)}</Field>
        <Field label={t('APN type')} desc={t('Comma-separated, for example default,supl,mms')}><input value={a.type} onChange={set('type')} /></Field>
        <Field label={t('IP Protocol')}>{sel('protocol', PROTOCOLS)}</Field>
        <Field label={t('Roaming protocol')}>{sel('roamingProtocol', PROTOCOLS)}</Field>
        <Check label={t('Advanced Settings')} checked={more} onChange={setMore} />
        {more && (
          <>
            <Field label={t('Proxy')}><input value={a.proxy} onChange={set('proxy')} /></Field>
            <Field label={t('Port')}><input value={a.port} onChange={set('port')} /></Field>
            <Field label="MMSC"><input value={a.mmsc} onChange={set('mmsc')} placeholder="http://" /></Field>
            <Field label={t('MMS proxy')}><input value={a.mmsProxy} onChange={set('mmsProxy')} /></Field>
            <Field label={t('MMS port')}><input value={a.mmsPort} onChange={set('mmsPort')} /></Field>
            <Field label={t('Server')}><input value={a.server} onChange={set('server')} /></Field>
            <Field label={t('MVNO type')}>{sel('mvnoType', MVNO)}</Field>
            {a.mvnoType && <Field label={t('MVNO value')}><input value={a.mvnoMatch} onChange={set('mvnoMatch')} /></Field>}
          </>
        )}
      </div>
      <Actions>
        <button className="btn sec" onClick={onClose}>{t('Cancel')}</button>
        <button className="btn" disabled={!valid} onClick={() => onSave(a)}>{t('Save')}</button>
      </Actions>
    </Modal>
  )
}

function ApnTab({ t, cell, toast }) {
  const [cur, active, setSub] = useSimChoice(cell)
  const [list, setList] = useState(null)
  const [edit, setEdit] = useState(null)
  const [confirm, setConfirm] = useState(null) // 'reset' or the APN to delete
  const subId = cur?.subId
  useEffect(() => {
    setList(null)
    if (subId != null) api.apns(subId).then(setList).catch((e) => toast(errorText(t, e), 'err'))
  }, [subId])
  const act = async (body, done) => {
    try {
      setList(await api.apnAct({ subId, ...body }))
      toast(t('Configuration changes applied.'), 'ok')
      done?.()
    } catch (e) { toast(errorText(t, e), 'err') }
  }
  const proto = (v) => t(PROTOCOLS.find((p) => p.v === v)?.k || v || '-')
  return (
    <>
      <Section title={cur ? `APN · ${simTitle(t, cur)}` : 'APN'} sub={t('The selected APN carries mobile data.')}>
        <SimPicker t={t} cur={cur} active={active} setSub={setSub} />
        {!cur ? <div className="muted">{t('No SIM card')}</div> : !list ? <div className="muted">{t('Loading view…')}</div> : (
          <Table rows={list.apns} rowKey={(a) => a.id} empty={t('No information available')} cols={[
            { title: '', render: (a) => (
              <input type="radio" name="apn" aria-label={a.name} checked={a.id === list.preferred}
                onChange={() => act({ action: 'prefer', id: a.id })} />) },
            { title: t('Name'), render: (a) => a.name },
            { title: t('APN'), mono: true, render: (a) => a.apn },
            { title: t('Type'), render: (a) => a.type || '-' },
            { title: t('IP Protocol'), render: (a) => proto(a.protocol) },
            { title: '', end: true, render: (a) => (
              <span className="btns">
                <button className="btn ghost sm" onClick={() => setEdit(a)}>{t('Edit')}</button>
                <button className="btn ghost sm danger" onClick={() => setConfirm(a)}>{t('Delete')}</button>
              </span>) },
          ]} />
        )}
      </Section>
      {cur && list && (
        <Actions>
          <button className="btn sec" onClick={() => setConfirm('reset')}>{t('Reset to defaults')}</button>
          <button className="btn" onClick={() => setEdit(EMPTY_APN)}>{t('Add')}</button>
        </Actions>
      )}
      {edit && <ApnEditor t={t} apn={edit} onClose={() => setEdit(null)}
        onSave={(a) => act({ action: 'save', apn: a }, () => setEdit(null))} />}
      {confirm === 'reset' && (
        <Modal title={t('Reset to defaults')} onClose={() => setConfirm(null)}>
          <p>{t('The APNs you added or changed for this SIM are removed and the carrier’s defaults restored.')}</p>
          <Actions>
            <button className="btn sec" onClick={() => setConfirm(null)}>{t('Cancel')}</button>
            <button className="btn danger" onClick={() => act({ action: 'reset' }, () => setConfirm(null))}>{t('Reset')}</button>
          </Actions>
        </Modal>
      )}
      {confirm?.id && (
        <Modal title={`${t('Delete')} · ${confirm.name}`} onClose={() => setConfirm(null)}>
          <p className="mono">{confirm.apn}</p>
          <Actions>
            <button className="btn sec" onClick={() => setConfirm(null)}>{t('Cancel')}</button>
            <button className="btn danger" onClick={() => act({ action: 'delete', id: confirm.id }, () => setConfirm(null))}>{t('Delete')}</button>
          </Actions>
        </Modal>
      )}
    </>
  )
}

// Bytes ⇄ a number with a unit, for the plan form
const toUnit = (b) => (b && b % GiB !== 0 && b < 10 * GiB ? { n: +(b / MiB).toFixed(0), u: MiB } : { n: b ? +(b / GiB).toFixed(2) : '', u: GiB })

function UsageState({ t, u }) {
  if (u.cut) return <span className="pill err">{t('Mobile data turned off')}</span>
  if (u.limited) return <span className="pill err">{t('Limit reached')}</span>
  if (u.warned) return <span className="pill warn">{t('Warning')}</span>
  return null
}

function PlanForm({ t, s, act }) {
  const init = () => {
    const l = toUnit(s.plan.limit)
    return { limit: l.n, unit: l.u, warn: s.plan.warn, cycleDay: s.plan.cycleDay, cutOff: s.plan.cutOff, used: '' }
  }
  const [f, setF] = useState(init)
  useEffect(() => setF(init()), [s.subId, s.plan.limit, s.plan.warn, s.plan.cycleDay, s.plan.cutOff])
  const set = (k) => (v) => setF({ ...f, [k]: v })
  const u = s.usage
  const limit = s.plan.limit
  const p = pct(u.used, limit)
  const save = () => act({ action: 'plan', subId: s.subId, limit: Math.round((+f.limit || 0) * f.unit), warn: +f.warn || 0,
    cycleDay: +f.cycleDay, cutOff: f.cutOff })
  return (
    <>
      <Section title={simTitle(t, s)} extra={<UsageState t={t} u={u} />}>
        <div className="barrow">
          <div className="barlabel">{t('Used')}</div>
          <div className={'bar' + (u.limited ? ' over' : u.warned ? ' near' : '')}>
            {limit > 0 && <div style={{ width: Math.min(p, 100) + '%' }} />}
            <span>{fmtBytes(u.used)} / {limit > 0 ? `${fmtBytes(limit)} (${p}%)` : t('unlimited')}</span>
          </div>
        </div>
        <KV rows={[[t('Billing cycle'), `${day(u.cycleStart)} – ${day(u.cycleEnd - 86400)}`]]} />
        {u.cut && (
          <div className="warnbox">
            <p>{t('Mobile data was turned off because the limit was reached. It comes back on at the start of the next cycle, or when the limit is raised.')}</p>
            <button className="btn sm" onClick={() => act({ action: 'data', subId: s.subId, enabled: true })}>{t('Turn mobile data back on')}</button>
          </div>
        )}
      </Section>
      <Section title={t('Data Plan')} sub={t('Warnings appear here, in the system log and as a notification on the device.')}>
        <Field label={t('Data limit per cycle')} desc={t('Leave empty for no limit.')}>
          <span className="inline">
            <input type="number" min={0} step="any" value={f.limit} placeholder={t('unlimited')} onChange={(e) => set('limit')(e.target.value)} />
            <select value={f.unit} onChange={(e) => set('unit')(+e.target.value)}>
              <option value={MiB}>MiB</option><option value={GiB}>GiB</option>
            </select>
          </span>
        </Field>
        <Field label={t('Warn at')} desc={t('Percent of the limit; 0 turns the warning off.')}>
          <span className="inline"><input type="number" min={0} max={100} value={f.warn} onChange={(e) => set('warn')(e.target.value)} /> %</span>
        </Field>
        <Field label={t('Cycle starts on')} desc={t('Days past the end of a month count as its last day.')}>
          <select value={f.cycleDay} onChange={(e) => set('cycleDay')(+e.target.value)}>
            {Array.from({ length: 31 }, (_, i) => <option key={i + 1} value={i + 1}>{t('Day {{n}}', { n: i + 1 })}</option>)}
          </select>
        </Field>
        <Check label={t('Turn off mobile data at the limit')} desc={t('Mobile data comes back on at the start of the next cycle.')}
          checked={f.cutOff} onChange={set('cutOff')} />
        <Actions><button className="btn" onClick={save}>{t('Save & Apply')}</button></Actions>
      </Section>
      <Section title={t('Correct the counter')}
        sub={t('AndroidWrt counts the traffic of the cellular interfaces itself. When the carrier’s figure differs, enter it here.')}>
        <Field label={t('Used in this cycle')}>
          <span className="inline">
            <input type="number" min={0} step="any" value={f.used} placeholder={(u.used / GiB).toFixed(2)} onChange={(e) => set('used')(e.target.value)} /> GiB
            <button className="btn sec sm" disabled={f.used === ''}
              onClick={() => act({ action: 'usage', subId: s.subId, used: Math.round(+f.used * GiB) })}>{t('Set')}</button>
          </span>
        </Field>
      </Section>
    </>
  )
}

function UsageTab({ t, cell, act }) {
  const [cur, active, setSub] = useSimChoice(cell)
  if (!cell) return <Section title={t('Data Usage')}><div className="muted">{t('Loading view…')}</div></Section>
  if (!cur) return <Section title={t('Data Usage')}><div className="muted">{t('No SIM card')}</div></Section>
  return (
    <>
      {active.length > 1 && <Section><SimPicker t={t} cur={cur} active={active} setSub={setSub} /></Section>}
      <PlanForm t={t} s={cur} act={act} />
    </>
  )
}

export default function Cellular() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const manage = status?.caps?.cellularManage
  const [cell, setCell] = useState(null)
  useEffect(() => {
    if (!manage?.ok) return
    const load = () => api.cellular().then(setCell).catch(() => {})
    load()
    const tm = setInterval(load, 30000) // usage moves slowly; every refresh starts the helper
    return () => clearInterval(tm)
  }, [manage?.ok])
  const act = async (body) => {
    try {
      setCell(await api.cellularAct(body))
      toast(t('Configuration changes applied.'), 'ok')
    } catch (e) { toast(errorText(t, e), 'err') }
  }
  return (
    <Tabs tabs={[
      { id: 'status', title: t('Status'), render: () => <StatusTab t={t} cap={status?.caps?.cellular} /> },
      { id: 'sim', title: t('SIM Cards'), render: () => <Gate cap={manage}><SimTab t={t} cell={cell} act={act} /></Gate> },
      { id: 'apn', title: t('APN'), render: () => <Gate cap={manage}><ApnTab t={t} cell={cell} toast={toast} /></Gate> },
      { id: 'usage', title: t('Data Usage'), render: () => <Gate cap={manage}><UsageTab t={t} cell={cell} act={act} /></Gate> },
    ]} />
  )
}
