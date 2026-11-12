// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useRef, useEffect } from 'react'

// LuCI-style tabs: tabs = [{ id, title, render }]; onChange lets a page remember the tab across re-mounts (e.g. after an edit form)
export default function Tabs({ tabs, initial, onChange }) {
  const [cur, setCurState] = useState(initial || tabs[0]?.id)
  const setCur = (id) => { setCurState(id); onChange?.(id) }
  const active = tabs.find((x) => x.id === cur) || tabs[0]
  const bar = useRef(null)
  // On narrow screens the tabs scroll horizontally: keep the active one visible
  useEffect(() => { bar.current?.querySelector('.tab.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' }) }, [active.id])
  return (
    <>
      <div className="tabs" role="tablist" ref={bar}>
        {tabs.map((x) => (
          <button key={x.id} role="tab" aria-selected={x.id === active.id}
            className={'tab' + (x.id === active.id ? ' active' : '')} onClick={() => setCur(x.id)}>
            {x.title}
          </button>
        ))}
      </div>
      {active.render()}
    </>
  )
}
