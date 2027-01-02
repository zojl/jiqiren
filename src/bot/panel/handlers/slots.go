package handlers

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/templates"
)

const slotsHistorySize = 20

// fallbackJackpotIcon is drawn for the jackpot when the player's fraction
// can't be found — shouldn't happen: the casino needs a profile, and the
// last visible one can't be hidden.
const fallbackJackpotIcon = "🎰"

var slotsSymbolEmoji = map[byte]string{
	casino.SymbolDiamond: "💎",
	casino.SymbolLaptop: "💻",
	casino.SymbolCool: "🆒",
	casino.SymbolBox: "📦",
	casino.SymbolBulb: "💡",
	casino.SymbolBed: "🛌",
}

func slotsEmoji(symbol byte, jackpotIcon string) string {
	if (symbol == casino.SymbolJackpot) {
		return jackpotIcon
	}

	return slotsSymbolEmoji[symbol]
}

func slotsEmojiString(symbols string, jackpotIcon string) string {
	out := ""
	for i := 0; i < len(symbols); i++ {
		out += slotsEmoji(symbols[i], jackpotIcon)
	}

	return out
}

// jackpotIconFor is the player's own fraction icon, from their latest
// profile.
func jackpotIconFor(user *model.User) string {
	profile, err := repository.FindLastProfileByVkId(user.VkId)
	if (err != nil) {
		return fallbackJackpotIcon
	}

	fraction, err := repository.FindOneFractionById(profile.FractionId)
	if (err != nil || fraction.Icon == "") {
		return fallbackJackpotIcon
	}

	return fraction.Icon
}

type slotsWinView struct {
	Line int `json:"line"`
	Multiplier int64 `json:"multiplier"`
	Payout string `json:"payout"`
}

type slotsSpinView struct {
	Id uint `json:"id"`
	Date string `json:"date"`
	Stops [3]int `json:"stops"`
	// Window rows, top to bottom, as emoji.
	Window [3]string `json:"window"`
	Wins []slotsWinView `json:"wins"`
	LineBet string `json:"lineBet"`
	Lines int `json:"lines"`
	Stake string `json:"stake"`
	Payout string `json:"payout"`
	Net string `json:"net"`
	IsWin bool `json:"isWin"`
	ServerSeed string `json:"serverSeed"`
	ServerSeedHash string `json:"serverSeedHash"`
	ClientSeed string `json:"clientSeed"`
}

func buildSlotsSpinView(spin model.CasinoSlotsSpin, jackpotIcon string) slotsSpinView {
	stops, _ := repository.ParseSlotsStops(spin.Stops)
	window := casino.SlotsWindow(stops)
	lines := spin.Lines
	if (casino.ValidLineCount(lines) != nil) {
		lines = casino.SlotsLineCount
	}

	view := slotsSpinView{
		Id: spin.Id,
		Date: spin.Created.In(moscow).Format("02.01.2006 15:04:05"),
		Stops: stops,
		Wins: []slotsWinView{},
		LineBet: groupThousands(uint64(spin.LineBet)),
		Lines: lines,
		Stake: groupThousands(uint64(spin.Stake)),
		Payout: groupThousands(uint64(spin.Payout)),
		Net: formatSignedMoney(spin.Payout - spin.Stake),
		IsWin: spin.Payout > spin.Stake,
		ServerSeed: spin.ServerSeed,
		ServerSeedHash: spin.ServerSeedHash,
		ClientSeed: spin.ClientSeed,
	}

	for row := range window {
		view.Window[row] = slotsEmojiString(string(window[row][:]), jackpotIcon)
	}

	for _, win := range casino.SlotsWins(window, lines) {
		view.Wins = append(view.Wins, slotsWinView{Line: win.Line, Multiplier: win.Multiplier, Payout: groupThousands(uint64(win.Multiplier * spin.LineBet))})
	}

	return view
}

type slotsPayView struct {
	Symbols string
	Multiplier int64
}

type slotsPageData struct {
	Tabs casinoTabsData
	WelcomeBonus string
	Balance string
	BalanceRaw int64
	SeedHash string
	JackpotIcon string
	// StripsJson: each reel's strip as emoji, for the page's reels.
	StripsJson string
	LinesJson string
	Strips [3]string
	// StripLetters: the strips as their letters, for the Python verifier.
	StripLetters [3]string
	Paytable []slotsPayView
	Spins []slotsSpinView
	LineCounts []int
	// Lines: how many lines are picked when the page opens.
	Lines int
}

// slotsStartingLines: the lines of the player's latest spin — their last
// choice, wherever they played it — or 1 before their first spin.
func slotsStartingLines(spins []model.CasinoSlotsSpin) int {
	if (len(spins) > 0 && casino.ValidLineCount(spins[0].Lines) == nil) {
		return spins[0].Lines
	}

	return 1
}

