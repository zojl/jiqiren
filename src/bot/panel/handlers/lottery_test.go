package handlers

import (
	"strings"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
)

func TestBuildLotteryTicketView(t *testing.T) {
	ticket := model.CasinoLotteryTicket{Id: 3, BatchIndex: 2, Number: 222, Cells: "CJXBBBDZZ", Price: 100, Payout: 300, Created: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)}
	view := buildLotteryTicketView(ticket, "🔱")
	if (view.Index != 2 || view.Rows != [3]string{"🆒🔱💡", "📦📦📦", "💎🛌🛌"} || view.Win != "📦" || view.Multiplier != 3 || view.Net != "+200" || !view.IsWin) {
		t.Fatalf("view = %+v", view)
	}

	loser := buildLotteryTicketView(model.CasinoLotteryTicket{Number: 3691, Cells: "ZBXCDJLZB", Price: 100}, "🔱")
	if (loser.Win != "" || loser.Multiplier != 0 || loser.Net != "−100" || loser.IsWin) {
		t.Fatalf("loser = %+v", loser)
	}

	// Money back (×1) is not a win.
	evens := buildLotteryTicketView(model.CasinoLotteryTicket{Number: 2000, Cells: "ZZZBBXXCC", Price: 100, Payout: 100}, "🔱")
	if (evens.Win != "🛌" || evens.IsWin || evens.Net != "+0") {
		t.Fatalf("evens = %+v", evens)
	}
}

func TestLotteryChance(t *testing.T) {
	cases := map[int]string{1: "1 из 10 000", 5: "1 из 2 000", 600: "1 из 17", 1600: "1 из 6"}
	for count, want := range cases {
		if got := lotteryChance(count); (got != want) {
			t.Errorf("lotteryChance(%d) = %q, want %q", count, got, want)
		}
	}
}

func TestLotteryTemplate(t *testing.T) {
	page := render(t, "casino_lottery", lotteryPageData{
		Tabs: casinoTabsData{Active: "lottery"},
		Balance: "1 000",
		BalanceRaw: 1000,
		SeedHash: "abc123",
		JackpotIcon: "🈵",
		SymbolsJson: `{"J":"🈵"}`,
		Prizes: []lotteryPrizeView{{Symbol: "🈵", Multiplier: 1000}, {Symbol: "🛌", Multiplier: 1}},
		Counts: []int{1, 2, 3, 4, 5, 6},
		Tickets: []lotteryTicketView{{Id: 2, Index: 4, Number: 222, Letters: "CJXBBBDZZ", Rows: [3]string{"🆒🈵💡", "📦📦📦", "💎🛌🛌"}, ClientSeed: `my "seed"`}},
	})
	for _, want := range []string{
		`<a href="/panel/casino/lottery" class="active">лотерея</a>`,
		`data-seed-hash="abc123"`, `data-number="222"`, `data-letters="CJXBBBDZZ"`, `data-client-seed="my &#34;seed&#34;"`,
		`<span class="nowrap">🈵 ×1000</span>`, "🆒🈵💡<br>📦📦📦<br>💎🛌🛌", `data-index="4"`,
		`class="btn lottery-count selected" data-count="1">1</button>`, `data-count="6">6</button>`,
	} {
		if (!strings.Contains(page, want)) {
			t.Errorf("lottery page lacks %q", want)
		}
	}

	details := strings.Index(page, `<details class="roulette-fairness">`)
	hash := strings.Index(page, `data-field="seedHash"`)
	closing := details + strings.Index(page[details:], `</details>`)
	if (details < 0 || hash < details || hash > closing) {
		t.Fatal("the seed hash must live inside the fairness spoiler")
	}

	if (casinoOperationLabel(model.CasinoKindLotteryBet, nil) != "лотерея: билет" || casinoOperationLabel(model.CasinoKindLotteryWin, nil) != "лотерея: выигрыш") {
		t.Fatal("lottery ledger labels")
	}
	if (len(casino.TicketPrizes()) != 7) {
		t.Fatal("seven prizes")
	}
}
