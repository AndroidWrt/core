// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect, useRef } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import Gate from '@/components/Gate.jsx'
import { errorText } from '@/lib/messages'

// Mirrors LuCI "Status → Kernel Log" (dmesg)
export default function KernelLog() {
  const { t } = useTranslation()
  const { status } = useOutletContext()
  const [text, setText] = useState('')
  const pre = useRef(null)
  const cap = status?.caps?.dmesg
  const load = () => api.dmesg().then((x) => {
    setText(x)
    requestAnimationFrame(() => { if (pre.current) pre.current.scrollTop = pre.current.scrollHeight })
  }).catch((e) => setText(errorText(t, e)))
  useEffect(() => { if (cap?.ok) load() }, [cap?.ok])
  return (
    <Gate cap={cap}>
      <div className="card">
        <div className="card-h">
          <h3>{t('Kernel Log')}</h3>
          <div className="card-x"><button className="btn sec sm" onClick={load}>{t('Reload')}</button></div>
        </div>
        <pre className="log" ref={pre}>{text || t('No entries available')}</pre>
      </div>
    </Gate>
  )
}
