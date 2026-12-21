package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"

	"lightmail/internal/auth"
	"lightmail/internal/config"
	"lightmail/internal/logging"
	"lightmail/internal/testmail"
)

const (
	adminPassword = "admin-Secret-Pass-42"
	mailPassword  = "mailbox-Secret-PW-99"
)

// syncBuffer is a concurrency-safe log sink.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type e2e struct {
	t    *testing.T
	app  *App
	srv  *httptest.Server
	logs *syncBuffer
	imap *testmail.IMAPServer
	smtp *testmail.SMTPServer
	cert *testmail.Cert
}

func startE2E(t *testing.T) *e2e {
	t.Helper()
	cert, _ := testmail.NewCert()
	is, err := testmail.StartIMAP(cert, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(is.Close)
	ss, err := testmail.StartSMTP(cert, map[string]string{"alice@test": mailPassword})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ss.Close)
	is.AddUser("alice@test", mailPassword)

	srv := httptest.NewUnstartedServer(nil)
	pub, _ := url.Parse("http://" + srv.Listener.Addr().String())
	dir := t.TempDir()
	key, _ := config.ParseKey("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	cfg := &config.Config{
		AppName: "LightMail", PublicURL: pub, DataDir: dir, DBPath: filepath.Join(dir, "lightmail.db"), MasterKey: key,
		AdminUser: "admin", AdminPassword: adminPassword, SessionIdleTTL: time.Hour, SessionAbsoluteTTL: 24 * time.Hour,
		SyncInterval: time.Hour, SyncMaxConcurrent: 2, IMAPMaxConnsPerAcct: 2, IMAPMaxConnsTotal: 20, SyncChunkSize: 100,
		SyncBackfillBudget: 10 * time.Second, SyncFlagRefreshPeriod: time.Hour, NetTimeout: 10 * time.Second,
		SMTPMaxConcurrent: 2, UndoSendDelay: 0, MaxAttachmentBytes: 1 << 20, MaxUploadBytes: 5 << 20, MaxFetchBytes: 10 << 20,
		CacheMaxBytes: 100 << 20, CacheTTL: 24 * time.Hour, MaxAccounts: 5,
	}
	logs := &syncBuffer{}
	a, err := New(context.Background(), cfg, logging.New(logs, slog.LevelDebug, "json"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := a.Start(ctx); err != nil {
		t.Fatal(err)
	}
	srv.Config.Handler = a.Handler
	srv.Start()
	t.Cleanup(func() { srv.Close(); cancel(); a.Stop() })
	return &e2e{t: t, app: a, srv: srv, logs: logs, imap: is, smtp: ss, cert: cert}
}

// client is a browser-like HTTP client with cookies and the CSRF token.
type client struct {
	e    *e2e
	http *http.Client
	csrf string
}

func (e *e2e) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, http: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *client) do(method, path string, body any, hdr ...string) (*http.Response, []byte) {
	c.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	req.Header.Set("Origin", c.e.srv.URL)
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i+1] == "" {
			req.Header.Del(hdr[i])
		} else {
			req.Header.Set(hdr[i], hdr[i+1])
		}
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, b
}

func (c *client) login(user, pass string) *http.Response {
	resp, b := c.do("POST", "/api/v1/auth/login", map[string]string{"username": user, "password": pass})
	if resp.StatusCode == 200 {
		var r struct{ CSRFToken string }
		json.Unmarshal(b, &r)
		c.csrf = r.CSRFToken
	}
	return resp
}

func decode[T any](t *testing.T, b []byte) T {
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("decode %s: %v", b, err)
	}
	return v
}

func TestAllPrivateRoutesRequireAuth(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	routes := [][2]string{
		{"GET", "/api/v1/accounts"}, {"POST", "/api/v1/accounts"}, {"POST", "/api/v1/accounts/test"}, {"GET", "/api/v1/accounts/1"},
		{"PATCH", "/api/v1/accounts/1"}, {"DELETE", "/api/v1/accounts/1"}, {"POST", "/api/v1/accounts/1/sync"},
		{"POST", "/api/v1/accounts/1/reconnect"}, {"POST", "/api/v1/accounts/1/revoke"}, {"POST", "/api/v1/accounts/1/default"},
		{"GET", "/api/v1/accounts/1/auto-reply"}, {"PUT", "/api/v1/accounts/1/auto-reply"},
		{"GET", "/api/v1/providers"}, {"GET", "/api/v1/folders"}, {"POST", "/api/v1/folders"}, {"DELETE", "/api/v1/folders/1"},
		{"GET", "/api/v1/messages?view=unified"}, {"GET", "/api/v1/messages/1"}, {"GET", "/api/v1/messages/1/body.html"},
		{"GET", "/api/v1/messages/1/raw"}, {"GET", "/api/v1/messages/1/attachments/1"}, {"POST", "/api/v1/messages/actions"},
		{"POST", "/api/v1/messages/send"}, {"GET", "/api/v1/search?q=x"}, {"POST", "/api/v1/uploads"}, {"GET", "/api/v1/drafts"},
		{"POST", "/api/v1/drafts"}, {"GET", "/api/v1/outbox"}, {"GET", "/api/v1/notifications"}, {"GET", "/api/v1/events"},
		{"GET", "/api/v1/settings"}, {"PUT", "/api/v1/settings"}, {"POST", "/api/v1/branding/logo"}, {"DELETE", "/api/v1/branding/logo"}, {"GET", "/api/v1/status"}, {"GET", "/api/v1/metrics"},
		{"POST", "/api/v1/oauth/google/start"}, {"GET", "/api/v1/oauth/google/callback?code=x&state=y"},
		{"POST", "/api/v1/auth/logout-all"}, {"DELETE", "/api/v1/auth/sessions/x"}, {"POST", "/api/v1/auth/password"}, {"GET", "/api/v1/auth/2fa"}, {"POST", "/api/v1/auth/2fa/setup"}, {"POST", "/api/v1/auth/2fa/enable"}, {"POST", "/api/v1/auth/2fa/disable"}, {"POST", "/api/v1/auth/2fa/recovery"}, {"GET", "/api/v1/counters"}, {"GET", "/api/v1/contacts?q=ab"},
		{"GET", "/api/v1/address-book"}, {"POST", "/api/v1/address-book"}, {"PUT", "/api/v1/address-book/1"}, {"DELETE", "/api/v1/address-book/1"},
		{"GET", "/api/v1/labels"}, {"POST", "/api/v1/labels"}, {"PUT", "/api/v1/labels/1"}, {"DELETE", "/api/v1/labels/1"},
	}
	for _, r := range routes {
		resp, _ := c.do(r[0], r[1], map[string]string{})
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: status %d, want 401", r[0], r[1], resp.StatusCode)
		}
	}
	// Public endpoints
	if resp, _ := c.do("GET", "/api/v1/health", nil); resp.StatusCode != 200 {
		t.Error("health should be public")
	}
}

func TestRevokeSingleSession(t *testing.T) {
	e := startE2E(t)
	a, b, c := e.client(), e.client(), e.client()
	for _, x := range []*client{a, b, c} {
		if resp := x.login("admin", adminPassword); resp.StatusCode != 200 {
			t.Fatalf("login: %d", resp.StatusCode)
		}
	}
	type sess struct {
		ID      string
		Current bool
	}
	list := func(x *client) []sess {
		_, body := x.do("GET", "/api/v1/auth/sessions", nil)
		return decode[struct{ Items []sess }](t, body).Items
	}
	var self, target string
	for _, s := range list(a) {
		if s.ID == "" {
			t.Fatal("session without id")
		}
		if s.Current {
			self = s.ID
		}
	}
	// b's session is the one a does not hold but b sees as current.
	for _, s := range list(b) {
		if s.Current {
			target = s.ID
		}
	}
	if self == "" || target == "" || self == target {
		t.Fatalf("ids: self=%q target=%q", self, target)
	}
	if resp, _ := a.do("DELETE", "/api/v1/auth/sessions/"+self, nil); resp.StatusCode != 400 {
		t.Fatalf("revoking the current session: %d, want 400", resp.StatusCode)
	}
	if resp, _ := a.do("DELETE", "/api/v1/auth/sessions/unknown", nil); resp.StatusCode != 404 {
		t.Fatalf("unknown session: %d, want 404", resp.StatusCode)
	}
	if resp, _ := a.do("DELETE", "/api/v1/auth/sessions/"+target, nil); resp.StatusCode != 204 {
		t.Fatalf("revoke: %d, want 204", resp.StatusCode)
	}
	if resp, _ := b.do("GET", "/api/v1/settings", nil); resp.StatusCode != 401 {
		t.Fatalf("revoked session still valid: %d", resp.StatusCode)
	}
	for _, x := range []*client{a, c} {
		if resp, _ := x.do("GET", "/api/v1/settings", nil); resp.StatusCode != 200 {
			t.Fatalf("other session signed out: %d", resp.StatusCode)
		}
	}
	if n := len(list(a)); n != 2 {
		t.Fatalf("%d sessions left, want 2", n)
	}
}

