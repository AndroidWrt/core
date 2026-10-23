import React, { useState, useRef, useEffect } from 'react'

// LuCI-style tabs: tabs = [{ id, title, render }]
export default function Tabs({ tabs, initial }) {
  const [cur, setCur] = useState(initial || tabs[0]?.id)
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
