package handlers

import (
	"strings"
	"testing"
	"time"

	"jiqiren/bot/database/repository"
)

func TestBuildCasinoTopRows(t *testing.T) {
	balances := buildCasinoTopBalanceRows([]repository.CasinoTopBalance{
		{UserId: 7, Username: "Testoviy Igrok", Balance: 12500},
		{UserId: 9, Username: "", Balance: 30},
	}, 9)
	if (balances[0] != casinoTopBalanceRow{Place: 1, Name: "Testoviy Igrok", Balance: "12 500"}) {
		t.Fatalf("row 1 = %+v", balances[0])
	}
	if (balances[1].Place != 2 || balances[1].Name != unnamedPlayer || !balances[1].IsMe) {
		t.Fatalf("row 2 = %+v", balances[1])
	}

	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	wins := buildCasinoTopWinRows([]repository.CasinoTopWin{
		{UserId: 7, Username: "Testoviy Igrok", Game: repository.CasinoGameSlots, Stake: 50, Payout: 20050, Net: 20000, Created: now.Add(-time.Hour)},
		{UserId: 9, Username: "Vydumka", Game: repository.CasinoGameLottery, Stake: 1000, Payout: 3000, Net: 2000, Created: now.Add(-20 * time.Hour)},
	}, 7, now)
	if (wins[0].Net != "+20 000" || wins[0].Game != "слоты" || wins[0].Detail != "50 → 20 050" || wins[0].Time != "14:00" || !wins[0].IsMe) {
		t.Fatalf("win 1 = %+v", wins[0])
	}
	if (wins[1].Game != "лотерея" || wins[1].Time != "30.12 19:00" || wins[1].IsMe) {
		t.Fatalf("win 2 = %+v", wins[1])
	}
}

func TestCasinoTopTemplate(t *testing.T) {
	page := render(t, "casino_top", casinoTopData{
		Tabs: casinoTabsData{Active: "top"},
		Balances: []casinoTopBalanceRow{{Place: 1, Name: "Testoviy Igrok", Balance: "12 500", IsMe: true}},
		Wins: []casinoTopWinRow{{Place: 1, Name: "Vydumka", Game: "рулетка", Net: "+350", Detail: "10 → 360", Time: "14:00"}},
	})
	for _, want := range []string{
		`<a href="/panel/casino/top" class="active">топ</a>`,
		`<tr class="casino-me"><td>1</td><td>Testoviy Igrok</td>`, "Vydumka", "&#43;350💵", "рулетка",
	} {
		if (!strings.Contains(page, want)) {
			t.Errorf("top page lacks %q", want)
		}
	}

	empty := render(t, "casino_top", casinoTopData{Tabs: casinoTabsData{Active: "top"}})
	if (!strings.Contains(empty, "Пока ни у кого нет денег") || !strings.Contains(empty, "выигрышей не было")) {
		t.Fatal("empty boards show hints")
	}
}
