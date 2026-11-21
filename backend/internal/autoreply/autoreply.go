// Package autoreply answers new inbox messages automatically while an
// account's automatic reply (vacation responder) is active.
//
// A sender receives at most one reply per Interval. Messages that must never
// be answered (RFC 3834) are skipped whatever the configuration: mailing
// lists, bulk mail, auto-generated messages, delivery reports, messages from
// one of the user's own addresses. Then the user's rules apply:
//
//  1. a sender matching the deny list is never answered;
//  2. a sender matching the allow list is always answered;
//  3. otherwise, with "contacts only" the sender must be in the address
//     book; without it, everyone is answered unless the allow list is not
//     empty (the allow list then restricts the replies to its senders).
package autoreply

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode"

	"lightmail/internal/mime"
	"lightmail/internal/outbox"
	"lightmail/internal/store"
)

// Interval is the minimum time between two replies to the same sender.
const Interval = 4 * 24 * time.Hour

// MaxPatterns bounds each list of sender patterns.
const MaxPatterns = 200

// Service sends the automatic replies.
type Service struct {
	DB     *store.DB
	Outbox *outbox.Service
	Log    *slog.Logger
	// Now can be overridden (tests).
	Now func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// HandleNew is called by the synchroniser with the messages that just
// arrived in the inbox of account a.
func (s *Service) HandleNew(ctx context.Context, a *store.Account, msgs []*store.Message) {
	if len(msgs) == 0 {
		return
	}
	now := s.now()
	r, err := s.DB.AutoReply(ctx, a.ID)
	if err != nil || !r.ActiveAt(now.Unix()) {
		return
	}
	own := map[string]bool{strings.ToLower(a.Email): true}
	if list, err := s.DB.ListAccounts(ctx, a.UserID); err == nil {
		for _, x := range list {
			own[strings.ToLower(x.Email)] = true
		}
	}
	for _, m := range msgs {
		if err := s.reply(ctx, a, r, m, own, now); err != nil {
			s.Log.Warn("automatic reply not sent", "account_id", a.ID, "message_id", m.ID, "err", err)
		}
	}
}

func (s *Service) reply(ctx context.Context, a *store.Account, r *store.AutoReply, m *store.Message, own map[string]bool, now time.Time) error {
	sender := strings.ToLower(strings.TrimSpace(m.From.Addr))
	if sender == "" || m.Automated || m.Draft || own[sender] || isSystemSender(sender) {
		return nil
	}
	// A message received before the period (e.g. moved back to the inbox)
	// is not answered.
	if m.InternalDate < r.StartAt || (r.EndAt != 0 && m.InternalDate >= r.EndAt) {
		return nil
	}
	ok, err := Eligible(r, sender, func() (bool, error) { return s.DB.IsSavedContact(ctx, a.UserID, sender) })
	if err != nil || !ok {
		return err
	}
	claimed, err := s.DB.ClaimAutoReply(ctx, a.ID, sender, now.Add(-Interval).Unix())
	if err != nil || !claimed {
		return err
	}
	subject := strings.TrimSpace(r.Subject)
	if subject == "" {
		subject = mime.ReplySubject(m.Subject)
	}
	out := &mime.Outgoing{
		From:        store.Address{Name: a.FromName(), Addr: a.Email},
		To:          []store.Address{{Name: m.From.Name, Addr: m.From.Addr}},
		Subject:     subject,
		HTML:        r.BodyHTML,
		InReplyTo:   m.MessageID,
		References:  mime.BuildReferences(m.References, m.MessageID),
		AutoReplied: true,
	}
	if _, err := s.Outbox.Enqueue(ctx, a.UserID, a, out, outbox.Meta{Mode: "autoreply", SendAt: now}); err != nil {
		_ = s.DB.ReleaseAutoReply(ctx, a.ID, sender)
		return err
	}
	s.Log.Info("automatic reply queued", "account_id", a.ID, "message_id", m.ID)
	return nil
}

// isSystemSender reports addresses of mail systems (bounces, postmaster).
func isSystemSender(addr string) bool {
	local, _, _ := strings.Cut(addr, "@")
	switch local {
	case "mailer-daemon", "postmaster", "mail-daemon", "mailerdaemon":
		return true
	}
	return false
}

// Eligible applies the user's rules to a sender address. isContact is only
// called when the answer depends on it.
func Eligible(r *store.AutoReply, sender string, isContact func() (bool, error)) (bool, error) {
	if MatchAny(r.Deny, sender) {
		return false, nil
	}
	if MatchAny(r.Allow, sender) {
		return true, nil
	}
	if r.ContactsOnly {
		return isContact()
	}
	return len(r.Allow) == 0, nil
}

// MatchAny reports whether addr matches one of the patterns.
func MatchAny(patterns []string, addr string) bool {
	addr = strings.ToLower(strings.TrimSpace(addr))
	for _, p := range patterns {
		if n, err := NormalizePattern(p); err == nil && glob(n, addr) {
			return true
		}
	}
	return false
}

var ErrInvalidPattern = errors.New("invalid sender pattern")

// NormalizePattern validates a sender pattern and returns its canonical
// form. "*" matches any sequence of characters and "?" one character.
// A pattern without "@" designates a domain: "example.com" and
// "@example.com" both become "*@example.com".
func NormalizePattern(p string) (string, error) {
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "" || len(p) > 320 || strings.Count(p, "@") > 1 {
		return "", ErrInvalidPattern
	}
	for _, c := range p {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			continue
		}
		if !strings.ContainsRune(".-_+@*?=!#$%&'/^`{|}~", c) {
			return "", ErrInvalidPattern
		}
	}
	switch {
	case strings.HasPrefix(p, "@"):
		p = "*" + p
	case !strings.Contains(p, "@"):
		p = "*@" + p
	}
	if p == "*@" || strings.HasSuffix(p, "@") {
		return "", ErrInvalidPattern
	}
	return p, nil
}

// glob matches s against a pattern made of literal runes, "*" and "?".
func glob(pattern, s string) bool {
	p, t := []rune(pattern), []rune(s)
	pi, ti := 0, 0
	star, mark := -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]):
			pi++
			ti++
		case pi < len(p) && p[pi] == '*':
			star, mark = pi, ti
			pi++
		case star >= 0:
			pi = star + 1
			mark++
			ti = mark
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
