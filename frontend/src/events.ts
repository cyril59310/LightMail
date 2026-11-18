// Server-Sent Events: real-time updates pushed by the backend.
import { t } from './i18n'
import { bumpLists, getState, loadAccounts, loadCounters, loadFolders, loadOutbox, setState, toast } from './store'
import type { Notification, OutboxItem } from './types'
import { debounce } from './util'

let source: EventSource | null = null

const refreshCounters = debounce(() => void loadCounters().catch(() => {}), 500)
const refreshFolders = debounce(() => void loadFolders().catch(() => {}), 500)
const refreshLists = debounce(() => bumpLists(), 400)
const refreshAccounts = debounce(() => void loadAccounts().catch(() => {}), 300)

// browserNotify shows a system notification while the app is in the
// background. Returns false when nothing was shown (the caller then falls
// back to an in-app toast).
function browserNotify(title: string, body: string, tag: string): boolean {
  if (getState().settings.browserNotifications !== 'true') return false
  if (!('Notification' in window) || Notification.permission !== 'granted') return false
  if (document.visibilityState === 'visible' && document.hasFocus()) return false
  try {
    // One tag per notification: a shared tag silently replaces the previous one.
    const n = new Notification(title, { body, tag, icon: '/favicon.svg' })
    n.onclick = () => {
      window.focus()
      n.close()
    }
    return true
  } catch {
    return false // unsupported (e.g. mobile browsers requiring a service worker)
  }
}

export function connectEvents() {
  if (source) return
  source = new EventSource('/api/v1/events', { withCredentials: true })
  source.addEventListener('messages', () => {
    refreshLists()
    refreshCounters()
    refreshFolders()
  })
  source.addEventListener('folders', () => refreshFolders())
  source.addEventListener('account', (e) => {
    try {
      const d = JSON.parse((e as MessageEvent).data) as { id: number; status: string; lastError?: string; lastSyncOkAt?: number }
      setState((s) => ({
        accounts: s.accounts.map((a) => (a.id === d.id ? { ...a, status: d.status as never, lastError: d.lastError, lastSyncOkAt: d.lastSyncOkAt } : a)),
      }))
    } catch {
      refreshAccounts()
    }
  })
  source.addEventListener('notification', (e) => {
    const n = JSON.parse((e as MessageEvent).data) as Notification
    if (n.kind === 'new_mail') {
      // Not persisted: title = sender, body = subject. The backend only sends
      // it when the "new mail" notification kind is enabled.
      const title = t('notif.newMail', { from: n.title })
      if (!browserNotify(title, n.body, 'lightmail-mail-' + Date.now())) toast(title + (n.body ? ' — ' + n.body : ''), 'info')
      return
    }
    setState((s) => ({ notifications: [n, ...s.notifications.filter((x) => x.id !== n.id)] }))
    toast(n.title + (n.body ? ' — ' + n.body : ''), 'error')
    browserNotify(n.title, n.body, 'lightmail-' + n.id)
    refreshAccounts()
  })
  source.addEventListener('outbox', (e) => {
    const it = JSON.parse((e as MessageEvent).data) as OutboxItem
    setState((s) => {
      const others = s.outbox.filter((x) => x.id !== it.id)
      return { outbox: [it, ...others].sort((a, b) => b.createdAt - a.createdAt) }
    })
    if (it.status === 'sent') toast(t('compose.sent'), 'success', { id: 1_000_000 + it.id })
    if (it.status === 'failed') toast(t('compose.failed', { err: it.lastError ?? '' }), 'error', { id: 1_000_000 + it.id })
    if (it.status === 'ambiguous') toast(t('compose.ambiguous'), 'error', { id: 1_000_000 + it.id, ttl: 15000 })
  })
  source.onerror = () => {
    // EventSource reconnects automatically; resync state when it does.
  }
  source.onopen = () => {
    refreshCounters()
    refreshFolders()
    refreshAccounts()
    void loadOutbox().catch(() => {})
  }
}

export function disconnectEvents() {
  source?.close()
  source = null
}
