package slot

import (
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const bet = 100 // 1 credit

var (
	S  = SymbolCell(Star)
	SC = SymbolCell(Scatter)
)

// filler cycles through 8 different symbols, so it never forms a win alone
// (at most 4 of each in 30 cells).
func filler() func() Cell {
	syms := []Symbol{CrystalBlue, CrystalGreen, CrystalPurple, CrystalRed, Planet, Comet, Rocket, UFO}
	i := 0
	return func() Cell { c := SymbolCell(syms[i%len(syms)]); i++; return c }
}

// grid builds a grid from the given cells (pos → cell) and fills the rest.
func grid(cells map[int]Cell) []Cell {
	f := filler()
	g := make([]Cell, Cells)
	for i := range g {
		if c, ok := cells[i]; ok {
			g[i] = c
		} else {
			g[i] = f()
		}
	}
	return g
}

func pos(reel, row int) int { return reel*Rows + row }

// eightStars puts 8 stars on the bottom two rows of reels 0..3.
func eightStars() map[int]Cell {
	m := map[int]Cell{}
	for r := 0; r < 4; r++ {
		m[pos(r, 3)], m[pos(r, 4)] = S, S
	}
	return m
}

func TestTumbleWin(t *testing.T) {
	g := grid(eightStars())
	res := CosmicCascade.play(filler(), append([]Cell(nil), g...), bet, State{})

	require.Len(t, res.Cascades, 1)
	c := res.Cascades[0]
	require.Equal(t, []Win{{Symbol: Star, Count: 8, Amount: 10 * bet, Positions: []int{3, 4, 8, 9, 13, 14, 18, 19}}}, c.Wins)
	require.Equal(t, []int{3, 4, 8, 9, 13, 14, 18, 19}, c.Removed)
	for r := 0; r < Reels; r++ {
		want := 0
		if r < 4 {
			want = 2
		}
		require.Len(t, c.Drops[r], want, "reel %d", r)
	}
	// reel 0: two new cells on top, the three old top cells fell down
	require.Equal(t, append(append([]Cell{}, c.Drops[0]...), g[0:3]...), c.GridAfter[0:5])
	require.Equal(t, int64(10*bet), res.BaseWin)
	require.Equal(t, int64(10*bet), res.TotalWin)
	require.Zero(t, res.Multiplier)
	require.Nil(t, res.FreeSpin)
}

func TestPayTiers(t *testing.T) {
	require.Equal(t, int64(1000), CosmicCascade.symbolPay(Star, 9))
	require.Equal(t, int64(2500), CosmicCascade.symbolPay(Star, 11))
	require.Equal(t, int64(5000), CosmicCascade.symbolPay(Star, 30))
	require.Equal(t, int64(0), CosmicCascade.scatterPay(3))
	require.Equal(t, int64(5), CosmicCascade.scatterPay(5))
	require.Equal(t, int64(100), CosmicCascade.scatterPay(7))
}

func TestOrbsMultiplyOnlyAWin(t *testing.T) {
	cells := eightStars()
	cells[pos(5, 0)], cells[pos(5, 1)] = OrbCell(2), OrbCell(5)
	res := CosmicCascade.play(filler(), grid(cells), bet, State{})
	require.Equal(t, 7, res.Multiplier)
	require.Equal(t, int64(70*bet), res.BaseWin)
	require.Equal(t, []Orb{{Pos: pos(5, 0), Value: 2}, {Pos: pos(5, 1), Value: 5}}, res.Orbs)

	// orbs without a win pay nothing
	res = CosmicCascade.play(filler(), grid(map[int]Cell{0: OrbCell(100)}), bet, State{})
	require.Zero(t, res.Multiplier)
	require.Zero(t, res.TotalWin)
}

func TestScatterTriggersFreeSpins(t *testing.T) {
	cells := map[int]Cell{pos(0, 0): SC, pos(1, 0): SC, pos(2, 0): SC, pos(3, 0): SC}
	res := CosmicCascade.play(filler(), grid(cells), bet, State{})
	require.Equal(t, 4, res.Scatters)
	require.Equal(t, int64(3*bet), res.ScatterWin)
	require.Equal(t, &FreeSpinInfo{Triggered: true, Added: 10, Left: 10, TotalWin: 3 * bet}, res.FreeSpin)
	require.Equal(t, State{FreeSpinsLeft: 10, FreeSpinBet: bet, FreeSpinTotalWin: 3 * bet}, res.Next)
}

func TestFreeSpinMultiplierAccumulates(t *testing.T) {
	st := State{FreeSpinsLeft: 2, FreeSpinBet: 500, FreeSpinMultiplier: 3}

	// winning free spin with a ×2 orb: accumulated 3+2 = 5 applies; the
	// requested bet is ignored in favour of the feature bet
	cells := eightStars()
	cells[pos(5, 0)] = OrbCell(2)
	res := CosmicCascade.play(filler(), grid(cells), 1, st)
	require.True(t, res.IsFreeSpin)
	require.Equal(t, int64(500), res.Bet)
	require.Equal(t, 5, res.Multiplier)
	require.Equal(t, int64(10*500*5), res.TotalWin)
	require.Equal(t, State{FreeSpinsLeft: 1, FreeSpinBet: 500, FreeSpinTotalWin: 25000, FreeSpinMultiplier: 5}, res.Next)

	// losing free spin: its orb is not added; the feature ends and resets
	res = CosmicCascade.play(filler(), grid(map[int]Cell{0: OrbCell(50)}), 1, res.Next)
	require.Zero(t, res.TotalWin)
	require.Equal(t, &FreeSpinInfo{Left: 0, TotalWin: 25000, Multiplier: 5}, res.FreeSpin)
	require.Equal(t, State{}, res.Next)
}

func TestRetrigger(t *testing.T) {
	st := State{FreeSpinsLeft: 1, FreeSpinBet: bet}
	cells := map[int]Cell{pos(0, 0): SC, pos(2, 0): SC, pos(4, 0): SC}
	res := CosmicCascade.play(filler(), grid(cells), bet, st)
	require.Zero(t, res.ScatterWin, "scatters do not pay in free spins")
	require.Equal(t, 5, res.FreeSpin.Added)
	require.Equal(t, 5, res.Next.FreeSpinsLeft)
}

func TestMaxWinEndsFeature(t *testing.T) {
	limit := CosmicCascade.MaxWinX * bet
	st := State{FreeSpinsLeft: 7, FreeSpinBet: bet, FreeSpinTotalWin: limit - 300, FreeSpinMultiplier: 10}
	res := CosmicCascade.play(filler(), grid(eightStars()), bet, st)
	require.True(t, res.MaxWin)
	require.Equal(t, int64(300), res.TotalWin)
	require.Equal(t, 0, res.FreeSpin.Left)
	require.Equal(t, limit, res.FreeSpin.TotalWin)
	require.Equal(t, State{}, res.Next)
}

func TestCryptoRNG(t *testing.T) {
	var seen [7]int
	for i := 0; i < 7000; i++ {
		v := CryptoRNG{}.IntN(7)
		require.True(t, v >= 0 && v < 7)
		seen[v]++
	}
	for v, n := range seen {
		require.Greater(t, n, 700, "value %d drawn %d times", v, n)
	}
}

// TestRTP plays SLOT_RTP_ROUNDS paid spins (default 10 million) with fixed
// seeds and checks the return to player. Skipped with -short.
//
// The target band is 95.5%–96.5%. A high-volatility game has a standard error
// of several tenths of a percent even at 10 million rounds, so the band is
// widened by 3 standard errors: a model whose true RTP is inside the band
// passes with 99.7% confidence. For a precise figure run
// `go run ./cmd/rtpsim -rounds 100000000`.
//
//	go test ./internal/slot -run TestRTP -v
func TestRTP(t *testing.T) {
	if testing.Short() {
		t.Skip("long simulation")
	}
	rounds := int64(10_000_000)
	if v, err := strconv.ParseInt(os.Getenv("SLOT_RTP_ROUNDS"), 10, 64); err == nil && v > 0 {
		rounds = v
	}
	const workers = 8 // fixed, so the result does not depend on the machine
	per := rounds / workers
	results := make([]Stats, workers)
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.NumCPU())
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[w] = CosmicCascade.Simulate(NewSimRNG(uint64(1000+w)), per)
		}(w)
	}
	wg.Wait()
	var s Stats
	for _, r := range results {
		s = s.Add(r)
	}
	t.Logf("rounds %d  RTP %.3f%% ±%.3f%% (paid %.3f%%, free %.3f%%)  hit %.2f%%  free spins 1/%.0f  cascades %.3f  top %.0fx  top mult x%d  max-win %d",
		s.PaidSpins, s.RTP()*100, s.StdErr()*100, s.BaseRTP()*100, s.FreeRTP()*100, s.HitRate()*100, s.TriggerEvery(), s.AvgCascades(), s.TopWinX, s.TopMultiplier, s.MaxWins)
	require.InDelta(t, CosmicCascade.RTP, s.RTP(), 0.005+3*s.StdErr(), "RTP out of range")
}
