package handlers

import (
	"net/http"
	"strconv"
	"time"

	"jiqiren/bot/casino"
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
	repository.CasinoGameBingo: "бинго",
	repository.CasinoGameOptions: "опционы",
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

type casinoTopHolderRow struct {
	Place int
	Name string
	Coins string
	IsMe bool
}

type casinoTopHolders struct {
	Symbol string
	Rows []casinoTopHolderRow
}

type casinoTopLeverageRow struct {
	Place int
	Name string
	Net string
	Position string
	Time string
	IsMe bool
}

type casinoTopData struct {
	Tabs casinoTabsData
	WelcomeBonus string
	Balances []casinoTopBalanceRow
	Wins []casinoTopWinRow
	Holders []casinoTopHolders
	Leverage []casinoTopLeverageRow
}

func buildCasinoTopLeverageRows(positions []repository.CasinoTopLeverage, viewerId uint, now time.Time) []casinoTopLeverageRow {
	rows := make([]casinoTopLeverageRow, 0, len(positions))
	for i, position := range positions {
		rows = append(rows, casinoTopLeverageRow{
			Place: i + 1,
			Name: playerLabel(position.CasinoTopPlayer),
			Net: formatSignedMoney(position.Net),
			Position: leverageSideLabel(position.Side) + " " + position.Symbol + " ×" + strconv.Itoa(position.Leverage),
			Time: formatMskMoment(position.Closed, now),
			IsMe: position.UserId == viewerId,
		})
	}

	return rows
}

func buildCasinoTopHolderRows(holdings []repository.CasinoTopHolding, viewerId uint) []casinoTopHolderRow {
	rows := make([]casinoTopHolderRow, 0, len(holdings))
	for i, holding := range holdings {
		rows = append(rows, casinoTopHolderRow{
			Place: i + 1,
			Name: playerLabel(holding.CasinoTopPlayer),
			Coins: casino.FormatCoins(holding.Units),
			IsMe: holding.UserId == viewerId,
		})
	}

	return rows
}

// playerLabel: "🈵Testoviy Igrok (39💎2)" — fraction icon, name and level
// the way profile headlines show them.
func playerLabel(player repository.CasinoTopPlayer) string {
	if (player.Username == "") {
		return unnamedPlayer
	}

	label := player.FractionIcon + player.Username + " (" + strconv.FormatUint(uint64(player.Level), 10)
	if (player.Prestige > 0) {
		label += "💎" + strconv.FormatUint(uint64(player.Prestige), 10)
	}

	return label + ")"
}

func buildCasinoTopBalanceRows(balances []repository.CasinoTopBalance, viewerId uint) []casinoTopBalanceRow {
	rows := make([]casinoTopBalanceRow, 0, len(balances))
	for i, balance := range balances {
		rows = append(rows, casinoTopBalanceRow{
			Place: i + 1,
			Name: playerLabel(balance.CasinoTopPlayer),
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
			Name: playerLabel(win.CasinoTopPlayer),
			Game: casinoGameLabels[win.Game],
			Net: formatSignedMoney(win.Net),
			Detail: groupThousands(uint64(win.Stake)) + " → " + groupThousands(uint64(win.Payout)),
			Time: formatMskMoment(win.Created, now),
			IsMe: win.UserId == viewerId,
		})
	}

	return rows
}

// CasinoTop — the leaderboards: the biggest balances in the viewer's
// fraction, and across all fractions the biggest single wins of the last
// 24 hours and the biggest holders of each coin.
func CasinoTop(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	welcome := welcomeBonusNote(user)
	now := time.Now()

	balances, balancesErr := repository.FindTopCasinoBalances(user.Id, casinoTopSize)
	wins, winsErr := repository.FindTopCasinoWins(now.Add(-casinoTopWinsWindow), casinoTopSize)
	if (balancesErr != nil || winsErr != nil) {
		http.Error(w, "Не удалось загрузить топ", http.StatusInternalServerError)
		return
	}

	data := casinoTopData{
		Tabs: casinoTabsData{Active: "top"},
		WelcomeBonus: welcome,
		Balances: buildCasinoTopBalanceRows(balances, user.Id),
		Wins: buildCasinoTopWinRows(wins, user.Id, now),
	}

	for _, coin := range casino.CryptoCoins() {
		holders, err := repository.FindTopCryptoHolders(coin.Symbol, casinoTopSize)
		if (err != nil) {
			http.Error(w, "Не удалось загрузить топ", http.StatusInternalServerError)
			return
		}
		data.Holders = append(data.Holders, casinoTopHolders{Symbol: coin.Symbol, Rows: buildCasinoTopHolderRows(holders, user.Id)})
	}

	leverage, err := repository.FindTopLeverageWins(now.Add(-casinoTopWinsWindow), casinoTopSize)
	if (err != nil) {
		http.Error(w, "Не удалось загрузить топ", http.StatusInternalServerError)
		return
	}
	data.Leverage = buildCasinoTopLeverageRows(leverage, user.Id, now)

	templates.Render(w, r, "casino_top", data)
}
