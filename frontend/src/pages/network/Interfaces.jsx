// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import {
  TbNetwork, TbUsb, TbWifi, TbAccessPoint, TbDeviceMobile,
  TbShieldCheck, TbPlug, TbPointFilled,
} from 'react-icons/tb'
import { api } from '@/lib/api'
import { N_ } from '@/lib/i18n'
import { fmtBytes } from '@/lib/format'

const TYPE_META = {
  ethernet: { k: N_('Ethernet Adapter'), Ic: TbNetwork },
  usb: { k: N_('USB Ethernet Adapter'), Ic: TbUsb },
  wifi: { k: N_('Wireless Adapter'), Ic: TbWifi },
  ap: { k: N_('Access Point'), Ic: TbAccessPoint },
  cellular: { k: N_('Cellular Network'), Ic: TbDeviceMobile },
  vpn: { k: N_('Tunnel Interface'), Ic: TbShieldCheck },
  loopback: { k: N_('Loopback'), Ic: TbPointFilled },
  other: { k: N_('Unknown'), Ic: TbPlug },
}

export default function Interfaces() {
  const { t } = useTranslation()
  const [ifaces, setIfaces] = useState(null)
  useEffect(() => {
    const load = () => api.interfaces().then(setIfaces).catch(() => setIfaces([]))
    load(); const tm = setInterval(load, 3000); return () => clearInterval(tm)
  }, [])
  if (!ifaces) return <div className="muted">{t('Loading view…')}</div>

  // Hide loopback, plus cellular/other virtual interfaces that are down with no address and no traffic (there are twenty rmnet interfaces)
  const list = ifaces.filter((i) => {
    if (i.type === 'loopback') return false
    if (['ethernet', 'usb', 'ap', 'wifi'].includes(i.type)) return true
    return i.up || (i.ipv4?.length || 0) > 0 || i.rxBytes > 0 || i.txBytes > 0
  }).sort((a, b) => (b.ipv4?.length || 0) - (a.ipv4?.length || 0) || (b.up - a.up) || a.name.localeCompare(b.name))

  return (
    <>
      <p className="pagedesc">{t('Live view of all physical and virtual network interfaces. A Type-C Ethernet adapter appears here as eth* or usb* once plugged in.')}</p>
      <div className="ifgrid">
        {list.map((i) => {
          const m = TYPE_META[i.type] || TYPE_META.other
          return (
            <section className="card iface" key={i.name}>
              <div className="iface-head">
                <span className="iface-ic"><m.Ic size={20} /></span>
                <div className="iface-t">
                  <div className="iface-name">{i.name}</div>
                  <div className="muted small">{t(m.k)}</div>
                </div>
                <span className={'pill ' + (i.up ? 'on' : 'off')}>{i.up ? t('Active') : t('Device is not active')}</span>
              </div>
              <table className="kv compact">
                <tbody>
                  <tr><td>{t('MAC')}</td><td className="mono">{i.mac || '-'}</td></tr>
                  <tr><td>{t('IPv4')}</td><td className="mono">{i.ipv4?.join(', ') || '-'}</td></tr>
                  <tr><td>{t('IPv6')}</td><td className="mono">{i.ipv6?.[0] || '-'}</td></tr>
                  <tr><td>{t('RX')}</td><td>{fmtBytes(i.rxBytes)}</td></tr>
                  <tr><td>{t('TX')}</td><td>{fmtBytes(i.txBytes)}</td></tr>
                  <tr><td>{t('MTU')}</td><td>{i.mtu}</td></tr>
                  {(i.type === 'ethernet' || i.type === 'usb') &&
                    <tr><td>{t('Carrier')}</td><td>{i.carrier ? t('Connected') : t('Not connected')}{i.speed ? ` · ${i.speed}` : ''}</td></tr>}
                </tbody>
              </table>
            </section>
          )
        })}
      </div>
    </>
  )
}
