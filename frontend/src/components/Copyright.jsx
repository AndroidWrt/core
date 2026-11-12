// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React from 'react'

export const HOMEPAGE = 'https://androidwrt.org'

/** The copyright notice and link that every build shows (LICENSE, section 3b): sidebar footer and login page */
export default function Copyright({ className }) {
  return (
    <div className={'copyright' + (className ? ' ' + className : '')}>
      © 2026 AndroidWrt Foundation &amp; Hikaru (i@rua.moe) · <a href={HOMEPAGE} target="_blank" rel="noopener noreferrer">androidwrt.org</a>
    </div>
  )
}
