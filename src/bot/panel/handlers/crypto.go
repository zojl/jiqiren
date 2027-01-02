package handlers

import (
	"encoding/json"
	"errors"
	"math/big"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/external/coinbase"
	"jiqiren/bot/panel/templates"
)

const cryptoHistorySize = 20

// spotPrice and candles are the price sources, swappable in tests.
var spotPrice = coinbase.SpotPrice
var candles = coinbase.Candles

// cryptoChartRanges: what the chart can show, and in which candles —
// each a few hundred points at most.
var cryptoChartRanges = map[string]struct {
	granularity int
	span time.Duration
}{
	"hour": {60, time.Hour},
	"day": {300, 24 * time.Hour},
	"week": {3600, 7 * 24 * time.Hour},
	"month": {21600, 30 * 24 * time.Hour},
}

type cryptoCoinView struct {
	Symbol string `json:"symbol"`
	Name string `json:"name"`
	Available bool `json:"available"`
	// USD: "$49 696.04"; PerCoin: what one coin costs in money, "4 969 604".
	USD string `json:"usd"`
	PerCoin string `json:"perCoin"`
	Held string `json:"held"`
	HeldUnits int64 `json:"heldUnits"`
	// Value: what the holding is worth at the market price, before the fee.
	Value string `json:"value"`
}

type cryptoTradeView struct {
	Date string `json:"date"`
	Symbol string `json:"symbol"`
	Side string `json:"side"`
	IsBuy bool `json:"isBuy"`
	Coins string `json:"coins"`
	Money string `json:"money"`
	Price string `json:"price"`
}

type cryptoPageData struct {
	Tabs casinoTabsData
	WelcomeBonus string
	Balance string
	BalanceRaw int64
	Coins []cryptoCoinView
	Trades []cryptoTradeView
	Leverages []int
}

// formatUSD: "49696.04" → "$49 696.04", digits grouped like money.
func formatUSD(text string) string {
	whole, fraction, _ := strings.Cut(text, ".")
	digits := new(big.Int)
	if _, ok := digits.SetString(whole, 10); (!ok) {
		return "$" + text
	}

	out := "$" + groupThousands(digits.Uint64())
	if (fraction != "") {
		out += "." + fraction
	}

	return out
}

// moneyPerCoin: what one whole coin costs in money — whole and grouped
// from 1 000 up ("49 696" for BTC), two decimals from 1 ("16.11"), four
// below that ("0.6775" for TON).
func moneyPerCoin(usd *big.Rat) string {
	money := new(big.Rat).Mul(usd, big.NewRat(casino.MoneyPerUSD, 1))
	if (money.Cmp(big.NewRat(1000, 1)) >= 0) {
		return groupThousands(new(big.Int).Quo(money.Num(), money.Denom()).Uint64())
	}

	decimals := 4
	if (money.Cmp(big.NewRat(1, 1)) >= 0) {
		decimals = 2
	}

	return strings.TrimSuffix(strings.TrimRight(money.FloatString(decimals), "0"), ".")
}

func buildCryptoCoinViews(holdings map[string]int64, price func(string) (coinbase.Price, error)) []cryptoCoinView {
	views := []cryptoCoinView{}
	for _, coin := range casino.CryptoCoins() {
		view := cryptoCoinView{Symbol: coin.Symbol, Name: coin.Name, Held: casino.FormatCoins(holdings[coin.Symbol]), HeldUnits: holdings[coin.Symbol]}
		if quote, err := price(coin.Symbol); (err == nil) {
			view.Available = true
			view.USD = formatUSD(quote.Text)
			view.PerCoin = moneyPerCoin(quote.USD)
			view.Value = groupThousands(uint64(casino.MarketValue(holdings[coin.Symbol], quote.USD)))
		}
		views = append(views, view)
	}

	return views
}

