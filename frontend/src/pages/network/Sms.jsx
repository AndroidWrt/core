// SPDX-License-Identifier: LicenseRef-AndroidWrt
// Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
// Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
import React, { useState, useEffect, useRef, useMemo } from 'react'
import { useOutletContext } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { TbArrowLeft, TbMessagePlus, TbSend, TbTrash } from 'react-icons/tb'
import { api } from '@/lib/api'
import { N_ } from '@/lib/i18n'
import { Check, Section, Actions } from '@/components/Form.jsx'
import Modal from '@/components/Modal.jsx'
import Gate from '@/components/Gate.jsx'
import { useToast } from '@/components/Toast.jsx'
import { errorText, ERRORS } from '@/lib/messages'

// Network → SMS Messages: conversations by number, sending, and the device's SMS support (reborn/sms.go). Messages
// are kept by rebornd, not in Android's own message store.

// GSM 03.38: the default alphabet (one septet each) and its extension table (two). Anything else needs UCS-2.
const GSM = new Set([...'@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !"#¤%&\'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà'])
const GSM_EXT = new Set([...'^{}\\[~]|€\f'])

/** Length in the message's own units and the number of SMS it takes (153 / 67 per part once it is split) */
export function smsParts(text) {
  let septets = 0
  let gsm = true
  for (const ch of text) {
    if (GSM.has(ch)) septets++
    else if (GSM_EXT.has(ch)) septets += 2
    else { gsm = false; break }
  }
  const [units, single, multi] = gsm ? [septets, 160, 153] : [text.length, 70, 67]
  return { units, parts: units === 0 ? 0 : units <= single ? 1 : Math.ceil(units / multi), max: units <= single ? single : multi }
}

// SmsManager.RESULT_ERROR_* and rebornd's own codes (sms.go)
const SEND_ERRORS = {
  [-1]: N_('The AndroidWrt Lite app could not send it.'),
  [-2]: N_('The modem did not report a result.'),
  2: N_('The radio is off.'),
  4: N_('No cellular service.'),
  5: N_('Android’s limit on sent messages was reached.'),
  6: N_('Blocked by fixed dialing numbers.'),
  7: N_('Sending to short codes is not allowed.'),
  8: N_('Sending to short codes is not allowed.'),
}
const sendError = (t, code) => (SEND_ERRORS[code] ? t(SEND_ERRORS[code]) : t('Sending failed (error {{code}}).', { code }))

const lang = () => document.documentElement.lang || undefined
const sameDay = (a, b) => new Date(a).toDateString() === new Date(b).toDateString()
const clock = (ms) => new Date(ms).toLocaleTimeString(lang(), { hour: '2-digit', minute: '2-digit' })
const dayLabel = (ms) => new Date(ms).toLocaleDateString(lang(), { year: 'numeric', month: 'short', day: 'numeric' })
const when = (ms) => (sameDay(ms, Date.now()) ? clock(ms) : dayLabel(ms))

function threadsOf(messages) {
  const by = new Map()
  for (const m of messages) {
    const th = by.get(m.number) || { number: m.number, msgs: [], unread: 0 }
    th.msgs.push(m)
    if (m.dir === 'in' && !m.read) th.unread++
    by.set(m.number, th)
  }
  return [...by.values()].sort((a, b) => b.msgs[b.msgs.length - 1].time - a.msgs[a.msgs.length - 1].time)
}

// What the device can do, above the conversations: only what needs saying
function StateNotice({ t, data }) {
  const st = data.state || {}
  if (!data.enabled) return <div className="warnbox">{t('Short messages are turned off in the settings below.')}</div>
  if (st.reason) {
    return <div className="warnbox">{t(ERRORS[st.reason] || ERRORS.not_supported)}{st.detail ? ` (${st.detail})` : ''}</div>
  }
  if (!st.send) return <div className="muted">{t('Checking this device’s SMS support…')}</div>
  return null
}

