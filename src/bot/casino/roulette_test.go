package casino

import (
	"strconv"
	"strings"
	"testing"
)

// Vectors computed independently (Python's hmac/hashlib), the way a player
// verifying a spin would — they pin the algorithm the verifier relies on.
const vectorServerSeed = "3f1c9a0b7e5d2c4a6b8e0f1a2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f"

func TestServerSeedHashVector(t *testing.T) {
	if got := ServerSeedHash(vectorServerSeed); (got != "bb2b3e937e451f1a631969c6ea94c9f1e12e825bfe91c2425af9d30ca57e3c4b") {
		t.Fatalf("ServerSeedHash = %s", got)
	}
}

func TestSpinNumberVectors(t *testing.T) {
	cases := map[string]int{"hello": 18, "мой сид": 26, "42": 32, strings.Repeat("a", 64): 12}
	for clientSeed, want := range cases {
		if got := SpinNumber(vectorServerSeed, clientSeed); (got != want) {
			t.Errorf("SpinNumber(%q) = %d, want %d", clientSeed, got, want)
		}
	}
}

// Every pocket must come up about equally often. With 370 000 spins each
// pocket expects 10 000; a chi-square over 36 degrees of freedom above 80
// would be a 1-in-10 000 fluke for a fair wheel.
func TestSpinNumberIsUniform(t *testing.T) {
	const spins = 370_000
	counts := make([]int, RoulettePockets)
	seed := vectorServerSeed
	for i := 0; i < spins; i++ {
		number := SpinNumber(seed, "seed-"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+strconv.Itoa(i))
		if (number < 0 || number >= RoulettePockets) {
			t.Fatalf("number %d out of range", number)
		}
		counts[number]++
	}

	expected := float64(spins) / RoulettePockets
	chiSquare := 0.0
	for _, count := range counts {
		diff := float64(count) - expected
		chiSquare += diff * diff / expected
	}
	if (chiSquare > 80) {
		t.Fatalf("chi-square = %.1f, counts = %v", chiSquare, counts)
	}
}

func TestGenerateServerSeed(t *testing.T) {
	a, errA := GenerateServerSeed()
	b, errB := GenerateServerSeed()
	if (errA != nil || errB != nil || len(a) != 64 || a == b) {
		t.Fatalf("seeds %q %q, errors %v %v", a, b, errA, errB)
	}
}

func TestNumberColor(t *testing.T) {
	reds, blacks := 0, 0
	for number := 1; number < RoulettePockets; number++ {
		switch NumberColor(number) {
		case ColorRed:
			reds++
		case ColorBlack:
			blacks++
		default:
			t.Fatalf("%d is neither red nor black", number)
		}
	}
	if (reds != 18 || blacks != 18 || NumberColor(0) != ColorGreen) {
		t.Fatalf("reds %d, blacks %d, zero %s", reds, blacks, NumberColor(0))
	}
	if (NumberColor(1) != ColorRed || NumberColor(2) != ColorBlack || NumberColor(36) != ColorRed) {
		t.Fatal("standard European colors")
	}
}

