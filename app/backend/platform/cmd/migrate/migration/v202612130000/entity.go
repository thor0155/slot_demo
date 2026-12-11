// Package v202612130000 adds the game catalog and announcements (phase
// 4.5.3): the lobby moves from game to platform (frozen snapshot).
package v202612130000

import "time"

type Game struct {
	Code      string    `gorm:"primaryKey;size:32"`
	Name      string    `gorm:"size:64;not null"`
	Status    string    `gorm:"size:16;not null"` // active / maintenance / hidden
	Sort      int       `gorm:"not null;default:0"`
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (*Game) TableName() string { return "games" }

type Announcement struct {
	ID        uint64     `gorm:"primaryKey;autoIncrement"`
	Text      string     `gorm:"size:500;not null"`
	Sort      int        `gorm:"not null;default:0"`
	StartsAt  *time.Time // shown from (nil: at once)
	EndsAt    *time.Time // shown until, exclusive (nil: no end)
	Operator  string     `gorm:"size:64;not null"`
	CreatedAt time.Time  `gorm:"not null"`
	UpdatedAt time.Time  `gorm:"not null"`
}

func (*Announcement) TableName() string { return "announcements" }
