// Automatic reply (vacation responder) settings, one configuration per account.
import { useEffect, useState, type KeyboardEvent } from 'react'
import { ApiError, api } from '../api'
import { t } from '../i18n'
import { navigate } from '../router'
import { loadAccounts, toast, useStore } from '../store'
import type { AutoReply } from '../types'
import { accountLayout, fromZonedInput, fullDate, orderedAccounts, toZonedInput } from '../util'
import { RichEditor } from './Editor'
import { Icon } from './Icons'

// Mirrors autoreply.NormalizePattern on the server (which has the last word).
const patternChars = /^[\p{L}\p{N}.\-_+@*?=!#$%&'/^`{|}~]+$/u
function validPattern(p: string) {
  return p.length <= 320 && patternChars.test(p) && (p.match(/@/g) ?? []).length <= 1 && !p.endsWith('@')
}

function statusOf(r: AutoReply, now = Date.now() / 1000): 'active' | 'scheduled' | 'ended' | 'off' {
  if (!r.enabled) return 'off'
  if (now < r.startAt) return 'scheduled'
  if (r.endAt && now >= r.endAt) return 'ended'
  return 'active'
}

const nowMinute = () => Math.floor(Date.now() / 60000) * 60

interface Form {
  enabled: boolean
  start: string
  hasEnd: boolean
  end: string
  subject: string
  bodyHtml: string
  contactsOnly: boolean
  allow: string[]
  deny: string[]
}

function toForm(r: AutoReply): Form {
  const start = r.startAt || nowMinute()
  return {
    enabled: r.enabled,
    start: toZonedInput(start),
    hasEnd: r.endAt > 0,
    end: toZonedInput(r.endAt || start + 7 * 86400),
    subject: r.subject,
    bodyHtml: r.bodyHtml,
    contactsOnly: r.contactsOnly,
    allow: r.allow,
    deny: r.deny,
  }
}

function errorText(e: unknown) {
  if (!(e instanceof ApiError)) return t('err.network')
  if (e.code === 'invalid_period') return t('ar.err.period')
  if (e.code === 'empty_body') return t('ar.err.body')
  if (e.code === 'invalid_pattern') return t('ar.err.pattern', { p: e.message.replace(/^invalid sender pattern: /, '') })
  return e.message
}

export function AutoReplySettings({ selected }: { selected?: number }) {
  const settings = useStore((s) => s.settings)
  const all = useStore((s) => s.accounts)
  const accounts = orderedAccounts(accountLayout(settings.accountLayout, all), all)
  const fallback = accounts.find((a) => a.isDefault)?.id ?? accounts[0]?.id
  const [accountId, setAccountId] = useState<number | undefined>(accounts.some((a) => a.id === selected) ? selected : fallback)
  const [saved, setSaved] = useState<AutoReply | null>(null)
  const [form, setForm] = useState<Form | null>(null)
  const [editorKey, setEditorKey] = useState(0)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (accountId === undefined && fallback !== undefined) setAccountId(fallback)
  }, [accountId, fallback])

  useEffect(() => {
    if (accountId === undefined) return
    let live = true
    setSaved(null)
    setForm(null)
    api
      .get<AutoReply>(`/accounts/${accountId}/auto-reply`)
      .then((r) => {
        if (!live) return
        setSaved(r)
        setForm(toForm(r))
        setEditorKey((k) => k + 1)
      })
      .catch((e) => live && toast(errorText(e), 'error'))
    return () => {
      live = false
    }
  }, [accountId])

  if (accounts.length === 0) return <p className="card muted">{t('ar.noAccount')}</p>

  const set = (patch: Partial<Form>) => setForm((f) => (f ? { ...f, ...patch } : f))

  const save = async () => {
    if (!form || accountId === undefined) return
    const startAt = fromZonedInput(form.start)
    if (startAt === null) {
      toast(t('ar.err.start'), 'error')
      return
    }
    const endAt = form.hasEnd ? fromZonedInput(form.end) : 0
    if (endAt === null || (endAt !== 0 && endAt <= startAt)) {
      toast(t('ar.err.period'), 'error')
      return
    }
    setBusy(true)
    try {
      const r = await api.put<AutoReply>(`/accounts/${accountId}/auto-reply`, {
        enabled: form.enabled,
        startAt,
        endAt,
        subject: form.subject,
        bodyHtml: form.bodyHtml,
        contactsOnly: form.contactsOnly,
        allow: form.allow,
        deny: form.deny,
      })
      setSaved(r)
      // Patterns come back normalised (e.g. "domain.com" → "*@domain.com").
      setForm((f) => (f ? { ...f, allow: r.allow, deny: r.deny } : f))
      void loadAccounts() // banner above the message list
      toast(t('ar.saved'), 'success')
    } catch (e) {
      toast(errorText(e), 'error')
    } finally {
      setBusy(false)
    }
  }

  const status = saved ? statusOf(saved) : null
  return (
    <div className="card form autoreply">
      <p className="muted small">{t('ar.hint')}</p>
      {accounts.length > 1 && (
        <label className="setting">
          <span>{t('ar.account')}</span>
          <select value={accountId} onChange={(e) => setAccountId(Number(e.target.value))}>
            {accounts.map((a) => (
              <option key={a.id} value={a.id}>
                {a.email}
              </option>
            ))}
          </select>
        </label>
      )}
      {!form ? (
        <p className="muted">{t('app.loading')}</p>
      ) : (
        <>
          <label className="setting toggle">
            <span>
              {t('ar.enable')} {status && <span className={'status ' + (status === 'active' ? 's-ok' : status === 'scheduled' ? 's-paused' : '')}>{t(('ar.status.' + status) as never)}</span>}
            </span>
            <input type="checkbox" checked={form.enabled} onChange={(e) => set({ enabled: e.target.checked })} />
          </label>

          <div className="grid2">
            <label>
              {t('ar.start')}
              <input type="datetime-local" value={form.start} onChange={(e) => set({ start: e.target.value })} required />
            </label>
            <label>
              <span className="check">
                <input type="checkbox" checked={form.hasEnd} onChange={(e) => set({ hasEnd: e.target.checked })} /> {t('ar.hasEnd')}
              </span>
              <input type="datetime-local" value={form.end} onChange={(e) => set({ end: e.target.value })} disabled={!form.hasEnd} aria-label={t('ar.end')} />
            </label>
          </div>

          <label>
            {t('ar.subject')}
            <input value={form.subject} onChange={(e) => set({ subject: e.target.value })} maxLength={300} placeholder={t('ar.subjectHint')} />
          </label>
          <div>
            <div className="field-label">{t('ar.message')}</div>
            <RichEditor key={editorKey} initialHTML={form.bodyHtml} onChange={(html) => set({ bodyHtml: html })} />
          </div>

          <h3>{t('ar.recipients')}</h3>
          <label className="check">
            <input type="checkbox" checked={form.contactsOnly} onChange={(e) => set({ contactsOnly: e.target.checked })} /> {t('ar.contactsOnly')}
          </label>
          <p className="muted small">{t('ar.patternHelp')}</p>
          <PatternList label={t('ar.allow')} hint={t('ar.allowHint')} items={form.allow} onChange={(allow) => set({ allow })} />
          <PatternList label={t('ar.deny')} hint={t('ar.denyHint')} items={form.deny} onChange={(deny) => set({ deny })} />
          <p className="notice info small">{t('ar.builtin')}</p>

          <div className="row end">
            <button className="btn primary" disabled={busy} onClick={() => void save()}>
              {t('act.save')}
            </button>
          </div>
        </>
      )}
    </div>
  )
}

