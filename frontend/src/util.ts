import { getLocale, t } from './i18n'
import { getState } from './store'
import type { Account, AccountLayout, Address, Endpoint, Folder, ServerPreset } from './types'

function tz(): string | undefined {
  return getState().settings.timezone || undefined
}

function locale() {
  return getLocale()
}

/** Compact date for lists: time today, "Yesterday", day/month this year, full date otherwise. */
export function shortDate(unix: number): string {
  const d = new Date(unix * 1000)
  const now = new Date()
  const opts: Intl.DateTimeFormatOptions = { timeZone: tz() }
  const day = (x: Date) => x.toLocaleDateString('en-CA', opts)
  if (day(d) === day(now)) return d.toLocaleTimeString(locale(), { ...opts, hour: '2-digit', minute: '2-digit' })
  const y = new Date(now.getTime() - 86400000)
  if (day(d) === day(y)) return t('time.yesterday')
  if (d.getFullYear() === now.getFullYear()) return d.toLocaleDateString(locale(), { ...opts, day: 'numeric', month: 'short' })
  return d.toLocaleDateString(locale(), { ...opts, day: '2-digit', month: '2-digit', year: 'numeric' })
}

/** Unix time → value of an <input type="datetime-local"> in the user's time zone. */
export function toZonedInput(unix: number, timeZone: string | undefined = tz()): string {
  const p: Record<string, string> = {}
  const fmt = new Intl.DateTimeFormat('en-CA', { timeZone, year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
  for (const x of fmt.formatToParts(new Date(unix * 1000))) p[x.type] = x.value
  return `${p.year}-${p.month}-${p.day}T${p.hour}:${p.minute}`
}

/** Value of an <input type="datetime-local"> in the user's time zone → unix time (null if invalid). */
export function fromZonedInput(value: string, timeZone: string | undefined = tz()): number | null {
  const wall = (v: string) => {
    const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(v)
    return m ? Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5]) / 1000 : null
  }
  const target = wall(value)
  if (target === null) return null
  // Start from the wall time read as UTC, then correct by the zone offset
  // (twice, in case the first guess falls on the other side of a DST change).
  let guess = target
  for (let i = 0; i < 2; i++) guess -= (wall(toZonedInput(guess, timeZone)) ?? target) - target
  return guess
}

export type SchedulePreset = 'tomorrowMorning' | 'tomorrowAfternoon' | 'monday'

/** Usual "send later" times in the user's time zone: tomorrow 8:00 and 13:00, next Monday 8:00 (unless that is tomorrow). */
export function schedulePresets(now = Date.now() / 1000, timeZone: string | undefined = tz()): { key: SchedulePreset; at: number }[] {
  const [y, m, d] = toZonedInput(now, timeZone).slice(0, 10).split('-').map(Number)
  const at = (days: number, hm: string) => fromZonedInput(`${new Date(Date.UTC(y, m - 1, d + days)).toISOString().slice(0, 10)}T${hm}`, timeZone)!
  const toMonday = (8 - new Date(Date.UTC(y, m - 1, d)).getUTCDay()) % 7 || 7
  const out: { key: SchedulePreset; at: number }[] = [
    { key: 'tomorrowMorning', at: at(1, '08:00') },
    { key: 'tomorrowAfternoon', at: at(1, '13:00') },
  ]
  if (toMonday > 1) out.push({ key: 'monday', at: at(toMonday, '08:00') })
  return out
}

