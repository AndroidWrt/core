// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import { errorText, resultText } from '@/lib/messages'
import { fmtDate } from '@/lib/format'
import { useProxy } from './ProxyApp.jsx'
import { ListBox } from './shared.jsx'

const emptySub = {
  // Passwall default discard keywords (expiry time, remaining traffic, QQ group, official site), matched against node names
  remarks: '', url: '', filterMode: 'discard', discard: ['\u8fc7\u671f\u65f6\u95f4', '\u5269\u4f59\u6d41\u91cf', 'QQ\u7fa4', '\u5b98\u7f51'], keep: [],
  userAgent: '', viaProxy: false, autoUpdate: 'disable', interval: 24, updateHour: 4,
}

function SubForm({ initial, onSave, onCancel }) {
  const { t } = useTranslation()
  const [f, setF] = useState({ ...emptySub, ...initial })
  const set = (k) => (v) => setF({ ...f, [k]: v })
  return (
    <Section title={initial?.id ? t('Edit') : t('Add')}>
      <Field label={t('Subscribe Remark')}><input value={f.remarks} onChange={(e) => set('remarks')(e.target.value)} /></Field>
      <Field label={t('Subscribe URL')}><input className="mono" value={f.url} onChange={(e) => set('url')(e.target.value)} placeholder="https://" /></Field>
      <Field label={t('Filter keyword Mode')}>
        <select value={f.filterMode} onChange={(e) => set('filterMode')(e.target.value)}>
          <option value="close">{t('Close')}</option>
          <option value="discard">{t('Discard List')}</option>
          <option value="keep">{t('Keep List')}</option>
          <option value="discard_keep">{t('Discard List, Keep List First')}</option>
          <option value="keep_discard">{t('Keep List, Discard List First')}</option>
        </select>
      </Field>
      {f.filterMode !== 'close' && f.filterMode !== 'keep' && <Field label={t('Discard List')}><ListBox rows={3} value={f.discard} onChange={set('discard')} /></Field>}
      {f.filterMode !== 'close' && f.filterMode !== 'discard' && <Field label={t('Keep List')}><ListBox rows={3} value={f.keep} onChange={set('keep')} /></Field>}
      <Field label={t('User-Agent')}><input value={f.userAgent} onChange={(e) => set('userAgent')(e.target.value)} placeholder="AndroidWrt/1.0" /></Field>
      <Field label={t('Subscribe URL Access Method')}>
        <select value={f.viaProxy ? 'proxy' : 'direct'} onChange={(e) => set('viaProxy')(e.target.value === 'proxy')}>
          <option value="direct">{t('Direct Connection')}</option><option value="proxy">{t('Proxy')}</option>
        </select>
      </Field>
      <Field label={t('Auto Update Mode')}>
        <select value={f.autoUpdate} onChange={(e) => set('autoUpdate')(e.target.value)}>
          <option value="disable">{t('Disable')}</option>
          <option value="interval">{t('Loop Mode')}</option>
          <option value="daily">{t('Every day')}</option>
        </select>
      </Field>
      {f.autoUpdate === 'interval' && <Field label={t('Update Interval(hour)')}><input type="number" min="1" value={f.interval} onChange={(e) => set('interval')(+e.target.value)} /></Field>}
      {f.autoUpdate === 'daily' && <Field label={t('Update Time')}>
        <select value={f.updateHour} onChange={(e) => set('updateHour')(+e.target.value)}>
          {Array.from({ length: 24 }, (_, h) => <option key={h} value={h}>{String(h).padStart(2, '0')}:00</option>)}
        </select>
      </Field>}
      <Actions>
        <button className="btn ghost" onClick={onCancel}>{t('Cancel')}</button>
        <button className="btn" disabled={!f.url.trim()} onClick={() => onSave(f)}>{t('Save')}</button>
      </Actions>
    </Section>
  )
}

export default function Subscribe() {
  const { t } = useTranslation()
  const toast = useToast()
  const { cfg, save, reload } = useProxy()
  const [editing, setEditing] = useState(null)
  const [busy, setBusy] = useState('')
  const subs = cfg.subscriptions || []

  const act = async (key, fn) => {
    setBusy(key)
    try { const r = await fn(); if (r?.result) toast(resultText(t, r), 'ok'); await reload() }
    catch (e) { toast(errorText(t, e), 'err') }
    setBusy('')
  }
  const saveSub = async (f) => {
    const list = f.id ? subs.map((s) => (s.id === f.id ? f : s)) : [...subs, { ...f, id: 's' + Date.now() }]
    setEditing(null)
    await save({ ...cfg, subscriptions: list })
  }
  const removeSub = (id) => save({ ...cfg, subscriptions: subs.filter((s) => s.id !== id) })

  if (editing) return <SubForm initial={editing} onSave={saveSub} onCancel={() => setEditing(null)} />

  return (
    <>
      <div className="toolbar">
        <button className="btn" onClick={() => setEditing({})}>{t('Add')}</button>
        <button className="btn sec" disabled={!!busy || subs.length === 0} onClick={() => act('all', () => api.updateSubs(''))}>
          {busy === 'all' ? t('Updating…') : t('Manual subscription All')}</button>
        <button className="btn ghost" disabled={!!busy} onClick={() => act('delall', () => api.deleteSubNodes(''))}>{t('Delete All Subscribe Node')}</button>
      </div>
      {subs.length === 0 && <Section><div className="empty">{t('No entries available')}</div></Section>}
      {subs.map((s) => (
        <Section key={s.id} title={s.remarks || s.url} sub={s.autoUpdate !== 'disable' ? (s.autoUpdate === 'daily' ? t('Every day') : t('Loop Mode')) : null}
          extra={<button className="btn ghost sm" onClick={() => setEditing(s)}>{t('Edit')}</button>}>
          <table className="kv compact">
            <tbody>
              <tr><td>{t('Subscribe URL')}</td><td className="mono ellipsis">{s.url}</td></tr>
              <tr><td>{t('Subscribe Info')}</td><td>{t('Nodes')}: {s.nodeCount || 0} · {s.lastUpdate ? fmtDate(s.lastUpdate) : '-'}</td></tr>
              {s.lastError && <tr><td>{t('Error')}</td><td className="err-text">{s.lastError}</td></tr>}
            </tbody>
          </table>
          <Actions>
            <button className="btn ghost sm" onClick={() => removeSub(s.id)}>{t('Delete')}</button>
            <button className="btn ghost sm" disabled={!!busy} onClick={() => act('d' + s.id, () => api.deleteSubNodes(s.id))}>{t('Delete the subscribed node')}</button>
            <button className="btn sec sm" disabled={!!busy} onClick={() => act('u' + s.id, () => api.updateSubs(s.id))}>
              {busy === 'u' + s.id ? t('Updating…') : t('Manual subscription')}</button>
          </Actions>
        </Section>
      ))}
    </>
  )
}
