// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import Tabs from '@/components/Tabs.jsx'
import Table from '@/components/Table.jsx'
import { Section } from '@/components/Form.jsx'

// Mirrors LuCI "Status → Routing": IPv4/IPv6 Routing tabs, with Active Routes / Active Rules tables
function Routes({ t, title, rows }) {
  return (
    <Section title={title}>
      <Table rows={rows} empty={t('No entries available')} cols={[
        { title: t('Target'), mono: true, render: (r) => (r.type !== 'unicast' ? `${r.type} ` : '') + r.target },
        { title: t('Gateway'), mono: true, render: (r) => r.gateway || '-' },
        { title: t('Device'), render: (r) => r.device || '-' },
        { title: t('Table'), render: (r) => r.table },
        { title: t('Protocol'), render: (r) => r.protocol || '-' },
        { title: t('Metric'), render: (r) => r.metric || '-' },
      ]} />
    </Section>
  )
}

function Rules({ t, title, rows }) {
  return (
    <Section title={title} sub={t('The following rules are currently active on this system.')}>
      <Table rows={rows} empty={t('No entries available')} cols={[
        { title: t('Priority'), width: 96, render: (r) => r.priority },
        { title: t('Rule'), mono: true, render: (r) => r.rule },
      ]} />
    </Section>
  )
}

export default function Routing() {
  const { t } = useTranslation()
  const [r, setR] = useState(null)
  useEffect(() => { api.routes().then(setR).catch(() => setR({})) }, [])
  if (!r) return <div className="muted">{t('Loading view…')}</div>
  return (
    <Tabs tabs={[
      { id: 'v4', title: t('IPv4 Routing'), render: () => (<>
        <Routes t={t} title={t('Active IPv4 Routes')} rows={r.v4} />
        <Rules t={t} title={t('Active IPv4 Rules')} rows={r.rules4} />
      </>) },
      { id: 'v6', title: t('IPv6 Routing'), render: () => (<>
        <Routes t={t} title={t('Active IPv6 Routes')} rows={r.v6} />
        <Rules t={t} title={t('Active IPv6 Rules')} rows={r.rules6} />
      </>) },
    ]} />
  )
}
