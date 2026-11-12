// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { createContext, useContext, useState, useCallback } from 'react'

const Ctx = createContext(() => {})
export const useToast = () => useContext(Ctx)

export function ToastProvider({ children }) {
  const [t, setT] = useState(null)
  const show = useCallback((msg, kind) => {
    setT({ msg, kind })
    clearTimeout(window.__tt)
    window.__tt = setTimeout(() => setT(null), 3400)
  }, [])
  return (
    <Ctx.Provider value={show}>
      {children}
      {t && <div className={'toast ' + (t.kind || '')}>{t.msg}</div>}
    </Ctx.Provider>
  )
}
