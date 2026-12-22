// Package members is the members page of the admin web: members (auth),
// their wallets (platform), bans and wallet adjustments. Each write is a
// call to the service owning the data, then an audit entry: the two share no
// transaction, so the entry is written once the service has applied the
// change, and a retried adjustment is recorded once (by its ledger entry).
package members

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/rbac"
	"slotdemo/admin/internal/service/upstream"
	"slotdemo/pkg/apierr"
	authv1 "slotdemo/pkg/pb/slotdemo/auth/v1"
	commonv1 "slotdemo/pkg/pb/slotdemo/common/v1"
	gamev1 "slotdemo/pkg/pb/slotdemo/game/v1"
	paymentv1 "slotdemo/pkg/pb/slotdemo/payment/v1"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/pkg/pbx"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/errorx"
	"go.uber.org/zap"
)

var ProvideSet = wire.NewSet(NewService, NewRecords)

// Member statuses, as auth keeps them.
const (
	StatusPending = "pending"
	StatusActive  = "active"
	StatusBanned  = "banned"
)

// CreditCents is the number of cents in one credit: wallets count cents.
const CreditCents = 100

// Member is a player account.
type Member struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Nickname    string     `json:"nickname"`
	Status      string     `json:"status"`
	TotpEnabled bool       `json:"totp_enabled"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

// Login is one sign-in attempt.
type Login struct {
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent"`
	Result    string    `json:"result"`
	CreatedAt time.Time `json:"created_at"`
}

