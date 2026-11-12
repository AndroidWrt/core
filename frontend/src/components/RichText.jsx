// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React from 'react'

// Renders the small set of inline markup found in LuCI and panel strings (<abbr> <em> <code> <strong> <b> <br>); other tags keep only their text.
// No innerHTML: nodes are rebuilt from a whitelist.
const ALLOW = { ABBR: 'abbr', EM: 'em', CODE: 'code', STRONG: 'strong', B: 'b' }

function conv(node, key) {
  if (node.nodeType === 3) return node.nodeValue
  if (node.nodeType !== 1) return null
  if (node.tagName === 'BR') return <br key={key} />
  const kids = Array.from(node.childNodes).map((n, i) => conv(n, i))
  const tag = ALLOW[node.tagName]
  if (!tag) return <React.Fragment key={key}>{kids}</React.Fragment>
  const props = { key }
  if (tag === 'abbr' && node.getAttribute('title')) props.title = node.getAttribute('title')
  return React.createElement(tag, props, kids)
}

export default function RichText({ s }) {
  if (!/[<&]/.test(s)) return s
  const doc = new DOMParser().parseFromString(`<body>${s}</body>`, 'text/html')
  return <>{Array.from(doc.body.childNodes).map((n, i) => conv(n, i))}</>
}
