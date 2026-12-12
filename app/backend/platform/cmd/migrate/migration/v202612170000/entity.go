// Package v202612170000 adds balance callbacks to providers (phase 4.6.4b):
// each provider may name a callback URL, and the balance changes it should
// hear of wait in provider_callbacks until it took them (frozen snapshot).
package v202612170000

import "time"

type Provider struct {
	Code        string `gorm:"primaryKey;size:32"`
	CallbackURL string `gorm:"size:255;not null;default:''"`
}

func (*Provider) TableName() string { return "providers" }

// ProviderCallback is one balance change to deliver to one provider.
type ProviderCallback struct {
	ID            uint64     `gorm:"primaryKey"`
	ProviderCode  string     `gorm:"size:32;not null;uniqueIndex:uk_provider_callbacks_ledger,priority:1"`
	LedgerID      uint64     `gorm:"not null;uniqueIndex:uk_provider_callbacks_ledger,priority:2"`
	Payload       []byte     `gorm:"type:blob;not null"`
	Status        string     `gorm:"size:16;not null;index:idx_provider_callbacks_due,priority:1"` // pending / delivered / failed
	Attempts      int        `gorm:"not null"`
	NextAttemptAt time.Time  `gorm:"type:datetime(3);not null;index:idx_provider_callbacks_due,priority:2"`
	ExpiresAt     time.Time  `gorm:"type:datetime(3);not null"` // pending past this becomes failed
	LastError     string     `gorm:"size:255;not null;default:''"`
	CreatedAt     time.Time  `gorm:"type:datetime(3);not null"`
	DeliveredAt   *time.Time `gorm:"type:datetime(3)"`
}

func (*ProviderCallback) TableName() string { return "provider_callbacks" }