func buildCryptoTradeView(trade model.CasinoCryptoTrade) cryptoTradeView {
	view := cryptoTradeView{
		Date: trade.Created.In(moscow).Format("02.01.2006 15:04:05"),
		Symbol: trade.Symbol,
		IsBuy: trade.Side == repository.CryptoBuy,
		Coins: casino.FormatCoins(trade.Units),
		Money: groupThousands(uint64(trade.Money)),
		Price: formatUSD(trade.Price),
	}
	view.Side = "продажа"
	if (view.IsBuy) {
		view.Side = "покупка"
	}

	return view
}

func CryptoPage(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	welcome := welcomeBonusNote(user)

	balance, balanceErr := repository.CasinoBalance(user.Id)
	holdings, holdingsErr := repository.FindCryptoHoldings(user.Id)
	trades, tradesErr := repository.FindCryptoTrades(user.Id, cryptoHistorySize)
	if (balanceErr != nil || holdingsErr != nil || tradesErr != nil) {
		http.Error(w, "Не удалось загрузить крипту", http.StatusInternalServerError)
		return
	}

	data := cryptoPageData{
		Tabs: casinoTabsData{Active: "crypto"},
		WelcomeBonus: welcome,
		Balance: groupThousands(uint64(balance)),
		BalanceRaw: balance,
		Coins: buildCryptoCoinViews(holdings, spotPrice),
		Leverages: casino.LeverageChoices(),
	}
	for _, trade := range trades {
		data.Trades = append(data.Trades, buildCryptoTradeView(trade))
	}

	templates.Render(w, r, "casino_crypto", data)
}

// CryptoPrices: the coins with live prices and the viewer's holdings, as
// JSON — the page refreshes them while open.
func CryptoPrices(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	holdings, err := repository.FindCryptoHoldings(user.Id)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if (err != nil) {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"error": "Не удалось загрузить курсы"})
		return
	}

	json.NewEncoder(w).Encode(map[string]interface{}{"coins": buildCryptoCoinViews(holdings, spotPrice)})
}

type cryptoTradeRequest struct {
	RequestId string `json:"requestId"`
	Symbol string `json:"symbol"`
	Side string `json:"side"`
	// Money: what to spend on a buy. Amount: how many coins to sell, as
	// typed ("0.0005"); All: sell everything held instead.
	Money int64 `json:"money"`
	Amount string `json:"amount"`
	All bool `json:"all"`
}

type cryptoTradeResponse struct {
	Error string `json:"error,omitempty"`
	Trade *cryptoTradeView `json:"trade,omitempty"`
	Balance string `json:"balance,omitempty"`
	BalanceRaw int64 `json:"balanceRaw"`
	Held string `json:"held,omitempty"`
	HeldUnits int64 `json:"heldUnits"`
	Replayed bool `json:"replayed,omitempty"`
}

var cryptoErrorTexts = map[error]string{
	repository.ErrInsufficientFunds: "Не хватает денег на балансе",
	repository.ErrInsufficientCoins: "Не хватает монет",
	casino.ErrTooSmallTrade: "Слишком маленькая сделка",
	casino.ErrBadCryptoAmount: "Некорректная сумма",
}

