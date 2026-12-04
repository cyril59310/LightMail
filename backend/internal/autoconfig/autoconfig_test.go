package autoconfig

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/idna"

	"lightmail/internal/providers"
)

const sampleXML = `<?xml version="1.0" encoding="UTF-8"?>
<clientConfig version="1.1">
  <emailProvider id="example.net">
    <domain>example.net</domain>
    <incomingServer type="pop3">
      <hostname>pop.example.net</hostname><port>995</port><socketType>SSL</socketType>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>imap-plain.example.net</hostname><port>143</port><socketType>plain</socketType>
      <username>%EMAILADDRESS%</username>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>oauth.%EMAILDOMAIN%</hostname><port>993</port><socketType>SSL</socketType>
      <authentication>OAuth2</authentication>
    </incomingServer>
    <incomingServer type="imap">
      <hostname>imap.%EMAILDOMAIN%</hostname><port>993</port><socketType>SSL</socketType>
      <username>%EMAILLOCALPART%</username>
      <authentication>OAuth2</authentication>
      <authentication>password-cleartext</authentication>
    </incomingServer>
    <outgoingServer type="smtp">
      <hostname>smtp.example.net</hostname><port>587</port><socketType>STARTTLS</socketType>
      <username>%EMAILLOCALPART%</username>
    </outgoingServer>
  </emailProvider>
</clientConfig>`

func TestParseConfig(t *testing.T) {
	r, err := ParseConfig([]byte(sampleXML), "Jean.Dupont@Example.net")
	if err != nil {
		t.Fatal(err)
	}
	if r.IMAP != (providers.Endpoint{Host: "imap.example.net", Port: 993, Security: "tls"}) {
		t.Errorf("imap = %+v", r.IMAP)
	}
	if r.SMTP != (providers.Endpoint{Host: "smtp.example.net", Port: 587, Security: "starttls"}) {
		t.Errorf("smtp = %+v", r.SMTP)
	}
	if r.Username != "Jean.Dupont" {
		t.Errorf("username = %q", r.Username)
	}
}

func TestParseConfigRejectsPlainAndBadHosts(t *testing.T) {
	doc := `<clientConfig><emailProvider>
	  <incomingServer type="imap"><hostname>imap.example.net</hostname><socketType>plain</socketType></incomingServer>
	  <outgoingServer type="smtp"><hostname>smtp.example.net</hostname><socketType>SSL</socketType></outgoingServer>
	</emailProvider></clientConfig>`
	if _, err := ParseConfig([]byte(doc), "a@example.net"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("plain IMAP accepted: %v", err)
	}
	doc = `<clientConfig><emailProvider>
	  <incomingServer type="imap"><hostname>evil host/x</hostname><socketType>SSL</socketType></incomingServer>
	  <outgoingServer type="smtp"><hostname>smtp.example.net</hostname><socketType>SSL</socketType></outgoingServer>
	</emailProvider></clientConfig>`
	if _, err := ParseConfig([]byte(doc), "a@example.net"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("invalid host accepted: %v", err)
	}
	if _, err := ParseConfig([]byte("<html></html>"), "a@example.net"); err == nil {
		t.Fatal("non-autoconfig document accepted")
	}
}

func TestParseConfigDefaultPorts(t *testing.T) {
	doc := `<clientConfig><emailProvider>
	  <incomingServer type="imap"><hostname>imap.example.net</hostname><socketType>STARTTLS</socketType></incomingServer>
	  <outgoingServer type="smtp"><hostname>smtp.example.net</hostname><socketType>SSL</socketType></outgoingServer>
	</emailProvider></clientConfig>`
	r, err := ParseConfig([]byte(doc), "a@example.net")
	if err != nil {
		t.Fatal(err)
	}
	if r.IMAP.Port != 143 || r.SMTP.Port != 465 {
		t.Errorf("ports = %d / %d", r.IMAP.Port, r.SMTP.Port)
	}
}

type fakeDNS struct {
	mx  map[string]string
	srv map[string]net.SRV
}

func (f fakeDNS) LookupMX(_ context.Context, name string) ([]*net.MX, error) {
	if h, ok := f.mx[name]; ok {
		return []*net.MX{{Host: h, Pref: 10}}, nil
	}
	return nil, errors.New("no MX")
}

