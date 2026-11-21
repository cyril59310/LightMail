package store

import (
	"context"
	"database/sql"
	"errors"
)

// AutoReply is the automatic reply (vacation responder) of one account.
type AutoReply struct {
	AccountID    int64    `json:"accountId"`
	Enabled      bool     `json:"enabled"`
	StartAt      int64    `json:"startAt"` // unix seconds, 0 = immediately
	EndAt        int64    `json:"endAt"`   // unix seconds, 0 = no end
	Subject      string   `json:"subject"`
	BodyHTML     string   `json:"bodyHtml"`
	ContactsOnly bool     `json:"contactsOnly"`
	Allow        []string `json:"allow"` // sender patterns always answered
	Deny         []string `json:"deny"`  // sender patterns never answered
	UpdatedAt    int64    `json:"updatedAt"`
}

// ActiveAt reports whether the reply is enabled and within its period at t.
func (r *AutoReply) ActiveAt(t int64) bool {
	return r.Enabled && t >= r.StartAt && (r.EndAt == 0 || t < r.EndAt)
}

// DefaultAutoReplyDeny is suggested for an account that has never been
// configured: automated senders that never read replies.
var DefaultAutoReplyDeny = []string{"noreply@*", "no-reply@*", "no_reply@*", "donotreply@*", "do-not-reply@*"}

// AutoReply returns the configuration of an account, or a disabled default.
func (db *DB) AutoReply(ctx context.Context, accountID int64) (*AutoReply, error) {
	r := &AutoReply{AccountID: accountID}
	var enabled, contacts int
	var allow, deny string
	err := db.R.QueryRowContext(ctx, `SELECT enabled,start_at,end_at,subject,body_html,contacts_only,allow_json,deny_json,updated_at FROM auto_replies WHERE account_id=?`, accountID).
		Scan(&enabled, &r.StartAt, &r.EndAt, &r.Subject, &r.BodyHTML, &contacts, &allow, &deny, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		r.Allow, r.Deny = []string{}, append([]string(nil), DefaultAutoReplyDeny...)
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	r.Enabled, r.ContactsOnly = enabled == 1, contacts == 1
	_ = jsonUnmarshal(allow, &r.Allow)
	_ = jsonUnmarshal(deny, &r.Deny)
	if r.Allow == nil {
		r.Allow = []string{}
	}
	if r.Deny == nil {
		r.Deny = []string{}
	}
	return r, nil
}

// SaveAutoReply stores the configuration and forgets the senders already
// answered, so that everyone receives the new message.
func (db *DB) SaveAutoReply(ctx context.Context, r *AutoReply) error {
	r.UpdatedAt = now()
	return db.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO auto_replies(account_id,enabled,start_at,end_at,subject,body_html,contacts_only,allow_json,deny_json,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(account_id) DO UPDATE SET enabled=excluded.enabled,start_at=excluded.start_at,end_at=excluded.end_at,subject=excluded.subject,
			body_html=excluded.body_html,contacts_only=excluded.contacts_only,allow_json=excluded.allow_json,deny_json=excluded.deny_json,updated_at=excluded.updated_at`,
			r.AccountID, b2i(r.Enabled), r.StartAt, r.EndAt, r.Subject, r.BodyHTML, b2i(r.ContactsOnly), jsonString(r.Allow), jsonString(r.Deny), r.UpdatedAt); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM auto_reply_log WHERE account_id=?`, r.AccountID)
		return err
	})
}

// ClaimAutoReply records that sender is about to be answered. It returns
// false when the sender was already answered after `since`, so concurrent
// synchronisations never send two replies.
func (db *DB) ClaimAutoReply(ctx context.Context, accountID int64, sender string, since int64) (bool, error) {
	res, err := db.W.ExecContext(ctx, `INSERT INTO auto_reply_log(account_id,sender,sent_at) VALUES(?,?,?)
		ON CONFLICT(account_id,sender) DO UPDATE SET sent_at=excluded.sent_at WHERE auto_reply_log.sent_at < ?`,
		accountID, sender, now(), since)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ReleaseAutoReply forgets a claim whose reply could not be queued.
func (db *DB) ReleaseAutoReply(ctx context.Context, accountID int64, sender string) error {
	_, err := db.W.ExecContext(ctx, `DELETE FROM auto_reply_log WHERE account_id=? AND sender=?`, accountID, sender)
	return err
}

// AutoReplyPeriod is the period of an enabled automatic reply.
type AutoReplyPeriod struct {
	StartAt int64 `json:"startAt"`
	EndAt   int64 `json:"endAt"`
}

// EnabledAutoReplies returns, by account id, the period of the enabled
// automatic replies of the user's accounts that have not ended yet.
func (db *DB) EnabledAutoReplies(ctx context.Context, userID int64) (map[int64]*AutoReplyPeriod, error) {
	rows, err := db.R.QueryContext(ctx, `SELECT r.account_id,r.start_at,r.end_at FROM auto_replies r JOIN accounts a ON a.id=r.account_id
		WHERE a.user_id=? AND r.enabled=1 AND (r.end_at=0 OR r.end_at>?)`, userID, now())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]*AutoReplyPeriod{}
	for rows.Next() {
		var id int64
		p := &AutoReplyPeriod{}
		if err := rows.Scan(&id, &p.StartAt, &p.EndAt); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

// IsSavedContact reports whether addr is in the user's address book.
func (db *DB) IsSavedContact(ctx context.Context, userID int64, addr string) (bool, error) {
	var n int
	err := db.R.QueryRowContext(ctx, `SELECT COUNT(*) FROM contacts WHERE user_id=? AND email=? COLLATE NOCASE`, userID, addr).Scan(&n)
	return n > 0, err
}
