package handlers

import (
	"encoding/json"
	"errors"
	"html/template"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/templates"
)

const bingoHistorySize = 20

type bingoGameView struct {
	Id uint `json:"id"`
	Date string `json:"date"`
	Count int `json:"count"`
	Balls []int `json:"balls"`
	// Cards: each card's 25 numbers row by row, 0 in the free centre;
	// Lines: each card's complete lines (see casino.BingoCompleteLines).
	Cards []casino.BingoCard `json:"cards"`
	Lines [][]int `json:"lines"`
	// LineCounts: lines per card for the history, "2 · 0".
	LineCounts string `json:"lineCounts"`
	// StoredBalls / StoredLines: as stored, for the verifier to compare.
	StoredBalls string `json:"storedBalls"`
	StoredLines string `json:"storedLines"`
	Price string `json:"price"`
	Stake string `json:"stake"`
	Payout string `json:"payout"`
	PayoutRaw int64 `json:"payoutRaw"`
	Net string `json:"net"`
	IsWin bool `json:"isWin"`
	ServerSeed string `json:"serverSeed"`
	ServerSeedHash string `json:"serverSeedHash"`
	ClientSeed string `json:"clientSeed"`
}

// buildBingoGameView redraws the cards from the revealed seeds — they
// aren't stored — while money comes from the stored game.
func buildBingoGameView(game model.CasinoBingoGame) bingoGameView {
	round := casino.PlayBingo(game.ServerSeed, game.ClientSeed, game.Cards)
	view := bingoGameView{
		Id: game.Id,
		Date: game.Created.In(moscow).Format("02.01.2006 15:04:05"),
		Count: game.Cards,
		Balls: round.Balls,
		Cards: round.Cards,
		Lines: round.Lines,
		LineCounts: strings.ReplaceAll(game.Lines, ",", " · "),
		StoredBalls: game.Balls,
		StoredLines: game.Lines,
		Price: groupThousands(uint64(game.Price)),
		Stake: groupThousands(uint64(game.Stake)),
		Payout: groupThousands(uint64(game.Payout)),
		PayoutRaw: game.Payout,
		Net: formatSignedMoney(game.Payout - game.Stake),
		IsWin: game.Payout > game.Stake,
		ServerSeed: game.ServerSeed,
		ServerSeedHash: game.ServerSeedHash,
		ClientSeed: game.ClientSeed,
	}

	return view
}

type bingoPayoutView struct {
	Lines string
	Multiplier int64
	Chance string
}

type bingoPageData struct {
	Tabs casinoTabsData
	WelcomeBonus string
	Balance string
	BalanceRaw int64
	SeedHash string
	Draws int
	Payouts []bingoPayoutView
	// PayoutsJson: [lines, multiplier] rows, for the page's own result.
	PayoutsJson string
	Games []bingoGameView
	// LatestJson: the latest game, shown on the cards until the next one.
	LatestJson template.JS
	Counts []int
}

func bingoPayoutViews() []bingoPayoutView {
	payouts := casino.BingoPayouts()
	views := make([]bingoPayoutView, 0, len(payouts))
	for i, payout := range payouts {
		lines := strconv.Itoa(payout.Lines)
		if (i == len(payouts)-1) {
			lines += "+"
		}
		views = append(views, bingoPayoutView{
			Lines: lines,
			Multiplier: payout.Multiplier,
			Chance: "1 из " + groupThousands(uint64(payout.ChanceOneIn)),
		})
	}

	return views
}