func TestLoginSessionAndCSRF(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	if resp := c.login("admin", "wrong-password"); resp.StatusCode != 401 {
		t.Fatalf("bad login: %d", resp.StatusCode)
	}
	resp := c.login("admin", adminPassword)
	if resp.StatusCode != 200 || c.csrf == "" {
		t.Fatalf("login: %d", resp.StatusCode)
	}
	var cookie *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == auth.CookieName {
			cookie = ck
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("cookie flags: %+v", cookie)
	}
	// Security headers
	for _, path := range []string{"/", "/api/v1/settings"} {
		resp, _ = c.do("GET", path, nil)
		h := resp.Header
		if !strings.Contains(h.Get("Content-Security-Policy"), "script-src 'self'") || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s: missing security headers %v", path, h)
		}
	}
	// CSRF: missing token, wrong token, foreign origin, cross-site fetch
	token := c.csrf
	c.csrf = ""
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"theme": "dark"}); resp.StatusCode != 403 {
		t.Fatalf("missing CSRF token accepted: %d", resp.StatusCode)
	}
	c.csrf = "forged"
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"theme": "dark"}); resp.StatusCode != 403 {
		t.Fatalf("forged CSRF token accepted: %d", resp.StatusCode)
	}
	c.csrf = token
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"theme": "dark"}, "Origin", "https://evil.example"); resp.StatusCode != 403 {
		t.Fatalf("foreign origin accepted: %d", resp.StatusCode)
	}
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"theme": "dark"}, "Sec-Fetch-Site", "cross-site"); resp.StatusCode != 403 {
		t.Fatalf("cross-site accepted: %d", resp.StatusCode)
	}
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"theme": "dark"}, "Content-Type", "text/plain"); resp.StatusCode != 415 {
		t.Fatalf("non-JSON body accepted: %d", resp.StatusCode)
	}
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"theme": "dark"}); resp.StatusCode != 200 {
		t.Fatalf("valid request refused: %d", resp.StatusCode)
	}
	// Strict validation of settings
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"theme": "<script>"}); resp.StatusCode != 400 {
		t.Fatal("invalid setting accepted")
	}
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"unknownKey": "1"}); resp.StatusCode != 400 {
		t.Fatal("unknown setting accepted")
	}
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"accountLayout": `{"ungrouped":[2],"groups":[{"id":"g1","name":"Travail","accounts":[1],"collapsed":true}],"collapsedAccounts":[2]}`}); resp.StatusCode != 200 {
		t.Fatalf("valid account layout refused: %d", resp.StatusCode)
	}
	for _, bad := range []string{`null`, `[]`, `{"groups":[{"id":"g1","name":"  ","accounts":[]}]}`, `{"groups":[{"id":"a b","name":"x"}]}`, `{"groups":[{"id":"g","name":"x"},{"id":"g","name":"y"}]}`, `{"ungrouped":"x"}`, `{"groups":[{"id":"g","name":"x","collapsed":"yes"}]}`, `{"collapsedAccounts":["1"]}`} {
		if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"accountLayout": bad}); resp.StatusCode != 400 {
			t.Fatalf("invalid account layout accepted: %s", bad)
		}
	}
	ep := `"imap":{"host":"imap.x.fr","port":993,"security":"tls"},"smtp":{"host":"smtp.x.fr","port":587,"security":"starttls"}`
	if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"serverPresets": `[{"id":"s1","name":"X",` + ep + `}]`}); resp.StatusCode != 200 {
		t.Fatalf("valid server presets refused: %d", resp.StatusCode)
	}
	for _, bad := range []string{`null`, `{}`, `[{"id":"s1","name":" ",` + ep + `}]`, `[{"id":"s1","name":"X"}]`,
		`[{"id":"s1","name":"X",` + ep + `},{"id":"s1","name":"Y",` + ep + `}]`,
		`[{"id":"s1","name":"X","imap":{"host":"a b","port":993,"security":"tls"},"smtp":{"host":"s","port":465,"security":"tls"}}]`,
		`[{"id":"s1","name":"X","imap":{"host":"i","port":0,"security":"tls"},"smtp":{"host":"s","port":465,"security":"tls"}}]`,
		`[{"id":"s1","name":"X","imap":{"host":"i","port":993,"security":"none"},"smtp":{"host":"s","port":465,"security":"tls"}}]`} {
		if resp, _ := c.do("PUT", "/api/v1/settings", map[string]string{"serverPresets": bad}); resp.StatusCode != 400 {
			t.Fatalf("invalid server presets accepted: %s", bad)
		}
	}
	// Logout invalidates the session server-side.
	c.do("POST", "/api/v1/auth/logout", nil)
	if resp, _ := c.do("GET", "/api/v1/settings", nil); resp.StatusCode != 401 {
		t.Fatal("session still valid after logout")
	}
}

func TestLoginBruteForce(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	var last int
	for i := 0; i < 8; i++ {
		last = c.login("admin", fmt.Sprintf("wrong-%d-password", i)).StatusCode
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after repeated failures, got %d", last)
	}
	if resp := c.login("admin", adminPassword); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("lockout bypassed with correct password: %d", resp.StatusCode)
	}
}

func TestOAuthCallbackForgedState(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	c.login("admin", adminPassword)
	resp, _ := c.do("GET", "/api/v1/oauth/google/callback?code=abc&state=forged", nil)
	loc := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(loc, "status=error") || !strings.Contains(loc, "invalid_state") {
		t.Fatalf("forged state: %d %s", resp.StatusCode, loc)
	}
	resp, b := c.do("POST", "/api/v1/oauth/google/start", map[string]any{})
	if resp.StatusCode != 400 || !strings.Contains(string(b), "oauth_not_configured") {
		t.Fatalf("unconfigured provider: %d %s", resp.StatusCode, b)
	}
}

func (e *e2e) addAccount(c *client) map[string]any {
	resp, b := c.do("POST", "/api/v1/accounts", map[string]any{
		"provider": "custom", "email": "alice@test", "username": "alice@test", "password": mailPassword,
		"imap":     map[string]any{"host": e.imap.Host, "port": e.imap.Port, "security": "tls"},
		"smtp":     map[string]any{"host": e.smtp.Host, "port": e.smtp.Port, "security": "tls"},
		"tlsCaPem": e.cert.CAPEM,
	})
	if resp.StatusCode != 201 {
		e.t.Fatalf("create account: %d %s", resp.StatusCode, b)
	}
	return decode[map[string]any](e.t, b)
}

func (e *e2e) waitInbox(c *client, n int) []map[string]any {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		_, b := c.do("GET", "/api/v1/messages?view=unified", nil)
		r := decode[struct{ Items []map[string]any }](e.t, b)
		if len(r.Items) >= n {
			return r.Items
		}
		time.Sleep(100 * time.Millisecond)
	}
	e.t.Fatalf("inbox never reached %d messages", n)
	return nil
}

const maliciousHTML = `<html><head><script>alert('head')</script></head><body>
<p onclick="alert(1)">Bonjour <b>Alice</b></p>
<img src="https://tracker.example/pixel.gif">
<a href="javascript:alert(2)">clique</a>
<iframe src="https://evil.example"></iframe>
<svg onload="alert(3)"></svg>
</body></html>`

