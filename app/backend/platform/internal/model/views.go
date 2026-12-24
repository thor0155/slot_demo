// Package model holds the API views of the platform service. IDs are strings
// and money is int64 cents (docs/07-protocol.md).
package model

import (
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/platform/internal/model/entity"
)

// ID formats a database ID for the API.
func ID(v uint64) string { return strconv.FormatUint(v, 10) }

func id(v uint64) string { return ID(v) }

// IconPath is the public path of a game's icon, relative to platform's base
// URL; nil when the game has none. v (the icon's hash) changes with the icon,
// so clients may cache the image for good.
func IconPath(g *entity.Game) *string {
	if g.IconHash == "" {
		return nil
	}
	p := "/api/platform/v1/games/" + g.Code + "/icon?v=" + IconVersion(g.IconHash)
	return &p
}

// IconVersion is the v of IconPath for an icon of that hash.
func IconVersion(hash string) string { return hash[:16] }

type WalletView struct {
	UserID    string    `json:"user_id"`
	Balance   int64     `json:"balance"`
	UpdatedAt time.Time `json:"updated_at"`
}

func NewWalletView(w *entity.Wallet) *WalletView {
	return &WalletView{UserID: id(w.UserID), Balance: w.Balance, UpdatedAt: w.UpdatedAt}
}

type LedgerView struct {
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

func NewLedgerView(e *entity.LedgerEntry) *LedgerView {
	return &LedgerView{ID: id(e.ID), UserID: id(e.UserID), Type: e.Type, Amount: e.Amount, BalanceAfter: e.BalanceAfter,
		RefType: e.RefType, RefID: e.RefID, Operator: e.Operator, Remark: e.Remark, CreatedAt: e.CreatedAt}
}

// SettleView answers a round settlement: the balance after it and the ledger
// entries it wrote (absent when the amount was zero).
type SettleView struct {
	Balance  int64  `json:"balance"`
	BetEntry string `json:"bet_entry_id,omitempty"`
	WinEntry string `json:"win_entry_id,omitempty"`
}

// RoundTxView answers a debit, credit or rollback: the balance right after
// it and the ledger entry it wrote (absent when it moved no money). A retry
// answers the same, not the current balance.
type RoundTxView struct {
	TxID    string `json:"tx_id"`
	Balance int64  `json:"balance"`
	Entry   string `json:"entry_id,omitempty"`
}

func NewRoundTxView(t *entity.RoundTx) *RoundTxView {
	v := &RoundTxView{TxID: t.TxID, Balance: t.BalanceAfter}
	if t.LedgerID != 0 {
		v.Entry = id(t.LedgerID)
	}
	return v
}

// ShowcaseView is what the lobby shows anyone, signed in or not: the listed
// games and the announcements shown now.
type ShowcaseView struct {
	Games         []*LobbyGameView         `json:"games"`
	Announcements []*LobbyAnnouncementView `json:"announcements"`
}

// LobbyView is a player's lobby: the showcase and the balance.
type LobbyView struct {
	ShowcaseView
	Balance int64 `json:"balance"`
}

type LobbyGameView struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Status string `json:"status"` // active / maintenance
	// IconURL is a path relative to platform's base URL; null: no icon.
	IconURL *string `json:"icon_url"`
	// Info is what the lobby's info dialog shows; null: the provider gave none.
	Info *GameInfoView `json:"info"`
}

func NewLobbyGameView(g *entity.Game) *LobbyGameView {
	return &LobbyGameView{Code: g.Code, Name: g.Name, Status: g.Status, IconURL: IconPath(g), Info: GameInfo(g)}
}

// GameInfoView is a game's info for players, from its provider.
type GameInfoView struct {
	RTPBP      int    `json:"rtp_bp"`     // basis points: 9600 is 96.00%
	Volatility string `json:"volatility"` // low / medium / high / very_high
	MaxWinX    int    `json:"max_win_x"`  // in total bets
	// Description is a short text by language (en, and zh-TW when given).
	Description map[string]string `json:"description"`
}

// GameInfo is g's info, or nil when its provider has given none.
func GameInfo(g *entity.Game) *GameInfoView {
	if g.RTPBP == 0 {
		return nil
	}
	return &GameInfoView{RTPBP: g.RTPBP, Volatility: g.Volatility, MaxWinX: g.MaxWinX, Description: g.Description}
}

type LobbyAnnouncementView struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

func NewLobbyAnnouncementView(a *entity.Announcement) *LobbyAnnouncementView {
	return &LobbyAnnouncementView{ID: id(a.ID), Text: a.Text}
}

// LaunchView is where to open a game: its launch URL with a one-time token.
type LaunchView struct {
	URL       string `json:"url"`
	ExpiresIn int    `json:"expires_in"` // seconds the token can be redeemed
}

