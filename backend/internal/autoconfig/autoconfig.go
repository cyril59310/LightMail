// Package autoconfig finds the IMAP and SMTP settings of an email address,
// the way Thunderbird's account wizard does:
//
//  1. the built-in provider registry (domain of the address);
//  2. the configuration file published by the domain
//     (https://autoconfig.<domain>/mail/config-v1.1.xml, then
//     https://<domain>/.well-known/autoconfig/mail/config-v1.1.xml);
//  3. Thunderbird's ISPDB (https://autoconfig.thunderbird.net);
//  4. the MX record: a known host (Google Workspace, Microsoft 365...) or the
//     ISPDB entry of the MX host's domain;
//  5. SRV records (RFC 6186: _imaps, _imap, _submissions, _submission);
//  6. guessing: connecting to imap./smtp./mail.<domain> and the domain on
//     the standard ports.
//
// Every connection goes through netx.Policy (destination filtering) and only
// HTTPS documents are trusted: a configuration fetched over plain HTTP could
// redirect the user's password to another server.
package autoconfig

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"lightmail/internal/netx"
	"lightmail/internal/providers"
)

// Where a configuration was found.
const (
	SourceRegistry = "registry" // built-in provider list
	SourceISP      = "isp"      // file published by the email domain
	SourceISPDB    = "ispdb"    // Thunderbird's ISPDB
	SourceMX       = "mx"       // provider hosting the domain's MX
	SourceSRV      = "srv"      // RFC 6186 DNS records
	SourceGuess    = "guess"    // servers answering on standard names/ports
)

// DefaultISPDB is the base URL of Thunderbird's ISPDB.
const DefaultISPDB = "https://autoconfig.thunderbird.net/v1.1/"

const (
	maxDocument   = 256 << 10
	fetchTimeout  = 10 * time.Second
	probeTimeout  = 8 * time.Second
	globalTimeout = 25 * time.Second
	maxConcurrent = 8
)

var (
	ErrInvalidEmail = errors.New("invalid email address")
	ErrNotFound     = errors.New("no configuration found")
	ErrBusy         = errors.New("too many configuration lookups in progress")
)

// Result is a discovered account configuration.
type Result struct {
	Provider *providers.Provider
	IMAP     providers.Endpoint
	SMTP     providers.Endpoint
	// Username to log in with (the address or its local part).
	Username string
	Source   string
	// Incomplete: no SMTP server was found and SMTP holds a default.
	Incomplete bool
}

// Resolver is the subset of net.Resolver used for DNS lookups.
type Resolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
}

// Discoverer looks up configurations. The zero value with a Policy is ready
// to use; the function fields replace network access in tests.
type Discoverer struct {
	Policy   netx.Policy
	Resolver Resolver // nil: net.DefaultResolver
	// ISPDBURL is the ISPDB base URL ("" = DefaultISPDB, "-" = disabled).
	ISPDBURL string
	// Fetch downloads a configuration document (default: HTTPS GET).
	Fetch func(ctx context.Context, url string) ([]byte, error)
	// Probe reports whether a mail server answers on ep (default: connects).
	Probe func(ctx context.Context, ep providers.Endpoint, smtp bool) bool

	once   sync.Once
	client *http.Client
	sem    chan struct{}
}

type vars struct{ email, local, domain string }

func (v vars) expand(s string) string {
	return strings.NewReplacer("%EMAILADDRESS%", v.email, "%EMAILLOCALPART%", v.local, "%EMAILDOMAIN%", v.domain).Replace(s)
}

// Discover returns the configuration for email, ErrNotFound when nothing
// was found, or ErrInvalidEmail.
func (d *Discoverer) Discover(ctx context.Context, email string) (*Result, error) {
	v, err := parseEmail(email)
	if err != nil {
		return nil, err
	}
	if p := providers.Detect(v.email); p.ID != "custom" {
		return &Result{Provider: p, IMAP: p.IMAP, SMTP: p.SMTP, Username: v.email, Source: SourceRegistry}, nil
	}
	d.once.Do(d.init)
	select {
	case d.sem <- struct{}{}:
		defer func() { <-d.sem }()
	default:
		return nil, ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, globalTimeout)
	defer cancel()

	q := url.QueryEscape(v.email)
	steps := []func(context.Context) *Result{
		func(c context.Context) *Result {
			return d.fromURL(c, "https://autoconfig."+v.domain+"/mail/config-v1.1.xml?emailaddress="+q, v, SourceISP)
		},
		func(c context.Context) *Result {
			return d.fromURL(c, "https://"+v.domain+"/.well-known/autoconfig/mail/config-v1.1.xml?emailaddress="+q, v, SourceISP)
		},
		func(c context.Context) *Result { return d.fromISPDB(c, v.domain, v, SourceISPDB) },
		func(c context.Context) *Result { return d.fromMX(c, v) },
		func(c context.Context) *Result { return d.fromSRV(c, v) },
	}
	if r := firstByPriority(ctx, steps); r != nil {
		return finish(r, v), nil
	}
	if r := d.guess(ctx, v); r != nil {
		return finish(r, v), nil
	}
	return nil, ErrNotFound
}

