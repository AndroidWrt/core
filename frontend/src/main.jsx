import React from 'react'
import { createRoot } from 'react-dom/client'
import { HashRouter } from 'react-router-dom'
import './styles.css'
import './i18n'
import { initTheme } from './theme'
import App from './App.jsx'

initTheme()

createRoot(document.getElementById('root')).render(
  <HashRouter>
    <App />
  </HashRouter>
)
