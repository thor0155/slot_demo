// Package daoutil holds helpers shared by the DAO packages.
package daoutil

import (
	"github.com/cockroachdb/errors"
	"gorm.io/gorm"
)

// Take returns the first row of q, or (nil, nil) when no row matches.
func Take[T any](q *gorm.DB) (*T, error) {
	var v T
	err := q.Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &v, nil
}
