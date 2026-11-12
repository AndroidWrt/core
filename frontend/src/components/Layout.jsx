// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import {
  TbGauge, TbRouter, TbFileText, TbChartLine, TbFlame, TbTerminal2, TbListDetails, TbStethoscope, TbClock,
  TbWorld, TbShieldCheck, TbPlugConnected, TbWorldWww,
  TbNetwork, TbWifi, TbUsb, TbWall, TbAntenna, TbMessages,
  TbSettings, TbUserShield, TbPackage, TbArchive, TbPower,
  TbSun, TbMoon, TbLogout,
} from 'react-icons/tb'
import { useStatus } from '@/lib/hooks'
import { useToast } from './Toast.jsx'
import { api, setToken } from '@/lib/api'
import { N_ } from '@/lib/i18n'
import { errorText, ERRORS } from '@/lib/messages'
import { useThemeMode } from '@/lib/theme'
import { LogoIcon, Wordmark } from './Logo.jsx'
import Copyright from './Copyright.jsx'

// Menu titles are LuCI msgids (Status / Services / Network / System), reusing the official LuCI translations directly
const MENU = [
  { g: N_('Status') },
  { to: '/', Ic: TbGauge, k: N_('Overview'), end: true },
  { to: '/status/firewall', Ic: TbFlame, k: N_('Firewall') },
  { to: '/status/routes', Ic: TbRouter, k: N_('Routing') },
  { to: '/status/syslog', Ic: TbFileText, k: N_('System Log') },
  { to: '/status/dmesg', Ic: TbTerminal2, k: N_('Kernel Log') },
  { to: '/status/processes', Ic: TbListDetails, k: N_('Processes') },
  { to: '/status/realtime', Ic: TbChartLine, k: N_('Realtime Graphs') },
  { g: N_('Services') },
  { to: '/services/proxy', Ic: TbWorld, k: N_('Proxy') },
  { to: '/services/smartdns', Ic: TbShieldCheck, k: N_('SmartDNS') },
  { to: '/services/upnp', Ic: TbPlugConnected, k: N_('UPnP IGD & PCP') },
  { to: '/services/ddns', Ic: TbWorldWww, k: N_('Dynamic DNS') },
  { g: N_('Network') },
  { to: '/network/interfaces', Ic: TbNetwork, k: N_('Interfaces') },
  { to: '/network/wireless', Ic: TbWifi, k: N_('Wireless') },
  { to: '/network/cellular', Ic: TbAntenna, k: N_('Cellular Network') },
  { to: '/network/sms', Ic: TbMessages, k: N_('SMS Messages'), badge: 'smsUnread' },
  { to: '/network/typec', Ic: TbUsb, k: N_('Type-C / WAN') },
  { to: '/network/firewall', Ic: TbWall, k: N_('Firewall') },
  { to: '/network/diagnostics', Ic: TbStethoscope, k: N_('Diagnostics') },
  { g: N_('System') },
  { to: '/system/system', Ic: TbSettings, k: N_('System') },
  { to: '/system/admin', Ic: TbUserShield, k: N_('Administration') },
  { to: '/system/crontab', Ic: TbClock, k: N_('Scheduled Tasks') },
  { to: '/system/software', Ic: TbPackage, k: N_('Software') },
  { to: '/system/flash', Ic: TbArchive, k: N_('Backup / Flash Firmware') },
  { to: '/system/reboot', Ic: TbPower, k: N_('Reboot') },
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
                {m.badge && status?.[m.badge] > 0 && <span className="badge">{status[m.badge]}</span>}
              </NavLink>
            )
          )}
        </nav>
        <div className="foot">
          <span className="dot" style={{ background: enabled ? 'var(--success)' : 'var(--muted)' }} />
          <span className="host">{hostname}</span>
        </div>
        <Copyright />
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
