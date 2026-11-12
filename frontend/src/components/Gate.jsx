// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React from 'react'
import { useTranslation } from 'react-i18next'
import { ERRORS } from '@/lib/messages'

// Capability gate: a feature this device does not support stays visible but greyed out, with the reason on top
// (cap comes from status.caps, see reborn/caps.go). While status is still loading the block is greyed without a label.
export default function Gate({ cap, children }) {
  const { t } = useTranslation()
  if (cap?.ok) return <>{children}</>
  return (
    <div className="disabled-overlay on">
      <div className="mask">{cap && <span className="masktag">{t(ERRORS[cap.reason] || ERRORS.not_supported)}</span>}</div>
      <div className="inner">{children}</div>
    </div>
  )
}

/** Button that is disabled (with the reason as tooltip) when the capability is missing */
export function CapButton({ cap, children, title, ...props }) {
  const { t } = useTranslation()
  const off = !cap?.ok
  return (
    <button {...props} disabled={off || props.disabled} title={off && cap ? t(ERRORS[cap.reason] || ERRORS.not_supported) : title}>
      {children}
    </button>
  )
}
