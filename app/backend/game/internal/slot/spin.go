package slot

import "sort"

// State is the per-player feature state carried between spins.
type State struct {
	FreeSpinsLeft int   `json:"free_spins_left" msgpack:"free_spins_left"`
	FreeSpinBet   int64 `json:"free_spin_bet" msgpack:"free_spin_bet"`
	// FreeSpinTotalWin is the feature's running win, including the spin that
	// triggered it; the max-win cap applies to it.
	FreeSpinTotalWin int64 `json:"free_spin_total_win" msgpack:"free_spin_total_win"`
	// FreeSpinMultiplier is the accumulated multiplier of the feature.
	FreeSpinMultiplier int `json:"free_spin_multiplier" msgpack:"free_spin_multiplier"`
}

// InFreeSpins reports whether the next spin is a free spin.
func (s State) InFreeSpins() bool { return s.FreeSpinsLeft > 0 }

// Win is one paying symbol of one tumble step.
type Win struct {
	Symbol    Symbol `json:"symbol" msgpack:"symbol"`
	Count     int    `json:"count" msgpack:"count"`
	Amount    int64  `json:"amount" msgpack:"amount"`
	Positions []int  `json:"positions" msgpack:"positions"`
}

// Cascade is one tumble step: what paid, what was removed, and what fell in.
type Cascade struct {
	Wins    []Win `json:"wins" msgpack:"wins"`
	Removed []int `json:"removed" msgpack:"removed"`
	// Drops[reel] are the new cells entering that reel, top to bottom.
	Drops     [][]Cell `json:"drops" msgpack:"drops"`
	GridAfter []Cell   `json:"grid_after" msgpack:"grid_after"`
}

// Orb is a multiplier orb on the final grid.
type Orb struct {
	Pos   int `json:"pos" msgpack:"pos"`
	Value int `json:"value" msgpack:"value"`
}

// FreeSpinInfo describes the feature after this spin.
type FreeSpinInfo struct {
	Triggered  bool  `json:"triggered" msgpack:"triggered"`
	Added      int   `json:"added" msgpack:"added"`
	Left       int   `json:"left" msgpack:"left"`
	TotalWin   int64 `json:"total_win" msgpack:"total_win"`
	Multiplier int   `json:"accumulated_multiplier" msgpack:"accumulated_multiplier"`
}

// Result is everything the client needs to play a spin back, and everything
// the server needs to settle it.
type Result struct {
	Bet        int64     `json:"bet" msgpack:"bet"`
	IsFreeSpin bool      `json:"is_free_spin" msgpack:"is_free_spin"`
	Grid       []Cell    `json:"grid" msgpack:"grid"`
	Cascades   []Cascade `json:"cascades" msgpack:"cascades"`
	Orbs       []Orb     `json:"multipliers" msgpack:"multipliers"`
	// Multiplier is what was applied to the tumble win (0 = none).
	Multiplier int   `json:"multiplier_total" msgpack:"multiplier_total"`
	BaseWin    int64 `json:"base_win" msgpack:"base_win"` // tumble wins after the multiplier
	ScatterWin int64 `json:"scatter_win" msgpack:"scatter_win"`
	TotalWin   int64 `json:"total_win" msgpack:"total_win"`
	Scatters   int   `json:"scatters" msgpack:"scatters"`
	MaxWin     bool  `json:"max_win" msgpack:"max_win"`
	// FreeSpin is set when the spin was a free spin or triggered the feature.
	FreeSpin *FreeSpinInfo `json:"free_spin,omitempty" msgpack:"free_spin,omitempty"`
	// Next is the state for the player's next spin.
	Next State `json:"-" msgpack:"-"`
}

// Spin plays one spin. bet is the total bet in cents for a paid spin; while
// state is in free spins the spin is free and uses state.FreeSpinBet instead.
func (m *Model) Spin(rng RNG, bet int64, state State) *Result {
	cells := m.BaseCells
	if state.InFreeSpins() {
		cells = m.FreeCells
	}
	g := &generator{m: m, rng: rng, cells: cells, cellTotal: totalWeight(cells), orbTotal: totalWeight(m.OrbValues)}
	grid := make([]Cell, Cells)
	for i := range grid {
		grid[i] = g.next()
	}
	return m.play(g.next, grid, bet, state)
}

