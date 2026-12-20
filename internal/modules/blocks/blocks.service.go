package blocks

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"

	"my-note-be/internal/prosemirror"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrStale = errors.New("blocks are out of date, please refresh first")

const FirstPageSize = 10

const blockIDAttr = "blockId"

type Input struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Attributes json.RawMessage `json:"attributes"`
	Content    json.RawMessage `json:"content"`
	// note: block yang tepat di atasnya, "" = paling atas. nil pada added = taruh di akhir, nil pada updated = tidak dipindah
	AfterID *string `json:"afterId"`
}

// Diff: id dipegang client, yang dikirim cuma block yang berubah. added harus berurutan sesuai dokumen
// karena afterId boleh menunjuk block yang baru ditambahkan di batch yang sama.
type Diff struct {
	Added   []Input  `json:"added"`
	Updated []Input  `json:"updated"`
	Removed []string `json:"removed"`
}

type Response struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	Attributes json.RawMessage `json:"attributes"`
	Content    json.RawMessage `json:"content"`
	Position   float64         `json:"position"`
}

func ToResponses(rows []Block) []Response {
	out := make([]Response, len(rows))
	for i, b := range rows {
		out[i] = Response{ID: b.ID, Type: b.Type, Attributes: b.Attributes, Content: b.Content, Position: b.Position}
	}
	return out
}

