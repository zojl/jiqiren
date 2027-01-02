// Package options keeps the binary options' live state: each coin's
// current round (its start price and fork), which coins players are
// watching, and the last volatility known for each. It lives in memory —
// after a restart the next tick starts fresh rounds; bets themselves are
// in the database (repository/options.go).
package options

import (
	"sync"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/repository"
)

// WatchedFor: a coin counts as watched this long after a player last
// asked for its round — a few refreshes' worth.
const WatchedFor = 20 * time.Second

// HistorySize: how many ticks of each coin's price are kept for the live
// chart — two minutes' worth.
const HistorySize = 24

// Tick is one coin's price at a tick, for the live chart.
type Tick struct {
	At time.Time
	Price float64
}

var (
	mutex sync.Mutex
	rounds = map[string]repository.OptionRound{}
	history = map[string][]Tick{}
	watched = map[string]time.Time{}
	volatility = map[string]float64{}
)

// Watch notes that a player is looking at symbol's options at now, so
// the coming ticks fetch its price and open rounds for it.
func Watch(symbol string, now time.Time) {
	mutex.Lock()
	watched[symbol] = now
	mutex.Unlock()
}

// Watched: the coins looked at within WatchedFor of now.
func Watched(now time.Time) []string {
	mutex.Lock()
	defer mutex.Unlock()

	symbols := []string{}
	for _, coin := range casino.CryptoCoins() {
		if at, ok := watched[coin.Symbol]; (ok && now.Sub(at) < WatchedFor) {
			symbols = append(symbols, coin.Symbol)
		}
	}

	return symbols
}

// SetRound makes round symbol's current one, and adds its start price to
// the coin's history.
func SetRound(round repository.OptionRound) {
	price, _ := round.Fork.Start.Float64()
	mutex.Lock()
	rounds[round.Symbol] = round
	ticks := append(history[round.Symbol], Tick{At: round.Start, Price: price})
	if (len(ticks) > HistorySize) {
		ticks = ticks[len(ticks)-HistorySize:]
	}
	history[round.Symbol] = ticks
	mutex.Unlock()
}

// History is symbol's recent tick prices, oldest first.
func History(symbol string) []Tick {
	mutex.Lock()
	defer mutex.Unlock()

	return append([]Tick(nil), history[symbol]...)
}

// Current is symbol's round open for bets at now — none between a round
// ending and the next tick's price arriving, or with no price at all.
func Current(symbol string, now time.Time) (repository.OptionRound, bool) {
	mutex.Lock()
	round, ok := rounds[symbol]
	mutex.Unlock()
	if (!ok || !casino.OptionRoundOpen(round.Start, now)) {
		return repository.OptionRound{}, false
	}

	return round, true
}

// Volatility is symbol's volatility from fresh (as the minute candles
// give it) when known, else the last one known; ok false with neither.
func Volatility(symbol string, fresh float64, freshOk bool) (float64, bool) {
	mutex.Lock()
	defer mutex.Unlock()
	if (freshOk) {
		volatility[symbol] = fresh
		return fresh, true
	}

	last, ok := volatility[symbol]
	return last, ok
}
