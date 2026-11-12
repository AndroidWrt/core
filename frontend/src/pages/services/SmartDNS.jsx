// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import { errorText, resultText } from '@/lib/messages'

export default function SmartDNS() {
  const { t } = useTranslation()
  const toast = useToast()
  const [cfg, setCfg] = useState(null)
  useEffect(() => { api.getConfig().then(setCfg) }, [])
  if (!cfg) return <div className="muted">{t('Loading view…')}</div>
  const d = cfg.dns
  const setD = (k, v) => setCfg({ ...cfg, dns: { ...d, [k]: v } })

  const save = async () => {
    try { toast(resultText(t, await api.saveConfig(cfg)), 'ok') }
    catch (e) { toast(errorText(t, e), 'err') }
  }

  return (
    <>
      <Section title={t('General Settings')}>
        <Field label={t('Port')}>
          <input type="number" value={d.listenPort} onChange={(e) => setD('listenPort', +e.target.value)} />
        </Field>
        <Field label={t('Cache size')}>
          <input type="number" value={d.cacheSize} onChange={(e) => setD('cacheSize', +e.target.value)} />
        </Field>
        <Check label={t('Speed check')} desc={t('Return the fastest IP address among the answers.')} checked={d.speedCheck} onChange={(v) => setD('speedCheck', v)} />
        <Check label={t('Dual-stack IP selection')} checked={d.dualStack} onChange={(v) => setD('dualStack', v)} />
        <Check label={t('Prefetch domains')} checked={d.prefetchDomain} onChange={(v) => setD('prefetchDomain', v)} />
      </Section>

      <p className="cbi-desc">
        <Link to="/services/proxy/basic">{t('Upstream DNS servers are set in Proxy → Basic Settings → DNS.')} →</Link>
      </p>
      <Actions><button className="btn" onClick={save}>{t('Save & Apply')}</button></Actions>
    </>
  )
}
