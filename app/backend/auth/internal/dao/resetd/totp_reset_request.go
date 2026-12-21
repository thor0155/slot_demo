package resetd

import (
	"time"

	"slotdemo/auth/internal/model/entity"

	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

// TotpResetRequestDao stores the players' own TOTP reset requests.
type TotpResetRequestDao interface {
	// Pending returns the player's pending request, or nil.
	Pending(db *gorm.DB, userID uint64) (*entity.TotpResetRequest, error)
	Create(tx *gorm.DB, r *entity.TotpResetRequest) error
	// Close ends the player's pending request with status, reporting
	// whether there was one.
	Close(db *gorm.DB, userID uint64, status string) (bool, error)
	// Finish marks request id done if it is still pending and due at now,
	// reporting whether it did.
	Finish(tx *gorm.DB, id uint64, now time.Time) (bool, error)
}

type totpResetRequestDao struct{}

func NewTotpResetRequestDao() TotpResetRequestDao { return &totpResetRequestDao{} }

func (*totpResetRequestDao) Pending(db *gorm.DB, userID uint64) (*entity.TotpResetRequest, error) {
	var r entity.TotpResetRequest
	err := db.Where("user_id = ? AND status = ?", userID, entity.TotpResetPending).Order("id DESC").Take(&r).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &r, nil
}

func (*totpResetRequestDao) Create(tx *gorm.DB, r *entity.TotpResetRequest) error {
	return errors.WithStack(tx.Create(r).Error)
}

func (*totpResetRequestDao) Close(db *gorm.DB, userID uint64, status string) (bool, error) {
	res := db.Model(&entity.TotpResetRequest{}).
		Where("user_id = ? AND status = ?", userID, entity.TotpResetPending).
		Updates(map[string]any{"status": status, "updated_at": time.Now()})
	return res.RowsAffected > 0, errors.WithStack(res.Error)
}

func (*totpResetRequestDao) Finish(tx *gorm.DB, id uint64, now time.Time) (bool, error) {
	res := tx.Model(&entity.TotpResetRequest{}).
		Where("id = ? AND status = ? AND due_at <= ?", id, entity.TotpResetPending, now).
		Updates(map[string]any{"status": entity.TotpResetDone, "updated_at": now})
	return res.RowsAffected == 1, errors.WithStack(res.Error)
}