func (f fakeDNS) LookupSRV(_ context.Context, service, proto, name string) (string, []*net.SRV, error) {
	if s, ok := f.srv["_"+service+"._"+proto+"."+name]; ok {
		return "", []*net.SRV{&s}, nil
	}
	return "", nil, errors.New("no SRV")
}

func newTest(docs map[string]string, dns fakeDNS, up map[string]bool) *Discoverer {
	return &Discoverer{
		Resolver: dns,
		Fetch: func(_ context.Context, u string) ([]byte, error) {
			if d, ok := docs[u]; ok {
				return []byte(d), nil
			}
			return nil, errors.New("404")
		},
		Probe: func(_ context.Context, ep providers.Endpoint, _ bool) bool {
			return up[ep.Host+":"+ep.Security]
		},
	}
}

func cfg(imapHost, smtpHost string) string {
	return `<clientConfig><emailProvider>
	  <incomingServer type="imap"><hostname>` + imapHost + `</hostname><port>993</port><socketType>SSL</socketType><username>%EMAILADDRESS%</username></incomingServer>
	  <outgoingServer type="smtp"><hostname>` + smtpHost + `</hostname><port>465</port><socketType>SSL</socketType></outgoingServer>
	</emailProvider></clientConfig>`
}

func TestDiscover(t *testing.T) {
	ctx := context.Background()
	ispURL := "https://autoconfig.example.org/mail/config-v1.1.xml?emailaddress=bob%40example.org"
	cases := []struct {
		name, email string
		d           *Discoverer
		source      string
		provider    string
		imapHost    string
		smtpHost    string
		incomplete  bool
	}{
		{"registry", "bob@gmail.com", newTest(nil, fakeDNS{}, nil), SourceRegistry, "google", "imap.gmail.com", "smtp.gmail.com", false},
		{"isp file beats ispdb", "bob@example.org", newTest(map[string]string{
			ispURL:                       cfg("mail.example.org", "out.example.org"),
			DefaultISPDB + "example.org": cfg("ispdb.example.org", "ispdb.example.org"),
		}, fakeDNS{}, nil), SourceISP, "custom", "mail.example.org", "out.example.org", false},
		{"ispdb", "bob@example.org", newTest(map[string]string{
			DefaultISPDB + "example.org": cfg("imap.example.org", "smtp.example.org"),
		}, fakeDNS{}, nil), SourceISPDB, "custom", "imap.example.org", "smtp.example.org", false},
		{"mx known provider", "bob@example.org", newTest(nil, fakeDNS{mx: map[string]string{"example.org": "aspmx.l.google.com."}}, nil),
			SourceMX, "google", "imap.gmail.com", "smtp.gmail.com", false},
		{"mx microsoft 365", "bob@example.org", newTest(nil, fakeDNS{mx: map[string]string{"example.org": "example-org.mail.protection.outlook.com."}}, nil),
			SourceMX, "microsoft", "outlook.office365.com", "smtp.office365.com", false},
		{"mx ispdb of hosting domain", "bob@example.org", newTest(map[string]string{
			DefaultISPDB + "hoster.net": cfg("ssl0.hoster.net", "ssl0.hoster.net"),
		}, fakeDNS{mx: map[string]string{"example.org": "mx1.mail.hoster.net."}}, nil), SourceMX, "custom", "ssl0.hoster.net", "ssl0.hoster.net", false},
		{"ispdb result maps to registry", "bob@example.org", newTest(map[string]string{
			DefaultISPDB + "example.org": cfg("imap.mail.yahoo.com", "smtp.mail.yahoo.com"),
		}, fakeDNS{}, nil), SourceISPDB, "yahoo", "imap.mail.yahoo.com", "smtp.mail.yahoo.com", false},
		{"srv", "bob@example.org", newTest(nil, fakeDNS{srv: map[string]net.SRV{
			"_imaps._tcp.example.org":      {Target: "mx.example.org.", Port: 993},
			"_submission._tcp.example.org": {Target: "mx.example.org.", Port: 587},
		}}, nil), SourceSRV, "custom", "mx.example.org", "mx.example.org", false},
		{"guess", "bob@example.org", newTest(nil, fakeDNS{}, map[string]bool{
			"mail.example.org:tls": true, "example.org:tls": true, "mail.example.org:starttls": true,
		}), SourceGuess, "custom", "mail.example.org", "mail.example.org", false},
		{"guess imap only", "bob@example.org", newTest(nil, fakeDNS{}, map[string]bool{"imap.example.org:starttls": true}),
			SourceGuess, "custom", "imap.example.org", "smtp.example.org", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r, err := c.d.Discover(ctx, c.email)
			if err != nil {
				t.Fatal(err)
			}
			if r.Source != c.source || r.Provider.ID != c.provider || r.IMAP.Host != c.imapHost || r.SMTP.Host != c.smtpHost || r.Incomplete != c.incomplete {
				t.Errorf("got source=%s provider=%s imap=%s smtp=%s incomplete=%v", r.Source, r.Provider.ID, r.IMAP.Host, r.SMTP.Host, r.Incomplete)
			}
			if r.Username != c.email {
				t.Errorf("username = %q", r.Username)
			}
		})
	}
}

