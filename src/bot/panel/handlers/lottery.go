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

const lotteryHistorySize = 20

type lotteryTicketView struct {
	Id uint `json:"id"`
	Date string `json:"date"`
	// Index: the ticket's place in its purchase, which its client seed
	// depends on (casino.TicketClientSeed).
	Index int `json:"index"`
	Number int `json:"number"`
	// Cells: the nine symbols as emoji, row by row; Letters: the same as
	// the stored letters, which the verifier recomputes.
	Cells [9]string `json:"cells"`
	Letters string `json:"letters"`
	// Rows: Cells joined per row, for the history column.
	Rows [3]string `json:"rows"`
	// Win: the winning symbol's emoji ("" for a losing ticket).
	Win string `json:"win"`
	Multiplier int64 `json:"multiplier"`
	Price string `json:"price"`
	Payout string `json:"payout"`
	Net string `json:"net"`
	IsWin bool `json:"isWin"`
	ServerSeed string `json:"serverSeed"`
	ServerSeedHash string `json:"serverSeedHash"`
	ClientSeed string `json:"clientSeed"`
}

func buildLotteryTicketView(ticket model.CasinoLotteryTicket, jackpotIcon string) lotteryTicketView {
	view := lotteryTicketView{
		Id: ticket.Id,
		Date: ticket.Created.In(moscow).Format("02.01.2006 15:04:05"),
		Index: ticket.BatchIndex,
		Number: ticket.Number,
		Letters: ticket.Cells,
		Price: groupThousands(uint64(ticket.Price)),
		Payout: groupThousands(uint64(ticket.Payout)),
		Net: formatSignedMoney(ticket.Payout - ticket.Price),
		IsWin: ticket.Payout > ticket.Price,
		ServerSeed: ticket.ServerSeed,
		ServerSeedHash: ticket.ServerSeedHash,
		ClientSeed: ticket.ClientSeed,
	}

	for i := 0; i < len(ticket.Cells) && i < 9; i++ {
		view.Cells[i] = slotsEmoji(ticket.Cells[i], jackpotIcon)
		view.Rows[i/3] += view.Cells[i]
	}

	if prize, won := casino.TicketPrizeFor(ticket.Number); (won) {
		view.Win = slotsEmoji(prize.Symbol, jackpotIcon)
		view.Multiplier = prize.Multiplier
	}

	return view
}

type lotteryPrizeView struct {
	Symbol string
	Multiplier int64
	Chance string
}

type lotteryPageData struct {
	Tabs casinoTabsData
	WelcomeBonus string
	Balance string
	BalanceRaw int64
	SeedHash string
	JackpotIcon string
	// SymbolsJson maps each cell letter to its emoji, for the verifier.
	SymbolsJson string
	Prizes []lotteryPrizeView
	Tickets []lotteryTicketView
	Counts []int
}

func LotteryPage(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	welcome := welcomeBonusNote(user)

	balance, balanceErr := repository.CasinoBalance(user.Id)
	seedHash, seedErr := repository.PendingLotterySeedHash(user.Id)
	tickets, ticketsErr := repository.FindLotteryTickets(user.Id, lotteryHistorySize)
	if (balanceErr != nil || seedErr != nil || ticketsErr != nil) {
		http.Error(w, "Не удалось загрузить лотерею", http.StatusInternalServerError)
		return
	}

	jackpotIcon := jackpotIconFor(user)
	data := lotteryPageData{
		Tabs: casinoTabsData{Active: "lottery"},
		WelcomeBonus: welcome,
		Balance: groupThousands(uint64(balance)),
		BalanceRaw: balance,
		SeedHash: seedHash,
		JackpotIcon: jackpotIcon,
	}
	for count := 1; count <= casino.MaxTicketsPerPurchase; count++ {
		data.Counts = append(data.Counts, count)
	}

	symbols := map[string]string{}
	for _, letter := range []byte("JDLCBXZ") {
		symbols[string(letter)] = slotsEmoji(letter, jackpotIcon)
	}
	symbolsJson, _ := json.Marshal(symbols)
	data.SymbolsJson = string(symbolsJson)

	for _, prize := range casino.TicketPrizes() {
		data.Prizes = append(data.Prizes, lotteryPrizeView{
			Symbol: slotsEmoji(prize.Symbol, jackpotIcon),
			Multiplier: prize.Multiplier,
			Chance: lotteryChance(prize.Count),
		})
	}

	for _, ticket := range tickets {
		data.Tickets = append(data.Tickets, buildLotteryTicketView(ticket, jackpotIcon))
	}

	templates.Render(w, r, "casino_lottery", data)
}

