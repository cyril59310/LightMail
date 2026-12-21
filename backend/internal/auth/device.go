package auth

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"

	"lightmail/internal/crypto"
)

// Trusted devices ("device cookies", OWASP): a browser that signed in
// successfully receives a signed token naming the user. A login presenting
// it for that user is only limited by the failures of that device, not by
// the per-username and per-IP lockouts, so an attacker guessing a password
// (or locking an account on purpose) cannot keep its owner out of their
// usual browser. The token is no credential: the password and the second
// factor are still required.

// DeviceCookieName is the cookie holding the device token.
const DeviceCookieName = "lm_device"

// DeviceTTL is the validity of a device token, renewed at each login.
const DeviceTTL = 180 * 24 * time.Hour

const deviceMACContext = "auth:device:v1"

// issueDevice returns a new device token for the user ("" without keyring).
// Format: base64url("<user id>.<expiry>.<random id>") "." base64url(MAC).
func (m *Manager) issueDevice(userID int64) string {
	if m.Keyring == nil {
		return ""
	}
	payload := fmt.Sprintf("%d.%d.%s", userID, m.now().Add(DeviceTTL).Unix(), crypto.RandomToken(16))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(m.Keyring.MAC(deviceMACContext, []byte(payload)))
}

// parseDevice validates a device token and returns the user it was issued
// to and the device identifier.
func (m *Manager) parseDevice(tok string) (userID int64, deviceID string, ok bool) {
	if m.Keyring == nil || tok == "" || len(tok) > 300 {
		return 0, "", false
	}
	p64, mac64, found := strings.Cut(tok, ".")
	if !found {
		return 0, "", false
	}
	payload, err1 := base64.RawURLEncoding.DecodeString(p64)
	mac, err2 := base64.RawURLEncoding.DecodeString(mac64)
	if err1 != nil || err2 != nil || !m.Keyring.VerifyMAC(deviceMACContext, payload, mac) {
		return 0, "", false
	}
	parts := strings.Split(string(payload), ".")
	if len(parts) != 3 || parts[2] == "" {
		return 0, "", false
	}
	id, err1 := strconv.ParseInt(parts[0], 10, 64)
	exp, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || m.now().Unix() >= exp {
		return 0, "", false
	}
	return id, parts[2], true
}
