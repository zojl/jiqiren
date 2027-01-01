package handlers

import (
	"errors"
	"strings"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/external/coinbase"
)

func stubPrices(prices map[string]string) func(string) (coinbase.Price, error) {
	return func(symbol string) (coinbase.Price, error) {
		text, ok := prices[symbol]
		if (!ok) {
			return coinbase.Price{}, coinbase.ErrUnavailable
		}
		usd, err := casino.ParseUSDPrice(text)
		if (err != nil) {
			return coinbase.Price{}, err
		}
		return coinbase.Price{Symbol: symbol, USD: usd, Text: text}, nil
	}
}

func TestFormatUSDAndMoneyPerCoin(t *testing.T) {
	if got := formatUSD("49696.04"); (got != "$49 696.04") {
		t.Fatalf("formatUSD = %q", got)
	}
	if got := formatUSD("0.6775"); (got != "$0.6775") {
		t.Fatalf("formatUSD = %q", got)
	}

	cases := map[string]string{"49696.04": "49 696", "1611.26": "1 611", "0.6775": "0.6775", "3": "3", "0.5": "0.5", "16.114": "16.11", "0.00012345": "0.0001"}
	for text, want := range cases {
		usd, _ := casino.ParseUSDPrice(text)
		if got := moneyPerCoin(usd); (got != want) {
			t.Errorf("moneyPerCoin(%s) = %q, want %q", text, got, want)
		}
	}
}

func TestBuildCryptoCoinViews(t *testing.T) {
	views := buildCryptoCoinViews(map[string]int64{"BTC": 2000000}, stubPrices(map[string]string{"BTC": "49696.04", "ETH": "1611.26"}))
	if (len(views) != 3 || views[0].Symbol != "BTC" || views[2].Symbol != "TON") {
		t.Fatalf("views = %+v", views)
	}
	btc := views[0]
	if (!btc.Available || btc.Held != "0.02" || btc.Value != "993" || btc.USD != "$49 696.04" || btc.PerCoin != "49 696") {
		t.Fatalf("BTC = %+v", btc)
	}
	if (views[1].Held != "0" || views[1].Value != "0") {
		t.Fatalf("ETH = %+v", views[1])
	}
	if (views[2].Available) {
		t.Fatal("TON's price failed — it must show as unavailable")
	}
}

func TestBuildCryptoTradeView(t *testing.T) {
	view := buildCryptoTradeView(model.CasinoCryptoTrade{Symbol: "TON", Side: repository.CryptoSell, Money: 9839, Units: 146125461, Price: "0.6775", Created: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)})
	if (view.Side != "продажа" || view.IsBuy || view.Coins != "1.46125461" || view.Money != "9 839" || view.Price != "$0.6775" || view.Date != "31.12.2026 15:00:00") {
		t.Fatalf("view = %+v", view)
	}
}