// Page membaca block berurutan; cursor-nya position, bukan offset, supaya tetap stabil kalau ada block disisipkan.
func Page(db *gorm.DB, noteID string, after *float64, limit int) ([]Block, bool, error) {
	q := db.Where("note_id = ?", noteID)
	if after != nil {
		q = q.Where("position > ?", *after)
	}
	var rows []Block
	if err := q.Order("position, id").Limit(limit + 1).Find(&rows).Error; err != nil {
		return nil, false, err
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	return rows, more, nil
}

func ToNode(b Block) (*prosemirror.Node, error) {
	n := &prosemirror.Node{Type: b.Type}
	if len(b.Attributes) > 0 {
		if err := json.Unmarshal(b.Attributes, &n.Attrs); err != nil {
			return nil, err
		}
	}
	n.SetAttr(blockIDAttr, b.ID)
	if len(b.Content) > 0 {
		if err := json.Unmarshal(b.Content, &n.Content); err != nil {
			return nil, err
		}
	}
	return n, nil
}

func Assemble(rows []Block) (*prosemirror.Node, error) {
	doc := &prosemirror.Node{Type: "doc", Content: make([]*prosemirror.Node, 0, len(rows))}
	for _, b := range rows {
		n, err := ToNode(b)
		if err != nil {
			return nil, err
		}
		doc.Content = append(doc.Content, n)
	}
	return doc, nil
}

func LoadDoc(tx *gorm.DB, noteID string) (*prosemirror.Node, error) {
	var rows []Block
	if err := tx.Where("note_id = ?", noteID).Order("position, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	return Assemble(rows)
}

func fromNode(noteID string, n *prosemirror.Node, id string, position float64) (Block, error) {
	attrs := make(map[string]any, len(n.Attrs))
	for k, v := range n.Attrs {
		if k != blockIDAttr {
			attrs[k] = v
		}
	}
	rawAttrs, err := json.Marshal(attrs)
	if err != nil {
		return Block{}, err
	}
	rawContent, err := marshalContent(n.Content)
	if err != nil {
		return Block{}, err
	}
	return Block{ID: id, NoteID: noteID, Type: n.Type, Attributes: rawAttrs, Content: rawContent, Text: PlainText(rawContent), Position: position}, nil
}

func marshalContent(content []*prosemirror.Node) (json.RawMessage, error) {
	if len(content) == 0 {
		return json.RawMessage(`[]`), nil
	}
	return json.Marshal(content)
}

func blockIDOf(n *prosemirror.Node) string {
	id, _ := n.Attrs[blockIDAttr].(string)
	return id
}

func ReplaceFromDoc(tx *gorm.DB, noteID string, doc *prosemirror.Node) error {
	if err := tx.Where("note_id = ?", noteID).Delete(&Block{}).Error; err != nil {
		return err
	}
	rows := make([]Block, 0, len(doc.Content))
	seen := map[string]bool{}
	for i, n := range doc.Content {
		id := blockIDOf(n)
		if id == "" || seen[id] {
			id = uuid.NewString()
		}
		seen[id] = true
		b, err := fromNode(noteID, n, id, float64(i+1))
		if err != nil {
			return err
		}
		rows = append(rows, b)
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.CreateInBatches(rows, 200).Error
}

func between(prev, next *float64) float64 {
	switch {
	case prev != nil && next != nil:
		return (*prev + *next) / 2
	case prev != nil:
		return *prev + 1
	case next != nil:
		return *next - 1
	}
	return 1
}

func tooClose(prev, next float64) bool {
	return next-prev < 1e-6
}

type entry struct {
	id  string
	pos float64
}

type order []entry

func (o order) indexOf(id string) int {
	for i, e := range o {
		if e.id == id {
			return i
		}
	}
	return -1
}

func (o *order) remove(id string) {
	if i := o.indexOf(id); i >= 0 {
		*o = append((*o)[:i], (*o)[i+1:]...)
	}
}

func (o *order) place(id string, afterID *string) (crowded bool, err error) {
	o.remove(id)
	at := len(*o)
	if afterID != nil {
		if *afterID == "" {
			at = 0
		} else {
			i := o.indexOf(*afterID)
			if i < 0 {
				return false, ErrStale
			}
			at = i + 1
		}
	}
	var prev, next *float64
	if at > 0 {
		p := (*o)[at-1].pos
		prev = &p
	}
	if at < len(*o) {
		n := (*o)[at].pos
		next = &n
	}
	crowded = prev != nil && next != nil && tooClose(*prev, *next)
	e := entry{id: id, pos: between(prev, next)}
	*o = append((*o)[:at], append(order{e}, (*o)[at:]...)...)
	return crowded, nil
}

func normalize(in Input) Input {
	if len(in.Attributes) == 0 || string(in.Attributes) == "null" {
		in.Attributes = json.RawMessage(`{}`)
	}
	if len(in.Content) == 0 || string(in.Content) == "null" {
		in.Content = json.RawMessage(`[]`)
	}
	return in
}

func ApplyDiff(tx *gorm.DB, noteID string, d Diff) error {
	if len(d.Added) == 0 && len(d.Updated) == 0 && len(d.Removed) == 0 {
		return nil
	}

	var existing []Block
	if err := tx.Select("id", "position").Where("note_id = ?", noteID).Order("position, id").Find(&existing).Error; err != nil {
		return err
	}
	ord := make(order, len(existing))
	for i, b := range existing {
		ord[i] = entry{id: b.ID, pos: b.Position}
	}

	if len(d.Removed) > 0 {
		if err := tx.Where("id IN ? AND note_id = ?", d.Removed, noteID).Delete(&Block{}).Error; err != nil {
			return err
		}
		for _, id := range d.Removed {
			ord.remove(id)
		}
	}

	if len(d.Added) > 0 {
		ids := make([]string, len(d.Added))
		for i, a := range d.Added {
			if a.ID == "" || a.Type == "" {
				return ErrStale
			}
			ids[i] = a.ID
		}
		var clash int64
		if err := tx.Model(&Block{}).Where("id IN ? AND note_id <> ?", ids, noteID).Count(&clash).Error; err != nil {
			return err
		}
		if clash > 0 {
			return ErrStale
		}
	}

	crowded := false
	moved := map[string]bool{}
	place := func(id string, after *string) error {
		c, err := ord.place(id, after)
		crowded = crowded || c
		moved[id] = true
		return err
	}

	// note: client yang mengulang request setelah timeout mengirim id yang sudah ada; diperlakukan sebagai update
	known := map[string]bool{}
	for _, e := range ord {
		known[e.id] = true
	}
	var inserts, updates []Input
	for _, a := range d.Added {
		a = normalize(a)
		if err := place(a.ID, a.AfterID); err != nil {
			return err
		}
		if known[a.ID] {
			updates = append(updates, a)
		} else {
			inserts = append(inserts, a)
		}
	}
	for _, u := range d.Updated {
		if u.ID == "" || ord.indexOf(u.ID) < 0 {
			return ErrStale
		}
		u = normalize(u)
		if u.AfterID != nil {
			if err := place(u.ID, u.AfterID); err != nil {
				return err
			}
		}
		updates = append(updates, u)
	}

	if crowded {
		for i := range ord {
			ord[i].pos = float64(i + 1)
			moved[ord[i].id] = true
		}
	}
	finalPos := make(map[string]float64, len(ord))
	for _, e := range ord {
		finalPos[e.id] = e.pos
	}

	if len(inserts) > 0 {
		rows := make([]Block, len(inserts))
		for i, a := range inserts {
			rows[i] = Block{ID: a.ID, NoteID: noteID, Type: a.Type, Attributes: a.Attributes, Content: a.Content, Text: PlainText(a.Content), Position: finalPos[a.ID]}
		}
		if err := tx.CreateInBatches(rows, 200).Error; err != nil {
			return err
		}
	}

	written := map[string]bool{}
	for _, u := range updates {
		fields := map[string]any{
			"type":       u.Type,
			"attributes": string(u.Attributes),
			"content":    string(u.Content),
			"text":       PlainText(u.Content),
			"updated_at": gorm.Expr("now()"),
		}
		if moved[u.ID] {
			fields["position"] = finalPos[u.ID]
		}
		res := tx.Model(&Block{}).Where("id = ? AND note_id = ?", u.ID, noteID).Updates(fields)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrStale
		}
		written[u.ID] = true
	}

	var repos []entry
	inserted := map[string]bool{}
	for _, a := range inserts {
		inserted[a.ID] = true
	}
	for id := range moved {
		if !written[id] && !inserted[id] {
			repos = append(repos, entry{id: id, pos: finalPos[id]})
		}
	}
	return writePositions(tx, noteID, repos)
}

func writePositions(tx *gorm.DB, noteID string, rows []entry) error {
	const chunk = 500
	for start := 0; start < len(rows); start += chunk {
		end := min(start+chunk, len(rows))
		part := rows[start:end]
		values := make([]string, len(part))
		args := make([]any, 0, len(part)*2+1)
		for i, e := range part {
			values[i] = "(?::text, ?::float8)"
			args = append(args, e.id, e.pos)
		}
		args = append(args, noteID)
		err := tx.Exec(`
			UPDATE blocks b SET position = v.pos, updated_at = now()
			FROM (VALUES `+strings.Join(values, ", ")+`) AS v(id, pos)
			WHERE b.id = v.id AND b.note_id = ?
		`, args...).Error
		if err != nil {
			return err
		}
	}
	return nil
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func PersistDoc(tx *gorm.DB, noteID string, doc *prosemirror.Node) error {
	var rows []Block
	if err := tx.Where("note_id = ?", noteID).Find(&rows).Error; err != nil {
		return err
	}
	byID := make(map[string]Block, len(rows))
	for _, b := range rows {
		byID[b.ID] = b
	}

	pos := make([]*float64, len(doc.Content))
	ids := make([]string, len(doc.Content))
	seen := map[string]bool{}
	for i, n := range doc.Content {
		id := blockIDOf(n)
		if b, ok := byID[id]; ok && !seen[id] {
			p := b.Position
			pos[i] = &p
		} else {
			id = uuid.NewString()
		}
		seen[id] = true
		ids[i] = id
	}

	var prev *float64
	for i := range doc.Content {
		if pos[i] == nil {
			var next *float64
			for j := i + 1; j < len(pos); j++ {
				if pos[j] != nil {
					next = pos[j]
					break
				}
			}
			p := between(prev, next)
			pos[i] = &p
		}
		prev = pos[i]
	}

	for i, n := range doc.Content {
		b, err := fromNode(noteID, n, ids[i], *pos[i])
		if err != nil {
			return err
		}
		old, ok := byID[ids[i]]
		if !ok {
			if err := tx.Create(&b).Error; err != nil {
				return err
			}
			continue
		}
		if old.Type == b.Type && jsonEqual(old.Attributes, b.Attributes) && jsonEqual(old.Content, b.Content) {
			continue
		}
		err = tx.Model(&Block{}).Where("id = ? AND note_id = ?", b.ID, noteID).Updates(map[string]any{
			"type":       b.Type,
			"attributes": string(b.Attributes),
			"content":    string(b.Content),
			"text":       b.Text,
			"updated_at": gorm.Expr("now()"),
		}).Error
		if err != nil {
			return err
		}
	}

	var gone []string
	for id := range byID {
		if !seen[id] {
			gone = append(gone, id)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	return tx.Where("id IN ? AND note_id = ?", gone, noteID).Delete(&Block{}).Error
}

// PlainText meratakan isi block menjadi teks polos; batas antar node (paragraf, item todo, sel tabel) diberi spasi supaya kata tidak menempel.
func PlainText(content json.RawMessage) string {
	var nodes []*prosemirror.Node
	if err := json.Unmarshal(content, &nodes); err != nil {
		return ""
	}
	var b strings.Builder
	var walk func(*prosemirror.Node)
	walk = func(n *prosemirror.Node) {
		if n.Type == "text" {
			b.WriteString(n.Text)
			return
		}
		for _, c := range n.Content {
			walk(c)
		}
		b.WriteByte(' ')
	}
	for _, n := range nodes {
		walk(n)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
