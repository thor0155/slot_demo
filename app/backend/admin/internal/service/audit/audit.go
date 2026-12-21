// Package audit records every write an admin makes (docs/04-admin-service.md):
// who, what, on which target, before and after, the reason and the IP.
package audit

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/dao/auditd"
	"slotdemo/admin/internal/model"
	"slotdemo/admin/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"go.uber.org/zap"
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
	ActionAdminPassword  = "admin.password_reset" // from the admin CLI only
	ActionAdminStepUp    = "admin.step_up"        // a fresh TOTP code for sensitive actions
	ActionMemberStatus   = "member.status"
	ActionWalletAdjust   = "wallet.adjust"
	ActionAdjustRequest  = "wallet.adjust_request" // over the approval threshold: waits for a second admin
	ActionAdjustReject   = "wallet.adjust_reject"  // a request rejected (or withdrawn by whoever asked)
	ActionMemberKick     = "member.kick"
	ActionMemberTOTP     = "member.totp_reset"
	ActionGamePut        = "game.put"
	ActionGameIcon       = "game.icon"
	ActionGameDelete     = "game.delete"
	ActionNoticeCreate   = "announcement.create"
	ActionNoticeUpdate   = "announcement.update"
	ActionNoticeDelete   = "announcement.delete"
	ActionReportExport   = "report.export"
	ActionReconStart     = "recon.start"
	ActionReconResolve   = "recon.resolve"
)

// CLIAdminID is the AdminID of the entries written by the admin CLI
// (cmd/migrate: admin create, admin reset): no admin signed in.
const CLIAdminID = 0

// CLIActor is how the audit log names that actor.
const CLIActor = "cli"

// Target types.
const (
	TargetAdmin     = "admin"        // the admin account actions
	TargetMember    = "member"       // the member and wallet actions
	TargetGame      = "game"         // a game of the catalog, by code
	TargetNotice    = "announcement" // an announcement, by ID
	TargetReport    = "report"       // a finance report, by name (revenue, games, players, payments)
	TargetReconRun  = "recon_run"    // a reconciliation run of payment, by ID
	TargetReconItem = "recon_item"   // a reconciliation issue of payment, by ID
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
	logger *zap.Logger
}

func NewService(mysql db.MysqlDB, logs auditd.AuditDao, admins admind.AdminDao, logger *zap.Logger) *Service {
	return &Service{mysql: mysql, logs: logs, admins: admins, logger: logger.Named("audit")}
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
func (s *Service) Record(tx *gorm.DB, e Entry) error { return Write(tx, s.logs, e) }

// Write writes e inside tx through logs: Record for code without a Service
// (the admin CLI).
func Write(tx *gorm.DB, logs auditd.AuditDao, e Entry) error {
	before, err := jsonOf(e.Before)
	if err != nil {
		return err
	}
	after, err := jsonOf(e.After)
	if err != nil {
		return err
	}
	return logs.Create(tx, &entity.AuditLog{AdminID: e.AdminID, Action: e.Action, TargetType: e.TargetType,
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

// writeRetries are the pauses before Write tries again.
var writeRetries = []time.Duration{200 * time.Millisecond, 800 * time.Millisecond}

// Write records e on its own: for a change another service made, which
// shares no transaction with this database. The change is already made, so
// the entry outlives the request (a client that gives up does not cancel
// it) and a failed insert is tried again. If none succeeds the whole entry
// goes to the error log, the record of last resort, and the error is
// returned.
func (s *Service) Write(ctx context.Context, e Entry) error {
	ctx = context.WithoutCancel(ctx)
	var err error
	for i := 0; i <= len(writeRetries); i++ {
		if i > 0 {
			time.Sleep(writeRetries[i-1])
		}
		wctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = s.Record(s.mysql.Session().WithContext(wctx), e)
		cancel()
		if err == nil {
			return nil
		}
	}
	s.logger.Error("audit entry not written", zap.Uint64("admin", e.AdminID), zap.String("action", e.Action),
		zap.String("target_type", e.TargetType), zap.String("target_id", e.TargetID), zap.Any("before", e.Before),
		zap.Any("after", e.After), zap.String("reason", e.Reason), zap.String("ip", e.IP), zap.Error(err))
	return err
}

// Exists reports whether an entry of action on the target exists.
func (s *Service) Exists(ctx context.Context, action, targetType, targetID string) (bool, error) {
	return s.logs.Exists(s.mysql.Session().WithContext(ctx), action, targetType, targetID)
}

// Last is the newest entry on a target: its action and after (JSON, or nil).
type Last struct {
	Action string
	After  json.RawMessage
}

// Latest returns the newest entry on the target of one of actions; nil
// when there is none.
func (s *Service) Latest(ctx context.Context, targetType, targetID string, actions ...string) (*Last, error) {
	l, err := s.logs.Latest(s.mysql.Session().WithContext(ctx), targetType, targetID, actions)
	if err != nil || l == nil {
		return nil, err
	}
	out := &Last{Action: l.Action}
	if l.After != nil {
		out.After = json.RawMessage(*l.After)
	}
	return out, nil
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
		} else if l.AdminID == CLIAdminID {
			v.AdminEmail = CLIActor
		}
		out = append(out, v)
	}
	return out, total, nil
}
