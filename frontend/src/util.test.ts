import { describe, expect, it } from 'vitest'
import type { Account, Endpoint, Folder } from './types'
import { accountLayout, blockedEditorStyle, escapeHTML, fromZonedInput, hasServerPreset, isEmail, isSubfolder, mentionsAttachment, moveAccount, orderedAccounts, parseAddresses, previewKind, schedulePresets, serverPresets, toZonedInput } from './util'

describe('server presets', () => {
  const imap: Endpoint = { host: 'imap.x.fr', port: 993, security: 'tls' }
  const smtp: Endpoint = { host: 'smtp.x.fr', port: 587, security: 'starttls' }

  it('ignores unreadable values', () => {
    for (const raw of [undefined, '', '{}', 'null', 'not json']) expect(serverPresets(raw)).toEqual([])
  })

  it('recognises the same servers', () => {
    const list = serverPresets(JSON.stringify([{ id: 's', name: 'X', imap, smtp }]))
    expect(hasServerPreset(list, { ...imap, host: 'IMAP.x.fr' }, smtp)).toBe(true)
    expect(hasServerPreset(list, imap, { ...smtp, port: 465 })).toBe(false)
  })
})

describe('account layout', () => {
  const accounts = [1, 2, 3, 4].map((id) => ({ id })) as Account[]
  const stored = JSON.stringify({ ungrouped: [3, 99], groups: [{ id: 'a', name: 'Pro', accounts: [2, 3] }, { id: 'b', name: 'Perso', accounts: [] }] })

  it('defaults to the server order', () => {
    for (const raw of [undefined, '{}', 'null', 'not json']) {
      expect(accountLayout(raw, accounts)).toEqual({ ungrouped: [1, 2, 3, 4], groups: [] })
    }
  })

  it('drops unknown and duplicate ids and keeps new accounts', () => {
    const l = accountLayout(stored, accounts)
    expect(l).toEqual({ ungrouped: [3, 1, 4], groups: [{ id: 'a', name: 'Pro', accounts: [2] }, { id: 'b', name: 'Perso', accounts: [] }] })
    expect(orderedAccounts(l, accounts).map((a) => a.id)).toEqual([3, 1, 4, 2])
  })

  it('keeps the collapsed state of categories', () => {
    const raw = JSON.stringify({ groups: [{ id: 'a', name: 'Pro', accounts: [2], collapsed: true }] })
    const l = accountLayout(raw, accounts)
    expect(l.groups[0].collapsed).toBe(true)
    expect(moveAccount(l, 1, 'a').groups[0].collapsed).toBe(true)
  })

  it('keeps the collapsed state of accounts', () => {
    const raw = JSON.stringify({ groups: [{ id: 'a', name: 'Pro', accounts: [2] }], collapsedAccounts: [2, 99] })
    const l = accountLayout(raw, accounts)
    expect(l.collapsedAccounts).toEqual([2])
    expect(moveAccount(l, 2, null).collapsedAccounts).toEqual([2])
  })

  it('keeps the collapsed state of folders', () => {
    const l = accountLayout(JSON.stringify({ collapsedFolders: [7, 'x', 9] }), accounts)
    expect(l.collapsedFolders).toEqual([7, 9])
    expect(moveAccount(l, 1, null).collapsedFolders).toEqual([7, 9])
  })

  it('moves accounts within and across categories', () => {
    const l = accountLayout(stored, accounts)
    expect(moveAccount(l, 4, null, 3).ungrouped).toEqual([4, 3, 1])
    expect(moveAccount(l, 3, null).ungrouped).toEqual([1, 4, 3])
    const moved = moveAccount(l, 1, 'a', 2)
    expect(moved.ungrouped).toEqual([3, 4])
    expect(moved.groups[0].accounts).toEqual([1, 2])
    expect(moveAccount(moved, 1, 'b').groups.map((g) => g.accounts)).toEqual([[2], [1]])
  })
})

describe('parseAddresses', () => {
  it('parses names, quotes and separators', () => {
    const r = parseAddresses('"Dupont, Jean" <jean@exemple.fr>; marie@exemple.fr, Bob <bob@x.io>\nnot-an-address')
    expect(r.valid).toEqual([
      { name: 'Dupont, Jean', addr: 'jean@exemple.fr' },
      { addr: 'marie@exemple.fr' },
      { name: 'Bob', addr: 'bob@x.io' },
    ])
    expect(r.invalid).toEqual(['not-an-address'])
  })

  it('rejects header injection attempts', () => {
    expect(parseAddresses('a@b.c\r\nBcc: evil@x.io').valid.map((a) => a.addr)).not.toContain('Bcc: evil@x.io')
    expect(isEmail('a@b.c>, evil@x.io')).toBe(false)
    expect(isEmail('user@domain')).toBe(false)
  })
})

describe('mentionsAttachment', () => {
  it('detects French and English mentions', () => {
    expect(mentionsAttachment('Vous trouverez la pièce jointe')).toBe(true)
    expect(mentionsAttachment('voir ci-joint le devis')).toBe(true)
    expect(mentionsAttachment('Please find attached')).toBe(true)
    expect(mentionsAttachment('Bonjour, à demain')).toBe(false)
  })
})

