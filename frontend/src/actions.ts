// Message actions shared by the list and the reader.
import { ApiError, api } from './api'
import { confirmDialog } from './components/Dialogs'
import { t } from './i18n'
import { bumpLists, getState, loadCounters, loadFolders, toast } from './store'
import type { Message } from './types'

export type Action = 'read' | 'unread' | 'star' | 'unstar' | 'archive' | 'trash' | 'delete' | 'move' | 'spam' | 'notspam' | 'label' | 'unlabel'

/** Actions that change a flag or a label without moving the message. */
export const inPlaceActions: readonly Action[] = ['read', 'unread', 'star', 'unstar', 'label', 'unlabel']

/** Request body of an action: targetId is the destination folder of "move", the label of "label" and "unlabel". */
function actionBody(ids: number[], action: Action, targetId?: number) {
  return action === 'label' || action === 'unlabel' ? { ids, action, labelId: targetId } : { ids, action, folderId: targetId }
}

interface Result {
  ok: number[]
  failed?: Record<string, string>
  /** Known cause of the failures, e.g. "labels_unsupported" (Outlook). */
  code?: string
  /** Messages left alone because they carry a protected label (bulk deletions). */
  skipped?: number[]
}

/** Tells the user that messages with a protected label were kept. */
function toastSkipped(n: number | undefined) {
  if (n) toast(t('act.protectedSkipped', { n }))
}

/** Message shown when an action failed (all or part of the messages). */
function failureMessage(code: string | undefined, err: string): string {
  if (code === 'labels_unsupported') return t('label.unsupported')
  return t('act.failed', { err })
}

function toastError(e: unknown) {
  const err = e instanceof ApiError ? e.message : String(e)
  toast(failureMessage(e instanceof ApiError ? e.code : undefined, err), 'error')
}

/**
 * Resolves the effective action (trash → delete inside the Trash folder) and asks
 * for confirmation when needed. Returns null if the user cancelled.
 */
export async function confirmAction(msgs: Message[], action: Action): Promise<Action | null> {
  const folders = getState().folders
  const inTrash = msgs.every((m) => folders.find((f) => f.id === m.folderId)?.role === 'trash')
  if (action === 'trash' && inTrash) action = 'delete'
  if (action === 'delete') {
    if (!(await confirmDialog(t('act.confirmDelete', { n: msgs.length }), { danger: true, confirmLabel: t('act.deleteForever') }))) return null
  } else if (action === 'trash' && getState().settings.confirmDelete === 'true' && msgs.length > 1) {
    if (!(await confirmDialog(t('act.confirmTrash', { n: msgs.length }), { confirmLabel: t('act.trash') }))) return null
  }
  return action
}

/**
 * Runs an action on the server. Returns the ids that succeeded.
 * Pass `confirmed: true` when confirmAction() was already called by the caller.
 */
export async function runAction(msgs: Message[], action: Action, folderId?: number, opts?: { confirmed?: boolean }): Promise<number[]> {
  if (msgs.length === 0) return []
  if (!opts?.confirmed) {
    const resolved = await confirmAction(msgs, action)
    if (!resolved) return []
    action = resolved
  }
  try {
    const r = await api.post<Result>('/messages/actions', actionBody(msgs.map((m) => m.id), action, folderId))
    const failed = Object.values(r.failed ?? {})
    if (failed.length) toast(failureMessage(r.code, failed[0]), 'error')
    else toastSkipped(r.skipped?.length)
    void loadCounters().catch(() => {})
    void loadFolders().catch(() => {})
    if (!inPlaceActions.includes(action)) bumpLists()
    return r.ok
  } catch (e) {
    toastError(e)
    return []
  }
}

/** Fields changed locally for an optimistic update. */
export function optimisticPatch(action: Action): Partial<Message> | 'remove' | null {
  switch (action) {
    case 'read':
      return { seen: true }
    case 'unread':
      return { seen: false }
    case 'star':
      return { flagged: true }
    case 'unstar':
      return { flagged: false }
    case 'archive':
    case 'trash':
    case 'delete':
    case 'move':
    case 'spam':
    case 'notspam':
      return 'remove'
    case 'label':
    case 'unlabel':
      return null // depends on the label: see withLabel()
  }
}

/** Action on messages that are not part of the visible list (e.g. thread). Resolves to true when every message succeeded. */
export async function runActionIds(ids: number[], action: Action, folderId?: number): Promise<boolean> {
  try {
    const r = await api.post<Result>('/messages/actions', actionBody(ids, action, folderId))
    const failed = Object.values(r.failed ?? {})
    if (failed.length) toast(failureMessage(r.code, failed[0]), 'error')
    else toastSkipped(r.skipped?.length)
    bumpLists()
    void loadCounters().catch(() => {})
    return failed.length === 0
  } catch (e) {
    toastError(e)
    return false
  }
}

/**
 * Deletes every message of a folder or of a unified view (not only the loaded
 * page), after confirmation. In the trash the deletion is permanent.
 * Returns true when at least one message was deleted.
 */
export async function deleteAll(target: { folderId: number } | { role: string }, name: string): Promise<boolean> {
  const role = 'role' in target ? target.role : getState().folders.find((f) => f.id === target.folderId)?.role
  const permanent = role === 'trash'
  const message = t(permanent ? 'list.deleteAllForeverConfirm' : 'list.deleteAllConfirm', { name })
  if (!(await confirmDialog(message, { danger: true, confirmLabel: permanent ? t('act.deleteForever') : t('list.deleteAll') }))) return false
  try {
    const r = await api.post<{ deleted: number; failed: number; skipped?: number; error: string }>('/messages/delete-all', target)
    if (r.failed) toast(t('list.deleteAllPartial', { n: r.deleted, failed: r.failed, err: r.error }), 'error')
    else if (r.skipped) toast(t('list.deleteAllProtected', { n: r.deleted, kept: r.skipped }))
    else toast(t('list.deleteAllDone', { n: r.deleted }))
    return r.deleted > 0
  } catch (e) {
    toast(t('act.failed', { err: e instanceof ApiError ? e.message : String(e) }), 'error')
    return false
  } finally {
    bumpLists()
    void loadCounters().catch(() => {})
    void loadFolders().catch(() => {})
  }
}
