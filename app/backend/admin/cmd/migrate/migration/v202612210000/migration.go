// Package v202612210000 adds wallet adjustment requests: an adjustment over
// the approval threshold waits for a second admin (frozen snapshot).
package v202612210000

import (
	"time"

	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

type AdjustRequest struct {
	ID               uint64     `gorm:"primaryKey;autoIncrement"`
	MemberID         uint64     `gorm:"not null;index"`
	MemberEmail      string     `gorm:"size:254;not null"`
	Kind             string     `gorm:"size:16;not null"` // bonus / correction
	Amount           int64      `gorm:"not null"`         // cents, signed
	Reason           string     `gorm:"size:255;not null"`
	IdempotencyKey   string     `gorm:"size:64;not null;uniqueIndex"`
	Status           string     `gorm:"size:16;not null;index:idx_adjust_requests_status_created,priority:1"` // pending / approving / approved / rejected
	RequestedBy      uint64     `gorm:"not null"`
	RequestedByEmail string     `gorm:"size:254;not null"`
	ExpiresAt        time.Time  `gorm:"not null"`
	DecidedBy        *uint64    ``
	DecidedByEmail   string     `gorm:"size:254"`
	DecidedAt        *time.Time ``
	DecisionReason   string     `gorm:"size:255"`
	LedgerID         string     `gorm:"size:32"`
	CreatedAt        time.Time  `gorm:"not null;index:idx_adjust_requests_status_created,priority:2"`
	UpdatedAt        time.Time  `gorm:"not null"`
}

func (*AdjustRequest) TableName() string { return "adjust_requests" }

var GormMigration = &gormigrate.Migration{
	ID: "202612210000",
	Migrate: func(tx *gorm.DB) error {
		return tx.AutoMigrate(&AdjustRequest{})
	},
	Rollback: func(tx *gorm.DB) error {
		return tx.Migrator().DropTable(&AdjustRequest{})
	},
}
