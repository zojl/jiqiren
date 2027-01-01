package casino

import (
	"errors"
	"strconv"
)

// Instant bingo: a 5×5 card of numbers 1–75 with a free centre, then 35
// of the 75 balls are drawn. Each complete line — 5 rows, 5 columns, 2
// diagonals — counts; the number of lines on a card sets its prize (see
// bingoPayouts). Several cards bought together play the same balls.
//
// Provably fair, from the same two seeds as the other games:
//
//   - balls: HMAC(server, client+":balls:0"), ":balls:1", …; a partial
//     Fisher–Yates over 1…75 (for i = 0…34, swap pool[i] with
//     pool[i + below(75 − i)]) — pool[0…34] in that order;
//   - card i of the purchase (from 0): HMAC(server,
//     client+":card:i:0"), ":card:i:1", …; column c (B I N G O) holds
//     c·15+1 … c·15+15, of which a partial Fisher–Yates picks 5, top to
//     bottom; then the centre is freed.
//
// below(n) is the usual rejection draw.

const BingoNumbers = 75
const BingoDraws = 35
const BingoMaxCards = 4

const bingoSize = 5
const bingoColumnSpan = BingoNumbers / bingoSize
const bingoFree = 12

// BingoCard: 25 numbers row by row; the centre is 0, free.
type BingoCard [25]int

// bingoLines: rows, columns, then ↘ and ↗, as cell indices.
var bingoLines = func() [][bingoSize]int {
	lines := [][bingoSize]int{}
	for row := 0; row < bingoSize; row++ {
		line := [bingoSize]int{}
		for column := 0; column < bingoSize; column++ {
			line[column] = row*bingoSize + column
		}
		lines = append(lines, line)
	}
	for column := 0; column < bingoSize; column++ {
		line := [bingoSize]int{}
		for row := 0; row < bingoSize; row++ {
			line[row] = row*bingoSize + column
		}
		lines = append(lines, line)
	}
	down, up := [bingoSize]int{}, [bingoSize]int{}
	for i := 0; i < bingoSize; i++ {
		down[i] = i*bingoSize + i
		up[i] = i*bingoSize + bingoSize - 1 - i
	}

	return append(lines, down, up)
}()

// BingoPayout: a card with Lines complete lines (or more, for the last
// row) pays Multiplier × its price. ChanceOneIn is 1 / probability,
// rounded — for showing; the exact figures are in the tests.
type BingoPayout struct {
	Lines int
	Multiplier int64
	ChanceOneIn int64
}

// Return: exactly 2438241793703962 / 2536622273966265 ≈ 96.12%.
var bingoPayouts = []BingoPayout{
	{Lines: 1, Multiplier: 2, ChanceOneIn: 4},
	{Lines: 2, Multiplier: 7, ChanceOneIn: 26},
	{Lines: 3, Multiplier: 30, ChanceOneIn: 200},
	{Lines: 4, Multiplier: 100, ChanceOneIn: 1773},
	{Lines: 5, Multiplier: 300, ChanceOneIn: 16444},
	{Lines: 6, Multiplier: 1000, ChanceOneIn: 154057},
	{Lines: 7, Multiplier: 3000, ChanceOneIn: 1432959},
	{Lines: 8, Multiplier: 10000, ChanceOneIn: 12268275},
}

func BingoPayouts() []BingoPayout {
	return bingoPayouts
}

// BingoMultiplier: what a card with lines complete lines pays per unit
// of price.
func BingoMultiplier(lines int) int64 {
	multiplier := int64(0)
	for _, payout := range bingoPayouts {
		if (lines >= payout.Lines) {
			multiplier = payout.Multiplier
		}
	}

	return multiplier
}

// maxBingoPrice keeps four ×10 000 cards far from int64 overflow.
const maxBingoPrice = int64(100_000_000_000_000)

var ErrBadBingoPrice = errors.New("цена карточки — целое число от 1")
var ErrBadBingoCount = errors.New("карточек за раз — от 1 до 4")

func ValidBingoPrice(price int64) error {
	if (price < 1 || price > maxBingoPrice) {
		return ErrBadBingoPrice
	}

	return nil
}

func ValidBingoCount(count int) error {
	if (count < 1 || count > BingoMaxCards) {
		return ErrBadBingoCount
	}

	return nil
}

func BingoBalls(serverSeed string, clientSeed string) []int {
	stream := newLabeledStream(serverSeed, clientSeed, "balls")
	pool := make([]int, BingoNumbers)
	for i := range pool {
		pool[i] = i + 1
	}
	for i := 0; i < BingoDraws; i++ {
		j := i + stream.below(BingoNumbers-i)
		pool[i], pool[j] = pool[j], pool[i]
	}

	return pool[:BingoDraws]
}

func BingoCardFor(serverSeed string, clientSeed string, index int) BingoCard {
	stream := newLabeledStream(serverSeed, clientSeed, "card:"+strconv.Itoa(index))
	card := BingoCard{}
	for column := 0; column < bingoSize; column++ {
		pool := make([]int, bingoColumnSpan)
		for i := range pool {
			pool[i] = column*bingoColumnSpan + i + 1
		}
		for row := 0; row < bingoSize; row++ {
			j := row + stream.below(bingoColumnSpan-row)
			pool[row], pool[j] = pool[j], pool[row]
			card[row*bingoSize+column] = pool[row]
		}
	}
	card[bingoFree] = 0

	return card
}

// BingoCompleteLines: the lines (indices into bingoLines: rows 0–4,
// columns 5–9, ↘ 10, ↗ 11) the balls complete on the card.
func BingoCompleteLines(card BingoCard, balls []int) []int {
	drawn := map[int]bool{0: true} // the free centre
	for _, ball := range balls {
		drawn[ball] = true
	}

	complete := []int{}
	for index, line := range bingoLines {
		full := true
		for _, cell := range line {
			if (!drawn[card[cell]]) {
				full = false
				break
			}
		}
		if (full) {
			complete = append(complete, index)
		}
	}

	return complete
}

// BingoRound is a played purchase: the balls and each card with its lines
// and multiplier.
type BingoRound struct {
	Balls []int
	Cards []BingoCard
	Lines [][]int
	Multipliers []int64
}

func PlayBingo(serverSeed string, clientSeed string, count int) BingoRound {
	round := BingoRound{Balls: BingoBalls(serverSeed, clientSeed)}
	for index := 0; index < count; index++ {
		card := BingoCardFor(serverSeed, clientSeed, index)
		lines := BingoCompleteLines(card, round.Balls)
		round.Cards = append(round.Cards, card)
		round.Lines = append(round.Lines, lines)
		round.Multipliers = append(round.Multipliers, BingoMultiplier(len(lines)))
	}

	return round
}
