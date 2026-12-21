package accounts

import (
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
	"testing"

	"lightmail/internal/mailauth"
	"lightmail/internal/netx"
	"lightmail/internal/smtpx"
)

func TestExplainHidesWhatOtherServicesSend(t *testing.T) {
	banner := errors.New("unexpected response: HTTP/1.1 400 Bad Request Server: internal-admin-panel/2.1")
	for _, err := range []error{
		&mailauth.ConnectError{Protocol: "IMAP", Stage: mailauth.StageGreeting, Err: banner},
		&mailauth.ConnectError{Protocol: "IMAP", Stage: mailauth.StageTLS, Err: banner},
		&smtpx.SendError{Stage: "ehlo", Err: &mailauth.ConnectError{Protocol: "SMTP", Stage: mailauth.StageGreeting, Err: banner}},
		fmt.Errorf("wrapped: %w", &mailauth.ConnectError{Protocol: "SMTP", Stage: mailauth.StageConnect, Err: banner}),
	} {
		if msg := Explain(err); strings.Contains(msg, "internal-admin-panel") || strings.Contains(msg, "HTTP/1.1") {
			t.Fatalf("detail leaked: %q", msg)
		}
	}
	if msg := Explain(&mailauth.ConnectError{Protocol: "SMTP", Stage: mailauth.StageGreeting, Err: banner}); !strings.Contains(msg, "SMTP server") {
		t.Fatalf("greeting failure: %q", msg)
	}

	// Certificate names are not quoted either.
	cert := &x509.Certificate{DNSNames: []string{"secret.internal.example"}}
	msg := Explain(&mailauth.ConnectError{Protocol: "IMAP", Stage: mailauth.StageTLS, Err: x509.HostnameError{Certificate: cert, Host: "imap.example.com"}})
	if strings.Contains(msg, "secret.internal") || !strings.Contains(msg, "host name") {
		t.Fatalf("certificate error: %q", msg)
	}

	// Local, known causes keep their precise message.
	if msg := Explain(&mailauth.ConnectError{Protocol: "IMAP", Stage: mailauth.StageConnect, Err: errors.New("dial tcp: lookup x: no such host")}); msg != "unknown host name" {
		t.Fatalf("unknown host: %q", msg)
	}
	if msg := Explain(&mailauth.ConnectError{Protocol: "IMAP", Stage: mailauth.StageConnect, Err: netx.ErrForbiddenDestination}); !strings.Contains(msg, "blocked") {
		t.Fatalf("forbidden: %q", msg)
	}
	// Answers of an identified mail server stay visible (useful to users).
	if msg := Explain(errors.New("550 5.1.1 recipient unknown")); !strings.Contains(msg, "recipient unknown") {
		t.Fatalf("server answer: %q", msg)
	}
}