func TestCryptoTemplatesAndLabels(t *testing.T) {
	page := render(t, "casino_crypto", cryptoPageData{
		Tabs: casinoTabsData{Active: "crypto"},
		Balance: "1 000",
		BalanceRaw: 1000,
		Coins: buildCryptoCoinViews(map[string]int64{"ETH": 50000000}, stubPrices(map[string]string{"ETH": "1611.26"})),
		Trades: []cryptoTradeView{{Date: "31.12.2026 15:00:00", Symbol: "ETH", Side: "покупка", IsBuy: true, Coins: "0.5", Money: "80 563", Price: "$1 611.26"}},
	})
	for _, want := range []string{
		`<a href="/panel/casino/crypto" class="active">крипта</a>`,
		`data-symbol="ETH" data-held-units="50000000"`, "$1 611.26", "покупка ETH", "недоступен",
	} {
		if (!strings.Contains(page, want)) {
			t.Errorf("crypto page lacks %q", want)
		}
	}

	top := render(t, "casino_top", casinoTopData{
		Tabs: casinoTabsData{Active: "top"},
		Holders: []casinoTopHolders{{Symbol: "BTC", Rows: []casinoTopHolderRow{{Place: 1, Name: "🈵Testoviy Igrok (39)", Coins: "0.5", IsMe: true}}}, {Symbol: "TON"}},
	})
	if (!strings.Contains(top, "держатели BTC") || !strings.Contains(top, `<tr class="casino-me"><td>1</td><td>🈵Testoviy Igrok (39)</td><td>0.5</td>`) || !strings.Contains(top, "TON пока ни у кого нет")) {
		t.Fatal("top page holders")
	}

	if (casinoOperationLabel(model.CasinoKindCryptoBuy+":BTC", nil) != "крипта: покупка BTC" || casinoOperationLabel(model.CasinoKindCryptoSell+":TON", nil) != "крипта: продажа TON") {
		t.Fatal("crypto ledger labels")
	}
	if (cryptoErrorTexts[repository.ErrInsufficientCoins] == "" || !errors.Is(coinbase.ErrUnavailable, coinbase.ErrUnavailable)) {
		t.Fatal("error texts")
	}
}

func TestBuildCryptoChart(t *testing.T) {
	to := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	from := to.Add(-24 * time.Hour)
	history := []coinbase.Candle{
		{Time: from.Add(-time.Hour), Close: 1}, // before the range
		{Time: from, Close: 49000},
		{Time: to.Add(-time.Hour), Close: 49700.5},
		{Time: to.Add(time.Minute), Close: 2}, // after it
	}
	trades := []model.CasinoCryptoTrade{
		{Side: repository.CryptoBuy, Price: "49100.25", Units: 200217, Money: 10000, Created: from.Add(time.Hour)},
		{Side: repository.CryptoSell, Price: "49650", Units: 100000, Money: 4940, Created: to.Add(-30 * time.Minute)},
		{Side: repository.CryptoBuy, Price: "48000", Units: 1, Money: 1, Created: from.Add(-time.Minute)},
	}

	chart := buildCryptoChart(history, trades, nil, from, to)
	if (len(chart.Points) != 2 || chart.Points[0].Price != 49000 || chart.Points[1].At != to.Add(-time.Hour).UnixMilli()) {
		t.Fatalf("points = %+v", chart.Points)
	}
	if (len(chart.Trades) != 2 || !chart.Trades[0].IsBuy || chart.Trades[0].Price != 49100.25 || chart.Trades[0].Coins != "0.00200217" || chart.Trades[1].IsBuy || chart.Trades[1].Money != "4 940") {
		t.Fatalf("trades = %+v", chart.Trades)
	}
	if (chart.From != from.UnixMilli() || chart.To != to.UnixMilli()) {
		t.Fatal("range")
	}

	if (len(cryptoChartRanges) != 4 || cryptoChartRanges["week"].granularity != 3600 || cryptoChartRanges["hour"].granularity != 60 || cryptoChartRanges["hour"].span != time.Hour) {
		t.Fatal("chart ranges")
	}

	// The live price ends the line, marked, after the last candle.
	price, _ := casino.ParseUSDPrice("49812.75")
	current := &coinbase.Price{Symbol: "BTC", USD: price, Text: "49812.75", FetchedAt: to.Add(-5 * time.Second)}
	live := buildCryptoChart(history, nil, current, from, to)
	end := live.Points[len(live.Points)-1]
	if (len(live.Points) != 3 || !end.Live || end.Price != 49812.75 || end.At != to.Add(-5*time.Second).UnixMilli() || live.Points[1].Live) {
		t.Fatalf("points = %+v", live.Points)
	}
	// Not when it's no newer than the last candle.
	stale := &coinbase.Price{Symbol: "BTC", USD: price, FetchedAt: to.Add(-2 * time.Hour)}
	if (len(buildCryptoChart(history, nil, stale, from, to).Points) != 2) {
		t.Fatal("a price older than the last candle must not be added")
	}
}
