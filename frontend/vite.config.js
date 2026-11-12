// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'

const ROOT_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const WEB_OUT_DIR = path.join(ROOT_DIR, 'reborn', 'web')

function awrtLegal() {
  return {
    name: 'awrt-legal',
    closeBundle() {
      fs.mkdirSync(WEB_OUT_DIR, { recursive: true })
      for (const file of ['LICENSE', 'NOTICE']) {
        fs.copyFileSync(path.join(ROOT_DIR, file), path.join(WEB_OUT_DIR, file))
      }
    },
  }
}

// The Lite app shows the panel in the system WebView, which on devices without WebView updates is old: Chromium 83 on
// the SCR01 (Android 11). Fallbacks are added at build time for what such a WebView lacks, before each original, so
// current browsers keep using the original:
//   logical insets (Chrome 87)   physical top / right / bottom / left; [dir="rtl"] rules for inline-start / -end
//   padding- / margin-inline / -block shorthands (Chrome 87)   their -start / -end longhands (Chrome 69)
//   color-mix() (Chrome 111)     the theme's translucent token of the same color (--X-mid from 30 %, else --X-weak / -bg),
//                                with color-mix() moved under @supports: a declaration holding var() is valid at parse
//                                time in any engine, so a later color-mix() would override the fallback and then fail
//   flexbox gap (Chrome 84)      margins between the items under html.no-flex-gap, set by src/main.jsx on such engines
const MIX_FALLBACK = { accent: 'var(--accent-weak)', success: 'var(--success-bg)', warn: 'var(--warn-bg)', danger: 'var(--danger-bg)' }
const LOGICAL_PAIRS = ['padding-inline', 'padding-block', 'margin-inline', 'margin-block']
// split a value on spaces outside parentheses: "calc(1px + 2px) 4px" → ["calc(1px + 2px)", "4px"]
const words = (v) => v.match(/(?:[^\s(]+|\([^)]*\))+/g) || []
const INSET = {
  inset: ['top', 'right', 'bottom', 'left'], 'inset-block': ['top', 'bottom'], 'inset-block-start': ['top'],
  'inset-block-end': ['bottom'], 'inset-inline': ['left', 'right'],
}

function legacyCss() {
  return {
    postcssPlugin: 'awrt-legacy-css',
    Once(root, { postcss }) {
      const mixed = new Map() // rule → its color-mix() declarations, re-added under @supports
      root.walkDecls((d) => {
        const v = d.value.trim()
        if (INSET[d.prop] && !/\s/.test(v)) INSET[d.prop].forEach((p) => d.cloneBefore({ prop: p, value: v }))
        if (LOGICAL_PAIRS.includes(d.prop)) {
          const [start, end = start] = words(v)
          d.cloneBefore({ prop: `${d.prop}-start`, value: start })
          d.cloneBefore({ prop: `${d.prop}-end`, value: end })
        }
        if ((d.prop === 'inset-inline-start' || d.prop === 'inset-inline-end') && d.parent.type === 'rule') {
          const [ltr, rtl] = d.prop.endsWith('start') ? ['left', 'right'] : ['right', 'left']
          d.cloneBefore({ prop: ltr, value: v })
          d.parent.cloneAfter({ selector: d.parent.selectors.map((s) => `[dir="rtl"] ${s}`).join(','), nodes: [] })
            .append({ prop: ltr, value: 'auto', source: d.source }, { prop: rtl, value: v, source: d.source })
        }
        const MIX = /color-mix\(in srgb,\s*var\(--([a-z-]+)\)\s+(\d+)%,\s*transparent\)/g
        if (MIX.test(v) && d.parent.type === 'rule') {
          if (!mixed.has(d.parent)) mixed.set(d.parent, [])
          mixed.get(d.parent).push(d.clone())
          d.value = v.replace(MIX, (_, name, pct) => (+pct >= 30 && MIX_FALLBACK[name] ? `var(--${name}-mid)` : MIX_FALLBACK[name])
            || (name === 'bg' && +pct >= 80 ? 'var(--bg)' : 'transparent'))
        }
      })
      for (const [rule, decls] of mixed) {
        const at = postcss.atRule({ name: 'supports', params: '(color:color-mix(in srgb,red 50%,transparent))', source: rule.source })
        at.append(rule.clone({ nodes: [] }).append(...decls))
        rule.after(at)
      }
      root.walkRules((r) => {
        if (r.selector.includes('.no-flex-gap') || r.selector.includes('::')) return
        const decl = {}
        r.each((n) => { if (n.type === 'decl') decl[n.prop] = n.value.trim() })
        if (!/^(inline-)?flex$/.test(decl.display || '')) return
        const [rowGap, colGap = rowGap] = (decl.gap || '').split(/\s+/)
        const column = /^column/.test(decl['flex-direction'] || '')
        const space = column ? decl['row-gap'] || rowGap : decl['column-gap'] || colGap
        if (!space || /^0(px)?$/.test(space)) return
        r.cloneAfter({ selector: r.selectors.map((s) => `.no-flex-gap ${s}>*+*`).join(','), nodes: [] })
          .append({ prop: column ? 'margin-block-start' : 'margin-inline-start', value: space, source: r.source })
      })
    },
  }
}
legacyCss.postcss = true

// Build output goes straight into the Go embed directory reborn/web
export default defineConfig({
  plugins: [react(), awrtLegal()],
  base: './',
  resolve: {
    alias: { '@': path.join(ROOT_DIR, 'frontend', 'src') },
  },
  css: { postcss: { plugins: [legacyCss()] } },
  build: {
    outDir: '../reborn/web',
    emptyOutDir: true,
    chunkSizeWarningLimit: 1500,
    target: ['es2020', 'chrome83'], // the WebView above; esbuild lowers newer syntax
  },
  server: {
    proxy: { '/api': 'http://127.0.0.1:9000' },
  },
})