function PatternList({ label, hint, items, onChange }: { label: string; hint: string; items: string[]; onChange: (items: string[]) => void }) {
  const [value, setValue] = useState('')
  const add = () => {
    const p = value.trim().toLowerCase()
    if (!p) return
    if (!validPattern(p)) {
      toast(t('ar.err.pattern', { p }), 'error')
      return
    }
    if (!items.includes(p)) onChange([...items, p])
    setValue('')
  }
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault()
      add()
    }
  }
  return (
    <fieldset className="setting-group pattern-list">
      <legend>{label}</legend>
      <span className="muted small">{hint}</span>
      <div className="row gap wrap">
        {items.length === 0 && <span className="muted small">{t('ar.empty')}</span>}
        {items.map((p) => (
          <span key={p} className="chip pattern">
            <code>{p}</code>
            <button type="button" className="icon-btn small" onClick={() => onChange(items.filter((x) => x !== p))} title={t('ar.remove', { p })} aria-label={t('ar.remove', { p })}>
              <Icon name="x" size={12} />
            </button>
          </span>
        ))}
      </div>
      <div className="row gap">
        <input className="grow" value={value} onChange={(e) => setValue(e.target.value)} onKeyDown={onKey} placeholder={t('ar.patternPlaceholder')} maxLength={320} spellCheck={false} aria-label={label} />
        <button type="button" className="btn small" onClick={add} disabled={!value.trim()}>
          <Icon name="plus" size={14} /> {t('ar.add')}
        </button>
      </div>
    </fieldset>
  )
}

/** Reminder shown above the message list while an automatic reply is active. */
export function AutoReplyBanner() {
  const all = useStore((s) => s.accounts)
  const layout = useStore((s) => s.settings.accountLayout)
  const [now, setNow] = useState(() => Date.now() / 1000)
  const [busy, setBusy] = useState<number | null>(null)
  // A scheduled reply becomes active (or an active one ends) without reloading.
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now() / 1000), 60_000)
    return () => window.clearInterval(id)
  }, [])

  const active = orderedAccounts(accountLayout(layout, all), all).filter((a) => a.autoReply && now >= a.autoReply.startAt && (!a.autoReply.endAt || now < a.autoReply.endAt))
  if (active.length === 0) return null

  const disable = async (id: number) => {
    setBusy(id)
    try {
      const r = await api.get<AutoReply>(`/accounts/${id}/auto-reply`)
      const { startAt, endAt, subject, bodyHtml, contactsOnly, allow, deny } = r
      await api.put(`/accounts/${id}/auto-reply`, { enabled: false, startAt, endAt, subject, bodyHtml, contactsOnly, allow, deny })
      await loadAccounts()
      toast(t('ar.disabled'), 'success')
    } catch (e) {
      toast(errorText(e), 'error')
    } finally {
      setBusy(null)
    }
  }

  return (
    <div className="autoreply-banners">
      {active.map((a) => (
        <div key={a.id} className="notice info small autoreply-banner" role="status">
          <Icon name="send" size={14} />
          <span className="grow">{a.autoReply!.endAt ? t('ar.bannerUntil', { email: a.email, date: fullDate(a.autoReply!.endAt) }) : t('ar.banner', { email: a.email })}</span>
          <button className="link" onClick={() => navigate(`settings/autoreply?id=${a.id}`)}>
            {t('ar.settings')}
          </button>
          <button className="link" disabled={busy === a.id} onClick={() => void disable(a.id)}>
            {t('ar.disable')}
          </button>
        </div>
      ))}
    </div>
  )
}
