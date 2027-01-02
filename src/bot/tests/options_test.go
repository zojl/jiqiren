package tests

import (
	"errors"
	"math/big"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/external/coinbase"
	"jiqiren/bot/options"
	"jiqiren/bot/scheduler"
)

// optionRound: a BTC round started at start from $100.00, fork ±0.07.
func optionRound(start time.Time) repository.OptionRound {
	price, _ := casino.ParseUSDPrice("100.00")
	return repository.OptionRound{Symbol: "BTC", Start: start, PriceText: "100.00", Fork: casino.NewOptionFork(price, 0.01)}
}

func usdRat(t *testing.T, text string) *big.Rat {
	t.Helper()
	price, err := casino.ParseUSDPrice(text)
	if (err != nil) {
		t.Fatal(err)
	}
	return price
}

func optionBet(t *testing.T, id uint) model.CasinoOptionBet {
	t.Helper()
	var bet model.CasinoOptionBet
	if err := database.GetDb().First(&bet, id).Error; (err != nil) {
		t.Fatal(err)
	}
	return bet
}

// uniqueOptionStart: a round start no other test run has used, so old
// open bets on the shared test database never join in.
func uniqueOptionStart() time.Time {
	return casino.OptionRoundStart(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(nextVkId.Add(1)) * time.Minute))
}

func TestOptionBetsSettle(t *testing.T) {
	user := fundedUser(t, 1000)
	start := uniqueOptionStart()
	round := optionRound(start)

	up, err := repository.PlaceOptionBet(user.Id, round, casino.OptionUp, 100, requestId(t, "option"))
	if (err != nil || up.Bet.Upper != "100.07" || up.Bet.Lower != "99.93" || up.Balance != 900) {
		t.Fatalf("up = %+v, err = %v", up, err)
	}
	down, err := repository.PlaceOptionBet(user.Id, round, casino.OptionDown, 50, requestId(t, "option"))
	if (err != nil) {
		t.Fatal(err)
	}

	// The same request again replays the bet, charging nothing.
	again, err := repository.PlaceOptionBet(user.Id, round, casino.OptionUp, 100, up.Bet.RequestId)
	if (err != nil || !again.Replayed || again.Bet.Id != up.Bet.Id) {
		t.Fatalf("replay = %+v, err = %v", again, err)
	}
	assertLedgerMatches(t, user, 850)

	// Nothing settles before the finish.
	finish := start.Add(casino.OptionDuration)
	if settled, err := repository.SettleOptionBets("BTC", finish.Add(-casino.OptionRoundEvery), "200.00", usdRat(t, "200.00")); (err != nil || settled != 0) {
		t.Fatalf("settled %d early, err = %v", settled, err)
	}

	// At the finish the price is above the fork: up wins double, down loses.
	if settled, err := repository.SettleOptionBets("BTC", finish, "100.08", usdRat(t, "100.08")); (err != nil || settled != 2) {
		t.Fatalf("settled %d, err = %v", settled, err)
	}
	if bet := optionBet(t, up.Bet.Id); (bet.Status != model.OptionStatusWon || bet.Payout != 200 || bet.FinishPrice != "100.08") {
		t.Fatalf("up bet = %+v", bet)
	}
	if bet := optionBet(t, down.Bet.Id); (bet.Status != model.OptionStatusLost || bet.Payout != 0) {
		t.Fatalf("down bet = %+v", bet)
	}
	assertLedgerMatches(t, user, 1050)

	// Settling again pays nothing more.
	if settled, _ := repository.SettleOptionBets("BTC", finish, "100.08", usdRat(t, "100.08")); (settled != 0) {
		t.Fatal("a bet must settle once")
	}

	// Both ticks are kept, each with its price.
	var ticks []model.CasinoOptionTick
	database.GetDb().Where("symbol = ? AND at IN ?", "BTC", []time.Time{start, finish}).Order("at").Find(&ticks)
	if (len(ticks) != 2 || ticks[0].Price != "100.00" || ticks[1].Price != "100.08") {
		t.Fatalf("ticks = %+v", ticks)
	}
	assertLedgerMatches(t, user, 1050)
}

