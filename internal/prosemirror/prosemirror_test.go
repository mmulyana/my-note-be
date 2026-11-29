package prosemirror

import (
	"strings"
	"testing"
)

func TestFirstHeading(t *testing.T) {
	doc, err := Parse([]byte(`{"type":"doc","content":[
		{"type":"paragraph","content":[{"type":"text","text":"intro"}]},
		{"type":"heading","attrs":{"level":4},"content":[{"type":"text","text":"terlalu dalam"}]},
		{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":" Judul "},{"type":"text","text":"note"}]}
	]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.FirstHeading(); got != "Judul note" {
		t.Fatalf("got %q", got)
	}
}

func TestParseRejectsNonDoc(t *testing.T) {
	for _, raw := range []string{`{"type":"paragraph"}`, `[]`, `"x"`, `not json`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatalf("expected error for %s", raw)
		}
	}
}

const nestedDoc = `{"type":"doc","content":[
	{"type":"taskList","content":[
		{"type":"taskItem","attrs":{"id":"a","checked":false},"content":[
			{"type":"paragraph","content":[{"type":"text","text":"parent","marks":[{"type":"bold"}]}]},
			{"type":"taskList","content":[
				{"type":"taskItem","attrs":{"id":"b","checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"child"}]}]}
			]}
		]},
		{"type":"taskItem","attrs":{"id":"c","checked":true},"content":[{"type":"paragraph"}]}
	]}
]}`

func mustParse(t *testing.T, raw string) *Node {
	t.Helper()
	doc, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestTaskTree(t *testing.T) {
	tree := mustParse(t, nestedDoc).TaskTree()
	if len(tree) != 3 {
		t.Fatalf("got %d", len(tree))
	}
	if tree[0].ID != "a" || tree[0].ParentID != nil || tree[0].Position != 0 {
		t.Fatalf("a: %+v", tree[0])
	}
	if tree[1].ID != "b" || tree[1].ParentID == nil || *tree[1].ParentID != "a" || tree[1].Position != 1 {
		t.Fatalf("b: %+v", tree[1])
	}
	if tree[2].ID != "c" || tree[2].ParentID != nil {
		t.Fatalf("c: %+v", tree[2])
	}
}

func TestRemoveTaskTakesChildren(t *testing.T) {
	doc := mustParse(t, nestedDoc)
	removed := doc.RemoveTask("a")
	if len(removed) != 2 || removed[0] != "a" || removed[1] != "b" {
		t.Fatalf("removed %v", removed)
	}
	if ids := doc.TaskIDs(); len(ids) != 1 || ids[0] != "c" {
		t.Fatalf("left %v", ids)
	}
}

func TestRemoveLastChildDropsEmptyList(t *testing.T) {
	doc := mustParse(t, nestedDoc)
	doc.RemoveTask("b")
	parent := doc.FindTask("a")
	for _, c := range parent.Content {
		if c.Type == TypeTaskList {
			t.Fatal("empty taskList left behind")
		}
	}
}

func TestInsertTask(t *testing.T) {
	doc := mustParse(t, nestedDoc)
	doc.InsertTask("b", NewTask("d", "after child", false, nil, nil, ""))
	doc.InsertTask("missing", NewTask("e", "end", false, nil, nil, "high"))
	got := doc.TaskTree()
	order := []string{}
	for _, p := range got {
		order = append(order, p.ID)
	}
	if want := "a b d c e"; strings.Join(order, " ") != want {
		t.Fatalf("order %v", order)
	}
	if got[2].ParentID == nil || *got[2].ParentID != "a" {
		t.Fatalf("d should sit under a: %+v", got[2])
	}
}

func TestUpdateKeepsMarksAndChildren(t *testing.T) {
	doc := mustParse(t, nestedDoc)
	doc.FindTask("c").SetTaskText("baru")
	doc.FindTask("a").SetAttr("checked", true)
	raw, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	for _, want := range []string{`"marks":[{"type":"bold"}]`, `"text":"baru"`, `"id":"b"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %s in %s", want, out)
		}
	}
	if doc.FindTask("a").Attrs["checked"] != true || doc.FindTask("b").Attrs["checked"] != false {
		t.Fatal("checking parent must not touch child")
	}
}
