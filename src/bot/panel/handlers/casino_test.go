package handlers

import (
	"strings"
	"testing"
	"time"

	"jiqiren/bot/database/model"
)

func TestFormatSignedMoney(t *testing.T) {
	cases := map[int64]string{1540: "+1\u00a0540", -100: "−100", 0: "+0", 1234567: "+1\u00a0234\u00a0567"}
	for amount, want := range cases {
		if got := formatSignedMoney(amount); (got != want) {
			t.Errorf("formatSignedMoney(%d) = %q, want %q", amount, got, want)
		}
	}
}

func TestParseCasinoPage(t *testing.T) {
	cases := map[string]int{"": 1, "3": 3, "0": 1, "-2": 1, "abc": 1}
	for raw, want := range cases {
		if got := parseCasinoPage(raw); (got != want) {
			t.Errorf("parseCasinoPage(%q) = %d, want %d", raw, got, want)
		}
	}

	if (casinoPageHref(1) != "/panel/casino" || casinoPageHref(2) != "/panel/casino?page=2") {
		t.Fatal("page hrefs")
	}
}

func TestBuildCasinoLedgerRows(t *testing.T) {
	reportId := uint(42)
	missingReportId := uint(43)
	battleDate := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	created := time.Date(2026, 12, 30, 15, 5, 0, 0, time.UTC) // 18:05 MSK

	entries := []model.CasinoLedgerEntry{
		{Kind: model.CasinoKindBattleTopUp, RefId: &reportId, Amount: 501, BalanceAfter: 1001, Created: created},
		{Kind: model.CasinoKindBattle, RefId: &reportId, Amount: 500, BalanceAfter: 500, Created: created},
		{Kind: model.CasinoKindBattle, RefId: &missingReportId, Amount: 10, BalanceAfter: 10, Created: created},
		{Kind: "bet", Amount: -100, BalanceAfter: 901, Created: created},
	}

	if ids := casinoReportIds(entries); (len(ids) != 3) {
		t.Fatalf("report ids = %v: only battle entries point at reports", ids)
	}

	rows := buildCasinoLedgerRows(entries, map[uint]time.Time{reportId: battleDate})
	want := []casinoLedgerRow{
		{Date: "30.12.2026 18:05", Operation: "доначисление за битву 30.12.2026 (профиль до битвы)", Amount: "+501", IsCredit: true, BalanceAfter: "1\u00a0001"},
		{Date: "30.12.2026 18:05", Operation: "битва 30.12.2026", Amount: "+500", IsCredit: true, BalanceAfter: "500"},
		{Date: "30.12.2026 18:05", Operation: "битва", Amount: "+10", IsCredit: true, BalanceAfter: "10"},
		{Date: "30.12.2026 18:05", Operation: "bet", Amount: "−100", IsCredit: false, BalanceAfter: "901"},
	}
	for i := range want {
		if (rows[i] != want[i]) {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestCasinoTemplates(t *testing.T) {
	page := render(t, "casino_profile", casinoProfileData{
		Tabs: casinoTabsData{Active: "profile"},
		Balance: "1 001",
		Rows: []casinoLedgerRow{
			{Date: "30.12.2026 18:05", Operation: "битва 30.12.2026", Amount: "+500", IsCredit: true, BalanceAfter: "500"},
			{Date: "30.12.2026 18:10", Operation: "bet", Amount: "−100", BalanceAfter: "400"},
		},
		Page: 2, TotalPages: 3, Total: 45,
		NewerHref: "/panel/casino", OlderHref: "/panel/casino?page=3",
	})
	for _, want := range []string{
		"1 001💵", "битва 30.12.2026", `class="casino-credit">&#43;500`, `class="casino-debit">−100`,
		"стр. 2 из 3", `href="/panel/casino?page=3"`, `<a href="/panel/casino" class="active">профиль</a>`,
	} {
		if (!strings.Contains(page, want)) {
			t.Errorf("casino page lacks %q", want)
		}
	}

	empty := render(t, "casino_profile", casinoProfileData{Tabs: casinoTabsData{Active: "profile"}, Balance: "0"})
	if (!strings.Contains(empty, "Операций пока нет") || strings.Contains(empty, "pager")) {
		t.Fatal("an empty history shows a hint and no pager")
	}
}

func TestCasinoWelcomeBanner(t *testing.T) {
	note := "🎁 Добро пожаловать в казино! На баланс зачислен приветственный бонус: 1\u00a0000💵."
	profile := render(t, "casino_profile", casinoProfileData{Tabs: casinoTabsData{Active: "profile"}, Balance: "1\u00a0000", WelcomeBonus: note})
	roulette := render(t, "casino_roulette", roulettePageData{Tabs: casinoTabsData{Active: "roulette"}, Board: rouletteBoard(), WelcomeBonus: note})
	for name, page := range map[string]string{"profile": profile, "roulette": roulette} {
		if (!strings.Contains(page, `class="casino-welcome"`) || !strings.Contains(page, "приветственный бонус: 1")) {
			t.Errorf("%s page lacks the welcome banner", name)
		}
	}

	later := render(t, "casino_profile", casinoProfileData{Tabs: casinoTabsData{Active: "profile"}, Balance: "0"})
	if (strings.Contains(later, `class="casino-welcome"`)) {
		t.Fatal("no banner once the bonus has been granted")
	}

	if (casinoOperationLabel(model.CasinoKindWelcomeBonus, nil) != "приветственный бонус") {
		t.Fatal("welcome bonus ledger label")
	}
}
