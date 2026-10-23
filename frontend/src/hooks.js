import { useEffect, useState, useCallback } from 'react'
import { api } from './api'

// Poll status
export function useStatus(intervalMs = 4000) {
  const [status, setStatus] = useState(null)
  const refresh = useCallback(async () => {
    try { setStatus(await api.status()) } catch (e) { /* ignore */ }
  }, [])
  useEffect(() => {
    refresh()
    const t = setInterval(refresh, intervalMs)
    return () => clearInterval(t)
  }, [refresh, intervalMs])
  return { status, refresh }
}

// Load/save config
export function useConfig() {
  const [cfg, setCfg] = useState(null)
  const reload = useCallback(async () => {
    setCfg(await api.getConfig())
  }, [])
  useEffect(() => { reload() }, [reload])
  return { cfg, setCfg, reload }
}

export const splitLines = (s) => (s || '').split('\n').map((x) => x.trim()).filter(Boolean)
export const joinLines = (a) => (a || []).join('\n')