// firstByPriority runs steps concurrently and returns the result of the
// first step (in slice order) that found something, without waiting for
// lower-priority steps once a higher one has answered.
func firstByPriority(ctx context.Context, steps []func(context.Context) *Result) *Result {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type done struct {
		i int
		r *Result
	}
	ch := make(chan done, len(steps))
	for i, f := range steps {
		go func() { ch <- done{i, f(ctx)} }()
	}
	results := make([]*Result, len(steps))
	finished := make([]bool, len(steps))
	for range steps {
		x := <-ch
		results[x.i], finished[x.i] = x.r, true
		for i := range steps {
			if !finished[i] {
				break
			}
			if results[i] != nil {
				return results[i]
			}
		}
	}
	return nil
}

func finish(r *Result, v vars) *Result {
	if r.Provider == nil {
		r.Provider = providers.ByIMAPHost(r.IMAP.Host)
	}
	if r.Provider == nil {
		r.Provider = providers.Get("custom")
	}
	if r.Username == "" || strings.Contains(r.Username, "%") || len(r.Username) > 320 {
		r.Username = v.email
	}
	return r
}

func parseEmail(email string) (vars, error) {
	email = strings.TrimSpace(email)
	at := strings.LastIndexByte(email, '@')
	if at <= 0 || len(email) > 320 || strings.ContainsAny(email, " \t\r\n<>\"") {
		return vars{}, ErrInvalidEmail
	}
	domain, err := idna.Lookup.ToASCII(strings.TrimSuffix(email[at+1:], "."))
	if err != nil || !validHost(domain) {
		return vars{}, ErrInvalidEmail
	}
	local := email[:at]
	return vars{email: local + "@" + domain, local: local, domain: domain}, nil
}

var hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

func validHost(h string) bool { return len(h) <= 253 && hostRe.MatchString(h) }

func defaultPort(smtp bool, security string) int {
	switch {
	case smtp && security == providers.SecurityTLS:
		return 465
	case smtp:
		return 587
	case security == providers.SecurityTLS:
		return 993
	default:
		return 143
	}
}

// ---- Configuration files (autoconfig / ISPDB) ----

type xmlServer struct {
	Type           string   `xml:"type,attr"`
	Hostname       string   `xml:"hostname"`
	Port           string   `xml:"port"`
	SocketType     string   `xml:"socketType"`
	Username       string   `xml:"username"`
	Authentication []string `xml:"authentication"`
}

type xmlConfig struct {
	XMLName   xml.Name `xml:"clientConfig"`
	Providers []struct {
		Incoming []xmlServer `xml:"incomingServer"`
		Outgoing []xmlServer `xml:"outgoingServer"`
	} `xml:"emailProvider"`
}

// ParseConfig reads a Thunderbird autoconfig document (config-v1.1.xml).
// Unencrypted servers are ignored: LightMail only uses TLS or STARTTLS.
func ParseConfig(data []byte, email string) (*Result, error) {
	v, err := parseEmail(email)
	if err != nil {
		return nil, err
	}
	return parseConfig(data, v)
}

func parseConfig(data []byte, v vars) (*Result, error) {
	var c xmlConfig
	if err := xml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("invalid configuration document: %w", err)
	}
	for _, p := range c.Providers {
		imap, user, ok := pick(p.Incoming, "imap", v)
		if !ok {
			continue
		}
		smtp, _, ok := pick(p.Outgoing, "smtp", v)
		if !ok {
			continue
		}
		return &Result{IMAP: imap, SMTP: smtp, Username: user}, nil
	}
	return nil, ErrNotFound
}

// pick returns the first usable server of the given type, preferring those
// that accept a password (some entries only list OAuth2).
func pick(list []xmlServer, typ string, v vars) (providers.Endpoint, string, bool) {
	for pass := 0; pass < 2; pass++ {
		for _, s := range list {
			if !strings.EqualFold(strings.TrimSpace(s.Type), typ) || (pass == 0 && !passwordAuth(s.Authentication)) {
				continue
			}
			var sec string
			switch strings.ToUpper(strings.TrimSpace(s.SocketType)) {
			case "SSL", "TLS":
				sec = providers.SecurityTLS
			case "STARTTLS":
				sec = providers.SecuritySTARTTLS
			default:
				continue // plain: never send a password unencrypted
			}
			host := strings.ToLower(strings.TrimSuffix(v.expand(strings.TrimSpace(s.Hostname)), "."))
			if !validHost(host) {
				continue
			}
			port, err := strconv.Atoi(strings.TrimSpace(s.Port))
			if err != nil || port <= 0 || port > 65535 {
				port = defaultPort(typ == "smtp", sec)
			}
			return providers.Endpoint{Host: host, Port: port, Security: sec}, v.expand(strings.TrimSpace(s.Username)), true
		}
	}
	return providers.Endpoint{}, "", false
}

