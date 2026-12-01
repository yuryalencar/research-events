package model

import "time"

// --- Types ---

// Topic is a research area an Event belongs to (see GLOSSARY.md). An Event has
// one or more Topics; the list is admin-managed, so adding a Topic never needs a
// code change. Slug is the stable key used by the API, Name the label for the UI.
type Topic struct {
	ID   uint   `gorm:"primaryKey"`
	Slug string `gorm:"uniqueIndex;not null"`
	Name string `gorm:"not null"`
	// RetiredAt is set when an admin retires the Topic: it stays on existing
	// Events but can no longer be chosen for new ones. nil means active.
	RetiredAt *time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}
