// Package v202612160000 adds game providers (phase 4.6.4): every game comes
// from a provider, which calls platform with its own signed credential
// (frozen snapshot).
package v202612160000

import "time"

type Provider struct {
	Code      string    `gorm:"primaryKey;size:32"`
	Name      string    `gorm:"size:64;not null"`
	Status    string    `gorm:"size:16;not null"`    // active / suspended
	SecretEnc []byte    `gorm:"type:varbinary(255)"` // sealed with the provider secret key; nil until one is set
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
}

func (*Provider) TableName() string { return "providers" }

// ProviderPlayer records that a player opened one of the provider's games:
// a provider reaches only the wallets of these players.
type ProviderPlayer struct {
	ProviderCode string    `gorm:"primaryKey;size:32"`
	UserID       uint64    `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt    time.Time `gorm:"not null"`
}

func (*ProviderPlayer) TableName() string { return "provider_players" }

type Game struct {
	Code         string `gorm:"primaryKey;size:32"`
	ProviderCode string `gorm:"size:32;not null;default:'';index"`
}

func (*Game) TableName() string { return "games" }
