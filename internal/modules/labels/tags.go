package labels

const MaxTodoTags = 10

// NormalizeTags membersihkan tag todo memakai aturan nama yang sama dengan label, supaya tag bisa dipakai ulang sebagai label.
func NormalizeTags(raw []string) []string {
	out := []string{}
	for _, name := range normalizeNames(raw) {
		if !namePattern.MatchString(name) {
			continue
		}
		out = append(out, name)
		if len(out) == MaxTodoTags {
			break
		}
	}
	return out
}