func TestDiscoverErrors(t *testing.T) {
	d := newTest(nil, fakeDNS{}, nil)
	if _, err := d.Discover(context.Background(), "bob@example.org"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
	for _, e := range []string{"", "bob", "@example.org", "bob@localhost", "bob@exa mple.org", "bob@-x.org"} {
		if _, err := d.Discover(context.Background(), e); !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("%q: err = %v", e, err)
		}
	}
}

func TestDiscoverIDN(t *testing.T) {
	domain, _ := idna.Lookup.ToASCII("exemplé.fr")
	d := newTest(map[string]string{DefaultISPDB + domain: cfg("imap."+domain, "smtp."+domain)}, fakeDNS{}, nil)
	r, err := d.Discover(context.Background(), "léa@exemplé.fr")
	if err != nil {
		t.Fatal(err)
	}
	if r.Username != "léa@"+domain || !strings.HasPrefix(domain, "xn--") {
		t.Errorf("username = %q", r.Username)
	}
}

// serve answers one connection with a scripted mail server.
func serve(t *testing.T, script func(r *bufio.Reader, w net.Conn)) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		script(bufio.NewReader(c), c)
	}()
	a := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", a.Port
}

func TestProbeSTARTTLS(t *testing.T) {
	d := &Discoverer{}
	ctx := context.Background()

	host, port := serve(t, func(r *bufio.Reader, w net.Conn) {
		w.Write([]byte("220-mx.example.org ESMTP\r\n220 ready\r\n"))
		if l, _ := r.ReadString('\n'); strings.HasPrefix(l, "EHLO") {
			w.Write([]byte("250-mx.example.org\r\n250-PIPELINING\r\n250 STARTTLS\r\n"))
		}
		r.ReadString('\n')
	})
	if !d.probe(ctx, providers.Endpoint{Host: host, Port: port, Security: "starttls"}, true) {
		t.Error("SMTP STARTTLS server not detected")
	}

	host, port = serve(t, func(r *bufio.Reader, w net.Conn) {
		w.Write([]byte("220 ready\r\n"))
		r.ReadString('\n')
		w.Write([]byte("250-mx.example.org\r\n250 AUTH PLAIN\r\n"))
	})
	if d.probe(ctx, providers.Endpoint{Host: host, Port: port, Security: "starttls"}, true) {
		t.Error("SMTP server without STARTTLS accepted")
	}

	host, port = serve(t, func(r *bufio.Reader, w net.Conn) {
		w.Write([]byte("* OK IMAP ready\r\n"))
		if l, _ := r.ReadString('\n'); strings.HasPrefix(l, "a1 CAPABILITY") {
			w.Write([]byte("* CAPABILITY IMAP4rev1 STARTTLS LOGINDISABLED\r\na1 OK done\r\n"))
		}
		r.ReadString('\n')
	})
	if !d.probe(ctx, providers.Endpoint{Host: host, Port: port, Security: "starttls"}, false) {
		t.Error("IMAP STARTTLS server not detected")
	}

	host, port = serve(t, func(r *bufio.Reader, w net.Conn) {
		w.Write([]byte("SSH-2.0-OpenSSH\r\n"))
	})
	if d.probe(ctx, providers.Endpoint{Host: host, Port: port, Security: "starttls"}, false) {
		t.Error("non-IMAP server accepted")
	}
}

func TestProbeBlockedDestination(t *testing.T) {
	d := &Discoverer{}
	d.Policy.BlockPrivate = true
	host, port := serve(t, func(_ *bufio.Reader, w net.Conn) { w.Write([]byte("* OK\r\n")) })
	if d.probe(context.Background(), providers.Endpoint{Host: host, Port: port, Security: "starttls"}, false) {
		t.Error("private destination reached despite the policy")
	}
}
