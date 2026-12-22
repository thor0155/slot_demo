// Package approvals is two-person approval of large wallet adjustments: an
// adjustment of more than the approval threshold (any role) becomes a
// request, and only another admin's approval moves the money. The approver
// must be able to make the adjustment themselves and is never whoever
// asked; a request expires (admin.approvalTTL); whoever asked may withdraw
// it, and any admin who could approve may reject it. Each step is audited:
// the request (wallet.adjust_request), the approval as the adjustment it
// makes (wallet.adjust, with the request), a rejection
// (wallet.adjust_reject).
//
// The money moves with the request's idempotency key (platform applies it
// once): two approvals at once, or a retry of one whose answer was lost,
// move it once and are recorded once.
package approvals

import (
	"context"
	"strconv"
	"strings"
	"time"

	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/dao/approvald"
	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/members"
	"slotdemo/admin/internal/service/upstream"
	"slotdemo/pkg/apierr"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// Adjuster checks and makes adjustments (members.Service).
type Adjuster interface {
	CheckAdjust(ctx context.Context, by members.Actor, id uint64, in members.AdjustInput) (*members.Detail, members.AdjustInput, error)
	ApplyAdjust(ctx context.Context, by members.Actor, m *members.Detail, in members.AdjustInput, approval *members.Approval) (*members.LedgerEntry, error)
}

type Service struct {
	cfg      *config.Config
	mysql    db.MysqlDB
	requests approvald.RequestDao
	members  Adjuster
	audit    *audit.Service
	logger   *zap.Logger
	now      func() time.Time
	// refused reports a definite refusal of platform (the money did not
	// move), as against an unknown outcome
	refused func(error) bool
}

func NewService(cfg *config.Config, mysql db.MysqlDB, requests approvald.RequestDao, m Adjuster,
	au *audit.Service, logger *zap.Logger) *Service {
	return &Service{cfg: cfg, mysql: mysql, requests: requests, members: m, audit: au,
		logger: logger.Named("approvals"), now: time.Now, refused: upstream.Refused}
}

// hold is how long an approval holds its request: past it, a request left
// approving by an unknown outcome may be approved again (with its key, so
// the money moves once). It outlasts any call to platform.
func (s *Service) hold() time.Duration {
	return max(time.Minute, 3*s.cfg.UpstreamTimeout)
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Request is a request as the admin web shows it.
type Request struct {
	ID               string     `json:"id"`
	MemberID         string     `json:"member_id"`
	MemberEmail      string     `json:"member_email"`
	Kind             string     `json:"kind"`
	Amount           int64      `json:"amount"`
	Reason           string     `json:"reason"`
	Status           string     `json:"status"` // pending / approving / approved / rejected / expired
	RequestedBy      string     `json:"requested_by"`
	RequestedByEmail string     `json:"requested_by_email"`
	CreatedAt        time.Time  `json:"created_at"`
	ExpiresAt        time.Time  `json:"expires_at"`
	DecidedBy        string     `json:"decided_by,omitempty"`
	DecidedByEmail   string     `json:"decided_by_email,omitempty"`
	DecidedAt        *time.Time `json:"decided_at,omitempty"`
	DecisionReason   string     `json:"decision_reason,omitempty"`
	LedgerID         string     `json:"ledger_id,omitempty"`
}

func (s *Service) view(r *entity.AdjustRequest) *Request {
	v := &Request{ID: strconv.FormatUint(r.ID, 10), MemberID: strconv.FormatUint(r.MemberID, 10),
		MemberEmail: r.MemberEmail, Kind: r.Kind, Amount: r.Amount, Reason: r.Reason, Status: r.Status,
		RequestedBy: strconv.FormatUint(r.RequestedBy, 10), RequestedByEmail: r.RequestedByEmail,
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, DecidedByEmail: r.DecidedByEmail, DecidedAt: r.DecidedAt,
		DecisionReason: r.DecisionReason, LedgerID: r.LedgerID}
	if r.DecidedBy != nil {
		v.DecidedBy = strconv.FormatUint(*r.DecidedBy, 10)
	}
	if r.Status == entity.RequestPending && !s.now().Before(r.ExpiresAt) {
		v.Status = entity.RequestExpired
	}
	return v
}

// Needed reports whether an adjustment of amount (cents) needs approval.
func (s *Service) Needed(amount int64) bool {
	t := s.cfg.ApprovalThreshold * members.CreditCents
	return t > 0 && (amount > t || amount < -t)
}

// Ask records an adjustment over the threshold as a request, after the
// checks of making it. A retry with the same key answers the same request;
// the key of another adjustment is a Conflict.
func (s *Service) Ask(ctx context.Context, by members.Actor, id uint64, in members.AdjustInput) (*Request, error) {
	m, in, err := s.members.CheckAdjust(ctx, by, id, in)
	if err != nil {
		return nil, err
	}
	if r, err := s.requests.FindByKey(s.db(ctx), in.IdempotencyKey); err != nil || r != nil {
		if err != nil {
			return nil, err
		}
		return s.same(r, by, id, in)
	}
	now := s.now()
	r := &entity.AdjustRequest{MemberID: id, MemberEmail: m.Email, Kind: in.Kind, Amount: in.Amount, Reason: in.Reason,
		IdempotencyKey: in.IdempotencyKey, Status: entity.RequestPending, RequestedBy: by.Admin.ID,
		RequestedByEmail: by.Admin.Email, ExpiresAt: now.Add(s.cfg.ApprovalTTL).Truncate(time.Second),
		CreatedAt: now, UpdatedAt: now}
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.requests.Create(tx, r); err != nil {
			return err
		}
		return s.audit.Record(tx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionAdjustRequest,
			TargetType: audit.TargetMember, TargetID: m.ID,
			After:  requestAfter{RequestID: strconv.FormatUint(r.ID, 10), Kind: in.Kind, Amount: in.Amount, ExpiresAt: r.ExpiresAt},
			Reason: in.Reason, IP: by.IP})
	})
	if err != nil {
		// the same key at the same moment: the other one made it
		if again, ferr := s.requests.FindByKey(s.db(ctx), in.IdempotencyKey); ferr == nil && again != nil {
			return s.same(again, by, id, in)
		}
		return nil, err
	}
	return s.view(r), nil
}