/** Medium date and time, e.g. "ven. 22 nov., 08:00". */
export function dateTimeShort(unix: number): string {
  return new Date(unix * 1000).toLocaleString(locale(), { timeZone: tz(), weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

export function fullDate(unix: number): string {
  return new Date(unix * 1000).toLocaleString(locale(), { timeZone: tz(), dateStyle: 'full', timeStyle: 'short' })
}

export function relativeTime(unix?: number): string {
  if (!unix) return t('acct.never')
  const diff = Math.round(Date.now() / 1000 - unix)
  const rtf = new Intl.RelativeTimeFormat(locale(), { numeric: 'auto' })
  if (diff < 60) return rtf.format(-diff, 'second')
  if (diff < 3600) return rtf.format(-Math.round(diff / 60), 'minute')
  if (diff < 86400) return rtf.format(-Math.round(diff / 3600), 'hour')
  return rtf.format(-Math.round(diff / 86400), 'day')
}

export function formatSize(n: number): string {
  if (n < 1024) return `${n} ${t('size.b')}`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} ${t('size.kb')}`
  if (n < 1024 ** 3) return `${(n / 1024 / 1024).toFixed(1)} ${t('size.mb')}`
  return `${(n / 1024 ** 3).toFixed(1)} ${t('size.gb')}`
}

export function displayName(a: Address | undefined): string {
  if (!a) return ''
  return a.name?.trim() || a.addr
}

export function formatAddress(a: Address): string {
  return a.name ? `${a.name} <${a.addr}>` : a.addr
}

const emailRe = /^[^\s@<>(),;:"]+@[^\s@<>(),;:"]+\.[^\s@<>(),;:"]+$/

export function isEmail(s: string): boolean {
  return emailRe.test(s.trim())
}

/** Parses "Name <a@b>, c@d" into addresses; invalid entries are returned separately. */
export function parseAddresses(input: string): { valid: Address[]; invalid: string[] } {
  const valid: Address[] = []
  const invalid: string[] = []
  // split on commas/semicolons outside quotes and angle brackets
  const parts: string[] = []
  let cur = ''
  let quote = false
  let angle = false
  for (const ch of input) {
    if (ch === '"') quote = !quote
    if (ch === '<') angle = true
    if (ch === '>') angle = false
    if ((ch === ',' || ch === ';' || ch === '\n') && !quote && !angle) {
      parts.push(cur)
      cur = ''
    } else cur += ch
  }
  parts.push(cur)
  for (const raw of parts) {
    const p = raw.trim()
    if (!p) continue
    const m = p.match(/^(.*)<([^<>]+)>$/)
    if (m) {
      const addr = m[2].trim()
      const name = m[1].trim().replace(/^"|"$/g, '')
      if (isEmail(addr)) valid.push({ name: name || undefined, addr })
      else invalid.push(p)
    } else if (isEmail(p)) valid.push({ addr: p })
    else invalid.push(p)
  }
  return { valid, invalid }
}

export function accountLabel(a?: Account): string {
  if (!a) return ''
  return a.displayName && a.displayName !== a.email ? a.displayName : a.email
}

const palette = ['#2563eb', '#16a34a', '#d97706', '#db2777', '#7c3aed', '#0891b2', '#dc2626', '#4d7c0f']

export function accountColor(a?: Account): string {
  if (!a) return '#888'
  if (a.color && /^#[0-9a-fA-F]{3,8}$/.test(a.color)) return a.color
  return palette[a.id % palette.length]
}

/** Reads the accountLayout setting: unknown ids are dropped, accounts not placed yet come last without a category. */
export function accountLayout(raw: string | undefined, accounts: Account[]): AccountLayout {
  let stored: Partial<AccountLayout> | null = null
  try {
    stored = JSON.parse(raw || '{}')
  } catch {
    // unreadable value: same as no layout
  }
  const left = new Set(accounts.map((a) => a.id))
  const take = (ids: unknown) => (Array.isArray(ids) ? ids.filter((id: number) => left.delete(id)) : [])
  const ungrouped = take(stored?.ungrouped)
  const groups = (Array.isArray(stored?.groups) ? stored.groups : []).map((g) => ({ ...g, accounts: take(g.accounts) }))
  const ids = new Set(accounts.map((a) => a.id))
  const collapsedAccounts = Array.isArray(stored?.collapsedAccounts) ? stored.collapsedAccounts.filter((id) => ids.has(id)) : []
  const collapsedFolders = Array.isArray(stored?.collapsedFolders) ? stored.collapsedFolders.filter((id) => typeof id === 'number') : []
  return {
    ungrouped: [...ungrouped, ...accounts.filter((a) => left.has(a.id)).map((a) => a.id)],
    groups,
    ...(collapsedAccounts.length ? { collapsedAccounts } : {}),
    ...(collapsedFolders.length ? { collapsedFolders } : {}),
  }
}

/** Accounts in display order, ignoring the categories. */
export function orderedAccounts(layout: AccountLayout, accounts: Account[]): Account[] {
  const byId = new Map(accounts.map((a) => [a.id, a]))
  return [...layout.ungrouped, ...layout.groups.flatMap((g) => g.accounts)].map((id) => byId.get(id)!)
}

/** Moves an account into a category (null = none), before another account or at the end. */
export function moveAccount(layout: AccountLayout, id: number, groupId: string | null, beforeId?: number): AccountLayout {
  const place = (list: number[], gid: string | null) => {
    const next = list.filter((x) => x !== id)
    if (gid === groupId) {
      const at = beforeId === undefined ? -1 : next.indexOf(beforeId)
      next.splice(at < 0 ? next.length : at, 0, id)
    }
    return next
  }
  return { ...layout, ungrouped: place(layout.ungrouped, null), groups: layout.groups.map((g) => ({ ...g, accounts: place(g.accounts, g.id) })) }
}

/** Reads the serverPresets setting; an unreadable value means no preset. */
export function serverPresets(raw: string | undefined): ServerPreset[] {
  try {
    const list = JSON.parse(raw || '[]')
    return Array.isArray(list) ? list : []
  } catch {
    return []
  }
}

/** Whether a preset already holds these servers. */
export function hasServerPreset(presets: ServerPreset[], imap: Endpoint, smtp: Endpoint): boolean {
  const same = (a: Endpoint, b: Endpoint) => a.host.toLowerCase() === b.host.toLowerCase() && a.port === b.port && a.security === b.security
  return presets.some((p) => same(p.imap, imap) && same(p.smtp, smtp))
}

export function folderLabel(f: Folder): string {
  if (f.role && f.role !== 'inbox') {
    const key = ('role.' + f.role) as Parameters<typeof t>[0]
    const translated = t(key)
    if (translated !== key) return translated
  }
  if (f.role === 'inbox') return t('role.inbox')
  const leaf = f.delimiter ? f.name.split(f.delimiter).pop() : f.name
  return leaf || f.name
}

/** Whether a folder sits below another one of the same account (role folders always stay at the top level). */
export function isSubfolder(child: Folder, parent: Folder): boolean {
  return !child.role && child.accountId === parent.accountId && !!parent.delimiter && child.name.startsWith(parent.name + parent.delimiter)
}

export function folderDepth(f: Folder): number {
  if (!f.delimiter || f.role) return 0
  return Math.min(4, f.name.split(f.delimiter).length - 1)
}

export function escapeHTML(s: string): string {
  return s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!)
}

export function textToHTML(s: string): string {
  return escapeHTML(s).replace(/\n/g, '<br>')
}

export function htmlToText(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  doc.querySelectorAll('br').forEach((b) => b.replaceWith('\n'))
  doc.querySelectorAll('p,div,li,tr,h1,h2,h3,blockquote').forEach((el) => el.append('\n'))
  return (doc.body.textContent || '').replace(/\n{3,}/g, '\n\n').trim()
}

// CSS properties that could take a fragment out of the editor area (a fake
// screen laid over the interface). The server already keeps only formatting
// properties; this is the browser-side safety net.
const positioningStyle = /^(position|z-index|inset(-.*)?|top|right|bottom|left|transform(-.*)?|translate|rotate|scale|display|visibility|float|clip(-path)?|mask(-.*)?|filter|backdrop-filter|opacity|content|cursor|pointer-events)$/i

export function blockedEditorStyle(property: string): boolean {
  return positioningStyle.test(property.trim())
}

/** Strips elements, handlers and positioning styles that must never be inserted in the composer. */
export function cleanFragment(html: string): string {
  const doc = new DOMParser().parseFromString(html, 'text/html')
  doc.querySelectorAll('style,script,link,meta,iframe,object,embed,form,base').forEach((el) => el.remove())
  doc.querySelectorAll('*').forEach((el) => {
    for (const attr of Array.from(el.attributes)) {
      if (attr.name.startsWith('on')) el.removeAttribute(attr.name)
    }
    const style = (el as HTMLElement).style
    if (style) {
      for (const prop of Array.from(style)) {
        if (blockedEditorStyle(prop)) style.removeProperty(prop)
      }
      if (!style.length) el.removeAttribute('style')
    }
  })
  return doc.body.innerHTML
}

export function mentionsAttachment(text: string): boolean {
  return /\b(pi[eè]ce[s]? jointe[s]?|ci-joint|en pj|attached|attachment|enclosed)\b/i.test(text)
}

export function debounce<A extends unknown[]>(fn: (...a: A) => void, ms: number) {
  let h: ReturnType<typeof setTimeout> | undefined
  return (...a: A) => {
    if (h) clearTimeout(h)
    h = setTimeout(() => fn(...a), ms)
  }
}

export type PreviewKind = 'image' | 'pdf' | 'audio' | 'video' | 'text'

// Keep in sync with previewType in backend/internal/api/messages_handlers.go:
// the server only serves these types inline (?inline=1).
const inlineTypes: Record<string, PreviewKind> = {
  'image/png': 'image', 'image/jpeg': 'image', 'image/gif': 'image', 'image/webp': 'image', 'image/bmp': 'image', 'image/avif': 'image',
  'application/pdf': 'pdf',
  'audio/mpeg': 'audio', 'audio/ogg': 'audio', 'audio/wav': 'audio', 'audio/webm': 'audio', 'audio/mp4': 'audio', 'audio/flac': 'audio',
  'video/mp4': 'video', 'video/webm': 'video', 'video/ogg': 'video',
}
const inlineExts: Record<string, string> = {
  png: 'image/png', jpg: 'image/jpeg', jpeg: 'image/jpeg', gif: 'image/gif', webp: 'image/webp', bmp: 'image/bmp', avif: 'image/avif',
  pdf: 'application/pdf',
  mp3: 'audio/mpeg', ogg: 'audio/ogg', oga: 'audio/ogg', wav: 'audio/wav', m4a: 'audio/mp4', flac: 'audio/flac',
  mp4: 'video/mp4', m4v: 'video/mp4', webm: 'video/webm', ogv: 'video/ogg',
}
// Text is downloaded and shown as plain text by the app, never rendered (HTML and SVG show their source).
const textTypes = new Set(['image/svg+xml', 'application/json', 'application/xml', 'application/x-yaml', 'application/yaml', 'application/csv'])
const textExts = new Set(['txt', 'text', 'log', 'csv', 'tsv', 'md', 'markdown', 'json', 'xml', 'yml', 'yaml', 'ini', 'conf', 'cfg', 'ics', 'vcf'])

/** How an attachment can be previewed in the app, or null when it can only be downloaded. */
export function previewKind(contentType: string, filename: string): PreviewKind | null {
  let ct = contentType.split(';')[0].trim().toLowerCase()
  if (ct === 'image/jpg' || ct === 'image/pjpeg') ct = 'image/jpeg'
  const ext = /\.([a-z0-9]+)$/i.exec(filename)?.[1].toLowerCase() ?? ''
  if (inlineTypes[ct]) return inlineTypes[ct]
  if (ct.startsWith('text/') || textTypes.has(ct)) return 'text'
  if (ct === '' || ct === 'application/octet-stream' || ct === 'binary/octet-stream' || ct === 'application/x-download') {
    if (inlineExts[ext]) return inlineTypes[inlineExts[ext]]
    if (textExts.has(ext)) return 'text'
  }
  return null
}
