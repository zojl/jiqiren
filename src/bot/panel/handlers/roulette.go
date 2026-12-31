package handlers

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/templates"
)

const rouletteHistorySize = 20
const rouletteRequestLimit = 16 << 10

type rouletteSpinView struct {
	Id uint `json:"id"`
	Date string `json:"date"`
	Number int `json:"number"`
	Color string `json:"color"`
	Bets string `json:"bets"`
	Stake string `json:"stake"`
	Payout string `json:"payout"`
	Net string `json:"net"`
	IsWin bool `json:"isWin"`
	ServerSeed string `json:"serverSeed"`
	ServerSeedHash string `json:"serverSeedHash"`
	ClientSeed string `json:"clientSeed"`
}

type roulettePageData struct {
	Tabs casinoTabsData
	WelcomeBonus string
	Balance string
	BalanceRaw int64
	SeedHash string
	Spins []rouletteSpinView
	Board [][]rouletteCell
}

type rouletteCell struct {
	Number int
	Color string
}

// rouletteBoard lays 1–36 out like a real table: three rows, the top one
// 3, 6, … 36 and the bottom one 1, 4, … 34. Zero sits apart.
func rouletteBoard() [][]rouletteCell {
	rows := make([][]rouletteCell, 3)
	for row := 0; row < 3; row++ {
		for column := 0; column < 12; column++ {
			number := column*3 + 3 - row
			rows[row] = append(rows[row], rouletteCell{Number: number, Color: casino.NumberColor(number)})
		}
	}

	return rows
}

// RoulettePage — the wheel, the betting board and recent spins. The
// fairness details (commitment, client seed, verifier) are on the page
// but folded away: a player who wants to check a spin can, nobody else
// has to look at hashes.
func RoulettePage(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	welcome := welcomeBonusNote(user)

	balance, balanceErr := repository.CasinoBalance(user.Id)
	seedHash, seedErr := repository.PendingRouletteSeedHash(user.Id)
	spins, spinsErr := repository.FindRouletteSpins(user.Id, rouletteHistorySize)
	if (balanceErr != nil || seedErr != nil || spinsErr != nil) {
		http.Error(w, "Не удалось загрузить рулетку", http.StatusInternalServerError)
		return
	}

	views := make([]rouletteSpinView, 0, len(spins))
	for _, spin := range spins {
		views = append(views, buildRouletteSpinView(spin))
	}

	templates.Render(w, r, "casino_roulette", roulettePageData{
		Tabs: casinoTabsData{Active: "roulette"},
		WelcomeBonus: welcome,
		Balance: groupThousands(uint64(balance)),
		BalanceRaw: balance,
		SeedHash: seedHash,
		Spins: views,
		Board: rouletteBoard(),
	})
}

type rouletteSpinRequest struct {
	SeedHash string `json:"seedHash"`
	ClientSeed string `json:"clientSeed"`
	Bets []casino.RouletteBet `json:"bets"`
}

type rouletteSpinResponse struct {
	Error string `json:"error,omitempty"`
	Spin *rouletteSpinView `json:"spin,omitempty"`
	Balance string `json:"balance,omitempty"`
	BalanceRaw int64 `json:"balanceRaw"`
	NextSeedHash string `json:"nextSeedHash,omitempty"`
	Replayed bool `json:"replayed,omitempty"`
}

// RouletteSpin plays a spin. JSON only: on top of the SameSite session
// cookie, a cross-site page can't send an application/json POST without a
// CORS preflight this server never answers.
func RouletteSpin(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, response rouletteSpinResponse) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(response)
	}

	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); (err != nil || mediaType != "application/json") {
		reply(http.StatusUnsupportedMediaType, rouletteSpinResponse{Error: "ожидается JSON"})
		return
	}

	request := rouletteSpinRequest{}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, rouletteRequestLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); (err != nil) {
		reply(http.StatusBadRequest, rouletteSpinResponse{Error: "некорректный запрос"})
		return
	}

	bets, stake, betsErr := casino.NormalizeBets(request.Bets)
	if (betsErr != nil) {
		reply(http.StatusBadRequest, rouletteSpinResponse{Error: betsErr.Error()})
		return
	}

	if (!casino.ValidClientSeed(request.ClientSeed)) {
		reply(http.StatusBadRequest, rouletteSpinResponse{Error: "client seed: от 1 до 64 символов, без пробелов по краям и управляющих символов"})
		return
	}

	result, err := repository.SpinRoulette(user.Id, request.SeedHash, request.ClientSeed, bets, stake)
	switch {
	case (err == nil):
	case errors.Is(err, repository.ErrInsufficientFunds):
		reply(http.StatusConflict, rouletteSpinResponse{Error: "Недостаточно средств на балансе"})
		return
	case errors.Is(err, repository.ErrRouletteSeedChanged):
		// Hand over the current commitment so the page can show it
		// before the player bets again.
		hash, _ := repository.PendingRouletteSeedHash(user.Id)
		reply(http.StatusConflict, rouletteSpinResponse{Error: "Сид сменился — вероятно, вы крутили в другой вкладке. Проверьте баланс и крутите снова.", NextSeedHash: hash})
		return
	default:
		reply(http.StatusInternalServerError, rouletteSpinResponse{Error: "Не удалось сыграть спин"})
		return
	}

	view := buildRouletteSpinView(result.Spin)
	reply(http.StatusOK, rouletteSpinResponse{
		Spin: &view,
		Balance: groupThousands(uint64(result.Balance)),
		BalanceRaw: result.Balance,
		NextSeedHash: result.NextSeedHash,
		Replayed: result.Replayed,
	})
}

func buildRouletteSpinView(spin model.CasinoRouletteSpin) rouletteSpinView {
	bets := []casino.RouletteBet{}
	json.Unmarshal([]byte(spin.Bets), &bets)

	return rouletteSpinView{
		Id: spin.Id,
		Date: spin.Created.In(moscow).Format("02.01.2006 15:04:05"),
		Number: spin.Number,
		Color: casino.NumberColor(spin.Number),
		Bets: rouletteBetsLabel(bets),
		Stake: groupThousands(uint64(spin.Stake)),
		Payout: groupThousands(uint64(spin.Payout)),
		Net: formatSignedMoney(spin.Payout - spin.Stake),
		IsWin: spin.Payout > spin.Stake,
		ServerSeed: spin.ServerSeed,
		ServerSeedHash: spin.ServerSeedHash,
		ClientSeed: spin.ClientSeed,
	}
}

// rouletteBetsLabel: "17 × 25, 🔴 × 3, ⚫ × 5".
func rouletteBetsLabel(bets []casino.RouletteBet) string {
	parts := make([]string, 0, len(bets))
	for _, bet := range bets {
		target := strconv.Itoa(bet.Number)
		switch bet.Kind {
		case casino.BetRed:
			target = "🔴"
		case casino.BetBlack:
			target = "⚫"
		}
		parts = append(parts, target+" × "+groupThousands(uint64(bet.Amount)))
	}

	return strings.Join(parts, ", ")
}
