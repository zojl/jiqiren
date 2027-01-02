package casino

import (
	"errors"
	"math"
	"math/big"
	"time"
)

// Binary options on the crypto desk. Every OptionRoundEvery a new round
// starts: the spot price right then is its start price, and around it a
// fork — above Upper, below Lower — for where the price will be
// OptionDuration later. While the round is the current one (until the
// next starts), a player may bet either way; the price at the time of the
// bet doesn't matter, only the round's fork does.
//
// At the finish, a price above Upper pays the "up" bets double, one below
// Lower the "down" bets; one inside the fork, ends included, loses both.
// The fork's width follows the coin's recent volatility so that about
// optionInsideShare of finishes land inside it — the same return for
// every coin, calm or not.

const OptionRoundEvery = 5 * time.Second
const OptionDuration = 35 * time.Second

// OptionSettleWithin: a round settles at the first price had at or after
// its finish; with none this long after it, its bets are refunded.
const OptionSettleWithin = time.Minute

const OptionUp = "up"
const OptionDown = "down"

func ValidOptionSide(side string) bool {
	return side == OptionUp || side == OptionDown
}

// OptionRoundStart is the start of the round current at t: t rounded down
// to the OptionRoundEvery grid.
func OptionRoundStart(t time.Time) time.Time {
	return t.Truncate(OptionRoundEvery)
}

// OptionRoundOpen: a bet at now can still go on the round started at
// start — until the next one starts.
func OptionRoundOpen(start time.Time, now time.Time) bool {
	return !now.Before(start) && now.Before(start.Add(OptionRoundEvery))
}

// optionInsideShare: the share of finishes inside the fork — what the
// house keeps, as the rest pays exactly double.
const optionInsideShare = 0.05

// optionInsideZ: the half-width, in standard deviations, that a normal
// distribution puts optionInsideShare of its mass within: Φ⁻¹(0.525).
const optionInsideZ = 0.0627067779

// OptionVolatility is how much the price typically moves (as a share of
// itself) over OptionDuration, from closing prices one minute apart:
// the root mean square of the minute log returns, scaled to the
// duration. ok is false with too few prices to tell.
func OptionVolatility(minuteCloses []float64) (float64, bool) {
	sum, count := 0.0, 0
	for i := 1; i < len(minuteCloses); i++ {
		if (minuteCloses[i-1] <= 0 || minuteCloses[i] <= 0) {
			continue
		}
		r := math.Log(minuteCloses[i] / minuteCloses[i-1])
		sum += r * r
		count++
	}
	if (count < 10 || sum == 0) {
		return 0, false
	}

	perMinute := math.Sqrt(sum / float64(count))
	return perMinute * math.Sqrt(OptionDuration.Seconds()/60), true
}

// OptionFork is a round's fork around its start price.
type OptionFork struct {
	Start *big.Rat
	Upper *big.Rat
	Lower *big.Rat
}

// NewOptionFork puts the fork around start: half-width optionInsideZ ×
// volatility × start, rounded up to whole steps of the price's last
// decimal (see OptionPriceDecimals) and never under one step — so a
// finish exactly at the start price is always inside.
func NewOptionFork(start *big.Rat, volatility float64) OptionFork {
	decimals := OptionPriceDecimals(start)
	step := new(big.Rat).SetFrac(big.NewInt(1), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil))

	startFloat, _ := start.Float64()
	steps := math.Ceil(optionInsideZ * volatility * startFloat / ratToFloat(step))
	if (steps < 1 || math.IsNaN(steps)) {
		steps = 1
	}
	half := new(big.Rat).Mul(step, new(big.Rat).SetInt64(int64(steps)))

	return OptionFork{
		Start: start,
		Upper: new(big.Rat).Add(start, half),
		Lower: new(big.Rat).Sub(start, half),
	}
}

func ratToFloat(value *big.Rat) float64 {
	f, _ := value.Float64()
	return f
}

// OptionPriceDecimals: forks are in cents for prices of $100 and more, in
// 1/10 000 of a dollar below.
func OptionPriceDecimals(price *big.Rat) int {
	if (price.Cmp(big.NewRat(100, 1)) >= 0) {
		return 2
	}

	return 4
}

// OptionWins: side wins with the finish price against fork.
func OptionWins(side string, fork OptionFork, finish *big.Rat) bool {
	if (side == OptionUp) {
		return finish.Cmp(fork.Upper) > 0
	}

	return finish.Cmp(fork.Lower) < 0
}

// OptionPayoutMultiplier: a winning bet pays double its stake.
const OptionPayoutMultiplier = 2

// maxOptionStake keeps a double payout far from int64 overflow.
const maxOptionStake = int64(1_000_000_000_000_000)

var ErrBadOptionStake = errors.New("ставка — целое число от 1")

func ValidOptionStake(stake int64) error {
	if (stake < 1 || stake > maxOptionStake) {
		return ErrBadOptionStake
	}

	return nil
}