type requestAfter struct {
	RequestID string    `json:"request_id"`
	Kind      string    `json:"kind"`
	Amount    int64     `json:"amount"`
	ExpiresAt time.Time `json:"expires_at"`
}

// same answers r for a retry of the request it was made from, or refuses a
// key used for another adjustment.
func (s *Service) same(r *entity.AdjustRequest, by members.Actor, id uint64, in members.AdjustInput) (*Request, error) {
	if r.MemberID != id || r.Kind != in.Kind || r.Amount != in.Amount || r.RequestedBy != by.Admin.ID {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "idempotency key used for another adjustment")
	}
	return s.view(r), nil
}

// List pages through the requests in status ("" for all).
func (s *Service) List(ctx context.Context, status string, offset, limit int) ([]*Request, int64, error) {
	list, total, err := s.requests.List(s.db(ctx), status, s.now(), offset, limit)
	if err != nil {
		return nil, 0, err
	}
	out := make([]*Request, len(list))
	for i, r := range list {
		out[i] = s.view(r)
	}
	return out, total, nil
}

func (s *Service) find(ctx context.Context, id uint64) (*entity.AdjustRequest, error) {
	r, err := s.requests.Find(s.db(ctx), id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, errorx.NotFoundError
	}
	return r, nil
}

// Approve moves the money of a waiting request, as the approver: another
// admin than whoever asked, who could make the adjustment (CheckAdjust).
// An approved request is answered as it is (a retry); a rejected or expired
// one is RequestClosed, one another admin holds ApprovalInProgress.
func (s *Service) Approve(ctx context.Context, by members.Actor, id uint64) (*Request, error) {
	r, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.RequestedBy == by.Admin.ID {
		return nil, errorx.Errorf(apierr.CodeOwnRequest, "a request is approved by another admin")
	}
	if r.Status == entity.RequestApproved {
		return s.view(r), nil
	}
	in := members.AdjustInput{Kind: r.Kind, Amount: r.Amount, Reason: r.Reason, IdempotencyKey: r.IdempotencyKey}
	m, in, err := s.members.CheckAdjust(ctx, by, r.MemberID, in)
	if err != nil {
		return nil, err
	}
	now := s.now()
	claimed, err := s.requests.Claim(s.db(ctx), r.ID, by.Admin.ID, by.Admin.Email, now, now.Add(-s.hold()))
	if err != nil {
		return nil, err
	}
	if !claimed {
		return s.settled(ctx, id)
	}
	e, err := s.members.ApplyAdjust(ctx, by, m, in, &members.Approval{RequestID: r.ID, RequestedBy: r.RequestedBy})
	if err != nil {
		if s.refused(err) {
			// the money did not move: waiting again, to be approved later
			// or rejected
			if rerr := s.requests.Release(s.db(context.WithoutCancel(ctx)), r.ID); rerr != nil {
				s.logger.Warn("release adjust request", zap.Uint64("request_id", r.ID), zap.Error(rerr))
			}
			return nil, err
		}
		// the money may have moved: the request stays approving, never
		// rejected or expired, and is approved again (the key moves the
		// money once) after the hold
		s.logger.Warn("adjust request approval: outcome unknown", zap.Uint64("request_id", r.ID), zap.Error(err))
		return nil, err
	}
	approved, err := s.requests.Approve(s.db(context.WithoutCancel(ctx)), r.ID, e.ID, s.now())
	if err != nil {
		return nil, err
	}
	if !approved {
		return s.settled(ctx, id)
	}
	return s.answer(ctx, id)
}

