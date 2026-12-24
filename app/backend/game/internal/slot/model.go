// Package slot is the pure math engine of Cosmic Cascade: grid generation,
// pay-anywhere evaluation, tumbles, multiplier orbs and free spins. It does no
// I/O; randomness comes from an injected RNG so tests can fix it.
package slot

// Grid size: 6 reels × 5 rows. Cells are indexed reel-major:
// pos = reel*Rows + row, row 0 at the top.
const (
	Reels = 6
	Rows  = 5
	Cells = Reels * Rows
)

// Symbol identifies a regular symbol or the scatter.
type Symbol uint16

const (
	CrystalBlue Symbol = iota + 1
	CrystalGreen
	CrystalPurple
	CrystalRed
	Planet
	Comet
	Rocket
	UFO
	Star
	Scatter // black hole
)

// orbBase encodes multiplier orbs in a Cell: an orb worth ×v is orbBase+v.
const orbBase = 1000

// Cell is one grid position: a Symbol (1..10) or a multiplier orb (1000+value).
type Cell uint16

func SymbolCell(s Symbol) Cell { return Cell(s) }
func OrbCell(value int) Cell   { return Cell(orbBase + value) }

func (c Cell) IsOrb() bool    { return c >= orbBase }
func (c Cell) OrbValue() int  { return int(c) - orbBase }
func (c Cell) Symbol() Symbol { return Symbol(c) } // meaningless for orbs

var symbolNames = map[Symbol]string{
	CrystalBlue: "CRYSTAL_BLUE", CrystalGreen: "CRYSTAL_GREEN", CrystalPurple: "CRYSTAL_PURPLE", CrystalRed: "CRYSTAL_RED",
	Planet: "PLANET", Comet: "COMET", Rocket: "ROCKET", UFO: "UFO", Star: "STAR", Scatter: "SCATTER",
}

func (s Symbol) String() string { return symbolNames[s] }

// Weighted is one entry of a weight table.
type Weighted[T any] struct {
	Value  T
	Weight int
}

// Model is the complete math configuration of the game.
type Model struct {
	Code string
	// Version is the math model's version, shown on the game's rules screen:
	// raise it whenever the pays, weights or features change.
	Version  string
	MinCount int // identical symbols needed anywhere on the grid to win
	// Pays: symbol → pay for counts [MinCount.., 10.., 12+], in hundredths of
	// the total bet (25 = 0.25×).
	Pays map[Symbol][3]int64
	// Cell weights for the base game and free spins. An orbWeight entry means
	// "a multiplier orb"; its value is drawn from OrbValues.
	BaseCells []Weighted[Cell]
	FreeCells []Weighted[Cell]
	OrbValues []Weighted[int]
	// ScatterPays: scatters on the final base-game grid → pay in total bets.
	// The highest key not above the count applies.
	ScatterPays      map[int]int64
	TriggerScatters  int // base game: scatters that trigger free spins
	FreeSpins        int // spins awarded by the trigger
	RetriggerScatter int // free spins: scatters that add more spins
	RetriggerSpins   int
	MaxWinX          int64 // cap per feature, in total bets
	// RTP is the return to player the model is tuned for (TestRTP checks
	// it), as the rules screen and platform's catalog give it.
	RTP float64
}

// orbCell is the placeholder used in cell weight tables for "an orb".
const orbCell = Cell(orbBase)

// CosmicCascade is the production model. Values are tuned with TestRTP /
// cmd/rtpsim for an RTP of about 96%.
var CosmicCascade = &Model{
	Code:     "cosmic-cascade",
	Version:  "1.0.0",
	MinCount: 8,
	Pays: map[Symbol][3]int64{
		Star:          {1000, 2500, 5000},
		UFO:           {250, 1000, 2500},
		Rocket:        {200, 500, 1500},
		Comet:         {150, 200, 1200},
		Planet:        {100, 150, 1000},
		CrystalRed:    {80, 120, 800},
		CrystalPurple: {50, 100, 500},
		CrystalGreen:  {40, 90, 400},
		CrystalBlue:   {25, 75, 200},
	},
	BaseCells: []Weighted[Cell]{
		{SymbolCell(CrystalBlue), 300}, {SymbolCell(CrystalGreen), 280}, {SymbolCell(CrystalPurple), 260}, {SymbolCell(CrystalRed), 240},
		{SymbolCell(Planet), 160}, {SymbolCell(Comet), 140}, {SymbolCell(Rocket), 120}, {SymbolCell(UFO), 100}, {SymbolCell(Star), 70},
		{SymbolCell(Scatter), 28}, {orbCell, 8},
	},
	// Free spins: fewer distinct symbols (more tumbles) and more orbs, which
	// feed the accumulating multiplier.
	FreeCells: []Weighted[Cell]{
		{SymbolCell(CrystalBlue), 482}, {SymbolCell(CrystalGreen), 425}, {SymbolCell(CrystalPurple), 366}, {SymbolCell(CrystalRed), 310},
		{SymbolCell(Planet), 145}, {SymbolCell(Comet), 125}, {SymbolCell(Rocket), 105}, {SymbolCell(UFO), 85}, {SymbolCell(Star), 57},
		{SymbolCell(Scatter), 12}, {orbCell, 28},
	},
	OrbValues: []Weighted[int]{
		{2, 400}, {3, 250}, {4, 150}, {5, 100}, {6, 60}, {8, 40}, {10, 30}, {12, 20},
		{15, 15}, {20, 10}, {25, 8}, {50, 4}, {100, 2},
	},
	ScatterPays:      map[int]int64{4: 3, 5: 5, 6: 100},
	TriggerScatters:  4,
	FreeSpins:        10,
	RetriggerScatter: 3,
	RetriggerSpins:   5,
	MaxWinX:          5000,
	RTP:              0.96,
}
