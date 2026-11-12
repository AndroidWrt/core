// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { TbKey } from 'react-icons/tb'
import { api, setToken } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import Tabs from '@/components/Tabs.jsx'
import Modal from '@/components/Modal.jsx'
import RichText from '@/components/RichText.jsx'
import { errorText, resultText } from '@/lib/messages'

// Mirrors LuCI "System → Administration": Router Password / SSH Access / SSH-Keys
export default function Administration() {
  const { t } = useTranslation()
  return (
    <Tabs tabs={[
      { id: 'password', title: t('Router Password'), render: () => <RouterPassword /> },
      { id: 'ssh', title: t('SSH Access'), render: () => <SSHAccess /> },
      { id: 'keys', title: t('SSH-Keys'), render: () => <SSHKeys /> },
    ]} />
  )
}

function SSHAccess() {
  const { t } = useTranslation()
  const toast = useToast()
  const [d, setD] = useState(null)
  const [f, setF] = useState(null)
  const load = () => api.ssh().then((x) => { setD(x); setF(x.config) }).catch((e) => toast(errorText(t, e), 'err'))
  useEffect(() => { load() }, [])
  if (!f) return <div className="muted">{t('Loading view…')}</div>
  const set = (k) => (v) => setF({ ...f, [k]: v })
  const save = async () => {
    try { toast(resultText(t, await api.saveSSH(f)), 'ok') } catch (e) { toast(errorText(t, e), 'err') }
    load()
  }
  const devs = (n) => (d.networks?.[n] || []).join(', ')

  return (
    <>
      <Section title={t('Dropbear Instance')}
        sub={<RichText s={t('Dropbear offers <abbr title="Secure Shell">SSH</abbr> network shell access and an integrated <abbr title="Secure Copy">SCP</abbr> server')} />}>
        <Field label={t('Status')}>
          <div className="cbi-static">
            {d.running ? <span className="pill on">{t('RUNNING')}</span> : <span className="pill off">{t('NOT RUNNING')}</span>}
            {d.error && <span className="err-text small"> {d.error}</span>}
          </div>
        </Field>
        <Check label={t('Enable Instance')} desc={<RichText s={t('Enable <abbr title="Secure Shell">SSH</abbr> service instance')} />}
          checked={f.enabled} onChange={set('enabled')} />
        <Field label={t('Interface')} desc={t('Listen only on the given interface or, if unspecified, on all')}>
          <select value={f.interface} onChange={(e) => set('interface')(e.target.value)}>
            <option value="">{t('unspecified')}</option>
            <option value="lan">lan{devs('lan') && ` (${devs('lan')})`}</option>
            <option value="wan">wan{devs('wan') && ` (${devs('wan')})`}</option>
          </select>
        </Field>
        <Field label={t('Port')}><input type="number" min="1" max="65535" value={f.port} onChange={(e) => set('port')(+e.target.value)} /></Field>
        <Check label={t('Password authentication')} desc={<RichText s={t('Allow <abbr title="Secure Shell">SSH</abbr> password authentication')} />}
          checked={f.passwordAuth} onChange={set('passwordAuth')} />
        <Check label={t('Allow root logins with password')} desc={<RichText s={t('Allow the <em>root</em> user to log in with password')} />}
          checked={f.rootPasswordAuth} onChange={set('rootPasswordAuth')} />
        <Check label={t('Gateway Ports')} desc={t('Allow remote hosts to connect to local SSH forwarded ports')}
          checked={f.gatewayPorts} onChange={set('gatewayPorts')} />
        <p className="cbi-desc">
          {t('Log in as root with the router password. The configuration files are in {{dir}}; changes saved there are applied automatically.', { dir: d.etcDir })}
        </p>
        {d.hostKeys?.length > 0 && (
          <table className="kv compact">
            <tbody>{d.hostKeys.map((k) => <tr key={k.type}><td className="mono">{k.type}</td><td className="mono">{k.fp}</td></tr>)}</tbody>
          </table>
        )}
      </Section>
      <Actions><button className="btn" onClick={save}>{t('Save & Apply')}</button></Actions>
    </>
  )
}

