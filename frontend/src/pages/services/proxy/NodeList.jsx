// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Section, Actions } from '@/components/Form.jsx'
import { errorText } from '@/lib/messages'
import { useProxy } from './ProxyApp.jsx'

const emptyNode = {
  type: 'vless', name: '', address: '', port: 443, uuid: '', password: '',
  method: 'aes-128-gcm', network: 'tcp', security: 'none', sni: '', host: '',
  path: '', flow: '', fp: 'chrome', pbk: '', sid: '', group: '',
}

function NodeForm({ initial, onSave, onCancel }) {
  const { t } = useTranslation()
  const [f, setF] = useState({ ...emptyNode, ...initial })
  const upd = (k) => (e) => setF({ ...f, [k]: k === 'port' ? +e.target.value : e.target.value })
  const isSS = f.type === 'shadowsocks'
  const needUUID = f.type === 'vmess' || f.type === 'vless'
  return (
    <Section title={initial?.id ? t('Edit') : t('Add')}>
      <Field label={t('Node Remarks')}><input value={f.name} onChange={upd('name')} /></Field>
      <Field label={t('Type')}>
        <select value={f.type} onChange={upd('type')}>
          <option value="vless">VLESS</option><option value="vmess">VMess</option>
          <option value="trojan">Trojan</option><option value="shadowsocks">Shadowsocks</option><option value="socks">SOCKS5</option>
        </select>
      </Field>
      <Field label={t('Address')}><input className="mono" value={f.address} onChange={upd('address')} placeholder="example.com" /></Field>
      <Field label={t('Port')}><input type="number" value={f.port} onChange={upd('port')} /></Field>
      {needUUID ? <Field label="UUID"><input className="mono" value={f.uuid} onChange={upd('uuid')} /></Field>
        : <Field label={t('Password')}><input value={f.password} onChange={upd('password')} /></Field>}
      {isSS && <Field label={t('Encryption')}><input value={f.method} onChange={upd('method')} /></Field>}
      {!isSS && (
        <>
          <Field label={t('Transport')}>
            <select value={f.network} onChange={upd('network')}>
              <option>tcp</option><option>ws</option><option>grpc</option><option>h2</option><option>httpupgrade</option>
            </select>
          </Field>
          <Field label="TLS">
            <select value={f.security} onChange={upd('security')}>
              <option value="none">{t('none')}</option><option value="tls">TLS</option><option value="reality">REALITY</option>
            </select>
          </Field>
          {f.security !== 'none' && <Field label="SNI"><input className="mono" value={f.sni} onChange={upd('sni')} /></Field>}
          {f.network !== 'tcp' && <Field label={t('Host')}><input className="mono" value={f.host} onChange={upd('host')} /></Field>}
          {f.network !== 'tcp' && <Field label={t('Path')}><input className="mono" value={f.path} onChange={upd('path')} /></Field>}
          {f.type === 'vless' && <Field label="Flow"><input className="mono" value={f.flow} onChange={upd('flow')} placeholder="xtls-rprx-vision" /></Field>}
          {f.security !== 'none' && <Field label="uTLS"><input className="mono" value={f.fp} onChange={upd('fp')} placeholder="chrome" /></Field>}
          {f.security === 'reality' && <Field label={t('Public Key')}><input className="mono" value={f.pbk} onChange={upd('pbk')} /></Field>}
          {f.security === 'reality' && <Field label="Short ID"><input className="mono" value={f.sid} onChange={upd('sid')} /></Field>}
        </>
      )}
      <Actions>
        <button className="btn ghost" onClick={onCancel}>{t('Cancel')}</button>
        <button className="btn" onClick={() => onSave(f)}>{t('Save')}</button>
      </Actions>
    </Section>
  )
}

function Latency({ ms }) {
  if (ms === undefined) return null
  const cls = ms < 0 ? 'off' : ms < 200 ? 'on' : 'warn'
  return <span className={'pill ' + cls}>{ms < 0 ? 'timeout' : `${ms} ms`}</span>
}

export default function NodeList() {
  const { t } = useTranslation()
  const toast = useToast()
  const { cfg, reload } = useProxy()
  const [editing, setEditing] = useState(null) // null | {} | node
  const [links, setLinks] = useState('')
  const [lat, setLat] = useState({})
  const [pinging, setPinging] = useState(false)
  const nodes = cfg.nodes || []
  const active = cfg.proxy.tcpNode

  const run = async (fn) => { try { await fn() } catch (e) { toast(errorText(t, e), 'err') } }
  const ping = () => run(async () => { setPinging(true); try { setLat(await api.pingNodes([])) } finally { setPinging(false) } })
  const use = (id) => run(async () => { await api.activateNode(id); await reload() })
  const del = (id) => run(async () => { await api.deleteNode(id); await reload() })
  const saveNode = (n) => run(async () => { await api.saveNode(n); setEditing(null); await reload() })
  const importLinks = () => run(async () => {
    const r = await api.importNodes(links, '')
    toast(t('{{n}} nodes imported.', { n: r.imported }), 'ok'); setLinks(''); await reload()
  })

  const groups = {}
  for (const n of nodes) (groups[n.group || ''] ||= []).push(n)

  if (editing) return <NodeForm initial={editing} onSave={saveNode} onCancel={() => setEditing(null)} />

  return (
    <>
      <div className="toolbar">
        <button className="btn" onClick={() => setEditing({})}>{t('Add')}</button>
        <button className="btn sec" disabled={pinging || nodes.length === 0} onClick={ping}>{pinging ? t('Checking…') : 'TCPing'}</button>
        <span className="muted small">{t('Nodes')}: {nodes.length}</span>
      </div>

      {nodes.length === 0 && <Section><div className="empty">{t('No proxy nodes configured yet. Add a node or a subscription first.')}</div></Section>}
      {Object.keys(groups).sort().map((g) => (
        <Section key={g} title={g || t('default')} sub={String(groups[g].length)}>
          {groups[g].map((n) => (
            <div className={'node' + (n.id === active ? ' active' : '')} key={n.id}>
              <span className="tag">{n.type}</span>
              <div className="meta">
                <div className="name">{n.name || n.address}</div>
                <div className="sub mono">{n.address}:{n.port} · {n.network || 'tcp'} · {n.security || 'none'}</div>
              </div>
              <div className="node-x">
                <Latency ms={lat[n.id]} />
                {n.id === active ? <span className="pill on">{t('Active')}</span>
                  : <button className="btn sec sm" onClick={() => use(n.id)}>{t('Use')}</button>}
                <button className="btn ghost sm" onClick={() => setEditing(n)}>{t('Edit')}</button>
                <button className="btn ghost sm" onClick={() => del(n.id)}>{t('Delete')}</button>
              </div>
            </div>
          ))}
        </Section>
      ))}

      <Section title={t('Share links')}>
        <Field label={t('Share links')} wide>
          <textarea className="mono" placeholder={t('Paste vmess://, vless://, trojan:// or ss:// links, one per line, or a base64 subscription.')}
            value={links} onChange={(e) => setLinks(e.target.value)} />
        </Field>
        <Actions><button className="btn sec" disabled={!links.trim()} onClick={importLinks}>{t('Import')}</button></Actions>
      </Section>
    </>
  )
}