// CryptoTrade buys or sells a coin at the price the server fetches right
// now — never at a price the page sends. JSON only, like RouletteSpin.
func CryptoTrade(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, response cryptoTradeResponse) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(response)
	}

	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); (err != nil || mediaType != "application/json") {
		reply(http.StatusUnsupportedMediaType, cryptoTradeResponse{Error: "ожидается JSON"})
		return
	}

	request := cryptoTradeRequest{}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, rouletteRequestLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); (err != nil || !casino.IsCryptoSymbol(request.Symbol) || (request.Side != repository.CryptoBuy && request.Side != repository.CryptoSell)) {
		reply(http.StatusBadRequest, cryptoTradeResponse{Error: "некорректный запрос"})
		return
	}

	quote, err := spotPrice(request.Symbol)
	if (err != nil) {
		reply(http.StatusServiceUnavailable, cryptoTradeResponse{Error: "Курс сейчас недоступен — попробуйте чуть позже"})
		return
	}

	var result *repository.CryptoTradeResult
	if (request.Side == repository.CryptoBuy) {
		result, err = repository.BuyCrypto(user.Id, request.RequestId, request.Symbol, request.Money, quote.USD, quote.Text)
	} else {
		units := int64(0)
		if (request.All) {
			holdings, holdingsErr := repository.FindCryptoHoldings(user.Id)
			if (holdingsErr != nil) {
				reply(http.StatusInternalServerError, cryptoTradeResponse{Error: "Не удалось провести сделку"})
				return
			}
			units = holdings[request.Symbol]
		} else if units, err = casino.ParseCoinAmount(request.Amount); (err != nil) {
			reply(http.StatusBadRequest, cryptoTradeResponse{Error: "Некорректное количество монет"})
			return
		}
		if (units < 1) {
			reply(http.StatusConflict, cryptoTradeResponse{Error: "Не хватает монет"})
			return
		}
		result, err = repository.SellCrypto(user.Id, request.RequestId, request.Symbol, units, quote.USD, quote.Text)
	}

	if (err != nil) {
		for known, text := range cryptoErrorTexts {
			if (errors.Is(err, known)) {
				reply(http.StatusConflict, cryptoTradeResponse{Error: text})
				return
			}
		}
		reply(http.StatusInternalServerError, cryptoTradeResponse{Error: "Не удалось провести сделку"})
		return
	}

	view := buildCryptoTradeView(result.Trade)
	reply(http.StatusOK, cryptoTradeResponse{
		Trade: &view,
		Balance: groupThousands(uint64(result.Balance)),
		BalanceRaw: result.Balance,
		Held: casino.FormatCoins(result.Units),
		HeldUnits: result.Units,
		Replayed: result.Replayed,
	})
}

type cryptoChartPoint struct {
	At int64 `json:"t"`
	Price float64 `json:"price"`
	// Live: the current price, after the last candle — the page keeps
	// these between refreshes to draw the minutes no candle covers yet.
	Live bool `json:"live,omitempty"`
}

type cryptoChartTrade struct {
	At int64 `json:"t"`
	IsBuy bool `json:"isBuy"`
	Price float64 `json:"price"`
	Coins string `json:"coins"`
	Money string `json:"money"`
}

type cryptoChartPosition struct {
	OpenedAt int64 `json:"openedAt"`
	Entry float64 `json:"entry"`
	Liquidation float64 `json:"liquidation"`
	IsLong bool `json:"isLong"`
	Label string `json:"label"`
}

type cryptoChartResponse struct {
	Error string `json:"error,omitempty"`
	From int64 `json:"from"`
	To int64 `json:"to"`
	Points []cryptoChartPoint `json:"points"`
	Trades []cryptoChartTrade `json:"trades"`
	Positions []cryptoChartPosition `json:"positions"`
	Options []cryptoChartOption `json:"options"`
}

// cryptoChartOption: a running option bet on the charted coin — the
// threshold it has to pass, and by when.
type cryptoChartOption struct {
	Threshold float64 `json:"threshold"`
	IsUp bool `json:"isUp"`
	Label string `json:"label"`
}

func buildChartOptions(open []model.CasinoOptionBet, symbol string) []cryptoChartOption {
	chartOptions := []cryptoChartOption{}
	for _, bet := range open {
		if (bet.Symbol != symbol) {
			continue
		}
		view := buildOptionBetView(bet)
		arrow := "▼"
		if (view.IsUp) {
			arrow = "▲"
		}
		chartOptions = append(chartOptions, cryptoChartOption{Threshold: view.Threshold, IsUp: view.IsUp, Label: arrow + " до " + view.FinishLabel})
	}

	return chartOptions
}

