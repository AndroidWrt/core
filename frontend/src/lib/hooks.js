// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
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

// Poll /api/platform (battery, cellular, agent); slower than status because it runs dumpsys on the device
export function usePlatform(intervalMs = 10000) {
  const [p, setP] = useState(null)
  useEffect(() => {
    let alive = true
    const load = () => api.platform().then((x) => alive && setP(x)).catch(() => {})
    load()
    const t = setInterval(load, intervalMs)
    return () => { alive = false; clearInterval(t) }
  }, [intervalMs])
  return p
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
