package auth

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"lightmail/internal/crypto"
	"lightmail/internal/store"
)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrLocked             = errors.New("too many failed attempts, try again later")
	ErrNoSession          = errors.New("no valid session")
)

const CookieName = "lm_session"

type Manager struct {
	db          *store.DB
	idleTTL     time.Duration
	absoluteTTL time.Duration
	ipLimiter   *Limiter
	userLimiter *Limiter
	// deviceLimiter replaces the two above for trusted devices.
	deviceLimiter *Limiter
	// reconfirmLimiter limits password and code re-confirmations of
	// signed-in users (see checkPassword), apart from the login lockouts.
	reconfirmLimiter *Limiter
	now              func() time.Time
	// Keyring encrypts the TOTP secrets; two-factor authentication is
	// unavailable without it.
	Keyring *crypto.Keyring
}

func NewManager(db *store.DB, idleTTL, absoluteTTL time.Duration) *Manager {
	return &Manager{
		db:          db,
		idleTTL:     idleTTL,
		absoluteTTL: absoluteTTL,
		// IP: 10 free failures then 1 min doubling up to 1 h.
		ipLimiter: NewLimiter(10, time.Minute, time.Hour, time.Hour),
		// Username: 5 free failures then 30 s doubling up to 15 min.
		userLimiter: NewLimiter(5, 30*time.Second, 15*time.Minute, time.Hour),
		// Trusted device, and re-confirmations: same rule as the username.
		deviceLimiter:    NewLimiter(5, 30*time.Second, 15*time.Minute, time.Hour),
		reconfirmLimiter: NewLimiter(5, 30*time.Second, 15*time.Minute, time.Hour),
		now:              time.Now,
	}
}

// LockoutError carries the remaining lock duration.
type LockoutError struct{ RetryAfter time.Duration }

func (e *LockoutError) Error() string { return ErrLocked.Error() }
func (e *LockoutError) Unwrap() error { return ErrLocked }

// Login verifies credentials and creates a session. It returns the bearer
// token to store in the cookie (only its hash is persisted).
func (m *Manager) Login(ctx context.Context, username, password, ip, ua string) (*store.Session, string, *store.User, error) {
	return m.LoginWithCode(ctx, username, password, "", ip, ua)
}

// LoginWithCode is Login with the second factor of users who enabled it
// (a TOTP or recovery code). Without a code such users get ErrTOTPRequired,
// only after a correct password.
func (m *Manager) LoginWithCode(ctx context.Context, username, password, code, ip, ua string) (*store.Session, string, *store.User, error) {
	res, err := m.Authenticate(ctx, LoginAttempt{Username: username, Password: password, Code: code, IP: ip, UserAgent: ua})
	if err != nil {
		return nil, "", nil, err
	}
	return res.Session, res.Token, res.User, nil
}

// LoginAttempt is a sign-in request.
type LoginAttempt struct {
	Username, Password string
	Code               string // second factor, when enabled
	Device             string // device token from the browser, if any
	IP, UserAgent      string
}

// LoginResult is a successful sign-in.
type LoginResult struct {
	Session *store.Session
	Token   string // session token for the cookie
	User    *store.User
	Device  string // renewed device token for the cookie ("" if unavailable)
}

type limit struct {
	l   *Limiter
	key string
}

