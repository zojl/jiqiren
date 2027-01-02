package handlers

import (
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
)

func TestOptionViews(t *testing.T) {
	start := time.Date(2027, 1, 2, 10, 0, 5, 0, time.UTC) // 13:00:05 МСК
	price, _ := casino.ParseUSDPrice("47283.79")
	round := buildOptionRoundView(repository.OptionRound{Symbol: "BTC", Start: start, PriceText: "47283.79", Fork: casino.NewOptionFork(price, 0.001)})
	if (round.Upper != "$47\u00a0286.76" || round.Lower != "$47\u00a0280.82" || round.FinishLabel != "13:00:40" || round.Closes-round.Start != 5000 || round.Finish-round.Start != 35000) {
		t.Fatalf("round = %+v", round)
	}

	bet := model.CasinoOptionBet{Id: 3, Symbol: "BTC", Side: casino.OptionDown, Stake: 50, StartPrice: "47283.79", Upper: "47286.76", Lower: "47280.82", StartAt: start, FinishAt: start.Add(casino.OptionDuration), Status: model.OptionStatusOpen}
	open := buildOptionBetView(bet)
	if (open.Bet != "▼ BTC ниже $47\u00a0280.82" || open.Threshold != 47280.82 || open.UpperUSD != 47286.76 || open.LowerUSD != 47280.82 || open.Start != start.UnixMilli() || open.Status != "идёт" || open.Net != "") {
		t.Fatalf("open = %+v", open)
	}

	bet.Status, bet.Payout, bet.FinishPrice = model.OptionStatusWon, 100, "47270.00"
	won := buildOptionBetView(bet)
	if (!won.IsWin || won.Net != "+50" || won.FinishPrice != "$47\u00a0270.00" || won.Status != "выигрыш") {
		t.Fatalf("won = %+v", won)
	}
	if (casinoOperationLabel(model.CasinoKindOptionBet+":BTC", nil) != "опцион: ставка BTC" || casinoOperationLabel(model.CasinoKindOptionRefund+":TON", nil) != "опцион: возврат TON") {
		t.Fatal("ledger labels")
	}
}
