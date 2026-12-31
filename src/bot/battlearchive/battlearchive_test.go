package battlearchive

import (
	"encoding/json"
	"testing"
	"time"

	"jiqiren/bot/database/model"
	"jiqiren/bot/readiness"
)

func u(value uint) *uint {
	return &value
}

func TestBuild(t *testing.T) {
	battle := time.Date(2026, 12, 17, 15, 0, 0, 0, time.UTC)
	before := battle.Add(-time.Hour)
	after := battle.Add(10 * time.Minute)
	thresholds := readiness.ThresholdsFor(&model.Fraction{})
	squad := model.Team{Id: 1, FractionId: 4, Target: u(2)}

	roster := []Member{
		{UserId: 1, VkId: 101, Name: "Vasilek"},
		{UserId: 2, VkId: 102, Name: "Defender"},
		{UserId: 3, VkId: 103, Name: "Lazybones"},
		{UserId: 4, VkId: 104, Name: "Ghost"},
	}

	profiles := []model.Profile{
		// Ready: right target, full stamina, no money left.
		{UserId: 1, Username: "Vasilek", MessageDate: before, TargetId: u(2), Stamina: 250, Practice: 10, Cunning: 5},
		// Defending against the squad's directive — wrong target.
		{UserId: 2, Username: "Defender", MessageDate: before, TargetId: u(4), Stamina: 200, Theory: 8, Wisdom: 4},
		{UserId: 3, Username: "Lazybones", MessageDate: before, TargetId: u(2), Stamina: 250},
	}

	reports := []model.Report{
		{UserId: 1, MessageDate: after, IsAttack: true, IsSuccess: true, Stamina: 50, RewardMoney: 300, TransactionMoney: 120, RewardExperience: 40},
		{UserId: 2, MessageDate: after, IsSuccess: false, Stamina: 0, RewardMoney: 80, TransactionMoney: 30, LostMoney: 200, RewardExperience: 20},
		{UserId: 3, MessageDate: after, IsSkipped: true, LostMoney: 15},
		// Sent before the battle — its battle_date matches by coincidence.
		{UserId: 4, MessageDate: before, IsAttack: true, RewardMoney: 999},
	}

	summary, details := Build(Input{Squad: squad, Battle: battle, Roster: roster, Profiles: profiles, Reports: reports, Thresholds: thresholds})

	want := Summary{
		Target: 2, Roster: 4, Reported: 3, Ready: 2,
		AttackPower:  (10*2 + 5*3) * 250,
		DefensePower: (8*2 + 4*3) * 200,
		IncomeAttack: 300, IncomeDefense: 80,
		TransactionAttack: 120, TransactionDefense: 30,
		LostDefense:  215,
		StaminaSpent: 200 + 200,
	}
	if (summary != want) {
		t.Fatalf("summary:\n got %+v\nwant %+v", summary, want)
	}
	if (details.Summary != summary) {
		t.Fatal("details must repeat the summary")
	}

	if (details.AttackCount != 1 || details.AttackSuccess != 1 || details.DefenseCount != 1 || details.DefenseSuccess != 0 || details.SkippedCount != 1) {
		t.Fatalf("counts: %+v", details)
	}
	// 250→50 and 200→0. The skipped report reads 0 left against 250 in
	// the profile, but nothing was spent — it stays out of the sum and the
	// average.
	if (details.StaminaSamples != 2 || details.StaminaSpentAvg != 200 || details.Experience != 60) {
		t.Fatalf("stamina samples %d, avg %v, experience %d", details.StaminaSamples, details.StaminaSpentAvg, details.Experience)
	}

	names := []string{}
	for _, player := range details.Players {
		names = append(names, player.Name)
	}
	if (len(names) != 4 || names[0] != "Defender" || names[1] != "Ghost") {
		t.Fatalf("players sorted by name: %v", names)
	}
	if (details.Players[1].HasProfile || details.Players[1].HasReport) {
		t.Fatalf("Ghost has neither: %+v", details.Players[1])
	}
	if (details.Players[0].TargetOk || !details.Players[3].TargetOk) {
		t.Fatal("target check")
	}

	// The roster survives a JSON round trip for the next refresh.
	raw, _ := json.Marshal(details)
	var stored Details
	if err := json.Unmarshal(raw, &stored); (err != nil) {
		t.Fatal(err)
	}
	again := RosterOf(stored)
	if (len(again) != 4 || UserIds(again)[0] != 2 || again[0].VkId != 102) {
		t.Fatalf("roster: %+v", again)
	}
}

func TestBuildWithoutTarget(t *testing.T) {
	summary, details := Build(Input{Squad: model.Team{Id: 1, FractionId: 4}, Battle: time.Now(), Thresholds: readiness.ThresholdsFor(&model.Fraction{})})
	if (summary.Target != model.TargetNone || summary.Roster != 0 || details.Players == nil) {
		t.Fatalf("empty: %+v %+v", summary, details)
	}
}

func TestTotalDetails(t *testing.T) {
	a := Details{Summary: Summary{Target: 7, Roster: 5, Reported: 4, AttackPower: 100, LostDefense: 10, StaminaSpent: 600}, AttackCount: 3, AttackSuccess: 2, StaminaSamples: 3}
	b := Details{Summary: Summary{Target: 2, Roster: 3, Reported: 3, DefensePower: 50, IncomeDefense: 40, StaminaSpent: 100}, DefenseCount: 3, DefenseSuccess: 3, StaminaSamples: 1}

	total := TotalDetails([]Details{a, b})
	want := Summary{Roster: 8, Reported: 7, AttackPower: 100, DefensePower: 50, IncomeDefense: 40, LostDefense: 10, StaminaSpent: 700}
	if (total.Summary != want) {
		t.Fatalf("summary: %+v", total.Summary)
	}
	// 700 over 4 players, not the mean of the two squads' averages.
	if (total.StaminaSpentAvg != 175 || total.AttackSuccess != 2 || total.DefenseCount != 3) {
		t.Fatalf("details: %+v", total)
	}
}
