import { useEffect, useRef, useState, type FormEvent } from 'react'
import { t } from '../i18n'
import { createLabel, deleteLabel, LABEL_COLORS, labelsOf, nextLabelColor, updateLabel, hasLabel } from '../labels'
import { href } from '../router'
import { useStore } from '../store'
import type { Label, Message } from '../types'
import { Icon } from './Icons'

/** Coloured pills of the labels a message carries. */
export function LabelChips({ message, max }: { message: Pick<Message, 'keywords'>; max?: number }) {
  const labels = useStore((s) => s.labels)
  const list = labelsOf(message, labels)
  if (!list.length) return null
  const shown = max ? list.slice(0, max) : list
  return (
    <span className="label-chips">
      {shown.map((l) => (
        <span key={l.id} className="label-chip" style={{ '--label': l.color } as React.CSSProperties} title={l.name}>
          {l.name}
        </span>
      ))}
      {shown.length < list.length && (
        <span className="label-chip more" title={list.slice(shown.length).map((l) => l.name).join(', ')}>
          +{list.length - shown.length}
        </span>
      )}
    </span>
  )
}

/**
 * Menu to put labels on messages or take them off. A label is ticked when
 * every message has it; clicking it puts it on all of them, or takes it off
 * when all have it. A new label can be created and put on at once.
 */
export function LabelMenu({ messages, onApply, onClose, alignRight }: { messages: Pick<Message, 'keywords'>[]; onApply: (l: Label, add: boolean) => void; onClose: () => void; alignRight?: boolean }) {
  const labels = useStore((s) => s.labels)
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) onClose()
    }
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKey)
    }
  }, [onClose])

  const query = name.trim().toLowerCase()
  const shown = query ? labels.filter((l) => l.name.toLowerCase().includes(query)) : labels
  const exact = labels.find((l) => l.name.toLowerCase() === query)

  const create = async (e: FormEvent) => {
    e.preventDefault()
    if (exact) {
      onApply(exact, !messages.every((m) => hasLabel(m, exact)))
      return onClose()
    }
    if (!query || busy) return
    setBusy(true)
    const l = await createLabel(name.trim(), nextLabelColor(labels))
    setBusy(false)
    if (l) {
      onApply(l, true)
      onClose()
    }
  }

  return (
    <div ref={ref} className={'menu label-menu' + (alignRight ? ' align-right' : '')} role="menu">
      <form onSubmit={(e) => void create(e)} className="label-menu-search">
        <input autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder={t('label.findOrCreate')} aria-label={t('label.findOrCreate')} maxLength={40} />
      </form>
      <div className="label-menu-list">
        {shown.map((l) => {
          const all = messages.every((m) => hasLabel(m, l))
          const some = !all && messages.some((m) => hasLabel(m, l))
          return (
            <button key={l.id} role="menuitemcheckbox" aria-checked={all ? 'true' : some ? 'mixed' : 'false'} onClick={() => onApply(l, !all)}>
              <span className={'label-check' + (all ? ' on' : some ? ' some' : '')}>{all ? <Icon name="check" size={12} /> : some ? <Icon name="minimize" size={12} /> : null}</span>
              <span className="dot" style={{ background: l.color }} />
              <span className="grow ellipsis">{l.name}</span>
            </button>
          )
        })}
        {!labels.length && !query && <p className="muted small pad">{t('label.none')}</p>}
      </div>
      {query && !exact && (
        <button role="menuitem" disabled={busy} onClick={(e) => void create(e)}>
          <Icon name="plus" size={14} /> {t('label.createNamed', { name: name.trim() })}
        </button>
      )}
      <div className="menu-sep" />
      <a role="menuitem" href={href('settings/labels')} onClick={onClose}>
        <Icon name="settings" size={14} /> {t('label.manage')}
      </a>
    </div>
  )
}