func passwordAuth(methods []string) bool {
	if len(methods) == 0 {
		return true
	}
	for _, m := range methods {
		switch strings.ToLower(strings.TrimSpace(m)) {
		case "password-cleartext", "plain":
			return true
		}
	}
	return false
}

func (d *Discoverer) fromURL(ctx context.Context, u string, v vars, source string) *Result {
	data, err := d.fetch(ctx, u)
	if err != nil {
		return nil
	}
	r, err := parseConfig(data, v)
	if err != nil {
		return nil
	}
	r.Source = source
	return r
}

func (d *Discoverer) fromISPDB(ctx context.Context, domain string, v vars, source string) *Result {
	base := d.ISPDBURL
	switch base {
	case "-":
		return nil
	case "":
		base = DefaultISPDB
	}
	return d.fromURL(ctx, strings.TrimSuffix(base, "/")+"/"+url.PathEscape(domain), v, source)
}

func (d *Discoverer) init() {
	d.sem = make(chan struct{}, maxConcurrent)
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			p, err := strconv.Atoi(port)
			if err != nil {
				return nil, err
			}
			return d.Policy.Dial(ctx, host, p)
		},
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: d.Policy.InsecureSkipVerify},
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   probeTimeout,
		ResponseHeaderTimeout: probeTimeout,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	}
	d.client = &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" {
				return errors.New("redirect to a non-HTTPS URL refused")
			}
			return nil
		},
	}
}