// Wallet is a member's balance in cents.
type Wallet struct {
	Balance   int64     `json:"balance"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Detail is a member with the sign-in state, the latest logins and the
// wallet (none while the member is pending: platform opens a wallet, with
// the signup bonus, on the first read).
type Detail struct {
	Member
	LastLoginIP      string     `json:"last_login_ip"`
	FailedLoginCount uint32     `json:"failed_login_count"`
	LockedUntil      *time.Time `json:"locked_until,omitempty"`
	RecentLogins     []Login    `json:"recent_logins"`
	Wallet           *Wallet    `json:"wallet"`
}

// LedgerEntry is a wallet change, as platform keeps it.
type LedgerEntry struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	Type         string    `json:"type"`
	Amount       int64     `json:"amount"`
	BalanceAfter int64     `json:"balance_after"`
	RefType      string    `json:"ref_type"`
	RefID        string    `json:"ref_id"`
	Operator     string    `json:"operator,omitempty"`
	Remark       string    `json:"remark,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// ledgerTypes are the ledger entry types, as platform keeps them.
var ledgerTypes = map[string]platformv1.LedgerType{
	"signup_bonus": platformv1.LedgerType_LEDGER_TYPE_SIGNUP_BONUS,
	"bet":          platformv1.LedgerType_LEDGER_TYPE_BET,
	"payout":       platformv1.LedgerType_LEDGER_TYPE_PAYOUT,
	"bet_rollback": platformv1.LedgerType_LEDGER_TYPE_BET_ROLLBACK,
	"deposit":      platformv1.LedgerType_LEDGER_TYPE_DEPOSIT,
	"admin_adjust": platformv1.LedgerType_LEDGER_TYPE_ADMIN_ADJUST,
	"bonus":        platformv1.LedgerType_LEDGER_TYPE_BONUS,
}

func ledgerEntryOf(e *platformv1.LedgerEntry) LedgerEntry {
	out := LedgerEntry{
		ID: strconv.FormatUint(e.GetId(), 10), UserID: strconv.FormatUint(e.GetUserId(), 10),
		Amount: e.GetAmount(), BalanceAfter: e.GetBalanceAfter(), RefType: e.GetRefType(), RefID: e.GetRefId(),
		Operator: e.GetOperator(), Remark: e.GetRemark(), CreatedAt: e.GetCreatedAt().AsTime(),
	}
	for name, t := range ledgerTypes {
		if t == e.GetType() {
			out.Type = name
		}
	}
	return out
}

// adjustKinds are the adjustment kinds, as platform takes them.
var adjustKinds = map[string]platformv1.AdjustKind{
	AdjustBonus:      platformv1.AdjustKind_ADJUST_KIND_BONUS,
	AdjustCorrection: platformv1.AdjustKind_ADJUST_KIND_CORRECTION,
}

// Actor is the admin making a change.
type Actor = admins.Actor

type Service struct {
	cfg    *config.Config
	up     *upstream.Services
	audit  *audit.Service
	logger *zap.Logger
}

func NewService(cfg *config.Config, up *upstream.Services, au *audit.Service, logger *zap.Logger) *Service {
	return &Service{cfg: cfg, up: up, audit: au, logger: logger.Named("members")}
}

// List pages through members; keyword matches the email or nickname.
func (s *Service) List(ctx context.Context, keyword, status string, page, size int) ([]Member, *upstream.Page, error) {
	st, err := statusOf(status)
	if err != nil {
		return nil, nil, err
	}
	res, err := s.up.Users.ListUsers(ctx, &authv1.ListUsersRequest{Page: pbx.Request(page, size), Keyword: keyword, Status: st})
	if err != nil {
		return nil, nil, err
	}
	list := make([]Member, len(res.GetUsers()))
	for i, u := range res.GetUsers() {
		list[i] = MemberOf(u)
	}
	p := res.GetPage()
	return list, &upstream.Page{Page: int(p.GetPage()), Size: int(p.GetSize()), Total: p.GetTotal()}, nil
}

func (s *Service) member(ctx context.Context, id uint64) (*Detail, error) {
	res, err := s.up.Users.GetUser(ctx, &authv1.GetUserRequest{Id: id})
	if err != nil {
		return nil, err
	}
	return detailOf(res.GetUser()), nil
}

// Get returns a member with the wallet.
func (s *Service) Get(ctx context.Context, id uint64) (*Detail, error) {
	d, err := s.member(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.Status != StatusPending {
		res, err := s.up.Wallets.GetWallet(ctx, &platformv1.GetWalletRequest{UserId: id})
		if err != nil {
			return nil, err
		}
		d.Wallet = &Wallet{Balance: res.GetWallet().GetBalance(), UpdatedAt: res.GetWallet().GetUpdatedAt().AsTime()}
	}
	if d.RecentLogins == nil {
		d.RecentLogins = []Login{}
	}
	return d, nil
}

// SetStatus bans (status banned) or unbans (active) a member. A ban ends
// the member's sessions at once (auth revokes every token).
//
// The entry is written after auth applied the change, so a failed write
// leaves a change unrecorded, and the admin's retry then finds nothing to
// change. A call that changes nothing therefore compares the status with the
// last one recorded (a member without entries was active) and records a
// difference: the change the earlier attempt made.
func (s *Service) SetStatus(ctx context.Context, by Actor, id uint64, status, reason string) (*Member, error) {
	if status != StatusActive && status != StatusBanned {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "status must be active or banned")
	}
	reason, err := needReason(reason)
	if err != nil {
		return nil, err
	}
	before, err := s.member(ctx, id)
	if err != nil {
		return nil, err
	}
	st, err := statusOf(status)
	if err != nil {
		return nil, err
	}
	res, err := s.up.Users.SetUserStatus(ctx, &authv1.SetUserStatusRequest{Id: id, Status: st})
	if err != nil {
		return nil, err
	}
	after := MemberOf(res.GetUser())
	from := before.Status
	if from == after.Status {
		recorded, err := s.audit.LatestAfter(ctx, audit.ActionMemberStatus, audit.TargetMember, after.ID, "$.status")
		if err != nil {
			return nil, err
		}
		if recorded == "" {
			recorded = StatusActive
		}
		if recorded == after.Status {
			return &after, nil
		}
		from = recorded
	}
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionMemberStatus,
		TargetType: audit.TargetMember, TargetID: after.ID, Before: map[string]string{"status": from},
		After: map[string]string{"status": after.Status}, Reason: reason, IP: by.IP})
	if err != nil {
		return nil, err
	}
	if after.Status == StatusBanned {
		// auth has ended the member's tokens, and game refuses the next
		// message of a session; this closes the sessions now. A failure
		// leaves them to that refusal, so it does not fail the ban.
		if _, err := s.kick(ctx, id, gamev1.KickReason_KICK_REASON_BANNED); err != nil {
			s.logger.Warn("kick a banned member", zap.Uint64("member", id), zap.Error(err))
		}
	}
	return &after, nil
}

