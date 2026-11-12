// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Section, Actions } from '@/components/Form.jsx'
import Gate, { CapButton } from '@/components/Gate.jsx'
import Modal from '@/components/Modal.jsx'
import { errorText } from '@/lib/messages'

// Mirrors LuCI "System → Reboot". After the request the page waits for the panel to answer again, then reloads.
export default function Reboot() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [confirm, setConfirm] = useState(false)
  const [phase, setPhase] = useState('') // '' | rebooting | waiting | unreachable
  const [temporary, setTemporary] = useState(false)
  useEffect(() => { api.sysinfo().then((s) => setTemporary(!!s.rootTemporary)).catch(() => {}) }, [])

  useEffect(() => {
    if (phase !== 'waiting' && phase !== 'unreachable') return
    const started = Date.now()
    const tm = setInterval(async () => {
      try { await api.ui(); window.location.reload() } catch {
        if (Date.now() - started > 5 * 60 * 1000) setPhase('unreachable')
      }
    }, 5000)
    return () => clearInterval(tm)
  }, [phase])

  const reboot = async () => {
    setConfirm(false)
    try {
      await api.reboot()
      setPhase('rebooting')
      setTimeout(() => setPhase('waiting'), 15000)
    } catch (e) { toast(errorText(t, e), 'err') }
  }

  return (
    <Gate cap={status?.caps?.reboot}>
      <Section title={t('Reboot')} sub={t('Reboots the operating system of your device')}>
        {temporary && <p className="warnbox">{t('Root on this device is temporary (it is lost on every reboot). After the reboot, AndroidWrt only comes back once root has been obtained again; with the AndroidWrt Lite app installed that happens automatically.')}</p>}
        {phase && (
          <p className="cbi-desc">
            {phase === 'rebooting' && t('Rebooting…')}
            {phase === 'waiting' && t('Waiting for device...')}
            {phase === 'unreachable' && <span className="err-text">{t('Device unreachable!')}</span>}
          </p>
        )}
      </Section>
      <Actions>
        <CapButton cap={status?.caps?.reboot} className="btn danger" disabled={!!phase} onClick={() => setConfirm(true)}>{t('Perform reboot')}</CapButton>
      </Actions>
      {confirm && (
        <Modal title={t('Reboot')} onClose={() => setConfirm(false)}>
          <p>{t('Reboot the device now? Hotspot clients lose their connection until it is back.')}</p>
          <Actions>
            <button className="btn ghost" onClick={() => setConfirm(false)}>{t('Cancel')}</button>
            <button className="btn danger" onClick={reboot}>{t('Perform reboot')}</button>
          </Actions>
        </Modal>
      )}
    </Gate>
  )
}
