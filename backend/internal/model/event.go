package model

import (
	"time"

	"gorm.io/gorm"
)

// --- Types ---

// EventStatus represents the review lifecycle of an event.
// Using a named string type (not iota) keeps values readable in DB and JSON —
// the column stores "pending"/"approved"/"rejected" directly, no lookup table needed.
type EventStatus string

const (
	EventStatusPending  EventStatus = "pending"
	EventStatusApproved EventStatus = "approved"
	EventStatusRejected EventStatus = "rejected"
)

// EventTierUnranked is the Tier of an Event whose CORE ranking is unknown.
const EventTierUnranked = "unranked"

// Event represents a research conference or event submitted for review.
//
// Latitude/Longitude are set directly by the submitter via the Leaflet map picker —
// never geocoded automatically. Topics (the research areas an Event belongs to) live in
// the admin-managed topics table and are linked through the event_topics join table.
type Event struct {
	gorm.Model // embeds ID, CreatedAt, UpdatedAt, DeletedAt (soft delete)

	Name string `gorm:"not null"`
	// FullName, Summary and Note are optional free text; "" means not provided.
	FullName   string      `gorm:"not null;default:''"`
	Summary    string      `gorm:"not null;default:''"`
	Note       string      `gorm:"not null;default:''"`
	Slug       string      `gorm:"uniqueIndex;not null"`
	Country    string      `gorm:"not null"`
	City       string      `gorm:"not null"`
	Latitude   float64     `gorm:"not null"`
	Longitude  float64     `gorm:"not null"`
	StartDate  time.Time   `gorm:"not null"`
	EndDate    time.Time   `gorm:"not null"`
	WebsiteURL string      `gorm:"not null"`
	Status     EventStatus `gorm:"not null;default:pending;index"`
	Year       int         `gorm:"not null;index"`

	// Tier is the CORE-style conference ranking (A*, A, B, C) — "unranked" when
	// the submitter doesn't know or omits it. Never NULL: defaults at the DB level.
	Tier string `gorm:"not null;default:unranked;index"`

	// SourceID marks an Imported event: the Source it came from. nil means a Submission.
	SourceID *uint
	Source   *Source `gorm:"foreignKey:SourceID"`

	CreatedByID     uint
	CreatedBy       User `gorm:"foreignKey:CreatedByID"`
	LastUpdatedByID uint
	LastUpdatedBy   User `gorm:"foreignKey:LastUpdatedByID"`

	// Topics is a many-to-many association through event_topics. An Event has one
	// or more Topics; filtering by Topic matches any of them.
	Topics []Topic `gorm:"many2many:event_topics"`

	// Deadlines is a has-many association — GORM auto-populates EventID and
	// inserts these rows in the same Create call when set on a new Event.
	Deadlines []Deadline `gorm:"foreignKey:EventID"`
}

// Source is an external dataset Imported events are read from (see GLOSSARY.md).
// Name and URL are the attribution shown with an Imported event ("Data from <Name>").
type Source struct {
	ID   uint
	Key  string
	Name string
	URL  string
}
