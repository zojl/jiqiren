package handlers

import (
	"strings"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
)

func TestSlotsEmojiDrawsTheJackpotAsTheFractionIcon(t *testing.T) {
	if got := slotsEmojiString("JDLCBXZ", "🈵"); (got != "🈵💎💻🆒📦💡🛌") {
		t.Fatalf("got %q", got)
	}
}

func TestBuildSlotsSpinView(t *testing.T) {
	spin := model.CasinoSlotsSpin{
		Id: 4,
		Stops: "20,2,13", // top row: three jackpots
		LineBet: 10,
		Lines: 5,
		Stake: 50,
		Payout: casino.SlotsPayout(casino.SlotsWindow([3]int{20, 2, 13}), 10, 5),
		Created: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC),
	}

	view := buildSlotsSpinView(spin, "🔱")
	if (view.Window[0] != "🔱🔱🔱" || view.Stops != [3]int{20, 2, 13}) {
		t.Fatalf("window = %v, stops = %v", view.Window, view.Stops)
	}
	if (len(view.Wins) != 3 || view.Wins[0].Line != 1 || view.Wins[0].Payout != "20 000" || !view.IsWin) {
		t.Fatalf("wins = %+v", view.Wins)
	}
	if (view.Lines != 5) {
		t.Fatalf("lines = %d", view.Lines)
	}

	// One line played: only the middle row counts, and it wins nothing.
	oneLine := spin
	oneLine.Lines = 1
	oneLine.Stake = 10
	oneLine.Payout = 0
	if (len(buildSlotsSpinView(oneLine, "🔱").Wins) != 0) {
		t.Fatal("a one-line spin can only win on the middle row")
	}
	// A spin stored before lines existed counts as five.
	old := spin
	old.Lines = 0
	if (buildSlotsSpinView(old, "🔱").Lines != 5) {
		t.Fatal("a spin without lines played five")
	}

	if (view.Net != "+19 990") {
		t.Fatalf("net = %q", view.Net)
	}
}

func TestSlotsTemplate(t *testing.T) {
	page := render(t, "casino_slots", slotsPageData{
		Tabs: casinoTabsData{Active: "slots"},
		Balance: "1 000",
		BalanceRaw: 1000,
		SeedHash: "abc123",
		JackpotIcon: "🈵",
		StripsJson: `[["🈵"],["💎"],["💡"]]`,
		LinesJson: `[[1,1,1]]`,
		Paytable: []slotsPayView{{Symbols: "🈵🈵🈵", Multiplier: 2000}, {Symbols: "🈵", Multiplier: 2}},
		LineCounts: []int{1, 2, 3, 4, 5},
		Lines: 3,
		Spins: []slotsSpinView{{Id: 7, Stops: [3]int{14, 6, 18}, Window: [3]string{"🈵💡📦", "🛌💎💻", "🆒📦💡"}, ClientSeed: `my "seed"`}},
	})

	for _, want := range []string{
		`<a href="/panel/casino/slots" class="active">слоты</a>`,
		`data-seed-hash="abc123"`, `data-stops="14,6,18"`, `data-client-seed="my &#34;seed&#34;"`,
		`<span class="nowrap">🈵🈵🈵 ×2000</span> · <span class="nowrap">🈵 ×2</span>`, "🈵💡📦<br>🛌💎💻<br>🆒📦💡",
		`class="btn lottery-count selected" data-lines="3">3</button>`, `data-lines="1">1</button>`, `class="slots-lines"`, `data-lines-picked="3"`,
	} {
		if (!strings.Contains(page, want)) {
			t.Errorf("slots page lacks %q", want)
		}
	}

	details := strings.Index(page, `<details class="roulette-fairness">`)
	hash := strings.Index(page, `data-field="seedHash"`)
	closing := details + strings.Index(page[details:], `</details>`)
	if (details < 0 || hash < details || hash > closing) {
		t.Fatal("the seed hash must live inside the fairness spoiler")
	}
}

func TestCasinoOperationLabelsForSlots(t *testing.T) {
	if (casinoOperationLabel(model.CasinoKindSlotsBet, nil) != "слоты: ставка" || casinoOperationLabel(model.CasinoKindSlotsWin, nil) != "слоты: выигрыш") {
		t.Fatal("slots ledger labels")
	}
}

func TestSlotsStartingLines(t *testing.T) {
	if (slotsStartingLines(nil) != 1) {
		t.Fatal("before the first spin: one line")
	}
	if (slotsStartingLines([]model.CasinoSlotsSpin{{Lines: 4}, {Lines: 2}}) != 4) {
		t.Fatal("the latest spin's lines (newest first)")
	}
	if (slotsStartingLines([]model.CasinoSlotsSpin{{Lines: 0}}) != 1) {
		t.Fatal("an invalid stored count falls back to one line")
	}
}
