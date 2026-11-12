// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '@/lib/api'
import { useToast } from '@/components/Toast.jsx'
import { Field, Section, Actions } from '@/components/Form.jsx'
import Gate from '@/components/Gate.jsx'
import { errorText, resultText } from '@/lib/messages'

export default function TypeC() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [st, setSt] = useState(null)
  const [wan, setWan] = useState(null)
  const [ethMode, setEthMode] = useState('')

  const load = async () => {
    const s = await api.netctl()
    setSt(s); setWan(s.wan); setEthMode(s.ethPort?.mode || '')
  }
  useEffect(() => { load().catch(() => {}) }, [])
  if (!st || !wan) return <div className="muted">{t('Loading view…')}</div>
  const set = (k, v) => setWan({ ...wan, [k]: v })

  const apply = async (execute) => {
    if (execute && !window.confirm(t('Switching the Type-C port to WAN (host) immediately drops the USB/ADB connection. Make sure you are connected to this page over Wi-Fi. Continue?'))) return
    try { toast(resultText(t, await api.netctlApply(wan, execute)), 'ok'); if (!execute) load() }
    catch (e) { toast(errorText(t, e), 'err') }
  }

  const switchEth = async () => {
    if (!window.confirm(t('Switching the Ethernet port interrupts its connection for a few seconds. A device connected to this page through the port loses it when the port becomes WAN. Continue?'))) return
    try { await api.ethPortMode(ethMode); toast(t('Configuration changes applied.'), 'ok'); load() }
    catch (e) { toast(errorText(t, e), 'err') }
  }
  const ep = st.ethPort || {}

  const roleText = { host: t('Host (WAN)'), device: t('Device (LAN)') }[st.dataRole] || st.dataRole

  return (
    <>
      <Gate cap={status?.caps?.ethPort}>
        <Section title={t('Ethernet port')}>
          <table className="kv">
            <tbody>
              <tr><td>{t('Device')}</td><td className="mono">{ep.iface || '-'}</td></tr>
              <tr><td>{t('Link')}</td><td>{ep.carrier ? (ep.speed ? `${t('Connected')} · ${ep.speed} Mbit/s` : t('Connected')) : t('Not connected')}</td></tr>
              <tr><td>{t('IPv4 address')}</td><td className="mono">{ep.addr || '-'}</td></tr>
            </tbody>
          </table>
          <Field label={t('Port role')} desc={t('LAN: Android shares the connection to the port and gives its devices addresses (DHCP). WAN: the port is an uplink and gets its address from the network it is plugged into. Without a cable the new role starts when one is plugged in.')}>
            <select value={ethMode} onChange={(e) => setEthMode(e.target.value)}>
              <option value="lan">{t('LAN — share the connection to devices on the port')}</option>
              <option value="wan">{t('WAN — use the port as uplink (DHCP)')}</option>
            </select>
          </Field>
        </Section>
        <Actions>
          <button className="btn danger" disabled={!ep.supported || ethMode === ep.mode} onClick={switchEth}>{t('Save & Apply')}</button>
        </Actions>
      </Gate>

      <Section title={t('Type-C port')}>
        <table className="kv">
          <tbody>
            <tr><td>{t('Data role')}</td><td>{roleText}</td></tr>
            <tr><td>{t('Dual-role capable')}</td><td>{st.switchable ? t('Yes') : t('No')}</td></tr>
            <tr><td>{t('USB Ethernet Adapter')}</td><td className={st.usbNetIfaces?.length ? 'mono' : undefined}>{(st.usbNetIfaces || []).join(', ') || t('Not detected')}</td></tr>
            <tr><td>{t('IPv4 address')}</td><td className="mono">{st.ethAddr || '-'}</td></tr>
          </tbody>
        </table>
        <div className="warnbox">{t('Switching the Type-C port to WAN (host) immediately drops the USB/ADB connection. Perform it over Wi-Fi.')}</div>
      </Section>

      <Gate cap={status?.caps?.typec}>
        <Section title={t('WAN Settings')}>
          <Field label={t('Port role')}>
            <select value={wan.role} onChange={(e) => set('role', e.target.value)}>
              <option value="auto">{t('auto')}</option>
              <option value="wan">{t('WAN — use a USB Ethernet adapter as uplink')}</option>
              <option value="lan">{t('LAN — share the connection to a computer over USB')}</option>
            </select>
          </Field>
          <Field label={t('Protocol')}>
            <select value={wan.proto} onChange={(e) => set('proto', e.target.value)}>
              <option value="dhcp">{t('DHCP client')}</option>
              <option value="static">{t('Static address')}</option>
              <option value="pppoe">{t('PPPoE')}</option>
            </select>
          </Field>
          <Field label={t('Device')}>
            <input className="mono" value={wan.iface} onChange={(e) => set('iface', e.target.value)} placeholder="auto" />
          </Field>

          {wan.proto === 'static' && (
            <>
              <Field label={t('IPv4 address')}><input className="mono" value={wan.ip} onChange={(e) => set('ip', e.target.value)} placeholder="192.168.1.2" /></Field>
              <Field label={t('IPv4 netmask')}><input className="mono" value={wan.netmask} onChange={(e) => set('netmask', e.target.value)} placeholder="255.255.255.0" /></Field>
              <Field label={t('IPv4 gateway')}><input className="mono" value={wan.gateway} onChange={(e) => set('gateway', e.target.value)} placeholder="192.168.1.1" /></Field>
              <Field label={t('Use custom DNS servers')}><input className="mono" value={wan.dns} onChange={(e) => set('dns', e.target.value)} placeholder="223.5.5.5" /></Field>
            </>
          )}
          {wan.proto === 'pppoe' && (
            <>
              <Field label={t('PAP/CHAP username')}><input value={wan.pppoeUser} onChange={(e) => set('pppoeUser', e.target.value)} /></Field>
              <Field label={t('PAP/CHAP password')}><input type="password" value={wan.pppoePass} onChange={(e) => set('pppoePass', e.target.value)} /></Field>
            </>
          )}
          <Field label={t('Override MTU')}><input type="number" value={wan.mtu || 1500} onChange={(e) => set('mtu', +e.target.value)} /></Field>
          <Field label={t('LAN subnet')}><input className="mono" value={wan.lanSubnet} onChange={(e) => set('lanSubnet', e.target.value)} placeholder="192.168.42.1/24" /></Field>
          <p className="cbi-desc">{t('DHCP needs the bundled udhcpc package; PPPoE needs the rp-pppoe plugin.')}</p>
        </Section>
        <Actions>
          <button className="btn sec" onClick={() => apply(false)}>{t('Validate')}</button>
          <button className="btn danger" onClick={() => apply(true)}>{t('Save & Apply')}</button>
        </Actions>
      </Gate>
    </>
  )
}
