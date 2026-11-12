// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'

export default function SystemLog() {
  const { t } = useTranslation()
  const [name, setName] = useState('reborn')
  const [text, setText] = useState('')
  const [auto, setAuto] = useState(false)
  const preRef = useRef(null)

  const load = async (n) => {
    const tx = await api.logs(n || name)
    setText(tx || '')
    requestAnimationFrame(() => { if (preRef.current) preRef.current.scrollTop = preRef.current.scrollHeight })
  }
  useEffect(() => { load(name) }, [name])
  useEffect(() => {
    if (!auto) return
    const tm = setInterval(() => load(name), 2000)
    return () => clearInterval(tm)
  }, [auto, name])

  return (
    <div className="card">
      <h3>{t('System Log')}</h3>
      <div className="toolbar">
        <select value={name} onChange={(e) => setName(e.target.value)}>
          <option value="reborn">AndroidWrt</option>
          <option value="xray">Xray</option>
          <option value="xray-access">Xray ({t('Access log')})</option>
          <option value="smartdns">SmartDNS</option>
          <option value="cron">{t('Scheduled Tasks')}</option>
        </select>
        <button className="btn sec sm" onClick={() => load(name)}>{t('Reload')}</button>
        <label className="check"><input type="checkbox" checked={auto} onChange={(e) => setAuto(e.target.checked)} /> {t('Auto refresh')}</label>
      </div>
      <pre className="log" ref={preRef}>{text || t('No entries available')}</pre>
    </div>
  )
}
