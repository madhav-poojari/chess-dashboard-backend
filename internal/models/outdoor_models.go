package models

// Outdoor Classroom (the second website served by this backend).
// Every table starts with "oc_" so it never mixes with the chess dashboard tables.
// Staff accounts are separate from "users" on purpose: an Outdoor Classroom login
// must not work on any chess route.

import "time"

// OCRoleAdmin is the role written into Outdoor Classroom access tokens.
const OCRoleAdmin = "oc_admin"

type OCAdmin struct {
	ID           string    `gorm:"primaryKey;size:10" json:"id"`
	Email        string    `gorm:"uniqueIndex;not null" json:"email"`
	PasswordHash string    `gorm:"not null" json:"-"`
	CreatedAt    time.Time `json:"created_at"`
}

func (OCAdmin) TableName() string { return "oc_admins" }

type OCRefreshToken struct {
	TokenHash string    `gorm:"primaryKey"`
	AdminID   string    `gorm:"size:10;not null;index"`
	ExpiresAt time.Time `gorm:"not null"`
}

func (OCRefreshToken) TableName() string { return "oc_refresh_tokens" }

// OCEvent is one dated run of a program. The JSON names are what the website reads.
// Dates are "YYYY-MM-DD" text: they are calendar days, with no time zone.
type OCEvent struct {
	ID      string `gorm:"primaryKey" json:"id"`
	Program string `gorm:"not null" json:"program"`
	Title   string `gorm:"not null" json:"title"`
	// Category is only set when Program is a name typed by staff, not one from the catalogue.
	Category    string    `json:"category"`
	Start       string    `gorm:"column:start_date;not null;index" json:"start"`
	End         string    `gorm:"column:end_date" json:"end"`
	City        string    `gorm:"not null" json:"city"`
	Venue       string    `gorm:"not null" json:"venue"`
	Age         string    `gorm:"not null" json:"age"`
	Price       int       `gorm:"not null" json:"price"`
	PriceNote   string    `json:"price_note"`
	SeatsLeft   int       `json:"seats_left"`
	SeatsTotal  int       `json:"seats_total"`
	Departure   string    `json:"departure"`
	Return      string    `gorm:"column:return_time" json:"return"`
	Includes    string    `json:"includes"`
	Payment     string    `gorm:"not null" json:"payment"`
	PaymentLink string    `json:"payment_link"`
	Image       string    `json:"image"`
	CreatedAt   time.Time `json:"-"`
	UpdatedAt   time.Time `json:"-"`
}

func (OCEvent) TableName() string { return "oc_events" }

// OCAlbum is one trip or activity in the photo journal.
type OCAlbum struct {
	ID           string    `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	Slug         string    `gorm:"uniqueIndex;not null" json:"slug"`
	Title        string    `gorm:"not null" json:"title"`
	Date         string    `gorm:"column:album_date;not null;index" json:"date"`
	Program      string    `json:"program"`
	Description  string    `json:"description"`
	CoverPhotoID string    `json:"cover_photo_id"`
	Photos       []OCPhoto `gorm:"foreignKey:AlbumID" json:"photos,omitempty"`
	CreatedAt    time.Time `json:"-"`
	UpdatedAt    time.Time `json:"-"`
}

func (OCAlbum) TableName() string { return "oc_albums" }

type OCPhoto struct {
	ID      string `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	AlbumID string `gorm:"type:uuid;not null;index" json:"-"`
	// URLSuffix is a storage key ("outdoor/albums/…"), or a path starting with "/"
	// for the starter photos that ship with the website.
	URLSuffix string    `gorm:"column:url_suffix;not null" json:"-"`
	URL       string    `gorm:"-" json:"url"`
	Caption   string    `json:"caption"`
	Position  int       `json:"-"`
	CreatedAt time.Time `json:"-"`
}

func (OCPhoto) TableName() string { return "oc_photos" }

// OCContent holds fixed website data as JSON text: the program catalogue and each page's wording.
// Plain text (not jsonb) keeps the order of keys, and the website builds its filter buttons in that order.
type OCContent struct {
	Name string `gorm:"primaryKey"`
	Data string `gorm:"type:text;not null"`
}

func (OCContent) TableName() string { return "oc_content" }