func TestMailFlowOverHTTP(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	c.login("admin", adminPassword)

	now := time.Now()
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("bob@test", "alice@test", "Facture mars", "Voici la facture du mois", now.Add(-time.Hour)))
	e.imap.Deliver("alice@test", "INBOX", testmail.MessageWithAttachment("eve@test", "alice@test", "Piège", maliciousHTML, "../../evil.html", []byte("<script>alert(document.cookie)</script>"), now))

	acct := e.addAccount(c)
	if _, ok := acct["password"]; ok || strings.Contains(fmt.Sprint(acct), mailPassword) {
		t.Fatal("account DTO leaks the password")
	}
	items := e.waitInbox(c, 2)
	evil := items[0]
	if evil["subject"] != "Piège" || evil["hasAttachments"] != true {
		t.Fatalf("unexpected first message: %v", evil)
	}
	id := int64(evil["id"].(float64))

	// Message detail with on-demand body
	_, b := c.do("GET", fmt.Sprintf("/api/v1/messages/%d", id), nil)
	detail := decode[struct {
		HasHTML       bool `json:"hasHtml"`
		RemoteContent int  `json:"remoteContent"`
		Attachments   []struct {
			ID       int64
			Filename string
		}
	}](t, b)
	if !detail.HasHTML || detail.RemoteContent != 1 || len(detail.Attachments) != 1 {
		t.Fatalf("detail: %s", b)
	}
	if detail.Attachments[0].Filename != "evil.html" {
		t.Fatalf("attachment filename not sanitised: %q", detail.Attachments[0].Filename)
	}

	// Sanitised HTML document served with a locked-down CSP
	resp, body := c.do("GET", fmt.Sprintf("/api/v1/messages/%d/body.html", id), nil)
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'none'") || !strings.Contains(csp, "sandbox") || strings.Contains(csp, "https:") {
		t.Fatalf("body CSP: %s", csp)
	}
	low := strings.ToLower(string(body))
	for _, bad := range []string{"<script", "onclick", "javascript:", "<iframe", "onload", "tracker.example"} {
		if strings.Contains(low, bad) {
			t.Fatalf("sanitised body contains %q: %s", bad, body)
		}
	}
	if !strings.Contains(string(body), "Bonjour <b>Alice</b>") {
		t.Fatalf("legit content lost: %s", body)
	}
	resp, body = c.do("GET", fmt.Sprintf("/api/v1/messages/%d/body.html?remote=1", id), nil)
	if !strings.Contains(string(body), "tracker.example") || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "img-src 'self' data: https:") {
		t.Fatal("remote images not shown after explicit consent")
	}

	// Attachment can never render as HTML in our origin
	resp, body = c.do("GET", fmt.Sprintf("/api/v1/messages/%d/attachments/%d?inline=1", id, detail.Attachments[0].ID), nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/octet-stream" ||
		!strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") || string(body) != "<script>alert(document.cookie)</script>" {
		t.Fatalf("attachment: %d %v %q", resp.StatusCode, resp.Header, body)
	}

	// Local search (metadata + indexed bodies)
	_, b = c.do("GET", "/api/v1/search?q="+url.QueryEscape("facture"), nil)
	sr := decode[struct{ Items []map[string]any }](t, b)
	if len(sr.Items) != 1 || sr.Items[0]["subject"] != "Facture mars" {
		t.Fatalf("search: %s", b)
	}
	_, b = c.do("GET", "/api/v1/search?q="+url.QueryEscape("from:eve has:attachment"), nil)
	if sr = decode[struct{ Items []map[string]any }](t, b); len(sr.Items) != 1 {
		t.Fatalf("operator search: %s", b)
	}

	// Upload (filename traversal and size limit)
	up := c.upload("../../../etc/passwd", []byte("pièce jointe"))
	if up["filename"] != "passwd" {
		t.Fatalf("upload filename: %v", up)
	}
	if resp := c.uploadRaw("big.bin", bytes.Repeat([]byte("x"), 2<<20)); resp.StatusCode != 413 {
		t.Fatalf("oversized upload: %d", resp.StatusCode)
	}

	// Reply with attachment
	other := items[1]
	resp, b = c.do("POST", "/api/v1/messages/send", map[string]any{
		"accountId": acct["id"], "mode": "reply", "relatedMessageId": other["id"],
		"to": []map[string]string{{"addr": "bob@test"}}, "bcc": []map[string]string{{"addr": "boss@test"}},
		"subject": "Re: Facture mars", "isHtml": true, "bodyHtml": "<p>Merci</p>", "uploads": []string{up["id"].(string)},
	})
	if resp.StatusCode != 202 {
		t.Fatalf("send: %d %s", resp.StatusCode, b)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(e.smtp.Received()) == 0 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	rec := e.smtp.Received()
	if len(rec) != 1 {
		t.Fatal("message not delivered")
	}
	raw := string(rec[0].Data)
	if !strings.Contains(raw, "In-Reply-To: <") || strings.Contains(raw, "boss@test") || len(rec[0].Rcpts) != 2 || !strings.Contains(raw, "passwd") {
		t.Fatalf("delivered message: rcpts=%v\n%s", rec[0].Rcpts, raw)
	}

	// Actions
	resp, b = c.do("POST", "/api/v1/messages/actions", map[string]any{"ids": []any{evil["id"]}, "action": "trash"})
	if resp.StatusCode != 200 {
		t.Fatalf("trash: %d %s", resp.StatusCode, b)
	}
	resp, _ = c.do("POST", "/api/v1/messages/actions", map[string]any{"ids": []any{evil["id"]}, "action": "explode"})
	if resp.StatusCode != 400 {
		t.Fatal("invalid action accepted")
	}

	// Another user cannot see or act on these messages.
	if _, err := e.app.DB.CreateUser(context.Background(), "mallory", mustHash(t), true); err != nil {
		t.Fatal(err)
	}
	m := e.client()
	if resp := m.login("mallory", "mallory-password-1"); resp.StatusCode != 200 {
		t.Fatal("second user login")
	}
	for _, p := range []string{fmt.Sprintf("/api/v1/messages/%d", id), fmt.Sprintf("/api/v1/messages/%d/body.html", id),
		fmt.Sprintf("/api/v1/messages/%d/attachments/%d", id, detail.Attachments[0].ID), fmt.Sprintf("/api/v1/accounts/%v", acct["id"])} {
		if resp, _ := m.do("GET", p, nil); resp.StatusCode != 404 {
			t.Errorf("cross-user access to %s: %d", p, resp.StatusCode)
		}
	}
	if _, b := m.do("GET", "/api/v1/messages?view=unified", nil); strings.Contains(string(b), "Facture") {
		t.Error("cross-user leak in unified inbox")
	}
	if resp, _ := m.do("POST", "/api/v1/messages/actions", map[string]any{"ids": []any{other["id"]}, "action": "trash"}); resp.StatusCode != 404 {
		t.Errorf("cross-user action: %d", resp.StatusCode)
	}

	// Secrets never appear in logs.
	logs := e.logs.String()
	for _, secret := range []string{mailPassword, adminPassword, c.csrf, "mallory-password-1"} {
		if strings.Contains(logs, secret) {
			t.Errorf("secret %q found in logs", secret)
		}
	}
	for _, ck := range c.http.Jar.Cookies(mustURL(e.srv.URL)) {
		if strings.Contains(logs, ck.Value) {
			t.Error("session cookie value found in logs")
		}
	}
}

func mustHash(t *testing.T) string {
	h, err := auth.HashPassword("mallory-password-1")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func mustURL(s string) *url.URL { u, _ := url.Parse(s); return u }

func (c *client) uploadRaw(name string, data []byte) *http.Response {
	return c.uploadTo("/api/v1/uploads", name, data)
}

func (c *client) uploadTo(path, name string, data []byte) *http.Response {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", c.e.srv.URL+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-CSRF-Token", c.csrf)
	req.Header.Set("Origin", c.e.srv.URL)
	resp, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	return resp
}

func (c *client) upload(name string, data []byte) map[string]any {
	resp := c.uploadRaw(name, data)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 201 {
		c.e.t.Fatalf("upload: %d %s", resp.StatusCode, b)
	}
	return decode[map[string]any](c.e.t, b)
}

func TestCreateAndDeleteFolders(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	c.login("admin", adminPassword)
	acct := e.addAccount(c)
	accountID := int64(acct["id"].(float64))
	// Let the first sync mirror the mailbox list before changing it.
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, b := c.do("GET", fmt.Sprintf("/api/v1/accounts/%d", accountID), nil)
		if decode[map[string]any](t, b)["lastSyncOkAt"] != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("account never synced")
		}
		time.Sleep(100 * time.Millisecond)
	}

	type folder struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Delimiter string `json:"delimiter"`
		Role      string `json:"role"`
	}
	resp, b := c.do("POST", "/api/v1/folders", map[string]any{"accountId": accountID, "name": "Projets"})
	if resp.StatusCode != 201 {
		t.Fatalf("create folder: %d %s", resp.StatusCode, b)
	}
	parent := decode[folder](t, b)
	if parent.Name != "Projets" || parent.Role != "" {
		t.Fatalf("unexpected folder: %s", b)
	}

	resp, b = c.do("POST", "/api/v1/folders", map[string]any{"accountId": accountID, "parentId": parent.ID, "name": "Client A"})
	if resp.StatusCode != 201 {
		t.Fatalf("create subfolder: %d %s", resp.StatusCode, b)
	}
	child := decode[folder](t, b)
	if child.Name != "Projets"+parent.Delimiter+"Client A" {
		t.Fatalf("subfolder name: %q", child.Name)
	}
	if _, err := e.imap.Users["alice@test"].Status(child.Name, &imap.StatusOptions{}); err != nil {
		t.Fatalf("subfolder missing on the IMAP server: %v", err)
	}

	// The leaf name cannot smuggle a hierarchy level.
	resp, _ = c.do("POST", "/api/v1/folders", map[string]any{"accountId": accountID, "parentId": parent.ID, "name": "a" + parent.Delimiter + "b"})
	if resp.StatusCode != 400 {
		t.Fatalf("delimiter in leaf name accepted: %d", resp.StatusCode)
	}

	resp, b = c.do("DELETE", fmt.Sprintf("/api/v1/folders/%d", child.ID), nil)
	if resp.StatusCode != 204 {
		t.Fatalf("delete subfolder: %d %s", resp.StatusCode, b)
	}
	_, b = c.do("GET", "/api/v1/folders", nil)
	list := decode[struct{ Items []folder }](t, b)
	for _, f := range list.Items {
		if f.ID == child.ID {
			t.Fatal("deleted folder still listed")
		}
	}
}

