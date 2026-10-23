#!/usr/bin/env node
// AndroidWrt i18n tool — mirrors the OpenWrt LuCI gettext workflow
//
//   node scripts/i18n.mjs fetch     fetch LuCI language definitions and official translations (.cache/luci/)
//   node scripts/i18n.mjs extract   scan frontend t()/N_() calls, update po/templates/awrt.pot and each language's awrt.po
//   node scripts/i18n.mjs build     generate frontend/src/locales/*.json and print coverage
//   node scripts/i18n.mjs all       all of the above (skips fetch when the cache exists)
//
// Rule: the English source string is the msgid (same as LuCI's _('...')). msgids LuCI already has use the official LuCI translations;
// only strings LuCI lacks go into our own awrt.po. Untranslated strings fall back to English, matching LuCI.

import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const FE = path.join(ROOT, 'frontend')
const SRC = path.join(FE, 'src')
const PO_DIR = path.join(FE, 'po')
const OUT = path.join(SRC, 'locales')
const CACHE = path.join(ROOT, '.cache', 'luci')
const LUCI_RAW = 'https://raw.githubusercontent.com/openwrt/luci/master'
// LuCI text domains whose translations are reused (template, per-language file name)
const LUCI_DOMAINS = [
  { name: 'base', dir: 'modules/luci-base/po' },
  { name: 'package-manager', dir: 'applications/luci-app-package-manager/po' },
  { name: 'firewall', dir: 'applications/luci-app-firewall/po' },
]
// Official translations of third-party LuCI apps (used only for strings LuCI lacks; they take precedence over our own awrt.po)
// Passwall only maintains Simplified Chinese
const APP_DOMAINS = [
  {
    name: 'passwall',
    raw: 'https://raw.githubusercontent.com/Openwrt-Passwall/openwrt-passwall/main/luci-app-passwall/po',
    langs: { zh_Hans: 'zh-cn/passwall.po' },
  },
]
const RTL = new Set(['ar', 'fa', 'he'])

// ---------- PO parse/write ----------
function unescapePo(s) {
  return s.replace(/\\(.)/g, (_, c) => ({ n: '\n', t: '\t', r: '\r', '"': '"', '\\': '\\' }[c] ?? c))
}
function escapePo(s) {
  return s.replace(/\\/g, '\\\\').replace(/"/g, '\\"').replace(/\n/g, '\\n').replace(/\t/g, '\\t')
}

// Entries with context (msgctxt) are keyed by the gettext convention: ctx + '\u0004' + msgid
const CTX = '\u0004'

// Returns Map<msgid, msgstr>; skips fuzzy and empty translations
function parsePo(text) {
  const map = new Map()
  for (const block of text.split(/\r?\n\s*\r?\n/)) {
    let fuzzy = false, ctx = null, id = null, str = null, cur = null
    for (const line of block.split(/\r?\n/)) {
      if (line.startsWith('#,') && line.includes('fuzzy')) fuzzy = true
      if (line.startsWith('#')) continue
      const m = line.match(/^(msgctxt|msgid_plural|msgid|msgstr(?:\[0\])?|msgstr\[\d+\])\s+"(.*)"\s*$/)
      if (m) {
        cur = m[1]
        const v = unescapePo(m[2])
        if (cur === 'msgctxt') ctx = v
        else if (cur === 'msgid') id = v
        else if (cur === 'msgstr' || cur === 'msgstr[0]') str = v
        continue
      }
      const c = line.match(/^"(.*)"\s*$/)
      if (c && cur) {
        const v = unescapePo(c[1])
        if (cur === 'msgctxt') ctx += v
        else if (cur === 'msgid') id += v
        else if (cur === 'msgstr' || cur === 'msgstr[0]') str += v
      }
    }
    if (id && str && !fuzzy) map.set(ctx === null ? id : ctx + CTX + id, str)
  }
  return map
}

// msgid set only (for the .pot template)
function parsePotIds(text) {
  const ids = new Set()
  for (const block of text.split(/\r?\n\s*\r?\n/)) {
    let id = null, cur = null, ctx = null
    for (const line of block.split(/\r?\n/)) {
      if (line.startsWith('#')) continue
      const m = line.match(/^(msgctxt|msgid|msgid_plural|msgstr(?:\[\d+\])?)\s+"(.*)"\s*$/)
      if (m) { cur = m[1]; if (cur === 'msgctxt') ctx = unescapePo(m[2]); if (cur === 'msgid') id = unescapePo(m[2]); continue }
      const c = line.match(/^"(.*)"\s*$/)
      if (c && cur === 'msgid') id += unescapePo(c[1])
      if (c && cur === 'msgctxt') ctx += unescapePo(c[1])
    }
    if (id) ids.add(ctx === null ? id : ctx + CTX + id)
  }
  return ids
}

function poString(key, value) {
  const v = escapePo(value)
  return `${key} "${v}"`
}

function writePo(file, header, entries) {
  // entries: [{ id, str, refs: [] }]
  let out = header.trimEnd() + '\n\n'
  for (const e of entries) {
    if (e.refs?.length) out += `#: ${e.refs.join(' ')}\n`
    const [ctx, id] = e.id.includes(CTX) ? e.id.split(CTX) : [null, e.id]
    if (ctx !== null) out += poString('msgctxt', ctx) + '\n'
    out += poString('msgid', id) + '\n' + poString('msgstr', e.str || '') + '\n\n'
  }
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, out)
}

