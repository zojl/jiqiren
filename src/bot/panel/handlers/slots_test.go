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
		Stake: 50,
		Payout: casino.SlotsPayout(casino.SlotsWindow([3]int{20, 2, 13}), 10),
		Created: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC),
	}

	view := buildSlotsSpinView(spin, "🔱")
	if (view.Window[0] != "🔱🔱🔱" || view.Stops != [3]int{20, 2, 13}) {
		t.Fatalf("window = %v, stops = %v", view.Window, view.Stops)
	}
	if (len(view.Wins) != 3 || view.Wins[0].Line != 1 || view.Wins[0].Payout != "20 000" || !view.IsWin) {
		t.Fatalf("wins = %+v", view.Wins)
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
		Spins: []slotsSpinView{{Id: 7, Stops: [3]int{14, 6, 18}, Window: [3]string{"🈵💡📦", "🛌💎💻", "🆒📦💡"}, ClientSeed: `my "seed"`}},
	})

	for _, want := range []string{
		`<a href="/panel/casino/slots" class="active">слоты</a>`,
		`data-seed-hash="abc123"`, `data-stops="14,6,18"`, `data-client-seed="my &#34;seed&#34;"`,
		`<span class="nowrap">🈵🈵🈵 ×2000</span> · <span class="nowrap">🈵 ×2</span>`, "🈵💡📦<br>🛌💎💻<br>🆒📦💡",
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
