package prosemirror

import "testing"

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
