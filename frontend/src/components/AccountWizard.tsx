import { useEffect, useState, type FormEvent } from 'react'
import { ApiError, api } from '../api'
import { hasKey, t } from '../i18n'
import { navigate } from '../router'
import { getState, loadAccounts, loadFolders, saveSettings, toast, useStore } from '../store'
import type { Account, Discovery, Endpoint, Provider, ServerPreset } from '../types'
import { hasServerPreset, serverPresets } from '../util'
import { confirmDialog } from './Dialogs'
import { Icon } from './Icons'

interface TestResult {
  imapOk: boolean
  imapError?: string
  smtpOk: boolean
  smtpError?: string
}

/** sessionStorage key of the name chosen for an account added through OAuth2. */
export const pendingAccountNameKey = 'lightmail.pendingAccountName'

export async function startOAuth(provider: string, accountId?: number, loginHint?: string) {
  try {
    const r = await api.post<{ authUrl: string }>(`/oauth/${provider}/start`, { accountId: accountId ?? 0, loginHint: loginHint ?? '' })
    // Top-level navigation to the provider's official sign-in page.
    window.location.assign(r.authUrl)
  } catch (e) {
    toast(e instanceof ApiError ? e.message : t('err.network'), 'error')
  }
}

export function EndpointFields({ label, value, onChange, hostLocked }: { label: string; value: Endpoint; onChange: (e: Endpoint) => void; hostLocked?: boolean }) {
  return (
    <fieldset className="endpoint">
      <legend>{label}</legend>
      <div className="grid3">
        <label>
          {t('wiz.host')}
          <input value={value.host} onChange={(e) => onChange({ ...value, host: e.target.value.trim() })} required maxLength={253} autoCapitalize="off" spellCheck={false} readOnly={hostLocked} />
        </label>
        <label>
          {t('wiz.port')}
          <input type="number" min={1} max={65535} value={value.port} onChange={(e) => onChange({ ...value, port: Number(e.target.value) })} required />
        </label>
        <label>
          {t('wiz.security')}
          <select value={value.security} onChange={(e) => onChange({ ...value, security: e.target.value as Endpoint['security'] })}>
            <option value="tls">{t('wiz.tls')}</option>
            <option value="starttls">{t('wiz.starttls')}</option>
          </select>
        </label>
      </div>
    </fieldset>
  )
}

const featured = ['google', 'microsoft', 'yahoo', 'icloud', 'fastmail', 'zoho', 'proton', 'orange', 'free', 'laposte', 'custom']

