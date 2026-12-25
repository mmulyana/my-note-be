package collections

import (
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"my-note-be/internal/modules/links"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxNameLength         = 120
	previewsPerCollection = 3
)

var (
	ErrInvalidName  = errors.New("name is required and must be at most 120 characters")
	ErrInvalidType  = errors.New("type must be image or link")
	ErrInvalidURL   = errors.New("only http and https links can be saved")
	ErrInvalidImage = errors.New("image must be uploaded to collections first")
)

// note: hanya path hasil /uploads collections yang diterima, biar client nggak bisa nyimpen path sembarang
var imagePathRe = regexp.MustCompile(`^/uploads/collections/[A-Za-z0-9_-]+\.(jpg|jpeg|png|webp)$`)

var imageExts = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".gif": true, ".avif": true}

type Service struct {
	db    *gorm.DB
	links *links.Service
}

func NewService(db *gorm.DB) *Service {
	return &Service{db: db, links: links.NewService(db)}
}

func (s *Service) FindAll(userID uuid.UUID) (*ListResponse, error) {
	var cols []Collection
	if err := s.db.Where("user_id = ?", userID).Order("created_at DESC, id").Find(&cols).Error; err != nil {
		return nil, err
	}

	var counts []struct {
		CollectionID *uuid.UUID
		Total        int64
	}
	if err := s.db.Model(&Item{}).
		Select("collection_id, COUNT(*) AS total").
		Where("user_id = ?", userID).
		Group("collection_id").
		Scan(&counts).Error; err != nil {
		return nil, err
	}

	var previews []Item
	if err := s.db.Raw(`
		SELECT * FROM (
			SELECT collection_items.*,
				ROW_NUMBER() OVER (PARTITION BY collection_id ORDER BY created_at DESC, id DESC) AS rn
			FROM collection_items
			WHERE user_id = ?
		) ranked
		WHERE rn <= ?
		ORDER BY rn
	`, userID, previewsPerCollection).Scan(&previews).Error; err != nil {
		return nil, err
	}

	notes, err := s.noteCollections(userID)
	if err != nil {
		return nil, err
	}

	out := &ListResponse{
		Notes:       notes,
		Collections: make([]CollectionResponse, len(cols)),
		Unsorted:    UnsortedResponse{Previews: []Item{}},
	}
	index := make(map[uuid.UUID]int, len(cols))
	for i, c := range cols {
		out.Collections[i] = CollectionResponse{Collection: c, Previews: []Item{}}
		index[c.ID] = i
	}
	for _, c := range counts {
		if c.CollectionID == nil {
			out.Unsorted.Count = c.Total
		} else if i, ok := index[*c.CollectionID]; ok {
			out.Collections[i].Count = c.Total
		}
	}
	for _, p := range previews {
		if p.CollectionID == nil {
			out.Unsorted.Previews = append(out.Unsorted.Previews, p)
		} else if i, ok := index[*p.CollectionID]; ok {
			out.Collections[i].Previews = append(out.Collections[i].Previews, p)
		}
	}
	return out, nil
}

func (s *Service) Create(userID uuid.UUID, in CollectionInput) (*Collection, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return nil, err
	}
	c := Collection{UserID: userID, Name: name}
	if err := s.db.Create(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Service) Rename(id, userID uuid.UUID, in CollectionInput) (*Collection, error) {
	name, err := cleanName(in.Name)
	if err != nil {
		return nil, err
	}
	var c Collection
	if err := s.db.Where("id = ? AND user_id = ?", id, userID).First(&c).Error; err != nil {
		return nil, err
	}
	if err := s.db.Model(&c).Update("name", name).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Service) Remove(id, userID uuid.UUID) error {
	return deleted(s.db.Where("id = ? AND user_id = ?", id, userID).Delete(&Collection{}))
}

func (s *Service) FindItems(userID uuid.UUID, f ItemFilter, page, limit int) ([]Item, int64, error) {
	q := s.db.Model(&Item{}).Where("user_id = ?", userID)
	if f.Unsorted {
		q = q.Where("collection_id IS NULL")
	} else if f.CollectionID != nil {
		q = q.Where("collection_id = ?", *f.CollectionID)
	}
	if f.Type != "" {
		q = q.Where("type = ?", f.Type)
	}
	q = q.Session(&gorm.Session{})

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []Item{}
	err := q.Order("created_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&items).Error
	return items, total, err
}

func (s *Service) CreateItem(userID uuid.UUID, in CreateItemInput) (*Item, error) {
	if err := s.checkOwner(in.CollectionID, userID); err != nil {
		return nil, err
	}

	var item Item
	switch in.Type {
	case ItemTypeImage:
		if !imagePathRe.MatchString(in.Path) || (in.ThumbPath != "" && !imagePathRe.MatchString(in.ThumbPath)) {
			return nil, ErrInvalidImage
		}
		item = Item{
			Path: in.Path, ThumbPath: in.ThumbPath, Mime: in.Mime,
			Size: max(in.Size, 0), Width: max(in.Width, 0), Height: max(in.Height, 0),
		}
	case ItemTypeLink:
		link, err := s.resolveLink(in.URL)
		if err != nil {
			return nil, err
		}
		item = *link
	default:
		return nil, ErrInvalidType
	}

	item.Type = in.Type
	item.UserID = userID
	item.CollectionID = in.CollectionID
	if err := s.db.Create(&item).Error; err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *Service) resolveLink(raw string) (*Item, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, ErrInvalidURL
	}

	host := strings.TrimPrefix(u.Hostname(), "www.")
	item := &Item{URL: u.String(), Title: host, SiteName: host}

	// note: banyak situs menolak bot, jadi preview yang gagal tetap disimpan sebagai link polos
	if p, err := s.links.Preview(u.String()); err == nil {
		item.Title = p.Title
		item.Description = p.Description
		item.Image = p.Image
		item.Favicon = p.Favicon
		item.SiteName = p.SiteName
	}
	if item.Image == "" && imageExts[strings.ToLower(path.Ext(u.Path))] {
		item.Image = u.String()
	}
	return item, nil
}

func (s *Service) MoveItem(id, userID uuid.UUID, collectionID *uuid.UUID) (*Item, error) {
	if err := s.checkOwner(collectionID, userID); err != nil {
		return nil, err
	}
	var item Item
	if err := s.db.Where("id = ? AND user_id = ?", id, userID).First(&item).Error; err != nil {
		return nil, err
	}
	if err := s.db.Model(&item).Update("collection_id", collectionID).Error; err != nil {
		return nil, err
	}
	item.CollectionID = collectionID
	return &item, nil
}

func (s *Service) RemoveItem(id, userID uuid.UUID) error {
	return deleted(s.db.Where("id = ? AND user_id = ?", id, userID).Delete(&Item{}))
}

func (s *Service) checkOwner(collectionID *uuid.UUID, userID uuid.UUID) error {
	if collectionID == nil {
		return nil
	}
	return s.db.Select("id").Where("id = ? AND user_id = ?", *collectionID, userID).First(&Collection{}).Error
}

func cleanName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > maxNameLength {
		return "", ErrInvalidName
	}
	return name, nil
}

func deleted(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
