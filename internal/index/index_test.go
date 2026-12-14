package index

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mxcd/mailotron/internal/imapclient"
)

func openTemp(t *testing.T) *Index {
	t.Helper()
	x, err := Open(filepath.Join(t.TempDir(), "idx", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { x.Close() })
	return x
}

func put(t *testing.T, x *Index, folder string, d Doc) {
	t.Helper()
	if err := x.Put(folder, d); err != nil {
		t.Fatal(err)
	}
}

func uidsOf(hits []Hit) []uint32 {
	var out []uint32
	for _, h := range hits {
		out = append(out, h.UID)
	}
	return out
}

func TestSearchRankingAndFilters(t *testing.T) {
	x := openTemp(t)
	if err := x.ResetFolder("INBOX", 7); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 9, 1, 10, 0, 0, 0, time.Local)
	put(t, x, "INBOX", Doc{UID: 1, Subject: "Quellcode Übergabe", From: "Markus Müller <mk@valumedia.de>", Body: "bitte den Code", Date: day})
	put(t, x, "INBOX", Doc{UID: 2, Subject: "Mittagessen", From: "a@b.de", Body: "die Quellcode Übergabe ist kein Thema", Date: day.AddDate(0, 0, 10)})
	put(t, x, "INBOX", Doc{UID: 3, Subject: "Rechnung", From: "c@d.de", Body: "Rechnungsnummer 4711", Date: day})

	hits, err := x.Search(Query{Text: "quellcode ubergabe"})
	if err != nil {
		t.Fatal(err)
	}
	if got := uidsOf(hits); len(got) != 2 || got[0] != 1 {
		t.Fatalf("subject match should rank first, diacritics folded: %v", got)
	}
	if !strings.Contains(hits[1].Snippet, "**Quellcode**") {
		t.Errorf("snippet not highlighted: %q", hits[1].Snippet)
	}

	if got, _ := x.Search(Query{Text: "muller"}); len(got) != 1 || got[0].UID != 1 {
		t.Errorf("sender search without umlaut failed: %v", uidsOf(got))
	}
	if got, _ := x.Search(Query{Text: "mk@valumedia.de"}); len(got) != 1 {
		t.Errorf("address with @ and . must not be FTS syntax: %v", uidsOf(got))
	}
	if got, _ := x.Search(Query{Text: "rechnungs*"}); len(got) != 1 || got[0].UID != 3 {
		t.Errorf("prefix search failed: %v", uidsOf(got))
	}
	if got, _ := x.Search(Query{Text: "quellcode", Since: day.AddDate(0, 0, 5)}); len(got) != 1 || got[0].UID != 2 {
		t.Errorf("--since filter failed: %v", uidsOf(got))
	}
	if got, _ := x.Search(Query{Text: "subject:rechnung OR subject:mittagessen", Raw: true}); len(got) != 2 {
		t.Errorf("raw FTS5 query failed: %v", uidsOf(got))
	}
}

func TestIncrementalMaintenance(t *testing.T) {
	x := openTemp(t)
	_ = x.ResetFolder("INBOX", 1)
	_ = x.ResetFolder("Old", 1)
	put(t, x, "INBOX", Doc{UID: 1, Subject: "alpha", Flags: []string{`\Seen`}})
	put(t, x, "INBOX", Doc{UID: 2, Subject: "beta"})
	put(t, x, "Old", Doc{UID: 1, Subject: "gamma"})

	status, found, err := x.FolderStatus("INBOX")
	if err != nil || !found || status.UIDValidity != 1 {
		t.Fatalf("status = %+v %v %v", status, found, err)
	}
	if uids, err := x.FolderUIDs("INBOX"); err != nil || len(uids) != 2 {
		t.Fatalf("uids = %v %v", uids, err)
	}

	if err := x.SetFlags("INBOX", map[uint32][]string{2: {`\Flagged`}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := x.Search(Query{Text: "beta"}); len(got) != 1 || got[0].Flags[0] != `\Flagged` {
		t.Errorf("flags not updated: %+v", got)
	}

	if err := x.Delete("INBOX", []uint32{1}); err != nil {
		t.Fatal(err)
	}
	if got, _ := x.Search(Query{Text: "alpha"}); len(got) != 0 {
		t.Error("deleted message still searchable")
	}

	n, err := x.PruneFolders(map[string]bool{"INBOX": true})
	if err != nil || n != 1 {
		t.Fatalf("prune = %d, %v", n, err)
	}
	if got, _ := x.Search(Query{Text: "gamma"}); len(got) != 0 {
		t.Error("pruned folder still searchable")
	}

	synced := imapclient.FolderStatus{UIDValidity: 1, UIDNext: 3, Messages: 1, HighestModSeq: 42}
	if err := x.FinishFolderSync("INBOX", synced); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := x.FolderStatus("INBOX"); got != synced {
		t.Errorf("recorded status = %+v, want %+v", got, synced)
	}

	if err := x.ResetFolder("INBOX", 2); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := x.FolderStatus("INBOX"); got != (imapclient.FolderStatus{UIDValidity: 2}) {
		t.Errorf("reset kept the old status: %+v", got)
	}
	if uids, _ := x.FolderUIDs("INBOX"); len(uids) != 0 {
		t.Errorf("reset kept messages: %v", uids)
	}

	st, err := x.Status("")
	if err != nil || st.Folders != 1 || st.Messages != 0 {
		t.Errorf("status = %+v, %v", st, err)
	}
}

func TestMigrateV1KeepsMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	v1 := strings.Replace(schema, `	uid_validity   INTEGER NOT NULL,
	uid_next       INTEGER NOT NULL DEFAULT 0,
	messages       INTEGER NOT NULL DEFAULT 0,
	highest_modseq INTEGER NOT NULL DEFAULT 0`, `	uid_validity   INTEGER NOT NULL`, 1)
	if v1 == schema {
		t.Fatal("test does not reproduce the v1 folders table")
	}
	if _, err := db.Exec(v1 + `PRAGMA user_version = 1;
		INSERT INTO folders (name, uid_validity) VALUES ('INBOX', 7);`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	x, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	if got, found, err := x.FolderStatus("INBOX"); err != nil || !found || got != (imapclient.FolderStatus{UIDValidity: 7}) {
		t.Fatalf("after upgrade: %+v %v %v", got, found, err)
	}
}

func TestSafeMatch(t *testing.T) {
	cases := map[string]string{
		"hello world":       `"hello" "world"`,
		`say "hi"`:          `"say" """hi"""`,
		"rech*":             `"rech"*`,
		"a@b.de NOT-a-word": `"a@b.de" "NOT-a-word"`,
		"  *  ":             "",
	}
	for in, want := range cases {
		if got := safeMatch(in); got != want {
			t.Errorf("safeMatch(%q) = %q, want %q", in, got, want)
		}
	}
}
