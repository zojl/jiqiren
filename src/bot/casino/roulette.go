package casino

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"unicode"
	"unicode/utf8"
)

// European roulette: a single zero, 37 pockets.
const RoulettePockets = 37

var redNumbers = map[int]bool{
	1: true, 3: true, 5: true, 7: true, 9: true, 12: true, 14: true, 16: true, 18: true,
	19: true, 21: true, 23: true, 25: true, 27: true, 30: true, 32: true, 34: true, 36: true,
}

const (
	ColorGreen = "green"
	ColorRed = "red"
	ColorBlack = "black"
)

func NumberColor(number int) string {
	if (number == 0) {
		return ColorGreen
	}
	if (redNumbers[number]) {
		return ColorRed
	}

	return ColorBlack
}

// Bet kinds:
//
//   - a number (0–36) pays 35:1;
//   - a dozen (Number 1–3: 1–12, 13–24, 25–36) and a column (Number 1–3:
//     column 1 is 1, 4, … 34, column 3 is 3, 6, … 36) pay 2:1;
//   - red, black, even, odd, low (1–18) and high (19–36) pay 1:1.
//
// Zero loses every bet but the one on 0. Every kind keeps exactly 1/37
// for the casino (see TestEveryBetKeepsOneThirtySeventh).
const (
	BetNumber = "number"
	BetDozen = "dozen"
	BetColumn = "column"
	BetRed = "red"
	BetBlack = "black"
	BetEven = "even"
	BetOdd = "odd"
	BetLow = "low"
	BetHigh = "high"
)

// betOrder is the order normalized bets come in (after the numbers, which
// go first in ascending order).
var betOrder = []RouletteBet{
	{Kind: BetDozen, Number: 1}, {Kind: BetDozen, Number: 2}, {Kind: BetDozen, Number: 3},
	{Kind: BetColumn, Number: 1}, {Kind: BetColumn, Number: 2}, {Kind: BetColumn, Number: 3},
	{Kind: BetLow}, {Kind: BetHigh}, {Kind: BetEven}, {Kind: BetOdd}, {Kind: BetRed}, {Kind: BetBlack},
}

type RouletteBet struct {
	Kind string `json:"kind"`
	// Number: the number for BetNumber, which dozen or column (1–3) for
	// BetDozen and BetColumn; 0 otherwise.
	Number int `json:"number"`
	Amount int64 `json:"amount"`
}

// maxStake keeps every payout far from int64 overflow (×36 per bet). There
// is no betting limit otherwise — the balance is the only one.
const maxStake = int64(1_000_000_000_000_000)

var ErrNoBets = errors.New("нет ставок")
var ErrBadBet = errors.New("некорректная ставка")
var ErrStakeTooLarge = errors.New("слишком большая ставка")

type betSpot struct {
	kind string
	number int
}

// NormalizeBets validates bets and merges repeats of the same bet (two
// chips on the same number are one bigger bet). Returns the bets in a
// stable order — numbers ascending, then the rest in betOrder — and the
// total stake.
func NormalizeBets(bets []RouletteBet) ([]RouletteBet, int64, error) {
	if (len(bets) == 0) {
		return nil, 0, ErrNoBets
	}

	amounts := map[betSpot]int64{}
	var total int64

	for _, bet := range bets {
		if (bet.Amount < 1 || bet.Amount > maxStake) {
			return nil, 0, ErrBadBet
		}

		spot := betSpot{kind: bet.Kind}
		switch bet.Kind {
		case BetNumber:
			if (bet.Number < 0 || bet.Number >= RoulettePockets) {
				return nil, 0, ErrBadBet
			}
			spot.number = bet.Number
		case BetDozen, BetColumn:
			if (bet.Number < 1 || bet.Number > 3) {
				return nil, 0, ErrBadBet
			}
			spot.number = bet.Number
		case BetRed, BetBlack, BetEven, BetOdd, BetLow, BetHigh:
		default:
			return nil, 0, ErrBadBet
		}
		amounts[spot] += bet.Amount

		total += bet.Amount
		if (total > maxStake) {
			return nil, 0, ErrStakeTooLarge
		}
	}

	normalized := make([]RouletteBet, 0, len(amounts))
	for number := 0; number < RoulettePockets; number++ {
		if amount, ok := amounts[betSpot{kind: BetNumber, number: number}]; (ok) {
			normalized = append(normalized, RouletteBet{Kind: BetNumber, Number: number, Amount: amount})
		}
	}
	for _, bet := range betOrder {
		if amount, ok := amounts[betSpot{kind: bet.Kind, number: bet.Number}]; (ok) {
			normalized = append(normalized, RouletteBet{Kind: bet.Kind, Number: bet.Number, Amount: amount})
		}
	}

	return normalized, total, nil
}

