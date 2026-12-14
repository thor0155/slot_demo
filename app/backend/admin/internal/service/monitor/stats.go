package monitor

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/cockroachdb/errors"
	"github.com/redis/go-redis/v9"
)

// Redis keys. They share the hash tag {dash}, so the script that records a
// round may touch them all on a Redis cluster too.
const (
	keyPrefix  = "admin:{dash}:"
	keySeen    = keyPrefix + "seen:"    // + game:round → 1, the rounds counted
	keyDay     = keyPrefix + "day:"     // + yyyymmdd → hash bet, win, rounds
	keyMinute  = keyPrefix + "min:"     // + yyyymmddHHMM → hash bet, win, rounds
	keyPlayers = keyPrefix + "players:" // + yyyymmdd → HyperLogLog of user IDs
	keyFeed    = keyPrefix + "feed"     // the latest rounds, newest first (JSON)
	keyBigWins = keyPrefix + "bigwins"  // the latest big wins, newest first (JSON)
)

const (
	// seenTTL outlasts the PLATFORM stream's 7 days, so a redelivered event
	// is still recognised.
	seenTTL   = 8 * 24 * time.Hour
	dayTTL    = 3 * 24 * time.Hour
	minuteTTL = 3 * time.Hour
	// FeedSize and BigWinsSize are how many rounds the feeds keep.
	FeedSize    = 50
	BigWinsSize = 20
	// Minutes is how many minutes the trend covers, the current one last.
	Minutes = 60
)

// record counts a round once: the seen key makes a redelivered event a no-op.
// KEYS: seen, day, minute, players, feed, bigwins. ARGV: seenTTL, dayTTL,
// minuteTTL (seconds), bet, win, user ID, the round as JSON, big ("1"),
// feed size, big wins size. It answers 1 when it counted the round.
var record = redis.NewScript(`
if not redis.call('SET', KEYS[1], '1', 'NX', 'EX', ARGV[1]) then return 0 end
for _, k in ipairs({KEYS[2], KEYS[3]}) do
  redis.call('HINCRBY', k, 'bet', ARGV[4])
  redis.call('HINCRBY', k, 'win', ARGV[5])
  redis.call('HINCRBY', k, 'rounds', 1)
end
redis.call('EXPIRE', KEYS[2], ARGV[2])
redis.call('EXPIRE', KEYS[3], ARGV[3])
redis.call('PFADD', KEYS[4], ARGV[6])
redis.call('EXPIRE', KEYS[4], ARGV[2])
redis.call('LPUSH', KEYS[5], ARGV[7])
redis.call('LTRIM', KEYS[5], 0, tonumber(ARGV[9]) - 1)
if ARGV[8] == '1' then
  redis.call('LPUSH', KEYS[6], ARGV[7])
  redis.call('LTRIM', KEYS[6], 0, tonumber(ARGV[10]) - 1)
end
return 1
`)

// Stats keeps the dashboard's figures in Redis: per day and per minute, in
// the report timezone, from the rounds platform closes.
type Stats struct {
	rdb    func() redis.UniversalClient // the client exists once Redis is up
	loc    *time.Location
	bigWin int64
}

func NewStats(rdb func() redis.UniversalClient, loc *time.Location, bigWinMultiple int64) *Stats {
	return &Stats{rdb: rdb, loc: loc, bigWin: bigWinMultiple}
}

// Big says whether a round is a big win: a bet, and a win of at least the
// big win multiple of it.
func (s *Stats) Big(bet, win int64) bool { return bet > 0 && win >= bet*s.bigWin }

func dayOf(t time.Time) string    { return t.Format("20060102") }
func minuteOf(t time.Time) string { return t.Format("200601021504") }

// Record counts r, unless it was counted already. It answers whether it did.
func (s *Stats) Record(ctx context.Context, r *Round) (bool, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return false, errors.WithStack(err)
	}
	at := time.UnixMilli(r.ClosedAt).In(s.loc)
	big := "0"
	if r.Big {
		big = "1"
	}
	keys := []string{keySeen + r.GameCode + ":" + r.RoundID, keyDay + dayOf(at), keyMinute + minuteOf(at),
		keyPlayers + dayOf(at), keyFeed, keyBigWins}
	n, err := record.Run(ctx, s.rdb(), keys, int64(seenTTL/time.Second), int64(dayTTL/time.Second),
		int64(minuteTTL/time.Second), r.Bet, r.Win, r.UserID, b, big, FeedSize, BigWinsSize).Int()
	if err != nil {
		return false, errors.WithStack(err)
	}
	return n == 1, nil
}

func atoi(v string) int64 {
	n, _ := strconv.ParseInt(v, 10, 64)
	return n
}

// Figures reads today's totals and the trend at now (Online is left 0).
func (s *Stats) Figures(ctx context.Context, now time.Time) (*Dashboard, error) {
	now = now.In(s.loc)
	pipe := s.rdb().Pipeline()
	day := pipe.HGetAll(ctx, keyDay+dayOf(now))
	players := pipe.PFCount(ctx, keyPlayers+dayOf(now))
	start := now.Truncate(time.Minute).Add(-(Minutes - 1) * time.Minute)
	mins := make([]*redis.MapStringStringCmd, Minutes)
	for i := range mins {
		mins[i] = pipe.HGetAll(ctx, keyMinute+minuteOf(start.Add(time.Duration(i)*time.Minute)))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	d := &Dashboard{At: now.UnixMilli(), Minutes: make([]Minute, Minutes)}
	t := day.Val()
	d.Today = Today{Date: now.Format(time.DateOnly), Bet: atoi(t["bet"]), Win: atoi(t["win"]), Rounds: atoi(t["rounds"]),
		Players: players.Val()}
	d.Today.GGR = d.Today.Bet - d.Today.Win
	if d.Today.Bet > 0 {
		d.Today.RTP = float64(d.Today.Win) / float64(d.Today.Bet)
	}
	for i, c := range mins {
		m := c.Val()
		d.Minutes[i] = Minute{At: start.Add(time.Duration(i) * time.Minute).UnixMilli(), Bet: atoi(m["bet"]),
			Win: atoi(m["win"]), Rounds: atoi(m["rounds"])}
	}
	return d, nil
}

// Feed reads the latest rounds and big wins, newest first.
func (s *Stats) Feed(ctx context.Context) (*Feed, error) {
	pipe := s.rdb().Pipeline()
	rounds := pipe.LRange(ctx, keyFeed, 0, FeedSize-1)
	bigs := pipe.LRange(ctx, keyBigWins, 0, BigWinsSize-1)
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	f := &Feed{Rounds: decode(rounds.Val()), BigWins: decode(bigs.Val())}
	return f, nil
}

func decode(list []string) []Round {
	out := make([]Round, 0, len(list))
	for _, v := range list {
		var r Round
		if json.Unmarshal([]byte(v), &r) == nil {
			out = append(out, r)
		}
	}
	return out
}