function ColorPicker({ value, onChange }: { value: string; onChange: (c: string) => void }) {
  return (
    <div className="label-colors" role="radiogroup" aria-label={t('label.color')}>
      {LABEL_COLORS.map((c) => (
        <button key={c} type="button" role="radio" aria-checked={value === c} className={'swatch' + (value === c ? ' on' : '')} style={{ background: c }} title={c} aria-label={c} onClick={() => onChange(c)} />
      ))}
      <input type="color" value={value} onChange={(e) => onChange(e.target.value)} aria-label={t('label.customColor')} title={t('label.customColor')} />
    </div>
  )
}

function ProtectedCheck({ value, onChange }: { value: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="check small" title={t('label.protectedHint')}>
      <input type="checkbox" checked={value} onChange={(e) => onChange(e.target.checked)} /> {t('label.protect')}
    </label>
  )
}

function LabelRow({ label }: { label: Label }) {
  const [editing, setEditing] = useState(false)
  const [name, setName] = useState(label.name)
  const [color, setColor] = useState(label.color)
  const [isProtected, setProtected] = useState(label.protected)
  useEffect(() => {
    setName(label.name)
    setColor(label.color)
    setProtected(label.protected)
  }, [label])
  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (await updateLabel(label, { name: name.trim(), color, protected: isProtected })) setEditing(false)
  }
  if (!editing) {
    return (
      <li className="label-row">
        <span className="dot" style={{ background: label.color }} />
        <a className="grow ellipsis" href={href('label/' + label.id)}>
          {label.name}
        </a>
        {label.protected && (
          <span className="label-protected" title={t('label.protectedHint')} aria-label={t('label.protected')}>
            <Icon name="shield" size={14} />
          </span>
        )}
        <button className="icon-btn small" onClick={() => setEditing(true)} title={t('label.edit')} aria-label={t('label.edit')}>
          <Icon name="edit" size={15} />
        </button>
        <button className="icon-btn small" onClick={() => void deleteLabel(label)} title={t('label.delete')} aria-label={t('label.delete')}>
          <Icon name="trash" size={15} />
        </button>
      </li>
    )
  }
  return (
    <li className="label-row editing">
      <form className="label-form" onSubmit={(e) => void save(e)}>
        <input autoFocus value={name} onChange={(e) => setName(e.target.value)} maxLength={40} required aria-label={t('label.name')} />
        <ColorPicker value={color} onChange={setColor} />
        <ProtectedCheck value={isProtected} onChange={setProtected} />
        <div className="row end gap">
          <button type="button" className="btn" onClick={() => setEditing(false)}>
            {t('act.cancel')}
          </button>
          <button className="btn primary" disabled={!name.trim()}>
            {t('act.save')}
          </button>
        </div>
      </form>
    </li>
  )
}

/** Settings tab: create, rename, recolour and delete labels. */
export function LabelSettings() {
  const labels = useStore((s) => s.labels)
  const [name, setName] = useState('')
  const [color, setColor] = useState(() => nextLabelColor(labels))
  const [isProtected, setProtected] = useState(false)
  const add = async (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    const l = await createLabel(name.trim(), color, isProtected)
    if (l) {
      setName('')
      setProtected(false)
      setColor(nextLabelColor([...labels, l]))
    }
  }
  return (
    <div className="card form">
      <p className="muted small">{t('label.hint')}</p>
      <form className="label-form" onSubmit={(e) => void add(e)}>
        <div className="row gap">
          <input className="grow" value={name} onChange={(e) => setName(e.target.value)} placeholder={t('label.name')} aria-label={t('label.name')} maxLength={40} />
          <button className="btn primary" disabled={!name.trim()}>
            <Icon name="plus" size={15} /> {t('label.new')}
          </button>
        </div>
        <ColorPicker value={color} onChange={setColor} />
        <ProtectedCheck value={isProtected} onChange={setProtected} />
      </form>
      {labels.length ? (
        <ul className="label-list">
          {labels.map((l) => (
            <LabelRow key={l.id} label={l} />
          ))}
        </ul>
      ) : (
        <p className="muted">{t('label.none')}</p>
      )}
    </div>
  )
}
