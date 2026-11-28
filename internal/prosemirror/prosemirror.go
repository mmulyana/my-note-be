package prosemirror

import (
	"encoding/json"
	"errors"
	"strings"
)

var ErrInvalidDoc = errors.New("content json must be a prosemirror doc")

const (
	TypeTaskList = "taskList"
	TypeTaskItem = "taskItem"
)

// Marks disimpan mentah supaya mark yang tidak dikenal server (label, link, dll) tidak hilang saat ditulis balik.
type Node struct {
	Type    string          `json:"type"`
	Attrs   map[string]any  `json:"attrs,omitempty"`
	Content []*Node         `json:"content,omitempty"`
	Text    string          `json:"text,omitempty"`
	Marks   json.RawMessage `json:"marks,omitempty"`
}

func Parse(raw []byte) (*Node, error) {
	var doc Node
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Type != "doc" {
		return nil, ErrInvalidDoc
	}
	return &doc, nil
}

func (n *Node) Marshal() ([]byte, error) {
	return json.Marshal(n)
}

func (n *Node) plainText() string {
	if n.Type == "text" {
		return n.Text
	}
	var b strings.Builder
	for _, c := range n.Content {
		b.WriteString(c.plainText())
	}
	return b.String()
}

// FirstHeading mengikuti extractTitle versi HTML: hanya heading level 1-3 yang jadi judul.
func (n *Node) FirstHeading() string {
	if n.Type == "heading" {
		if level, ok := n.Attrs["level"].(float64); ok && level >= 1 && level <= 3 {
			return strings.TrimSpace(n.plainText())
		}
	}
	for _, c := range n.Content {
		if t := c.FirstHeading(); t != "" {
			return t
		}
	}
	return ""
}

func (n *Node) attrString(key string) string {
	s, _ := n.Attrs[key].(string)
	return s
}

func (n *Node) TaskID() string {
	return n.attrString("id")
}

type location struct {
	node   *Node
	parent *Node
	index  int
}

func (n *Node) findTask(id string) *location {
	for i, c := range n.Content {
		if c.Type == TypeTaskItem && c.TaskID() == id {
			return &location{node: c, parent: n, index: i}
		}
		if loc := c.findTask(id); loc != nil {
			return loc
		}
	}
	return nil
}

func (n *Node) FindTask(id string) *Node {
	if loc := n.findTask(id); loc != nil {
		return loc.node
	}
	return nil
}

func (n *Node) SetAttr(key string, value any) {
	if n.Attrs == nil {
		n.Attrs = map[string]any{}
	}
	n.Attrs[key] = value
}

// SetTaskText hanya mengganti paragraf pertama, supaya todo child di bawahnya tetap ada.
func (n *Node) SetTaskText(text string) {
	var content []*Node
	if text != "" {
		content = []*Node{{Type: "text", Text: text}}
	}
	for _, c := range n.Content {
		if c.Type == "paragraph" {
			c.Content = content
			return
		}
	}
	n.Content = append([]*Node{{Type: "paragraph", Content: content}}, n.Content...)
}

// RemoveTask menghapus taskItem beserta child-nya dan mengembalikan semua id yang ikut terhapus.
func (n *Node) RemoveTask(id string) []string {
	loc := n.findTask(id)
	if loc == nil {
		return nil
	}
	removed := loc.node.TaskIDs()
	loc.parent.Content = append(loc.parent.Content[:loc.index], loc.parent.Content[loc.index+1:]...)
	// taskList wajib punya minimal satu item menurut schema TipTap
	if loc.parent.Type == TypeTaskList && len(loc.parent.Content) == 0 {
		n.removeNode(loc.parent)
	}
	return removed
}

func (n *Node) removeNode(target *Node) bool {
	for i, c := range n.Content {
		if c == target {
			n.Content = append(n.Content[:i], n.Content[i+1:]...)
			return true
		}
		if c.removeNode(target) {
			return true
		}
	}
	return false
}

func (n *Node) TaskIDs() []string {
	var ids []string
	var walk func(*Node)
	walk = func(node *Node) {
		if node.Type == TypeTaskItem {
			ids = append(ids, node.TaskID())
		}
		for _, c := range node.Content {
			walk(c)
		}
	}
	walk(n)
	return ids
}

// InsertTask meniru insertTodoLi versi HTML: setelah afterID, lalu ke taskList top-level terakhir, lalu taskList baru.
func (n *Node) InsertTask(afterID string, item *Node) {
	if afterID != "" {
		if loc := n.findTask(afterID); loc != nil {
			loc.parent.Content = append(loc.parent.Content[:loc.index+1], append([]*Node{item}, loc.parent.Content[loc.index+1:]...)...)
			return
		}
	}
	for i := len(n.Content) - 1; i >= 0; i-- {
		if n.Content[i].Type == TypeTaskList {
			n.Content[i].Content = append(n.Content[i].Content, item)
			return
		}
	}
	n.Content = append(n.Content, &Node{Type: TypeTaskList, Content: []*Node{item}})
}

func NewTask(id, text string, checked bool, deadline, today *string, priority string) *Node {
	item := &Node{
		Type: TypeTaskItem,
		Attrs: map[string]any{
			"id":       id,
			"checked":  checked,
			"deadline": nullable(deadline),
			"today":    nullable(today),
			"priority": priority,
		},
	}
	item.SetTaskText(text)
	return item
}

func nullable(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	return *s
}

type TaskPlacement struct {
	ID       string
	ParentID *string
	Position int
}

// TaskTree mengurutkan todo sesuai urutan dokumen; parent = taskItem terdekat di atasnya.
func (n *Node) TaskTree() []TaskPlacement {
	var out []TaskPlacement
	var walk func(node *Node, parent *string)
	walk = func(node *Node, parent *string) {
		for _, c := range node.Content {
			if c.Type == TypeTaskItem {
				id := c.TaskID()
				out = append(out, TaskPlacement{ID: id, ParentID: parent, Position: len(out)})
				walk(c, &id)
				continue
			}
			walk(c, parent)
		}
	}
	walk(n, nil)
	return out
}