// ResetTOTP turns a member's two-step verification off, for a member who
// lost the authenticator and every recovery code; the admin checked who
// they are first (the reason says how). auth clears the secret and the
// recovery codes, ends every session and mails the member; the game
// sessions are closed here too.
//
// The entry is written after auth made the reset, so a failed write would
// leave it unrecorded. key (one per dialog of the admin web) makes the
// retry find it: auth answers a reset it made with the key as replayed,
// and the entry is written unless one with the key is there already.
func (s *Service) ResetTOTP(ctx context.Context, by Actor, id uint64, reason, key string) (*Member, error) {
	reason, err := needReason(reason)
	if err != nil {
		return nil, err
	}
	res, err := s.up.Users.ResetUserTotp(ctx, &authv1.ResetUserTotpRequest{Id: id, IdempotencyKey: key})
	if err != nil {
		return nil, err
	}
	after := MemberOf(res.GetUser())
	if res.GetReplayed() {
		recorded, err := s.audit.Has(ctx, audit.ActionMemberTOTP, audit.TargetMember, after.ID, "$.idempotency_key", key)
		if err != nil {
			return nil, err
		}
		if recorded {
			return &after, nil
		}
	}
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionMemberTOTP,
		TargetType: audit.TargetMember, TargetID: after.ID, Before: map[string]any{"totp_enabled": true},
		After: map[string]any{"totp_enabled": false, "idempotency_key": key}, Reason: reason, IP: by.IP})
	if err != nil {
		return nil, err
	}
	// the tokens are revoked already; this closes the game sessions now,
	// and a failure leaves them to the refusal of their next message
	if _, err := s.kick(ctx, id, gamev1.KickReason_KICK_REASON_ADMIN); err != nil {
		s.logger.Warn("kick after a totp reset", zap.Uint64("member", id), zap.Error(err))
	}
	return &after, nil
}

// kick closes the member's game sessions; game tells the player the reason.
func (s *Service) kick(ctx context.Context, id uint64, reason gamev1.KickReason) (int, error) {
	res, err := s.up.Players.KickPlayer(ctx, &gamev1.KickPlayerRequest{UserId: id, Reason: reason})
	if err != nil {
		return 0, err
	}
	return int(res.GetSessions()), nil
}

// Kick closes every game session of a member (the player can sign in again
// at once; a ban keeps them out). The entry records how many were closed.
func (s *Service) Kick(ctx context.Context, by Actor, id uint64, reason string) (int, error) {
	reason, err := needReason(reason)
	if err != nil {
		return 0, err
	}
	m, err := s.member(ctx, id)
	if err != nil {
		return 0, err
	}
	n, err := s.kick(ctx, id, gamev1.KickReason_KICK_REASON_ADMIN)
	if err != nil {
		return 0, err
	}
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionMemberKick,
		TargetType: audit.TargetMember, TargetID: m.ID, After: map[string]int{"sessions": n}, Reason: reason, IP: by.IP})
	return n, err
}

// OnlineView is a page of the players connected to game now.
type OnlineView struct {
	Count   int      `json:"count"`
	Members []Member `json:"items"`
}

// Online pages through the connected players, newest accounts first, with
// their member records (a player whose record is gone is left out).
func (s *Service) Online(ctx context.Context, page, size int) (*OnlineView, error) {
	on, err := s.up.Players.ListOnlinePlayers(ctx, &gamev1.ListOnlinePlayersRequest{})
	if err != nil {
		return nil, err
	}
	ids := slices.Clone(on.GetUserIds())
	slices.SortFunc(ids, func(a, b uint64) int { return cmp.Compare(b, a) })
	out := &OnlineView{Count: len(ids), Members: []Member{}}
	from := (page - 1) * size
	if from >= len(ids) {
		return out, nil
	}
	ids = ids[from:min(from+size, len(ids))]
	list, err := ByIDs(ctx, s.up, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Member, len(list))
	for _, m := range list {
		byID[m.ID] = m
	}
	for _, id := range ids {
		if m, ok := byID[strconv.FormatUint(id, 10)]; ok {
			out.Members = append(out.Members, m)
		}
	}
	return out, nil
}

