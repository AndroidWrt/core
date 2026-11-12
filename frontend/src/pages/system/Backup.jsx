// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useRef, useState } from 'react'
import { Link, useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api, setToken } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Section } from '@/components/Form.jsx'
import Modal from '@/components/Modal.jsx'
import { errorText, resultText } from '@/lib/messages'

// Mirrors LuCI "System → Backup / Flash Firmware": backup / restore / factory reset; the firmware part maps to this system's "Software" page
export default function Backup() {
  const { t } = useTranslation()
  const toast = useToast()
  const { onLogout } = useOutletContext()
  const fileRef = useRef(null)
  const [busy, setBusy] = useState('')
  const [files, setFiles] = useState(null) // files pending restore confirmation
  const [confirmReset, setConfirmReset] = useState(false)

  const run = async (key, fn) => {
    setBusy(key)
    try { await fn() } catch (e) { toast(errorText(t, e), 'err') }
    setBusy('')
  }
  const upload = (e) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (file) run('check', async () => setFiles((await api.restoreCheck(file)).files))
  }
  const restore = () => run('restore', async () => {
    const r = await api.restoreApply()
    setFiles(null)
    toast(resultText(t, r), 'ok')
  })
  const reset = () => run('reset', async () => {
    const r = await api.reset()
    setConfirmReset(false)
    toast(resultText(t, r), 'ok')
    setTimeout(() => { setToken(''); onLogout() }, 1500)
  })

  return (
    <>
      <Section title={t('Backup')} sub={t('Click "Generate archive" to download a tar archive of the current configuration files.')}>
        <Field label={t('Download backup')}>
          <button className="btn sec" disabled={!!busy} onClick={() => run('backup', api.downloadBackup)}>{t('Generate archive')}</button>
        </Field>
      </Section>

      <Section title={t('Restore')} sub={t('To restore configuration files, you can upload a previously generated backup archive here. To reset the system to its initial state, click "Perform reset".')}>
        <Field label={t('Reset to defaults')}>
          <button className="btn danger" disabled={!!busy} onClick={() => setConfirmReset(true)}>{t('Perform reset')}</button>
        </Field>
        <Field label={t('Restore backup')} desc={t('Custom files (certificates, scripts) may remain on the system. To prevent this, perform a factory-reset first.')}>
          <input ref={fileRef} type="file" accept=".tar.gz,.tgz,application/gzip" hidden onChange={upload} />
          <button className="btn sec" disabled={!!busy} onClick={() => fileRef.current?.click()}>
            {busy === 'check' ? t('Checking archive…') : t('Upload archive...')}</button>
        </Field>
      </Section>

      <Section title={t('Flash new firmware image')}>
        <Field label={t('Software')}>
          <div className="cbi-static"><Link to="/system/software">{t('Core components are updated on the Software page.')} →</Link></div>
        </Field>
      </Section>

      {files && (
        <Modal title={t('Apply backup?')} onClose={() => !busy && setFiles(null)}>
          <p>{t('The uploaded backup archive appears to be valid and contains the files listed below. Press "Continue" to restore the backup and restart the services, or "Cancel" to abort the operation.')}</p>
          <ul className="files">{files.map((f) => <li key={f}>{f}</li>)}</ul>
          <div className="cbi-actions">
            <button className="btn ghost" disabled={!!busy} onClick={() => setFiles(null)}>{t('Cancel')}</button>
            <button className="btn" disabled={!!busy} onClick={restore}>{t('Continue')}</button>
          </div>
        </Modal>
      )}
      {confirmReset && (
        <Modal title={t('Reset to defaults')} onClose={() => !busy && setConfirmReset(false)}>
          <p>{t('Do you really want to erase all settings?')}</p>
          <div className="cbi-actions">
            <button className="btn ghost" disabled={!!busy} onClick={() => setConfirmReset(false)}>{t('Cancel')}</button>
            <button className="btn danger" disabled={!!busy} onClick={reset}>{busy === 'reset' ? t('Erasing...') : t('Perform reset')}</button>
          </div>
        </Modal>
      )}
    </>
  )
}