// play settles a spin from its initial grid; refill supplies the cells that
// fall in after each tumble.
func (m *Model) play(refill func() Cell, grid []Cell, bet int64, state State) *Result {
	free := state.InFreeSpins()
	if free {
		bet = state.FreeSpinBet
	}
	res := &Result{Bet: bet, IsFreeSpin: free}
	res.Grid = append([]Cell(nil), grid...)

	// tumble until nothing pays
	var tumbleWin int64
	for {
		c, win := m.evaluate(grid, bet)
		if c == nil {
			break
		}
		tumbleWin += win
		c.Drops = tumble(refill, grid, c.Removed)
		c.GridAfter = append([]Cell(nil), grid...)
		res.Cascades = append(res.Cascades, *c)
	}

	for i, c := range grid {
		if c.IsOrb() {
			res.Orbs = append(res.Orbs, Orb{Pos: i, Value: c.OrbValue()})
		} else if c.Symbol() == Scatter {
			res.Scatters++
		}
	}
	orbSum := 0
	for _, o := range res.Orbs {
		orbSum += o.Value
	}

	next := state
	if free {
		next.FreeSpinsLeft--
		if tumbleWin > 0 {
			next.FreeSpinMultiplier += orbSum
			res.Multiplier = next.FreeSpinMultiplier
		}
	} else if tumbleWin > 0 && orbSum > 0 {
		res.Multiplier = orbSum
	}
	res.BaseWin = tumbleWin
	if res.Multiplier > 0 {
		res.BaseWin = tumbleWin * int64(res.Multiplier)
	}

	added := 0
	if free {
		if res.Scatters >= m.RetriggerScatter {
			added = m.RetriggerSpins
		}
	} else {
		res.ScatterWin = bet * m.scatterPay(res.Scatters)
		if res.Scatters >= m.TriggerScatters {
			added = m.FreeSpins
		}
	}
	res.TotalWin = res.BaseWin + res.ScatterWin

	// cap the feature (or the single base spin) at MaxWinX total bets
	var already int64
	if free {
		already = state.FreeSpinTotalWin
	}
	if limit := m.MaxWinX*bet - already; res.TotalWin >= limit {
		res.TotalWin, res.MaxWin, added = limit, true, 0
		next.FreeSpinsLeft = 0
	}

	switch {
	case free:
		next.FreeSpinsLeft += added
		next.FreeSpinTotalWin += res.TotalWin
		res.FreeSpin = &FreeSpinInfo{Added: added}
	case added > 0:
		next = State{FreeSpinsLeft: added, FreeSpinBet: bet, FreeSpinTotalWin: res.TotalWin}
		res.FreeSpin = &FreeSpinInfo{Triggered: true, Added: added}
	}
	if res.FreeSpin != nil {
		res.FreeSpin.Left = next.FreeSpinsLeft
		res.FreeSpin.TotalWin = next.FreeSpinTotalWin
		res.FreeSpin.Multiplier = next.FreeSpinMultiplier
	}
	if next.FreeSpinsLeft == 0 {
		next = State{} // feature over
	}
	res.Next = next
	return res
}

// evaluate finds every symbol with at least MinCount cells. It returns nil
// when nothing pays.
func (m *Model) evaluate(grid []Cell, bet int64) (*Cascade, int64) {
	var positions [Scatter][]int
	for i, c := range grid {
		if c.IsOrb() || c.Symbol() == Scatter {
			continue
		}
		positions[c.Symbol()-1] = append(positions[c.Symbol()-1], i)
	}
	var c *Cascade
	var total int64
	for i, pos := range positions {
		if len(pos) < m.MinCount {
			continue
		}
		sym := Symbol(i + 1)
		amount := bet * m.symbolPay(sym, len(pos)) / 100
		if c == nil {
			c = &Cascade{}
		}
		c.Wins = append(c.Wins, Win{Symbol: sym, Count: len(pos), Amount: amount, Positions: pos})
		c.Removed = append(c.Removed, pos...)
		total += amount
	}
	if c != nil {
		sort.Ints(c.Removed)
	}
	return c, total
}

func (m *Model) symbolPay(s Symbol, count int) int64 {
	p := m.Pays[s]
	switch {
	case count >= 12:
		return p[2]
	case count >= 10:
		return p[1]
	default:
		return p[0]
	}
}

func (m *Model) scatterPay(count int) int64 {
	best, pay := 0, int64(0)
	for k, v := range m.ScatterPays {
		if count >= k && k > best {
			best, pay = k, v
		}
	}
	return pay
}

type generator struct {
	m         *Model
	rng       RNG
	cells     []Weighted[Cell]
	cellTotal int
	orbTotal  int
}

func (g *generator) next() Cell {
	c := pick(g.rng, g.cells, g.cellTotal)
	if c == orbCell {
		return OrbCell(pick(g.rng, g.m.OrbValues, g.orbTotal))
	}
	return c
}

// tumble removes the given cells, lets the rest fall, and refills each reel
// from the top. It returns the new cells per reel, top to bottom.
func tumble(next func() Cell, grid []Cell, removed []int) [][]Cell {
	gone := make(map[int]bool, len(removed))
	for _, p := range removed {
		gone[p] = true
	}
	drops := make([][]Cell, Reels)
	for r := 0; r < Reels; r++ {
		kept := make([]Cell, 0, Rows)
		for row := 0; row < Rows; row++ {
			if p := r*Rows + row; !gone[p] {
				kept = append(kept, grid[p])
			}
		}
		n := Rows - len(kept)
		fresh := make([]Cell, n)
		for i := range fresh {
			fresh[i] = next()
		}
		drops[r] = fresh
		col := append(append([]Cell(nil), fresh...), kept...)
		copy(grid[r*Rows:(r+1)*Rows], col)
	}
	return drops
}
