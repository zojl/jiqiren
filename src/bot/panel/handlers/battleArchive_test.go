package handlers

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"jiqiren/bot/battlearchive"
	"jiqiren/bot/database/model"
)

func TestBattleArchiveMonth(t *testing.T) {
	if got := battleArchiveMonth("2026-11", time.Now()); (!got.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))) {
		t.Fatalf("explicit: %v", got)
	}

	// 1 Dec 10:00 MSK: the last battle was still on 30 Nov.
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, moscow)
	if got := battleArchiveMonth("garbage", now); (!got.Equal(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))) {
		t.Fatalf("default before the battle: %v", got)
	}

	now = time.Date(2026, 12, 1, 18, 5, 0, 0, moscow)
	if got := battleArchiveMonth("", now); (!got.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))) {
		t.Fatalf("default after the battle: %v", got)
	}

	if got := monthLabel(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)); (got != "декабрь 2026") {
		t.Fatal(got)
	}
}

func TestFormatMoneyParts(t *testing.T) {
	if got := formatMoneyParts(300, 120, 0, 0, true); (got != "доход +300, транза +120") {
		t.Fatal(got)
	}
	if got := formatMoneyParts(80, 30, 200, 0, false); (got != "доход +80, транза деф +30, пробив -200") {
		t.Fatal(got)
	}
	if got := formatMoneyParts(0, 0, 0, 0, false); (got != "0") {
		t.Fatal(got)
	}
}

func TestBattleOutcome(t *testing.T) {
	cases := []struct {
		player battlearchive.Player
		role   string
		result string
	}{
		{battlearchive.Player{IsSkipped: true}, "—", "пропустил"},
		{battlearchive.Player{IsAttack: true, IsSuccess: true}, "⚔️", "успех"},
		{battlearchive.Player{}, "🛡️", "провал"},
	}
	for _, c := range cases {
		role, result, _ := battleOutcome(c.player)
		if (role != c.role || result != c.result) {
			t.Errorf("%+v: got %s %s", c.player, role, result)
		}
	}
}

func TestGroupFractionBattleDays(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }
	summary := func(target uint, reported int, attack uint) string {
		raw, _ := json.Marshal(battlearchive.Summary{Target: target, Reported: reported, Roster: 5, AttackPower: attack, IncomeAttack: 100, StaminaSpent: 50})
		return string(raw)
	}

	snapshots := []model.BattleSnapshot{
		{SquadId: 1, BattleDate: day(17), Summary: summary(7, 3, 1000)},
		{SquadId: 2, BattleDate: day(17), Summary: summary(2, 4, 500)},
		{SquadId: 1, BattleDate: day(16), Summary: summary(0, 2, 0)},
		{SquadId: 2, BattleDate: day(16), Summary: "broken"},
	}

	days := groupFractionBattleDays(snapshots, func(squadId uint, target uint) string {
		return fmt.Sprintf("S%d:%d", squadId, target)
	})

	if (len(days) != 2) {
		t.Fatalf("days: %+v", days)
	}
	if (days[0].Date != "17.12" || days[0].Targets != "S1:7 · S2:2" || days[0].Reported != 7 || days[0].Roster != 10 || days[0].Attack != 1500 || days[0].Income != 200 || days[0].Stamina != 100) {
		t.Fatalf("17th: %+v", days[0])
	}
	if (days[1].Date != "16.12" || days[1].Targets != "S1:0" || days[1].Href != "/panel/fraction/battles/2026-12-16") {
		t.Fatalf("16th: %+v", days[1])
	}
}
