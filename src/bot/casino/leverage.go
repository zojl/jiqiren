package casino

import (
	"errors"
	"math/big"
	"time"
)

// Leveraged crypto positions — perpetual, like on crypto exchanges: a
// player puts up a margin and picks a leverage, and the position moves like
// a trade of margin × leverage (its notional). A long gains when the price
// rises, a short when it falls.
//
//   - Opening and closing each cost 0.1% of the notional, holding costs
//     0.01% of it per hour (funding), all rounded up.
//   - Profit and loss are rounded down.
//   - Equity = margin + P&L − funding − closing fee. Once it's gone (≤ 0)
//     the position is liquidated and the margin is lost — never more: if
//     the price jumps past the line, the payout is just zero.

const (
	LeverageLong = "long"
	LeverageShort = "short"
)

var leverageChoices = []int{2, 5, 10, 20, 50}

func LeverageChoices() []int {
	return leverageChoices
}

func ValidLeverage(leverage int) bool {
	for _, choice := range leverageChoices {
		if (choice == leverage) {
			return true
		}
	}

	return false
}

// Fees in parts per million of the notional.
const (
	leverageTradeFeePpm = 1000 // 0.1% to open, 0.1% to close
	leverageFundingPpmPerHour = 100 // 0.01% an hour
)

// maxLeverageMargin keeps notional × price ratios far from int64 overflow.
const maxLeverageMargin = int64(100_000_000_000_000)

var ErrBadLeverage = errors.New("некорректная позиция")

// LeveragePosition is what the rules need of an open position.
type LeveragePosition struct {
	Side string
	Leverage int
	Margin int64
	Entry *big.Rat // USD
	Opened time.Time
}

func ValidLeveragePosition(side string, leverage int, margin int64) error {
	if ((side != LeverageLong && side != LeverageShort) || !ValidLeverage(leverage) || margin < 1 || margin > maxLeverageMargin) {
		return ErrBadLeverage
	}

	return nil
}

func (p LeveragePosition) Notional() int64 {
	return p.Margin * int64(p.Leverage)
}

func ceilDiv(a int64, b int64) int64 {
	if (a <= 0) {
		return 0
	}

	return (a + b - 1) / b
}

// TradeFee is the fee to open — or to close — a position of notional.
func TradeFee(notional int64) int64 {
	return ceilDiv(notional*leverageTradeFeePpm, 1_000_000)
}

// Funding is what holding the position has cost by now.
func (p LeveragePosition) Funding(now time.Time) int64 {
	seconds := int64(now.Sub(p.Opened) / time.Second)
	if (seconds <= 0) {
		return 0
	}

	cost := new(big.Int).Mul(big.NewInt(p.Notional()), big.NewInt(seconds*leverageFundingPpmPerHour))
	divisor := big.NewInt(3600 * 1_000_000)
	quotient, remainder := new(big.Int).QuoRem(cost, divisor, new(big.Int))
	if (remainder.Sign() > 0) {
		quotient.Add(quotient, big.NewInt(1))
	}

	return quotient.Int64()
}

// PnL is the position's profit (or loss, negative) at price, rounded down.
func (p LeveragePosition) PnL(price *big.Rat) int64 {
	change := new(big.Rat).Quo(price, p.Entry)
	change.Sub(change, big.NewRat(1, 1))
	if (p.Side == LeverageShort) {
		change.Neg(change)
	}

	value := new(big.Rat).Mul(change, big.NewRat(p.Notional(), 1))
	floor := new(big.Int).Div(value.Num(), value.Denom()) // Div rounds toward −∞ for a positive divisor

	return floor.Int64()
}

// Equity is what closing at price, now, would pay before the zero floor.
func (p LeveragePosition) Equity(price *big.Rat, now time.Time) int64 {
	return p.Margin + p.PnL(price) - p.Funding(now) - TradeFee(p.Notional())
}

// Payout is what closing at price, now, pays out: equity, but never below 0.
func (p LeveragePosition) Payout(price *big.Rat, now time.Time) int64 {
	if equity := p.Equity(price, now); (equity > 0) {
		return equity
	}

	return 0
}

func (p LeveragePosition) Liquidated(price *big.Rat, now time.Time) bool {
	return p.Equity(price, now) <= 0
}

// LiquidationPrice is where equity hits zero as of now (funding keeps
// pulling it closer). For display: the liquidation check uses Equity.
func (p LeveragePosition) LiquidationPrice(now time.Time) *big.Rat {
	buffer := p.Margin - p.Funding(now) - TradeFee(p.Notional())
	share := big.NewRat(buffer, p.Notional())
	if (p.Side == LeverageLong) {
		share.Neg(share)
	}

	ratio := new(big.Rat).Add(big.NewRat(1, 1), share)
	if (ratio.Sign() < 0) {
		ratio.SetInt64(0)
	}

	return ratio.Mul(ratio, p.Entry)
}
