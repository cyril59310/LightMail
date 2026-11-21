package api

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"lightmail/internal/autoreply"
	lmime "lightmail/internal/mime"
	"lightmail/internal/store"
)

// Automatic reply (vacation responder) of one account of the user.

type autoReplyDTO struct {
	*store.AutoReply
	// Active is true when replies are being sent right now.
	Active bool `json:"active"`
}

func autoReplyOut(r *store.AutoReply) autoReplyDTO {
	return autoReplyDTO{AutoReply: r, Active: r.ActiveAt(time.Now().Unix())}
}

type autoReplyInput struct {
	Enabled      bool     `json:"enabled"`
	StartAt      int64    `json:"startAt"`
	EndAt        int64    `json:"endAt"`
	Subject      string   `json:"subject"`
	BodyHTML     string   `json:"bodyHtml"`
	ContactsOnly bool     `json:"contactsOnly"`
	Allow        []string `json:"allow"`
	Deny         []string `json:"deny"`
}

func (s *Server) getAutoReply(w http.ResponseWriter, r *http.Request) {
	a, ok := s.accountParam(w, r)
	if !ok {
		return
	}
	ar, err := s.DB.AutoReply(r.Context(), a.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, autoReplyOut(ar))
}

func (s *Server) putAutoReply(w http.ResponseWriter, r *http.Request) {
	a, ok := s.accountParam(w, r)
	if !ok {
		return
	}
	var in autoReplyInput
	if !readJSON(w, r, &in, 512<<10) {
		return
	}
	ar := &store.AutoReply{AccountID: a.ID, Enabled: in.Enabled, StartAt: in.StartAt, EndAt: in.EndAt, ContactsOnly: in.ContactsOnly, BodyHTML: in.BodyHTML}
	ar.Subject = strings.TrimSpace(strings.Map(func(c rune) rune {
		if c == '\r' || c == '\n' || c == 0 {
			return ' '
		}
		return c
	}, in.Subject))
	switch {
	case utf8.RuneCountInString(ar.Subject) > 300:
		badRequest(w, "subject too long")
		return
	case len(ar.BodyHTML) > 256<<10:
		badRequest(w, "message too long")
		return
	case ar.StartAt < 0 || ar.EndAt < 0 || (ar.EndAt != 0 && ar.EndAt <= ar.StartAt):
		writeError(w, http.StatusBadRequest, "invalid_period", "the end of the period must be after its start")
		return
	case ar.Enabled && strings.TrimSpace(lmime.HTMLToText(ar.BodyHTML)) == "":
		writeError(w, http.StatusBadRequest, "empty_body", "the message of the automatic reply is empty")
		return
	}
	var bad string
	if ar.Allow, bad = normalizePatterns(in.Allow); bad == "" {
		ar.Deny, bad = normalizePatterns(in.Deny)
	}
	if bad != "" {
		writeError(w, http.StatusBadRequest, "invalid_pattern", "invalid sender pattern: "+bad)
		return
	}
	if len(ar.Allow) > autoreply.MaxPatterns || len(ar.Deny) > autoreply.MaxPatterns {
		badRequest(w, "too many sender patterns")
		return
	}
	if err := s.DB.SaveAutoReply(r.Context(), ar); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, autoReplyOut(ar))
}

// normalizePatterns validates and deduplicates sender patterns; it returns
// the first invalid pattern, if any.
func normalizePatterns(in []string) ([]string, string) {
	out := []string{}
	seen := map[string]bool{}
	for _, p := range in {
		if strings.TrimSpace(p) == "" {
			continue
		}
		n, err := autoreply.NormalizePattern(p)
		if err != nil {
			if len(p) > 80 {
				p = p[:80] + "…"
			}
			return nil, p
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, ""
}
