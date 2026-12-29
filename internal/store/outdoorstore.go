package store

// Database queries for Outdoor Classroom (the oc_ tables only).

import (
	"context"
	"errors"
	"time"

	"github.com/madhava-poojari/dashboard-api/internal/models"
	"gorm.io/gorm"
)

var ErrOCAlbumFull = errors.New("album is full")

/* ------------------ staff accounts ------------------ */

func (s *Store) OCAdminByEmail(ctx context.Context, email string) (*models.OCAdmin, error) {
	var a models.OCAdmin
	if err := s.DB.WithContext(ctx).Where("email = ?", email).First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) OCAdminByID(ctx context.Context, id string) (*models.OCAdmin, error) {
	var a models.OCAdmin
	if err := s.DB.WithContext(ctx).Where("id = ?", id).First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) OCSaveRefreshToken(ctx context.Context, adminID, plain string, expires time.Time) error {
	db := s.DB.WithContext(ctx)
	if err := db.Where("expires_at < ?", time.Now()).Delete(&models.OCRefreshToken{}).Error; err != nil {
		return err
	}
	return db.Create(&models.OCRefreshToken{TokenHash: hashTokenPlain(plain), AdminID: adminID, ExpiresAt: expires}).Error
}

// OCUseRefreshToken deletes the token and returns its owner. Each token works once.
func (s *Store) OCUseRefreshToken(ctx context.Context, plain string) (string, error) {
	var adminID string
	err := s.DB.WithContext(ctx).Raw(
		"DELETE FROM oc_refresh_tokens WHERE token_hash = ? AND expires_at > ? RETURNING admin_id",
		hashTokenPlain(plain), time.Now()).Scan(&adminID).Error
	if err == nil && adminID == "" {
		err = gorm.ErrRecordNotFound
	}
	return adminID, err
}

/* ------------------ events ------------------ */

func (s *Store) OCListEvents(ctx context.Context) ([]models.OCEvent, error) {
	events := []models.OCEvent{}
	err := s.DB.WithContext(ctx).Order("start_date, id").Find(&events).Error
	return events, err
}

func (s *Store) OCCreateEvent(ctx context.Context, e *models.OCEvent) error {
	return s.DB.WithContext(ctx).Create(e).Error
}

// OCUpdateEvent replaces every editable field (also with empty values and zeros).
func (s *Store) OCUpdateEvent(ctx context.Context, e *models.OCEvent) error {
	res := s.DB.WithContext(ctx).Model(&models.OCEvent{}).Where("id = ?", e.ID).
		Select("*").Omit("id", "created_at").Updates(e)
	if res.Error == nil && res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return res.Error
}

func (s *Store) OCDeleteEvent(ctx context.Context, id string) error {
	res := s.DB.WithContext(ctx).Where("id = ?", id).Delete(&models.OCEvent{})
	if res.Error == nil && res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return res.Error
}

/* ------------------ albums and photos ------------------ */

func ocPhotoOrder(db *gorm.DB) *gorm.DB { return db.Order("position, created_at, id") }

// OCListAlbums returns every album, newest first, with its photos.
func (s *Store) OCListAlbums(ctx context.Context) ([]models.OCAlbum, error) {
	albums := []models.OCAlbum{}
	err := s.DB.WithContext(ctx).Preload("Photos", ocPhotoOrder).Order("album_date DESC, created_at DESC").Find(&albums).Error
	return albums, err
}

// OCGetAlbum finds one album by "id" or "slug".
func (s *Store) OCGetAlbum(ctx context.Context, column, value string) (*models.OCAlbum, error) {
	if column != "id" && column != "slug" {
		return nil, gorm.ErrRecordNotFound
	}
	var a models.OCAlbum
	q := s.DB.WithContext(ctx).Preload("Photos", ocPhotoOrder)
	if column == "id" {
		q = q.Where("id::text = ?", value) // a badly formed id is "not found", not a database error
	} else {
		q = q.Where("slug = ?", value)
	}
	if err := q.First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) OCCreateAlbum(ctx context.Context, a *models.OCAlbum) error {
	return s.DB.WithContext(ctx).Omit("Photos").Create(a).Error
}

func (s *Store) OCUpdateAlbum(ctx context.Context, a *models.OCAlbum) error {
	return s.DB.WithContext(ctx).Model(&models.OCAlbum{}).Where("id = ?", a.ID).
		Select("title", "album_date", "program", "description", "cover_photo_id").Updates(a).Error
}

func (s *Store) OCDeleteAlbum(ctx context.Context, id string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("album_id = ?", id).Delete(&models.OCPhoto{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&models.OCAlbum{}).Error
	})
}

// OCAddPhoto puts a photo at the end of its album. The album row is locked so that
// two uploads at the same moment cannot pass the limit or share a position.
func (s *Store) OCAddPhoto(ctx context.Context, p *models.OCPhoto, limit int) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var albumID string
		if err := tx.Raw("SELECT id FROM oc_albums WHERE id = ? FOR UPDATE", p.AlbumID).Scan(&albumID).Error; err != nil {
			return err
		}
		if albumID == "" {
			return gorm.ErrRecordNotFound
		}
		var stats struct {
			Count int
			Last  int
		}
		if err := tx.Raw("SELECT COUNT(*) AS count, COALESCE(MAX(position), 0) AS last FROM oc_photos WHERE album_id = ?", p.AlbumID).Scan(&stats).Error; err != nil {
			return err
		}
		if stats.Count >= limit {
			return ErrOCAlbumFull
		}
		p.Position = stats.Last + 1
		return tx.Create(p).Error
	})
}

func (s *Store) OCGetPhoto(ctx context.Context, id string) (*models.OCPhoto, error) {
	var p models.OCPhoto
	if err := s.DB.WithContext(ctx).Where("id::text = ?", id).First(&p).Error; err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) OCSetCaption(ctx context.Context, id, caption string) error {
	return s.DB.WithContext(ctx).Model(&models.OCPhoto{}).Where("id = ?", id).Update("caption", caption).Error
}

func (s *Store) OCDeletePhoto(ctx context.Context, id string) error {
	return s.DB.WithContext(ctx).Where("id = ?", id).Delete(&models.OCPhoto{}).Error
}

// OCReorderPhotos saves the order of the given photo ids.
func (s *Store) OCReorderPhotos(ctx context.Context, albumID string, ids []string) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i, id := range ids {
			if err := tx.Model(&models.OCPhoto{}).Where("id = ? AND album_id = ?", id, albumID).Update("position", i+1).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

/* ------------------ fixed content ------------------ */

func (s *Store) OCContent(ctx context.Context, name string) (string, error) {
	var c models.OCContent
	if err := s.DB.WithContext(ctx).Where("name = ?", name).First(&c).Error; err != nil {
		return "", err
	}
	return c.Data, nil
}
