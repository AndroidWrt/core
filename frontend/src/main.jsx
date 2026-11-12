// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React from 'react'
import { createRoot } from 'react-dom/client'
import { HashRouter } from 'react-router-dom'
import './styles.css'
import '@/lib/i18n'
import { initTheme } from '@/lib/theme'
import App from '@/App.jsx'

initTheme()

// Flexbox gap arrived in Chrome 84; older WebViews (the Lite app on Android 11) get the margin fallbacks of vite.config.js
const probe = Object.assign(document.createElement('div'), { style: 'display:flex;flex-direction:column;row-gap:1px;position:absolute' })
probe.append(document.createElement('div'), document.createElement('div'))
document.body.append(probe)
if (probe.scrollHeight !== 1) document.documentElement.classList.add('no-flex-gap')
probe.remove()

createRoot(document.getElementById('root')).render(
  <HashRouter>
    <App />
  </HashRouter>
)
