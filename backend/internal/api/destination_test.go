package api

import (
	"testing"

	"lightmail/internal/store"
)

func TestDestinationChanged(t *testing.T) {
	base := store.Account{IMAPHost: "imap.example.com", IMAPPort: 993, IMAPSecurity: "tls", SMTPHost: "smtp.example.com", SMTPPort: 465, SMTPSecurity: "tls", TLSCAPEM: "CA"}
	cases := []struct {
		name       string
		edit       func(a *store.Account)
		host, dest bool
	}{
		{"nothing", func(a *store.Account) {}, false, false},
		{"host case", func(a *store.Account) { a.IMAPHost = "IMAP.Example.com" }, false, false},
		{"TLS mode", func(a *store.Account) { a.SMTPSecurity, a.IMAPSecurity = "starttls", "starttls" }, false, false},
		{"CA whitespace", func(a *store.Account) { a.TLSCAPEM = " CA\n" }, false, false},
		{"IMAP host", func(a *store.Account) { a.IMAPHost = "evil.example" }, true, true},
		{"SMTP host", func(a *store.Account) { a.SMTPHost = "evil.example" }, true, true},
		{"port", func(a *store.Account) { a.SMTPPort = 587 }, false, true},
		{"CA", func(a *store.Account) { a.TLSCAPEM = "OTHER" }, false, true},
		{"CA removed", func(a *store.Account) { a.TLSCAPEM = "" }, false, true},
	}
	for _, c := range cases {
		after := base
		c.edit(&after)
		if h, d := destinationChanged(&base, &after); h != c.host || d != c.dest {
			t.Errorf("%s: got host=%v dest=%v", c.name, h, d)
		}
	}
}
