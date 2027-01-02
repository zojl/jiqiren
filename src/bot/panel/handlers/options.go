package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/options"
)

const optionHistorySize = 10

// currentOptionRound, optionHistory: swappable in tests.
var currentOptionRound = options.Current
var optionHistory = options.History

type optionTickView struct {
	At int64 `json:"t"`
	Price float64 `json:"price"`
}

type optionRoundView struct {
	Symbol string `json:"symbol"`
	// Times in milliseconds: the round's start, when the next round
	// replaces it (bets close), and its finish.
	Start int64 `json:"start"`
	Closes int64 `json:"closes"`
	Finish int64 `json:"finish"`
	FinishLabel string `json:"finishLabel"`
	Price string `json:"price"`
	Upper string `json:"upper"`
	Lower string `json:"lower"`
}

func buildOptionRoundView(round repository.OptionRound) optionRoundView {
	decimals := casino.OptionPriceDecimals(round.Fork.Start)
	finish := round.Start.Add(casino.OptionDuration)

	return optionRoundView{
		Symbol: round.Symbol,
		Start: round.Start.UnixMilli(),
		Closes: round.Start.Add(casino.OptionRoundEvery).UnixMilli(),
		Finish: finish.UnixMilli(),
		FinishLabel: finish.In(moscow).Format("15:04:05"),
		Price: formatUSD(round.PriceText),
		Upper: formatUSD(round.Fork.Upper.FloatString(decimals)),
		Lower: formatUSD(round.Fork.Lower.FloatString(decimals)),
	}
}

type optionBetView struct {
	Id uint `json:"id"`
	Symbol string `json:"symbol"`
	IsUp bool `json:"isUp"`
	// Bet: "▲ BTC выше $47 286.76"; Fork: both ends, for the history.
	Bet string `json:"bet"`
	Threshold float64 `json:"threshold"`
	// Upper/LowerUSD: the fork's ends, to shade it on the live chart.
	UpperUSD float64 `json:"upperUsd"`
	LowerUSD float64 `json:"lowerUsd"`
	Start int64 `json:"start"`
	Stake string `json:"stake"`
	StartPrice string `json:"startPrice"`
	Finish int64 `json:"finish"`
	FinishLabel string `json:"finishLabel"`
	Status string `json:"status"`
	FinishPrice string `json:"finishPrice,omitempty"`
	Payout string `json:"payout,omitempty"`
	Net string `json:"net,omitempty"`
	IsWin bool `json:"isWin"`
}

var optionStatusLabels = map[string]string{
	model.OptionStatusOpen: "идёт",
	model.OptionStatusWon: "выигрыш",
	model.OptionStatusLost: "проигрыш",
	model.OptionStatusRefunded: "возврат",
}

func buildOptionBetView(bet model.CasinoOptionBet) optionBetView {
	view := optionBetView{
		Id: bet.Id,
		Symbol: bet.Symbol,
		IsUp: bet.Side == casino.OptionUp,
		Stake: groupThousands(uint64(bet.Stake)),
		StartPrice: formatUSD(bet.StartPrice),
		Start: bet.StartAt.UnixMilli(),
		Finish: bet.FinishAt.UnixMilli(),
		FinishLabel: bet.FinishAt.In(moscow).Format("15:04:05"),
		Status: optionStatusLabels[bet.Status],
	}
	if upper, err := casino.ParseUSDPrice(bet.Upper); (err == nil) {
		view.UpperUSD = ratFloat(upper)
	}
	if lower, err := casino.ParseUSDPrice(bet.Lower); (err == nil) {
		view.LowerUSD = ratFloat(lower)
	}

	threshold := bet.Lower
	view.Bet = "▼ " + bet.Symbol + " ниже " + formatUSD(bet.Lower)
	if (view.IsUp) {
		threshold = bet.Upper
		view.Bet = "▲ " + bet.Symbol + " выше " + formatUSD(bet.Upper)
	}
	if price, err := casino.ParseUSDPrice(threshold); (err == nil) {
		view.Threshold = ratFloat(price)
	}

	if (bet.Status != model.OptionStatusOpen) {
		if (bet.FinishPrice != "") {
			view.FinishPrice = formatUSD(bet.FinishPrice)
		}
		view.Payout = groupThousands(uint64(bet.Payout))
		view.Net = formatSignedMoney(bet.Payout - bet.Stake)
		view.IsWin = bet.Status == model.OptionStatusWon
	}

	return view
}