// BetPayout is what a bet returns when number comes up, stake included
// (0 if it loses).
func BetPayout(bet RouletteBet, number int) int64 {
	if (bet.Kind == BetNumber) {
		if (bet.Number == number) {
			return bet.Amount * 36
		}
		return 0
	}

	if (number == 0) {
		return 0
	}

	switch bet.Kind {
	case BetDozen:
		if ((number-1)/12+1 == bet.Number) {
			return bet.Amount * 3
		}
	case BetColumn:
		if ((number-1)%3+1 == bet.Number) {
			return bet.Amount * 3
		}
	case BetRed, BetBlack:
		if (NumberColor(number) == bet.Kind) {
			return bet.Amount * 2
		}
	case BetEven:
		if (number%2 == 0) {
			return bet.Amount * 2
		}
	case BetOdd:
		if (number%2 == 1) {
			return bet.Amount * 2
		}
	case BetLow:
		if (number <= 18) {
			return bet.Amount * 2
		}
	case BetHigh:
		if (number >= 19) {
			return bet.Amount * 2
		}
	}

	return 0
}

func RoulettePayout(bets []RouletteBet, number int) int64 {
	var payout int64
	for _, bet := range bets {
		payout += BetPayout(bet, number)
	}

	return payout
}

// Provably fair spin — one server seed per spin:
//
//  1. Before the bet the server shows SHA-256(server_seed) — a commitment.
//  2. The player bets with a client seed of their own choosing.
//  3. number = first 4-byte big-endian chunk v of
//     HMAC-SHA256(key = server_seed, message = client_seed) with
//     v < 4294967289 (the largest multiple of 37 that fits in 32 bits),
//     taken mod 37. Rejecting the top 7 values keeps every pocket exactly
//     equally likely. Should all 8 chunks be rejected, the message becomes
//     client_seed + ":1", ":2", … (practically never happens).
//  4. After the spin the server seed is revealed.
//
// Both seeds are used as their UTF-8 strings exactly — the server seed is
// its 64-char hex form, not the decoded bytes — so anyone can recompute it
// with any HMAC tool.

func GenerateServerSeed() (string, error) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); (err != nil) {
		return "", err
	}

	return hex.EncodeToString(buffer), nil
}

func ServerSeedHash(serverSeed string) string {
	sum := sha256.Sum256([]byte(serverSeed))
	return hex.EncodeToString(sum[:])
}

func SpinNumber(serverSeed string, clientSeed string) int {
	return newRoundsStream(serverSeed, clientSeed).below(RoulettePockets)
}

const MaxClientSeedLength = 64

// ValidClientSeed: 1–64 characters of valid UTF-8 with no control
// characters and no surrounding spaces — anything a player can type and
// see exactly as it is used.
func ValidClientSeed(clientSeed string) bool {
	if (clientSeed == "" || !utf8.ValidString(clientSeed) || utf8.RuneCountInString(clientSeed) > MaxClientSeedLength) {
		return false
	}

	runes := []rune(clientSeed)
	if (unicode.IsSpace(runes[0]) || unicode.IsSpace(runes[len(runes)-1])) {
		return false
	}

	for _, r := range runes {
		if (unicode.IsControl(r)) {
			return false
		}
	}

	return true
}
