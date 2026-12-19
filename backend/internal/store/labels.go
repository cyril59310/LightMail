package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Label is a named, coloured tag of a user. Messages carry it as the IMAP
// keyword Keyword, stored on the mail server; Keyword never changes once the
// label exists, so renaming a label does not touch any message.
type Label struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"-"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Keyword   string `json:"keyword"`
	// Protected keeps the messages carrying the label out of bulk deletions.
	Protected bool  `json:"protected"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// MaxLabels bounds the labels of one user.
const MaxLabels = 200

// ErrLabelLimit is returned when the user has too many labels.
var ErrLabelLimit = errors.New("too many labels")

const labelCols = `id,user_id,name,color,keyword,protected,created_at,updated_at`

func scanLabel(s scanner) (*Label, error) {
	var l Label
	err := s.Scan(&l.ID, &l.UserID, &l.Name, &l.Color, &l.Keyword, &l.Protected, &l.CreatedAt, &l.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &l, err
}

// Labels lists the user's labels sorted by name.
func (db *DB) Labels(ctx context.Context, userID int64) ([]*Label, error) {
	rows, err := db.R.QueryContext(ctx, `SELECT `+labelCols+` FROM labels WHERE user_id=? ORDER BY name COLLATE NOCASE`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Label{}
	for rows.Next() {
		l, err := scanLabel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Label returns one label of the user.
func (db *DB) Label(ctx context.Context, userID, id int64) (*Label, error) {
	return scanLabel(db.R.QueryRowContext(ctx, `SELECT `+labelCols+` FROM labels WHERE id=? AND user_id=?`, id, userID))
}

// CreateLabel adds a label and picks its keyword from the name;
// ErrConflict if the user already has a label of that name.
func (db *DB) CreateLabel(ctx context.Context, l *Label) error {
	var n int
	if err := db.W.QueryRowContext(ctx, `SELECT COUNT(*) FROM labels WHERE user_id=?`, l.UserID).Scan(&n); err != nil {
		return err
	}
	if n >= MaxLabels {
		return ErrLabelLimit
	}
	rows, err := db.W.QueryContext(ctx, `SELECT lower(keyword) FROM labels WHERE user_id=?`, l.UserID)
	if err != nil {
		return err
	}
	used := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		used[k] = true
	}
	rows.Close()
	l.Keyword = LabelKeyword(l.Name, used)
	t := now()
	res, err := db.W.ExecContext(ctx, `INSERT INTO labels(user_id,name,color,keyword,protected,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		l.UserID, l.Name, l.Color, l.Keyword, l.Protected, t, t)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrConflict
		}
		return err
	}
	l.ID, _ = res.LastInsertId()
	l.CreatedAt, l.UpdatedAt = t, t
	return nil
}