func TestNormalizeBets(t *testing.T) {
	bets, total, err := NormalizeBets([]RouletteBet{
		{Kind: BetBlack, Amount: 5},
		{Kind: BetNumber, Number: 17, Amount: 10},
		{Kind: BetNumber, Number: 0, Amount: 1},
		{Kind: BetNumber, Number: 17, Amount: 15},
		{Kind: BetRed, Amount: 3},
	})
	if (err != nil || total != 34) {
		t.Fatalf("total = %d, err = %v", total, err)
	}
	want := []RouletteBet{
		{Kind: BetNumber, Number: 0, Amount: 1},
		{Kind: BetNumber, Number: 17, Amount: 25},
		{Kind: BetRed, Amount: 3},
		{Kind: BetBlack, Amount: 5},
	}
	if (len(bets) != len(want)) {
		t.Fatalf("bets = %+v", bets)
	}
	for i := range want {
		if (bets[i] != want[i]) {
			t.Errorf("bet %d = %+v, want %+v", i, bets[i], want[i])
		}
	}

	invalid := map[string][]RouletteBet{
		"no bets": {},
		"zero amount": {{Kind: BetRed, Amount: 0}},
		"negative amount": {{Kind: BetRed, Amount: -5}},
		"number 37": {{Kind: BetNumber, Number: 37, Amount: 1}},
		"number -1": {{Kind: BetNumber, Number: -1, Amount: 1}},
		"unknown kind": {{Kind: "green", Amount: 1}},
		"overflowing total": {{Kind: BetRed, Amount: maxStake}, {Kind: BetBlack, Amount: 1}},
	}
	for name, bets := range invalid {
		if _, _, err := NormalizeBets(bets); (err == nil) {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRoulettePayout(t *testing.T) {
	bets := []RouletteBet{
		{Kind: BetNumber, Number: 0, Amount: 1},
		{Kind: BetNumber, Number: 17, Amount: 10},
		{Kind: BetRed, Amount: 3},
		{Kind: BetBlack, Amount: 5},
	}
	cases := map[int]int64{
		17: 360 + 10, // 17 is black: number 35:1 with stake, black 1:1 with stake
		1: 6, // red
		2: 10, // black
		0: 36, // zero: only the number bet; colors lose
	}
	for number, want := range cases {
		if got := RoulettePayout(bets, number); (got != want) {
			t.Errorf("payout on %d = %d, want %d", number, got, want)
		}
	}
}

func TestValidClientSeed(t *testing.T) {
	valid := []string{"a", "мой сид", "x9-_!", strings.Repeat("я", MaxClientSeedLength)}
	for _, seed := range valid {
		if (!ValidClientSeed(seed)) {
			t.Errorf("%q rejected", seed)
		}
	}

	invalid := []string{"", " lead", "trail ", "tab\there", "new\nline", strings.Repeat("я", MaxClientSeedLength+1), "\xff"}
	for _, seed := range invalid {
		if (ValidClientSeed(seed)) {
			t.Errorf("%q accepted", seed)
		}
	}
}

// Every kind of bet keeps exactly 1/37 for the casino: over the 37 pockets
// a bet of 1 comes back exactly 36 times.
func TestEveryBetKeepsOneThirtySeventh(t *testing.T) {
	bets := []RouletteBet{{Kind: BetNumber, Number: 0}, {Kind: BetNumber, Number: 17}}
	bets = append(bets, betOrder...)
	for _, bet := range bets {
		bet.Amount = 1
		var returned int64
		for number := 0; number < RoulettePockets; number++ {
			returned += BetPayout(bet, number)
		}
		if (returned != 36) {
			t.Errorf("%s %d returns %d over 37 pockets, want 36", bet.Kind, bet.Number, returned)
		}
	}
}

func TestOutsideBetPayouts(t *testing.T) {
	cases := []struct {
		bet RouletteBet
		number int
		want int64
	}{
		{RouletteBet{Kind: BetDozen, Number: 1, Amount: 10}, 12, 30},
		{RouletteBet{Kind: BetDozen, Number: 1, Amount: 10}, 13, 0},
		{RouletteBet{Kind: BetDozen, Number: 2, Amount: 10}, 13, 30},
		{RouletteBet{Kind: BetDozen, Number: 3, Amount: 10}, 36, 30},
		{RouletteBet{Kind: BetColumn, Number: 1, Amount: 10}, 34, 30},
		{RouletteBet{Kind: BetColumn, Number: 2, Amount: 10}, 35, 30},
		{RouletteBet{Kind: BetColumn, Number: 3, Amount: 10}, 36, 30},
		{RouletteBet{Kind: BetColumn, Number: 3, Amount: 10}, 34, 0},
		{RouletteBet{Kind: BetLow, Amount: 10}, 18, 20},
		{RouletteBet{Kind: BetHigh, Amount: 10}, 19, 20},
		{RouletteBet{Kind: BetEven, Amount: 10}, 2, 20},
		{RouletteBet{Kind: BetOdd, Amount: 10}, 2, 0},
		// Zero loses every outside bet.
		{RouletteBet{Kind: BetEven, Amount: 10}, 0, 0},
		{RouletteBet{Kind: BetLow, Amount: 10}, 0, 0},
		{RouletteBet{Kind: BetDozen, Number: 1, Amount: 10}, 0, 0},
		{RouletteBet{Kind: BetColumn, Number: 3, Amount: 10}, 0, 0},
	}
	for _, c := range cases {
		if got := BetPayout(c.bet, c.number); (got != c.want) {
			t.Errorf("%s %d on %d pays %d, want %d", c.bet.Kind, c.bet.Number, c.number, got, c.want)
		}
	}
}

func TestNormalizeOutsideBets(t *testing.T) {
	bets, total, err := NormalizeBets([]RouletteBet{
		{Kind: BetOdd, Amount: 4},
		{Kind: BetColumn, Number: 3, Amount: 5},
		{Kind: BetDozen, Number: 2, Amount: 6},
		{Kind: BetColumn, Number: 3, Amount: 1},
		{Kind: BetLow, Number: 9, Amount: 2}, // a stray number on a simple bet is dropped
		{Kind: BetNumber, Number: 7, Amount: 1},
	})
	if (err != nil || total != 19) {
		t.Fatalf("total = %d, err = %v", total, err)
	}
	want := []RouletteBet{
		{Kind: BetNumber, Number: 7, Amount: 1},
		{Kind: BetDozen, Number: 2, Amount: 6},
		{Kind: BetColumn, Number: 3, Amount: 6},
		{Kind: BetLow, Amount: 2},
		{Kind: BetOdd, Amount: 4},
	}
	if (len(bets) != len(want)) {
		t.Fatalf("bets = %+v", bets)
	}
	for i := range want {
		if (bets[i] != want[i]) {
			t.Errorf("bet %d = %+v, want %+v", i, bets[i], want[i])
		}
	}

	for _, bad := range []RouletteBet{{Kind: BetDozen, Number: 0, Amount: 1}, {Kind: BetDozen, Number: 4, Amount: 1}, {Kind: BetColumn, Number: 4, Amount: 1}} {
		if _, _, err := NormalizeBets([]RouletteBet{bad}); (err == nil) {
			t.Errorf("%+v accepted", bad)
		}
	}
}