export function AccountWizard() {
  const [providers, setProviders] = useState<Provider[]>([])
  const [provider, setProvider] = useState<Provider | null>(null)
  const [forcePassword, setForcePassword] = useState(false)
  const [preset, setPreset] = useState<ServerPreset | null>(null)
  const [email, setEmail] = useState('')
  const [oauthName, setOAuthName] = useState('')
  const [discovery, setDiscovery] = useState<Discovery | null>(null)
  const [discovering, setDiscovering] = useState(false)
  const [discoverError, setDiscoverError] = useState('')
  const presets = serverPresets(useStore((s) => s.settings.serverPresets))

  const choose = (p: Provider, ps: ServerPreset | null = null) => {
    setDiscovery(null)
    setPreset(ps)
    setProvider(p)
    setForcePassword(false)
  }

  // Thunderbird-style: the address comes first and the server looks up
  // the settings (provider list, autoconfig, ISPDB, MX, SRV, probing).
  const discover = async (e: FormEvent) => {
    e.preventDefault()
    setDiscovering(true)
    setDiscoverError('')
    try {
      const r = await api.get<Discovery>('/providers/discover?email=' + encodeURIComponent(email.trim()))
      setPreset(null)
      setDiscovery(r)
      setProvider(r.provider)
      setForcePassword(false)
    } catch (err) {
      setDiscoverError(err instanceof ApiError ? err.message : t('err.network'))
    } finally {
      setDiscovering(false)
    }
  }

  const back = () => {
    setProvider(null)
    setDiscovery(null)
  }

  useEffect(() => {
    api.get<{ items: Provider[] }>('/providers').then((r) => setProviders(r.items)).catch(() => {})
  }, [])

  const removePreset = async (p: ServerPreset) => {
    if (!(await confirmDialog(t('wiz.presetDeleteConfirm', { name: p.name }), { danger: true, confirmLabel: t('act.delete') }))) return
    try {
      await saveSettings({ serverPresets: JSON.stringify(serverPresets(getState().settings.serverPresets).filter((x) => x.id !== p.id)) })
    } catch (e) {
      toast(e instanceof ApiError ? e.message : t('err.network'), 'error')
    }
  }

  if (!provider) {
    const list = featured.map((id) => providers.find((p) => p.id === id)).filter(Boolean) as Provider[]
    const custom = providers.find((p) => p.id === 'custom')
    return (
      <div className="page">
        <h1>{t('wiz.title')}</h1>
        <form className="card form discover-form" onSubmit={discover}>
          <p className="muted small">{t('wiz.discoverHint')}</p>
          <label>
            {t('wiz.email')}
            <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoFocus autoComplete="off" maxLength={320} disabled={discovering} />
          </label>
          {discoverError && <p className="notice error small">{discoverError}</p>}
          <div className="row gap">
            <button className="btn primary" disabled={discovering || !email.includes('@')}>
              {discovering ? t('wiz.discovering') : t('wiz.continue')}
            </button>
          </div>
        </form>
        {custom && presets.length > 0 && (
          <>
            <p className="muted">{t('wiz.presets')}</p>
            <div className="provider-grid preset-grid">
              {presets.map((p) => (
                <div key={p.id} className="preset">
                  <button className="provider-tile" title={`${p.imap.host} · ${p.smtp.host}`} onClick={() => choose(custom, p)}>
                    <span className="provider-logo p-custom" aria-hidden="true">@</span>
                    <span className="nav-label">{p.name}</span>
                  </button>
                  <button className="icon-btn small preset-delete" aria-label={t('wiz.presetDelete', { name: p.name })} title={t('wiz.presetDelete', { name: p.name })} onClick={() => void removePreset(p)}>
                    <Icon name="x" size={14} />
                  </button>
                </div>
              ))}
            </div>
          </>
        )}
        <p className="muted">{t('wiz.choose')}</p>
        <div className="provider-grid">
          {list.map((p) => (
            <button key={p.id} className="provider-tile" onClick={() => choose(p)}>
              <span className={'provider-logo p-' + p.id} aria-hidden="true">{p.id === 'custom' ? '@' : p.name[0]}</span>
              <span className="provider-label">
                <span>{p.id === 'custom' ? t('wiz.other') : p.name}</span>
                {p.authMethods.includes('oauth2') && <span className="tag">OAuth2</span>}
              </span>
            </button>
          ))}
        </div>
      </div>
    )
  }

  const oauth = provider.authMethods.includes('oauth2')
  const passwordAllowed = provider.authMethods.includes('password')
  return (
    <div className="page narrow">
      <button className="link" onClick={back}>
        <Icon name="back" size={14} /> {discovery ? t('wiz.changeEmail') : t('wiz.back')}
      </button>
      <h1>{preset ? preset.name : provider.id === 'custom' ? (discovery ? email.trim() : t('wiz.other')) : provider.name}</h1>
      {discovery && <DiscoveryNotice d={discovery} email={email} />}
      {oauth && !forcePassword && (
        <div className="card">
          {provider.oauthConfigured ? (
            <>
              <p>{t('wiz.oauthHint', { name: provider.name })}</p>
              <div className="form oauth-name">
                <label>
                  {t('wiz.accountName')}
                  <input value={oauthName} onChange={(e) => setOAuthName(e.target.value)} placeholder={(discovery && email.trim()) || t('wiz.accountNameHint')} maxLength={200} />
                </label>
              </div>
              <button
                className="btn primary"
                onClick={() => {
                  // Applied to the new account when the provider redirects back (see App).
                  if (oauthName.trim()) sessionStorage.setItem(pendingAccountNameKey, oauthName.trim())
                  else sessionStorage.removeItem(pendingAccountNameKey)
                  void startOAuth(provider.id, undefined, discovery ? email.trim() : undefined)
                }}
              >
                {t('wiz.oauthButton', { name: provider.name })}
              </button>
            </>
          ) : (
            <p className="notice warn">{t('wiz.oauthNotConfigured', { name: provider.name })}</p>
          )}
          {passwordAllowed ? (
            <p>
              <button className="link" onClick={() => setForcePassword(true)}>
                {t('wiz.usePassword')}
              </button>
            </p>
          ) : (
            <p className="muted small">{t('wiz.oauthOnly')}</p>
          )}
        </div>
      )}
      {(!oauth || forcePassword) && passwordAllowed && (
        <PasswordForm provider={provider} preset={preset} discovery={discovery} initialEmail={discovery ? email.trim() : ''} />
      )}
    </div>
  )
}

