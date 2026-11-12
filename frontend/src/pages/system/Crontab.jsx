// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Section, Actions } from '@/components/Form.jsx'
import { errorText, resultText } from '@/lib/messages'

// Mirrors LuCI "System → Scheduled Tasks": the crontab as text (etc/crontab, Vixie cron syntax)
export default function Crontab() {
  const { t } = useTranslation()
  // The link sits where %s is, so every language can place it
  const logHint = t('Jobs run as root through /system/bin/sh. Their output goes to the cron log in %s.').split('%s')
  const toast = useToast()
  const [text, setText] = useState(null)
  useEffect(() => { api.crontab().then((x) => setText(x.text)).catch((e) => toast(errorText(t, e), 'err')) }, [])
  if (text === null) return <div className="muted">{t('Loading view…')}</div>
  const save = async () => {
    try { toast(resultText(t, await api.saveCrontab(text)), 'ok') } catch (e) { toast(errorText(t, e), 'err') }
  }
  return (
    <>
      <Section title={t('Scheduled Tasks')} sub={t('This is the system crontab in which scheduled tasks can be defined.')}>
        <textarea className="crontab" rows={14} spellCheck={false} value={text} onChange={(e) => setText(e.target.value)}
          placeholder={'# min hour day month weekday command\n0 4 * * * /system/bin/svc power reboot\n*/30 * * * * echo alive'} />
        <p className="cbi-desc">{logHint[0]}<Link to="/status/syslog">{t('System Log')}</Link>{logHint[1]}</p>
      </Section>
      <Actions><button className="btn" onClick={save}>{t('Save')}</button></Actions>
    </>
  )
}
