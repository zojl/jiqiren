package options

import (
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/repository"
)

func TestHistoryKeepsTheLastTicks(t *testing.T) {
	start := time.Date(2027, 1, 2, 13, 0, 0, 0, time.UTC)
	for i := 0; i < HistorySize+5; i++ {
		price, _ := casino.ParseUSDPrice("100.00")
		SetRound(repository.OptionRound{Symbol: "ETH", Start: start.Add(time.Duration(i) * casino.OptionRoundEvery), PriceText: "100.00", Fork: casino.NewOptionFork(price, 0.01)})
	}
	ticks := History("ETH")
	if (len(ticks) != HistorySize || !ticks[len(ticks)-1].At.Equal(start.Add(time.Duration(HistorySize+4)*casino.OptionRoundEvery)) || ticks[0].Price != 100) {
		t.Fatalf("history = %+v", ticks)
	}
	if (len(History("TON")) != 0) {
		t.Fatal("an unwatched coin has no history")
	}
}
