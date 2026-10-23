import React, { useState, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { TbArrowUp, TbArrowDown } from 'react-icons/tb'
import { api } from '../../api'
import { useToast } from '../../components/Toast.jsx'
import Tabs from '../../components/Tabs.jsx'
import Table from '../../components/Table.jsx'
import { Field, Check, Section, Actions } from '../../components/Form.jsx'
import { errorText, resultText } from '../../messages'
import { fmtDate, fmtBytes } from '../../format'
import { useProxy } from './ProxyApp.jsx'
import { ListBox, PortSelect, UrlList } from './shared.jsx'

// Rule source presets: same as Passwall's rule.lua (only the plain text / dnsmasq / CIDR formats this system can parse)
const JD = 'https://cdn.jsdelivr.net/gh/'
const SOURCES = {
  gfwlist: [
    { value: JD + 'YW5vbnltb3Vz/domain-list-community@release/gfwlist.txt', label: 'v2fly/domain-list-community' },
    { value: JD + 'Loyalsoldier/v2ray-rules-dat@release/gfw.txt', label: 'Loyalsoldier/v2ray-rules-dat' },
    { value: JD + 'Loukky/gfwlist-by-loukky/gfwlist.txt', label: 'Loukky/gfwlist-by-loukky' },
    { value: JD + 'gfwlist/gfwlist/gfwlist.txt', label: 'gfwlist/gfwlist' },
    { value: JD + 'pexcn/daily@gh-pages/gfwlist/gfwlist.txt', label: 'pexcn/gfwlist' },
  ],
  chnroute: [
    { value: 'https://ispip.clang.cn/all_cn.txt', label: 'Clang.CN' },
    { value: JD + 'gaoyifan/china-operator-ip@ip-lists/china.txt', label: 'gaoyifan/china-operator-ip/china' },
    { value: JD + 'soffchen/GeoIP2-CN@release/CN-ip-cidr.txt', label: 'soffchen/GeoIP2-CN' },
    { value: JD + 'Hackl0us/GeoIP2-CN@release/CN-ip-cidr.txt', label: 'Hackl0us/GeoIP2-CN' },
    { value: JD + 'blackmatrix7/ios_rule_script@master/rule/Clash/ChinaMax/ChinaMax_IP_No_IPv6.txt', label: 'ios_rule_script/ChinaMax_IP_No_IPv6' },
    { value: JD + 'pexcn/daily@gh-pages/chnroute/chnroute.txt', label: 'pexcn/chnroute' },
  ],
  chnlist: [
    { value: JD + 'felixonmars/dnsmasq-china-list/accelerated-domains.china.conf', label: 'felixonmars/domains.china' },
    { value: JD + 'felixonmars/dnsmasq-china-list/apple.china.conf', label: 'felixonmars/apple.china' },
    { value: JD + 'felixonmars/dnsmasq-china-list/google.china.conf', label: 'felixonmars/google.china' },
    { value: JD + 'Loyalsoldier/v2ray-rules-dat@release/china-list.txt', label: 'Loyalsoldier/china-list' },
    { value: JD + 'Loyalsoldier/v2ray-rules-dat@release/apple-cn.txt', label: 'Loyalsoldier/apple-cn' },
    { value: JD + 'Loyalsoldier/v2ray-rules-dat@release/google-cn.txt', label: 'Loyalsoldier/google-cn' },
    { value: JD + 'blackmatrix7/ios_rule_script@master/rule/Clash/ChinaMax/ChinaMax_Domain.txt', label: 'ios_rule_script/ChinaMax_Domain' },
    { value: JD + 'pexcn/daily@gh-pages/chinalist/chinalist.txt', label: 'pexcn/chinalist' },
  ],
  geoipUrl: [
    { value: 'https://github.com/Loyalsoldier/geoip/releases/latest/download/geoip.dat', label: 'Loyalsoldier/geoip' },
    { value: 'https://github.com/MetaCubeX/meta-rules-dat/releases/latest/download/geoip.dat', label: 'MetaCubeX/geoip' },
    { value: JD + 'Loyalsoldier/geoip@release/geoip.dat', label: 'Loyalsoldier/geoip (CDN)' },
    { value: JD + 'MetaCubeX/meta-rules-dat@release/geoip.dat', label: 'MetaCubeX/geoip (CDN)' },
  ],
  geositeUrl: [
    { value: 'https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat', label: 'Loyalsoldier/geosite' },
    { value: 'https://github.com/MetaCubeX/meta-rules-dat/releases/latest/download/geosite.dat', label: 'MetaCubeX/geosite' },
    { value: JD + 'Loyalsoldier/v2ray-rules-dat@release/geosite.dat', label: 'Loyalsoldier/geosite (CDN)' },
    { value: JD + 'MetaCubeX/meta-rules-dat@release/geosite.dat', label: 'MetaCubeX/geosite (CDN)' },
  ],
}

// List preview: first two items + remaining count
const preview = (l) => {
  const v = (l || []).filter((x) => x && !x.startsWith('#'))
  return v.length === 0 ? '-' : v.slice(0, 2).join(', ') + (v.length > 2 ? ` +${v.length - 2}` : '')
}

function ShuntRuleForm({ initial, onSave, onCancel }) {
  const { t } = useTranslation()
  const [f, setF] = useState({ remarks: '', network: 'tcp,udp', protocol: [], port: '', source: [], domainList: [], ipList: [], ...initial })
  const set = (k) => (v) => setF({ ...f, [k]: v })
  const toggleProto = (p) => set('protocol')(f.protocol.includes(p) ? f.protocol.filter((x) => x !== p) : [...f.protocol, p])
  return (
    <Section title={initial?.id ? t('Edit') : t('Add')}>
      <Field label={t('Remarks')}><input value={f.remarks} onChange={(e) => set('remarks')(e.target.value)} /></Field>
      <Field label={t('Network')}>
        <select value={f.network} onChange={(e) => set('network')(e.target.value)}>
          <option value="tcp,udp">TCP + UDP</option><option value="tcp">TCP</option><option value="udp">UDP</option>
        </select>
      </Field>
      <Field label={t('Protocol')}>
        <div className="checks">
          {['http', 'tls', 'bittorrent'].map((p) => (
            <label key={p} className="check"><input type="checkbox" checked={f.protocol.includes(p)} onChange={() => toggleProto(p)} /> {p}</label>
          ))}
        </div>
      </Field>
      <Field label={t('Port')}><input className="mono" value={f.port} onChange={(e) => set('port')(e.target.value)} placeholder="80,443,1000-2000" /></Field>
      <Field label={t('Source')}><ListBox rows={2} value={f.source} onChange={set('source')} placeholder="192.168.1.0/24" /></Field>
      <Field label={t('Domain')} desc={t('One entry per line. Supports domain:, full:, regexp: and geosite: prefixes.')}>
        <ListBox rows={6} value={f.domainList} onChange={set('domainList')} placeholder="geosite:netflix" />
      </Field>
      <Field label="IP" desc="geoip:cn / 1.1.1.0/24"><ListBox rows={4} value={f.ipList} onChange={set('ipList')} /></Field>
      <Actions>
        <button className="btn ghost" onClick={onCancel}>{t('Cancel')}</button>
        <button className="btn" disabled={!f.remarks.trim()} onClick={() => onSave(f)}>{t('Save')}</button>
      </Actions>
    </Section>
  )
}

export default function RuleManage() {
  const { t } = useTranslation()
  const toast = useToast()
  const { cfg, update, save, reload } = useProxy()
  const R = (k) => (v) => update('rules', { [k]: v })
  const r = cfg.rules
  const [editing, setEditing] = useState(null)
  const [info, setInfo] = useState(null)
  const [viaProxy, setViaProxy] = useState(true)
  const [busy, setBusy] = useState(false)
  useEffect(() => { api.rulesInfo().then(setInfo).catch(() => {}) }, [])

  const rules = cfg.shuntRules || []
  const saveRule = async (f) => {
    const exists = rules.some((x) => x.id === f.id)
    const id = f.id || f.remarks.replace(/[^\w-]/g, '') + '_' + Date.now().toString(36)
    const list = exists ? rules.map((x) => (x.id === f.id ? f : x)) : [...rules, { ...f, id }]
    const targets = exists ? cfg.shunt.targets : { ...cfg.shunt.targets, [id]: '_default' }
    setEditing(null)
    await save({ ...cfg, shuntRules: list, shunt: { ...cfg.shunt, targets } })
  }
  const move = (i, d) => {
    const list = [...rules]; const j = i + d
    if (j < 0 || j >= list.length) return
    ;[list[i], list[j]] = [list[j], list[i]]
    update('shuntRules', list)
  }
  const removeRule = (id) => update('shuntRules', rules.filter((x) => x.id !== id))
  const doUpdate = async () => {
    setBusy(true)
    try {
      const res = await api.updateRules([], viaProxy)
      toast(resultText(t, res) + (res.params?.detail ? ` (${res.params.detail})` : ''), res.params?.failed ? 'err' : 'ok')
      setInfo(await api.rulesInfo()); await reload()
    }
    catch (e) { toast(errorText(t, e), 'err') }
    setBusy(false)
  }

  if (editing) return <ShuntRuleForm initial={editing} onSave={saveRule} onCancel={() => setEditing(null)} />

  const pair = (domKey, ipKey, domDesc, ipDesc) => () => (
    <Section>
      <Field label={t('Domain')} desc={t(domDesc)}><ListBox rows={8} value={r[domKey]} onChange={R(domKey)} /></Field>
      <Field label="IP" desc={t(ipDesc)}><ListBox rows={6} value={r[ipKey]} onChange={R(ipKey)} /></Field>
    </Section>
  )

  const shuntTab = () => (
    <Section sub={t('Rules are matched from top to bottom.')} extra={<button className="btn sm" onClick={() => setEditing({})}>{t('Add')}</button>}>
      <Table rows={rules} rowKey={(x) => x.id} empty={t('No entries available')} cols={[
        { title: t('Remarks'), render: (x) => <b>{x.remarks}</b> },
        { title: t('Domain'), render: (x) => <span className="muted small">{preview(x.domainList)}</span> },
        { title: 'IP', render: (x) => <span className="muted small">{preview(x.ipList)}</span> },
        { title: t('Actions'), end: true, render: (x) => {
          const i = rules.indexOf(x)
          return (
            <span className="row-actions">
              <button className="iconbtn sm" title="↑" disabled={i === 0} onClick={() => move(i, -1)}><TbArrowUp size={15} /></button>
              <button className="iconbtn sm" title="↓" disabled={i === rules.length - 1} onClick={() => move(i, 1)}><TbArrowDown size={15} /></button>
              <button className="btn ghost sm" onClick={() => setEditing(x)}>{t('Edit')}</button>
              <button className="btn ghost sm" onClick={() => removeRule(x.id)}>{t('Delete')}</button>
            </span>)
        } },
      ]} />
    </Section>
  )

  const fileRow = (k, label) => {
    const v = info?.[k]
    return [label, v ? `${fmtBytes(v.size)} · ${fmtDate(v.mtime)}` : t('Not available')]
  }
  const updateTab = () => (
    <Section>
      <Check label={t('Enable adblock')} desc="geosite:category-ads-all" checked={r.adblock} onChange={R('adblock')} />
      <Field label={t('GFW domains(gfwlist) Update URL')}><UrlList value={r.gfwlistUrls} onChange={R('gfwlistUrls')} presets={SOURCES.gfwlist} /></Field>
      <Field label={t('China IPs(chnroute) Update URL')}><UrlList value={r.chnrouteUrls} onChange={R('chnrouteUrls')} presets={SOURCES.chnroute} /></Field>
      <Field label={t('China List(Chnlist) Update URL')}><UrlList value={r.chnlistUrls} onChange={R('chnlistUrls')} presets={SOURCES.chnlist} /></Field>
      <Field label={t('GeoIP Update URL')}><PortSelect value={r.geoipUrl} onChange={R('geoipUrl')} presets={SOURCES.geoipUrl} placeholder="https://" /></Field>
      <Field label={t('Geosite Update URL')}><PortSelect value={r.geositeUrl} onChange={R('geositeUrl')} presets={SOURCES.geositeUrl} placeholder="https://" /></Field>
      <Field label={t('Auto Update Mode')}>
        <select value={r.autoUpdate} onChange={(e) => R('autoUpdate')(e.target.value)}>
          <option value="disable">{t('Disable')}</option><option value="daily">{t('Every day')}</option>
        </select>
      </Field>
      {r.autoUpdate === 'daily' && <Field label={t('Update Time')}>
        <select value={r.updateHour} onChange={(e) => R('updateHour')(+e.target.value)}>
          {Array.from({ length: 24 }, (_, h) => <option key={h} value={h}>{String(h).padStart(2, '0')}:00</option>)}
        </select>
      </Field>}
      <table className="kv compact">
        <tbody>
          {[fileRow('gfwlist', 'gfwlist'), fileRow('chnlist', 'chnlist'), fileRow('chnroute', 'chnroute'), fileRow('geoip', 'geoip.dat'), fileRow('geosite', 'geosite.dat')]
            .map(([k, v]) => <tr key={k}><td className="mono">{k}</td><td>{v}</td></tr>)}
        </tbody>
      </table>
      <div className="toolbar end">
        <label className="check"><input type="checkbox" checked={viaProxy} onChange={(e) => setViaProxy(e.target.checked)} /> {t('Download via proxy')}</label>
        <button className="btn sec" disabled={busy} onClick={doUpdate}>{busy ? t('Updating…') : t('Manually update')}</button>
      </div>
    </Section>
  )

  return (
    <>
      <Tabs tabs={[
        { id: 'direct', title: t('Direct List'), render: pair('directHosts', 'directIps',
          'Join the direct hosts list of domain names will not proxy.',
          'These had been joined ip addresses will not proxy. Please input the ip address or ip address segment,every line can input only one ip address. For example: 192.168.0.0/24 or 223.5.5.5.') },
        { id: 'proxy', title: t('Proxy List'), render: pair('proxyHosts', 'proxyIps',
          'These had been joined websites will use proxy. Please input the domain names of websites, every line can input only one website domain. For example: google.com.',
          'These had been joined ip addresses will use proxy. Please input the ip address or ip address segment, every line can input only one ip address. For example: 35.24.0.0/24 or 8.8.4.4.') },
        { id: 'block', title: t('Block List'), render: pair('blockHosts', 'blockIps',
          'These had been joined websites will be block. Please input the domain names of websites, every line can input only one website domain. For example: twitter.com.',
          'These had been joined ip addresses will be block. Please input the ip address or ip address segment, every line can input only one ip address.') },
        { id: 'lan', title: t('Lan IP List'), render: () => (
          <Section>
            <Field label="IPv4" desc={t('The list is the IPv4 LAN IP list, which represents the direct connection IP of the LAN. If you need the LAN IP in the proxy list, please clear it from the list. Do not modify this list by default.')}>
              <ListBox rows={8} value={r.lanIpv4} onChange={R('lanIpv4')} /></Field>
            <Field label="IPv6" desc={t('The list is the IPv6 LAN IP list, which represents the direct connection IP of the LAN. If you need the LAN IP in the proxy list, please clear it from the list. Do not modify this list by default.')}>
              <ListBox rows={6} value={r.lanIpv6} onChange={R('lanIpv6')} /></Field>
          </Section>) },
        { id: 'shunt', title: t('Shunt Rule'), render: shuntTab },
        { id: 'update', title: t('Rule status'), render: updateTab },
      ]} />
      <Actions><button className="btn" onClick={() => save()}>{t('Save & Apply')}</button></Actions>
    </>
  )
}