func TestOptionInsideTheForkLosesBoth(t *testing.T) {
	user := fundedUser(t, 1000)
	start := uniqueOptionStart()
	round := optionRound(start)
	up, _ := repository.PlaceOptionBet(user.Id, round, casino.OptionUp, 100, requestId(t, "option"))
	down, _ := repository.PlaceOptionBet(user.Id, round, casino.OptionDown, 100, requestId(t, "option"))

	// 100.07 is the fork's upper end — inside.
	if _, err := repository.SettleOptionBets("BTC", start.Add(casino.OptionDuration), "100.07", usdRat(t, "100.07")); (err != nil) {
		t.Fatal(err)
	}
	if (optionBet(t, up.Bet.Id).Status != model.OptionStatusLost || optionBet(t, down.Bet.Id).Status != model.OptionStatusLost) {
		t.Fatal("a finish inside the fork loses both sides")
	}
	assertLedgerMatches(t, user, 800)
}

func TestOptionWithoutAPriceIsRefunded(t *testing.T) {
	user := fundedUser(t, 1000)
	start := uniqueOptionStart()
	bet, _ := repository.PlaceOptionBet(user.Id, optionRound(start), casino.OptionUp, 100, requestId(t, "option"))
	finish := start.Add(casino.OptionDuration)

	// A price a little late still settles it…
	late := finish.Add(casino.OptionSettleWithin - casino.OptionRoundEvery)
	if refunded, _ := repository.RefundStaleOptionBets(late); (refunded != 0) {
		t.Fatal("refunded too early")
	}
	// …but with none for the whole minute, the stake comes back.
	if refunded, err := repository.RefundStaleOptionBets(finish.Add(casino.OptionSettleWithin)); (err != nil || refunded < 1) {
		t.Fatalf("refunded %d, err = %v", refunded, err)
	}
	if got := optionBet(t, bet.Bet.Id); (got.Status != model.OptionStatusRefunded || got.Payout != 100 || got.FinishPrice != "") {
		t.Fatalf("bet = %+v", got)
	}
	// A price that finally comes in changes nothing.
	if settled, _ := repository.SettleOptionBets("BTC", finish.Add(casino.OptionSettleWithin), "500.00", usdRat(t, "500.00")); (settled != 0) {
		t.Fatal("a refunded bet must stay refunded")
	}
	assertLedgerMatches(t, user, 1000)
}

func TestOptionBetNeedsTheMoney(t *testing.T) {
	user := fundedUser(t, 99)
	if _, err := repository.PlaceOptionBet(user.Id, optionRound(uniqueOptionStart()), casino.OptionUp, 100, requestId(t, "option")); (!errors.Is(err, repository.ErrInsufficientFunds)) {
		t.Fatalf("err = %v, want ErrInsufficientFunds", err)
	}
	var count int64
	database.GetDb().Model(&model.CasinoOptionBet{}).Where("user_id = ?", user.Id).Count(&count)
	if (count != 0) {
		t.Fatal("a refused bet must not be stored")
	}
	assertLedgerMatches(t, user, 99)
}

// A tick opens a round for a watched coin and settles what's due.
func TestTickOptions(t *testing.T) {
	user := fundedUser(t, 1000)
	start := uniqueOptionStart()
	bet, _ := repository.PlaceOptionBet(user.Id, optionRound(start), casino.OptionDown, 100, requestId(t, "option"))
	finish := start.Add(casino.OptionDuration)

	closes := func(string) ([]float64, error) {
		prices := []float64{}
		for i := 0; i < 61; i++ {
			prices = append(prices, 100+float64(i%2)*0.1)
		}
		return prices, nil
	}
	price := func(symbol string) (coinbase.Price, error) {
		return coinbase.Price{Symbol: symbol, USD: usdRat(t, "99.50"), Text: "99.50", FetchedAt: finish}, nil
	}

	options.Watch("BTC", finish)
	scheduler.TickOptions(finish, price, closes)

	if got := optionBet(t, bet.Bet.Id); (got.Status != model.OptionStatusWon || got.Payout != 200) {
		t.Fatalf("bet = %+v", got)
	}
	round, ok := options.Current("BTC", finish.Add(time.Second))
	if (!ok || !round.Start.Equal(finish) || round.PriceText != "99.50" || round.Fork.Upper.Cmp(round.Fork.Start) <= 0) {
		t.Fatalf("round = %+v, %v", round, ok)
	}
	if _, ok := options.Current("BTC", finish.Add(casino.OptionRoundEvery)); (ok) {
		t.Fatal("a round is over once the next one should have started")
	}
	assertLedgerMatches(t, user, 1000-100+200)
}
