package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"lightmail/internal/store"
)

// Labels of the signed-in user. A label is put on messages as an IMAP
// keyword (see store.Label); these handlers manage its name and colour.

type labelInput struct {
	Name  string `json:"name"`
	Color     string `json:"color"`
	Protected bool   `json:"protected"`
}

var labelColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func validLabel(w http.ResponseWriter, in labelInput) (*store.Label, bool) {
	name := strings.Join(strings.Fields(strings.ReplaceAll(in.Name, "\x00", "")), " ")
	if name == "" || utf8.RuneCountInString(name) > 40 {
		badRequest(w, "the name must have between 1 and 40 characters")
		return nil, false
	}
	if !labelColor.MatchString(in.Color) {
		badRequest(w, "the color must be #rrggbb")
		return nil, false
	}
	return &store.Label{Name: name, Color: strings.ToLower(in.Color), Protected: in.Protected}, true
}

func (s *Server) labelError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "label_exists", "a label with this name already exists")
	case errors.Is(err, store.ErrLabelLimit):
		writeError(w, http.StatusConflict, "label_limit", "too many labels")
	default:
		s.fail(w, r, err)
	}
}

func (s *Server) listLabels(w http.ResponseWriter, r *http.Request) {
	list, err := s.DB.Labels(r.Context(), userFrom(r).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) createLabel(w http.ResponseWriter, r *http.Request) {
	var in labelInput
	if !readJSON(w, r, &in, 4<<10) {
		return
	}
	l, ok := validLabel(w, in)
	if !ok {
		return
	}
	l.UserID = userFrom(r).ID
	if err := s.DB.CreateLabel(r.Context(), l); err != nil {
		s.labelError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

func (s *Server) updateLabel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badRequest(w, "invalid label id")
		return
	}
	var in labelInput
	if !readJSON(w, r, &in, 4<<10) {
		return
	}
	l, ok := validLabel(w, in)
	if !ok {
		return
	}
	l.ID, l.UserID = id, userFrom(r).ID
	if err := s.DB.UpdateLabel(r.Context(), l); err != nil {
		s.labelError(w, r, err)
		return
	}
	saved, err := s.DB.Label(r.Context(), l.UserID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// deleteLabel removes the label and takes its keyword off the messages that
// carry it (those synchronised locally). The label is gone even when some
// messages could not be changed on the server: their count is returned.
func (s *Server) deleteLabel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		badRequest(w, "invalid label id")
		return
	}
	u := userFrom(r)
	l, err := s.DB.Label(r.Context(), u.ID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.DB.DeleteLabel(r.Context(), u.ID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	failed := 0
	var after int64
	for {
		msgs, err := s.DB.MessagesWithKeyword(ctx, u.ID, l.Keyword, after, 500)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if len(msgs) == 0 {
			break
		}
		after = msgs[len(msgs)-1].ID
		failed += len(s.Engine.SetKeyword(ctx, u.ID, msgs, l.Keyword, false).Failed)
	}
	writeJSON(w, http.StatusOK, map[string]any{"failed": failed})
}
