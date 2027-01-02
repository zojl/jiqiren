package casino

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// Slots: three reels seen through a 3×3 window, up to five lines — the
// three rows and the two diagonals. The player picks how many lines play
// (1–5, in slotsLines order); the bet is per line, the stake is the line
// bet × the lines played, and only played lines pay.
//
// Every line takes one cell from each reel, and each reel stops on a
// uniformly random position independently of the others, so every line on
// its own is exactly a one-line game on these strips: the order of symbols
// on a strip doesn't change the odds, only the counts do. That makes the
// return exact — 31621/32768 ≈ 96.50% — however many lines are played
// (see TestSlotsReturnIsExact).

// Symbols, as single letters so a strip reads as a string. SymbolJackpot
// is drawn as the player's own fraction icon.
const (
	SymbolJackpot = 'J'
	SymbolDiamond = 'D' // 💎
	SymbolLaptop = 'L' // 💻
	SymbolCool = 'C' // 🆒
	SymbolBox = 'B' // 📦
	SymbolBulb = 'X' // 💡
	SymbolBed = 'Z' // 🛌 — pays nothing
)

const SlotsReelLength = 32

// Each strip holds 🈵1 💎2 💻3 🆒4 📦8 💡11 🛌3 — 32 positions, a power of
// two, so a stop is just 4 HMAC bytes mod 32 with no bias and no retries.
var SlotsStrips = [3]string{
	"XBXZXBXBZXBXDBCXCDLBJCXCXLXBXZLB",
	"BXJZCXBCBXLXBXBXLDXCXBXBCDXZLXBZ",
	"CXBXBXZDCBXBXJDXZLBCXBXLXBCLXZBX",
}

// Three of a kind on a line, stake of that line included.
var slotsTriplePays = map[byte]int64{
	SymbolJackpot: 2000,
	SymbolDiamond: 300,
	SymbolLaptop: 100,
	SymbolCool: 40,
	SymbolBox: 15,
	SymbolBulb: 5,
}

// Without three of a kind, jackpot symbols anywhere on the line still pay.
var slotsJackpotCountPays = map[int]int64{1: 2, 2: 20}

const SlotsLineCount = 5

// slotsLines: for each line, which row (0 = top) it takes on each reel —
// in the order they're switched on: 1 line plays the middle row, 3 all
// rows, 5 the diagonals too.
var slotsLines = [SlotsLineCount][3]int{
	{1, 1, 1}, // middle row
	{0, 0, 0}, // top row
	{2, 2, 2}, // bottom row
	{0, 1, 2}, // diagonal ↘
	{2, 1, 0}, // diagonal ↗
}

// maxLineBet keeps the biggest possible payout (×2000 on all five lines)
// far from int64 overflow. There's no betting limit otherwise.
const maxLineBet = int64(100_000_000_000_000)

var ErrBadLineBet = errors.New("ставка на линию — целое число от 1")
var ErrBadLineCount = errors.New("линий — от 1 до 5")

func ValidLineCount(lines int) error {
	if (lines < 1 || lines > SlotsLineCount) {
		return ErrBadLineCount
	}

	return nil
}

func ValidLineBet(lineBet int64) error {
	if (lineBet < 1 || lineBet > maxLineBet) {
		return ErrBadLineBet
	}

	return nil
}

// SlotsStops: reel i stops at the big-endian uint32 in HMAC bytes
// 4i…4i+3, mod 32. Same HMAC as the roulette: key = server seed,
// message = client seed, both as their UTF-8 strings.
func SlotsStops(serverSeed string, clientSeed string) [3]int {
	mac := hmac.New(sha256.New, []byte(serverSeed))
	mac.Write([]byte(clientSeed))
	digest := mac.Sum(nil)

	stops := [3]int{}
	for reel := range stops {
		stops[reel] = int(binary.BigEndian.Uint32(digest[reel*4:reel*4+4]) % SlotsReelLength)
	}

	return stops
}

// SlotsWindow is what the 3×3 window shows: window[row][reel], the top row
// being each reel's stop position.
func SlotsWindow(stops [3]int) [3][3]byte {
	window := [3][3]byte{}
	for reel, stop := range stops {
		for row := 0; row < 3; row++ {
			window[row][reel] = SlotsStrips[reel][(stop+row)%SlotsReelLength]
		}
	}

	return window
}

// SlotsLineMultiplier is what a line pays per unit of line bet (0 if
// nothing).
func SlotsLineMultiplier(symbols [3]byte) int64 {
	if (symbols[0] == symbols[1] && symbols[1] == symbols[2]) {
		if pay, ok := slotsTriplePays[symbols[0]]; (ok) {
			return pay
		}
	}

	jackpots := 0
	for _, symbol := range symbols {
		if (symbol == SymbolJackpot) {
			jackpots++
		}
	}

	return slotsJackpotCountPays[jackpots]
}

type SlotsLineWin struct {
	Line int `json:"line"`
	Multiplier int64 `json:"multiplier"`
}

// SlotsWins lists the winning lines of a window among the first lines
// played, in line order.
func SlotsWins(window [3][3]byte, lines int) []SlotsLineWin {
	wins := []SlotsLineWin{}
	for line, rows := range slotsLines[:lines] {
		symbols := [3]byte{}
		for reel, row := range rows {
			symbols[reel] = window[row][reel]
		}
		if multiplier := SlotsLineMultiplier(symbols); (multiplier > 0) {
			wins = append(wins, SlotsLineWin{Line: line, Multiplier: multiplier})
		}
	}

	return wins
}

// SlotsPayout is the total paid for a window at lineBet on each of the
// first lines played.
func SlotsPayout(window [3][3]byte, lineBet int64, lines int) int64 {
	var payout int64
	for _, win := range SlotsWins(window, lines) {
		payout += win.Multiplier * lineBet
	}

	return payout
}

// SlotsLines exposes the line layout (row per reel) to the page.
func SlotsLines() [SlotsLineCount][3]int {
	return slotsLines
}

// SlotsPaytable is the pay table in display order: jackpot first, then
// the other triples, then the jackpot-count consolations.
type SlotsPay struct {
	Symbols string `json:"symbols"`
	Multiplier int64 `json:"multiplier"`
}

func SlotsPaytable() []SlotsPay {
	table := []SlotsPay{}
	for _, symbol := range []byte{SymbolJackpot, SymbolDiamond, SymbolLaptop, SymbolCool, SymbolBox, SymbolBulb} {
		table = append(table, SlotsPay{Symbols: string([]byte{symbol, symbol, symbol}), Multiplier: slotsTriplePays[symbol]})
	}
	table = append(table, SlotsPay{Symbols: "JJ", Multiplier: slotsJackpotCountPays[2]})
	table = append(table, SlotsPay{Symbols: "J", Multiplier: slotsJackpotCountPays[1]})

	return table
}
