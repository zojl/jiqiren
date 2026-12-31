package casino

import (
	"math/big"
	"strings"
	"testing"
)

func TestSlotsStripsHoldTheDesignedCounts(t *testing.T) {
	want := map[rune]int{'J': 1, 'D': 2, 'L': 3, 'C': 4, 'B': 8, 'X': 11, 'Z': 3}
	for reel, strip := range SlotsStrips {
		if (len(strip) != SlotsReelLength) {
			t.Fatalf("reel %d: %d positions", reel, len(strip))
		}
		for symbol, count := range want {
			if got := strings.Count(strip, string(symbol)); (got != count) {
				t.Errorf("reel %d: %c × %d, want %d", reel, symbol, got, count)
			}
		}
	}
}

// The casino must not lose in the long run. Every combination of stops
// (32³) is played on 1 to 5 lines, so this is the exact return, not an
// estimate: 31621/32768 ≈ 96.50% — the casino keeps ≈ 3.50% of the
// turnover — whatever the number of lines.
func TestSlotsReturnIsExact(t *testing.T) {
	for lines := 1; lines <= SlotsLineCount; lines++ {
		var paid int64
		var stops [3]int
		for stops[0] = 0; stops[0] < SlotsReelLength; stops[0]++ {
			for stops[1] = 0; stops[1] < SlotsReelLength; stops[1]++ {
				for stops[2] = 0; stops[2] < SlotsReelLength; stops[2]++ {
					paid += SlotsPayout(SlotsWindow(stops), 1, lines)
				}
			}
		}

		staked := int64(SlotsReelLength * SlotsReelLength * SlotsReelLength * lines)
		rtp := big.NewRat(paid, staked)
		if (rtp.Cmp(big.NewRat(31621, 32768)) != 0) {
			t.Fatalf("%d lines: return = %s (%.4f%%), want 31621/32768", lines, rtp.RatString(), float64(paid)/float64(staked)*100)
		}
		if (rtp.Cmp(big.NewRat(1, 1)) >= 0) {
			t.Fatal("the slots pay out more than they take")
		}
	}
}

func TestValidLineCount(t *testing.T) {
	for lines := 1; lines <= SlotsLineCount; lines++ {
		if (ValidLineCount(lines) != nil) {
			t.Fatalf("%d lines refused", lines)
		}
	}
	if (ValidLineCount(0) == nil || ValidLineCount(6) == nil) {
		t.Fatal("bad line counts accepted")
	}
}

func TestSlotsLineMultiplier(t *testing.T) {
	cases := map[string]int64{
		"JJJ": 2000, "DDD": 300, "LLL": 100, "CCC": 40, "BBB": 15, "XXX": 5,
		"ZZZ": 0, // three beds pay nothing
		"JJX": 20, "XJJ": 20, "JXJ": 20,
		"JXB": 2, "BXJ": 2,
		"XXB": 0, "DDL": 0,
	}
	for line, want := range cases {
		if got := SlotsLineMultiplier([3]byte{line[0], line[1], line[2]}); (got != want) {
			t.Errorf("%s pays ×%d, want ×%d", line, got, want)
		}
	}
}

func TestSlotsWindowAndLines(t *testing.T) {
	// Reel 0 at 20 shows J,C,X; reel 1 at 2 shows J,Z,C; reel 2 at 13
	// shows J,D,X — the top row is three jackpots.
	window := SlotsWindow([3]int{20, 2, 13})
	if (string(window[0][:]) != "JJJ" || string(window[1][:]) != "CZD" || string(window[2][:]) != "XCX") {
		t.Fatalf("window = %q %q %q", window[0][:], window[1][:], window[2][:])
	}

	wins := SlotsWins(window, 5)
	// Top row: JJJ ×2000. Diagonal ↘ (J, Z, X): one jackpot ×2.
	// Diagonal ↗ (X, Z, J): one jackpot ×2.
	want := []SlotsLineWin{{Line: 1, Multiplier: 2000}, {Line: 3, Multiplier: 2}, {Line: 4, Multiplier: 2}}
	if (len(wins) != len(want)) {
		t.Fatalf("wins = %+v", wins)
	}
	for i := range want {
		if (wins[i] != want[i]) {
			t.Errorf("win %d = %+v, want %+v", i, wins[i], want[i])
		}
	}
	if got := SlotsPayout(window, 10, 5); (got != 20040) {
		t.Fatalf("payout = %d, want 20 040", got)
	}

	// Only the lines played pay: the middle row alone (CZD) wins nothing,
	// adding the top row (JJJ) wins its 2000×.
	if (len(SlotsWins(window, 1)) != 0 || SlotsPayout(window, 10, 1) != 0) {
		t.Fatal("one line: the middle row wins nothing")
	}
	if (SlotsPayout(window, 10, 2) != 20000 || SlotsPayout(window, 10, 3) != 20000 || SlotsPayout(window, 10, 4) != 20020) {
		t.Fatal("payout must grow with exactly the lines played")
	}
}

func TestSlotsWindowWrapsAroundTheStrip(t *testing.T) {
	window := SlotsWindow([3]int{31, 31, 30})
	for reel, rows := range [3][3]int{{31, 0, 1}, {31, 0, 1}, {30, 31, 0}} {
		for row, position := range rows {
			if (window[row][reel] != SlotsStrips[reel][position]) {
				t.Fatalf("reel %d row %d", reel, row)
			}
		}
	}
}

// Vectors computed independently (Python's hmac): stops = HMAC bytes
// 0–3, 4–7, 8–11 as big-endian uint32, mod 32.
func TestSlotsStopsVectors(t *testing.T) {
	cases := map[string][3]int{"hello": {14, 6, 18}, "мой сид": {11, 16, 5}}
	for clientSeed, want := range cases {
		if got := SlotsStops(vectorServerSeed, clientSeed); (got != want) {
			t.Errorf("SlotsStops(%q) = %v, want %v", clientSeed, got, want)
		}
	}
}

func TestValidLineBet(t *testing.T) {
	if (ValidLineBet(1) != nil || ValidLineBet(maxLineBet) != nil) {
		t.Fatal("valid line bets refused")
	}
	if (ValidLineBet(0) == nil || ValidLineBet(-1) == nil || ValidLineBet(maxLineBet+1) == nil) {
		t.Fatal("invalid line bets accepted")
	}
}
