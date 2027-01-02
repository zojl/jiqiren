package casino

import (
	"testing"
	"time"
)

var leverageOpened = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

func position(t *testing.T, side string, leverage int, margin int64, entry string) LeveragePosition {
	return LeveragePosition{Side: side, Leverage: leverage, Margin: margin, Entry: mustPrice(t, entry), Opened: leverageOpened}
}

func TestValidLeveragePosition(t *testing.T) {
	for _, leverage := range []int{2, 5, 10, 20, 50} {
		if (ValidLeveragePosition(LeverageLong, leverage, 100) != nil || ValidLeveragePosition(LeverageShort, leverage, 100) != nil) {
			t.Fatalf("×%d refused", leverage)
		}
	}
	bad := []struct {
		side string
		leverage int
		margin int64
	}{{"long", 3, 100}, {"long", 100, 100}, {"long", 25, 100}, {"up", 10, 100}, {"long", 10, 0}, {"short", 2, -5}, {"long", 2, maxLeverageMargin + 1}}
	for _, b := range bad {
		if (ValidLeveragePosition(b.side, b.leverage, b.margin) == nil) {
			t.Errorf("%+v accepted", b)
		}
	}
}

// Reference values computed with Python's Fraction.
func TestLeveragePnLAndFees(t *testing.T) {
	long := position(t, LeverageLong, 10, 1000, "50000")
	short := position(t, LeverageShort, 10, 1000, "50000")

	if (long.Notional() != 10000 || TradeFee(10000) != 10 || TradeFee(20) != 1 || TradeFee(0) != 0) {
		t.Fatal("notional and fee")
	}
	if (long.PnL(mustPrice(t, "51500")) != 300 || long.PnL(mustPrice(t, "48500")) != -300 || short.PnL(mustPrice(t, "51500")) != -300 || short.PnL(mustPrice(t, "48500")) != 300) {
		t.Fatal("±3% at ×10 is ±300")
	}
	// Rounding is down: a hair of profit is 0, a hair of loss is −1.
	if (long.PnL(mustPrice(t, "50000.01")) != 0 || long.PnL(mustPrice(t, "49999.99")) != -1) {
		t.Fatal("P&L rounds down")
	}

	if (long.Funding(leverageOpened) != 0 || long.Funding(leverageOpened.Add(time.Second)) != 1 || long.Funding(leverageOpened.Add(time.Hour)) != 1 || long.Funding(leverageOpened.Add(10*time.Hour)) != 10) {
		t.Fatal("funding: 0.01% of the notional an hour, rounded up")
	}

	// +3% an hour later: 1000 + 300 − 1 funding − 10 closing fee.
	if got := long.Equity(mustPrice(t, "51500"), leverageOpened.Add(time.Hour)); (got != 1289) {
		t.Fatalf("equity = %d, want 1289", got)
	}
}

func TestLeverageLiquidation(t *testing.T) {
	long := position(t, LeverageLong, 10, 1000, "50000")
	short := position(t, LeverageShort, 10, 1000, "50000")
	now := leverageOpened

	if (long.LiquidationPrice(now).FloatString(2) != "45050.00" || short.LiquidationPrice(now).FloatString(2) != "54950.00") {
		t.Fatalf("liquidation prices %s / %s", long.LiquidationPrice(now).FloatString(2), short.LiquidationPrice(now).FloatString(2))
	}
	if (!long.Liquidated(mustPrice(t, "45050"), now) || long.Liquidated(mustPrice(t, "45100"), now)) {
		t.Fatal("a long is liquidated at its liquidation price, not above")
	}
	if (!short.Liquidated(mustPrice(t, "54950"), now) || short.Liquidated(mustPrice(t, "54900"), now)) {
		t.Fatal("a short is liquidated at its liquidation price, not below")
	}

	// A price far past the line loses the margin — and not a cent more.
	if (long.Payout(mustPrice(t, "1"), now) != 0 || short.Payout(mustPrice(t, "1000000"), now) != 0) {
		t.Fatal("the payout never goes below zero")
	}

	// Funding pulls the liquidation price closer over time.
	later := now.Add(100 * time.Hour)
	if (long.LiquidationPrice(later).Cmp(long.LiquidationPrice(now)) <= 0) {
		t.Fatal("a long's liquidation price must rise as funding accrues")
	}

	// ×50: 50 000 notional, 50 closing fee — a 1.9% fall takes it all.
	wild := position(t, LeverageLong, 50, 1000, "50000")
	if (wild.LiquidationPrice(now).FloatString(2) != "49050.00" || !wild.Liquidated(mustPrice(t, "49050"), now) || wild.Liquidated(mustPrice(t, "49100"), now)) {
		t.Fatalf("×50 liquidation price %s", wild.LiquidationPrice(now).FloatString(2))
	}
	if (TradeFee(wild.Notional()) != 50 || wild.Funding(now.Add(time.Hour)) != 5) {
		t.Fatal("×50 fees")
	}

	// ×2 is far safer: the price has to halve.
	safe := position(t, LeverageLong, 2, 1000, "50000")
	if (safe.Liquidated(mustPrice(t, "30000"), now) || !safe.Liquidated(mustPrice(t, "25010"), now)) {
		t.Fatal("×2 liquidates only near half the price")
	}
}

// Opening and closing straight away at the same price always costs both
// fees: no free round trips.
func TestLeverageRoundTripCostsTheFees(t *testing.T) {
	for _, leverage := range []int{2, 5, 10, 20, 50} {
		for _, margin := range []int64{1, 7, 100, 12345, 1_000_000} {
			p := position(t, LeverageLong, leverage, margin, "1611.26")
			if (p.Payout(mustPrice(t, "1611.26"), leverageOpened) != margin-TradeFee(p.Notional()) && margin > TradeFee(p.Notional())) {
				t.Fatalf("×%d margin %d: payout %d", leverage, margin, p.Payout(mustPrice(t, "1611.26"), leverageOpened))
			}
		}
	}
}
