// Labels: named, coloured tags. A message carries a label as an IMAP keyword
// (stored on the mail server); the name and colour live in LightMail.
import { ApiError, api } from './api'
import { confirmDialog } from './components/Dialogs'
import { t } from './i18n'
import { bumpLists, loadLabels, setState, toast } from './store'
import type { Label, Message } from './types'

/** Colours offered for labels. */
export const LABEL_COLORS = ['#2563eb', '#16a34a', '#d97706', '#dc2626', '#db2777', '#7c3aed', '#0891b2', '#4d7c0f', '#64748b', '#92400e', '#0f766e', '#be123c']

/** First colour not used yet, so that new labels are told apart. */
export function nextLabelColor(labels: Label[]): string {
  const used = new Set(labels.map((l) => l.color.toLowerCase()))
  return LABEL_COLORS.find((c) => !used.has(c)) ?? LABEL_COLORS[labels.length % LABEL_COLORS.length]
}

/** Whether the message carries the label (IMAP keywords are case-insensitive). */
export function hasLabel(m: Pick<Message, 'keywords'>, l: Label): boolean {
  const kw = l.keyword.toLowerCase()
  return !!m.keywords?.some((k) => k.toLowerCase() === kw)
}

/** Labels of a message, in the order of the user's list. */
export function labelsOf(m: Pick<Message, 'keywords'>, labels: Label[]): Label[] {
  return m.keywords?.length ? labels.filter((l) => hasLabel(m, l)) : []
}

/** The message with the label put on (add) or taken off. */
export function withLabel<T extends Pick<Message, 'keywords'>>(m: T, l: Label, add: boolean): T {
  const kw = l.keyword.toLowerCase()
  const rest = (m.keywords ?? []).filter((k) => k.toLowerCase() !== kw)
  return { ...m, keywords: add ? [...rest, l.keyword] : rest }
}

export function labelErrorText(e: unknown): string {
  if (e instanceof ApiError) {
    if (e.code === 'label_exists') return t('label.exists')
    if (e.code === 'label_limit') return t('label.limit')
    return e.message
  }
  return t('err.network')
}

/** Creates a label; returns it, or null after showing the error. */
export async function createLabel(name: string, color: string, isProtected = false): Promise<Label | null> {
  try {
    const l = await api.post<Label>('/labels', { name, color, protected: isProtected })
    setState((s) => ({ labels: [...s.labels, l].sort((a, b) => a.name.localeCompare(b.name)) }))
    return l
  } catch (e) {
    toast(labelErrorText(e), 'error')
    return null
  }
}

/** Renames, recolours or (un)protects a label; returns false after showing the error. */
export async function updateLabel(l: Label, patch: { name?: string; color?: string; protected?: boolean }): Promise<boolean> {
  try {
    const saved = await api.put<Label>(`/labels/${l.id}`, { name: patch.name ?? l.name, color: patch.color ?? l.color, protected: patch.protected ?? l.protected })
    setState((s) => ({ labels: s.labels.map((x) => (x.id === l.id ? saved : x)).sort((a, b) => a.name.localeCompare(b.name)) }))
    return true
  } catch (e) {
    toast(labelErrorText(e), 'error')
    return false
  }
}

/** Deletes a label after confirmation; the server takes it off every message. */
export async function deleteLabel(l: Label): Promise<boolean> {
  if (!(await confirmDialog(t('label.deleteConfirm', { name: l.name }), { danger: true, confirmLabel: t('act.delete') }))) return false
  try {
    const r = await api.del<{ failed: number }>(`/labels/${l.id}`)
    if (r?.failed) toast(t('label.deletePartial', { n: r.failed }), 'error')
    else toast(t('label.deleted', { name: l.name }))
    return true
  } catch (e) {
    toast(labelErrorText(e), 'error')
    return false
  } finally {
    void loadLabels().catch(() => {})
    bumpLists()
  }
}
