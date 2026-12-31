package casino

import (
	"math/big"
	"math/rand"
	"testing"
)

func mustPrice(t *testing.T, text string) *big.Rat {
	t.Helper()
	price, err := ParseUSDPrice(text)
	if (err != nil) {
		t.Fatalf("ParseUSDPrice(%q): %v", text, err)
	}
	return price
}

func TestParseUSDPrice(t *testing.T) {
	for _, text := range []string{"49696.04", "0.6775", "1611.26", "3"} {
		mustPrice(t, text)
	}
	for _, text := range []string{"", "0", "-5", "abc", "1e5", "1/2"} {
		if _, err := ParseUSDPrice(text); (err == nil) {
			t.Errorf("%q accepted", text)
		}
	}
}

func TestCoinsForMoney(t *testing.T) {
	// $49 696.04 per BTC: 10 000 money = $100, minus 0.5% = $99.50 →
	// 99.5 / 49696.04 BTC = 0.00200217… → 200 217 units, rounded down.
	units, err := CoinsForMoney(10000, mustPrice(t, "49696.04"))
	if (err != nil || units != 200217) {
		t.Fatalf("units = %d, err = %v", units, err)
	}

	// TON at $0.6775: 100 money = $1 → $0.995 → 1.46863468… TON.
	units, err = CoinsForMoney(100, mustPrice(t, "0.6775"))
	if (err != nil || units != 146863468) {
		t.Fatalf("TON units = %d, err = %v", units, err)
	}

	if _, err := CoinsForMoney(0, mustPrice(t, "1")); (err == nil) {
		t.Fatal("zero money accepted")
	}
	// 1 money at $10 000 000 per coin buys less than one unit.
	if _, err := CoinsForMoney(1, mustPrice(t, "10000000")); (err != ErrTooSmallTrade) {
		t.Fatalf("err = %v, want ErrTooSmallTrade", err)
	}
}

func TestMoneyForCoins(t *testing.T) {
	// 0.002 BTC at $49 696.04 = $99.39208, minus 0.5% = $98.8951196 → 9889 money.
	money, err := MoneyForCoins(200000, mustPrice(t, "49696.04"))
	if (err != nil || money != 9889) {
		t.Fatalf("money = %d, err = %v", money, err)
	}
	if _, err := MoneyForCoins(1, mustPrice(t, "0.6775")); (err != ErrTooSmallTrade) {
		t.Fatalf("err = %v, want ErrTooSmallTrade", err)
	}
	if (MarketValue(200000, mustPrice(t, "49696.04")) != 9939) {
		t.Fatal("market value")
	}
}

// Buying and selling straight back at the same price can never make
// money: the player gets back at most 99.0025% (two fees), rounding only
// ever takes a bit more.
func TestRoundTripNeverGains(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for _, text := range []string{"49696.04", "1611.26", "0.6775", "0.0001", "250000"} {
		price := mustPrice(t, text)
		for i := 0; i < 2000; i++ {
			money := int64(rng.Intn(10_000_000) + 1)
			units, err := CoinsForMoney(money, price)
			if (err != nil) {
				continue
			}
			back, err := MoneyForCoins(units, price)
			if (err != nil) {
				continue
			}
			if (back*1000000 > money*990025) {
				t.Fatalf("%s: %d money → %d units → %d money back", text, money, units, back)
			}
		}
	}
}

func TestParseCoinAmount(t *testing.T) {
	cases := map[string]int64{"1": 100000000, "0.0005": 50000, "1,5": 150000000, ".25": 25000000, "0.00000001": 1, " 2 ": 200000000}
	for text, want := range cases {
		if got, err := ParseCoinAmount(text); (err != nil || got != want) {
			t.Errorf("ParseCoinAmount(%q) = %d, %v; want %d", text, got, err, want)
		}
	}
	for _, text := range []string{"", "0", "0.000000001", "-1", "1.2.3", "abc", "1e3", ".", "99999999999"} {
		if _, err := ParseCoinAmount(text); (err == nil) {
			t.Errorf("%q accepted", text)
		}
	}
}

func TestFormatCoins(t *testing.T) {
	cases := map[int64]string{12345: "0.00012345", 150000000: "1.5", 100000000: "1", 1: "0.00000001", 0: "0", 146125461: "1.46125461"}
	for units, want := range cases {
		if got := FormatCoins(units); (got != want) {
			t.Errorf("FormatCoins(%d) = %q, want %q", units, got, want)
		}
	}
	for _, text := range []string{"0.00012345", "1.5", "123.4"} {
		units, _ := ParseCoinAmount(text)
		if (FormatCoins(units) != text) {
			t.Errorf("round trip of %q", text)
		}
	}
}

func TestIsCryptoSymbol(t *testing.T) {
	if (!IsCryptoSymbol("BTC") || !IsCryptoSymbol("TON") || IsCryptoSymbol("DOGE") || IsCryptoSymbol("btc")) {
		t.Fatal("symbols")
	}
}
