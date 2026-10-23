import React, { useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import {
  TbGauge, TbRouter, TbFileText, TbChartLine,
  TbWorld, TbShieldCheck,
  TbNetwork, TbWifi, TbUsb, TbWall,
  TbSettings, TbUserShield, TbPackage, TbArchive,
  TbSun, TbMoon, TbLogout,
} from 'react-icons/tb'
import { useStatus } from '../hooks'
import { useToast } from './Toast.jsx'
import { api, setToken } from '../api'
import { N_ } from '../i18n'
import { errorText, ERRORS } from '../messages'
import { useThemeMode } from '../theme'
import { LogoIcon, Wordmark } from './Logo.jsx'

// Menu titles are LuCI msgids (Status / Services / Network / System), reusing the official LuCI translations directly
const MENU = [
  { g: N_('Status') },
  { to: '/', Ic: TbGauge, k: N_('Overview'), end: true },
  { to: '/status/routes', Ic: TbRouter, k: N_('Routing') },
  { to: '/status/syslog', Ic: TbFileText, k: N_('System Log') },
  { to: '/status/realtime', Ic: TbChartLine, k: N_('Realtime Graphs') },
  { g: N_('Services') },
  { to: '/services/proxy', Ic: TbWorld, k: N_('Proxy') },
  { to: '/services/smartdns', Ic: TbShieldCheck, k: N_('SmartDNS') },
  { g: N_('Network') },
  { to: '/network/interfaces', Ic: TbNetwork, k: N_('Interfaces') },
  { to: '/network/wireless', Ic: TbWifi, k: N_('Wireless') },
  { to: '/network/typec', Ic: TbUsb, k: N_('Type-C / WAN') },
  { to: '/network/firewall', Ic: TbWall, k: N_('Firewall') },
  { g: N_('System') },
  { to: '/system/system', Ic: TbSettings, k: N_('System') },
  { to: '/system/admin', Ic: TbUserShield, k: N_('Administration') },
  { to: '/system/software', Ic: TbPackage, k: N_('Software') },
  { to: '/system/flash', Ic: TbArchive, k: N_('Backup / Flash Firmware') },
]
// Page title: the menu item with the longest matching path prefix (/services/proxy/rules → Proxy)
const pageTitle = (path) => MENU.filter((m) => m.to && (path === m.to || (m.to !== '/' && path.startsWith(m.to + '/'))))
  .sort((a, b) => b.to.length - a.to.length)[0]?.k

export default function Layout({ hostname, onLogout, onHostname }) {
  const { t } = useTranslation()
  const { status, refresh } = useStatus()
  const toast = useToast()
  const [open, setOpen] = useState(false)
  const [, setMode, resolved] = useThemeMode()
  const loc = useLocation()
  const enabled = status?.enabled
  const ic = status?.intercept // interception backend (tproxy with root, VPN without); the switch needs one that can run
  const title = pageTitle(loc.pathname) ? t(pageTitle(loc.pathname)) : hostname

  const toggle = async (e) => {
    const v = e.target.checked
    try { await api.toggle(v); refresh() }
    catch (err) { toast(errorText(t, err), 'err'); e.target.checked = !v }
  }
  const logout = async () => {
    try { await api.logout() } catch { /* ignore */ }
    setToken(''); onLogout()
  }

  return (
    <div className="app">
      <aside className={'sidebar' + (open ? ' open' : '')}>
        <div className="brand">
          <LogoIcon size={30} />
          <Wordmark size={17} />
        </div>
        <nav className="menu" onClick={() => setOpen(false)}>
          {MENU.map((m, i) =>
            m.g ? (
              <div className="group" key={'g' + i}>{t(m.g)}</div>
            ) : (
              <NavLink key={m.to} to={m.to} end={m.end}
                className={({ isActive }) => (isActive ? 'active' : '')}>
                <span className="ic"><m.Ic size={18} /></span>{t(m.k)}
              </NavLink>
            )
          )}
        </nav>
        <div className="foot">
          <span className="dot" style={{ background: enabled ? 'var(--success)' : 'var(--muted)' }} />
          <span className="host">{hostname}</span>
        </div>
      </aside>
      <div className={'backdrop' + (open ? ' show' : '')} onClick={() => setOpen(false)} />

      <div className="content">
        <div className="topbar">
          <button className="hamburger" onClick={() => setOpen(true)} aria-label="Menu">☰</button>
          <span className="title">{title}</span>
          <div className="spacer" />
          <span className={'pill ' + (status?.root ? 'on' : 'warn')}>{status?.root ? t('Root') : t('No root')}</span>
          <button className="iconbtn" title={t('Design')} onClick={() => setMode(resolved === 'dark' ? 'light' : 'dark')}>
            {resolved === 'dark' ? <TbSun size={18} /> : <TbMoon size={18} />}
          </button>
          <label className="switch" title={ic && !ic.available ? t(ERRORS[ic.reason] || ic.reason) : t('Transparent proxy')}>
            <input type="checkbox" checked={!!enabled} onChange={toggle} disabled={!!ic && !ic.available} />
            <span className="slider" />
          </label>
          <button className="iconbtn" title={t('Log out')} onClick={logout}><TbLogout size={18} /></button>
        </div>
        <div className="page">
          <Outlet context={{ status, refresh, onLogout, onHostname }} />
        </div>
      </div>
    </div>
  )
}