describe('escapeHTML', () => {
  it('escapes markup', () => {
    expect(escapeHTML(`<img src=x onerror="alert('x')">&`)).toBe('&lt;img src=x onerror=&quot;alert(&#39;x&#39;)&quot;&gt;&amp;')
  })
})

describe('attachment preview', () => {
  it('uses the declared type, then the extension', () => {
    expect(previewKind('image/png', 'a.png')).toBe('image')
    expect(previewKind('IMAGE/JPG', 'photo')).toBe('image')
    expect(previewKind('application/pdf; name=x.pdf', 'x.pdf')).toBe('pdf')
    expect(previewKind('application/octet-stream', 'Facture.PDF')).toBe('pdf')
    expect(previewKind('application/octet-stream', 'notes.txt')).toBe('text')
    expect(previewKind('text/csv', 'export.csv')).toBe('text')
    expect(previewKind('video/mp4', 'clip.mp4')).toBe('video')
  })

  it('shows active formats as source text and refuses unknown ones', () => {
    expect(previewKind('text/html', 'page.html')).toBe('text')
    expect(previewKind('image/svg+xml', 'logo.svg')).toBe('text')
    expect(previewKind('application/zip', 'photo.png')).toBeNull()
    expect(previewKind('application/octet-stream', 'setup.exe')).toBeNull()
  })
})

describe('zoned datetime inputs', () => {
  it('converts in the chosen time zone', () => {
    const t = Date.UTC(2026, 6, 14, 8, 30) / 1000 // 10:30 in Paris (summer time)
    expect(toZonedInput(t, 'Europe/Paris')).toBe('2026-07-14T10:30')
    expect(toZonedInput(t, 'UTC')).toBe('2026-07-14T08:30')
    expect(fromZonedInput('2026-07-14T10:30', 'Europe/Paris')).toBe(t)
    expect(fromZonedInput('2026-12-24T18:00', 'Europe/Paris')).toBe(Date.UTC(2026, 11, 24, 17, 0) / 1000)
  })

  it('round-trips and rejects invalid values', () => {
    for (const v of ['2026-03-29T01:00', '2026-10-25T04:15', '2027-01-01T00:00']) expect(toZonedInput(fromZonedInput(v, 'Europe/Paris')!, 'Europe/Paris')).toBe(v)
    expect(fromZonedInput('', 'UTC')).toBeNull()
    expect(fromZonedInput('demain', 'UTC')).toBeNull()
  })
})

describe('send later presets', () => {
  const at = (s: string) => fromZonedInput(s, 'Europe/Paris')!
  const presets = (now: string) => Object.fromEntries(schedulePresets(at(now), 'Europe/Paris').map((p) => [p.key, toZonedInput(p.at, 'Europe/Paris')]))

  it('offers tomorrow and next Monday', () => {
    // Saturday 21 November 2026
    expect(presets('2026-11-21T22:30')).toEqual({ tomorrowMorning: '2026-11-22T08:00', tomorrowAfternoon: '2026-11-22T13:00', monday: '2026-11-23T08:00' })
    // Monday: next Monday is a week later
    expect(presets('2026-11-23T09:00').monday).toBe('2026-11-30T08:00')
  })

  it('skips Monday when it is tomorrow, and crosses month ends', () => {
    expect(presets('2026-11-29T10:00')).toEqual({ tomorrowMorning: '2026-11-30T08:00', tomorrowAfternoon: '2026-11-30T13:00' })
    expect(presets('2026-12-31T10:00').tomorrowMorning).toBe('2027-01-01T08:00')
  })
})

describe('subfolders', () => {
  const folder = (name: string, extra: Partial<Folder> = {}): Folder =>
    ({ id: 0, accountId: 1, name, delimiter: '/', role: '', selectable: true, subscribed: true, syncEnabled: true, total: 0, backfillDone: true, lastSyncAt: 0, unread: 0, local: 0, ...extra }) as Folder

  it('finds folders below another one', () => {
    expect(isSubfolder(folder('Pro/Clients'), folder('Pro'))).toBe(true)
    expect(isSubfolder(folder('Pro/Clients/2026'), folder('Pro'))).toBe(true)
    expect(isSubfolder(folder('Projets'), folder('Pro'))).toBe(false)
    expect(isSubfolder(folder('Pro'), folder('Pro'))).toBe(false)
    expect(isSubfolder(folder('Pro/Clients', { accountId: 2 }), folder('Pro'))).toBe(false)
    expect(isSubfolder(folder('INBOX/Sent', { role: 'sent' }), folder('INBOX', { role: 'inbox' }))).toBe(false)
  })
})

describe('blockedEditorStyle', () => {
  it('drops properties that move content out of the editor', () => {
    for (const p of ['position', 'z-index', 'inset', 'inset-block', 'top', 'left', 'transform', 'translate', 'display', 'visibility', 'opacity', 'Position ']) {
      expect(blockedEditorStyle(p)).toBe(true)
    }
  })
  it('keeps formatting', () => {
    for (const p of ['color', 'background-color', 'font-size', 'text-align', 'margin-left', 'padding', 'border', 'width']) {
      expect(blockedEditorStyle(p)).toBe(false)
    }
  })
})
