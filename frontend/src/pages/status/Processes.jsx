// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Section } from '@/components/Form.jsx'
import Table from '@/components/Table.jsx'
import { CapButton } from '@/components/Gate.jsx'
import { errorText } from '@/lib/messages'

// Mirrors LuCI "Status → Processes". CPU usage is measured between two refreshes, so the first load shows 0.
export default function Processes() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [list, setList] = useState(null)
  const [q, setQ] = useState('')
  const load = () => api.procs().then(setList).catch(() => {})
  useEffect(() => { load(); const tm = setInterval(load, 5000); return () => clearInterval(tm) }, [])
  const signal = async (pid, sig) => {
    try { await api.procSignal(pid, sig) } catch (e) { toast(errorText(t, e), 'err') }
    load()
  }
  if (!list) return <div className="muted">{t('Loading view…')}</div>
  const ql = q.trim().toLowerCase()
  const rows = (ql ? list.filter((p) => p.command.toLowerCase().includes(ql) || String(p.pid) === ql || p.user.includes(ql)) : list).slice(0, 300)
  const cap = status?.caps?.processKill
  return (
    <Section title={t('Processes')} sub={t('This list gives an overview over currently running system processes and their status.')}
      extra={<input className="proc-search" value={q} placeholder={t('Filter')} onChange={(e) => setQ(e.target.value)} />}>
      <Table rows={rows} rowKey={(p) => p.pid} empty={t('No information available')} cols={[
        { title: t('PID'), render: (p) => p.pid },
        { title: t('Owner'), render: (p) => p.user },
        { title: t('Command'), mono: true, render: (p) => <span className="proc-cmd" title={p.command}>{p.command}</span> },
        { title: t('CPU usage (%)'), render: (p) => p.cpu.toFixed(1) },
        { title: t('Memory usage (%)'), render: (p) => p.mem.toFixed(1) },
        { title: '', end: true, render: (p) => (
          <span className="row-actions nowrap">
            <CapButton cap={cap} className="btn ghost sm" onClick={() => signal(p.pid, 'HUP')}>{t('Hang Up')}</CapButton>
            <CapButton cap={cap} className="btn ghost sm" onClick={() => signal(p.pid, 'TERM')}>{t('Terminate')}</CapButton>
            <CapButton cap={cap} className="btn ghost sm" onClick={() => signal(p.pid, 'KILL')}>{t('Kill')}</CapButton>
          </span>) },
      ]} />
    </Section>
  )
}
