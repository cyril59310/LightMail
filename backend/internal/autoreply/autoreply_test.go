package autoreply

import (
	"testing"

	"lightmail/internal/store"
)

func TestNormalizePattern(t *testing.T) {
	ok := map[string]string{
		"*@Example.com":   "*@example.com",
		"@example.com":    "*@example.com",
		"example.com":     "*@example.com",
		" no_reply@* ":    "no_reply@*",
		"bob@example.com": "bob@example.com",
		"*@*.example.com": "*@*.example.com",
		"news?@ex.com":    "news?@ex.com",
	}
	for in, want := range ok {
		if got, err := NormalizePattern(in); err != nil || got != want {
			t.Errorf("NormalizePattern(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "a@b@c", "bob@", "a b@c.com", "x<y>@z", "a,b@c", "\"q\"@x"} {
		if _, err := NormalizePattern(bad); err == nil {
			t.Errorf("NormalizePattern(%q) accepted", bad)
		}
	}
}

func TestMatchAny(t *testing.T) {
	cases := []struct {
		pattern, addr string
		want          bool
	}{
		{"*@domaine.com", "alice@domaine.com", true},
		{"*@domaine.com", "alice@sub.domaine.com", false},
		{"*@*.domaine.com", "alice@sub.domaine.com", true},
		{"domaine.com", "Alice@Domaine.COM", true},
		{"no_reply@*", "no_reply@domaine.com", true},
		{"no_reply@*", "xno_reply@domaine.com", false},
		{"no*reply@*", "no-reply@x.org", true},
		{"*reply*@*", "do-not-reply-now@x.org", true},
		{"bob?@x.org", "bob1@x.org", true},
		{"bob?@x.org", "bob@x.org", false},
		{"bob@x.org", "bob@x.org.evil", false},
	}
	for _, c := range cases {
		if got := MatchAny([]string{c.pattern}, c.addr); got != c.want {
			t.Errorf("MatchAny(%q, %q) = %v, want %v", c.pattern, c.addr, got, c.want)
		}
	}
}

func TestEligible(t *testing.T) {
	contact := func(v bool) func() (bool, error) { return func() (bool, error) { return v, nil } }
	cases := []struct {
		name      string
		r         store.AutoReply
		sender    string
		isContact bool
		want      bool
	}{
		{"everyone", store.AutoReply{}, "a@x.com", false, true},
		{"deny wins", store.AutoReply{Deny: []string{"no_reply@*"}, Allow: []string{"*@x.com"}}, "no_reply@x.com", true, false},
		{"allow restricts", store.AutoReply{Allow: []string{"*@x.com"}}, "a@y.com", false, false},
		{"allow matches", store.AutoReply{Allow: []string{"*@x.com"}}, "a@x.com", false, true},
		{"contacts only, contact", store.AutoReply{ContactsOnly: true}, "a@y.com", true, true},
		{"contacts only, stranger", store.AutoReply{ContactsOnly: true}, "a@y.com", false, false},
		{"contacts only + allow", store.AutoReply{ContactsOnly: true, Allow: []string{"*@x.com"}}, "a@x.com", false, true},
		{"contacts only, denied contact", store.AutoReply{ContactsOnly: true, Deny: []string{"y.com"}}, "a@y.com", true, false},
	}
	for _, c := range cases {
		got, _ := Eligible(&c.r, c.sender, contact(c.isContact))
		if got != c.want {
			t.Errorf("%s: Eligible = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSystemSender(t *testing.T) {
	if !isSystemSender("mailer-daemon@x.org") || !isSystemSender("postmaster@x.org") || isSystemSender("bob@x.org") {
		t.Fatal("isSystemSender")
	}
}
