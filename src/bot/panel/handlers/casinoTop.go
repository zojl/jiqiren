package handlers

import (
	"net/http"
	"time"

	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/templates"
)

const casinoTopSize = 5
const casinoTopWinsWindow = 24 * time.Hour

// unnamedPlayer stands in for a player whose name isn't known (no visible
// profile) — shouldn't happen for anyone who can open the casino.
const unnamedPlayer = "игрок без профиля"

var casinoGameLabels = map[string]string{
	repository.CasinoGameRoulette: "рулетка",
	repository.CasinoGameSlots: "слоты",
	repository.CasinoGameLottery: "лотерея",
}

type casinoTopBalanceRow struct {
	Place int
	Name string
	Balance string
	IsMe bool
}

type casinoTopWinRow struct {
	Place int
	Name string
	Game string
	Net string
	// Stake → payout, e.g. "1 000 → 2 000".
	Detail string
	Time string
	IsMe bool
}

type casinoTopData struct {
	Tabs casinoTabsData
	WelcomeBonus string
	Balances []casinoTopBalanceRow
	Wins []casinoTopWinRow
}

func playerName(username string) string {
	if (username == "") {
		return unnamedPlayer
	}

	return username
}

func buildCasinoTopBalanceRows(balances []repository.CasinoTopBalance, viewerId uint) []casinoTopBalanceRow {
	rows := make([]casinoTopBalanceRow, 0, len(balances))
	for i, balance := range balances {
		rows = append(rows, casinoTopBalanceRow{
			Place: i + 1,
			Name: playerName(balance.Username),
			Balance: groupThousands(uint64(balance.Balance)),
			IsMe: balance.UserId == viewerId,
		})
	}

	return rows
}

func buildCasinoTopWinRows(wins []repository.CasinoTopWin, viewerId uint, now time.Time) []casinoTopWinRow {
	rows := make([]casinoTopWinRow, 0, len(wins))
	for i, win := range wins {
		rows = append(rows, casinoTopWinRow{
			Place: i + 1,
			Name: playerName(win.Username),
			Game: casinoGameLabels[win.Game],
			Net: formatSignedMoney(win.Net),
			Detail: groupThousands(uint64(win.Stake)) + " → " + groupThousands(uint64(win.Payout)),
			Time: formatMskMoment(win.Created, now),
			IsMe: win.UserId == viewerId,
		})
	}

	return rows
}

// CasinoTop — the leaderboards: the biggest balances and the biggest
// single wins of the last 24 hours.
func CasinoTop(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	welcome := welcomeBonusNote(user)
	now := time.Now()

	balances, balancesErr := repository.FindTopCasinoBalances(casinoTopSize)
	wins, winsErr := repository.FindTopCasinoWins(now.Add(-casinoTopWinsWindow), casinoTopSize)
	if (balancesErr != nil || winsErr != nil) {
		http.Error(w, "Не удалось загрузить топ", http.StatusInternalServerError)
		return
	}

	templates.Render(w, r, "casino_top", casinoTopData{
		Tabs: casinoTabsData{Active: "top"},
		WelcomeBonus: welcome,
		Balances: buildCasinoTopBalanceRows(balances, user.Id),
		Wins: buildCasinoTopWinRows(wins, user.Id, now),
	})
}