function DiscoveryNotice({ d, email }: { d: Discovery; email: string }) {
  if (!d.found) return <p className="notice warn small">{t('wiz.notFound', { domain: email.split('@').pop() ?? '' })}</p>
  const sec = (e: Endpoint) => `${e.host}:${e.port} · ${e.security === 'tls' ? t('wiz.tls') : t('wiz.starttls')}`
  const source = d.source && hasKey('wiz.src.' + d.source) ? t(('wiz.src.' + d.source) as never) : ''
  return (
    <div className="notice info small discovery">
      <p>
        <Icon name="check" size={15} /> {t('wiz.found', { source })}
      </p>
      <p>
        {t('wiz.imap')} : {sec(d.imap)}
        <br />
        {t('wiz.smtp')} : {sec(d.smtp)}
      </p>
      {d.incomplete && <p>{t('wiz.incomplete')}</p>}
    </div>
  )
}

function PasswordForm({ provider, preset, discovery, initialEmail }: { provider: Provider; preset: ServerPreset | null; discovery: Discovery | null; initialEmail: string }) {
  const [email, setEmail] = useState(initialEmail)
  const [password, setPassword] = useState('')
  const [senderName, setSenderName] = useState('')
  const [accountName, setAccountName] = useState('')
  const [username, setUsername] = useState(discovery && discovery.username !== initialEmail ? discovery.username : '')
  const [imap, setImap] = useState<Endpoint>(discovery?.imap ?? preset?.imap ?? provider.imap)
  const [smtp, setSmtp] = useState<Endpoint>(discovery?.smtp ?? preset?.smtp ?? provider.smtp)
  const [ca, setCa] = useState(preset?.tlsCaPem ?? '')
  const [advanced, setAdvanced] = useState(
    discovery ? !discovery.found || discovery.incomplete || provider.id === 'proton' : !preset && (provider.id === 'custom' || provider.id === 'proton'),
  )
  const [savePreset, setSavePreset] = useState(false)
  const [presetName, setPresetName] = useState('')
  const presets = serverPresets(useStore((s) => s.settings.serverPresets))
  const canSavePreset = provider.id === 'custom' && presets.length < 20 && !hasServerPreset(presets, imap, smtp)
  const [result, setResult] = useState<TestResult | null>(null)
  const [busy, setBusy] = useState<'' | 'test' | 'add'>('')
  const [error, setError] = useState('')
  const [allowSmtpError, setAllowSmtpError] = useState(false)

  // Suggest imap./smtp.<domain> for custom servers until the user edits them.
  const [hostsEdited, setHostsEdited] = useState(!!preset || !!discovery?.found)
  useEffect(() => {
    if (provider.id !== 'custom' || hostsEdited) return
    const domain = email.split('@')[1]
    if (!domain || !domain.includes('.')) return
    setImap((v) => ({ ...v, host: 'imap.' + domain }))
    setSmtp((v) => ({ ...v, host: 'smtp.' + domain }))
  }, [email, provider.id, hostsEdited])

  const body = () => ({
    provider: provider.id, email: email.trim(), username: (username || email).trim(), password, senderName,
    displayName: accountName.trim() || email.trim(), imap, smtp, tlsCaPem: ca, allowSmtpError,
  })

  const test = async () => {
    setBusy('test')
    setError('')
    try {
      setResult(await api.post<TestResult>('/accounts/test', body()))
    } catch (e) {
      setError(e instanceof ApiError ? e.message : t('err.network'))
    } finally {
      setBusy('')
    }
  }

  const add = async (e: FormEvent) => {
    e.preventDefault()
    setBusy('add')
    setError('')
    try {
      const a = await api.post<Account>('/accounts', body())
      setPassword('')
      toast(t('wiz.added'), 'success')
      // Only saved once the servers are known to work; the account exists even if this fails.
      if (savePreset && canSavePreset) {
        const next: ServerPreset = { id: 's' + Date.now().toString(36), name: presetName.trim() || imap.host, imap, smtp, tlsCaPem: ca.trim() }
        await saveSettings({ serverPresets: JSON.stringify([...presets, next]) }).catch(() => toast(t('wiz.presetSaveFailed'), 'error'))
      }
      await Promise.allSettled([loadAccounts(), loadFolders()])
      navigate('settings/accounts?id=' + a.id)
    } catch (err) {
      if (err instanceof ApiError && err.status === 422) {
        setResult((err.data as { test: TestResult }).test)
      } else setError(err instanceof ApiError ? err.message : t('err.network'))
    } finally {
      setBusy('')
    }
  }

  const hint = provider.passwordHint && hasKey('hint.' + provider.passwordHint) ? t(('hint.' + provider.passwordHint) as never) : ''
  return (
    <form className="card form" onSubmit={add}>
      {hint && <p className="notice info small">{hint}</p>}
      <label>
        {t('wiz.email')}
        <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="off" maxLength={320} />
      </label>
      <label>
        {provider.passwordHint ? t('wiz.appPassword') : t('wiz.password')}
        <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} required autoFocus={!!initialEmail} autoComplete="new-password" maxLength={1024} />
      </label>
      <label>
        {t('wiz.displayName')}
        <input value={senderName} onChange={(e) => setSenderName(e.target.value)} maxLength={200} />
      </label>
      <label>
        {t('wiz.accountName')}
        <input value={accountName} onChange={(e) => setAccountName(e.target.value)} placeholder={email.trim() || t('wiz.accountNameHint')} maxLength={200} />
      </label>
      <button type="button" className="link small" onClick={() => setAdvanced((v) => !v)} aria-expanded={advanced}>
        {t('wiz.advanced')}
      </button>
      {advanced && (
        <>
          <label>
            {t('wiz.username')}
            <input value={username} placeholder={email} onChange={(e) => setUsername(e.target.value)} maxLength={320} autoCapitalize="off" />
          </label>
          <EndpointFields label={t('wiz.imap')} value={imap} onChange={(v) => { setHostsEdited(true); setImap(v) }} />
          <EndpointFields label={t('wiz.smtp')} value={smtp} onChange={(v) => { setHostsEdited(true); setSmtp(v) }} />
          <label>
            {t('wiz.ca')}
            <textarea rows={3} value={ca} onChange={(e) => setCa(e.target.value)} placeholder="-----BEGIN CERTIFICATE-----" spellCheck={false} />
            <span className="muted small">{t('wiz.caHint')}</span>
          </label>
        </>
      )}
      {canSavePreset && (
        <>
          <label className="check small">
            <input type="checkbox" checked={savePreset} onChange={(e) => setSavePreset(e.target.checked)} /> {t('wiz.presetSave')}
          </label>
          {savePreset && (
            <label>
              {t('wiz.presetName')}
              <input value={presetName} placeholder={imap.host} onChange={(e) => setPresetName(e.target.value)} maxLength={60} />
            </label>
          )}
        </>
      )}
      {result && (
        <div className="test-result">
          <p className={result.imapOk ? 'ok' : 'error'}>
            <Icon name={result.imapOk ? 'check' : 'alert'} size={15} /> {result.imapOk ? t('wiz.imapOk') : t('wiz.imapErr', { err: result.imapError ?? '' })}
          </p>
          <p className={result.smtpOk ? 'ok' : 'error'}>
            <Icon name={result.smtpOk ? 'check' : 'alert'} size={15} /> {result.smtpOk ? t('wiz.smtpOk') : t('wiz.smtpErr', { err: result.smtpError ?? '' })}
          </p>
          {result.imapOk && !result.smtpOk && (
            <label className="check small">
              <input type="checkbox" checked={allowSmtpError} onChange={(e) => setAllowSmtpError(e.target.checked)} /> {t('wiz.allowSmtpError')}
            </label>
          )}
        </div>
      )}
      {error && <p className="notice error small">{error}</p>}
      <div className="row gap">
        <button type="button" className="btn" onClick={() => void test()} disabled={!!busy || !email || !password}>
          {busy === 'test' ? t('wiz.testing') : t('wiz.test')}
        </button>
        <button className="btn primary" disabled={!!busy}>
          {busy === 'add' ? t('wiz.testing') : t('wiz.add')}
        </button>
      </div>
    </form>
  )
}
