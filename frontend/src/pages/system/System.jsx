// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Section, Actions } from '@/components/Form.jsx'
import Tabs from '@/components/Tabs.jsx'
import { LANGUAGES } from '@/lib/i18n'
import { useLangSetting } from '@/App.jsx'
import { useThemeMode } from '@/lib/theme'
import { fmtDate } from '@/lib/format'
import { errorText } from '@/lib/messages'

// Mirrors LuCI "System → System": General Settings / Language and Style
export default function System() {
  const { t } = useTranslation()
  const toast = useToast()
  const { onHostname } = useOutletContext()
  const { setting, setSetting } = useLangSetting()
  const [mode, setMode] = useThemeMode()
  const [sys, setSys] = useState(null)
  const [si, setSi] = useState(null)
  const [lang, setLang] = useState(setting)

  useEffect(() => {
    api.system().then(setSys).catch(() => {})
    api.sysinfo().then(setSi).catch(() => {})
  }, [])
  if (!sys || !si) return <div className="muted">{t('Loading view…')}</div>

  const save = async () => {
    try {
      const r = await api.saveSystem({ ...sys, lang })
      setSys(r); onHostname?.(r.hostname)
      await setSetting(r.lang)
      toast(t('Configuration changes applied.'), 'ok')
    } catch (e) { toast(errorText(t, e), 'err') }
  }

  const root = si.rootMethod
    ? (si.rootTemporary ? t('{{method}} (temporary, lost on reboot)', { method: si.rootMethod }) : si.rootMethod)
    : t('Not available')

  return (
    <>
      <Tabs tabs={[
        { id: 'general', title: t('General Settings'), render: () => (
          <Section>
            <Field label={t('Local Time')}><div className="cbi-static">{fmtDate(si.localTime)}</div></Field>
            <Field label={t('Hostname')}>
              <input value={sys.hostname} onChange={(e) => setSys({ ...sys, hostname: e.target.value })} />
            </Field>
            <Field label={t('Model')}><div className="cbi-static">{si.model}</div></Field>
            <Field label={t('Firmware Version')}><div className="cbi-static">{si.firmware}</div></Field>
            <Field label={t('Kernel Version')}><div className="cbi-static mono">{si.kernel}</div></Field>
            <Field label="Android"><div className="cbi-static">{si.android}</div></Field>
            <Field label={t('Root')}><div className="cbi-static">{root}</div></Field>
            <Field label="SELinux"><div className="cbi-static">{si.selinux || '-'}</div></Field>
          </Section>
        ) },
        { id: 'language', title: t('Language and Style'), render: () => (
          <Section>
            <Field label={t('Language')}>
              <select value={lang} onChange={(e) => setLang(e.target.value)}>
                <option value="auto">{t('auto')}</option>
                {LANGUAGES.map((l) => <option key={l.key} value={l.key}>{l.name}</option>)}
              </select>
            </Field>
            <Field label={t('Design')} desc={t('Stored in this browser only.')}>
              <select value={mode} onChange={(e) => setMode(e.target.value)}>
                <option value="auto">{t('auto')}</option>
                <option value="light">{t('Light')}</option>
                <option value="dark">{t('Dark')}</option>
              </select>
            </Field>
          </Section>
        ) },
      ]} />
      <Actions><button className="btn" onClick={save}>{t('Save & Apply')}</button></Actions>
    </>
  )
}
