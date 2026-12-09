package slot

import (
	"math"
	"math/rand/v2"
)

// Stats summarises a simulation.
type Stats struct {
	PaidSpins     int64   // rounds the player paid for
	FreeSpins     int64   // free spins played
	Wagered       int64   // total bets
	Won           int64   // total wins (base + free + scatter)
	BaseWon       int64   // wins of paid spins
	FreeWon       int64   // wins of free spins
	Hits          int64   // paid spins with any win
	Triggers      int64   // free spin features triggered
	Cascades      int64   // tumble steps across all spins
	MaxWins       int64   // features or spins that hit the cap
	TopWinX       float64 // biggest feature/spin win in total bets
	TopMultiplier int
	// SumSqX is the sum of squared round returns (in bets), where a round is
	// a paid spin plus the free spins it triggered; used for the standard error.
	SumSqX float64
}

// StdErr is the standard error of RTP().
func (s Stats) StdErr() float64 {
	n := float64(s.PaidSpins)
	mean := s.RTP()
	variance := s.SumSqX/n - mean*mean
	return math.Sqrt(variance / n)
}

func (s Stats) RTP() float64           { return float64(s.Won) / float64(s.Wagered) }
func (s Stats) HitRate() float64       { return float64(s.Hits) / float64(s.PaidSpins) }
func (s Stats) TriggerRate() float64   { return float64(s.Triggers) / float64(s.PaidSpins) }
func (s Stats) AvgCascades() float64   { return float64(s.Cascades) / float64(s.PaidSpins+s.FreeSpins) }
func (s Stats) BaseRTP() float64       { return float64(s.BaseWon) / float64(s.Wagered) }
func (s Stats) FreeRTP() float64       { return float64(s.FreeWon) / float64(s.Wagered) }
func (s Stats) TriggerEvery() float64  { return 1 / s.TriggerRate() }
func (s Stats) Add(o Stats) Stats      { return merge(s, o) }
func NewSimRNG(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)) }

// Simulate plays rounds paid spins (each followed by any free spins it
// triggers) with a 1-credit bet.
func (m *Model) Simulate(rng RNG, rounds int64) Stats {
	const bet = 100
	var s Stats
	for i := int64(0); i < rounds; i++ {
		r := m.Spin(rng, bet, State{})
		s.PaidSpins++
		s.Wagered += bet
		s.Won += r.TotalWin
		s.BaseWon += r.TotalWin
		s.Cascades += int64(len(r.Cascades))
		if r.TotalWin > 0 {
			s.Hits++
		}
		if r.Multiplier > s.TopMultiplier {
			s.TopMultiplier = r.Multiplier
		}
		feature := r.TotalWin
		if r.MaxWin {
			s.MaxWins++
		}
		st := r.Next
		if st.InFreeSpins() {
			s.Triggers++
		}
		for st.InFreeSpins() {
			fr := m.Spin(rng, bet, st)
			s.FreeSpins++
			s.Won += fr.TotalWin
			s.FreeWon += fr.TotalWin
			s.Cascades += int64(len(fr.Cascades))
			feature += fr.TotalWin
			if fr.Multiplier > s.TopMultiplier {
				s.TopMultiplier = fr.Multiplier
			}
			if fr.MaxWin {
				s.MaxWins++
			}
			st = fr.Next
		}
		x := float64(feature) / bet
		s.SumSqX += x * x
		if x > s.TopWinX {
			s.TopWinX = x
		}
	}
	return s
}

func merge(a, b Stats) Stats {
	a.PaidSpins += b.PaidSpins
	a.FreeSpins += b.FreeSpins
	a.Wagered += b.Wagered
	a.Won += b.Won
	a.BaseWon += b.BaseWon
	a.FreeWon += b.FreeWon
	a.Hits += b.Hits
	a.Triggers += b.Triggers
	a.Cascades += b.Cascades
	a.MaxWins += b.MaxWins
	a.SumSqX += b.SumSqX
	a.TopWinX = max(a.TopWinX, b.TopWinX)
	a.TopMultiplier = max(a.TopMultiplier, b.TopMultiplier)
	return a
}
