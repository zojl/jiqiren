package handlers

import (
	"log"
	"net/http"
	"strings"
	"strconv"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/auth"
	"jiqiren/bot/panel/templates"
)

// "Казино" — the player's own casino section. Like "Мой профиль", whose
// balance to show comes solely from the session: no route here takes a
// user/vk id. Split into tabs: the profile (balance and its history) and
// the games.

const casinoLedgerPageSize = 20

type casinoTabsData struct {
	Active string
}

type casinoLedgerRow struct {
	Date string
	Operation string
	Amount string
	IsCredit bool
	BalanceAfter string
}

type casinoProfileData struct {
	Tabs casinoTabsData
	WelcomeBonus string
	Balance string
	Rows []casinoLedgerRow
	Total int64
	Page int
	TotalPages int
	NewerHref string
	OlderHref string
}

func requireCasino(w http.ResponseWriter, r *http.Request) *model.User {
	user := auth.UserFromContext(r)
	if (user == nil || !auth.PermissionsFromRequest(r).CanUseCasino()) {
		http.Error(w, "Казино откроется после первого профиля", http.StatusNotFound)
		return nil
	}

	return user
}

// welcomeBonusNote grants the welcome bonus on the player's first visit
// to any casino page and returns the line announcing it ("" otherwise).
// A failure only costs the announcement: the next visit tries again.
func welcomeBonusNote(user *model.User) string {
	granted, err := repository.GrantCasinoWelcomeBonus(user.Id)
	if (err != nil) {
		log.Printf("casino welcome bonus for user %d: %v", user.Id, err)
		return ""
	}
	if (!granted) {
		return ""
	}

	return "🎁 Приветственный бонус: +" + groupThousands(uint64(casino.WelcomeBonus)) + "💵"
}

// CasinoProfile shows the balance and its history, a page at a time.
func CasinoProfile(w http.ResponseWriter, r *http.Request) {
	user := requireCasino(w, r)
	if (user == nil) {
		return
	}

	welcome := welcomeBonusNote(user)

	balance, balanceErr := repository.CasinoBalance(user.Id)
	if (balanceErr != nil) {
		http.Error(w, "Не удалось загрузить баланс", http.StatusInternalServerError)
		return
	}

	page := parseCasinoPage(r.URL.Query().Get("page"))
	entries, total, ledgerErr := repository.FindCasinoLedger(user.Id, (page-1)*casinoLedgerPageSize, casinoLedgerPageSize)
	if (ledgerErr != nil) {
		http.Error(w, "Не удалось загрузить историю", http.StatusInternalServerError)
		return
	}

	totalPages := int((total + casinoLedgerPageSize - 1) / casinoLedgerPageSize)
	if (totalPages > 0 && page > totalPages) {
		page = totalPages
		entries, _, ledgerErr = repository.FindCasinoLedger(user.Id, (page-1)*casinoLedgerPageSize, casinoLedgerPageSize)
		if (ledgerErr != nil) {
			http.Error(w, "Не удалось загрузить историю", http.StatusInternalServerError)
			return
		}
	}

	reports, reportsErr := repository.FindReportsByIds(casinoReportIds(entries))
	if (reportsErr != nil) {
		http.Error(w, "Не удалось загрузить историю", http.StatusInternalServerError)
		return
	}

	battleDates := make(map[uint]time.Time, len(reports))
	for _, report := range reports {
		if (report.BattleDate != nil) {
			battleDates[report.Id] = *report.BattleDate
		}
	}

	data := casinoProfileData{
		Tabs: casinoTabsData{Active: "profile"},
		WelcomeBonus: welcome,
		Balance: groupThousands(uint64(balance)),
		Rows: buildCasinoLedgerRows(entries, battleDates),
		Total: total,
		Page: page,
		TotalPages: totalPages,
	}

	if (page > 1) {
		data.NewerHref = casinoPageHref(page - 1)
	}

	if (page < totalPages) {
		data.OlderHref = casinoPageHref(page + 1)
	}

	templates.Render(w, r, "casino_profile", data)
}

func parseCasinoPage(raw string) int {
	page, err := strconv.Atoi(raw)
	if (err != nil || page < 1) {
		return 1
	}

	return page
}

