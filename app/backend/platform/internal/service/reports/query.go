package reports

import (
	"context"
	"strconv"
	"time"

	"slotdemo/platform/internal/dao/reportd"
	"slotdemo/platform/internal/model/entity"

	"github.com/thor0155/go-framework/errorx"
)

// Groups of the summary.
const (
	GroupDay   = "day"
	GroupMonth = "month"
	GroupYear  = "year"
)

// How long a range may be: 400 days by day (and for the other reports), 36
// months by month, 10 years by year.
const (
	maxDays   = 400
	maxMonths = 36
	maxYears  = 10
)

func invalid(msg string) error { return errorx.Errorf(errorx.ErrorCodeInvalidRequest, msg) }

// Range is a span of report days, from and to included.
type Range struct{ From, To time.Time }

// ParseRange reads from and to (YYYY-MM-DD) and checks the range for group
// ("" for the reports that are not grouped: by day's limit).
func ParseRange(from, to, group string) (Range, error) {
	f, err1 := time.Parse(time.DateOnly, from)
	t, err2 := time.Parse(time.DateOnly, to)
	if err1 != nil || err2 != nil {
		return Range{}, invalid("from and to: YYYY-MM-DD")
	}
	if t.Before(f) {
		return Range{}, invalid("to is before from")
	}
	switch group {
	case GroupMonth:
		if months := (t.Year()-f.Year())*12 + int(t.Month()-f.Month()) + 1; months > maxMonths {
			return Range{}, invalid("at most " + strconv.Itoa(maxMonths) + " months")
		}
	case GroupYear:
		if t.Year()-f.Year()+1 > maxYears {
			return Range{}, invalid("at most " + strconv.Itoa(maxYears) + " years")
		}
	default:
		if int(t.Sub(f).Hours()/24)+1 > maxDays {
			return Range{}, invalid("at most " + strconv.Itoa(maxDays) + " days")
		}
	}
	return Range{From: f, To: t}, nil
}

// Figures are the gaming figures of a period, a game or a player. Bets are
// net of rollbacks; RTP is Wins / Bets (0 without bets).
type Figures struct {
	Bets    int64   `json:"bets"`
	Wins    int64   `json:"wins"`
	GGR     int64   `json:"ggr"`
	RTP     float64 `json:"rtp"`
	Rounds  int64   `json:"rounds"`
	Players int64   `json:"players"`
}

func figures(p reportd.PeriodPlay) Figures {
	f := Figures{Bets: p.Bets - p.Rollbacks, Wins: p.Wins, Rounds: p.Rounds, Players: p.Players}
	f.GGR = f.Bets - f.Wins
	if f.Bets > 0 {
		f.RTP = float64(f.Wins) / float64(f.Bets)
	}
	return f
}

// Period is one row of the summary. Bonuses are the signup bonuses and the
// bonuses admins gave; NGR is GGR - Bonuses. Adjustments (corrections) are
// apart and not in NGR. Closed says every day of the period is closed:
// its figures no longer change.
type Period struct {
	Period string `json:"period"` // 2026-12-14, 2026-12 or 2026
	Figures
	Bonuses     int64 `json:"bonuses"`
	NGR         int64 `json:"ngr"`
	Adjustments int64 `json:"adjustments"`
	Deposits    int64 `json:"deposits"`
	NewWallets  int64 `json:"new_wallets"`
	Closed      bool  `json:"closed"`
}

func periodFormat(group string) (string, string) {
	switch group {
	case GroupMonth:
		return reportd.PeriodMonth, "2006-01"
	case GroupYear:
		return reportd.PeriodYear, "2006"
	default:
		return reportd.PeriodDay, time.DateOnly
	}
}

// Summary is one row per period of r, every period listed, with or without
// play.
func (s *Service) Summary(ctx context.Context, r Range, group string) ([]Period, error) {
	sqlFmt, goFmt := periodFormat(group)
	var out []Period
	index := map[string]*Period{}
	days := map[string]int64{} // days of the range in each period
	for d := r.From; !d.After(r.To); d = d.AddDate(0, 0, 1) {
		key := d.Format(goFmt)
		if _, ok := index[key]; !ok {
			out = append(out, Period{Period: key})
		}
		index[key] = nil
		days[key]++
	}
	for i := range out {
		index[out[i].Period] = &out[i]
	}
	db := s.db(ctx)
	play, err := s.dao.Play(db, r.From, r.To, sqlFmt)
	if err != nil {
		return nil, err
	}
	for _, p := range play {
		if row := index[p.Key]; row != nil {
			row.Figures = figures(p)
		}
	}
	wallet, err := s.dao.Wallet(db, r.From, r.To, sqlFmt)
	if err != nil {
		return nil, err
	}
	for _, w := range wallet {
		row := index[w.Key]
		if row == nil {
			continue
		}
		switch w.Type {
		case entity.LedgerSignupBonus, entity.LedgerBonus:
			row.Bonuses += w.Amount
		case entity.LedgerAdminAdjust:
			row.Adjustments += w.Amount
		case entity.LedgerDeposit:
			row.Deposits += w.Amount
		}
	}
	reported, err := s.dao.Days(db, r.From, r.To, sqlFmt)
	if err != nil {
		return nil, err
	}
	for _, d := range reported {
		if row := index[d.Key]; row != nil {
			row.NewWallets = d.NewWallets
			row.Closed = d.Closed == days[d.Key]
		}
	}
	for i := range out {
		out[i].NGR = out[i].GGR - out[i].Bonuses
	}
	return out, nil
}