// buildCryptoChart keeps the candles and the player's trades within
// [from, to], times in milliseconds for the page, and ends the line on
// current — the live price — when there is one.
func buildCryptoChart(history []coinbase.Candle, trades []model.CasinoCryptoTrade, current *coinbase.Price, from time.Time, to time.Time) cryptoChartResponse {
	chart := cryptoChartResponse{From: from.UnixMilli(), To: to.UnixMilli(), Points: []cryptoChartPoint{}, Trades: []cryptoChartTrade{}, Positions: []cryptoChartPosition{}, Options: []cryptoChartOption{}}
	for _, candle := range history {
		if (!candle.Time.Before(from) && !candle.Time.After(to)) {
			chart.Points = append(chart.Points, cryptoChartPoint{At: candle.Time.UnixMilli(), Price: candle.Close})
		}
	}
	if (current != nil && current.USD != nil) {
		at := current.FetchedAt
		if (at.IsZero() || at.After(to)) {
			at = to
		}
		if (len(chart.Points) == 0 || chart.Points[len(chart.Points)-1].At < at.UnixMilli()) {
			chart.Points = append(chart.Points, cryptoChartPoint{At: at.UnixMilli(), Price: ratFloat(current.USD), Live: true})
		}
	}
	for _, trade := range trades {
		price, err := strconv.ParseFloat(trade.Price, 64)
		if (err != nil || trade.Created.Before(from) || trade.Created.After(to)) {
			continue
		}
		chart.Trades = append(chart.Trades, cryptoChartTrade{
			At: trade.Created.UnixMilli(),
			IsBuy: trade.Side == repository.CryptoBuy,
			Price: price,
			Coins: casino.FormatCoins(trade.Units),
			Money: groupThousands(uint64(trade.Money)),
		})
	}

	return chart
}

// CryptoChart: a coin's price history over a range, with the viewer's own
// trades of it marked — JSON for the page's chart.
func CryptoChart(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	symbol := r.URL.Query().Get("symbol")
	window, known := cryptoChartRanges[r.URL.Query().Get("range")]
	if (!casino.IsCryptoSymbol(symbol) || !known) {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(cryptoChartResponse{Error: "некорректный запрос"})
		return
	}

	history, err := candles(symbol, window.granularity)
	if (err != nil) {
		json.NewEncoder(w).Encode(cryptoChartResponse{Error: "история курса сейчас недоступна"})
		return
	}

	to := time.Now()
	from := to.Add(-window.span)
	trades, err := repository.FindCryptoTradesSince(user.Id, symbol, from)
	if (err != nil) {
		json.NewEncoder(w).Encode(cryptoChartResponse{Error: "не удалось загрузить сделки"})
		return
	}

	var current *coinbase.Price
	if quote, err := spotPrice(symbol); (err == nil) {
		current = &quote
	}
	chart := buildCryptoChart(history, trades, current, from, to)
	if open, err := repository.FindOpenLeveragePositions(user.Id); (err == nil) {
		chart.Positions = buildChartPositions(open, symbol, to)
	}
	if bets, err := repository.FindOpenOptionBets(user.Id); (err == nil) {
		chart.Options = buildChartOptions(bets, symbol)
	}

	json.NewEncoder(w).Encode(chart)
}

// buildChartPositions: the open leveraged positions in symbol, with their
// entry and current liquidation level, for the chart.
func buildChartPositions(open []model.CasinoLeveragePosition, symbol string, now time.Time) []cryptoChartPosition {
	positions := []cryptoChartPosition{}
	for _, position := range open {
		if (position.Symbol != symbol) {
			continue
		}
		view := buildOpenLeverageView(position, nil, now)
		positions = append(positions, cryptoChartPosition{
			OpenedAt: view.OpenedAt,
			Entry: view.EntryUSD,
			Liquidation: view.LiquidationUSD,
			IsLong: view.IsLong,
			Label: view.Side + " ×" + strconv.Itoa(position.Leverage),
		})
	}

	return positions
}
