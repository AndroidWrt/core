import { useEffect, useState } from 'react'

// Appearance: auto / light / dark (same as aurora's theme switcher), stored in this browser
const KEY = 'awrt_theme'
const mq = typeof window !== 'undefined' && window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null

function resolved(mode) {
  if (mode === 'light' || mode === 'dark') return mode
  return mq && !mq.matches ? 'light' : 'dark'
}

function apply(mode) {
  document.documentElement.setAttribute('data-theme', resolved(mode))
}

export function getThemeMode() {
  // Dark by default: prefers-color-scheme is unreliable in some Android browsers, and some of them force-invert light pages
  try { return localStorage.getItem(KEY) || 'dark' } catch (e) { return 'dark' }
}

export function initTheme() {
  apply(getThemeMode())
  mq?.addEventListener?.('change', () => { if (getThemeMode() === 'auto') apply('auto') })
}

const listeners = new Set()

export function setThemeMode(mode) {
  try { localStorage.setItem(KEY, mode) } catch (e) {}
  apply(mode)
  listeners.forEach((fn) => fn(mode))
}

export function useThemeMode() {
  const [mode, setMode] = useState(getThemeMode)
  useEffect(() => { listeners.add(setMode); return () => listeners.delete(setMode) }, [])
  return [mode, setThemeMode, resolved(mode)]
}