type optionStateResponse struct {
	Error string `json:"error,omitempty"`
	Now int64 `json:"now"`
	Round *optionRoundView `json:"round"`
	// Ticks: the coin's price at the last ticks, for the live chart.
	Ticks []optionTickView `json:"ticks"`
	Open []optionBetView `json:"open"`
	Settled []optionBetView `json:"settled"`
	Balance string `json:"balance"`
	BalanceRaw int64 `json:"balanceRaw"`
}

func buildOptionState(userId uint, symbol string, now time.Time) (optionStateResponse, error) {
	state := optionStateResponse{Now: now.UnixMilli(), Ticks: []optionTickView{}, Open: []optionBetView{}, Settled: []optionBetView{}}
	for _, tick := range optionHistory(symbol) {
		state.Ticks = append(state.Ticks, optionTickView{At: tick.At.UnixMilli(), Price: tick.Price})
	}
	if round, ok := currentOptionRound(symbol, now); (ok) {
		view := buildOptionRoundView(round)
		state.Round = &view
	}

	open, err := repository.FindOpenOptionBets(userId)
	if (err != nil) {
		return state, err
	}
	for _, bet := range open {
		state.Open = append(state.Open, buildOptionBetView(bet))
	}
	settled, err := repository.FindSettledOptionBets(userId, optionHistorySize)
	if (err != nil) {
		return state, err
	}
	for _, bet := range settled {
		state.Settled = append(state.Settled, buildOptionBetView(bet))
	}

	balance, err := repository.CasinoBalance(userId)
	if (err != nil) {
		return state, err
	}
	state.Balance = groupThousands(uint64(balance))
	state.BalanceRaw = balance

	return state, nil
}

// OptionState: symbol's current round and the viewer's bets, as JSON —
// the page asks every tick. Asking marks the coin as watched, so the
// ticks keep opening rounds for it.
func OptionState(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	symbol := r.URL.Query().Get("symbol")
	if (!casino.IsCryptoSymbol(symbol)) {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(optionStateResponse{Error: "некорректный запрос"})
		return
	}

	now := time.Now()
	options.Watch(symbol, now)
	state, err := buildOptionState(user.Id, symbol, now)
	if (err != nil) {
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(optionStateResponse{Error: "Не удалось загрузить опционы"})
		return
	}

	json.NewEncoder(w).Encode(state)
}

type optionBetRequest struct {
	RequestId string `json:"requestId"`
	Symbol string `json:"symbol"`
	Side string `json:"side"`
	Stake int64 `json:"stake"`
	// Round: the start (ms) of the round the player saw and bet on.
	Round int64 `json:"round"`
}

type optionBetResponse struct {
	Error string `json:"error,omitempty"`
	Bet *optionBetView `json:"bet,omitempty"`
	Round *optionRoundView `json:"round,omitempty"`
	Balance string `json:"balance,omitempty"`
	BalanceRaw int64 `json:"balanceRaw"`
	Replayed bool `json:"replayed,omitempty"`
}

// OptionBet places a bet on the round the player saw — only while it's
// still the current one: once the next round has started, its fork is
// the one on offer.
func OptionBet(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, response optionBetResponse) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(response)
	}

	request := optionBetRequest{}
	if (!decodeCasinoJson(w, r, &request) || !casino.IsCryptoSymbol(request.Symbol) || !casino.ValidOptionSide(request.Side)) {
		reply(http.StatusBadRequest, optionBetResponse{Error: "некорректный запрос"})
		return
	}
	if err := casino.ValidOptionStake(request.Stake); (err != nil) {
		reply(http.StatusBadRequest, optionBetResponse{Error: err.Error()})
		return
	}

	round, ok := currentOptionRound(request.Symbol, time.Now())
	if (!ok || round.Start.UnixMilli() != request.Round) {
		response := optionBetResponse{Error: "Вилка обновилась — посмотрите на новую и ставьте ещё раз"}
		if (ok) {
			view := buildOptionRoundView(round)
			response.Round = &view
		}
		reply(http.StatusConflict, response)
		return
	}

	result, err := repository.PlaceOptionBet(user.Id, round, request.Side, request.Stake, request.RequestId)
	switch {
	case (err == nil):
	case errors.Is(err, repository.ErrInsufficientFunds):
		reply(http.StatusConflict, optionBetResponse{Error: "Не хватает денег на балансе"})
		return
	default:
		reply(http.StatusInternalServerError, optionBetResponse{Error: "Не удалось сделать ставку"})
		return
	}

	view := buildOptionBetView(result.Bet)
	reply(http.StatusOK, optionBetResponse{
		Bet: &view,
		Balance: groupThousands(uint64(result.Balance)),
		BalanceRaw: result.Balance,
		Replayed: result.Replayed,
	})
}
