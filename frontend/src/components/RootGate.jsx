import React from 'react'

// When root is false, grey out root-only blocks and overlay a notice (label is passed in already translated by the caller)
export default function RootGate({ root, children, label }) {
  if (root) return <>{children}</>
  return (
    <div className="disabled-overlay on">
      <div className="mask"><span className="masktag">{label}</span></div>
      <div className="inner">{children}</div>
    </div>
  )
}
