package scheduler

import (
	"testing"
	"time"

	"jiqiren/bot/battletime"
	"jiqiren/bot/database/model"
)

func plannedDay(day int) time.Time {
	return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC)
}

func TestDuePlannedTargets(t *testing.T) {
	now := time.Date(2026, 12, 18, 17, 0, 0, 0, battletime.Moscow)
	squad := uint(1)
	reserve := model.PlannedTarget{Id: 1, SquadId: &squad, Type: model.PlannedTargetTypeRecurring, StartDate: plannedDay(10), Hour: 17, Reserve: true}
	regular := model.PlannedTarget{Id: 2, SquadId: &squad, Type: model.PlannedTargetTypeRecurring, StartDate: plannedDay(10), Hour: 17}
	earlier := model.PlannedTarget{Id: 3, SquadId: &squad, Type: model.PlannedTargetTypeRecurring, StartDate: plannedDay(10), Hour: 16, Reserve: true}
	later := model.PlannedTarget{Id: 4, SquadId: &squad, Type: model.PlannedTargetTypeRecurring, StartDate: plannedDay(10), Hour: 18, Minute: 2}
	applied := appliedOn(reserve, plannedDay(18))

	got := duePlannedTargets([]model.PlannedTarget{reserve, later, regular, earlier, applied}, now)
	ids := make([]uint, 0, len(got))
	for _, target := range got {
		ids = append(ids, target.Id)
	}

	// 16:00 first, then at 17:00 the regular entry before the reserve one;
	// 18:02 isn't due yet and the entry already applied today is skipped.
	want := []uint{3, 2, 1}
	if (len(ids) != len(want)) {
		t.Fatalf("got %v, want %v", ids, want)
	}
	for i := range want {
		if (ids[i] != want[i]) {
			t.Fatalf("got %v, want %v", ids, want)
		}
	}
}

func appliedOn(target model.PlannedTarget, date time.Time) model.PlannedTarget {
	target.Id = 5
	target.LastAppliedDate = &date
	return target
}

// The reported case: a reserve entry at 17:00 found a target already set
// and a reset at 18:02 cleared it. The reserve one must not fire after the
// reset — it's spent for the day once checked.
func TestReserveSpentAfterSkip(t *testing.T) {
	set := uint(3)
	none := model.TargetNone
	reserve := model.PlannedTarget{Type: model.PlannedTargetTypeRecurring, StartDate: plannedDay(10), Hour: 17, Reserve: true}

	if (!reserveSatisfied(&reserve, &set)) {
		t.Fatal("a set target should satisfy the reserve entry")
	}
	if (reserveSatisfied(&reserve, &none) || reserveSatisfied(&reserve, nil)) {
		t.Fatal("no target should leave the reserve entry to apply")
	}
	regular := reserve
	regular.Reserve = false
	if (reserveSatisfied(&regular, &set)) {
		t.Fatal("a regular entry always applies")
	}

	// What markReserveSkipped stores at 17:00 MSK…
	skippedAt := time.Date(2026, 12, 18, 17, 0, 0, 0, battletime.Moscow)
	marked := battletime.Today(skippedAt)
	reserve.LastAppliedDate = &marked

	// …keeps it off the due list after the 18:02 reset.
	afterReset := time.Date(2026, 12, 18, 18, 2, 0, 0, battletime.Moscow)
	if due := duePlannedTargets([]model.PlannedTarget{reserve}, afterReset); (len(due) != 0) {
		t.Fatalf("reserve entry fired again after the reset: %+v", due)
	}
}
