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

var (
	mutex sync.Mutex
	rounds = map[string]repository.OptionRound{}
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

// SetRound makes round symbol's current one.
func SetRound(round repository.OptionRound) {
	mutex.Lock()
	rounds[round.Symbol] = round
	mutex.Unlock()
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
