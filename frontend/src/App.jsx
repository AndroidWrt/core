// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect, createContext, useContext } from 'react'
import { Routes, Route, Navigate } from 'react-router-dom'
import { ToastProvider } from '@/components/Toast.jsx'
import Layout from '@/components/Layout.jsx'
import Login from '@/pages/Login.jsx'
import Overview from '@/pages/status/Overview.jsx'
import Routing from '@/pages/status/Routes.jsx'
import SystemLog from '@/pages/status/Logs.jsx'
import Realtime from '@/pages/status/Realtime.jsx'
import ProxyApp from '@/pages/services/proxy/ProxyApp.jsx'
import ProxyBasic from '@/pages/services/proxy/Basic.jsx'
import NodeList from '@/pages/services/proxy/NodeList.jsx'
import Subscribe from '@/pages/services/proxy/Subscribe.jsx'
import RuleManage from '@/pages/services/proxy/RuleManage.jsx'
import ACL from '@/pages/services/proxy/ACL.jsx'
import ProxyOther from '@/pages/services/proxy/Other.jsx'
import SmartDNS from '@/pages/services/SmartDNS.jsx'
import Interfaces from '@/pages/network/Interfaces.jsx'
import Wireless from '@/pages/network/Hotspot.jsx'
import TypeC from '@/pages/network/TypeC.jsx'
import Firewall from '@/pages/network/Firewall.jsx'
import Cellular from '@/pages/network/Cellular.jsx'
import Sms from '@/pages/network/Sms.jsx'
import Reboot from '@/pages/system/Reboot.jsx'
import Upnp from '@/pages/services/Upnp.jsx'
import Ddns from '@/pages/services/Ddns.jsx'
import Diagnostics from '@/pages/network/Diagnostics.jsx'
import Processes from '@/pages/status/Processes.jsx'
import KernelLog from '@/pages/status/KernelLog.jsx'
import FirewallStatus from '@/pages/status/FirewallStatus.jsx'
import Crontab from '@/pages/system/Crontab.jsx'
import System from '@/pages/system/System.jsx'
import Administration from '@/pages/system/Administration.jsx'
import Software from '@/pages/system/Software.jsx'
import Backup from '@/pages/system/Backup.jsx'
import { api, getToken, setUnauthHandler } from '@/lib/api'
import { resolveLang, applyLang } from '@/lib/i18n'

// Current language setting (luci.main.lang semantics: auto or a language key), changed from "System → Language and Style"
const LangCtx = createContext({ setting: 'auto', setSetting: () => {} })
export const useLangSetting = () => useContext(LangCtx)

export default function App() {
  const [ready, setReady] = useState(false)
  const [authed, setAuthed] = useState(null)
  const [setting, setSettingState] = useState('auto')
  const [hostname, setHostname] = useState('AndroidWrt')

  const setSetting = async (v) => {
    setSettingState(v)
    await applyLang(resolveLang(v))
  }

  useEffect(() => {
    setUnauthHandler(() => setAuthed(false))
    ;(async () => {
      // Determine the UI language first (the login page needs it too), then check the session
      try {
        const ui = await api.ui()
        setSettingState(ui.lang || 'auto')
        if (ui.hostname) setHostname(ui.hostname)
        await applyLang(resolveLang(ui.lang))
      } catch {
        await applyLang(resolveLang('auto'))
      }
      setReady(true)
      if (!getToken()) { setAuthed(false); return }
      try { setAuthed(!!(await api.authCheck()).authed) } catch { setAuthed(false) }
    })()
  }, [])

  useEffect(() => { document.title = `${hostname} - AndroidWrt` }, [hostname])

  if (!ready || authed === null) return <div className="boot">…</div>

  return (
    <LangCtx.Provider value={{ setting, setSetting }}>
      <ToastProvider>
        {!authed ? (
          <Login hostname={hostname} onLogin={() => setAuthed(true)} />
        ) : (
          <Routes>
            <Route element={<Layout hostname={hostname} onLogout={() => setAuthed(false)} onHostname={setHostname} />}>
              <Route path="/" element={<Overview />} />
              <Route path="/status/routes" element={<Routing />} />
              <Route path="/status/firewall" element={<FirewallStatus />} />
              <Route path="/status/syslog" element={<SystemLog />} />
              <Route path="/status/dmesg" element={<KernelLog />} />
              <Route path="/status/processes" element={<Processes />} />
              <Route path="/status/realtime" element={<Realtime />} />
              <Route path="/services/proxy" element={<ProxyApp />}>
                <Route index element={<Navigate to="basic" replace />} />
                <Route path="basic" element={<ProxyBasic />} />
                <Route path="nodes" element={<NodeList />} />
                <Route path="subscribe" element={<Subscribe />} />
                <Route path="rules" element={<RuleManage />} />
                <Route path="acl" element={<ACL />} />
                <Route path="other" element={<ProxyOther />} />
              </Route>
              <Route path="/services/smartdns" element={<SmartDNS />} />
              <Route path="/services/upnp" element={<Upnp />} />
              <Route path="/services/ddns" element={<Ddns />} />
              <Route path="/network/interfaces" element={<Interfaces />} />
              <Route path="/network/wireless" element={<Wireless />} />
              <Route path="/network/typec" element={<TypeC />} />
              <Route path="/network/cellular" element={<Cellular />} />
              <Route path="/network/sms" element={<Sms />} />
              <Route path="/network/firewall" element={<Firewall />} />
              <Route path="/network/diagnostics" element={<Diagnostics />} />
              <Route path="/system/system" element={<System />} />
              <Route path="/system/admin" element={<Administration />} />
              <Route path="/system/crontab" element={<Crontab />} />
              <Route path="/system/software" element={<Software />} />
              <Route path="/system/flash" element={<Backup />} />
              <Route path="/system/reboot" element={<Reboot />} />
              <Route path="*" element={<Navigate to="/" replace />} />
            </Route>
          </Routes>
        )}
      </ToastProvider>
    </LangCtx.Provider>
  )
}
