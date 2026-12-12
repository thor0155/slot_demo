// Package v202612140000 adds each game's launch URL (phase 4.6.2): where the
// platform site sends a player with a one-time launch token (frozen snapshot).
package v202612140000

type Game struct {
	Code      string `gorm:"primaryKey;size:32"`
	LaunchURL string `gorm:"size:255;not null;default:''"`
}

func (*Game) TableName() string { return "games" }
