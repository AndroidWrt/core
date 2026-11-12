// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import Gate, { CapButton } from '@/components/Gate.jsx'
import { ERRORS, errorText, resultText } from '@/lib/messages'
import { fmtDate, fmtBytes, pct } from '@/lib/format'
import Table from '@/components/Table.jsx'

// AndroidWrt Lite: the app that carries rebornd and the cores, updated from a manifest (reborn/liteupdate.go).
// The source stays editable when no source is set yet; checking and installing are greyed out with the reason.
function LiteSection({ caps }) {
  const { t } = useTranslation()
  const toast = useToast()
  const [d, setD] = useState(null)
  const [cfg, setCfg] = useState(null)
  const [busy, setBusy] = useState('')
  const load = (keepForm) => api.lite().then((x) => { setD(x); if (!keepForm) setCfg(x.config) }).catch(() => {})
  useEffect(() => { load(false) }, [])
  // While installing: follow the download. rebornd restarts at the end, so polls fail for a moment; the last
  // answer (installing) stays until the new rebornd replies
  useEffect(() => {
    if (!d?.installing) return
    const tm = setInterval(() => load(true), 2000)
    return () => clearInterval(tm)
  }, [d?.installing])
  if (!d || !cfg) return null
  const cap = caps?.liteUpdate
  const set = (k) => (v) => setCfg({ ...cfg, [k]: v })
  const inst = d.installed || {}
  const newer = d.latest && d.latest.versionCode > (inst.versionCode || 0)
  const act = async (what, fn) => {
    setBusy(what)
    try {
      const r = await fn()
      if (what !== 'check') toast(resultText(t, r), 'ok')
      else if (r.versionCode > (inst.versionCode || 0)) toast(t('Version {{version}} is available.', { version: r.versionName }), 'ok')
      else toast(t(ERRORS.up_to_date), 'ok')
    } catch (e) { toast(errorText(t, e), 'err') }
    setBusy('')
    load(what === 'install')
  }
  const save = () => act('save', () => api.saveLite(cfg))
  const versionOf = (v) => (v?.versionName ? `${v.versionName} (${v.versionCode})` : '-')

  return (
    <Section title="AndroidWrt Lite" sub={t('The app that installs AndroidWrt on this device and starts it after boot.')}>
      <Field label={t('Installed')}><div className="cbi-static">{inst.present ? <span className="mono">{versionOf(inst)}</span> : t('Not installed')}</div></Field>
      <Field label={t('Available')}>
        <div className="cbi-static">
          <span className="mono">{versionOf(d.latest)}</span>
          {newer && <span className="pill warn" style={{ marginInlineStart: 6 }}>{t('Update')}</span>}
          {d.lastCheck > 0 && <span className="muted small" style={{ marginInlineStart: 8 }}>{t('Last check')}: {fmtDate(d.lastCheck)}</span>}
        </div>
      </Field>
      {d.latest?.notes && <Field label={t('Release notes')}><div className="cbi-static small" style={{ whiteSpace: 'pre-wrap' }}>{d.latest.notes}</div></Field>}
      {d.installing && (
        <Field label={t('Downloading…')}>
          <div className="cbi-static mono">{fmtBytes(d.done)} / {fmtBytes(d.size)} ({pct(d.done, d.size)}%)</div>
        </Field>)}
      {d.error && !d.installing && <p className="warnbox">{d.error}</p>}
      <Gate cap={caps?.root}>
        <Field label={t('Update source')} desc={t('URL of the update manifest (androidwrt-lite.json, written by android/build.sh next to the APK).')}>
          <input className="mono" value={cfg.source} placeholder={d.defaultSource || 'https://…/androidwrt-lite.json'} onChange={(e) => set('source')(e.target.value)} />
        </Field>
        <Check label={t('Install updates automatically')} desc={t('Checked once a day. AndroidWrt restarts for a few seconds after an update.')}
          checked={cfg.auto} onChange={set('auto')} />
        <Check label={t('Download via proxy')} checked={cfg.viaProxy} onChange={set('viaProxy')} />
      </Gate>
      <Actions>
        {cap && !cap.ok && <span className="muted small">{t(ERRORS[cap.reason] || ERRORS.not_supported)}</span>}
        <button className="btn sec" disabled={!!busy || !caps?.root?.ok} onClick={save}>{t('Save')}</button>
        <CapButton className="btn sec" cap={cap} disabled={!!busy} onClick={() => act('check', api.liteCheck)}>
          {busy === 'check' ? t('Checking…') : t('Check for updates')}
        </CapButton>
        <CapButton className="btn" cap={cap} disabled={!!busy || d.installing || !newer} onClick={() => act('install', api.liteInstall)}>
          {busy === 'install' || d.installing ? t('Updating…') : t('Install update')}
        </CapButton>
      </Actions>
    </Section>
  )
}

// System → Software: core components (Xray / SmartDNS / Geo data) and the Lite app
export default function Software() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [viaProxy, setViaProxy] = useState(true)
  const [infos, setInfos] = useState(null)
  const [busy, setBusy] = useState('')

  const check = async () => {
    setBusy('check')
    try { setInfos(await api.updateCheck(viaProxy)) }
    catch (e) { toast(errorText(t, e), 'err') }
    setBusy('')
  }
  const run = async (component) => {
    setBusy(component)
    try { toast(resultText(t, await api.doUpdate(component, viaProxy)), 'ok') }
    catch (e) { toast(errorText(t, e), 'err') }
    setBusy('')
  }

  const rows = [
    { id: 'xray', name: 'Xray' },
    { id: 'smartdns', name: 'SmartDNS' },
    { id: 'geo', name: t('GeoIP / GeoSite data') },
  ]
  const info = (id) => infos?.find((i) => i.component === id)
  // Current version: xray prints "Xray 26.10.21 (...)", smartdns prints "smartdns 1.2026... (Release48.4)"
  const installed = (id) => {
    const v = id === 'xray' ? status?.coreVers?.xray : id === 'smartdns' ? status?.coreVers?.smartdns : ''
    if (!v) return info(id)?.current || '-'
    const rel = v.match(/\((Release[^)]+)\)/)
    return rel ? rel[1] : (v.split(' ')[1] || v)
  }

  return (
    <>
      <Section title={t('Software')} sub={t('Core components are downloaded from their official GitHub releases (arm64).')}>
        <Check label={t('Download via proxy')} desc={t('Use the local Xray proxy when GitHub is not reachable directly.')}
          checked={viaProxy} onChange={setViaProxy} />
        <Table rows={rows} rowKey={(r) => r.id} cols={[
          { title: t('Name'), render: (r) => <b>{r.name}</b> },
          { title: t('Installed'), render: (r) => <span className="mono">{installed(r.id)}</span> },
          { title: t('Available'), render: (r) => (<>{info(r.id)?.latest || '-'}{info(r.id)?.hasUpdate && <span className="pill warn" style={{ marginInlineStart: 6 }}>{t('Update')}</span>}</>) },
          { title: t('Actions'), end: true, render: (r) => (
            <button className="btn sec sm" disabled={!!busy} onClick={() => run(r.id)}>
              {busy === r.id ? t('Updating…') : t('Update')}
            </button>) },
        ]} />
      </Section>
      <Actions><button className="btn" disabled={!!busy} onClick={check}>{busy === 'check' ? t('Checking…') : t('Check for updates')}</button></Actions>
      <LiteSection caps={status?.caps} />
    </>
  )
}
