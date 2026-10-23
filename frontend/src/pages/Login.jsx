import React, { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { api, setToken } from '../api'
import { errorText } from '../messages'
import { LogoIcon, Wordmark } from '../components/Logo.jsx'

// Mirrors the LuCI login page (sysauth): Authorization Required / Username / Password / Log in
export default function Login({ hostname, onLogin }) {
  const { t } = useTranslation()
  const [user, setUser] = useState('admin')
  const [pass, setPass] = useState('')
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e) => {
    e.preventDefault()
    setBusy(true); setErr('')
    try {
      const r = await api.login(user, pass)
      setToken(r.token)
      onLogin()
    } catch (e) { setErr(errorText(t, e)) }
    setBusy(false)
  }

  return (
    <div className="login-wrap">
      <form className="login-card" onSubmit={submit}>
        <div className="login-logo"><LogoIcon size={64} /><Wordmark size={26} /></div>
        {hostname && hostname !== 'AndroidWrt' && <div className="login-sub">{hostname}</div>}
        <div className="login-title">{t('Authorization Required')}</div>
        <div className="login-desc">{t('Please enter your username and password.')}</div>
        <label className="login-label">{t('Username')}</label>
        <input autoComplete="username" value={user} onChange={(e) => setUser(e.target.value)} />
        <label className="login-label">{t('Password')}</label>
        <input autoFocus type="password" autoComplete="current-password" value={pass} onChange={(e) => setPass(e.target.value)} />
        {err && <div className="login-err">{err}</div>}
        <button className="btn login-btn" disabled={busy}>{t('Log in')}</button>
        <div className="login-hint">{t('Default credentials: admin / admin. Change them under System → Administration.')}</div>
      </form>
    </div>
  )
}
