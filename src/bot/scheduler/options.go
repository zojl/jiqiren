package scheduler

import (
	"log"
	"sync"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/external/coinbase"
	"jiqiren/bot/options"
)

// runOptions ticks on the option round grid (casino.OptionRoundEvery),
// right at each mark.
func runOptions() {
	for {
		now := time.Now()
		next := casino.OptionRoundStart(now).Add(casino.OptionRoundEvery)
		time.Sleep(next.Sub(now))
		TickOptions(next, coinbase.FreshSpotPrice, minuteCloses)
	}
}

func minuteCloses(symbol string) ([]float64, error) {
	candles, err := coinbase.Candles(symbol, 60)
	if (err != nil) {
		return nil, err
	}
	closes := make([]float64, 0, len(candles))
	for _, candle := range candles {
		closes = append(closes, candle.Close)
	}

	return closes, nil
}

// TickOptions runs one tick at tick (a grid mark): for every coin that's
// watched or has bets finished by now, one fresh price. A watched coin's
// price starts its next round; bets finished by the tick are settled at
// it. Then bets left without a price for too long are refunded. A coin
// whose price can't be had opens no round and settles nothing this tick.
func TickOptions(tick time.Time, price func(string) (coinbase.Price, error), closes func(string) ([]float64, error)) {
	due, err := repository.OptionSymbolsDue(tick)
	if (err != nil) {
		log.Println("options: " + err.Error())
	}
	watched := options.Watched(tick)

	needed := map[string]bool{}
	for _, symbol := range append(due, watched...) {
		needed[symbol] = true
	}
	isWatched := map[string]bool{}
	for _, symbol := range watched {
		isWatched[symbol] = true
	}

	var group sync.WaitGroup
	for symbol := range needed {
		group.Add(1)
		go func(symbol string) {
			defer group.Done()
			quote, err := price(symbol)
			if (err != nil) {
				return
			}

			if (isWatched[symbol]) {
				openOptionRound(symbol, tick, quote, closes)
			}
			if _, err := repository.SettleOptionBets(symbol, tick, quote.Text, quote.USD); (err != nil) {
				log.Printf("options: settle %s: %v", symbol, err)
			}
		}(symbol)
	}
	group.Wait()

	if _, err := repository.RefundStaleOptionBets(tick); (err != nil) {
		log.Println("options: refund: " + err.Error())
	}
}

func openOptionRound(symbol string, tick time.Time, quote coinbase.Price, closes func(string) ([]float64, error)) {
	fresh, freshOk := 0.0, false
	if prices, err := closes(symbol); (err == nil) {
		fresh, freshOk = casino.OptionVolatility(prices)
	}
	volatility, ok := options.Volatility(symbol, fresh, freshOk)
	if (!ok) {
		return // no fork without knowing how the coin moves
	}

	options.SetRound(repository.OptionRound{
		Symbol: symbol,
		Start: tick,
		PriceText: quote.Text,
		Fork: casino.NewOptionFork(quote.USD, volatility),
	})
}