// settled answers an approval that found request id held or closed: an
// approved request as it is, any other refused by closed.
func (s *Service) settled(ctx context.Context, id uint64) (*Request, error) {
	r, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	switch v := s.view(r); v.Status {
	case entity.RequestApproved:
		return v, nil
	default:
		return nil, closed(v.Status)
	}
}

// closed refuses a change to a request in status. One being approved, or
// pending again after an approval platform refused, may be tried again; an
// approved, rejected or expired one is closed.
func closed(status string) error {
	if status == entity.RequestApproving || status == entity.RequestPending {
		return errorx.Errorf(apierr.CodeApprovalInProgress, "the request is being approved: try again in a minute")
	}
	return errorx.Errorf(apierr.CodeRequestClosed, "the request is "+status)
}

// answer is request id as it is now.
func (s *Service) answer(ctx context.Context, id uint64) (*Request, error) {
	r, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.view(r), nil
}

// Reject closes a pending request without moving money, with a reason:
// whoever asked (withdrawing it) or an admin who could approve it. One
// being approved is ApprovalInProgress, one already closed RequestClosed.
func (s *Service) Reject(ctx context.Context, by members.Actor, id uint64, reason string) (*Request, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "a reason is required")
	}
	r, err := s.find(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.RequestedBy != by.Admin.ID {
		in := members.AdjustInput{Kind: r.Kind, Amount: r.Amount, Reason: r.Reason, IdempotencyKey: r.IdempotencyKey}
		if _, _, err := s.members.CheckAdjust(ctx, by, r.MemberID, in); err != nil {
			return nil, err
		}
	}
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		ok, err := s.requests.Reject(tx, r.ID, by.Admin.ID, by.Admin.Email, reason, s.now())
		if err != nil {
			return err
		}
		if !ok {
			cur, err := s.requests.Find(tx, r.ID)
			if err != nil {
				return err
			}
			return closed(s.view(cur).Status)
		}
		return s.audit.Record(tx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionAdjustReject,
			TargetType: audit.TargetMember, TargetID: strconv.FormatUint(r.MemberID, 10),
			After:  map[string]any{"request_id": strconv.FormatUint(r.ID, 10), "status": entity.RequestRejected},
			Reason: reason, IP: by.IP})
	})
	if err != nil {
		return nil, err
	}
	return s.answer(ctx, id)
}
