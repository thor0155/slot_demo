// Package entity maps the platform_db tables. Money columns are int64 cents.
package entity

import (
	"regexp"
	"time"
)

type Wallet struct {
	UserID    uint64 `gorm:"primaryKey;autoIncrement:false"`
	Balance   int64
	Version   uint64
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (*Wallet) TableName() string { return "wallets" }

// Ledger entry types.
const (
	LedgerSignupBonus = "signup_bonus"
	LedgerBet         = "bet"
	LedgerPayout      = "payout"
	LedgerBetRollback = "bet_rollback"
	LedgerDeposit     = "deposit"
	LedgerAdminAdjust = "admin_adjust" // a correction
	LedgerBonus       = "bonus"        // credits the operator gives away
)

// Ledger reference types.
const (
	RefRound   = "round"
	RefPayment = "payment"
	RefAdmin   = "admin"
	RefWallet  = "wallet"
)

type LedgerEntry struct {
	ID             uint64 `gorm:"primaryKey"`
	UserID         uint64
	Type           string
	Amount         int64
	BalanceAfter   int64
	RefType        string
	RefID          string // round: "{game_code}:{round_id}"; payment: order ID; admin: idempotency key
	GameCode       string // a round's entry: its game; "" for the others
	IdempotencyKey string
	Operator       string
	Remark         string
	CreatedAt      time.Time
}

func (*LedgerEntry) TableName() string { return "wallet_ledger" }

// Round statuses.
const (
	RoundOpen   = "open"
	RoundClosed = "closed"
)

// Round modes: how the round was played.
const (
	RoundModeSettle = "settle" // one settle call
	RoundModeTx     = "tx"     // debit, credit and rollback calls
)

// Round is one game round, unique on (GameCode, RoundID). Bet is the net bet
// (debits minus rolled back debits), Win the total credited. BalanceAfter is
// the balance after the round's last change.
type Round struct {
	ID           uint64 `gorm:"primaryKey"`
	GameCode     string
	RoundID      string
	UserID       uint64
	Status       string
	Mode         string
	Bet          int64
	Win          int64
	BalanceAfter int64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (*Round) TableName() string { return "rounds" }

// Round transaction types.
const (
	TxDebit    = "debit"
	TxCredit   = "credit"
	TxRollback = "rollback"
)

// RoundTx is one debit, credit or rollback call, unique on (GameCode, TxID).
// It stores the answer, so a retry answers exactly what the first call did.
type RoundTx struct {
	ID       uint64 `gorm:"primaryKey"`
	GameCode string
	TxID     string
	RoundID  string
	UserID   uint64
	Type     string
	Amount   int64
	// RefTxID is the debit a rollback reverses; nil for other types. Unique
	// per game, so a debit is rolled back at most once.
	RefTxID      *string
	Final        bool   // credit: closed the round
	LedgerID     uint64 // 0: no ledger entry (zero amount, or a rollback of an unknown debit)
	BalanceAfter int64
	CreatedAt    time.Time
}

func (*RoundTx) TableName() string { return "round_transactions" }

// gameCodePattern is a game code, e.g. "cosmic-cascade". The catalog and the
// round calls share it, so every game in the catalog can be played.
var gameCodePattern = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)

// GameCodeRule describes a valid game code, for error messages.
const GameCodeRule = "1-32 characters of [a-z0-9-]"

// ValidGameCode reports whether code is a valid game code.
func ValidGameCode(code string) bool { return gameCodePattern.MatchString(code) }

// Game statuses: active games can be played; a game in maintenance is listed
// but cannot be launched; hidden games are not listed.
const (
	GameActive      = "active"
	GameMaintenance = "maintenance"
	GameHidden      = "hidden"
)

type Game struct {
	Code         string `gorm:"primaryKey"`
	ProviderCode string // the provider that brought the game
	Name         string
	Status       string
	Sort         int
	// LaunchURL is the game's front end; a launch adds ?launch=<token>&lang=.
	LaunchURL string
	// IconHash is the hex SHA-256 of the game's icon; empty: no icon.
	IconHash string
	// The game's info for players, from its provider
	// (docs/13-provider-integration.md#game-info); RTPBP 0: none yet.
	RTPBP       int `gorm:"column:rtp_bp"` // return to player in basis points: 9600 is 96.00%
	Volatility  string
	MaxWinX     int               // the maximum win, in total bets
	Description map[string]string `gorm:"serializer:json"` // by language: en, zh-TW
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (*Game) TableName() string { return "games" }

// GameIcon is the image a provider uploaded for its game, served to players
// by platform itself (docs/13-provider-integration.md#game-icons).
type GameIcon struct {
	GameCode    string `gorm:"primaryKey"`
	ContentType string // image/png, image/jpeg or image/webp
	Data        []byte
	Hash        string // hex SHA-256 of Data
	UpdatedAt   time.Time
}

func (*GameIcon) TableName() string { return "game_icons" }

// Provider statuses: a suspended provider's calls are refused.
const (
	ProviderActive    = "active"
	ProviderSuspended = "suspended"
)

// Provider brings games to the platform and calls the provider API with a
// signed credential (pkg/providerapi).
type Provider struct {
	Code      string `gorm:"primaryKey"`
	Name      string
	Status    string
	SecretEnc []byte // sealed with the provider secret key; nil until one is set
	// CallbackURL receives the provider's balance callbacks; empty: none.
	CallbackURL string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (*Provider) TableName() string { return "providers" }

// Provider callback statuses.
const (
	CallbackPending   = "pending"
	CallbackDelivered = "delivered"
	CallbackFailed    = "failed" // still undelivered at ExpiresAt
)

// ProviderCallback is one balance change to deliver to one provider.
type ProviderCallback struct {
	ID            uint64 `gorm:"primaryKey"`
	ProviderCode  string
	LedgerID      uint64
	Payload       []byte // the JSON body sent
	Status        string
	Attempts      int
	NextAttemptAt time.Time
	ExpiresAt     time.Time
	LastError     string
	CreatedAt     time.Time
	DeliveredAt   *time.Time
}

func (*ProviderCallback) TableName() string { return "provider_callbacks" }

// TestPlayer is a player account kept for testing providers' games: only
// these get test launches.
type TestPlayer struct {
	UserID    uint64 `gorm:"primaryKey;autoIncrement:false"`
	Operator  string
	Note      string
	CreatedAt time.Time
}

func (*TestPlayer) TableName() string { return "test_players" }

// ProviderPlayer records that a player opened one of the provider's games.
type ProviderPlayer struct {
	ProviderCode string `gorm:"primaryKey"`
	UserID       uint64 `gorm:"primaryKey;autoIncrement:false"`
	CreatedAt    time.Time
}

func (*ProviderPlayer) TableName() string { return "provider_players" }

type Announcement struct {
	ID       uint64 `gorm:"primaryKey"`
	Text     string
	Sort     int
	StartsAt *time.Time
	EndsAt   *time.Time
	Operator string
	// IdempotencyKey is the creator's key: a retried create returns the
	// first announcement. NULL when made without one.
	IdempotencyKey *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (*Announcement) TableName() string { return "announcements" }

// Report day statuses: open days are rebuilt, closed ones only on request.
const (
	ReportOpen   = "open"
	ReportClosed = "closed"
)

// ReportDay is one report day (docs/12-accounting.md). Day is the calendar
// date at midnight UTC; the day itself runs in the report timezone.
type ReportDay struct {
	Day        time.Time `gorm:"type:date;primaryKey"`
	Status     string
	Bets       int64 // net of rollbacks
	Wins       int64
	Rounds     int64
	Players    int64
	NewWallets int64
	RebuiltAt  time.Time
}

func (*ReportDay) TableName() string { return "report_days" }

// ReportPlayerDaily is one player's play of one game on one day.
type ReportPlayerDaily struct {
	Day       time.Time `gorm:"type:date;primaryKey"`
	UserID    uint64    `gorm:"primaryKey;autoIncrement:false"`
	GameCode  string    `gorm:"primaryKey"`
	Bets      int64     // bet entries, before rollbacks
	Wins      int64
	Rollbacks int64
	Rounds    int64 // rounds started that day
}

func (*ReportPlayerDaily) TableName() string { return "report_player_daily" }

// ReportWalletDaily is one ledger entry type on one day.
type ReportWalletDaily struct {
	Day     time.Time `gorm:"type:date;primaryKey"`
	Type    string    `gorm:"primaryKey"`
	Entries int64
	Amount  int64
}

func (*ReportWalletDaily) TableName() string { return "report_wallet_daily" }
