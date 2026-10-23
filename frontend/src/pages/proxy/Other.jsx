import React from 'react'
import { useTranslation } from 'react-i18next'
import { Field, Check, Section, Actions } from '../../components/Form.jsx'
import { useProxy } from './ProxyApp.jsx'
import RichText from '../../components/RichText.jsx'
import { ListBox, PortSelect } from './shared.jsx'

const COMMON = '22,25,53,80,143,443,465,587,853,873,993,995,5222,8080,8443,9418'

// Mirrors Passwall "Other Settings": forwarding settings + Xray sniffing
export default function Other() {
  const { t } = useTranslation()
  const { cfg, update, save } = useProxy()
  const f = cfg.forwarding
  const F = (k) => (v) => update('forwarding', { [k]: v })
  const noPattern = { value: 'disable', label: t('No patterns are used') }
  const all = { value: '1:65535', label: t('All') }

  return (
    <>
      <Section title={t('Forwarding Settings')}>
        <Field label={t('TCP No Redir Ports')}><PortSelect value={f.tcpNoRedirPorts} onChange={F('tcpNoRedirPorts')} presets={[noPattern, all]} /></Field>
        <Field label={t('UDP No Redir Ports')}
          desc={<span className="warn-text">{t("Fill in the ports you don't want to be forwarded by the agent, with the highest priority.")}</span>}>
          <PortSelect value={f.udpNoRedirPorts} onChange={F('udpNoRedirPorts')} presets={[noPattern, all]} />
        </Field>
        <Field label={t('TCP Proxy Drop Ports')}><PortSelect value={f.tcpDropPorts} onChange={F('tcpDropPorts')} presets={[noPattern]} /></Field>
        <Field label={t('UDP Proxy Drop Ports')}>
          <PortSelect value={f.udpDropPorts} onChange={F('udpDropPorts')} presets={[noPattern, { value: '443', label: t('QUIC') }]} />
        </Field>
        <Field label={t('TCP Redir Ports')}>
          <PortSelect value={f.tcpRedirPorts} onChange={F('tcpRedirPorts')}
            presets={[all, { value: COMMON, label: t('Common Use') }, { value: '80,443', label: t('Only Web') }]} />
        </Field>
        <Field label={t('UDP Redir Ports')}>
          <PortSelect value={f.udpRedirPorts} onChange={F('udpRedirPorts')} presets={[all, { value: '53', label: 'DNS' }]} />
        </Field>
        <p className="cbi-desc warn-text"><RichText s={t('The port settings support single ports and ranges.<br>Separate multiple ports with commas (,).<br>Example: 21,80,443,1000:2000.')} /></p>
        <Check label={t('IPv6 TProxy')} desc={<span className="warn-text">{t('Experimental feature. Make sure that your node supports IPv6.')}</span>}
          checked={f.ipv6Tproxy} onChange={F('ipv6Tproxy')} />
      </Section>

      <Section title={`Xray ${t('Settings')}`}>
        <Check label={t('Override the connection destination address')}
          desc={<RichText s={t('Override the connection destination address with the sniffed domain.<br />Otherwise use sniffed domain for routing only.<br />If using shunt nodes, configure the domain shunt rules correctly.')} />}
          checked={!f.routeOnly} onChange={(v) => F('routeOnly')(!v)} />
        {!f.routeOnly && (
          <Field label={t('Excluded Domains')} desc={t('If the traffic sniffing result is in this list, the destination address will not be overridden.')}>
            <ListBox rows={8} value={f.sniffExclude} onChange={F('sniffExclude')} />
          </Field>
        )}
      </Section>

      <Actions><button className="btn" onClick={() => save()}>{t('Save & Apply')}</button></Actions>
    </>
  )
}
