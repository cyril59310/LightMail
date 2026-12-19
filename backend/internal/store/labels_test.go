package store

import (
	"context"
	"testing"
)

func TestLabelKeyword(t *testing.T) {
	cases := []struct {
		name string
		used map[string]bool
		want string
	}{
		{"Travail", nil, "travail"},
		{"À faire / Urgent", nil, "a_faire___urgent"},
		{"Été 2026", nil, "ete_2026"},
		{"Travail", map[string]bool{"travail": true, "travail_2": true}, "travail_3"},
		{"Junk", nil, "junk_2"},
		{"日本", nil, "label"},
	}
	for _, c := range cases {
		if got := LabelKeyword(c.name, c.used); got != c.want {
			t.Errorf("LabelKeyword(%q) = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLabels(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	u, a, f := seedAccount(t, db)

	work := &Label{UserID: u.ID, Name: "Travail", Color: "#2563eb"}
	if err := db.CreateLabel(ctx, work); err != nil || work.Keyword != "travail" {
		t.Fatalf("create: %+v %v", work, err)
	}
	if err := db.CreateLabel(ctx, &Label{UserID: u.ID, Name: "travail", Color: "#000000"}); err != ErrConflict {
		t.Fatalf("duplicate name: %v", err)
	}
	// Renaming keeps the keyword, so messages keep their label.
	work.Name = "Boulot"
	if err := db.UpdateLabel(ctx, work); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Label(ctx, u.ID, work.ID); got.Name != "Boulot" || got.Keyword != "travail" {
		t.Fatalf("rename: %+v", got)
	}
	if _, err := db.Label(ctx, u.ID+1, work.ID); err != ErrNotFound {
		t.Fatal("cross-user label")
	}

	db.UpsertMessages(ctx, []*Message{
		{AccountID: a.ID, FolderID: f.ID, UID: 1, Keywords: "$Forwarded Travail", Date: 1, InternalDate: 1},
		{AccountID: a.ID, FolderID: f.ID, UID: 2, Keywords: "travail_2", Date: 2, InternalDate: 2},
		{AccountID: a.ID, FolderID: f.ID, UID: 3, Date: 3, InternalDate: 3},
	})
	list, err := db.ListMessages(ctx, MessageFilter{UserID: u.ID, Keyword: "travail"})
	if err != nil || len(list) != 1 || list[0].UID != 1 {
		t.Fatalf("filter: %v %v", list, err)
	}
	if got := list[0].KeywordList; len(got) != 2 || got[1] != "Travail" {
		t.Fatalf("keyword list: %v", got)
	}

	third := mustMessage(t, db, f.ID, 3)
	if err := db.SetMessageKeyword(ctx, third.ID, "travail", true, false); err != nil {
		t.Fatal(err)
	}
	if err := db.SetMessageKeyword(ctx, list[0].ID, "TRAVAIL", false, false); err != nil {
		t.Fatal(err)
	}
	got, _ := db.MessagesWithKeyword(ctx, u.ID, "travail", 0, 10)
	if len(got) != 1 || got[0].UID != 3 {
		t.Fatalf("after set: %v", got)
	}
	if m := mustMessage(t, db, f.ID, 1); m.Keywords != "$Forwarded" {
		t.Fatalf("removed: %q", m.Keywords)
	}
	if got, _ := db.MessagesWithKeyword(ctx, u.ID+1, "travail", 0, 10); len(got) != 0 {
		t.Fatal("cross-user messages")
	}

	if err := db.DeleteLabel(ctx, u.ID, work.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := db.Labels(ctx, u.ID); len(l) != 0 {
		t.Fatalf("delete: %v", l)
	}
}

func mustMessage(t *testing.T, db *DB, folderID int64, uid uint32) *Message {
	t.Helper()
	list, err := db.ListMessages(context.Background(), MessageFilter{UserID: 1, FolderID: folderID, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		if m.UID == uid {
			return m
		}
	}
	t.Fatalf("no message uid %d", uid)
	return nil
}

func TestProtectedLabels(t *testing.T) {
	db := openTest(t)
	ctx := context.Background()
	u, _, _ := seedAccount(t, db)

	keep := &Label{UserID: u.ID, Name: "Garder", Color: "#16a34a", Protected: true}
	other := &Label{UserID: u.ID, Name: "Autre", Color: "#2563eb"}
	for _, l := range []*Label{keep, other} {
		if err := db.CreateLabel(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	prot, err := db.ProtectedKeywords(ctx, u.ID)
	if err != nil || len(prot) != 1 || prot[0] != "garder" {
		t.Fatalf("protected keywords: %v %v", prot, err)
	}
	msgs := []*Message{{ID: 1, Keywords: "autre"}, {ID: 2, Keywords: "Garder autre"}, {ID: 3}, {ID: 4, LocalKeywords: "garder"}}
	kept, skipped := WithoutProtected(msgs, prot)
	if len(kept) != 2 || kept[0].ID != 1 || kept[1].ID != 3 || len(skipped) != 2 || skipped[0] != 2 || skipped[1] != 4 {
		t.Fatalf("kept %v skipped %v", kept, skipped)
	}

	// Taking the protection off keeps the keyword and empties the list.
	keep.Protected = false
	if err := db.UpdateLabel(ctx, keep); err != nil {
		t.Fatal(err)
	}
	if prot, _ := db.ProtectedKeywords(ctx, u.ID); len(prot) != 0 {
		t.Fatalf("still protected: %v", prot)
	}
	if l, _ := db.Label(ctx, u.ID, keep.ID); l.Protected || l.Keyword != "garder" {
		t.Fatalf("after update: %+v", l)
	}
}
