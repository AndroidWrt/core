import React, { useState } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { api } from '../api'
import { useToast } from '../components/Toast.jsx'
import { Check, Section, Actions } from '../components/Form.jsx'
import { errorText, resultText } from '../messages'
import Table from '../components/Table.jsx'

// System → Software: core components (Xray / SmartDNS / Geo data)
export default function Software() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status } = useOutletContext()
  const [viaProxy, setViaProxy] = useState(true)
  const [infos, setInfos] = useState(null)
  const [busy, setBusy] = useState('')

  const check = async () => {
    setBusy('check')
    try { setInfos(await api.updateCheck(viaProxy)) }
    catch (e) { toast(errorText(t, e), 'err') }
    setBusy('')
  }
  const run = async (component) => {
    setBusy(component)
    try { toast(resultText(t, await api.doUpdate(component, viaProxy)), 'ok') }
    catch (e) { toast(errorText(t, e), 'err') }
    setBusy('')
  }

  const rows = [
    { id: 'xray', name: 'Xray' },
    { id: 'smartdns', name: 'SmartDNS' },
    { id: 'geo', name: t('GeoIP / GeoSite data') },
  ]
  const info = (id) => infos?.find((i) => i.component === id)
  // Current version: xray prints "Xray 26.10.21 (...)", smartdns prints "smartdns 1.2026... (Release48.4)"
  const installed = (id) => {
    const v = id === 'xray' ? status?.coreVers?.xray : id === 'smartdns' ? status?.coreVers?.smartdns : ''
    if (!v) return info(id)?.current || '-'
    const rel = v.match(/\((Release[^)]+)\)/)
    return rel ? rel[1] : (v.split(' ')[1] || v)
  }

  return (
    <>
      <Section title={t('Software')} sub={t('Core components are downloaded from their official GitHub releases (arm64).')}>
        <Check label={t('Download via proxy')} desc={t('Use the local Xray proxy when GitHub is not reachable directly.')}
          checked={viaProxy} onChange={setViaProxy} />
        <Table rows={rows} rowKey={(r) => r.id} cols={[
          { title: t('Name'), render: (r) => <b>{r.name}</b> },
          { title: t('Installed'), render: (r) => <span className="mono">{installed(r.id)}</span> },
          { title: t('Available'), render: (r) => (<>{info(r.id)?.latest || '-'}{info(r.id)?.hasUpdate && <span className="pill warn" style={{ marginInlineStart: 6 }}>{t('Update')}</span>}</>) },
          { title: t('Actions'), end: true, render: (r) => (
            <button className="btn sec sm" disabled={!!busy} onClick={() => run(r.id)}>
              {busy === r.id ? t('Updating…') : t('Update')}
            </button>) },
        ]} />
      </Section>
      <Actions><button className="btn" disabled={!!busy} onClick={check}>{busy === 'check' ? t('Checking…') : t('Check for updates')}</button></Actions>
    </>
  )
}