// lotteryChance: "1 из 17" for 600 tickets out of 10 000.
func lotteryChance(count int) string {
	return "1 из " + groupThousands(uint64((casino.TicketCount+count/2)/count))
}

type lotteryBuyRequest struct {
	SeedHash string `json:"seedHash"`
	ClientSeed string `json:"clientSeed"`
	Price int64 `json:"price"`
	Count int `json:"count"`
}

type lotteryBuyResponse struct {
	Error string `json:"error,omitempty"`
	Tickets []lotteryTicketView `json:"tickets,omitempty"`
	Balance string `json:"balance,omitempty"`
	BalanceRaw int64 `json:"balanceRaw"`
	NextSeedHash string `json:"nextSeedHash,omitempty"`
	Replayed bool `json:"replayed,omitempty"`
}

// LotteryBuy buys 1–6 tickets — JSON only, like RouletteSpin. They're
// settled right away; scratching them off is only how the page shows them.
func LotteryBuy(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	reply := func(status int, response lotteryBuyResponse) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(response)
	}

	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); (err != nil || mediaType != "application/json") {
		reply(http.StatusUnsupportedMediaType, lotteryBuyResponse{Error: "ожидается JSON"})
		return
	}

	request := lotteryBuyRequest{}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, rouletteRequestLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); (err != nil) {
		reply(http.StatusBadRequest, lotteryBuyResponse{Error: "некорректный запрос"})
		return
	}

	if err := casino.ValidTicketPrice(request.Price); (err != nil) {
		reply(http.StatusBadRequest, lotteryBuyResponse{Error: err.Error()})
		return
	}

	if err := casino.ValidTicketCount(request.Count); (err != nil) {
		reply(http.StatusBadRequest, lotteryBuyResponse{Error: err.Error()})
		return
	}

	if (!casino.ValidClientSeed(request.ClientSeed)) {
		reply(http.StatusBadRequest, lotteryBuyResponse{Error: "client seed: 1–64 символа, без пробелов по краям"})
		return
	}

	result, err := repository.BuyLotteryTickets(user.Id, request.SeedHash, request.ClientSeed, request.Price, request.Count)
	switch {
	case (err == nil):
	case errors.Is(err, repository.ErrInsufficientFunds):
		reply(http.StatusConflict, lotteryBuyResponse{Error: "Не хватает денег на балансе"})
		return
	case errors.Is(err, repository.ErrSeedChanged):
		hash, _ := repository.PendingLotterySeedHash(user.Id)
		reply(http.StatusConflict, lotteryBuyResponse{Error: "Сид обновился — купите ещё раз", NextSeedHash: hash})
		return
	default:
		reply(http.StatusInternalServerError, lotteryBuyResponse{Error: "Не удалось купить билеты"})
		return
	}

	jackpotIcon := jackpotIconFor(user)
	views := make([]lotteryTicketView, 0, len(result.Tickets))
	for _, ticket := range result.Tickets {
		views = append(views, buildLotteryTicketView(ticket, jackpotIcon))
	}
	reply(http.StatusOK, lotteryBuyResponse{
		Tickets: views,
		Balance: groupThousands(uint64(result.Balance)),
		BalanceRaw: result.Balance,
		NextSeedHash: result.NextSeedHash,
		Replayed: result.Replayed,
	})
}
