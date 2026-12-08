package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"jiqiren/bot/battletime"
	"jiqiren/bot/database/model"
	"jiqiren/bot/panel/templates"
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

func TestPlannedTargetScopeLabel(t *testing.T) {
	fractions := []model.Fraction{{Id: 1, Icon: "🦊", Name: "Лисы"}, {Id: 2, Icon: "🐺", Name: "Волки"}}

	if got := plannedTargetScopeLabel(&model.Team{Code: "A1", Name: "Альфа"}, fractions, 2); (got != "отряд A1 Альфа") {
		t.Fatalf("squad: %q", got)
	}
	if got := plannedTargetScopeLabel(nil, fractions, 2); (got != "команда 🐺 Волки") {
		t.Fatalf("fraction: %q", got)
	}
	if got := plannedTargetScopeLabel(nil, fractions, 9); (got != "команда") {
		t.Fatalf("unknown fraction: %q", got)
	}
}

func TestPlannedTargetPopupFragment(t *testing.T) {
	recorder := httptest.NewRecorder()
	templates.RenderFragment(recorder, "target_plan_form_popup", plannedTargetFormData{
		Action:     "/panel/squads/A1/targets",
		ScopeLabel: "отряд A1 Альфа",
		IsSquad:    true,
		TypeOnce:   true,
	})

	body := recorder.Body.String()
	for _, want := range []string{"отряд A1 Альфа", `action="/panel/squads/A1/targets"`, `name="message"`, "popup-dismiss"} {
		if (!strings.Contains(body, want)) {
			t.Errorf("fragment lacks %q", want)
		}
	}
	if (strings.Contains(body, "<html") || strings.Contains(body, "← назад")) {
		t.Error("fragment must not carry the layout or the back link")
	}
}
