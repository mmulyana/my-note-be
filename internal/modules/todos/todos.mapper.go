package todos

import (
	"encoding/json"

	"my-note-be/internal/modules/labels"
)

func ToResponse(t Todo) TodoResponse {
	priority := t.Priority
	if priority == PriorityNone {
		priority = ""
	}
	res := TodoResponse{
		ID:        t.ID,
		NoteID:    t.NoteID,
		ParentID:  t.ParentID,
		Position:  t.Position,
		Text:      t.Text,
		Checked:   t.Checked,
		Priority:  priority,
		Tags:      unmarshalTags(t.Tags),
		CreatedAt: t.CreatedAt,
		UpdatedAt: t.UpdatedAt,
	}
	if t.Deadline != nil {
		d := t.Deadline.Format("2006-01-02")
		res.Deadline = &d
	}
	if t.Today != nil {
		d := t.Today.Format("2006-01-02")
		res.Today = &d
	}
	return res
}

func ToResponses(todos []Todo) []TodoResponse {
	out := make([]TodoResponse, len(todos))
	for i, t := range todos {
		out[i] = ToResponse(t)
	}
	return out
}

func unmarshalTags(raw json.RawMessage) []string {
	tags := []string{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &tags)
	}
	return tags
}

func marshalTags(tags []string) json.RawMessage {
	raw, err := json.Marshal(labels.NormalizeTags(tags))
	if err != nil {
		return json.RawMessage(`[]`)
	}
	return raw
}
