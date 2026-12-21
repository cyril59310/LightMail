package api

import (
	"errors"
	"math"
	"net/http"
	"strconv"

	"lightmail/internal/auth"
)

// confirmAdmin asks the administrator's own password again before creating
// a user, changing a role or deleting a user. A stolen administrator session
// therefore cannot plant a second administrator (which would survive a
// password change and "log out everywhere") or delete users. Wrong
// passwords count in the re-confirmation lockout (see auth.ConfirmPassword).
func (s *Server) confirmAdmin(w http.ResponseWriter, r *http.Request, password, action string) bool {
	u := userFrom(r)
	if password == "" {
		writeError(w, http.StatusBadRequest, "confirm_required", "type your password to confirm this action")
		return false
	}
	err := s.Auth.ConfirmPassword(u, password)
	var le *auth.LockoutError
	switch {
	case errors.As(err, &le):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(le.RetryAfter.Seconds()))))
		s.Log.Warn("password check locked out", "user_id", u.ID, "action", action, "ip", s.clientIP(r))
		writeError(w, http.StatusTooManyRequests, "locked", "too many failed attempts, try again later")
		return false
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.Log.Warn("administration refused: wrong password", "user_id", u.ID, "action", action, "ip", s.clientIP(r))
		writeError(w, http.StatusForbidden, "invalid_credentials", "your password is incorrect")
		return false
	case err != nil:
		s.fail(w, r, err)
		return false
	}
	return true
}
