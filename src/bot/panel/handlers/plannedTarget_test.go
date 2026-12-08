package handlers

import (
	"testing"
	"time"

	"jiqiren/bot/battletime"
	"jiqiren/bot/database/model"
)

func TestBuildTargetPlanSectionIgnoresCompletedInRemainder(t *testing.T) {
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, battletime.Moscow)
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	applied := day(1)

	targets := []model.PlannedTarget{
		{Id: 1, Type: model.PlannedTargetTypeOnce, StartDate: day(14), Target: model.TargetDefense},
		{Id: 2, Type: model.PlannedTargetTypeOnce, StartDate: day(15), Target: model.TargetDefense},
	}
	for i := uint(0); i < 5; i++ {
		targets = append(targets, model.PlannedTarget{Id: 10 + i, Type: model.PlannedTargetTypeOnce, StartDate: day(1), LastAppliedDate: &applied, Target: model.TargetDefense})
	}

	section := buildTargetPlanSection(targets, now, nil, "/panel/fraction/targets", false)
	if (len(section.Cards) != 2 || section.MoreLabel != "все цели") {
		t.Fatalf("cards=%d label=%q", len(section.Cards), section.MoreLabel)
	}

	targets = append(targets,
		model.PlannedTarget{Id: 3, Type: model.PlannedTargetTypeOnce, StartDate: day(16), Target: model.TargetDefense},
		model.PlannedTarget{Id: 4, Type: model.PlannedTargetTypeOnce, StartDate: day(17), Target: model.TargetDefense},
	)
	section = buildTargetPlanSection(targets, now, nil, "/panel/fraction/targets", false)
	if (section.MoreLabel != "ещё 1 цель") {
		t.Fatalf("label=%q", section.MoreLabel)
	}
}

func TestPluralRu(t *testing.T) {
	cases := map[int]string{
		0: "целей", 1: "цель", 2: "цели", 4: "цели", 5: "целей",
		11: "целей", 12: "целей", 14: "целей", 21: "цель", 22: "цели",
		25: "целей", 101: "цель", 111: "целей", 112: "целей", 122: "цели",
	}
	for n, want := range cases {
		if got := pluralRu(n, "цель", "цели", "целей"); (got != want) {
			t.Errorf("pluralRu(%d) = %q, want %q", n, got, want)
		}
	}
}