// ---------- LuCI language definitions ----------
function readLanguages() {
  const mk = fs.readFileSync(path.join(CACHE, 'luci.mk'), 'utf8')
  const names = {}, alias = {}
  for (const m of mk.matchAll(/^LUCI_LANG\.([A-Za-z_]+)=(.+)$/gm)) names[m[1]] = m[2].trim()
  for (const m of mk.matchAll(/^LUCI_LC_ALIAS\.([A-Za-z_]+)=(.+)$/gm)) alias[m[1]] = m[2].trim()
  const langs = Object.keys(names).map((code) => {
    const lc = alias[code] || code // LuCI directory/catalog name, e.g. zh-cn
    return {
      key: lc.replace(/-/g, '_'), // UCI option name in luci.languages, also the value of luci.main.lang
      code, // LuCI po directory name, e.g. zh_Hans
      bcp47: code.replace(/_/g, '-'),
      name: names[code],
      dir: RTL.has(code) ? 'rtl' : 'ltr',
    }
  })
  // Same as LuCI system.js: merge in { en: 'English' }, then sort by key
  langs.push({ key: 'en', code: 'en', bcp47: 'en', name: 'English', dir: 'ltr' })
  return langs.sort((a, b) => (a.key < b.key ? -1 : a.key > b.key ? 1 : 0))
}

// ---------- fetch ----------
async function get(url, dest) {
  const r = await fetch(url)
  if (!r.ok) throw new Error(`${r.status} ${url}`)
  fs.mkdirSync(path.dirname(dest), { recursive: true })
  fs.writeFileSync(dest, Buffer.from(await r.arrayBuffer()))
}

async function cmdFetch() {
  fs.mkdirSync(CACHE, { recursive: true })
  await get(`${LUCI_RAW}/luci.mk`, path.join(CACHE, 'luci.mk'))
  const langs = readLanguages().filter((l) => l.code !== 'en')
  const jobs = []
  for (const d of LUCI_DOMAINS) {
    jobs.push(get(`${LUCI_RAW}/${d.dir}/templates/${d.name}.pot`, path.join(CACHE, d.name, 'templates.pot')))
    for (const l of langs) {
      jobs.push(get(`${LUCI_RAW}/${d.dir}/${l.code}/${d.name}.po`, path.join(CACHE, d.name, `${l.code}.po`))
        .catch((e) => console.warn(`  skip ${d.name}/${l.code}: ${e.message}`)))
    }
  }
  for (const d of APP_DOMAINS) {
    for (const [code, file] of Object.entries(d.langs)) {
      jobs.push(get(`${d.raw}/${file}`, path.join(CACHE, d.name, `${code}.po`))
        .catch((e) => console.warn(`  skip ${d.name}/${code}: ${e.message}`)))
    }
  }
  await Promise.all(jobs)
  console.log(`fetched LuCI catalogs for ${langs.length} languages into ${path.relative(ROOT, CACHE)}`)
}

// ---------- extract ----------
function walk(dir, out = []) {
  for (const e of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name)
    if (e.isDirectory()) { if (e.name !== 'locales') walk(p, out) }
    else if (/\.(jsx?|tsx?)$/.test(e.name)) out.push(p)
  }
  return out
}

function unescapeJs(s) {
  return s.replace(/\\(.)/g, (_, c) => ({ n: '\n', t: '\t', "'": "'", '"': '"', '\\': '\\', '`': '`' }[c] ?? c))
}

