package casino

import (
	"testing"
	"time"

	"jiqiren/bot/database/model"
)

func TestBattleReward(t *testing.T) {
	cases := []struct {
		name string
		report model.Report
		want int64
	}{
		{"reward only", model.Report{RewardMoney: 1200}, 1200},
		{"reward and transaction", model.Report{RewardMoney: 1200, TransactionMoney: 340}, 1540},
		{"breached defense", model.Report{RewardMoney: 1200, TransactionMoney: 340, LostMoney: 500}, 1040},
		{"failed attack", model.Report{RewardMoney: 800, AttackLostMoney: 300}, 500},
		{"both losses", model.Report{RewardMoney: 800, TransactionMoney: 100, LostMoney: 200, AttackLostMoney: 300}, 400},
		{"losses exceed income", model.Report{RewardMoney: 100, LostMoney: 700}, 0},
		{"losses equal income", model.Report{RewardMoney: 300, AttackLostMoney: 300}, 0},
		{"skipped battle", model.Report{IsSkipped: true}, 0},
		{"skipped battle with a breached defense", model.Report{IsSkipped: true, LostMoney: 450}, 0},
	}

	for _, c := range cases {
		if got := BattleReward(c.report); (got != c.want) {
			t.Errorf("%s: BattleReward = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestBattleShare(t *testing.T) {
	cases := []struct {
		full int64
		hasProfile bool
		want int64
	}{
		{1000, true, 1000},
		{1000, false, 500},
		{1001, false, 500}, // rounded down
		{1, false, 0},
		{0, true, 0},
	}

	for _, c := range cases {
		if got := BattleShare(c.full, c.hasProfile); (got != c.want) {
			t.Errorf("BattleShare(%d, %v) = %d, want %d", c.full, c.hasProfile, got, c.want)
		}
	}
}

func TestBattleTopUpCompletesTheHalf(t *testing.T) {
	for _, full := range []int64{0, 1, 2, 999, 1000, 1001} {
		half := BattleShare(full, false)
		if got := half + BattleTopUp(full, half); (got != full) {
			t.Errorf("full %d: half %d + top-up = %d, want the full reward", full, half, got)
		}
	}

	if got := BattleTopUp(1000, 1000); (got != 0) {
		t.Errorf("already paid in full: top-up = %d, want 0", got)
	}
	if got := BattleTopUp(1000, 1500); (got != 0) {
		t.Errorf("overpaid: top-up = %d, want 0", got)
	}
}

func TestIsLastBattle(t *testing.T) {
	msk := time.FixedZone("MSK", 3*60*60)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

	cases := []struct {
		name string
		now time.Time
		battleDate time.Time
		want bool
	}{
		{"right after the battle", time.Date(2026, 12, 30, 18, 1, 0, 0, msk), day(30), true},
		{"just before midnight", time.Date(2026, 12, 30, 23, 59, 0, 0, msk), day(30), true},
		{"next morning, before the next battle", time.Date(2026, 12, 31, 17, 59, 0, 0, msk), day(30), true},
		{"next battle has happened", time.Date(2026, 12, 31, 18, 0, 0, 0, msk), day(30), false},
		{"today's battle hasn't happened yet", time.Date(2026, 12, 31, 17, 59, 0, 0, msk), day(31), false},
		{"a week-old report", time.Date(2026, 12, 31, 12, 0, 0, 0, msk), day(24), false},
	}

	for _, c := range cases {
		if got := IsLastBattle(c.battleDate, c.now); (got != c.want) {
			t.Errorf("%s: IsLastBattle = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestBattleKeysDifferPerUserAndDate(t *testing.T) {
	date := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	keys := map[string]bool{
		BattleKey(1, date): true,
		BattleKey(2, date): true,
		BattleKey(1, date.AddDate(0, 0, 1)): true,
		BattleTopUpKey(1, date): true,
	}
	if (len(keys) != 4) {
		t.Fatalf("keys collide: %v", keys)
	}
}
