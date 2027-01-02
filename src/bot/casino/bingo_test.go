package casino

import (
	"math/big"
	"math/bits"
	"reflect"
	"testing"
)

// Vectors computed independently in Python, from the algorithm as
// documented in bingo.go.
func TestBingoVectors(t *testing.T) {
	balls := BingoBalls("a3f1c0ffee", "my seed")
	wantBalls := []int{65, 34, 5, 32, 12, 42, 8, 67, 31, 1, 4, 52, 38, 27, 29, 44, 30, 19, 64, 71, 36, 33, 35, 37, 63, 18, 62, 10, 26, 15, 45, 54, 16, 28, 9}
	if (!reflect.DeepEqual(balls, wantBalls)) {
		t.Fatalf("balls = %v", balls)
	}

	card := BingoCardFor("a3f1c0ffee", "my seed", 0)
	wantCard := BingoCard{3, 22, 42, 56, 62, 14, 25, 37, 57, 72, 2, 18, 0, 46, 70, 5, 28, 45, 49, 61, 15, 29, 44, 54, 63}
	if (card != wantCard) {
		t.Fatalf("card 0 = %v", card)
	}
	if lines := BingoCompleteLines(card, balls); (!reflect.DeepEqual(lines, []int{4, 7})) {
		t.Fatalf("lines = %v, want the bottom row and the N column", lines)
	}

	wantSecond := BingoCard{6, 19, 32, 54, 71, 9, 18, 38, 60, 61, 1, 20, 0, 59, 68, 13, 22, 40, 51, 64, 11, 25, 45, 58, 73}
	if second := BingoCardFor("a3f1c0ffee", "my seed", 1); (second != wantSecond) {
		t.Fatalf("card 1 = %v", second)
	}

	round := PlayBingo("a3f1c0ffee", "my seed", 2)
	if (!reflect.DeepEqual(round.Multipliers, []int64{7, 0}) || round.Cards[1] != wantSecond || !reflect.DeepEqual(round.Balls, wantBalls)) {
		t.Fatalf("round = %+v", round)
	}
}

func TestBingoCardShape(t *testing.T) {
	for index := 0; index < 50; index++ {
		card := BingoCardFor("seed", "client", index)
		seen := map[int]bool{}
		for cell, number := range card {
			if (cell == bingoFree) {
				if (number != 0) {
					t.Fatalf("centre = %d", number)
				}
				continue
			}
			column := cell % bingoSize
			if (number < column*15+1 || number > column*15+15 || seen[number]) {
				t.Fatalf("card %d: %v", index, card)
			}
			seen[number] = true
		}
	}

	balls := BingoBalls("seed", "client")
	seen := map[int]bool{}
	for _, ball := range balls {
		if (ball < 1 || ball > BingoNumbers || seen[ball]) {
			t.Fatalf("balls = %v", balls)
		}
		seen[ball] = true
	}
	if (len(balls) != BingoDraws) {
		t.Fatalf("%d balls", len(balls))
	}
}

func TestBingoMultiplier(t *testing.T) {
	cases := map[int]int64{0: 0, 1: 2, 2: 7, 7: 3000, 8: 10000, 12: 10000}
	for lines, want := range cases {
		if got := BingoMultiplier(lines); (got != want) {
			t.Errorf("BingoMultiplier(%d) = %d, want %d", lines, got, want)
		}
	}
}

// bingoLineDistribution is the exact chance of each number of complete
// lines: which of a card's 24 numbers are among the balls is a uniform
// subset of a hypergeometric size, so it's every subset of the 24 cells,
// each weighted by the chance of its size.
func bingoLineDistribution() []*big.Rat {
	bit := map[int]uint{}
	next := uint(0)
	for cell := 0; cell < 25; cell++ {
		if (cell != bingoFree) {
			bit[cell] = next
			next++
		}
	}
	masks := []uint32{}
	for _, line := range bingoLines {
		mask := uint32(0)
		for _, cell := range line {
			if (cell != bingoFree) {
				mask |= 1 << bit[cell]
			}
		}
		masks = append(masks, mask)
	}

	var tally [25][13]int64
	for subset := uint32(0); subset < 1<<24; subset++ {
		lines := 0
		for _, mask := range masks {
			if (subset&mask == mask) {
				lines++
			}
		}
		tally[bits.OnesCount32(subset)][lines]++
	}

	others := int64(BingoNumbers - 24)
	total := new(big.Int).Binomial(BingoNumbers, BingoDraws)
	distribution := make([]*big.Rat, 13)
	for lines := range distribution {
		distribution[lines] = new(big.Rat)
	}
	for hits := int64(0); hits <= 24; hits++ {
		if (BingoDraws-hits < 0 || BingoDraws-hits > others) {
			continue
		}
		ways := new(big.Int).Binomial(others, BingoDraws-hits)
		for lines := 0; lines <= 12; lines++ {
			if (tally[hits][lines] == 0) {
				continue
			}
			// C(24, hits) subsets of this size, each equally likely:
			// P = C(24,h)·C(51,35−h)/C(75,35) · tally/C(24,h).
			p := new(big.Rat).SetFrac(new(big.Int).Mul(ways, big.NewInt(tally[hits][lines])), total)
			distribution[lines].Add(distribution[lines], p)
		}
	}

	return distribution
}

func TestBingoReturnAndChances(t *testing.T) {
	distribution := bingoLineDistribution()

	sum := new(big.Rat)
	for _, p := range distribution {
		sum.Add(sum, p)
	}
	if (sum.Cmp(big.NewRat(1, 1)) != 0) {
		t.Fatalf("probabilities sum to %s", sum.FloatString(12))
	}

	ret := new(big.Rat)
	for lines, p := range distribution {
		ret.Add(ret, new(big.Rat).Mul(p, big.NewRat(BingoMultiplier(lines), 1)))
	}
	want, _ := new(big.Rat).SetString("2438241793703962/2536622273966265")
	if (ret.Cmp(want) != 0) {
		t.Fatalf("return = %s (%s)", ret.String(), ret.FloatString(6))
	}

	for i, payout := range bingoPayouts {
		p := new(big.Rat)
		upTo := 12
		if (i+1 < len(bingoPayouts)) {
			upTo = payout.Lines
		}
		for lines := payout.Lines; lines <= upTo; lines++ {
			p.Add(p, distribution[lines])
		}
		oneIn, _ := new(big.Rat).Inv(p).Float64()
		if (payout.ChanceOneIn != int64(oneIn+0.5)) {
			t.Errorf("%d lines: 1 in %.2f, table says %d", payout.Lines, oneIn, payout.ChanceOneIn)
		}
	}
}

func TestBingoLimits(t *testing.T) {
	if (ValidBingoPrice(0) == nil || ValidBingoPrice(maxBingoPrice+1) == nil || ValidBingoPrice(1) != nil) {
		t.Fatal("price")
	}
	if (ValidBingoCount(0) == nil || ValidBingoCount(BingoMaxCards+1) == nil || ValidBingoCount(BingoMaxCards) != nil) {
		t.Fatal("count")
	}
	// The biggest purchase can't overflow.
	if (maxBingoPrice > (1<<63-1)/BingoMaxCards/BingoMultiplier(12)) {
		t.Fatal("max price overflows")
	}
}
