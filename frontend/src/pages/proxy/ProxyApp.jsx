import React, { useState, useEffect, useCallback, createContext, useContext } from 'react'
import { NavLink, Outlet, useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '../../api'
import { useToast } from '../../components/Toast.jsx'
import { N_ } from '../../i18n'
import { errorText, resultText } from '../../messages'

// Proxy app: structure mirrors the top-level sub-pages of luci-app-passwall
const TABS = [
  { to: 'basic', k: N_('Basic Settings') },
  { to: 'nodes', k: N_('Node List') },
  { to: 'subscribe', k: N_('Node Subscribe') },
  { to: 'rules', k: N_('Rule Manage') },
  { to: 'acl', k: N_('Access control') },
  { to: 'other', k: N_('Other Settings') },
]

const Ctx = createContext(null)
export const useProxy = () => useContext(Ctx)

export default function ProxyApp() {
  const { t } = useTranslation()
  const toast = useToast()
  const outer = useOutletContext()
  const [cfg, setCfg] = useState(null)

  const reload = useCallback(async () => setCfg(await api.getConfig()), [])
  useEffect(() => { reload().catch(() => {}) }, [reload])

  // Partial update: update('proxy', {...}) / update('rules', {...})
  const update = (key, patch) => setCfg((c) => ({ ...c, [key]: Array.isArray(patch) ? patch : { ...c[key], ...patch } }))
  const save = async (next) => {
    try {
      const r = await api.saveConfig(next || cfg)
      toast(resultText(t, r), 'ok')
      await reload()
      outer?.refresh?.()
    } catch (e) { toast(errorText(t, e), 'err') }
  }

  return (
    <>
      <nav className="subnav">
        {TABS.map((x) => (
          <NavLink key={x.to} to={x.to} className={({ isActive }) => (isActive ? 'active' : '')}>{t(x.k)}</NavLink>
        ))}
      </nav>
      {!cfg ? <div className="muted">{t('Loading view…')}</div>
        : <Ctx.Provider value={{ cfg, setCfg, update, save, reload, status: outer?.status }}><Outlet /></Ctx.Provider>}
    </>
  )
}