// Game is one game's figures; Provider is "" for a game no longer in the
// catalog.
type Game struct {
	GameCode string `json:"game_code"`
	Provider string `json:"provider"`
	Figures
}

// Games is each game played in r, the most bet first.
func (s *Service) Games(ctx context.Context, r Range) ([]Game, error) {
	list, err := s.dao.Games(s.db(ctx), r.From, r.To)
	if err != nil {
		return nil, err
	}
	out := make([]Game, len(list))
	for i, g := range list {
		out[i] = Game{GameCode: g.Key, Provider: g.Provider, Figures: figures(g.PeriodPlay)}
	}
	return out, nil
}

// Player is one player's figures over a range (Players is not set).
type Player struct {
	UserID string `json:"user_id"`
	Bets   int64  `json:"bets"`
	Wins   int64  `json:"wins"`
	GGR    int64  `json:"ggr"`
	Rounds int64  `json:"rounds"`
}

// Player sorts and their order expressions.
var playerOrder = map[string]string{
	"ggr":  "SUM(bets) - SUM(rollbacks) - SUM(wins)",
	"bets": "SUM(bets) - SUM(rollbacks)",
	"wins": "SUM(wins)",
}

// MaxPlayers is the most players the ranking lists.
const MaxPlayers = 100

// Players is the top limit players of r by sort (ggr, bets or wins).
func (s *Service) Players(ctx context.Context, r Range, sort string, limit int) ([]Player, error) {
	order, ok := playerOrder[sort]
	if !ok {
		return nil, invalid("sort: ggr, bets or wins")
	}
	if limit < 1 || limit > MaxPlayers {
		return nil, invalid("limit: 1 to " + strconv.Itoa(MaxPlayers))
	}
	list, err := s.dao.Players(s.db(ctx), r.From, r.To, order, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Player, len(list))
	for i, p := range list {
		f := figures(p)
		out[i] = Player{UserID: p.Key, Bets: f.Bets, Wins: f.Wins, GGR: f.GGR, Rounds: f.Rounds}
	}
	return out, nil
}

// Deposit is a top-up credited to a wallet, for reconciling with payment.
type Deposit struct {
	OrderID   string    `json:"order_id"`
	UserID    string    `json:"user_id"`
	Amount    int64     `json:"amount"`
	LedgerID  string    `json:"ledger_id"`
	CreatedAt time.Time `json:"created_at"`
}

// MaxDeposits is the most deposits one page holds.
const MaxDeposits = 1000

// DepositPage is a page of deposits. NextAfter is the after of the next
// page, "" on the last one.
type DepositPage struct {
	Deposits  []Deposit `json:"deposits"`
	NextAfter string    `json:"next_after"`
}

// Deposits is the deposit entries of r's days after the entry after ("" or
// "0" from the first), at most limit, in ledger order. Pages by ID rather
// than offset, so no entry is seen twice. On a closed day (over for
// closeAfter, as Rebuild waits for) no entry is skipped either. A day not
// yet closed may: IDs are given out at insert, not at commit, so an entry
// can commit after a page that ends past its ID was read, even just after
// midnight. Reconciliation therefore checks a day only once it is closed.
func (s *Service) Deposits(ctx context.Context, r Range, after string, limit int) (*DepositPage, error) {
	var afterID uint64
	if after != "" {
		id, err := strconv.ParseUint(after, 10, 64)
		if err != nil {
			return nil, invalid("after: a ledger ID")
		}
		afterID = id
	}
	if limit < 1 || limit > MaxDeposits {
		return nil, invalid("limit: 1 to " + strconv.Itoa(MaxDeposits))
	}
	start, _ := s.Bounds(r.From)
	_, end := s.Bounds(r.To)
	list, err := s.dao.Deposits(s.db(ctx), start, end, afterID, limit+1)
	if err != nil {
		return nil, err
	}
	page := &DepositPage{Deposits: make([]Deposit, 0, min(len(list), limit))}
	for i, e := range list {
		if i == limit {
			page.NextAfter = page.Deposits[limit-1].LedgerID
			break
		}
		page.Deposits = append(page.Deposits, Deposit{OrderID: e.RefID, UserID: strconv.FormatUint(e.UserID, 10),
			Amount: e.Amount, LedgerID: strconv.FormatUint(e.ID, 10), CreatedAt: e.CreatedAt})
	}
	return page, nil
}

// RebuildRange rebuilds every day of r, closed days too: after a fix to the
// data. A day after today is refused.
func (s *Service) RebuildRange(ctx context.Context, r Range) ([]*Rebuilt, error) {
	if r.To.After(s.DayOf(s.now())) {
		return nil, invalid("to is after today")
	}
	var out []*Rebuilt
	for d := r.From; !d.After(r.To); d = d.AddDate(0, 0, 1) {
		got, err := s.Rebuild(ctx, d, true)
		if err != nil {
			return out, err
		}
		out = append(out, got)
	}
	return out, nil
}