// GameView is a catalog entry for admins.
type GameView struct {
	Code      string        `json:"code"`
	Provider  string        `json:"provider"`
	Name      string        `json:"name"`
	Status    string        `json:"status"`
	Sort      int           `json:"sort"`
	LaunchURL string        `json:"launch_url"`
	IconURL   *string       `json:"icon_url"`
	Info      *GameInfoView `json:"info"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

func NewGameView(g *entity.Game) *GameView {
	return &GameView{Code: g.Code, Provider: g.ProviderCode, Name: g.Name, Status: g.Status, Sort: g.Sort, LaunchURL: g.LaunchURL,
		IconURL: IconPath(g), Info: GameInfo(g), CreatedAt: g.CreatedAt, UpdatedAt: g.UpdatedAt}
}

// AnnouncementView is an announcement for admins.
type AnnouncementView struct {
	ID        string     `json:"id"`
	Text      string     `json:"text"`
	Sort      int        `json:"sort"`
	StartsAt  *time.Time `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	Operator  string     `json:"operator"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func NewAnnouncementView(a *entity.Announcement) *AnnouncementView {
	return &AnnouncementView{ID: id(a.ID), Text: a.Text, Sort: a.Sort, StartsAt: a.StartsAt, EndsAt: a.EndsAt,
		Operator: a.Operator, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt}
}

// RoundView is a round in a player's bet history. Bet is net of rolled back
// debits; balance_after is the balance after the round's last change.
type RoundView struct {
	ID           string    `json:"id"`
	GameCode     string    `json:"game_code"`
	RoundID      string    `json:"round_id"`
	Status       string    `json:"status"` // open / closed
	Bet          int64     `json:"bet"`
	Win          int64     `json:"win"`
	BalanceAfter int64     `json:"balance_after"`
	CreatedAt    time.Time `json:"created_at"`
}

func NewRoundView(r *entity.Round) *RoundView {
	return &RoundView{ID: id(r.ID), GameCode: r.GameCode, RoundID: r.RoundID, Status: r.Status, Bet: r.Bet, Win: r.Win,
		BalanceAfter: r.BalanceAfter, CreatedAt: r.CreatedAt}
}

// ProviderView is a game provider for admins. The secret is never shown,
// only whether one is set.
type ProviderView struct {
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	HasSecret   bool      `json:"has_secret"`
	CallbackURL string    `json:"callback_url"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func NewProviderView(p *entity.Provider) *ProviderView {
	return &ProviderView{Code: p.Code, Name: p.Name, Status: p.Status, HasSecret: len(p.SecretEnc) > 0,
		CallbackURL: p.CallbackURL, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

// CallbackView is one balance callback to a provider, for admins.
type CallbackView struct {
	ID            string          `json:"id"`
	LedgerID      string          `json:"ledger_id"`
	Status        string          `json:"status"`
	Attempts      int             `json:"attempts"`
	NextAttemptAt time.Time       `json:"next_attempt_at"`
	ExpiresAt     time.Time       `json:"expires_at"`
	LastError     string          `json:"last_error"`
	Payload       json.RawMessage `json:"payload"`
	CreatedAt     time.Time       `json:"created_at"`
	DeliveredAt   *time.Time      `json:"delivered_at"`
}

func NewCallbackView(c *entity.ProviderCallback) *CallbackView {
	return &CallbackView{ID: id(c.ID), LedgerID: id(c.LedgerID), Status: c.Status, Attempts: c.Attempts,
		NextAttemptAt: c.NextAttemptAt, ExpiresAt: c.ExpiresAt, LastError: c.LastError, Payload: c.Payload,
		CreatedAt: c.CreatedAt, DeliveredAt: c.DeliveredAt}
}

// ProviderGameView is one of a provider's games, as the provider sees it.
type ProviderGameView struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	LaunchURL string `json:"launch_url"`
	// IconURL is a path relative to platform's base URL; null: no icon. It
	// is served only once the game is listed.
	IconURL *string       `json:"icon_url"`
	Info    *GameInfoView `json:"info"`
}

func NewProviderGameView(g *entity.Game) *ProviderGameView {
	return &ProviderGameView{Code: g.Code, Name: g.Name, Status: g.Status, LaunchURL: g.LaunchURL, IconURL: IconPath(g),
		Info: GameInfo(g)}
}

// TestPlayerView is a player account kept for testing providers' games.
type TestPlayerView struct {
	UserID    string    `json:"user_id"`
	Operator  string    `json:"operator"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

func NewTestPlayerView(p *entity.TestPlayer) *TestPlayerView {
	return &TestPlayerView{UserID: id(p.UserID), Operator: p.Operator, Note: p.Note, CreatedAt: p.CreatedAt}
}
