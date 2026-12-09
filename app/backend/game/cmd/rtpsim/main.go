// Command rtpsim runs the Cosmic Cascade math model for many rounds in
// parallel and prints RTP and volatility statistics. Use it to tune
// internal/slot/model.go:
//
//	go run ./cmd/rtpsim -rounds 100000000
package main

import (
	"flag"
	"fmt"
	"runtime"
	"sync"
	"time"

	"slotdemo/game/internal/slot"
)

func main() {
	rounds := flag.Int64("rounds", 10_000_000, "paid spins to simulate")
	seed := flag.Uint64("seed", uint64(time.Now().UnixNano()), "base seed")
	workers := flag.Int("workers", runtime.NumCPU(), "parallel workers")
	flag.Parse()

	start := time.Now()
	per := *rounds / int64(*workers)
	results := make([]slot.Stats, *workers)
	var wg sync.WaitGroup
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			results[w] = slot.CosmicCascade.Simulate(slot.NewSimRNG(*seed+uint64(w)), per)
		}(w)
	}
	wg.Wait()
	var s slot.Stats
	for _, r := range results {
		s = s.Add(r)
	}
	fmt.Printf("rounds          %d (%s)\n", s.PaidSpins, time.Since(start).Round(time.Millisecond))
	fmt.Printf("RTP             %.4f%% (±%.4f%% standard error)\n", s.RTP()*100, s.StdErr()*100)
	fmt.Printf("  paid spins    %.4f%%\n", s.BaseRTP()*100)
	fmt.Printf("  free spins    %.4f%%\n", s.FreeRTP()*100)
	fmt.Printf("hit rate        %.2f%%\n", s.HitRate()*100)
	fmt.Printf("free spins      1 in %.0f paid spins\n", s.TriggerEvery())
	fmt.Printf("avg cascades    %.3f per spin\n", s.AvgCascades())
	fmt.Printf("max-win hits    %d\n", s.MaxWins)
	fmt.Printf("top win         %.1fx\n", s.TopWinX)
	fmt.Printf("top multiplier  x%d\n", s.TopMultiplier)
}