function SSHKeys() {
  const { t } = useTranslation()
  const toast = useToast()
  const [keys, setKeys] = useState(null)
  const [text, setText] = useState('')
  const [del, setDel] = useState(null)
  useEffect(() => { api.sshKeys().then(setKeys).catch((e) => toast(errorText(t, e), 'err')) }, [])
  const run = async (fn) => { try { setKeys(await fn()); return true } catch (e) { toast(errorText(t, e), 'err'); return false } }
  const add = async () => { if (await run(() => api.sshKeyAdd(text))) setText('') }
  const drop = (e) => {
    e.preventDefault()
    const file = e.dataTransfer?.files?.[0]
    if (file) file.text().then((s) => setText(s.trim()))
  }
  const short = (line) => { const p = line.split(/\s+/); const b = p.find((x) => x.startsWith('AAAA')) || ''; return b.length > 24 ? b.slice(0, 10) + '…' + b.slice(-10) : b }

  return (
    <>
      <Section title={t('SSH-Keys')} sub={<RichText s={t('Public keys allow for passwordless SSH logins with higher security than plain passwords. In order to upload a new key to the device, paste an OpenSSH-compatible public key or drag a <code>.pub</code> file into the input field.')} />}>
        {keys && keys.length === 0 && <div className="empty">{t('No public keys present yet.')}</div>}
        {(keys || []).map((k) => (
          <div className="node" key={k.line}>
            <span className="iface-ic"><TbKey size={18} /></span>
            <div className="meta">
              <div className="name">{k.comment || t('Unnamed key')}</div>
              <div className="sub mono">{k.type} {short(k.line)}{k.options && ` · ${k.options}`}</div>
            </div>
            <div className="node-x"><button className="btn ghost sm" onClick={() => setDel(k)}>{t('Delete key')}</button></div>
          </div>
        ))}
        <Field label={t('Public key')} wide>
          <textarea className="mono" rows={3} placeholder={t('Paste or drag SSH key file…')} value={text}
            onChange={(e) => setText(e.target.value)} onDragOver={(e) => e.preventDefault()} onDrop={drop} />
        </Field>
        <Actions><button className="btn" disabled={!text.trim()} onClick={add}>{t('Add key')}</button></Actions>
      </Section>
      {del && (
        <Modal title={t('Delete key')} onClose={() => setDel(null)}>
          <p>{t('Do you really want to delete the following SSH key?')}</p>
          <pre className="log">{del.line}</pre>
          <div className="cbi-actions">
            <button className="btn ghost" onClick={() => setDel(null)}>{t('Cancel')}</button>
            <button className="btn danger" onClick={async () => { await run(() => api.sshKeyDelete(del.line)); setDel(null) }}>{t('Delete key')}</button>
          </div>
        </Modal>
      )}
    </>
  )
}

function RouterPassword() {
  const { t } = useTranslation()
  const toast = useToast()
  const { onLogout } = useOutletContext()
  const [f, setF] = useState({ username: '', oldPass: '', newPass: '', newPass2: '' })
  const upd = (k) => (e) => setF({ ...f, [k]: e.target.value })
  useEffect(() => { api.getConfig().then((c) => setF((x) => ({ ...x, username: c.auth?.username || '' }))).catch(() => {}) }, [])

  const save = async () => {
    if (f.newPass !== f.newPass2) { toast(t('Given password confirmation did not match, password not changed!'), 'err'); return }
    try {
      await api.changePassword({ username: f.username, oldPass: f.oldPass, newPass: f.newPass })
      toast(t('The system password has been successfully changed.'), 'ok')
      setTimeout(() => { setToken(''); onLogout() }, 1200)
    } catch (e) { toast(errorText(t, e), 'err') }
  }

  return (
    <>
      <Section title={t('Router Password')} sub={t('Changes the administrator password for accessing this web interface.')}>
        <Field label={t('Router username')}>
          <input autoComplete="username" value={f.username} onChange={upd('username')} />
        </Field>
        <Field label={t('Old Password')}>
          <input type="password" autoComplete="current-password" value={f.oldPass} onChange={upd('oldPass')} />
        </Field>
        <Field label={t('Password')}>
          <input type="password" autoComplete="new-password" value={f.newPass} onChange={upd('newPass')} />
        </Field>
        <Field label={t('Confirmation')}>
          <input type="password" autoComplete="new-password" value={f.newPass2} onChange={upd('newPass2')} />
        </Field>
      </Section>
      <Actions><button className="btn" onClick={save}>{t('Save')}</button></Actions>
    </>
  )
}