// Adjustment kinds: a bonus is a gift to the player (a credit, counted
// against NGR in the reports); a correction fixes a mistake either way.
const (
	AdjustBonus      = "bonus"
	AdjustCorrection = "correction"
)

// AdjustInput credits (a positive amount) or debits (negative) a wallet.
// The key is the admin web's for one confirmed adjustment: a retry with it
// is applied (and recorded) once.
type AdjustInput struct {
	Kind           string // AdjustBonus or AdjustCorrection
	Amount         int64  // cents
	Reason         string
	IdempotencyKey string
}

// CheckAdjust checks an adjustment by an admin, before it is made or asked
// for, or when it is approved (then by the approver: who approves must be
// able to make it). A role with only the bonus permission may not make a
// correction; one without the unlimited permission is held to the adjust
// limit per entry. Pending members have no wallet yet; banned ones can
// still be adjusted (a correction, a seizure). It answers the member and the
// input with the reason trimmed.
func (s *Service) CheckAdjust(ctx context.Context, by Actor, id uint64, in AdjustInput) (*Detail, AdjustInput, error) {
	if in.Amount == 0 {
		return nil, in, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "amount must not be zero")
	}
	switch in.Kind {
	case AdjustCorrection:
		if !rbac.Allowed(by.Admin.Role, rbac.PermWalletAdjust) {
			return nil, in, errorx.Errorf(apierr.CodeBonusOnly, "your role may give bonuses only")
		}
	case AdjustBonus:
		if in.Amount < 0 {
			return nil, in, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "a bonus must be a credit")
		}
	default:
		return nil, in, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "kind must be bonus or correction")
	}
	limit := s.cfg.AdjustLimit * CreditCents
	if !rbac.Allowed(by.Admin.Role, rbac.PermWalletAdjustUnlimited) && (in.Amount > limit || in.Amount < -limit) {
		return nil, in, errorx.Errorf(apierr.CodeAdjustLimitExceeded, fmt.Sprintf("an adjustment is limited to %d credits", s.cfg.AdjustLimit))
	}
	reason, err := needReason(in.Reason)
	if err != nil {
		return nil, in, err
	}
	in.Reason = reason
	m, err := s.member(ctx, id)
	if err != nil {
		return nil, in, err
	}
	if m.Status == StatusPending {
		return nil, in, errorx.Errorf(apierr.CodeMemberNotVerified, "the member is not verified yet")
	}
	return m, in, nil
}

// Adjust changes a member's balance, after CheckAdjust. (One over the
// approval threshold is asked for instead: package approvals.)
func (s *Service) Adjust(ctx context.Context, by Actor, id uint64, in AdjustInput) (*LedgerEntry, error) {
	m, in, err := s.CheckAdjust(ctx, by, id, in)
	if err != nil {
		return nil, err
	}
	return s.ApplyAdjust(ctx, by, m, in, nil)
}

// Approval is the request an adjustment was approved from.
type Approval struct {
	RequestID   uint64
	RequestedBy uint64
}

// ApplyAdjust moves the money of a checked adjustment (by its idempotency
// key, so a retry moves it once) and records it once (by its ledger entry).
// An approved request's is recorded as made by the approver, with the
// request and who asked for it.
func (s *Service) ApplyAdjust(ctx context.Context, by Actor, m *Detail, in AdjustInput, approval *Approval) (*LedgerEntry, error) {
	id, err := strconv.ParseUint(m.ID, 10, 64)
	if err != nil {
		return nil, err
	}
	res, err := s.up.Wallets.AdjustWallet(ctx, &platformv1.AdjustWalletRequest{
		UserId: id, Kind: adjustKinds[in.Kind], Amount: in.Amount, Reason: in.Reason, IdempotencyKey: in.IdempotencyKey,
		Operator: "admin:" + strconv.FormatUint(by.Admin.ID, 10)})
	if err != nil {
		return nil, err
	}
	e := ledgerEntryOf(res.GetEntry())
	done, err := s.audit.Has(ctx, audit.ActionWalletAdjust, audit.TargetMember, m.ID, "$.ledger_id", e.ID)
	if err != nil || done {
		return &e, err
	}
	after := adjustAfter{Kind: in.Kind, Balance: e.BalanceAfter, Amount: e.Amount, LedgerID: e.ID}
	if approval != nil {
		after.RequestID = strconv.FormatUint(approval.RequestID, 10)
		after.RequestedBy = strconv.FormatUint(approval.RequestedBy, 10)
	}
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionWalletAdjust,
		TargetType: audit.TargetMember, TargetID: m.ID,
		Before: map[string]int64{"balance": e.BalanceAfter - e.Amount},
		After:  after, Reason: in.Reason, IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &e, nil
}