func BingoPage(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	welcome := welcomeBonusNote(user)

	balance, balanceErr := repository.CasinoBalance(user.Id)
	seedHash, seedErr := repository.PendingBingoSeedHash(user.Id)
	games, gamesErr := repository.FindBingoGames(user.Id, bingoHistorySize)
	if (balanceErr != nil || seedErr != nil || gamesErr != nil) {
		http.Error(w, "Не удалось загрузить бинго", http.StatusInternalServerError)
		return
	}

	data := bingoPageData{
		Tabs: casinoTabsData{Active: "bingo"},
		WelcomeBonus: welcome,
		Balance: groupThousands(uint64(balance)),
		BalanceRaw: balance,
		SeedHash: seedHash,
		Draws: casino.BingoDraws,
		Payouts: bingoPayoutViews(),
		LatestJson: "null",
	}
	for count := 1; count <= casino.BingoMaxCards; count++ {
		data.Counts = append(data.Counts, count)
	}

	rows := [][2]int64{}
	for _, payout := range casino.BingoPayouts() {
		rows = append(rows, [2]int64{int64(payout.Lines), payout.Multiplier})
	}
	payoutsJson, _ := json.Marshal(rows)
	data.PayoutsJson = string(payoutsJson)

	for _, game := range games {
		data.Games = append(data.Games, buildBingoGameView(game))
	}
	if (len(data.Games) > 0) {
		latest, _ := json.Marshal(data.Games[0])
		data.LatestJson = template.JS(latest)
	}

	templates.Render(w, r, "casino_bingo", data)
}

type bingoPlayRequest struct {
	SeedHash string `json:"seedHash"`
	ClientSeed string `json:"clientSeed"`
	Price int64 `json:"price"`
	Count int `json:"count"`
}

type bingoPlayResponse struct {
	Error string `json:"error,omitempty"`
	Game *bingoGameView `json:"game,omitempty"`
	Balance string `json:"balance,omitempty"`
	BalanceRaw int64 `json:"balanceRaw"`
	NextSeedHash string `json:"nextSeedHash,omitempty"`
	Replayed bool `json:"replayed,omitempty"`
}

// BingoPlay plays 1–6 cards — JSON only, like RouletteSpin. The game is
// settled right away; the balls rolling out is only how the page shows it.
func BingoPlay(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, response bingoPlayResponse) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(response)
	}

	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); (err != nil || mediaType != "application/json") {
		reply(http.StatusUnsupportedMediaType, bingoPlayResponse{Error: "ожидается JSON"})
		return
	}

	request := bingoPlayRequest{}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, rouletteRequestLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); (err != nil) {
		reply(http.StatusBadRequest, bingoPlayResponse{Error: "некорректный запрос"})
		return
	}

	if err := casino.ValidBingoPrice(request.Price); (err != nil) {
		reply(http.StatusBadRequest, bingoPlayResponse{Error: err.Error()})
		return
	}

	if err := casino.ValidBingoCount(request.Count); (err != nil) {
		reply(http.StatusBadRequest, bingoPlayResponse{Error: err.Error()})
		return
	}

	if (!casino.ValidClientSeed(request.ClientSeed)) {
		reply(http.StatusBadRequest, bingoPlayResponse{Error: "client seed: 1–64 символа, без пробелов по краям"})
		return
	}

	result, err := repository.PlayBingo(user.Id, request.SeedHash, request.ClientSeed, request.Price, request.Count)
	switch {
	case (err == nil):
	case errors.Is(err, repository.ErrInsufficientFunds):
		reply(http.StatusConflict, bingoPlayResponse{Error: "Не хватает денег на балансе"})
		return
	case errors.Is(err, repository.ErrSeedChanged):
		hash, _ := repository.PendingBingoSeedHash(user.Id)
		reply(http.StatusConflict, bingoPlayResponse{Error: "Сид обновился — сыграйте ещё раз", NextSeedHash: hash})
		return
	default:
		reply(http.StatusInternalServerError, bingoPlayResponse{Error: "Не удалось сыграть"})
		return
	}

	view := buildBingoGameView(result.Game)
	reply(http.StatusOK, bingoPlayResponse{
		Game: &view,
		Balance: groupThousands(uint64(result.Balance)),
		BalanceRaw: result.Balance,
		NextSeedHash: result.NextSeedHash,
		Replayed: result.Replayed,
	})
}
