package casino

import (
	"math"
	"testing"
	"time"
)

func TestOptionRounds(t *testing.T) {
	at := time.Date(2027, 1, 2, 13, 0, 7, 400_000_000, time.UTC)
	start := OptionRoundStart(at)
	if (!start.Equal(time.Date(2027, 1, 2, 13, 0, 5, 0, time.UTC))) {
		t.Fatalf("start = %v", start)
	}
	if (!start.Add(OptionDuration).Equal(time.Date(2027, 1, 2, 13, 0, 40, 0, time.UTC))) {
		t.Fatal("a round started at 13:00:05 finishes at 13:00:40")
	}
	if (!OptionRoundOpen(start, at) || !OptionRoundOpen(start, start) || OptionRoundOpen(start, start.Add(OptionRoundEvery)) || OptionRoundOpen(start, start.Add(-time.Millisecond))) {
		t.Fatal("a round takes bets from its start until the next one starts")
	}
}

func TestOptionInsideZ(t *testing.T) {
	// The normal mass within ±z is erf(z/√2).
	if share := math.Erf(optionInsideZ / math.Sqrt2); (math.Abs(share-optionInsideShare) > 1e-9) {
		t.Fatalf("±z holds %.10f, want %.2f", share, optionInsideShare)
	}
}

func TestOptionVolatility(t *testing.T) {
	// Every minute ±0.1%: the per-minute RMS log return is ln(1.001),
	// scaled by √(35/60).
	closes := []float64{100}
	for i := 0; i < 60; i++ {
		if (i%2 == 0) {
			closes = append(closes, closes[len(closes)-1]*1.001)
		} else {
			closes = append(closes, closes[len(closes)-1]/1.001)
		}
	}
	volatility, ok := OptionVolatility(closes)
	want := math.Log(1.001) * math.Sqrt(35.0/60)
	if (!ok || math.Abs(volatility-want) > 1e-12) {
		t.Fatalf("volatility = %v, %v; want %v", volatility, ok, want)
	}

	if _, ok := OptionVolatility([]float64{100, 101, 102}); (ok) {
		t.Fatal("three prices are too few")
	}
	if _, ok := OptionVolatility([]float64{100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100}); (ok) {
		t.Fatal("a flat price tells nothing")
	}
}

func TestNewOptionFork(t *testing.T) {
	start, _ := ParseUSDPrice("47283.79")
	// 0.1% over 35 s: half-width 0.0627 × 0.001 × 47283.79 ≈ 2.965 → 2.97.
	fork := NewOptionFork(start, 0.001)
	if (fork.Upper.FloatString(2) != "47286.76" || fork.Lower.FloatString(2) != "47280.82") {
		t.Fatalf("fork = %s / %s", fork.Lower.FloatString(2), fork.Upper.FloatString(2))
	}

	// A calm TON: never narrower than one step of $0.0001.
	ton, _ := ParseUSDPrice("0.6775")
	narrow := NewOptionFork(ton, 0.000001)
	if (narrow.Upper.FloatString(4) != "0.6776" || narrow.Lower.FloatString(4) != "0.6774") {
		t.Fatalf("narrow fork = %s / %s", narrow.Lower.FloatString(4), narrow.Upper.FloatString(4))
	}
}

func TestOptionWins(t *testing.T) {
	start, _ := ParseUSDPrice("100")
	fork := NewOptionFork(start, 0.01) // ±0.07
	cases := []struct {
		finish string
		up bool
		down bool
	}{
		{"100.08", true, false},
		{"100.07", false, false}, // on the edge: inside
		{"100", false, false},
		{"99.93", false, false},
		{"99.92", false, true},
	}
	for _, c := range cases {
		finish, _ := ParseUSDPrice(c.finish)
		if (OptionWins(OptionUp, fork, finish) != c.up || OptionWins(OptionDown, fork, finish) != c.down) {
			t.Errorf("finish %s: up %v, down %v", c.finish, OptionWins(OptionUp, fork, finish), OptionWins(OptionDown, fork, finish))
		}
	}
	if (ValidOptionStake(0) == nil || ValidOptionStake(1) != nil || ValidOptionStake(maxOptionStake+1) == nil) {
		t.Fatal("stake limits")
	}
	if (!ValidOptionSide("up") || !ValidOptionSide("down") || ValidOptionSide("sideways")) {
		t.Fatal("sides")
	}
}