type adjustAfter struct {
	Kind     string `json:"kind"`
	Balance  int64  `json:"balance"`
	Amount   int64  `json:"amount"`
	LedgerID string `json:"ledger_id"`
	// an approved request's: which, and who asked for it
	RequestID   string `json:"request_id,omitempty"`
	RequestedBy string `json:"requested_by,omitempty"`
}

// needReason trims a reason, which every member write requires.
func needReason(r string) (string, error) {
	r = strings.TrimSpace(r)
	if r == "" {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "a reason is required")
	}
	return r, nil
}

// Records serves the record queries of the services owning the records.
type Records struct {
	up *upstream.Services
}

func NewRecords(up *upstream.Services) *Records { return &Records{up: up} }

// LedgerFilter is the ledger search, any of the filters set.
type LedgerFilter struct {
	Page, Size int
	UserID     uint64
	Type       string // a ledger entry type; "" for any
	From, To   *time.Time
}

// Ledger is the ledger search, newest first.
func (r *Records) Ledger(ctx context.Context, f LedgerFilter) ([]LedgerEntry, *upstream.Page, error) {
	t, ok := ledgerTypes[f.Type]
	if !ok && f.Type != "" {
		return nil, nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest,
			"type: signup_bonus, bet, payout, bet_rollback, deposit, admin_adjust or bonus")
	}
	res, err := r.up.Wallets.ListLedger(ctx, &platformv1.ListLedgerRequest{
		Page: pbx.Request(f.Page, f.Size), UserId: f.UserID, Type: t, From: pbx.TimePtr(f.From), To: pbx.TimePtr(f.To),
	})
	if err != nil {
		return nil, nil, err
	}
	out := make([]LedgerEntry, len(res.GetEntries()))
	for i, e := range res.GetEntries() {
		out[i] = ledgerEntryOf(e)
	}
	return out, pageOf(res.GetPage()), nil
}

// RoundFilter is the bet search: settled rounds, any of the filters set.
type RoundFilter struct {
	Page, Size int
	UserID     uint64
	GameCode   string
	MinWin     int64
	From, To   *time.Time
}

// Round is a settled spin as game records it. Amounts are in cents.
type Round struct {
	ID           string          `json:"id"`
	UserID       string          `json:"user_id"`
	GameCode     string          `json:"game_code"`
	Bet          int64           `json:"bet"`
	Win          int64           `json:"win"`
	IsFreeSpin   bool            `json:"is_free_spin"`
	BalanceAfter int64           `json:"balance_after"`
	CreatedAt    time.Time       `json:"created_at"`
	Result       json.RawMessage `json:"result,omitempty"` // a single round only
}

func roundOf(r *gamev1.Round) Round {
	out := Round{
		ID: strconv.FormatUint(r.GetId(), 10), UserID: strconv.FormatUint(r.GetUserId(), 10), GameCode: r.GetGameCode(),
		Bet: r.GetBet(), Win: r.GetWin(), IsFreeSpin: r.GetIsFreeSpin(), BalanceAfter: r.GetBalanceAfter(),
		CreatedAt: r.GetCreatedAt().AsTime(),
	}
	if r.GetResultJson() != "" {
		out.Result = json.RawMessage(r.GetResultJson())
	}
	return out
}

// Rounds is the bet search, newest first.
func (r *Records) Rounds(ctx context.Context, f RoundFilter) ([]Round, *upstream.Page, error) {
	res, err := r.up.Rounds.ListRounds(ctx, &gamev1.ListRoundsRequest{
		Page: pbx.Request(f.Page, f.Size), UserId: f.UserID, GameCode: f.GameCode, MinWin: f.MinWin,
		From: pbx.TimePtr(f.From), To: pbx.TimePtr(f.To),
	})
	if err != nil {
		return nil, nil, err
	}
	out := make([]Round, len(res.GetRounds()))
	for i, x := range res.GetRounds() {
		out[i] = roundOf(x)
	}
	return out, pageOf(res.GetPage()), nil
}

