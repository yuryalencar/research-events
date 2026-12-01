package model

import "time"

// --- Types ---

// Topic is a research area an Event belongs to (see GLOSSARY.md). An Event has
// one or more Topics; the list is admin-managed, so adding a Topic never needs a
// code change. Slug is the stable key used by the API, Name the label for the UI.
type Topic struct {
	ID        uint   `gorm:"primaryKey"`
	Slug      string `gorm:"uniqueIndex;not null"`
	Name      string `gorm:"not null"`
	CreatedAt time.Time
	UpdatedAt time.Time
}
