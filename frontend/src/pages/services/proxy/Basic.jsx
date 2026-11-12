// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import Tabs from '@/components/Tabs.jsx'
import { Field, Check, Section, Actions } from '@/components/Form.jsx'
import { useProxy } from './ProxyApp.jsx'
import { NodeSelect, ListBox } from './shared.jsx'

// Mirrors Passwall "Basic Settings": Main / DNS / Mode / Shunt / Log
export default function Basic() {
  const { t } = useTranslation()
  const { cfg, setCfg, update, save } = useProxy()
  const p = cfg.proxy
  const P = (k) => (v) => update('proxy', { [k]: v })
  const shunt = p.tcpNode === '_shunt'
  const nodes = cfg.nodes || []
  const targetExtras = [
    { value: '_default', label: t('Use default node') },
    { value: '_direct', label: t('Direct Connection') },
    { value: '_blackhole', label: t('Blackhole (Block)') },
    { value: '_close', label: t('Close (Not use)') },
  ]

  const main = () => (
    <Section>
      <Check label={t('Main switch')} checked={cfg.enabled} onChange={(v) => setCfg({ ...cfg, enabled: v })} />
      <Field label={t('Proxy Node')}
        desc={nodes.length === 0 ? <span className="warn-text">{t('No proxy nodes configured yet. Add a node or a subscription first.')}</span> : null}>
        <NodeSelect nodes={nodes} value={p.tcpNode} onChange={P('tcpNode')} allowEmpty={t('Close')}
          extras={[{ value: '_shunt', label: t('Shunt') }]} />
      </Field>
      {p.tcpNode && (
        <>
          <Field label={`${t('Node')} Socks ${t('Listen Port')}`}>
            <input type="number" value={cfg.socksPort} onChange={(e) => setCfg({ ...cfg, socksPort: +e.target.value })} />
          </Field>
          <Check label={`${t('Node')} Socks ${t('Bind Local')}`} desc={t('Listen on 127.0.0.1 only instead of all LAN interfaces.')}
            checked={p.socksBindLocal} onChange={P('socksBindLocal')} />
        </>
      )}
    </Section>
  )

  const dns = () => (
    <Section>
      <Field label={t('Direct DNS')} desc={t('One server per line. Supports https://, tls:// and quic://.')}>
        <ListBox rows={3} value={p.directDns} onChange={P('directDns')} placeholder="223.5.5.5" />
      </Field>
      <Field label={t('Request protocol')}>
        <select value={p.remoteDnsProto} onChange={(e) => P('remoteDnsProto')(e.target.value)}>
          <option value="tcp">TCP</option><option value="udp">UDP</option><option value="doh">DoH</option>
        </select>
      </Field>
      {p.remoteDnsProto === 'doh'
        ? <Field label={t('Remote DNS DoH')}><input className="mono" value={p.remoteDoh} onChange={(e) => P('remoteDoh')(e.target.value)} placeholder="https://1.1.1.1/dns-query" /></Field>
        : <Field label={t('Remote DNS')} desc={p.remoteDnsProto === 'udp' ? t('Queries are sent over TCP through the proxy, because the local SOCKS5 proxy only carries TCP.') : null}>
            <input className="mono" value={p.remoteDns} onChange={(e) => P('remoteDns')(e.target.value)} placeholder="1.1.1.1" />
          </Field>}
      <Field label="EDNS Client Subnet" desc={t('Public client subnet sent with DNS queries for GeoDNS routing (must not be a private IP).')}>
        <input className="mono" value={p.remoteEcs} onChange={(e) => P('remoteEcs')(e.target.value)} placeholder="1.2.3.0/24" />
      </Field>
      <Field label={t('Default DNS')} desc={
        <ul className="desc-list">
          <li>{t('For domains not matched by any rule list:')}</li>
          <li>{t('Remote DNS: prevents DNS leaks, though unlisted domestic domains may resolve to overseas IPs.')}</li>
          <li>{t('Direct DNS: faster domestic resolution, but queries for unlisted domains leave unproxied.')}</li>
          <li>{t('Smart: queries both upstreams; keeps the direct answer when it is a mainland China IP, otherwise uses the remote answer.')}</li>
        </ul>}>
        <select value={p.defaultDns} onChange={(e) => P('defaultDns')(e.target.value)}>
          <option value="remote">{t('Remote DNS')}</option>
          <option value="direct">{t('Direct DNS')}</option>
          <option value="smart">{t('Smart (ignore empty direct replies)')}</option>
        </select>
      </Field>
      <Check label={t('Filter Proxy Host IPv6')} checked={p.filterProxyIpv6} onChange={P('filterProxyIpv6')} />
      <Check label={t('Force HTTPS SOA')} checked={p.forceHttpsSoa} onChange={P('forceHttpsSoa')} />
      <Check label={t('DNS Redirect')} desc={t('Clients on the hotspot are redirected to this port automatically.')} checked={p.dnsRedirect} onChange={P('dnsRedirect')} />
    </Section>
  )

  const mode = () => (
    <Section>
      <Check label={t('Direct List')} checked={p.useDirectList} onChange={P('useDirectList')} />
      <Check label={t('Proxy List')} checked={p.useProxyList} onChange={P('useProxyList')} />
      <Check label={t('Block List')} checked={p.useBlockList} onChange={P('useBlockList')} />
      {shunt && <p className="cbi-desc">{t('In shunt mode, traffic not matched by the lists above follows the shunt rules; the options below do not apply.')}</p>}
      <Check label={t('GFW List')} checked={p.useGfwList} onChange={P('useGfwList')} disabled={shunt} />
      <Field label={t('China List')}>
        <select value={p.chinaList} disabled={shunt} onChange={(e) => P('chinaList')(e.target.value)}>
          <option value="close">{t('Close (Not use)')}</option>
          <option value="direct">{t('Direct Connection')}</option>
          <option value="proxy">{t('Proxy')}</option>
        </select>
      </Field>
      <Field label={`TCP ${t('Default Proxy Mode')}`}>
        <select value={p.tcpProxyMode} disabled={shunt} onChange={(e) => P('tcpProxyMode')(e.target.value)}>
          <option value="direct">{t('No Proxy')}</option><option value="proxy">{t('Proxy')}</option>
        </select>
      </Field>
      <Field label={`UDP ${t('Default Proxy Mode')}`}>
        <select value={p.udpProxyMode} disabled={shunt} onChange={(e) => P('udpProxyMode')(e.target.value)}>
          <option value="direct">{t('No Proxy')}</option><option value="proxy">{t('Proxy')}</option>
        </select>
      </Field>
      <Check label={t('Client Proxy')} checked={p.clientProxy} onChange={P('clientProxy')} />
      <Check label={t('Localhost Proxy')} desc={t('Not yet supported on Android.')} checked={false} disabled onChange={() => {}} />
      <p className="cbi-desc"><Link to="../acl">{t('Need per-device proxy modes or nodes? Configure Access control.')}</Link></p>
    </Section>
  )

  const shuntTab = () => (
    <Section sub={<Link to="../rules">{t('Shunt Rule')} →</Link>}>
      {(cfg.shuntRules || []).map((r) => (
        <Field key={r.id} label={r.remarks}>
          <NodeSelect nodes={nodes} value={cfg.shunt.targets?.[r.id] || '_close'} extras={targetExtras}
            onChange={(v) => update('shunt', { targets: { ...cfg.shunt.targets, [r.id]: v } })} />
        </Field>
      ))}
      <Field label={`${t('Default')} ${t('Node')}`}>
        <NodeSelect nodes={nodes} value={cfg.shunt.defaultNode} onChange={(v) => update('shunt', { defaultNode: v })}
          extras={[{ value: '_direct', label: t('Direct Connection') }, { value: '_blackhole', label: t('Blackhole (Block)') }]} />
      </Field>
      <Field label={t('Domain Strategy')} desc={
        <ul className="desc-list">
          <li>{t('AsIs: match rules against the domain name only (default).')}</li>
          <li>{t('IPIfNonMatch: resolve the domain and re-check IP rules only when no domain rule matches.')}</li>
          <li>{t('IPOnDemand: resolve the domain immediately whenever IP rules are present.')}</li>
        </ul>}>
        <select value={cfg.shunt.domainStrategy} onChange={(e) => update('shunt', { domainStrategy: e.target.value })}>
          <option value="AsIs">AsIs</option><option value="IPIfNonMatch">IPIfNonMatch</option><option value="IPOnDemand">IPOnDemand</option>
        </select>
      </Field>
    </Section>
  )

  const logTab = () => (
    <Section>
      <Check label={t('Enable Node Log')} checked={p.logNode} onChange={P('logNode')} />
      <Field label={t('Log Level')}>
        <select value={p.logLevel} onChange={(e) => P('logLevel')(e.target.value)}>
          {['debug', 'info', 'warning', 'error', 'none'].map((l) => <option key={l} value={l}>{l}</option>)}
        </select>
      </Field>
      <p className="cbi-desc"><Link to="/status/syslog">{t('System Log')} →</Link></p>
    </Section>
  )

  const tabs = [
    { id: 'main', title: t('Main'), render: main },
    { id: 'dns', title: 'DNS', render: dns },
    { id: 'mode', title: t('Mode'), render: mode },
  ]
  if (shunt) tabs.push({ id: 'shunt', title: t('Shunt'), render: shuntTab })
  tabs.push({ id: 'log', title: t('Log'), render: logTab })

  return (
    <>
      <Tabs tabs={tabs} />
      <Actions><button className="btn" onClick={() => save()}>{t('Save & Apply')}</button></Actions>
    </>
  )
}
