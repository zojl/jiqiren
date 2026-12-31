package casino

import (
	"errors"
	"math"
	"math/big"
	"strings"
)

// Crypto desk: players swap casino money for coins and back at the live
// market price, 1 money = $1 (MoneyPerUSD). Every swap keeps a 0.5% fee — it's
// what the desk earns, and it covers the few seconds a cached price may lag
// the market, so nobody can profit from trading on a stale price.
//
// Money is in whole units, coins in CoinUnit-ths (like satoshi), both
// integers; prices are exact rationals parsed from the price feed. A
// conversion whose result wouldn't fit an int64 is refused, not wrapped.
// Every conversion rounds down — in the casino's favor.

type CryptoCoin struct {
	Symbol string
	Name string
}

var cryptoCoins = []CryptoCoin{
	{Symbol: "BTC", Name: "Bitcoin"},
	{Symbol: "ETH", Name: "Ethereum"},
	{Symbol: "TON", Name: "Toncoin"},
}

func CryptoCoins() []CryptoCoin {
	return cryptoCoins
}

func IsCryptoSymbol(symbol string) bool {
	for _, coin := range cryptoCoins {
		if (coin.Symbol == symbol) {
			return true
		}
	}

	return false
}

// CoinUnit: one coin is 10^8 units.
const CoinUnit = 100_000_000
const coinDecimals = 8

// The fee, as kept per mille: 995 of every 1000 go through (0.5%).
const cryptoKeptPerMille = 995

// maxCryptoMoney keeps every intermediate value comfortably in int64.
const maxCryptoMoney = int64(1_000_000_000_000_000)

var ErrBadPrice = errors.New("некорректный курс")
var ErrBadCryptoAmount = errors.New("некорректная сумма")
var ErrTooSmallTrade = errors.New("слишком маленькая сделка")

// ParseUSDPrice parses a decimal USD price ("49696.04") exactly.
func ParseUSDPrice(text string) (*big.Rat, error) {
	price, ok := new(big.Rat).SetString(strings.TrimSpace(text))
	if (!ok || price.Sign() <= 0 || strings.ContainsAny(text, "eE/")) {
		return nil, ErrBadPrice
	}

	return price, nil
}

// MoneyPerUSD: how much money one US dollar is — 1 money = $1.
const MoneyPerUSD = 1

// moneyPerUnit is the price of one coin unit in money.
func moneyPerUnit(usdPrice *big.Rat) *big.Rat {
	return new(big.Rat).Mul(usdPrice, big.NewRat(MoneyPerUSD, CoinUnit))
}

// floorRat rounds a non-negative value down; ok is false when it doesn't
// fit an int64.
func floorRat(value *big.Rat) (int64, bool) {
	floor := new(big.Int).Quo(value.Num(), value.Denom())
	return floor.Int64(), floor.IsInt64()
}

// CoinsForMoney is how many coin units money buys at usdPrice, after the
// fee, rounded down. ErrTooSmallTrade when that's nothing.
func CoinsForMoney(money int64, usdPrice *big.Rat) (int64, error) {
	if (money < 1 || money > maxCryptoMoney) {
		return 0, ErrBadCryptoAmount
	}

	kept := new(big.Rat).Mul(big.NewRat(money, 1), big.NewRat(cryptoKeptPerMille, 1000))
	units, fits := floorRat(new(big.Rat).Quo(kept, moneyPerUnit(usdPrice)))
	if (!fits) {
		return 0, ErrBadCryptoAmount
	}
	if (units < 1) {
		return 0, ErrTooSmallTrade
	}

	return units, nil
}

// MoneyForCoins is how much money units fetch at usdPrice, after the fee,
// rounded down. ErrTooSmallTrade when that's nothing.
func MoneyForCoins(units int64, usdPrice *big.Rat) (int64, error) {
	if (units < 1) {
		return 0, ErrBadCryptoAmount
	}

	value := new(big.Rat).Mul(big.NewRat(units, 1), moneyPerUnit(usdPrice))
	value.Mul(value, big.NewRat(cryptoKeptPerMille, 1000))
	money, fits := floorRat(value)
	if (!fits || money > maxCryptoMoney) {
		return 0, ErrBadCryptoAmount
	}
	if (money < 1) {
		return 0, ErrTooSmallTrade
	}

	return money, nil
}

// MarketValue is what units are worth at usdPrice before any fee, rounded
// down — for showing holdings, not for trading.
func MarketValue(units int64, usdPrice *big.Rat) int64 {
	value, fits := floorRat(new(big.Rat).Mul(big.NewRat(units, 1), moneyPerUnit(usdPrice)))
	if (!fits) {
		return math.MaxInt64
	}

	return value
}

// ParseCoinAmount parses a coin amount typed by a player ("0.0005",
// "1,5") into units. More than 8 decimals is refused, not rounded.
func ParseCoinAmount(text string) (int64, error) {
	text = strings.ReplaceAll(strings.TrimSpace(text), ",", ".")
	if (text == "" || strings.Count(text, ".") > 1) {
		return 0, ErrBadCryptoAmount
	}

	whole, fraction, _ := strings.Cut(text, ".")
	if (len(fraction) > coinDecimals || (whole == "" && fraction == "")) {
		return 0, ErrBadCryptoAmount
	}
	for _, r := range whole + fraction {
		if (r < '0' || r > '9') {
			return 0, ErrBadCryptoAmount
		}
	}
	if (len(whole) > 10) {
		return 0, ErrBadCryptoAmount
	}

	digits := whole + fraction + strings.Repeat("0", coinDecimals-len(fraction))
	units, ok := new(big.Int).SetString(digits, 10)
	if (!ok || units.Sign() <= 0 || !units.IsInt64()) {
		return 0, ErrBadCryptoAmount
	}

	return units.Int64(), nil
}

// FormatCoins writes units as a coin amount with no trailing zeros:
// 12345 → "0.00012345", 150000000 → "1.5".
func FormatCoins(units int64) string {
	sign := ""
	if (units < 0) {
		sign = "-"
		units = -units
	}

	whole := units / CoinUnit
	fraction := units % CoinUnit
	text := new(big.Int).SetInt64(whole).String()
	if (fraction > 0) {
		digits := new(big.Int).SetInt64(fraction).String()
		digits = strings.Repeat("0", coinDecimals-len(digits)) + digits
		text += "." + strings.TrimRight(digits, "0")
	}

	return sign + text
}
