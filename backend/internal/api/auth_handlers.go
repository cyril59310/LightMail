package api

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"

	"lightmail/internal/auth"
	"lightmail/internal/crypto"
)

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.Cfg.CookieSecure,
		// Lax (not Strict) so the cookie accompanies the top-level redirect
		// back from the OAuth provider; CSRF is covered by tokens + Origin.
		SameSite: http.SameSiteLaxMode,
	})
}

type meResponse struct {
	Authenticated bool            `json:"authenticated"`
	AppName       string          `json:"appName"`
	Version       string          `json:"version"`
	LogoVersion   int64           `json:"logoVersion,omitempty"`
	SetupRequired bool            `json:"setupRequired,omitempty"`
	User          any             `json:"user,omitempty"`
	CSRFToken     string          `json:"csrfToken,omitempty"`
	Limits        *limitsInfo     `json:"limits,omitempty"`
	OAuth         map[string]bool `json:"oauth,omitempty"`
}

type limitsInfo struct {
	MaxAttachmentBytes int64 `json:"maxAttachmentBytes"`
	MaxMessageBytes    int64 `json:"maxMessageBytes"`
	UndoSendSeconds    int   `json:"undoSendSeconds"`
	MaxAccounts        int   `json:"maxAccounts"`
	UploadQuotaBytes   int64 `json:"uploadQuotaBytes"` // 0: no limit
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	resp := meResponse{AppName: s.Cfg.AppName, Version: Version, LogoVersion: s.logoVersion(r.Context())}
	u, sess := userFrom(r), sessionFrom(r)
	if u == nil {
		if n, err := s.DB.CountUsers(r.Context()); err == nil && n == 0 {
			resp.SetupRequired = true
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	resp.Authenticated = true
	resp.User = map[string]any{"id": u.ID, "username": u.Username, "isAdmin": u.IsAdmin, "totpEnabled": u.TOTPEnabled}
	resp.CSRFToken = sess.CSRFToken
	resp.Limits = &limitsInfo{
		MaxAttachmentBytes: s.Cfg.MaxAttachmentBytes, MaxMessageBytes: s.Cfg.MaxUploadBytes,
		UndoSendSeconds: int(s.Cfg.UndoSendDelay.Seconds()), MaxAccounts: s.Cfg.MaxAccounts,
		UploadQuotaBytes: s.Cfg.MaxUserUploadBytes,
	}
	resp.OAuth = map[string]bool{"google": s.OAuth.Configured("google"), "microsoft": s.OAuth.Configured("microsoft")}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	if len(req.Code) > 32 {
		badRequest(w, "invalid code")
		return
	}
	if req.Username == "" || req.Password == "" || len(req.Username) > 200 || len(req.Password) > 1024 {
		writeError(w, http.StatusBadRequest, "invalid", "username and password are required")
		return
	}
	device := ""
	if c, err := r.Cookie(auth.DeviceCookieName); err == nil {
		device = c.Value
	}
	res, err := s.Auth.Authenticate(r.Context(), auth.LoginAttempt{
		Username: req.Username, Password: req.Password, Code: req.Code,
		Device: device, IP: s.clientIP(r), UserAgent: r.UserAgent(),
	})
	var le *auth.LockoutError
	switch {
	case errors.As(err, &le):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(le.RetryAfter.Seconds()))))
		s.Log.Warn("login locked out", "ip", s.clientIP(r))
		writeError(w, http.StatusTooManyRequests, "locked", "too many failed attempts, try again later")
		return
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.Log.Info("login failed", "ip", s.clientIP(r))
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	case errors.Is(err, auth.ErrTOTPRequired):
		writeError(w, http.StatusUnauthorized, "totp_required", err.Error())
		return
	case errors.Is(err, auth.ErrInvalidTOTP):
		s.Log.Info("login failed: bad second factor", "ip", s.clientIP(r))
		writeError(w, http.StatusUnauthorized, "invalid_totp", err.Error())
		return
	case err != nil:
		s.fail(w, r, err)
		return
	}
	// Session fixation: any previous session cookie is replaced.
	if old := sessionFrom(r); old != nil {
		_ = s.Auth.Logout(r.Context(), old.ID)
		s.Hub.DisconnectSession(userFrom(r).ID, old.ID)
	}
	sess, u := res.Session, res.User
	s.setSessionCookie(w, res.Token, int(time.Until(time.Unix(sess.ExpiresAt, 0)).Seconds()))
	if res.Device != "" {
		// Trusted device (see auth/device.go): only sent to the login.
		http.SetCookie(w, &http.Cookie{
			Name: auth.DeviceCookieName, Value: res.Device, Path: "/api/v1/auth/login",
			MaxAge: int(auth.DeviceTTL.Seconds()), HttpOnly: true, Secure: s.Cfg.CookieSecure,
			SameSite: http.SameSiteStrictMode,
		})
	}
	s.Log.Info("login", "user_id", u.ID, "ip", s.clientIP(r))
	writeJSON(w, http.StatusOK, map[string]any{"user": map[string]any{"id": u.ID, "username": u.Username}, "csrfToken": sess.CSRFToken})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if sess := sessionFrom(r); sess != nil {
		_ = s.Auth.Logout(r.Context(), sess.ID)
		s.Hub.DisconnectSession(userFrom(r).ID, sess.ID)
	}
	s.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) logoutAll(w http.ResponseWriter, r *http.Request) {
	u, sess := userFrom(r), sessionFrom(r)
	if err := s.Auth.LogoutOthers(r.Context(), u.ID, ""); err != nil {
		s.fail(w, r, err)
		return
	}
	_ = s.Auth.Logout(r.Context(), sess.ID)
	s.Hub.Disconnect(u.ID, "")
	s.setSessionCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !readJSON(w, r, &req, 8<<10) {
		return
	}
	err := s.Auth.ChangePassword(r.Context(), userFrom(r), req.Current, req.New, sessionFrom(r).ID)
	var le *auth.LockoutError
	switch {
	case errors.As(err, &le):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(le.RetryAfter.Seconds()))))
		s.Log.Warn("password check locked out", "user_id", userFrom(r).ID, "ip", s.clientIP(r))
		writeError(w, http.StatusTooManyRequests, "locked", "too many failed attempts, try again later")
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.Log.Info("password change: wrong current password", "user_id", userFrom(r).ID, "ip", s.clientIP(r))
		writeError(w, http.StatusForbidden, "invalid_credentials", "current password is incorrect")
	case errors.Is(err, auth.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
	case err != nil:
		s.fail(w, r, err)
	default:
		s.Hub.Disconnect(userFrom(r).ID, sessionFrom(r).ID) // other sessions were revoked
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	list, err := s.DB.ListSessions(r.Context(), userFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cur := sessionFrom(r).ID
	out := make([]map[string]any, 0, len(list))
	for _, x := range list {
		out = append(out, map[string]any{"id": publicSessionID(x.ID), "createdAt": x.CreatedAt, "lastSeenAt": x.LastSeenAt, "expiresAt": x.ExpiresAt, "userAgent": x.UserAgent, "ip": x.IP, "current": x.ID == cur})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// publicSessionID derives the identifier exposed to the client from the
// stored session ID, so the database key itself never leaves the server.
func publicSessionID(id string) string { return crypto.HashToken("session:" + id)[:32] }

// revokeSession signs out one of the user's other sessions. The current
// session is refused: /auth/logout covers it.
func (s *Server) revokeSession(w http.ResponseWriter, r *http.Request) {
	u, cur := userFrom(r), sessionFrom(r)
	want := r.PathValue("id")
	list, err := s.DB.ListSessions(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, x := range list {
		if publicSessionID(x.ID) != want {
			continue
		}
		if x.ID == cur.ID {
			writeError(w, http.StatusBadRequest, "current_session", "use logout to end the current session")
			return
		}
		if err := s.Auth.Logout(r.Context(), x.ID); err != nil {
			s.fail(w, r, err)
			return
		}
		s.Hub.DisconnectSession(u.ID, x.ID)
		s.Log.Info("session revoked", "user_id", u.ID, "ip", s.clientIP(r))
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "resource not found")
}

// ---- two-factor authentication (TOTP) ----

func (s *Server) totpFail(w http.ResponseWriter, r *http.Request, err error) {
	var le *auth.LockoutError
	switch {
	case errors.As(err, &le):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(le.RetryAfter.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "locked", "too many failed attempts, try again later")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusForbidden, "invalid_credentials", "password is incorrect")
	case errors.Is(err, auth.ErrInvalidTOTP):
		writeError(w, http.StatusForbidden, "invalid_totp", err.Error())
	case errors.Is(err, auth.ErrTOTPEnabled), errors.Is(err, auth.ErrTOTPNotEnabled), errors.Is(err, auth.ErrNoTOTPSetup):
		writeError(w, http.StatusConflict, "totp_state", err.Error())
	default:
		s.fail(w, r, err)
	}
}

func (s *Server) totpStatus(w http.ResponseWriter, r *http.Request) {
	enabled, left, err := s.Auth.TOTPStatus(r.Context(), userFrom(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "recoveryLeft": left})
}

func (s *Server) totpSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req, 4<<10) {
		return
	}
	secret, uri, err := s.Auth.TOTPSetup(r.Context(), userFrom(r), req.Password, s.Cfg.AppName)
	if err != nil {
		s.totpFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"secret": secret, "uri": uri})
}

func (s *Server) totpEnable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &req, 4<<10) {
		return
	}
	u := userFrom(r)
	codes, err := s.Auth.TOTPEnable(r.Context(), u, req.Code, sessionFrom(r).ID)
	if err != nil {
		s.totpFail(w, r, err)
		return
	}
	s.Hub.Disconnect(u.ID, sessionFrom(r).ID) // other sessions were revoked
	s.Log.Info("two-factor authentication enabled", "user_id", u.ID)
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}

func (s *Server) totpDisable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if !readJSON(w, r, &req, 4<<10) {
		return
	}
	u := userFrom(r)
	if err := s.Auth.TOTPDisable(r.Context(), u, req.Password, req.Code); err != nil {
		s.totpFail(w, r, err)
		return
	}
	s.Log.Info("two-factor authentication disabled", "user_id", u.ID)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) totpRecovery(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &req, 4<<10) {
		return
	}
	codes, err := s.Auth.TOTPRegenerateRecovery(r.Context(), userFrom(r), req.Code)
	if err != nil {
		s.totpFail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recoveryCodes": codes})
}
