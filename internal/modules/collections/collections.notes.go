package collections

import (
	"time"

	"github.com/google/uuid"
)

// NoteItem adalah gambar atau link yang dibaca langsung dari isi note, bukan salinan, jadi selalu ikut perubahan note-nya.
type NoteItem struct {
	ID          string    `json:"id"`
	NoteID      string    `json:"noteId"`
	Type        string    `json:"type"`
	URL         string    `gorm:"column:url" json:"url"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Image       string    `json:"image"`
	Favicon     string    `json:"favicon"`
	SiteName    string    `json:"siteName"`
	Path        string    `json:"path"`
	ThumbPath   string    `json:"thumbPath"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	CreatedAt   time.Time `json:"createdAt"`
}

type NoteCollection struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Count    int64      `json:"count"`
	Previews []NoteItem `json:"previews"`
}

// note: note rahasia dan folder terisolasi tidak ikut, karena di sini gambarnya tampil tanpa blur.
// Regex memakai {0,1}, bukan tanda tanya, karena gorm menganggap tanda tanya sebagai placeholder.
// Gambar dari URL luar tidak punya baris di attachments, jadi diambil dari blocks.
const noteMediaCTE = `
	WITH visible AS (
		SELECT n.id, n.title, n.created_at, n.updated_at, n.cover_path, n.cover_thumb_path
		FROM notes n
		LEFT JOIN folders f ON f.id = n.folder_id AND f.deleted_at IS NULL
		WHERE n.user_id = @uid AND n.archived = false AND n.secret = false
			AND COALESCE(f.secret, false) = false AND COALESCE(f.isolated, false) = false
			AND (@note = '' OR n.id = @note)
	), media AS (
		SELECT 'a:' || a.id AS id, a.note_id, 'image' AS type, '' AS url, '' AS title, '' AS description,
			'' AS image, '' AS favicon, '' AS site_name, a.path, a.thumb_path, a.width, a.height,
			(a.path = v.cover_path) AS is_cover, a.created_at
		FROM attachments a JOIN visible v ON v.id = a.note_id
		UNION ALL
		SELECT 'c:' || v.id, v.id, 'image', '', '', '',
			'', '', '', v.cover_path, v.cover_thumb_path, 0, 0,
			true, v.created_at
		FROM visible v
		WHERE v.cover_path <> ''
			AND NOT EXISTS (SELECT 1 FROM attachments a WHERE a.note_id = v.id AND a.path = v.cover_path)
		UNION ALL
		SELECT 'b:' || b.id, b.note_id, 'image', b.attributes ->> 'src', '', '',
			b.attributes ->> 'src', '', '', '', '', 0, 0,
			false, b.created_at
		FROM blocks b JOIN visible v ON v.id = b.note_id
		WHERE b.type = 'image' AND COALESCE(b.attributes ->> 'attachmentId', '') = ''
			AND b.attributes ->> 'src' ~* '^https{0,1}://'
		UNION ALL
		SELECT 'l:' || l.id, l.note_id, 'link', l.url, l.title, l.description,
			l.image, l.favicon, l.site_name, '', '', 0, 0,
			false, l.created_at
		FROM links l JOIN visible v ON v.id = l.note_id
		WHERE l.url ~* '^https{0,1}://'
	)
`

func (s *Service) noteCollections(userID uuid.UUID) ([]NoteCollection, error) {
	var rows []struct {
		NoteItem
		NoteTitle string
		Total     int64
	}
	err := s.db.Raw(noteMediaCTE+`
		SELECT ranked.*, v.title AS note_title
		FROM (
			SELECT media.*,
				COUNT(*) OVER (PARTITION BY note_id) AS total,
				ROW_NUMBER() OVER (PARTITION BY note_id ORDER BY is_cover DESC, type, created_at, id) AS rn
			FROM media
		) ranked
		JOIN visible v ON v.id = ranked.note_id
		WHERE rn <= @previews
		ORDER BY v.updated_at DESC, v.id, rn
	`, map[string]any{"uid": userID, "note": "", "previews": previewsPerCollection}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	out := []NoteCollection{}
	for _, r := range rows {
		if len(out) == 0 || out[len(out)-1].ID != r.NoteID {
			out = append(out, NoteCollection{ID: r.NoteID, Title: r.NoteTitle, Count: r.Total})
		}
		last := &out[len(out)-1]
		last.Previews = append(last.Previews, r.NoteItem)
	}
	return out, nil
}

func (s *Service) FindNoteItems(userID uuid.UUID, noteID, itemType string, page, limit int) ([]NoteItem, int64, error) {
	args := map[string]any{
		"uid": userID, "note": noteID, "type": itemType,
		"limit": limit, "offset": (page - 1) * limit,
	}
	const filter = ` FROM media WHERE (@type = '' OR type = @type)`

	var total int64
	if err := s.db.Raw(noteMediaCTE+`SELECT COUNT(*)`+filter, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []NoteItem{}
	err := s.db.Raw(noteMediaCTE+`SELECT *`+filter+`
		ORDER BY is_cover DESC, type, created_at, id LIMIT @limit OFFSET @offset`, args).
		Scan(&items).Error
	return items, total, err
}