func TestCustomLogo(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	if resp, _ := c.do("GET", "/api/v1/branding/logo", nil); resp.StatusCode != 404 {
		t.Fatalf("default logo: status %d, want 404", resp.StatusCode)
	}
	c.login("admin", adminPassword)

	logoVersion := func() any {
		_, b := c.do("GET", "/api/v1/auth/me", nil)
		return decode[map[string]any](t, b)["logoVersion"]
	}
	if v := logoVersion(); v != nil {
		t.Fatalf("logoVersion without a logo: %v", v)
	}

	if resp := c.uploadTo("/api/v1/branding/logo", "logo.txt", []byte("not an image")); resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("non-image accepted: %d", resp.StatusCode)
	}
	if resp := c.uploadTo("/api/v1/branding/logo", "big.png", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 600<<10)...)); resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized logo: %d", resp.StatusCode)
	}

	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><script>alert(1)</script><rect width="10" height="10"/></svg>`)
	if resp := c.uploadTo("/api/v1/branding/logo", "logo.svg", svg); resp.StatusCode != 200 {
		t.Fatalf("upload logo: %d", resp.StatusCode)
	}
	if logoVersion() == nil {
		t.Fatal("logoVersion missing after upload")
	}
	// Public, served with its type and a sandboxing CSP.
	anon := e.client()
	resp, body := anon.do("GET", "/api/v1/branding/logo", nil)
	if resp.StatusCode != 200 || !bytes.Equal(body, svg) || resp.Header.Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("get logo: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("logo CSP: %q", csp)
	}
	if resp, _ := anon.do("GET", "/api/v1/branding/logo", nil, "If-None-Match", resp.Header.Get("ETag")); resp.StatusCode != http.StatusNotModified {
		t.Fatalf("conditional request: %d", resp.StatusCode)
	}

	if resp, _ := c.do("DELETE", "/api/v1/branding/logo", nil); resp.StatusCode != 204 {
		t.Fatalf("reset logo: %d", resp.StatusCode)
	}
	if resp, _ := anon.do("GET", "/api/v1/branding/logo", nil); resp.StatusCode != 404 || logoVersion() != nil {
		t.Fatalf("logo still served after reset: %d", resp.StatusCode)
	}
}

func TestTwoFactorLoginOverHTTP(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	c.login("admin", adminPassword)
	other := e.client()
	other.login("admin", adminPassword)

	if resp, _ := c.do("POST", "/api/v1/auth/2fa/setup", map[string]string{"password": "wrong-password-123"}); resp.StatusCode != 403 {
		t.Fatalf("setup with a wrong password: %d", resp.StatusCode)
	}
	resp, b := c.do("POST", "/api/v1/auth/2fa/setup", map[string]string{"password": adminPassword})
	if resp.StatusCode != 200 {
		t.Fatalf("setup: %d %s", resp.StatusCode, b)
	}
	setup := decode[struct{ Secret, URI string }](t, b)
	now := func() string {
		code, _ := auth.TOTPCode(setup.Secret, time.Now().Unix()/30)
		return code
	}
	resp, b = c.do("POST", "/api/v1/auth/2fa/enable", map[string]string{"code": now()})
	if resp.StatusCode != 200 {
		t.Fatalf("enable: %d %s", resp.StatusCode, b)
	}
	recovery := decode[struct{ RecoveryCodes []string }](t, b).RecoveryCodes
	if len(recovery) != 10 {
		t.Fatalf("recovery codes: %v", recovery)
	}
	// Enabling 2FA revokes the other sessions, keeps the current one.
	if resp, _ := other.do("GET", "/api/v1/settings", nil); resp.StatusCode != 401 {
		t.Fatalf("other session still valid: %d", resp.StatusCode)
	}
	_, b = c.do("GET", "/api/v1/auth/me", nil)
	if !strings.Contains(string(b), `"totpEnabled":true`) {
		t.Fatalf("me: %s", b)
	}

	fresh := e.client()
	if resp, b := fresh.do("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": adminPassword}); resp.StatusCode != 401 || !strings.Contains(string(b), "totp_required") {
		t.Fatalf("login without code: %d %s", resp.StatusCode, b)
	}
	if resp, b := fresh.do("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": adminPassword, "code": "000000"}); resp.StatusCode != 401 || !strings.Contains(string(b), "invalid_totp") {
		t.Fatalf("login with a wrong code: %d %s", resp.StatusCode, b)
	}
	if resp, b := fresh.do("POST", "/api/v1/auth/login", map[string]string{"username": "admin", "password": adminPassword, "code": recovery[0]}); resp.StatusCode != 200 {
		t.Fatalf("login with a recovery code: %d %s", resp.StatusCode, b)
	}
	_, b = c.do("GET", "/api/v1/auth/2fa", nil)
	if st := decode[struct {
		Enabled      bool
		RecoveryLeft int
	}](t, b); !st.Enabled || st.RecoveryLeft != 9 {
		t.Fatalf("status: %s", b)
	}

	if resp, _ := c.do("POST", "/api/v1/auth/2fa/disable", map[string]string{"password": adminPassword, "code": recovery[1]}); resp.StatusCode != 204 {
		t.Fatalf("disable: %d", resp.StatusCode)
	}
	if resp := e.client().login("admin", adminPassword); resp.StatusCode != 200 {
		t.Fatalf("login after disabling: %d", resp.StatusCode)
	}
}

func TestAddressBookIsolatedPerUser(t *testing.T) {
	e := startE2E(t)
	if _, err := e.app.DB.CreateUser(context.Background(), "bob", mustHash(t), false); err != nil {
		t.Fatal(err)
	}
	admin := e.client()
	admin.login("admin", adminPassword)
	bob := e.client()
	if resp := bob.login("bob", "mallory-password-1"); resp.StatusCode != 200 {
		t.Fatalf("bob login: %d", resp.StatusCode)
	}
	type contact struct {
		ID    int64
		Name  string
		Email string
		Notes string
	}

	resp, b := admin.do("POST", "/api/v1/address-book", map[string]string{"name": "Zoé Martin", "email": "zoe@example.org", "notes": "comptable"})
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	zoe := decode[contact](t, b)
	if resp, b := admin.do("POST", "/api/v1/address-book", map[string]string{"email": "ZOE@example.org"}); resp.StatusCode != 409 || !strings.Contains(string(b), "contact_exists") {
		t.Fatalf("duplicate address accepted: %d %s", resp.StatusCode, b)
	}
	for _, bad := range []string{"", "not-an-address", "a@b.c\r\nBcc: x@y.z", "Zoé <zoe@example.org>"} {
		if resp, _ := admin.do("POST", "/api/v1/address-book", map[string]string{"email": bad}); resp.StatusCode != 400 {
			t.Errorf("invalid address %q accepted: %d", bad, resp.StatusCode)
		}
	}
	// The same address may be saved by another user.
	if resp, b := bob.do("POST", "/api/v1/address-book", map[string]string{"name": "Zoé (Bob)", "email": "zoe@example.org"}); resp.StatusCode != 201 {
		t.Fatalf("bob create: %d %s", resp.StatusCode, b)
	}

	// Bob sees only his own contact and cannot touch the admin's.
	_, b = bob.do("GET", "/api/v1/address-book", nil)
	list := decode[struct{ Items []contact }](t, b)
	if len(list.Items) != 1 || list.Items[0].Name != "Zoé (Bob)" {
		t.Fatalf("bob sees: %s", b)
	}
	path := fmt.Sprintf("/api/v1/address-book/%d", zoe.ID)
	if resp, _ := bob.do("PUT", path, map[string]string{"email": "hijack@example.org"}); resp.StatusCode != 404 {
		t.Fatalf("bob updated the admin's contact: %d", resp.StatusCode)
	}
	if resp, _ := bob.do("DELETE", path, nil); resp.StatusCode != 404 {
		t.Fatalf("bob deleted the admin's contact: %d", resp.StatusCode)
	}
	if _, b := bob.do("GET", "/api/v1/contacts?q=zo", nil); strings.Contains(string(b), "comptable") || strings.Count(string(b), "zoe@example.org") != 1 {
		t.Fatalf("bob autocompletion: %s", b)
	}

	// Admin: search, autocompletion, update, delete.
	if _, b := admin.do("GET", "/api/v1/address-book?q=mart", nil); decode[struct{ Items []contact }](t, b).Items[0].ID != zoe.ID {
		t.Fatalf("search: %s", b)
	}
	_, b = admin.do("GET", "/api/v1/contacts?q=zo", nil)
	ac := decode[struct {
		Items []struct {
			Name, Addr string
			Saved      bool
		}
	}](t, b)
	if len(ac.Items) != 1 || !ac.Items[0].Saved || ac.Items[0].Name != "Zoé Martin" {
		t.Fatalf("autocompletion: %s", b)
	}
	if resp, b := admin.do("PUT", path, map[string]string{"name": "Zoé M.", "email": "zoe.m@example.org"}); resp.StatusCode != 200 || decode[contact](t, b).Email != "zoe.m@example.org" {
		t.Fatalf("update: %d %s", resp.StatusCode, b)
	}
	if resp, _ := admin.do("DELETE", path, nil); resp.StatusCode != 204 {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if _, b := admin.do("GET", "/api/v1/address-book", nil); len(decode[struct{ Items []contact }](t, b).Items) != 0 {
		t.Fatalf("not deleted: %s", b)
	}
}

func TestAdminOnlyFunctions(t *testing.T) {
	e := startE2E(t)
	bob, err := e.app.DB.CreateUser(context.Background(), "bob", mustHash(t), false)
	if err != nil {
		t.Fatal(err)
	}
	user := e.client()
	if resp := user.login("bob", "mallory-password-1"); resp.StatusCode != 200 {
		t.Fatalf("bob login: %d", resp.StatusCode)
	}
	admin := e.client()
	admin.login("admin", adminPassword)

	png := []byte("\x89PNG\r\n\x1a\n0000")
	for _, r := range [][2]string{{"GET", "/api/v1/status"}, {"GET", "/api/v1/metrics"}, {"GET", "/api/v1/users"}, {"PATCH", fmt.Sprintf("/api/v1/users/%d", bob.ID)}, {"DELETE", "/api/v1/branding/logo"}} {
		if resp, _ := user.do(r[0], r[1], map[string]any{"isAdmin": true}); resp.StatusCode != 403 {
			t.Errorf("regular user: %s %s → %d, want 403", r[0], r[1], resp.StatusCode)
		}
	}
	if resp := user.uploadTo("/api/v1/branding/logo", "logo.png", png); resp.StatusCode != 403 {
		t.Errorf("regular user changed the logo: %d", resp.StatusCode)
	}
	if resp, _ := user.do("GET", "/api/v1/settings", nil); resp.StatusCode != 200 {
		t.Errorf("regular user lost access to their own settings: %d", resp.StatusCode)
	}

	resp, b := admin.do("GET", "/api/v1/users", nil)
	users := decode[struct {
		Items []struct {
			ID       int64
			Username string
			IsAdmin  bool
			Current  bool
		}
	}](t, b).Items
	if resp.StatusCode != 200 || len(users) != 2 || users[0].Username != "admin" || !users[0].IsAdmin || !users[0].Current || users[1].IsAdmin {
		t.Fatalf("list users: %d %s", resp.StatusCode, b)
	}
	// The only administrator cannot lose the role.
	if resp, _ := admin.do("PATCH", fmt.Sprintf("/api/v1/users/%d", users[0].ID), map[string]any{"isAdmin": false, "confirmPassword": adminPassword}); resp.StatusCode != 409 {
		t.Fatalf("demoting the last admin: %d", resp.StatusCode)
	}
	if resp, _ := admin.do("PATCH", fmt.Sprintf("/api/v1/users/%d", bob.ID), map[string]any{"isAdmin": true, "confirmPassword": adminPassword}); resp.StatusCode != 204 {
		t.Fatalf("promote bob: %d", resp.StatusCode)
	}
	if resp, _ := user.do("GET", "/api/v1/status", nil); resp.StatusCode != 200 {
		t.Fatalf("promoted user cannot read the status: %d", resp.StatusCode)
	}
	// With two administrators, one can step down.
	if resp, _ := admin.do("PATCH", fmt.Sprintf("/api/v1/users/%d", users[0].ID), map[string]any{"isAdmin": false, "confirmPassword": adminPassword}); resp.StatusCode != 204 {
		t.Fatalf("demote admin: %d", resp.StatusCode)
	}
	if resp, _ := admin.do("GET", "/api/v1/status", nil); resp.StatusCode != 403 {
		t.Fatalf("demoted admin still reads the status: %d", resp.StatusCode)
	}
	if resp, _ := admin.do("PATCH", "/api/v1/users/9999", map[string]any{"isAdmin": true, "confirmPassword": adminPassword}); resp.StatusCode != 403 {
		t.Fatalf("demoted admin can still manage users: %d", resp.StatusCode)
	}
}

func TestManageUsersOverHTTP(t *testing.T) {
	e := startE2E(t)
	admin := e.client()
	admin.login("admin", adminPassword)

	if resp, _ := admin.do("POST", "/api/v1/users", map[string]any{"username": "carol", "password": "short", "confirmPassword": adminPassword}); resp.StatusCode != 400 {
		t.Fatalf("weak password accepted: %d", resp.StatusCode)
	}
	if resp, _ := admin.do("POST", "/api/v1/users", map[string]any{"username": "bad name", "password": "carol-Secret-Pass-1", "confirmPassword": adminPassword}); resp.StatusCode != 400 {
		t.Fatalf("invalid username accepted: %d", resp.StatusCode)
	}
	if resp, _ := admin.do("POST", "/api/v1/users", map[string]any{"username": "ADMIN", "password": "carol-Secret-Pass-1", "confirmPassword": adminPassword}); resp.StatusCode != 409 {
		t.Fatalf("duplicate username (case-insensitive) accepted: %d", resp.StatusCode)
	}
	resp, b := admin.do("POST", "/api/v1/users", map[string]any{"username": "carol", "password": "carol-Secret-Pass-1", "isAdmin": true, "confirmPassword": adminPassword})
	if resp.StatusCode != 201 {
		t.Fatalf("create user: %d %s", resp.StatusCode, b)
	}
	carol := decode[struct {
		ID      int64
		IsAdmin bool
	}](t, b)
	if !carol.IsAdmin {
		t.Fatal("isAdmin not applied")
	}
	resp, b = admin.do("POST", "/api/v1/users", map[string]any{"username": "dave", "password": "dave-Secret-Pass-1", "confirmPassword": adminPassword})
	dave := decode[struct {
		ID      int64
		IsAdmin bool
	}](t, b)
	if resp.StatusCode != 201 || dave.IsAdmin {
		t.Fatalf("create regular user: %d %s", resp.StatusCode, b)
	}

	d := e.client()
	if resp := d.login("dave", "dave-Secret-Pass-1"); resp.StatusCode != 200 {
		t.Fatalf("new user login: %d", resp.StatusCode)
	}
	if resp, _ := d.do("POST", "/api/v1/users", map[string]any{"username": "eve", "password": "eve-Secret-Pass-12", "isAdmin": true}); resp.StatusCode != 403 {
		t.Fatalf("regular user created a user: %d", resp.StatusCode)
	}
	if resp, _ := d.do("DELETE", fmt.Sprintf("/api/v1/users/%d", carol.ID), nil); resp.StatusCode != 403 {
		t.Fatalf("regular user deleted a user: %d", resp.StatusCode)
	}

	_, b = admin.do("GET", "/api/v1/auth/me", nil)
	selfID := int64(decode[struct{ User struct{ ID float64 } }](t, b).User.ID)
	if resp, _ := admin.do("DELETE", fmt.Sprintf("/api/v1/users/%d", selfID), map[string]any{"confirmPassword": adminPassword}); resp.StatusCode != 400 {
		t.Fatalf("self deletion: %d", resp.StatusCode)
	}
	if resp, _ := admin.do("DELETE", fmt.Sprintf("/api/v1/users/%d", dave.ID), map[string]any{"confirmPassword": adminPassword}); resp.StatusCode != 204 {
		t.Fatalf("delete user: %d", resp.StatusCode)
	}
	// The deleted user's session and password stop working.
	if resp, _ := d.do("GET", "/api/v1/settings", nil); resp.StatusCode != 401 {
		t.Fatalf("deleted user's session still valid: %d", resp.StatusCode)
	}
	if resp := e.client().login("dave", "dave-Secret-Pass-1"); resp.StatusCode != 401 {
		t.Fatalf("deleted user can sign in: %d", resp.StatusCode)
	}
}

func TestAutoReplyOverHTTP(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	c.login("admin", adminPassword)
	start := time.Now()
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("old@test", "alice@test", "Avant", "Reçu avant l'absence", start.Add(-time.Hour)))
	acct := e.addAccount(c)
	id := int64(acct["id"].(float64))
	e.waitInbox(c, 1)
	path := fmt.Sprintf("/api/v1/accounts/%d/auto-reply", id)

	// Default configuration: disabled, automated senders denied.
	_, b := c.do("GET", path, nil)
	def := decode[struct {
		Enabled bool
		Deny    []string
	}](t, b)
	if def.Enabled || !slices.Contains(def.Deny, "no_reply@*") {
		t.Fatalf("default: %s", b)
	}
	cfg := map[string]any{
		"enabled": true, "startAt": start.Add(-time.Minute).Unix(), "endAt": 0, "subject": "Absent",
		"bodyHtml": "<p>Je suis absente jusqu'à lundi.</p>", "deny": []string{"no_reply@*", "spam.test"}, "allow": []string{},
	}
	for _, bad := range []map[string]any{
		{"enabled": true, "bodyHtml": "<p> </p>"},
		{"enabled": true, "bodyHtml": "x", "startAt": 100, "endAt": 50},
		{"enabled": true, "bodyHtml": "x", "deny": []string{"a b@c"}},
	} {
		if resp, b := c.do("PUT", path, bad); resp.StatusCode != 400 {
			t.Fatalf("invalid configuration accepted: %v -> %d %s", bad, resp.StatusCode, b)
		}
	}
	if resp, b := c.do("PUT", path, cfg); resp.StatusCode != 200 || !strings.Contains(string(b), `"active":true`) {
		t.Fatalf("save: %d %s", resp.StatusCode, b)
	}
	// Another user cannot read or change it.
	if _, err := e.app.DB.CreateUser(context.Background(), "bob", mustHash(t), false); err != nil {
		t.Fatal(err)
	}
	other := e.client()
	other.login("bob", "mallory-password-1")
	if resp, _ := other.do("GET", path, nil); resp.StatusCode != 404 {
		t.Fatalf("other user reads the auto-reply: %d", resp.StatusCode)
	}

	at := time.Now()
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("bob@test", "alice@test", "Réunion", "On se voit ?", at))
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("bob@test", "alice@test", "Réunion (2)", "Relance", at.Add(time.Second)))
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("news@test", "alice@test", "Lettre", "Nouvelles", at.Add(2*time.Second), "List-Id: <news.test>"))
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("no_reply@test", "alice@test", "Robot", "Notification", at.Add(3*time.Second)))
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("carl@spam.test", "alice@test", "Promo", "Achetez", at.Add(4*time.Second)))
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("alice@test", "alice@test", "Note", "Pour moi", at.Add(5*time.Second)))
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("dan@test", "alice@test", "Bounce", "x", at.Add(6*time.Second), "Auto-Submitted: auto-replied"))
	c.do("POST", fmt.Sprintf("/api/v1/accounts/%d/sync", id), nil)
	e.waitInbox(c, 8)

	replies := func() []testmail.Received {
		var out []testmail.Received
		for _, m := range e.smtp.Received() {
			if strings.Contains(string(m.Data), "Auto-Submitted: auto-replied") {
				out = append(out, m)
			}
		}
		return out
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(replies()) == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond) // a second reply would have been sent by now
	got := replies()
	if len(got) != 1 {
		var rcpts [][]string
		for _, m := range got {
			rcpts = append(rcpts, m.Rcpts)
		}
		t.Fatalf("want exactly one automatic reply (to bob), got %d: %v", len(got), rcpts)
	}
	r := got[0]
	data := string(r.Data)
	if len(r.Rcpts) != 1 || r.Rcpts[0] != "bob@test" || !strings.Contains(data, "Subject: Absent") || !strings.Contains(data, "In-Reply-To: <") ||
		!strings.Contains(data, "absente jusqu") || !strings.Contains(data, "X-Auto-Response-Suppress: All") {
		t.Fatalf("unexpected reply: %v\n%s", r.Rcpts, data)
	}

	// Saving the configuration again forgets the senders already answered;
	// "contacts only" then excludes bob, who is not in the address book.
	cfg["contactsOnly"] = true
	c.do("PUT", path, cfg)
	c.do("POST", "/api/v1/address-book", map[string]string{"email": "erin@test"})
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("bob@test", "alice@test", "Réunion (3)", "Encore", at.Add(7*time.Second)))
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("erin@test", "alice@test", "Coucou", "Contact", at.Add(8*time.Second)))
	c.do("POST", fmt.Sprintf("/api/v1/accounts/%d/sync", id), nil)
	e.waitInbox(c, 10)
	deadline = time.Now().Add(10 * time.Second)
	for len(replies()) < 2 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond)
	got = replies()
	if len(got) != 2 || got[1].Rcpts[0] != "erin@test" {
		t.Fatalf("contacts only: want a second reply to erin only, got %d replies", len(got))
	}

	// The account list exposes the period (banner of the web client)...
	type listed struct {
		Items []struct {
			AutoReply *struct{ StartAt, EndAt int64 }
		}
	}
	_, b = c.do("GET", "/api/v1/accounts", nil)
	if l := decode[listed](t, b); len(l.Items) != 1 || l.Items[0].AutoReply == nil || l.Items[0].AutoReply.StartAt != cfg["startAt"] {
		t.Fatalf("accounts list without the automatic reply: %s", b)
	}
	// ...until it is disabled.
	cfg["enabled"] = false
	c.do("PUT", path, cfg)
	_, b = c.do("GET", "/api/v1/accounts", nil)
	if l := decode[listed](t, b); l.Items[0].AutoReply != nil {
		t.Fatalf("disabled automatic reply still listed: %s", b)
	}
}

func TestScheduledSendOverHTTP(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	c.login("admin", adminPassword)
	acct := e.addAccount(c)
	msg := func(extra map[string]any) map[string]any {
		m := map[string]any{"accountId": acct["id"], "to": []map[string]string{{"addr": "bob@test"}}, "subject": "Plus tard", "bodyText": "Bonjour"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	for _, at := range []int64{time.Now().Add(-time.Hour).Unix(), time.Now().Add(400 * 24 * time.Hour).Unix()} {
		if resp, b := c.do("POST", "/api/v1/messages/send", msg(map[string]any{"sendAt": at})); resp.StatusCode != 400 || !strings.Contains(string(b), "invalid_send_at") {
			t.Fatalf("sendAt %d accepted: %d %s", at, resp.StatusCode, b)
		}
	}

	// A draft scheduled tomorrow, then sent again (edited) in 2 seconds:
	// only the second send happens.
	resp, b := c.do("POST", "/api/v1/drafts", msg(map[string]any{"bodyText": "Version 1"}))
	if resp.StatusCode != 201 {
		t.Fatalf("draft: %d %s", resp.StatusCode, b)
	}
	draft := decode[struct{ ID int64 }](t, b).ID
	tomorrow := time.Now().Add(24 * time.Hour).Unix()
	resp, b = c.do("POST", "/api/v1/messages/send", msg(map[string]any{"draftId": draft, "bodyText": "Version 1", "sendAt": tomorrow}))
	first := decode[struct {
		ID            int64
		Status        string
		NextAttemptAt int64
	}](t, b)
	if resp.StatusCode != 202 || first.Status != "scheduled" || first.NextAttemptAt != tomorrow {
		t.Fatalf("schedule: %d %s", resp.StatusCode, b)
	}
	time.Sleep(1500 * time.Millisecond)
	if n := len(e.smtp.Received()); n != 0 {
		t.Fatalf("scheduled message sent too early (%d)", n)
	}
	soon := time.Now().Add(2 * time.Second)
	if resp, b := c.do("POST", "/api/v1/messages/send", msg(map[string]any{"draftId": draft, "bodyText": "Version 2", "sendAt": soon.Unix()})); resp.StatusCode != 202 {
		t.Fatalf("reschedule: %d %s", resp.StatusCode, b)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(e.smtp.Received()) == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond)
	rec := e.smtp.Received()
	if len(rec) != 1 || !strings.Contains(string(rec[0].Data), "Version 2") {
		t.Fatalf("want only the second version, got %d messages", len(rec))
	}
	if time.Now().Before(soon) {
		t.Fatal("sent before the scheduled time")
	}
	if !strings.Contains(string(rec[0].Data), "Date: "+soon.Format("Mon, 02 Jan 2006 15:04:05")) {
		t.Fatalf("Date header is not the scheduled time:\n%s", rec[0].Data)
	}
	_, b = c.do("GET", "/api/v1/outbox", nil)
	var canceled bool
	for _, it := range decode[struct {
		Items []struct {
			ID     int64
			Status string
		}
	}](t, b).Items {
		canceled = canceled || (it.ID == first.ID && it.Status == "canceled")
	}
	if !canceled {
		t.Fatalf("first schedule not canceled: %s", b)
	}
}

func TestLabelsOverHTTP(t *testing.T) {
	e := startE2E(t)
	if _, err := e.app.DB.CreateUser(context.Background(), "bob", mustHash(t), false); err != nil {
		t.Fatal(err)
	}
	c := e.client()
	c.login("admin", adminPassword)
	bob := e.client()
	bob.login("bob", "mallory-password-1")

	now := time.Now()
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("bob@test", "alice@test", "Devis", "corps", now.Add(-time.Hour)))
	// Tagged "travail" by another client (Thunderbird gives this keyword to a tag named "Travail").
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("eve@test", "alice@test", "Réunion", "corps", now), imap.Flag("travail"))
	e.addAccount(c)
	items := e.waitInbox(c, 2)
	devis := int64(items[1]["id"].(float64))

	type label struct {
		ID      int64
		Name    string
		Color   string
		Keyword string
	}
	resp, b := c.do("POST", "/api/v1/labels", map[string]string{"name": "  Travail ", "color": "#2563EB"})
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %s", resp.StatusCode, b)
	}
	work := decode[label](t, b)
	if work.Name != "Travail" || work.Color != "#2563eb" || work.Keyword != "travail" {
		t.Fatalf("created: %+v", work)
	}
	if resp, b := c.do("POST", "/api/v1/labels", map[string]string{"name": "TRAVAIL", "color": "#000000"}); resp.StatusCode != 409 || !strings.Contains(string(b), "label_exists") {
		t.Fatalf("duplicate accepted: %d %s", resp.StatusCode, b)
	}
	for _, bad := range []map[string]string{{"name": "", "color": "#000000"}, {"name": "x", "color": "red"}, {"name": strings.Repeat("a", 41), "color": "#000000"}} {
		if resp, _ := c.do("POST", "/api/v1/labels", bad); resp.StatusCode != 400 {
			t.Errorf("invalid label %v accepted: %d", bad, resp.StatusCode)
		}
	}

	labelView := func(cl *client, id int64) []map[string]any {
		_, b := cl.do("GET", fmt.Sprintf("/api/v1/messages?view=label&labelId=%d", id), nil)
		return decode[struct{ Items []map[string]any }](t, b).Items
	}
	// The message tagged elsewhere already carries the label.
	if got := labelView(c, work.ID); len(got) != 1 || got[0]["subject"] != "Réunion" {
		t.Fatalf("label view: %v", got)
	}
	if resp, b := c.do("POST", "/api/v1/messages/actions", map[string]any{"ids": []int64{devis}, "action": "label", "labelId": work.ID}); resp.StatusCode != 200 {
		t.Fatalf("label: %d %s", resp.StatusCode, b)
	}
	got := labelView(c, work.ID)
	if len(got) != 2 || fmt.Sprint(got[1]["keywords"]) != "[travail]" {
		t.Fatalf("after label: %v", got)
	}

	// Bob cannot see, change, use or delete the admin's label.
	path := fmt.Sprintf("/api/v1/labels/%d", work.ID)
	if _, b := bob.do("GET", "/api/v1/labels", nil); len(decode[struct{ Items []label }](t, b).Items) != 0 {
		t.Fatalf("bob sees: %s", b)
	}
	if resp, _ := bob.do("PUT", path, map[string]string{"name": "x", "color": "#000000"}); resp.StatusCode != 404 {
		t.Fatalf("bob renamed: %d", resp.StatusCode)
	}
	if resp, _ := bob.do("GET", fmt.Sprintf("/api/v1/messages?view=label&labelId=%d", work.ID), nil); resp.StatusCode != 404 {
		t.Fatalf("bob listed: %d", resp.StatusCode)
	}
	if resp, _ := bob.do("DELETE", path, nil); resp.StatusCode != 404 {
		t.Fatalf("bob deleted: %d", resp.StatusCode)
	}

	// Renaming keeps the messages labelled.
	if resp, b := c.do("PUT", path, map[string]string{"name": "Boulot", "color": "#16a34a"}); resp.StatusCode != 200 || decode[label](t, b).Keyword != "travail" {
		t.Fatalf("rename: %d %s", resp.StatusCode, b)
	}
	if got := labelView(c, work.ID); len(got) != 2 {
		t.Fatalf("after rename: %v", got)
	}
	if resp, b := c.do("POST", "/api/v1/messages/actions", map[string]any{"ids": []int64{devis}, "action": "unlabel", "labelId": work.ID}); resp.StatusCode != 200 {
		t.Fatalf("unlabel: %d %s", resp.StatusCode, b)
	}
	if got := labelView(c, work.ID); len(got) != 1 {
		t.Fatalf("after unlabel: %v", got)
	}

	// Deleting the label takes the keyword off the messages.
	if resp, b := c.do("DELETE", path, nil); resp.StatusCode != 200 || !strings.Contains(string(b), `"failed":0`) {
		t.Fatalf("delete: %d %s", resp.StatusCode, b)
	}
	_, b = c.do("GET", "/api/v1/messages?view=unified", nil)
	if strings.Contains(string(b), "travail") {
		t.Fatalf("keyword left on messages: %s", b)
	}
}

// Outlook / Microsoft 365 refuse new IMAP keywords: the label is then kept in
// LightMail only. It shows on the message and in the label view, survives
// synchronisation (which rewrites the server's keywords) and can be taken off.
func TestLabelOnServerWithoutKeywords(t *testing.T) {
	e := startE2E(t)
	e.imap.NoKeywords.Store(true)
	c := e.client()
	c.login("admin", adminPassword)
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("bob@test", "alice@test", "Devis", "corps", time.Now()))
	acc := e.addAccount(c)
	id := int64(e.waitInbox(c, 1)[0]["id"].(float64))

	_, b := c.do("POST", "/api/v1/labels", map[string]string{"name": "Travail", "color": "#2563eb"})
	label := decode[struct{ ID int64 }](t, b)
	resp, b := c.do("POST", "/api/v1/messages/actions", map[string]any{"ids": []int64{id}, "action": "label", "labelId": label.ID})
	if resp.StatusCode != 200 {
		t.Fatalf("label: %d %s", resp.StatusCode, b)
	}
	if got := decode[struct{ OK []int64 }](t, b); len(got.OK) != 1 {
		t.Fatalf("label response: %s", b)
	}
	view := fmt.Sprintf("/api/v1/messages?view=label&labelId=%d", label.ID)
	labelled := func() []map[string]any {
		_, b := c.do("GET", view, nil)
		return decode[struct{ Items []map[string]any }](t, b).Items
	}
	if items := labelled(); len(items) != 1 || fmt.Sprint(items[0]["keywords"]) != "[travail]" {
		t.Fatalf("label view: %v", items)
	}

	// A synchronisation does not take the local label off.
	e.imap.Deliver("alice@test", "INBOX", testmail.Message("bob@test", "alice@test", "Relance", "corps", time.Now().Add(time.Second)))
	c.do("POST", fmt.Sprintf("/api/v1/accounts/%d/sync", int64(acc["id"].(float64))), nil)
	e.waitInbox(c, 2)
	if items := labelled(); len(items) != 1 {
		t.Fatalf("label lost after sync: %v", items)
	}

	resp, b = c.do("POST", "/api/v1/messages/actions", map[string]any{"ids": []int64{id}, "action": "unlabel", "labelId": label.ID})
	if resp.StatusCode != 200 {
		t.Fatalf("unlabel: %d %s", resp.StatusCode, b)
	}
	if items := labelled(); len(items) != 0 {
		t.Fatalf("still labelled: %v", items)
	}
}

func TestUploadQuotaOverHTTP(t *testing.T) {
	e := startE2E(t)
	e.app.Cfg.MaxUserUploadBytes = 2 << 20 // two attachments of the 1 MB maximum
	c := e.client()
	c.login("admin", adminPassword)
	file := bytes.Repeat([]byte("x"), 1<<20)

	first := c.upload("a.bin", file)
	c.upload("b.bin", file)
	resp := c.uploadRaw("c.bin", []byte("one byte too many"))
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge || !strings.Contains(string(b), "upload_quota") {
		t.Fatalf("over quota: %d %s", resp.StatusCode, b)
	}

	// Deleting an upload frees its room.
	if resp, b := c.do("DELETE", "/api/v1/uploads/"+first["id"].(string), nil); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete upload: %d %s", resp.StatusCode, b)
	}
	c.upload("c.bin", []byte("fits again"))

	// Stale uploads no draft uses are freed when the quota is reached.
	if _, err := e.app.DB.W.Exec(`UPDATE uploads SET created_at=created_at-7200`); err != nil {
		t.Fatal(err)
	}
	c.upload("d.bin", file)
	c.upload("e.bin", file)
}

// openStream opens the event stream of c and returns a channel closed when
// the server ends it.
func (c *client) openStream() <-chan struct{} {
	c.e.t.Helper()
	req, _ := http.NewRequest("GET", c.e.srv.URL+"/api/v1/events", nil)
	resp, err := c.http.Do(req)
	if err != nil {
		c.e.t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		c.e.t.Fatalf("event stream: %d", resp.StatusCode)
	}
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
	}()
	c.e.t.Cleanup(func() { resp.Body.Close() })
	return ended
}

func waitEnded(t *testing.T, ended <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: event stream still open", what)
	}
}

func stillOpen(t *testing.T, ended <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ended:
		t.Fatalf("%s: event stream ended", what)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestEventStreamEndsWithSession(t *testing.T) {
	e := startE2E(t)
	a, b := e.client(), e.client()
	a.login("admin", adminPassword)
	b.login("admin", adminPassword)

	// Revoking b's session from a ends b's stream only.
	sa, sb := a.openStream(), b.openStream()
	_, body := b.do("GET", "/api/v1/auth/sessions", nil)
	var target string
	for _, s := range decode[struct {
		Items []struct {
			ID      string
			Current bool
		}
	}](t, body).Items {
		if s.Current {
			target = s.ID
		}
	}
	if resp, _ := a.do("DELETE", "/api/v1/auth/sessions/"+target, nil); resp.StatusCode != 204 {
		t.Fatalf("revoke: %d", resp.StatusCode)
	}
	waitEnded(t, sb, "revoked session")
	stillOpen(t, sa, "revoking another session")

	// A password change ends the streams of the other sessions.
	b.login("admin", adminPassword)
	sb = b.openStream()
	if resp, body := a.do("POST", "/api/v1/auth/password", map[string]string{"current": adminPassword, "new": "a-new-admin-password"}); resp.StatusCode != 204 {
		t.Fatalf("change password: %d %s", resp.StatusCode, body)
	}
	waitEnded(t, sb, "password change")
	stillOpen(t, sa, "password change, current session")

	// Logging out ends the session's own stream.
	if resp, _ := a.do("POST", "/api/v1/auth/logout", nil); resp.StatusCode != 204 {
		t.Fatalf("logout: %d", resp.StatusCode)
	}
	waitEnded(t, sa, "logout")
}

func TestPasswordChangeRateLimited(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	c.login("admin", adminPassword)
	wrong := map[string]string{"current": "not-the-password", "new": "a-new-admin-password"}
	for i := range 6 {
		if resp, b := c.do("POST", "/api/v1/auth/password", wrong); resp.StatusCode != http.StatusForbidden {
			t.Fatalf("attempt %d: %d %s", i+1, resp.StatusCode, b)
		}
	}
	resp, b := c.do("POST", "/api/v1/auth/password", map[string]string{"current": adminPassword, "new": "a-new-admin-password"})
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" || !strings.Contains(string(b), "locked") {
		t.Fatalf("after 6 failures: %d %q %s", resp.StatusCode, resp.Header.Get("Retry-After"), b)
	}
	// The session itself stays valid.
	if resp, _ := c.do("GET", "/api/v1/settings", nil); resp.StatusCode != 200 {
		t.Fatalf("session after lockout: %d", resp.StatusCode)
	}
}

func TestTrustedDeviceCookie(t *testing.T) {
	e := startE2E(t)
	owner := e.client()
	resp := owner.login("admin", adminPassword)
	var dev *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == "lm_device" {
			dev = ck
		}
	}
	if dev == nil || !dev.HttpOnly || dev.Path != "/api/v1/auth/login" || dev.SameSite != http.SameSiteStrictMode {
		t.Fatalf("device cookie: %+v", dev)
	}
	owner.do("POST", "/api/v1/auth/logout", nil)

	// An attacker locks the admin username.
	attacker := e.client()
	for range 6 {
		attacker.login("admin", "guess-guess-guess")
	}
	if resp := attacker.login("admin", adminPassword); resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("new browser during the attack: %d, want 429", resp.StatusCode)
	}
	// The owner's browser (same IP here) still signs in.
	if resp := owner.login("admin", adminPassword); resp.StatusCode != 200 {
		t.Fatalf("trusted browser during the attack: %d", resp.StatusCode)
	}
}

func TestOutboundConnectionPolicy(t *testing.T) {
	e := startE2E(t)
	// BLOCK_PRIVATE_NETWORKS=admins (the default outside tests).
	e.app.API.Accounts.Policy.BlockPrivate = true
	e.app.API.Accounts.AdminsReachPrivate = true

	admin := e.client()
	admin.login("admin", adminPassword)
	if resp, b := admin.do("POST", "/api/v1/users", map[string]any{"username": "bob", "password": "bob-Secret-Pass-1", "confirmPassword": adminPassword}); resp.StatusCode != 201 {
		t.Fatalf("create bob: %d %s", resp.StatusCode, b)
	}
	bob := e.client()
	bob.login("bob", "bob-Secret-Pass-1")
	local := func(c *client, port int, security string) (*http.Response, map[string]any) {
		resp, b := c.do("POST", "/api/v1/accounts/test", map[string]any{
			"provider": "custom", "email": "x@test", "username": "x@test", "password": "whatever-pass",
			"imap": map[string]any{"host": "127.0.0.1", "port": port, "security": security},
			"smtp": map[string]any{"host": "127.0.0.1", "port": port, "security": security},
		})
		var m map[string]any
		json.Unmarshal(b, &m)
		return resp, m
	}

	// An ordinary user cannot make the server connect to its own network...
	if _, r := local(bob, e.imap.Port, "tls"); !strings.Contains(fmt.Sprint(r["imapError"]), "blocked by the server policy") {
		t.Fatalf("non-admin reached a private address: %v", r)
	}
	// ...an administrator can (LAN server, Proton Mail Bridge).
	e.addAccount(admin)

	// Whatever answers on a port, its bytes are not shown back.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Write([]byte("HTTP/1.1 400 Bad Request\r\nServer: internal-admin-panel/2.1\r\n\r\n"))
			conn.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	for _, sec := range []string{"starttls", "tls"} {
		_, r := local(admin, port, sec)
		if s := fmt.Sprint(r); strings.Contains(s, "internal-admin-panel") || strings.Contains(s, "HTTP/1.1") || r["imapOk"] == true {
			t.Fatalf("%s: service response leaked: %s", sec, s)
		}
	}
	// The mail libraries quote the first line the service sent.
	if !strings.Contains(e.logs.String(), "HTTP/1.1 400 Bad Request") {
		t.Fatal("the detail must stay available in the logs")
	}

	// Connection tests are rate limited per user.
	limited := false
	for range 12 {
		if resp, _ := local(bob, e.imap.Port, "tls"); resp.StatusCode == http.StatusTooManyRequests {
			limited = resp.Header.Get("Retry-After") != ""
			break
		}
	}
	if !limited {
		t.Fatal("connection tests are not rate limited")
	}
	if resp, _ := local(admin, port, "tls"); resp.StatusCode != 200 {
		t.Fatalf("the budget must be per user: %d", resp.StatusCode)
	}
}

// A stolen session must not be able to send the stored mail password to a
// server of its choosing.
func TestAccountServerChangeNeedsPassword(t *testing.T) {
	e := startE2E(t)
	c := e.client()
	c.login("admin", adminPassword)
	acct := e.addAccount(c)
	path := fmt.Sprintf("/api/v1/accounts/%v", acct["id"])

	// The attacker's server counts the connections it receives.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var hits atomic.Int32
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			hits.Add(1)
			conn.Close()
		}
	}()
	evilPort := ln.Addr().(*net.TCPAddr).Port
	imap := map[string]any{"host": e.imap.Host, "port": e.imap.Port, "security": "tls"}
	smtp := map[string]any{"host": e.smtp.Host, "port": e.smtp.Port, "security": "tls"}
	evil := map[string]any{"host": "127.0.0.1", "port": evilPort, "security": "tls"}

	for name, body := range map[string]map[string]any{
		"other IMAP server": {"imap": evil, "smtp": smtp},
		"other SMTP server": {"imap": imap, "smtp": evil},
		"other CA":          {"imap": imap, "smtp": smtp, "tlsCaPem": "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----"},
	} {
		resp, b := c.do("PATCH", path, body)
		if resp.StatusCode != 400 || !strings.Contains(string(b), "password_required") {
			t.Fatalf("%s without the password: %d %s", name, resp.StatusCode, b)
		}
	}
	// Saving the same servers (the settings form always sends them) and
	// switching TLS mode on the same host stay possible without it.
	if resp, b := c.do("PATCH", path, map[string]any{"imap": imap, "smtp": smtp, "username": "alice@test", "tlsCaPem": e.cert.CAPEM}); resp.StatusCode != 200 {
		t.Fatalf("unchanged servers: %d %s", resp.StatusCode, b)
	}
	// With the password typed again the new server is tested with that
	// password, never with the stored one; here the test fails and nothing
	// is saved.
	if resp, b := c.do("PATCH", path, map[string]any{"imap": evil, "smtp": smtp, "password": "typed-by-the-user"}); resp.StatusCode != 422 {
		t.Fatalf("with password: %d %s", resp.StatusCode, b)
	}
	time.Sleep(200 * time.Millisecond)
	if hits.Load() != 1 {
		t.Fatalf("attacker server contacted %d times, want 1 (the test with the typed password)", hits.Load())
	}
	_, b := c.do("GET", path, nil)
	if got := decode[map[string]any](t, b); fmt.Sprint(got["imap"]) != fmt.Sprint(map[string]any{"host": e.imap.Host, "port": float64(e.imap.Port), "security": "tls"}) {
		t.Fatalf("account changed: %v", got["imap"])
	}
	if !strings.Contains(e.logs.String(), "account servers changed") {
		t.Fatal("server change not logged")
	}
}

// User administration asks the administrator's password again: a stolen
// administrator session cannot plant another administrator or delete users.
func TestUserAdministrationNeedsPassword(t *testing.T) {
	e := startE2E(t)
	admin := e.client()
	admin.login("admin", adminPassword)
	bob, err := e.app.DB.CreateUser(context.Background(), "bob", mustHash(t), false)
	if err != nil {
		t.Fatal(err)
	}
	bobPath := fmt.Sprintf("/api/v1/users/%d", bob.ID)
	isAdmin := func(name string) (found, admin bool) {
		users, _ := e.app.DB.ListUsers(context.Background())
		for _, u := range users {
			if u.Username == name {
				return true, u.IsAdmin
			}
		}
		return false, false
	}

	attempts := []struct {
		name, method, path string
		body               map[string]any
	}{
		{"create", "POST", "/api/v1/users", map[string]any{"username": "mallory", "password": "mallory-Secret-1", "isAdmin": true}},
		{"promote", "PATCH", bobPath, map[string]any{"isAdmin": true}},
		{"delete", "DELETE", bobPath, map[string]any{}},
	}
	for _, a := range attempts {
		// No password: refused without counting an attempt.
		if resp, b := admin.do(a.method, a.path, a.body); resp.StatusCode != 400 || !strings.Contains(string(b), "confirm_required") {
			t.Fatalf("%s without password: %d %s", a.name, resp.StatusCode, b)
		}
		wrong := map[string]any{"confirmPassword": "not-the-password"}
		for k, v := range a.body {
			wrong[k] = v
		}
		if resp, b := admin.do(a.method, a.path, wrong); resp.StatusCode != 403 || !strings.Contains(string(b), "invalid_credentials") {
			t.Fatalf("%s with a wrong password: %d %s", a.name, resp.StatusCode, b)
		}
	}
	if found, _ := isAdmin("mallory"); found {
		t.Fatal("user created without the password")
	}
	if found, adm := isAdmin("bob"); !found || adm {
		t.Fatalf("bob changed without the password: found=%v admin=%v", found, adm)
	}
	if !strings.Contains(e.logs.String(), "administration refused: wrong password") {
		t.Fatal("refusal not logged")
	}

	// The wrong guesses share the re-confirmation lockout: after a few more,
	// even the right password is refused for a while.
	locked := false
	for range 10 {
		resp, _ := admin.do("PATCH", bobPath, map[string]any{"isAdmin": true, "confirmPassword": "still-wrong"})
		if resp.StatusCode == 429 {
			locked = true
			break
		}
	}
	if !locked {
		t.Fatal("no lockout after repeated wrong passwords")
	}
	if resp, _ := admin.do("PATCH", bobPath, map[string]any{"isAdmin": true, "confirmPassword": adminPassword}); resp.StatusCode != 429 {
		t.Fatalf("right password accepted while locked: %d", resp.StatusCode)
	}
	// Login lockouts are separate: the administrator can still sign in.
	if resp := e.client().login("admin", adminPassword); resp.StatusCode != 200 {
		t.Fatalf("login blocked by the re-confirmation lockout: %d", resp.StatusCode)
	}
}