func casinoPageHref(page int) string {
	if (page <= 1) {
		return "/panel/casino"
	}

	return "/panel/casino?page=" + strconv.Itoa(page)
}

// casinoReportIds — the reports the battle entries point at, to show
// which battle each one was for.
func casinoReportIds(entries []model.CasinoLedgerEntry) []uint {
	ids := make([]uint, 0, len(entries))
	for _, entry := range entries {
		if (entry.RefId != nil && isBattleKind(entry.Kind)) {
			ids = append(ids, *entry.RefId)
		}
	}

	return ids
}

func isBattleKind(kind string) bool {
	return kind == model.CasinoKindBattle || kind == model.CasinoKindBattleTopUp
}

func buildCasinoLedgerRows(entries []model.CasinoLedgerEntry, battleDates map[uint]time.Time) []casinoLedgerRow {
	rows := make([]casinoLedgerRow, 0, len(entries))
	for _, entry := range entries {
		var battleDate *time.Time
		if (entry.RefId != nil) {
			if date, ok := battleDates[*entry.RefId]; (ok) {
				battleDate = &date
			}
		}

		rows = append(rows, casinoLedgerRow{
			Date: entry.Created.In(moscow).Format("02.01.2006 15:04"),
			Operation: casinoOperationLabel(entry.Kind, battleDate),
			Amount: formatSignedMoney(entry.Amount),
			IsCredit: entry.Amount > 0,
			BalanceAfter: groupThousands(uint64(entry.BalanceAfter)),
		})
	}

	return rows
}

func casinoOperationLabel(kind string, battleDate *time.Time) string {
	battle := ""
	if (battleDate != nil) {
		battle = " " + battleDate.Format("02.01.2006")
	}

	switch kind {
	case model.CasinoKindBattle:
		return "битва" + battle
	case model.CasinoKindBattleTopUp:
		return "битва" + battle + ", доплата"
	case model.CasinoKindWelcomeBonus:
		return "приветственный бонус"
	case model.CasinoKindRouletteBet:
		return "рулетка: ставка"
	case model.CasinoKindRouletteWin:
		return "рулетка: выигрыш"
	case model.CasinoKindSlotsBet:
		return "слоты: ставка"
	case model.CasinoKindSlotsWin:
		return "слоты: выигрыш"
	case model.CasinoKindLotteryBet:
		return "лотерея: билет"
	case model.CasinoKindLotteryWin:
		return "лотерея: выигрыш"
	case model.CasinoKindBingoBet:
		return "бинго: карточки"
	case model.CasinoKindBingoWin:
		return "бинго: выигрыш"
	}

	if activity, ok := strings.CutPrefix(kind, model.CasinoKindActivity+":"); (ok) {
		activity, doubled := strings.CutSuffix(activity, ":x2")
		label := map[string]string{string(casino.ActivityWork): "работа", string(casino.ActivityWalk): "прогулка"}[activity]
		if (label == "") {
			return kind
		}
		if (doubled) {
			label += " ×2"
		}
		return label
	}
	if symbol, ok := strings.CutPrefix(kind, model.CasinoKindCryptoBuy+":"); (ok) {
		return "крипта: покупка " + symbol
	}
	if symbol, ok := strings.CutPrefix(kind, model.CasinoKindCryptoSell+":"); (ok) {
		return "крипта: продажа " + symbol
	}
	if symbol, ok := strings.CutPrefix(kind, model.CasinoKindOptionBet+":"); (ok) {
		return "опцион: ставка " + symbol
	}
	if symbol, ok := strings.CutPrefix(kind, model.CasinoKindOptionWin+":"); (ok) {
		return "опцион: выигрыш " + symbol
	}
	if symbol, ok := strings.CutPrefix(kind, model.CasinoKindOptionRefund+":"); (ok) {
		return "опцион: возврат " + symbol
	}
	if symbol, ok := strings.CutPrefix(kind, model.CasinoKindLeverageOpen+":"); (ok) {
		return "плечо: залог " + symbol
	}
	if symbol, ok := strings.CutPrefix(kind, model.CasinoKindLeverageClose+":"); (ok) {
		return "плечо: закрытие " + symbol
	}

	return kind
}

func formatSignedMoney(amount int64) string {
	if (amount < 0) {
		return "−" + groupThousands(uint64(-amount))
	}

	return "+" + groupThousands(uint64(amount))
}