func pageOf(p *commonv1.PageInfo) *upstream.Page {
	return &upstream.Page{Page: int(p.GetPage()), Size: int(p.GetSize()), Total: p.GetTotal()}
}

// Round is one round with its result.
func (r *Records) Round(ctx context.Context, id uint64) (*Round, error) {
	res, err := r.up.Rounds.GetRound(ctx, &gamev1.GetRoundRequest{Id: id})
	if err != nil {
		return nil, err
	}
	out := roundOf(res.GetRound())
	return &out, nil
}

// OrderFilter is the top-up order search, any of the filters set.
type OrderFilter struct {
	Page, Size int
	ID, UserID uint64
	Status     string // pending, paid, credited, failed or expired; "" for any
	From, To   *time.Time
}

// Order statuses, as payment keeps them.
var orderStatuses = map[string]paymentv1.OrderStatus{
	"pending":  paymentv1.OrderStatus_ORDER_STATUS_PENDING,
	"paid":     paymentv1.OrderStatus_ORDER_STATUS_PAID,
	"credited": paymentv1.OrderStatus_ORDER_STATUS_CREDITED,
	"failed":   paymentv1.OrderStatus_ORDER_STATUS_FAILED,
	"expired":  paymentv1.OrderStatus_ORDER_STATUS_EXPIRED,
}

// Order is a top-up order with how crediting went. Amount is (simulated)
// TWD; Credits are cents.
type Order struct {
	ID              string     `json:"id"`
	UserID          string     `json:"user_id"`
	PackCode        string     `json:"pack_code"`
	Amount          int64      `json:"amount"`
	Credits         int64      `json:"credits"`
	Status          string     `json:"status"`
	Provider        string     `json:"provider"`
	ProviderTradeNo string     `json:"provider_trade_no"`
	CreditAttempts  int        `json:"credit_attempts"`
	NextCreditAt    *time.Time `json:"next_credit_at,omitempty"`
	CreditError     string     `json:"credit_error,omitempty"`
	PaidAt          *time.Time `json:"paid_at,omitempty"`
	CreditedAt      *time.Time `json:"credited_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func orderOf(o *paymentv1.Order) Order {
	out := Order{
		ID: strconv.FormatUint(o.GetId(), 10), UserID: strconv.FormatUint(o.GetUserId(), 10), PackCode: o.GetPackCode(),
		Amount: o.GetAmount(), Credits: o.GetCredits(), Provider: o.GetProvider(), ProviderTradeNo: o.GetProviderTradeNo(),
		CreditAttempts: int(o.GetCreditAttempts()), NextCreditAt: pbx.FromTimePtr(o.GetNextCreditAt()),
		CreditError: o.GetCreditError(), PaidAt: pbx.FromTimePtr(o.GetPaidAt()), CreditedAt: pbx.FromTimePtr(o.GetCreditedAt()),
		CreatedAt: o.GetCreatedAt().AsTime(), UpdatedAt: o.GetUpdatedAt().AsTime(),
	}
	for name, s := range orderStatuses {
		if s == o.GetStatus() {
			out.Status = name
		}
	}
	return out
}

// Payments is the top-up order search, newest first.
func (r *Records) Payments(ctx context.Context, f OrderFilter) ([]Order, *upstream.Page, error) {
	status, ok := orderStatuses[f.Status]
	if !ok && f.Status != "" {
		return nil, nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "status: pending, paid, credited, failed or expired")
	}
	res, err := r.up.Orders.ListOrders(ctx, &paymentv1.ListOrdersRequest{
		Page: pbx.Request(f.Page, f.Size), Id: f.ID, UserId: f.UserID, Status: status,
		From: pbx.TimePtr(f.From), To: pbx.TimePtr(f.To),
	})
	if err != nil {
		return nil, nil, err
	}
	out := make([]Order, len(res.GetOrders()))
	for i, o := range res.GetOrders() {
		out[i] = orderOf(o)
	}
	return out, pageOf(res.GetPage()), nil
}
