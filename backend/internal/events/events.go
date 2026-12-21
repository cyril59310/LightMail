// Package events is an in-process publish/subscribe hub used to push
// real-time updates to browsers (Server-Sent Events) and a notifier that
// persists user-facing alerts.
package events

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"lightmail/internal/store"
)

// Event types pushed to clients.
const (
	TypeAccount      = "account"      // account status changed
	TypeFolders      = "folders"      // folder list or counters changed
	TypeMessages     = "messages"     // messages added/changed/removed in a folder
	TypeNewMail      = "newmail"      // new messages arrived in an inbox
	TypeOutbox       = "outbox"       // send queue item changed
	TypeNotification = "notification" // persisted notification
)

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data,omitempty"`
}

// MaxStreamsPerUser bounds the open event streams of one user: a new
// stream beyond it closes the oldest one (a forgotten tab), so a user can
// always connect but cannot pile up connections.
const MaxStreamsPerUser = 16

type subscriber struct {
	ch      chan Event
	session string
	done    chan struct{}
	once    sync.Once
}

func (s *subscriber) disconnect() { s.once.Do(func() { close(s.done) }) }

type Hub struct {
	mu   sync.Mutex
	subs map[int64][]*subscriber // oldest first
}

func NewHub() *Hub { return &Hub{subs: map[int64][]*subscriber{}} }

// Subscribe returns a channel receiving the user's events.
func (h *Hub) Subscribe(userID int64) (<-chan Event, func()) {
	ch, _, cancel := h.SubscribeSession(userID, "")
	return ch, cancel
}

// SubscribeSession is Subscribe for a stream opened by a browser session.
// The done channel is closed when the stream must end: its session was
// revoked (Disconnect) or the user opened too many streams.
func (h *Hub) SubscribeSession(userID int64, session string) (ch <-chan Event, done <-chan struct{}, cancel func()) {
	s := &subscriber{ch: make(chan Event, 64), session: session, done: make(chan struct{})}
	h.mu.Lock()
	list := h.subs[userID]
	for len(list) >= MaxStreamsPerUser {
		list[0].disconnect()
		list = list[1:]
	}
	h.subs[userID] = append(list, s)
	h.mu.Unlock()
	return s.ch, s.done, func() {
		h.mu.Lock()
		h.remove(userID, s)
		h.mu.Unlock()
	}
}

func (h *Hub) remove(userID int64, s *subscriber) {
	list := h.subs[userID]
	for i, x := range list {
		if x == s {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(h.subs, userID)
	} else {
		h.subs[userID] = list
	}
}

// Disconnect ends the user's streams, except those of the session keep
// ("" ends them all). Called when sessions are revoked.
func (h *Hub) Disconnect(userID int64, keep string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.subs[userID] {
		if keep == "" || s.session != keep {
			s.disconnect()
		}
	}
}

// DisconnectSession ends the streams of one session.
func (h *Hub) DisconnectSession(userID int64, session string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.subs[userID] {
		if s.session == session {
			s.disconnect()
		}
	}
}

// Publish delivers ev without blocking: slow subscribers miss events (the
// client resynchronises on reconnect).
func (h *Hub) Publish(userID int64, ev Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, s := range h.subs[userID] {
		select {
		case s.ch <- ev:
		default:
		}
	}
}

func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, s := range h.subs {
		n += len(s)
	}
	return n
}

// Notification kinds.
const (
	KindSyncError     = "sync_error"
	KindAuthError     = "auth_error"
	KindReauth        = "reauth_required"
	KindTokenExpired  = "token_expired"
	KindSendFailed    = "send_failed"
	KindSendAmbiguous = "send_ambiguous"
	KindQuota         = "quota"
	KindNewMail       = "new_mail"
)

// Notifier stores notifications, pushes them and forwards them to an
// optional webhook. No third-party service is required.
type Notifier struct {
	db      *store.DB
	hub     *Hub
	log     *slog.Logger
	webhook string
	client  *http.Client
}

func NewNotifier(db *store.DB, hub *Hub, log *slog.Logger, webhook string) *Notifier {
	return &Notifier{db: db, hub: hub, log: log, webhook: webhook, client: &http.Client{Timeout: 10 * time.Second}}
}

// Notify records a notification unless the user disabled this kind or an
// identical unread one was emitted recently.
func (n *Notifier) Notify(ctx context.Context, userID, accountID int64, kind, title, body string) {
	if settings, err := n.db.Settings(ctx, userID); err == nil && settings["notify."+kind] == "off" {
		return
	}
	if kind != KindNewMail {
		if dup, err := n.db.RecentNotificationExists(ctx, userID, accountID, kind, time.Now().Add(-6*time.Hour).Unix()); err == nil && dup {
			return
		}
	}
	nt := &store.Notification{UserID: userID, AccountID: accountID, Kind: kind, Title: title, Body: body}
	if kind != KindNewMail {
		if err := n.db.AddNotification(ctx, nt); err != nil {
			n.log.Warn("store notification", "err", err)
			return
		}
	} else {
		nt.CreatedAt = time.Now().Unix()
	}
	n.hub.Publish(userID, Event{Type: TypeNotification, Data: nt})
	if n.webhook != "" {
		go n.sendWebhook(nt)
	}
}

func (n *Notifier) sendWebhook(nt *store.Notification) {
	body, _ := json.Marshal(map[string]any{
		"kind": nt.Kind, "title": nt.Title, "body": nt.Body, "accountId": nt.AccountID, "createdAt": nt.CreatedAt,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.webhook, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "LightMail-Webhook")
	resp, err := n.client.Do(req)
	if err != nil {
		n.log.Warn("webhook delivery failed", "err", err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		n.log.Warn("webhook delivery rejected", "status_code", resp.StatusCode)
	}
}