func SlotsPage(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	welcome := welcomeBonusNote(user)

	balance, balanceErr := repository.CasinoBalance(user.Id)
	seedHash, seedErr := repository.PendingSlotsSeedHash(user.Id)
	spins, spinsErr := repository.FindSlotsSpins(user.Id, slotsHistorySize)
	if (balanceErr != nil || seedErr != nil || spinsErr != nil) {
		http.Error(w, "Не удалось загрузить слоты", http.StatusInternalServerError)
		return
	}

	jackpotIcon := jackpotIconFor(user)
	data := slotsPageData{
		Tabs: casinoTabsData{Active: "slots"},
		WelcomeBonus: welcome,
		Balance: groupThousands(uint64(balance)),
		BalanceRaw: balance,
		SeedHash: seedHash,
		JackpotIcon: jackpotIcon,
		Lines: slotsStartingLines(spins),
	}
	for lines := 1; lines <= casino.SlotsLineCount; lines++ {
		data.LineCounts = append(data.LineCounts, lines)
	}

	strips := [3][]string{}
	for reel, strip := range casino.SlotsStrips {
		data.Strips[reel] = slotsEmojiString(strip, jackpotIcon)
		data.StripLetters[reel] = strip
		for i := 0; i < len(strip); i++ {
			strips[reel] = append(strips[reel], slotsEmoji(strip[i], jackpotIcon))
		}
	}
	stripsJson, _ := json.Marshal(strips)
	linesJson, _ := json.Marshal(casino.SlotsLines())
	data.StripsJson = string(stripsJson)
	data.LinesJson = string(linesJson)

	for _, pay := range casino.SlotsPaytable() {
		data.Paytable = append(data.Paytable, slotsPayView{Symbols: slotsEmojiString(pay.Symbols, jackpotIcon), Multiplier: pay.Multiplier})
	}

	for _, spin := range spins {
		data.Spins = append(data.Spins, buildSlotsSpinView(spin, jackpotIcon))
	}

	templates.Render(w, r, "casino_slots", data)
}

type slotsSpinRequest struct {
	SeedHash string `json:"seedHash"`
	ClientSeed string `json:"clientSeed"`
	LineBet int64 `json:"lineBet"`
	Lines int `json:"lines"`
}

type slotsSpinResponse struct {
	Error string `json:"error,omitempty"`
	Spin *slotsSpinView `json:"spin,omitempty"`
	Balance string `json:"balance,omitempty"`
	BalanceRaw int64 `json:"balanceRaw"`
	NextSeedHash string `json:"nextSeedHash,omitempty"`
	Replayed bool `json:"replayed,omitempty"`
}

// SlotsSpin plays a spin — JSON only, like RouletteSpin.
func SlotsSpin(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, response slotsSpinResponse) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(response)
	}

	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); (err != nil || mediaType != "application/json") {
		reply(http.StatusUnsupportedMediaType, slotsSpinResponse{Error: "ожидается JSON"})
		return
	}

	request := slotsSpinRequest{}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, rouletteRequestLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); (err != nil) {
		reply(http.StatusBadRequest, slotsSpinResponse{Error: "некорректный запрос"})
		return
	}

	if err := casino.ValidLineBet(request.LineBet); (err != nil) {
		reply(http.StatusBadRequest, slotsSpinResponse{Error: err.Error()})
		return
	}

	if err := casino.ValidLineCount(request.Lines); (err != nil) {
		reply(http.StatusBadRequest, slotsSpinResponse{Error: err.Error()})
		return
	}

	if (!casino.ValidClientSeed(request.ClientSeed)) {
		reply(http.StatusBadRequest, slotsSpinResponse{Error: "client seed: 1–64 символа, без пробелов по краям"})
		return
	}

	result, err := repository.SpinSlots(user.Id, request.SeedHash, request.ClientSeed, request.LineBet, request.Lines)
	switch {
	case (err == nil):
	case errors.Is(err, repository.ErrInsufficientFunds):
		reply(http.StatusConflict, slotsSpinResponse{Error: "Не хватает денег на балансе"})
		return
	case errors.Is(err, repository.ErrSeedChanged):
		hash, _ := repository.PendingSlotsSeedHash(user.Id)
		reply(http.StatusConflict, slotsSpinResponse{Error: "Сид обновился — крутите ещё раз", NextSeedHash: hash})
		return
	default:
		reply(http.StatusInternalServerError, slotsSpinResponse{Error: "Не удалось сыграть спин"})
		return
	}

	view := buildSlotsSpinView(result.Spin, jackpotIconFor(user))
	reply(http.StatusOK, slotsSpinResponse{
		Spin: &view,
		Balance: groupThousands(uint64(result.Balance)),
		BalanceRaw: result.Balance,
		NextSeedHash: result.NextSeedHash,
		Replayed: result.Replayed,
	})
}