function Thread({ t, th, onDelete }) {
  const box = useRef(null)
  const last = th.msgs[th.msgs.length - 1]?.id
  // the newest message in view; only the list scrolls, not the page
  useEffect(() => { if (box.current) box.current.scrollTop = box.current.scrollHeight }, [th.number, last])
  return (
    <div className="sms-msgs" ref={box}>
      {th.msgs.map((m, i) => (
        <React.Fragment key={m.id}>
          {(i === 0 || !sameDay(th.msgs[i - 1].time, m.time)) && <div className="sms-day">{dayLabel(m.time)}</div>}
          <div className={'bubble ' + m.dir + (m.status === 'failed' ? ' failed' : '')}>
            {m.body}
            <div className="meta">
              <span>{clock(m.time)}</span>
              {m.status === 'sending' && <span>{t('Sending…')}</span>}
              {m.status === 'sent' && <span>{t('Sent')}</span>}
              {m.status === 'failed' && <span className="err">{sendError(t, m.error)}</span>}
              <button className="del" title={t('Delete')} aria-label={t('Delete')} onClick={() => onDelete(m)}><TbTrash size={13} /></button>
            </div>
          </div>
        </React.Fragment>
      ))}
    </div>
  )
}

function Composer({ t, number, setNumber, newChat, disabled, onSend }) {
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const p = smsParts(text)
  const send = async () => {
    setBusy(true)
    if (await onSend(text)) setText('')
    setBusy(false)
  }
  return (
    <div className="sms-compose">
      {newChat && (
        <input value={number} onChange={(e) => setNumber(e.target.value)} placeholder={t('Phone number')}
          inputMode="tel" autoComplete="off" aria-label={t('Phone number')} />
      )}
      <textarea value={text} maxLength={1000} onChange={(e) => setText(e.target.value)} placeholder={t('Message')} aria-label={t('Message')}
        onKeyDown={(e) => { if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && text.trim()) send() }} />
      <div className="row">
        <span className="count">{p.parts > 0 ? `${p.units} · ${p.parts} SMS` : ''}</span>
        <button className="btn" disabled={disabled || busy || !text.trim() || !number.trim()} onClick={send}>
          <TbSend size={15} />{t('Send')}
        </button>
      </div>
    </div>
  )
}

