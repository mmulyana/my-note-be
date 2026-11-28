package prosemirror

import (
	"encoding/json"
	"errors"
	"strings"
)

var ErrInvalidDoc = errors.New("content json must be a prosemirror doc")

type Node struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []Node         `json:"content,omitempty"`
	Text    string         `json:"text,omitempty"`
}

func Parse(raw []byte) (*Node, error) {
	var doc Node
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Type != "doc" {
		return nil, ErrInvalidDoc
	}
	return &doc, nil
}

func (n *Node) plainText() string {
	if n.Type == "text" {
		return n.Text
	}
	var b strings.Builder
	for i := range n.Content {
		b.WriteString(n.Content[i].plainText())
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
	for i := range n.Content {
		if t := n.Content[i].FirstHeading(); t != "" {
			return t
		}
	}
	return ""
}