// Authenticate verifies a sign-in request and creates a session. A valid
// device token of the same user replaces the per-IP and per-username
// lockouts with the lockout of that device (see device.go).
func (m *Manager) Authenticate(ctx context.Context, a LoginAttempt) (*LoginResult, error) {
	username := strings.TrimSpace(a.Username)
	u, err := m.db.UserByName(ctx, username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	var limits []limit
	if devUser, devID, ok := m.parseDevice(a.Device); ok && u != nil && devUser == u.ID {
		limits = []limit{{m.deviceLimiter, "d:" + devID}}
	} else {
		limits = []limit{{m.ipLimiter, "ip:" + a.IP}, {m.userLimiter, limiterKey(username)}}
	}
	for _, x := range limits {
		if ok, d := x.l.Allow(x.key); !ok {
			return nil, &LockoutError{d}
		}
	}
	fail := func(err error) (*LoginResult, error) {
		for _, x := range limits {
			x.l.Fail(x.key)
		}
		return nil, err
	}
	hash := dummyHash()
	if u != nil {
		hash = u.PasswordHash
	}
	if !VerifyPassword(hash, a.Password) || u == nil {
		return fail(ErrInvalidCredentials)
	}
	if u.TOTPEnabled {
		if strings.TrimSpace(a.Code) == "" {
			return nil, ErrTOTPRequired
		}
		ok, err := m.verifySecondFactor(ctx, u.ID, a.Code)
		if err != nil {
			return nil, err
		}
		if !ok {
			return fail(ErrInvalidTOTP)
		}
	}
	for _, x := range limits {
		x.l.Succeed(x.key)
	}
	s, tok, err := m.create(ctx, u.ID, a.IP, a.UserAgent)
	if err != nil {
		return nil, err
	}
	return &LoginResult{Session: s, Token: tok, User: u, Device: m.issueDevice(u.ID)}, nil
}

func (m *Manager) create(ctx context.Context, userID int64, ip, ua string) (*store.Session, string, error) {
	tok := crypto.RandomToken(32)
	t := m.now().Unix()
	if len(ua) > 300 {
		ua = ua[:300]
	}
	s := &store.Session{
		ID:         crypto.HashToken(tok),
		UserID:     userID,
		CSRFToken:  crypto.RandomToken(32),
		CreatedAt:  t,
		LastSeenAt: t,
		ExpiresAt:  t + int64(m.absoluteTTL.Seconds()),
		UserAgent:  ua,
		IP:         ip,
	}
	if err := m.db.CreateSession(ctx, s); err != nil {
		return nil, "", err
	}
	return s, tok, nil
}

// Validate returns the session and user for a cookie token, enforcing idle
// and absolute expiry, and slides the idle window.
func (m *Manager) Validate(ctx context.Context, token string) (*store.Session, *store.User, error) {
	if token == "" || len(token) > 200 {
		return nil, nil, ErrNoSession
	}
	s, err := m.db.SessionByID(ctx, crypto.HashToken(token))
	if err != nil {
		return nil, nil, ErrNoSession
	}
	t := m.now().Unix()
	if t >= s.ExpiresAt || t-s.LastSeenAt > int64(m.idleTTL.Seconds()) {
		_ = m.db.DeleteSession(ctx, s.ID)
		return nil, nil, ErrNoSession
	}
	u, err := m.db.UserByID(ctx, s.UserID)
	if err != nil {
		return nil, nil, ErrNoSession
	}
	// Limit write amplification: refresh last_seen at most once a minute.
	if t-s.LastSeenAt > 60 {
		_ = m.db.TouchSession(ctx, s.ID, t)
		s.LastSeenAt = t
	}
	return s, u, nil
}

// SessionActive reports whether a session still exists and has not expired,
// without sliding its idle window: long-lived connections (event stream)
// re-check it, so a revoked session stops receiving data.
func (m *Manager) SessionActive(ctx context.Context, sessionID string) bool {
	s, err := m.db.SessionByID(ctx, sessionID)
	if err != nil {
		return false
	}
	t := m.now().Unix()
	return t < s.ExpiresAt && t-s.LastSeenAt <= int64(m.idleTTL.Seconds())
}

func (m *Manager) Logout(ctx context.Context, sessionID string) error {
	return m.db.DeleteSession(ctx, sessionID)
}

// LogoutOthers revokes every session of the user except the current one.
func (m *Manager) LogoutOthers(ctx context.Context, userID int64, keep string) error {
	return m.db.DeleteUserSessions(ctx, userID, keep)
}

// limiterKey is the per-username key of the login lockout.
func limiterKey(username string) string { return "u:" + strings.ToLower(username) }

// reconfirmKey is the key of the re-confirmation limiter of a signed-in
// user. It is distinct from the login lockout, which anyone can trigger:
// failed logins do not keep the owner from managing their account.
func reconfirmKey(u *store.User) string { return "r:" + strconv.FormatInt(u.ID, 10) }

// checkPassword verifies the password of a signed-in user (re-confirmation
// before a sensitive change) under a brute-force limiter: a stolen session
// cannot be used to guess the password. A success does not clear the
// counter, so a known password cannot reset the attempts at the second
// factor checked next (checkSecondFactor shares the counter).
func (m *Manager) checkPassword(u *store.User, password string) error {
	key := reconfirmKey(u)
	if ok, d := m.reconfirmLimiter.Allow(key); !ok {
		return &LockoutError{d}
	}
	if len(password) > 1024 || !VerifyPassword(u.PasswordHash, password) {
		m.reconfirmLimiter.Fail(key)
		return ErrInvalidCredentials
	}
	return nil
}

// ConfirmPassword re-checks the password of a signed-in user before a
// sensitive action (user administration). It shares the re-confirmation
// counter of ChangePassword: a stolen session cannot use it to guess the
// password, and it is independent of the login lockouts.
func (m *Manager) ConfirmPassword(u *store.User, password string) error {
	return m.checkPassword(u, password)
}

// ChangePassword verifies the current password, stores the new hash and
// revokes other sessions.
func (m *Manager) ChangePassword(ctx context.Context, u *store.User, current, next, keepSession string) error {
	if err := m.checkPassword(u, current); err != nil {
		return err
	}
	h, err := HashPassword(next)
	if err != nil {
		return err
	}
	if err := m.db.SetUserPassword(ctx, u.ID, h); err != nil {
		return err
	}
	return m.db.DeleteUserSessions(ctx, u.ID, keepSession)
}

// IdleCutoff is used by periodic purges.
func (m *Manager) IdleCutoff() int64 { return m.now().Add(-m.idleTTL).Unix() }

func (m *Manager) GC() {
	m.ipLimiter.GC()
	m.userLimiter.GC()
	m.deviceLimiter.GC()
	m.reconfirmLimiter.GC()
}

// EnsureAdmin creates or resets the bootstrap admin account from the
// environment (LIGHTMAIL_ADMIN_USER / LIGHTMAIL_ADMIN_PASSWORD).
func EnsureAdmin(ctx context.Context, db *store.DB, username, password string) (created bool, err error) {
	if password == "" {
		return false, nil
	}
	n, err := db.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil // never override an existing installation
	}
	h, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	_, err = db.CreateUser(ctx, username, h, true)
	return err == nil, err
}
