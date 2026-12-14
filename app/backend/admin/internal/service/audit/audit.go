// Package audit records every write an admin makes (docs/04-admin-service.md):
// who, what, on which target, before and after, the reason and the IP.
package audit

import (
	"context"
	"encoding/json"
	"strconv"

	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/dao/auditd"
	"slotdemo/admin/internal/model"
	"slotdemo/admin/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// Actions.
const (
	ActionLogin          = "auth.login"
	ActionPasswordChange = "self.password_change"
	ActionAdminCreate    = "admin.create"
	ActionAdminUpdate    = "admin.update"
	ActionAdminTOTPReset = "admin.totp_reset"
	ActionMemberStatus   = "member.status"
	ActionWalletAdjust   = "wallet.adjust"
	ActionMemberKick     = "member.kick"
	ActionGamePut        = "game.put"
	ActionGameIcon       = "game.icon"
	ActionGameDelete     = "game.delete"
	ActionNoticeCreate   = "announcement.create"
	ActionNoticeUpdate   = "announcement.update"
	ActionNoticeDelete   = "announcement.delete"
)

// Target types.
const (
	TargetAdmin  = "admin"        // the admin account actions
	TargetMember = "member"       // the member and wallet actions
	TargetGame   = "game"         // a game of the catalog, by code
	TargetNotice = "announcement" // an announcement, by ID
)

// Entry is one write. Before and After are marshalled to JSON (nil: none).
type Entry struct {
	AdminID    uint64
	Action     string
	TargetType string
	TargetID   string
	Before     any
	After      any
	Reason     string
	IP         string
}

type Service struct {
	mysql  db.MysqlDB
	logs   auditd.AuditDao
	admins admind.AdminDao
}

func NewService(mysql db.MysqlDB, logs auditd.AuditDao, admins admind.AdminDao) *Service {
	return &Service{mysql: mysql, logs: logs, admins: admins}
}

func jsonOf(v any) (*string, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	s := string(b)
	return &s, nil
}

// Record writes e inside tx, so the entry commits with the change it
// describes (or not at all).
func (s *Service) Record(tx *gorm.DB, e Entry) error {
	before, err := jsonOf(e.Before)
	if err != nil {
		return err
	}
	after, err := jsonOf(e.After)
	if err != nil {
		return err
	}
	return s.logs.Create(tx, &entity.AuditLog{AdminID: e.AdminID, Action: e.Action, TargetType: e.TargetType,
		TargetID: e.TargetID, Before: before, After: after, Reason: e.Reason, IP: e.IP})
}

// Has reports whether an entry of action on the target already holds value
// at the JSON path of its after (e.g. "$.ledger_id"): a retried change made
// in another service is recorded once.
func (s *Service) Has(ctx context.Context, action, targetType, targetID, path, value string) (bool, error) {
	return s.logs.HasAfter(s.mysql.Session().WithContext(ctx), action, targetType, targetID, path, value)
}

// LatestAfter returns the value at the JSON path of the after of the newest
// entry of action on the target; "" when there is none.
func (s *Service) LatestAfter(ctx context.Context, action, targetType, targetID, path string) (string, error) {
	return s.logs.LatestAfter(s.mysql.Session().WithContext(ctx), action, targetType, targetID, path)
}

// Write records e on its own: for a change another service made, which
// shares no transaction with this database.
func (s *Service) Write(ctx context.Context, e Entry) error {
	return s.Record(s.mysql.Session().WithContext(ctx), e)
}

// List returns a page of entries matching f, newest first, with each
// admin's email.
func (s *Service) List(ctx context.Context, f auditd.Filter, offset, limit int) ([]model.AuditLogView, int64, error) {
	sess := s.mysql.Session().WithContext(ctx)
	list, total, err := s.logs.List(sess, f, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]uint64, 0, len(list))
	for _, l := range list {
		ids = append(ids, l.AdminID)
	}
	admins, err := s.admins.ByIDs(sess, ids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.AuditLogView, 0, len(list))
	for _, l := range list {
		v := model.AuditLogView{ID: strconv.FormatUint(l.ID, 10), AdminID: strconv.FormatUint(l.AdminID, 10),
			Action: l.Action, TargetType: l.TargetType, TargetID: l.TargetID, Before: model.Raw(l.Before),
			After: model.Raw(l.After), Reason: l.Reason, IP: l.IP, CreatedAt: l.CreatedAt}
		if a := admins[l.AdminID]; a != nil {
			v.AdminEmail = a.Email
		}
		out = append(out, v)
	}
	return out, total, nil
}