func (d *Discoverer) fetch(ctx context.Context, u string) ([]byte, error) {
	if d.Fetch != nil {
		return d.Fetch(ctx, u)
	}
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/xml, text/xml;q=0.9, */*;q=0.1")
	req.Header.Set("User-Agent", "LightMail-autoconfig")
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDocument+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxDocument {
		return nil, errors.New("configuration document too large")
	}
	return data, nil
}

// ---- DNS ----

func (d *Discoverer) resolver() Resolver {
	if d.Resolver != nil {
		return d.Resolver
	}
	return net.DefaultResolver
}

func (d *Discoverer) fromMX(ctx context.Context, v vars) *Result {
	mxs, err := d.resolver().LookupMX(ctx, v.domain)
	if err != nil || len(mxs) == 0 {
		return nil
	}
	host := strings.ToLower(strings.TrimSuffix(mxs[0].Host, "."))
	if !validHost(host) {
		return nil
	}
	if p := providers.DetectMX(host); p != nil {
		return &Result{Provider: p, IMAP: p.IMAP, SMTP: p.SMTP, Username: v.email, Source: SourceMX}
	}
	base, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil || base == v.domain {
		return nil
	}
	if p := providers.Detect("x@" + base); p.ID != "custom" {
		return &Result{Provider: p, IMAP: p.IMAP, SMTP: p.SMTP, Username: v.email, Source: SourceMX}
	}
	return d.fromISPDB(ctx, base, v, SourceMX)
}

func (d *Discoverer) srv(ctx context.Context, service, domain string) (string, int, bool) {
	_, addrs, err := d.resolver().LookupSRV(ctx, service, "tcp", domain)
	if err != nil {
		return "", 0, false
	}
	for _, a := range addrs {
		t := strings.ToLower(strings.TrimSuffix(a.Target, "."))
		if a.Port != 0 && validHost(t) { // "." means "service not offered"
			return t, int(a.Port), true
		}
	}
	return "", 0, false
}

func (d *Discoverer) fromSRV(ctx context.Context, v vars) *Result {
	lookup := func(tlsService, starttlsService string) (providers.Endpoint, bool) {
		if h, p, ok := d.srv(ctx, tlsService, v.domain); ok {
			return providers.Endpoint{Host: h, Port: p, Security: providers.SecurityTLS}, true
		}
		if h, p, ok := d.srv(ctx, starttlsService, v.domain); ok {
			return providers.Endpoint{Host: h, Port: p, Security: providers.SecuritySTARTTLS}, true
		}
		return providers.Endpoint{}, false
	}
	imap, ok := lookup("imaps", "imap")
	if !ok {
		return nil
	}
	smtp, ok := lookup("submissions", "submission")
	if !ok {
		return nil
	}
	return &Result{IMAP: imap, SMTP: smtp, Source: SourceSRV}
}

// ---- Guessing ----

func (d *Discoverer) guess(ctx context.Context, v vars) *Result {
	candidates := func(prefix string, smtp bool) []providers.Endpoint {
		var out []providers.Endpoint
		for _, h := range []string{prefix + "." + v.domain, "mail." + v.domain, v.domain} {
			for _, sec := range []string{providers.SecurityTLS, providers.SecuritySTARTTLS} {
				out = append(out, providers.Endpoint{Host: h, Port: defaultPort(smtp, sec), Security: sec})
			}
		}
		return out
	}
	imapC, smtpC := candidates("imap", false), candidates("smtp", true)
	imapOK, smtpOK := make([]bool, len(imapC)), make([]bool, len(smtpC))
	var wg sync.WaitGroup
	for i, ep := range imapC {
		wg.Go(func() { imapOK[i] = d.probe(ctx, ep, false) })
	}
	for i, ep := range smtpC {
		wg.Go(func() { smtpOK[i] = d.probe(ctx, ep, true) })
	}
	wg.Wait()
	first := func(c []providers.Endpoint, ok []bool) (providers.Endpoint, bool) {
		for i := range c {
			if ok[i] {
				return c[i], true
			}
		}
		return providers.Endpoint{}, false
	}
	imap, ok := first(imapC, imapOK)
	if !ok {
		return nil
	}
	r := &Result{IMAP: imap, Source: SourceGuess}
	if r.SMTP, ok = first(smtpC, smtpOK); !ok {
		r.SMTP, r.Incomplete = smtpC[0], true
	}
	return r
}

func (d *Discoverer) probe(ctx context.Context, ep providers.Endpoint, smtp bool) bool {
	if d.Probe != nil {
		return d.Probe(ctx, ep, smtp)
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	raw, err := d.Policy.Dial(ctx, ep.Host, ep.Port)
	if err != nil {
		return false
	}
	defer raw.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(dl)
	}
	conn := raw
	if ep.Security == providers.SecurityTLS {
		cfg, err := d.Policy.TLSConfig(ep.Host, "")
		if err != nil {
			return false
		}
		tc := tls.Client(raw, cfg)
		if tc.HandshakeContext(ctx) != nil {
			return false
		}
		conn = tc
	}
	r := bufio.NewReaderSize(conn, 4096)
	starttls := ep.Security == providers.SecuritySTARTTLS
	if smtp {
		return probeSMTP(r, conn, starttls)
	}
	return probeIMAP(r, conn, starttls)
}

func readLine(r *bufio.Reader) (string, error) {
	b, err := r.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}

func smtpReply(r *bufio.Reader) (string, []string, bool) {
	var text []string
	for range 100 {
		l, err := readLine(r)
		if err != nil || len(l) < 3 {
			return "", nil, false
		}
		text = append(text, strings.TrimSpace(l[min(4, len(l)):]))
		if len(l) == 3 || l[3] != '-' {
			return l[:3], text, true
		}
	}
	return "", nil, false
}

// probeSMTP checks the greeting and, for STARTTLS, that the extension is
// offered.
func probeSMTP(r *bufio.Reader, w io.Writer, starttls bool) bool {
	if code, _, ok := smtpReply(r); !ok || code != "220" {
		return false
	}
	if !starttls {
		_, _ = io.WriteString(w, "QUIT\r\n")
		return true
	}
	if _, err := io.WriteString(w, "EHLO localhost\r\n"); err != nil {
		return false
	}
	code, lines, ok := smtpReply(r)
	if !ok || code != "250" {
		return false
	}
	_, _ = io.WriteString(w, "QUIT\r\n")
	for _, l := range lines {
		if strings.EqualFold(l, "STARTTLS") {
			return true
		}
	}
	return false
}

func hasSTARTTLS(line string) bool {
	for _, f := range strings.Fields(strings.ToUpper(line)) {
		if strings.Trim(f, "[]") == "STARTTLS" {
			return true
		}
	}
	return false
}

// probeIMAP checks the greeting and, for STARTTLS, the capability.
func probeIMAP(r *bufio.Reader, w io.Writer, starttls bool) bool {
	l, err := readLine(r)
	if err != nil || !strings.HasPrefix(strings.ToUpper(l), "* OK") {
		return false
	}
	if !starttls || hasSTARTTLS(l) {
		_, _ = io.WriteString(w, "a0 LOGOUT\r\n")
		return true
	}
	if _, err := io.WriteString(w, "a1 CAPABILITY\r\n"); err != nil {
		return false
	}
	for range 50 {
		l, err := readLine(r)
		if err != nil {
			return false
		}
		u := strings.ToUpper(l)
		if strings.HasPrefix(u, "* CAPABILITY") && hasSTARTTLS(l) {
			_, _ = io.WriteString(w, "a0 LOGOUT\r\n")
			return true
		}
		if strings.HasPrefix(u, "A1 ") {
			return false
		}
	}
	return false
}
