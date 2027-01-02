package handlers

import (
	"encoding/json"
	"errors"
	"math/big"
	"mime"
	"net/http"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/external/coinbase"
)

const leverageHistorySize = 20

// freshPrice: open and close use a price fetched right then — swappable
// in tests like spotPrice.
var freshPrice = coinbase.FreshSpotPrice

type leveragePositionView struct {
	Id uint `json:"id"`
	Symbol string `json:"symbol"`
	Side string `json:"side"`
	IsLong bool `json:"isLong"`
	Leverage int `json:"leverage"`
	Margin string `json:"margin"`
	Notional string `json:"notional"`
	Entry string `json:"entry"`
	EntryUSD float64 `json:"entryUsd"`
	Opened string `json:"opened"`
	OpenedAt int64 `json:"openedAt"`
	// Open positions: the live view at the current price.
	Current string `json:"current,omitempty"`
	Liquidation string `json:"liquidation,omitempty"`
	LiquidationUSD float64 `json:"liquidationUsd,omitempty"`
	// PnL: what the position makes or loses against everything put in
	// (margin and the opening fee) — for an open one if closed now, all
	// fees and funding included; Net for a closed one. The same figure
	// either way, so closing doesn't change it.
	PnL string `json:"pnl"`
	PnLPercent string `json:"pnlPercent"`
	IsProfit bool `json:"isProfit"`
	// What an open position's PnL and Payout already take into account:
	// the opening fee (paid), the closing fee and the funding so far.
	OpenFee string `json:"openFee,omitempty"`
	CloseFee string `json:"closeFee,omitempty"`
	Funding string `json:"funding,omitempty"`
	// Payout: for an open position, what closing now would pay into the
	// balance — net of the closing fee and funding; for a closed one,
	// what it paid.
	// Closed positions.
	Status string `json:"status,omitempty"`
	Exit string `json:"exit,omitempty"`
	Closed string `json:"closed,omitempty"`
	Payout string `json:"payout,omitempty"`
}

func leverageSideLabel(side string) string {
	if (side == casino.LeverageLong) {
		return "лонг"
	}

	return "шорт"
}

func signedPercent(part int64, whole int64) string {
	if (whole == 0) {
		return ""
	}

	percent := new(big.Rat).Mul(big.NewRat(part, whole), big.NewRat(100, 1))
	text := percent.FloatString(1)
	if (part >= 0) {
		return "+" + text + "%"
	}

	return "−" + text[1:] + "%"
}

func ratFloat(value *big.Rat) float64 {
	f, _ := value.Float64()
	return f
}

func baseLeverageView(position model.CasinoLeveragePosition) leveragePositionView {
	entryUSD := 0.0
	if entry, err := casino.ParseUSDPrice(position.EntryPrice); (err == nil) {
		entryUSD = ratFloat(entry)
	}

	return leveragePositionView{
		Id: position.Id,
		Symbol: position.Symbol,
		Side: leverageSideLabel(position.Side),
		IsLong: position.Side == casino.LeverageLong,
		Leverage: position.Leverage,
		Margin: groupThousands(uint64(position.Margin)),
		Notional: groupThousands(uint64(position.Notional)),
		Entry: formatUSD(position.EntryPrice),
		EntryUSD: entryUSD,
		Opened: position.Opened.In(moscow).Format("02.01 15:04"),
		OpenedAt: position.Opened.UnixMilli(),
	}
}

// buildOpenLeverageView shows an open position at quote, now; without a
// quote (price unavailable) only what's known without one.
func buildOpenLeverageView(position model.CasinoLeveragePosition, quote *coinbase.Price, now time.Time) leveragePositionView {
	view := baseLeverageView(position)
	rules, err := repository.LeverageRules(position)
	if (err != nil) {
		return view
	}

	liquidation := rules.LiquidationPrice(now)
	view.Liquidation = formatUSD(liquidation.FloatString(usdDecimals(liquidation)))
	view.LiquidationUSD = ratFloat(liquidation)
	view.OpenFee = groupThousands(uint64(position.OpenFee))
	view.CloseFee = groupThousands(uint64(casino.TradeFee(position.Notional)))
	view.Funding = groupThousands(uint64(rules.Funding(now)))

	if (quote != nil) {
		view.Current = formatUSD(quote.Text)
		payout := rules.Payout(quote.USD, now)
		view.Payout = groupThousands(uint64(payout))
		pnl := payout - position.Margin - position.OpenFee
		view.PnL = formatSignedMoney(pnl)
		view.PnLPercent = signedPercent(pnl, position.Margin)
		view.IsProfit = pnl > 0
	}

	return view
}

// usdDecimals: two decimals for prices of $100 and more, four below.
func usdDecimals(price *big.Rat) int {
	if (price.Cmp(big.NewRat(100, 1)) >= 0) {
		return 2
	}

	return 4
}

func buildClosedLeverageView(position model.CasinoLeveragePosition) leveragePositionView {
	view := baseLeverageView(position)
	view.Exit = formatUSD(position.ExitPrice)
	view.Payout = groupThousands(uint64(position.Payout))
	view.PnL = formatSignedMoney(position.Net())
	view.PnLPercent = signedPercent(position.Net(), position.Margin)
	view.IsProfit = position.Net() > 0
	view.Status = "закрыта"
	if (position.Status == model.LeverageStatusLiquidated) {
		view.Status = "ликвидирована"
	}
	if (position.Closed != nil) {
		view.Closed = position.Closed.In(moscow).Format("02.01 15:04")
	}

	return view
}

type leverageListResponse struct {
	Error string `json:"error,omitempty"`
	Open []leveragePositionView `json:"open"`
	History []leveragePositionView `json:"history"`
}