export default function Sms() {
  const { t } = useTranslation()
  const toast = useToast()
  const { status, refresh } = useOutletContext()
  const cap = status?.caps?.sms
  const [data, setData] = useState(null)
  const [sel, setSel] = useState(null) // a thread's number, or '' for a new message
  const [number, setNumber] = useState('')
  const [confirm, setConfirm] = useState(null)

  useEffect(() => {
    if (!cap?.ok) return
    const load = () => api.sms().then(setData).catch(() => {})
    load()
    const tm = setInterval(load, 5000)
    return () => clearInterval(tm)
  }, [cap?.ok])

  const threads = useMemo(() => threadsOf(data?.messages || []), [data])
  const th = sel ? threads.find((x) => x.number === sel) : null

  const act = async (body, okText) => {
    try {
      setData(await api.smsAct(body))
      if (okText) toast(okText, 'ok')
      refresh?.()
      return true
    } catch (e) { toast(errorText(t, e), 'err'); return false }
  }

  // opening a conversation marks it read
  useEffect(() => { if (th?.unread) act({ action: 'read', number: th.number }) }, [th?.number, th?.unread])

  const open = (n) => { setSel(n); setNumber(n) }
  const send = async (text) => {
    const ok = await act({ action: 'send', number, body: text, subId: -1 })
    if (ok && sel === '') setSel(number.replace(/[\s\-().]/g, ''))
    return ok
  }
  const canSend = data?.enabled && data?.state?.send === 'ok'

  return (
    <Gate cap={cap}>
      {data && <StateNotice t={t} data={data} />}
      <div className={'sms' + (sel !== null ? ' has-sel' : '')}>
        <section className="card sms-list">
          <div className="card-h">
            <h3>{t('Conversations')}</h3>
            <button className="btn sm" disabled={!canSend} onClick={() => { setSel(''); setNumber('') }}>
              <TbMessagePlus size={15} />{t('New message')}
            </button>
          </div>
          {!data ? <div className="empty">{t('Loading view…')}</div> : threads.length === 0 ? (
            <div className="empty">{t('No messages')}</div>
          ) : (
            <ul className="sms-threads">
              {threads.map((x) => {
                const lastMsg = x.msgs[x.msgs.length - 1]
                return (
                  <li key={x.number}>
                    <button className={x.number === sel ? 'active' : ''} onClick={() => open(x.number)}>
                      <span className="top">
                        <span className="num">{x.number}</span>
                        <span className="when">{when(lastMsg.time)}</span>
                      </span>
                      <span className="top">
                        <span className={'prev' + (lastMsg.status === 'failed' ? ' err' : '')}>{lastMsg.body}</span>
                        {x.unread > 0 && <span className="badge">{x.unread}</span>}
                      </span>
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
        </section>

        <section className="card sms-thread">
          <div className="card-h">
            <h3>
              <button className="btn ghost sm sms-back" onClick={() => setSel(null)} aria-label={t('Back')}><TbArrowLeft size={15} /></button>
              {sel ? <span className="num">{sel}</span> : sel === '' ? t('New message') : t('Messages')}
            </h3>
            {th && (
              <button className="btn ghost sm danger" onClick={() => setConfirm({ thread: th.number })}>
                <TbTrash size={14} />{t('Delete conversation')}
              </button>
            )}
          </div>
          {sel === null ? (
            <div className="empty">{t('Choose a conversation, or start a new message.')}</div>
          ) : (
            <>
              {th ? <Thread t={t} th={th} onDelete={(m) => setConfirm({ msg: m })} /> : <div className="sms-msgs" />}
              <Composer t={t} number={number} setNumber={setNumber} newChat={sel === ''} disabled={!canSend} onSend={send} />
            </>
          )}
        </section>
      </div>

      <Section title={t('Settings')}>
        <Check label={t('Handle short messages')} checked={!!data?.enabled}
          desc={data?.state?.forced
            ? t('This device’s Android build has SMS turned off. AndroidWrt turns it on in the running phone service after every boot, without restarting it. Messages that arrive before that, in the first minute or so after a boot, are lost.')
            : t('Gives the AndroidWrt Lite app the SMS permissions and keeps the messages here.')}
          onChange={(v) => act({ action: 'settings', enabled: v }, t('Configuration changes applied.'))} />
        <Actions>
          <button className="btn sec" disabled={!data?.enabled}
            onClick={() => act({ action: 'test', subId: -1 }, t('A test message was handed to the device. If reception works, it appears in a few seconds.'))}>
            {t('Test reception')}
          </button>
        </Actions>
        <p className="cbi-desc">
          {t('The test puts a message from “AndroidWrt” into the device’s own incoming path. It never leaves the device; a messaging app on the device may show it too.')}
        </p>
      </Section>

      {confirm && (
        <Modal title={confirm.thread ? t('Delete conversation') : t('Delete')} onClose={() => setConfirm(null)}>
          <p>{confirm.thread ? confirm.thread : confirm.msg.body}</p>
          <Actions>
            <button className="btn sec" onClick={() => setConfirm(null)}>{t('Cancel')}</button>
            <button className="btn danger" onClick={async () => {
              const ok = await act(confirm.thread ? { action: 'deleteThread', number: confirm.thread } : { action: 'delete', ids: [confirm.msg.id] })
              if (ok) {
                if (confirm.thread) setSel(null)
                setConfirm(null)
              }
            }}>{t('Delete')}</button>
          </Actions>
        </Modal>
      )}
    </Gate>
  )
}
