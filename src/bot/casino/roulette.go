package casino

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strconv"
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

// Bet kinds. A number bet pays 35:1, a color bet 1:1; zero loses every
// color bet.
const (
	BetNumber = "number"
	BetRed = "red"
	BetBlack = "black"
)

type RouletteBet struct {
	Kind string `json:"kind"`
	// Number is only meaningful for BetNumber.
	Number int `json:"number"`
	Amount int64 `json:"amount"`
}

// maxStake keeps every payout far from int64 overflow (×36 per bet). There
// is no betting limit otherwise — the balance is the only one.
const maxStake = int64(1_000_000_000_000_000)

var ErrNoBets = errors.New("нет ставок")
var ErrBadBet = errors.New("некорректная ставка")
var ErrStakeTooLarge = errors.New("слишком большая ставка")

// NormalizeBets validates bets and merges repeats of the same bet (two
// chips on the same number are one bigger bet). Returns the bets in a
// stable order — numbers ascending, then red, then black — and the total
// stake.
func NormalizeBets(bets []RouletteBet) ([]RouletteBet, int64, error) {
	if (len(bets) == 0) {
		return nil, 0, ErrNoBets
	}

	byNumber := map[int]int64{}
	byColor := map[string]int64{}
	var total int64

	for _, bet := range bets {
		if (bet.Amount < 1 || bet.Amount > maxStake) {
			return nil, 0, ErrBadBet
		}

		switch bet.Kind {
		case BetNumber:
			if (bet.Number < 0 || bet.Number >= RoulettePockets) {
				return nil, 0, ErrBadBet
			}
			byNumber[bet.Number] += bet.Amount
		case BetRed, BetBlack:
			byColor[bet.Kind] += bet.Amount
		default:
			return nil, 0, ErrBadBet
		}

		total += bet.Amount
		if (total > maxStake) {
			return nil, 0, ErrStakeTooLarge
		}
	}

	normalized := make([]RouletteBet, 0, len(byNumber)+len(byColor))
	for number := 0; number < RoulettePockets; number++ {
		if amount, ok := byNumber[number]; (ok) {
			normalized = append(normalized, RouletteBet{Kind: BetNumber, Number: number, Amount: amount})
		}
	}
	for _, kind := range []string{BetRed, BetBlack} {
		if amount, ok := byColor[kind]; (ok) {
			normalized = append(normalized, RouletteBet{Kind: kind, Amount: amount})
		}
	}

	return normalized, total, nil
}

// BetPayout is what a bet returns when number comes up, stake included
// (0 if it loses).
func BetPayout(bet RouletteBet, number int) int64 {
	switch bet.Kind {
	case BetNumber:
		if (bet.Number == number) {
			return bet.Amount * 36
		}
	case BetRed, BetBlack:
		if (NumberColor(number) == bet.Kind) {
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

const rouletteAcceptBelow = uint64(1<<32) / RoulettePockets * RoulettePockets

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
	for round := 0; ; round++ {
		message := clientSeed
		if (round > 0) {
			message += ":" + strconv.Itoa(round)
		}

		mac := hmac.New(sha256.New, []byte(serverSeed))
		mac.Write([]byte(message))
		digest := mac.Sum(nil)

		for offset := 0; offset+4 <= len(digest); offset += 4 {
			value := uint64(binary.BigEndian.Uint32(digest[offset:offset+4]))
			if (value < rouletteAcceptBelow) {
				return int(value % RoulettePockets)
			}
		}
	}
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
