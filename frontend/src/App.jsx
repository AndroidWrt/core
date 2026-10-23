import React, { useState, useEffect, createContext, useContext } from 'react'
import { Routes, Route, Navigate } from 'react-router-dom'
import { ToastProvider } from './components/Toast.jsx'
import Layout from './components/Layout.jsx'
import Login from './pages/Login.jsx'
import Overview from './pages/Dashboard.jsx'
import Routing from './pages/Routes.jsx'
import SystemLog from './pages/Logs.jsx'
import Realtime from './pages/Realtime.jsx'
import ProxyApp from './pages/proxy/ProxyApp.jsx'
import ProxyBasic from './pages/proxy/Basic.jsx'
import NodeList from './pages/proxy/NodeList.jsx'
import Subscribe from './pages/proxy/Subscribe.jsx'
import RuleManage from './pages/proxy/RuleManage.jsx'
import ACL from './pages/proxy/ACL.jsx'
import ProxyOther from './pages/proxy/Other.jsx'
import SmartDNS from './pages/DNS.jsx'
import Interfaces from './pages/Interfaces.jsx'
import Wireless from './pages/Hotspot.jsx'
import TypeC from './pages/Network.jsx'
import Firewall from './pages/Firewall.jsx'
import System from './pages/System.jsx'
import Administration from './pages/Settings.jsx'
import Software from './pages/Update.jsx'
import Backup from './pages/Backup.jsx'
import { api, getToken, setUnauthHandler } from './api'
import { resolveLang, applyLang } from './i18n'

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
              <Route path="/status/syslog" element={<SystemLog />} />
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
              <Route path="/network/interfaces" element={<Interfaces />} />
              <Route path="/network/wireless" element={<Wireless />} />
              <Route path="/network/typec" element={<TypeC />} />
              <Route path="/network/firewall" element={<Firewall />} />
              <Route path="/system/system" element={<System />} />
              <Route path="/system/admin" element={<Administration />} />
              <Route path="/system/software" element={<Software />} />
              <Route path="/system/flash" element={<Backup />} />
              <Route path="*" element={<Navigate to="/" replace />} />
            </Route>
          </Routes>
        )}
      </ToastProvider>
    </LangCtx.Provider>
  )
}
