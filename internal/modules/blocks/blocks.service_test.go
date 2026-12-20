package blocks

import (
	"encoding/json"
	"os"
	"testing"

	"my-note-be/internal/prosemirror"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// note: butuh Postgres dengan migrasi terpasang; dilewati kalau TEST_DATABASE_URL kosong
func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func seedNote(t *testing.T, db *gorm.DB, id string) {
	t.Helper()
	db.Exec(`DELETE FROM notes WHERE id = ?`, id)
	db.Exec(`INSERT INTO users (id, email, password) VALUES ('22222222-2222-2222-2222-222222222222', 'blocks@test', 'x') ON CONFLICT DO NOTHING`)
	if err := db.Exec(`INSERT INTO notes (id, user_id) VALUES (?, '22222222-2222-2222-2222-222222222222')`, id).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec(`DELETE FROM notes WHERE id = ?`, id) })
}

func in(id, typ string, after *string) Input {
	return Input{ID: id, Type: typ, AfterID: after, Attributes: json.RawMessage(`{"k":1}`), Content: json.RawMessage(`[]`)}
}

func ptr(s string) *string { return &s }

func ids(t *testing.T, db *gorm.DB, noteID string) []string {
	t.Helper()
	var rows []Block
	if err := db.Where("note_id = ?", noteID).Order("position, id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestApplyDiffOrdering(t *testing.T) {
	db := testDB(t)
	seedNote(t, db, "blk-order")

	err := ApplyDiff(db, "blk-order", Diff{Added: []Input{
		in("a", "heading", ptr("")), in("b", "paragraph", ptr("a")), in("c", "paragraph", ptr("b")),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(t, db, "blk-order"); !same(got, []string{"a", "b", "c"}) {
		t.Fatalf("after add: %v", got)
	}

	err = ApplyDiff(db, "blk-order", Diff{
		Added:   []Input{in("d", "paragraph", ptr("a"))},
		Updated: []Input{in("c", "paragraph", ptr(""))},
		Removed: []string{"b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(t, db, "blk-order"); !same(got, []string{"c", "a", "d"}) {
		t.Fatalf("after mixed: %v", got)
	}

	if err := ApplyDiff(db, "blk-order", Diff{Updated: []Input{in("a", "heading", nil)}}); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, db, "blk-order"); !same(got, []string{"c", "a", "d"}) {
		t.Fatalf("after in-place update: %v", got)
	}

	if err := ApplyDiff(db, "blk-order", Diff{Updated: []Input{in("zzz", "paragraph", nil)}}); err != ErrStale {
		t.Fatalf("want ErrStale, got %v", err)
	}
}

func TestApplyDiffRenumbersWhenCrowded(t *testing.T) {
	db := testDB(t)
	seedNote(t, db, "blk-crowd")

	if err := ApplyDiff(db, "blk-crowd", Diff{Added: []Input{in("first", "paragraph", ptr("")), in("last", "paragraph", ptr("first"))}}); err != nil {
		t.Fatal(err)
	}
	want := []string{"first"}
	for i := 0; i < 30; i++ {
		id := string(rune('a' + i))
		if err := ApplyDiff(db, "blk-crowd", Diff{Added: []Input{in(id, "paragraph", ptr("first"))}}); err != nil {
			t.Fatal(err)
		}
		want = append(want[:1], append([]string{id}, want[1:]...)...)
	}
	want = append(want, "last")
	if got := ids(t, db, "blk-crowd"); !same(got, want) {
		t.Fatalf("order broke:\n got %v\nwant %v", got, want)
	}
}

func TestPersistDocOnlyTouchesChangedBlocks(t *testing.T) {
	db := testDB(t)
	seedNote(t, db, "blk-persist")

	task := `[{"type":"taskItem","attrs":{"id":"t1","checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"x"}]}]}]`
	err := ApplyDiff(db, "blk-persist", Diff{Added: []Input{
		in("p1", "paragraph", ptr("")),
		{ID: "tl", Type: "taskList", AfterID: ptr("p1"), Attributes: json.RawMessage(`{}`), Content: json.RawMessage(task)},
	}})
	if err != nil {
		t.Fatal(err)
	}

	var before Block
	db.First(&before, "id = ?", "p1")

	doc, err := LoadDoc(db, "blk-persist")
	if err != nil {
		t.Fatal(err)
	}
	doc.FindTask("t1").SetAttr("checked", true)
	if err := PersistDoc(db, "blk-persist", doc); err != nil {
		t.Fatal(err)
	}

	var after, list Block
	db.First(&after, "id = ?", "p1")
	db.First(&list, "id = ?", "tl")
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatal("unchanged block was rewritten")
	}
	reloaded, _ := LoadDoc(db, "blk-persist")
	if checked, _ := reloaded.FindTask("t1").Attrs["checked"].(bool); !checked {
		t.Fatalf("checked not persisted: %s", list.Content)
	}

	reloaded.RemoveTask("t1")
	if err := PersistDoc(db, "blk-persist", reloaded); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, db, "blk-persist"); !same(got, []string{"p1"}) {
		t.Fatalf("after remove: %v", got)
	}

	doc2, _ := LoadDoc(db, "blk-persist")
	doc2.InsertTask("", prosemirror.NewTask("t2", "baru", false, nil, nil, ""))
	if err := PersistDoc(db, "blk-persist", doc2); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, db, "blk-persist"); len(got) != 2 || got[0] != "p1" {
		t.Fatalf("after insert: %v", got)
	}
}