function extractMsgids() {
  const ids = new Map() // msgid -> refs
  const re = /\b(?:t|N_)\(\s*(['"`])((?:\\.|(?!\1)[^\\])*)\1\s*[,)]/g
  // pt('context', 'source') — corresponds to LuCI's _('source', 'context')
  const rec = /\bpt\(\s*(['"])((?:\\.|(?!\1)[^\\])*)\1\s*,\s*(['"])((?:\\.|(?!\3)[^\\])*)\3\s*[,)]/g
  for (const file of walk(SRC)) {
    const text = fs.readFileSync(file, 'utf8')
    for (const m of text.matchAll(re)) {
      if (m[1] === '`' && m[2].includes('${')) continue
      const id = unescapeJs(m[2])
      const line = text.slice(0, m.index).split('\n').length
      const ref = `${path.relative(FE, file)}:${line}`
      if (!ids.has(id)) ids.set(id, [])
      ids.get(id).push(ref)
    }
    for (const m of text.matchAll(rec)) {
      const id = unescapeJs(m[2]) + CTX + unescapeJs(m[4])
      const ref = `${path.relative(FE, file)}:${text.slice(0, m.index).split('\n').length}`
      if (!ids.has(id)) ids.set(id, [])
      ids.get(id).push(ref)
    }
  }
  return ids
}

function luciMsgids() {
  const all = new Set()
  for (const d of LUCI_DOMAINS) {
    const f = path.join(CACHE, d.name, 'templates.pot')
    if (fs.existsSync(f)) for (const id of parsePotIds(fs.readFileSync(f, 'utf8'))) all.add(id)
  }
  return all
}

function poHeader(lang) {
  return [
    'msgid ""',
    'msgstr ""',
    '"Content-Type: text/plain; charset=UTF-8\\n"',
    '"Project-Id-Version: AndroidWrt\\n"',
    lang ? `"Language: ${lang}\\n"` : '"Language: \\n"',
    '"MIME-Version: 1.0\\n"',
    '"Content-Transfer-Encoding: 8bit\\n"',
  ].join('\n')
}

function cmdExtract() {
  const ids = extractMsgids()
  const luci = luciMsgids()
  const app = [...ids.entries()].filter(([id]) => !luci.has(id))
  const fromLuci = [...ids.keys()].filter((id) => luci.has(id))

  writePo(path.join(PO_DIR, 'templates', 'awrt.pot'), poHeader(''),
    app.map(([id, refs]) => ({ id, str: '', refs })))

  for (const l of readLanguages()) {
    if (l.code === 'en') continue
    const file = path.join(PO_DIR, l.code, 'awrt.po')
    const old = fs.existsSync(file) ? parsePo(fs.readFileSync(file, 'utf8')) : new Map()
    writePo(file, poHeader(l.code), app.map(([id, refs]) => ({ id, str: old.get(id) || '', refs })))
  }
  console.log(`msgids: ${ids.size} total, ${fromLuci.length} reused from LuCI, ${app.length} app-specific (po/templates/awrt.pot)`)
}

// ---------- build ----------
function cmdBuild() {
  const ids = [...extractMsgids().keys()]
  const langs = readLanguages()
  fs.mkdirSync(OUT, { recursive: true })
  for (const f of fs.readdirSync(OUT)) if (f.endsWith('.json')) fs.unlinkSync(path.join(OUT, f))

  const luci = luciMsgids()
  const rows = []
  for (const l of langs) {
    if (l.code === 'en') continue
    const luciPo = new Map()
    for (const d of LUCI_DOMAINS) {
      const f = path.join(CACHE, d.name, `${l.code}.po`)
      if (fs.existsSync(f)) for (const [k, v] of parsePo(fs.readFileSync(f, 'utf8'))) if (!luciPo.has(k)) luciPo.set(k, v)
    }
    const extPo = new Map()
    for (const d of APP_DOMAINS) {
      const f = path.join(CACHE, d.name, `${l.code}.po`)
      if (fs.existsSync(f)) for (const [k, v] of parsePo(fs.readFileSync(f, 'utf8'))) if (!extPo.has(k)) extPo.set(k, v)
    }
    const appFile = path.join(PO_DIR, l.code, 'awrt.po')
    const appPo = fs.existsSync(appFile) ? parsePo(fs.readFileSync(appFile, 'utf8')) : new Map()

    const cat = {}
    let nL = 0, tL = 0, nA = 0, tA = 0
    for (const id of ids) {
      if (luci.has(id)) {
        tL++
        const v = luciPo.get(id) // official LuCI translation takes precedence, strictly aligned
        if (v) { cat[id] = v; nL++ }
      } else {
        tA++
        const v = extPo.get(id) || appPo.get(id)
        if (v) { cat[id] = v; nA++ }
      }
    }
    fs.writeFileSync(path.join(OUT, `${l.key}.json`), JSON.stringify(cat, null, 0) + '\n')
    rows.push({ l, nL, tL, nA, tA })
  }
  fs.writeFileSync(path.join(OUT, 'languages.json'),
    JSON.stringify(langs.map(({ key, bcp47, name, dir }) => ({ key, bcp47, name, dir })), null, 1) + '\n')

  console.log('lang      LuCI terms   app terms   name')
  for (const r of rows) {
    const pct = (a, b) => (b ? Math.round((a * 100) / b) : 100) + '%'
    console.log(`${r.l.key.padEnd(9)} ${`${r.nL}/${r.tL}`.padStart(7)} ${pct(r.nL, r.tL).padStart(4)}  ${`${r.nA}/${r.tA}`.padStart(7)} ${pct(r.nA, r.tA).padStart(4)}  ${r.l.name}`)
  }
}

const cmd = process.argv[2] || 'all'
if (cmd === 'fetch') await cmdFetch()
else if (cmd === 'extract') cmdExtract()
else if (cmd === 'build') cmdBuild()
else if (cmd === 'all') {
  if (!fs.existsSync(path.join(CACHE, 'luci.mk')) || APP_DOMAINS.some((d) => !fs.existsSync(path.join(CACHE, d.name)))) await cmdFetch()
  cmdExtract()
  cmdBuild()
} else {
  console.error('usage: i18n.mjs fetch|extract|build|all')
  process.exit(2)
}