// UpdateLabel renames, recolours or (un)protects a label of the user (the keyword stays).
func (db *DB) UpdateLabel(ctx context.Context, l *Label) error {
	t := now()
	res, err := db.W.ExecContext(ctx, `UPDATE labels SET name=?, color=?, protected=?, updated_at=? WHERE id=? AND user_id=?`, l.Name, l.Color, l.Protected, t, l.ID, l.UserID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrConflict
		}
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteLabel removes a label of the user. Messages keep the keyword until
// the caller removes it from them.
func (db *DB) DeleteLabel(ctx context.Context, userID, id int64) error {
	res, err := db.W.ExecContext(ctx, `DELETE FROM labels WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// reservedKeywords have a meaning for mail servers or other clients
// (spam training, Thunderbird's default tags): a label never takes them.
var reservedKeywords = map[string]bool{
	"junk": true, "notjunk": true, "nonjunk": true, "phishing": true, "forwarded": true, "mdnsent": true,
}

// LabelKeyword derives an IMAP keyword from a label name: lowercase ASCII
// letters, digits, "-" and "_", accents removed, at most 40 characters,
// and not in used (lowercase keywords already taken). The result matches
// the keyword Thunderbird gives to a tag of the same plain-ASCII name.
func LabelKeyword(name string, used map[string]bool) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(name) {
		if sb.Len() >= 40 {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			sb.WriteRune(r)
		case r == ' ' || r == '.' || r == '/':
			sb.WriteByte('_')
		default:
			if a, ok := unaccent[r]; ok {
				sb.WriteString(a)
			}
		}
	}
	base := strings.Trim(sb.String(), "_-")
	if base == "" {
		base = "label"
	}
	kw := base
	for i := 2; used[kw] || reservedKeywords[kw]; i++ {
		kw = base + "_" + strconv.Itoa(i)
	}
	return kw
}

var unaccent = map[rune]string{
	'à': "a", 'á': "a", 'â': "a", 'ä': "a", 'ã': "a", 'å': "a", 'æ': "ae",
	'ç': "c", 'é': "e", 'è': "e", 'ê': "e", 'ë': "e",
	'î': "i", 'ï': "i", 'í': "i", 'ì': "i", 'ñ': "n",
	'ô': "o", 'ö': "o", 'ó': "o", 'ò': "o", 'õ': "o", 'ø': "o", 'œ': "oe",
	'ù': "u", 'û': "u", 'ü': "u", 'ú': "u", 'ÿ': "y", 'ý': "y", 'ß': "ss",
}

// HasKeyword reports whether a space-separated keyword list holds kw
// (IMAP keywords are case-insensitive).
func HasKeyword(list, kw string) bool {
	for _, k := range strings.Fields(list) {
		if strings.EqualFold(k, kw) {
			return true
		}
	}
	return false
}

// SetMessageKeyword adds or removes one keyword in the local copy of a
// message: the server's keywords, or with local the keywords kept in
// LightMail only (servers that cannot store them).
func (db *DB) SetMessageKeyword(ctx context.Context, id int64, kw string, add, local bool) error {
	col := "keywords"
	if local {
		col = "local_keywords"
	}
	var list string
	if err := db.W.QueryRowContext(ctx, `SELECT `+col+` FROM messages WHERE id=?`, id).Scan(&list); err != nil {
		return notFound(err)
	}
	kws := slices.DeleteFunc(strings.Fields(list), func(k string) bool { return strings.EqualFold(k, kw) })
	if add {
		kws = append(kws, kw)
	}
	slices.Sort(kws)
	_, err := db.W.ExecContext(ctx, `UPDATE messages SET `+col+`=? WHERE id=?`, strings.Join(kws, " "), id)
	return err
}

// ProtectedKeywords returns the keywords of the user's protected labels.
func (db *DB) ProtectedKeywords(ctx context.Context, userID int64) ([]string, error) {
	rows, err := db.R.QueryContext(ctx, `SELECT keyword FROM labels WHERE user_id=? AND protected<>0`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// WithoutProtected splits msgs into those carrying none of the protected
// keywords (kept) and the ids of the others (skipped). A keyword counts
// whether it is stored on the server or in LightMail only.
func WithoutProtected(msgs []*Message, protected []string) (kept []*Message, skipped []int64) {
	if len(protected) == 0 {
		return msgs, nil
	}
	for _, m := range msgs {
		if slices.ContainsFunc(protected, func(kw string) bool { return HasKeyword(m.Keywords, kw) || HasKeyword(m.LocalKeywords, kw) }) {
			skipped = append(skipped, m.ID)
		} else {
			kept = append(kept, m)
		}
	}
	return kept, skipped
}

// hasKeywordsCond is the SQL condition "message m carries some keyword",
// which skips most messages before keywordCond.
const hasKeywordsCond = "(m.keywords<>'' OR m.local_keywords<>'')"

// keywordCond is the SQL condition "message m carries the keyword" (on the
// server or locally), with its argument.
func keywordCond(kw string) (string, any) {
	return "instr(' ' || lower(m.keywords) || ' ' || lower(m.local_keywords) || ' ', ?) > 0", " " + strings.ToLower(kw) + " "
}

// MessagesWithKeyword returns, by increasing id, up to limit messages of
// the user that carry kw and whose id is greater than afterID.
func (db *DB) MessagesWithKeyword(ctx context.Context, userID int64, kw string, afterID int64, limit int) ([]*Message, error) {
	cond, arg := keywordCond(kw)
	rows, err := db.R.QueryContext(ctx, `SELECT `+messageCols+` FROM messages m JOIN accounts a ON a.id=m.account_id
		WHERE a.user_id=? AND m.id>? AND `+hasKeywordsCond+` AND `+cond+` ORDER BY m.id LIMIT ?`, userID, afterID, arg, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Message
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
