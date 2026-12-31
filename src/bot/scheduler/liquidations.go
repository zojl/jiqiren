package scheduler

import (
	"log"
	"time"

	"jiqiren/bot/database/repository"
	"jiqiren/bot/external/coinbase"
)

// LiquidationEvery is how often open leveraged positions are checked
// against the market.
const LiquidationEvery = 5 * time.Second

func runLiquidations() {
	for {
		CheckLiquidations(time.Now(), coinbase.SpotPrice)
		time.Sleep(LiquidationEvery)
	}
}

// CheckLiquidations liquidates every open position that's under water at
// the current price (from price — Coinbase in production). One price per
// coin with open positions; a coin whose price can't be had is simply
// checked next time. Returns how many positions it liquidated.
func CheckLiquidations(now time.Time, price func(string) (coinbase.Price, error)) int {
	liquidated := 0
	positions, err := repository.FindAllOpenLeveragePositions()
	if (err != nil) {
		log.Println("liquidations: " + err.Error())
		return 0
	}

	quotes := map[string]*coinbase.Price{}
	for _, position := range positions {
		quote, known := quotes[position.Symbol]
		if (!known) {
			if fetched, err := price(position.Symbol); (err == nil) {
				quote = &fetched
			}
			quotes[position.Symbol] = quote
		}
		if (quote == nil) {
			continue
		}

		rules, err := repository.LeverageRules(position)
		if (err != nil || !rules.Liquidated(quote.USD, now)) {
			continue
		}

		applied, err := repository.LiquidateLeveragePosition(position.UserId, position.Id, quote.USD, quote.Text, now)
		if (err != nil) {
			log.Printf("liquidations: position %d: %v", position.Id, err)
		} else if (applied) {
			liquidated++
		}
	}

	return liquidated
}
