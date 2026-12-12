// Package callbackd reads and writes the balance callbacks waiting for, or
// delivered to, providers.
package callbackd

import (
	"time"

	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewCallbackDao)

type CallbackDao interface {
	// Add writes callbacks; one already written for its provider and ledger
	// entry is skipped.
	Add(db *gorm.DB, list []*entity.ProviderCallback) error
	// DueProviders lists up to limit providers with pending callbacks that
	// are due, leaving out those in exclude.
	DueProviders(db *gorm.DB, now time.Time, exclude []string, limit int) ([]string, error)
	// Claim takes up to limit of the provider's pending callbacks that are
	// due: it counts an attempt on each and moves its next attempt to
	// now+lease, so another worker takes it again only if this one never
	// reported back.
	Claim(db *gorm.DB, provider string, now time.Time, lease time.Duration, limit int) ([]*entity.ProviderCallback, error)
	Delivered(db *gorm.DB, id uint64, at time.Time) error
	// Retry schedules another attempt at next, or marks the callback failed
	// if next is past its expiry.
	Retry(db *gorm.DB, id uint64, next time.Time, lastErr string) error
	// List lists a provider's callbacks, newest first; status "" for all.
	List(db *gorm.DB, provider, status string, limit int) ([]*entity.ProviderCallback, error)
	// Resend makes a failed callback pending again until expires; it reports
	// whether the provider had such a callback.
	Resend(db *gorm.DB, provider string, id uint64, now, expires time.Time) (bool, error)
	// Purge deletes up to limit callbacks delivered before before.
	Purge(db *gorm.DB, before time.Time, limit int) (int64, error)
}

type callbackDao struct{}

func NewCallbackDao() CallbackDao { return &callbackDao{} }

func (*callbackDao) Add(db *gorm.DB, list []*entity.ProviderCallback) error {
	if len(list) == 0 {
		return nil
	}
	return errors.WithStack(db.Clauses(clause.OnConflict{DoNothing: true}).Create(list).Error)
}

func (*callbackDao) DueProviders(db *gorm.DB, now time.Time, exclude []string, limit int) ([]string, error) {
	q := db.Model(&entity.ProviderCallback{}).Distinct("provider_code").
		Where("status = ? AND next_attempt_at <= ?", entity.CallbackPending, now)
	if len(exclude) > 0 {
		q = q.Where("provider_code NOT IN ?", exclude)
	}
	var codes []string
	return codes, errors.WithStack(q.Limit(limit).Pluck("provider_code", &codes).Error)
}

func (*callbackDao) Claim(db *gorm.DB, provider string, now time.Time, lease time.Duration, limit int) ([]*entity.ProviderCallback, error) {
	var list []*entity.ProviderCallback
	err := db.Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("provider_code = ? AND status = ? AND next_attempt_at <= ?", provider, entity.CallbackPending, now).
			Order("next_attempt_at, id").Limit(limit).Find(&list).Error
		if err != nil || len(list) == 0 {
			return err
		}
		ids := make([]uint64, len(list))
		for i, c := range list {
			ids[i] = c.ID
			c.Attempts++
		}
		return tx.Model(&entity.ProviderCallback{}).Where("id IN ?", ids).Updates(map[string]any{
			"attempts":        gorm.Expr("attempts + 1"),
			"next_attempt_at": now.Add(lease),
		}).Error
	})
	return list, errors.WithStack(err)
}

func (*callbackDao) Delivered(db *gorm.DB, id uint64, at time.Time) error {
	return errors.WithStack(db.Model(&entity.ProviderCallback{}).Where("id = ?", id).Updates(map[string]any{
		"status": entity.CallbackDelivered, "delivered_at": at, "last_error": "",
	}).Error)
}

func (*callbackDao) Retry(db *gorm.DB, id uint64, next time.Time, lastErr string) error {
	if len(lastErr) > 255 {
		lastErr = lastErr[:255]
	}
	return errors.WithStack(db.Model(&entity.ProviderCallback{}).Where("id = ? AND status = ?", id, entity.CallbackPending).
		Updates(map[string]any{
			"status":          gorm.Expr("CASE WHEN ? > expires_at THEN ? ELSE ? END", next, entity.CallbackFailed, entity.CallbackPending),
			"next_attempt_at": next,
			"last_error":      lastErr,
		}).Error)
}

func (*callbackDao) List(db *gorm.DB, provider, status string, limit int) ([]*entity.ProviderCallback, error) {
	q := db.Where("provider_code = ?", provider)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	var list []*entity.ProviderCallback
	return list, errors.WithStack(q.Order("id DESC").Limit(limit).Find(&list).Error)
}

func (*callbackDao) Resend(db *gorm.DB, provider string, id uint64, now, expires time.Time) (bool, error) {
	res := db.Model(&entity.ProviderCallback{}).
		Where("id = ? AND provider_code = ? AND status = ?", id, provider, entity.CallbackFailed).
		Updates(map[string]any{"status": entity.CallbackPending, "next_attempt_at": now, "expires_at": expires})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}

func (*callbackDao) Purge(db *gorm.DB, before time.Time, limit int) (int64, error) {
	var ids []uint64
	err := db.Model(&entity.ProviderCallback{}).Where("status = ? AND delivered_at < ?", entity.CallbackDelivered, before).
		Order("id").Limit(limit).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, errors.WithStack(err)
	}
	res := db.Where("id IN ?", ids).Delete(&entity.ProviderCallback{})
	return res.RowsAffected, errors.WithStack(res.Error)
}
