// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import Table from '@/components/Table.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import { useProxy } from './ProxyApp.jsx'
import { NodeSelect, ListBox } from './shared.jsx'

const emptyRule = { enabled: true, remarks: '', sources: [], mode: 'proxy', tcpNode: '', udpNode: '' }

// Mirrors Passwall "Access control": assign a proxy mode and node to clients by source (IP / CIDR / MAC)
function ACLForm({ initial, clients, nodes, onSave, onCancel }) {
  const { t } = useTranslation()
  const [f, setF] = useState({ ...emptyRule, ...initial })
  const set = (k) => (v) => setF({ ...f, [k]: v })
  const addClient = (v) => v && !f.sources.includes(v) && set('sources')([...f.sources, v])
  return (
    <Section title={initial?.id ? t('Edit') : t('Add')}>
      <Check label={t('Enable')} checked={f.enabled} onChange={set('enabled')} />
      <Field label={t('Remarks')}><input value={f.remarks} onChange={(e) => set('remarks')(e.target.value)} /></Field>
      <Field label={t('Source')} desc={t('Example:') + ' 192.168.43.10 / 192.168.43.0/24 / 11:22:33:44:55:66'}>
        <ListBox rows={4} value={f.sources} onChange={set('sources')} />
        {clients.length > 0 && (
          <select className="mt" value="" onChange={(e) => addClient(e.target.value)}>
            <option value="">{t('Associated Stations')} …</option>
            {clients.map((c) => (
              <React.Fragment key={c.mac}>
                {c.ip && <option value={c.ip}>{c.ip}{c.name ? ` (${c.name})` : ''}</option>}
                <option value={c.mac}>{c.mac}{c.name ? ` (${c.name})` : ''}</option>
              </React.Fragment>
            ))}
          </select>
        )}
      </Field>
      <Field label={t('Mode')}>
        <select value={f.mode} onChange={(e) => set('mode')(e.target.value)}>
          <option value="proxy">{t('Proxy')}</option><option value="direct">{t('No Proxy')}</option>
        </select>
      </Field>
      {f.mode === 'proxy' && (
        <>
          {f.sources.some((s) => /^([0-9a-f]{2}[:-]){5}[0-9a-f]{2}$/i.test(s)) &&
            <p className="cbi-desc warn-text">{t('MAC addresses only take effect in No Proxy mode; use an IP address to select a node.')}</p>}
          <Field label={t('Proxy Node')} desc={t('Follows the global proxy settings when left on the global node.')}>
            <NodeSelect nodes={nodes} value={f.tcpNode} onChange={set('tcpNode')} allowEmpty={t('Use global config')} />
          </Field>
        </>
      )}
      <Actions>
        <button className="btn ghost" onClick={onCancel}>{t('Cancel')}</button>
        <button className="btn" disabled={f.sources.length === 0} onClick={() => onSave({ ...f, udpNode: f.mode === 'proxy' && f.tcpNode ? '_tcp' : '' })}>{t('Save')}</button>
      </Actions>
    </Section>
  )
}

export default function ACL() {
  const { t } = useTranslation()
  const { cfg, update, save, status } = useProxy()
  const [editing, setEditing] = useState(null)
  const acl = cfg.acl || []
  const nodes = cfg.nodes || []
  const nodeName = (id) => {
    if (!id) return t('Use global config')
    const n = nodes.find((x) => x.id === id)
    return n ? n.name || n.address : id
  }

  const saveRule = (f) => {
    const list = f.id ? acl.map((x) => (x.id === f.id ? f : x)) : [...acl, { ...f, id: 'a' + Date.now() }]
    setEditing(null)
    save({ ...cfg, acl: list })
  }
  const toggle = (id, v) => update('acl', acl.map((x) => (x.id === id ? { ...x, enabled: v } : x)))

  if (editing) return <ACLForm initial={editing} clients={status?.clients || []} nodes={nodes} onSave={saveRule} onCancel={() => setEditing(null)} />

  return (
    <>
      <Section title={t('Access control')} sub={t('Rules are matched from top to bottom.')}
        extra={<button className="btn sm" onClick={() => setEditing({})}>{t('Add')}</button>}>
        <Table rows={acl} rowKey={(x) => x.id} empty={t('No entries available')} cols={[
          { title: t('Enable'), width: '4.5rem', render: (x) => (
            <label className="switch sm"><input type="checkbox" checked={!!x.enabled} onChange={(e) => toggle(x.id, e.target.checked)} /><span className="slider" /></label>) },
          { title: t('Remarks'), render: (x) => x.remarks || '-' },
          { title: t('Source'), mono: true, render: (x) => (x.sources || []).join(', ') },
          { title: t('Mode'), render: (x) => (x.mode === 'direct' ? t('No Proxy') : `${t('Proxy')} · ${nodeName(x.tcpNode)}`) },
          { title: t('Actions'), end: true, render: (x) => (
            <span className="row-actions">
              <button className="btn ghost sm" onClick={() => setEditing(x)}>{t('Edit')}</button>
              <button className="btn ghost sm" onClick={() => update('acl', acl.filter((y) => y.id !== x.id))}>{t('Delete')}</button>
            </span>) },
        ]} />
      </Section>
      <Actions><button className="btn" onClick={() => save()}>{t('Save & Apply')}</button></Actions>
    </>
  )
}