func buildLeverageList(userId uint, now time.Time) (leverageListResponse, error) {
	list := leverageListResponse{Open: []leveragePositionView{}, History: []leveragePositionView{}}

	open, err := repository.FindOpenLeveragePositions(userId)
	if (err != nil) {
		return list, err
	}
	quotes := map[string]*coinbase.Price{}
	for _, position := range open {
		quote, known := quotes[position.Symbol]
		if (!known) {
			if fetched, err := spotPrice(position.Symbol); (err == nil) {
				quote = &fetched
			}
			quotes[position.Symbol] = quote
		}
		list.Open = append(list.Open, buildOpenLeverageView(position, quote, now))
	}

	closed, err := repository.FindClosedLeveragePositions(userId, leverageHistorySize)
	if (err != nil) {
		return list, err
	}
	for _, position := range closed {
		list.History = append(list.History, buildClosedLeverageView(position))
	}

	return list, nil
}

// LeverageList: the viewer's open positions at the current price and the
// latest closed ones, as JSON — the page refreshes it while open.
func LeverageList(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	list, err := buildLeverageList(user.Id, time.Now())
	if (err != nil) {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(leverageListResponse{Error: "Не удалось загрузить позиции"})
		return
	}

	json.NewEncoder(w).Encode(list)
}

type leverageOpenRequest struct {
	RequestId string `json:"requestId"`
	Symbol string `json:"symbol"`
	Side string `json:"side"`
	Leverage int `json:"leverage"`
	Margin int64 `json:"margin"`
}

type leverageCloseRequest struct {
	PositionId uint `json:"positionId"`
}

type leverageTradeResponse struct {
	Error string `json:"error,omitempty"`
	Position *leveragePositionView `json:"position,omitempty"`
	Balance string `json:"balance,omitempty"`
	BalanceRaw int64 `json:"balanceRaw"`
	Replayed bool `json:"replayed,omitempty"`
}

func decodeCasinoJson(w http.ResponseWriter, r *http.Request, into interface{}) bool {
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); (err != nil || mediaType != "application/json") {
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, rouletteRequestLimit))
	decoder.DisallowUnknownFields()

	return decoder.Decode(into) == nil
}

// LeverageOpen opens a position at a price fetched right now.
func LeverageOpen(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, response leverageTradeResponse) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(response)
	}

	request := leverageOpenRequest{}
	if (!decodeCasinoJson(w, r, &request) || !casino.IsCryptoSymbol(request.Symbol)) {
		reply(http.StatusBadRequest, leverageTradeResponse{Error: "некорректный запрос"})
		return
	}
	if err := casino.ValidLeveragePosition(request.Side, request.Leverage, request.Margin); (err != nil) {
		reply(http.StatusBadRequest, leverageTradeResponse{Error: "Некорректная позиция: залог — целое число от 1, плечо 2×, 5×, 10×, 20× или 50×"})
		return
	}

	quote, err := freshPrice(request.Symbol)
	if (err != nil) {
		reply(http.StatusServiceUnavailable, leverageTradeResponse{Error: "Курс сейчас недоступен — попробуйте чуть позже"})
		return
	}

	result, err := repository.OpenLeveragePosition(user.Id, request.RequestId, request.Symbol, request.Side, request.Leverage, request.Margin, quote.USD, quote.Text)
	if (errors.Is(err, repository.ErrInsufficientFunds)) {
		reply(http.StatusConflict, leverageTradeResponse{Error: "Не хватает денег на залог и комиссию"})
		return
	}
	if (err != nil) {
		reply(http.StatusInternalServerError, leverageTradeResponse{Error: "Не удалось открыть позицию"})
		return
	}

	view := buildOpenLeverageView(result.Position, &quote, time.Now())
	reply(http.StatusOK, leverageTradeResponse{Position: &view, Balance: groupThousands(uint64(result.Balance)), BalanceRaw: result.Balance, Replayed: result.Replayed})
}

// LeverageClose closes the viewer's own position at a price fetched right
// now. Closing twice (or after a liquidation) is refused.
func LeverageClose(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, response leverageTradeResponse) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(response)
	}

	request := leverageCloseRequest{}
	if (!decodeCasinoJson(w, r, &request) || request.PositionId == 0) {
		reply(http.StatusBadRequest, leverageTradeResponse{Error: "некорректный запрос"})
		return
	}

	open, err := repository.FindOpenLeveragePositions(user.Id)
	if (err != nil) {
		reply(http.StatusInternalServerError, leverageTradeResponse{Error: "Не удалось закрыть позицию"})
		return
	}
	symbol := ""
	for _, position := range open {
		if (position.Id == request.PositionId) {
			symbol = position.Symbol
		}
	}
	if (symbol == "") {
		reply(http.StatusConflict, leverageTradeResponse{Error: "Позиция уже закрыта"})
		return
	}

	quote, err := freshPrice(symbol)
	if (err != nil) {
		reply(http.StatusServiceUnavailable, leverageTradeResponse{Error: "Курс сейчас недоступен — попробуйте чуть позже"})
		return
	}

	result, err := repository.CloseLeveragePosition(user.Id, request.PositionId, quote.USD, quote.Text, time.Now())
	if (errors.Is(err, repository.ErrPositionNotOpen)) {
		reply(http.StatusConflict, leverageTradeResponse{Error: "Позиция уже закрыта"})
		return
	}
	if (err != nil) {
		reply(http.StatusInternalServerError, leverageTradeResponse{Error: "Не удалось закрыть позицию"})
		return
	}

	view := buildClosedLeverageView(result.Position)
	reply(http.StatusOK, leverageTradeResponse{Position: &view, Balance: groupThousands(uint64(result.Balance)), BalanceRaw: result.Balance})
}
