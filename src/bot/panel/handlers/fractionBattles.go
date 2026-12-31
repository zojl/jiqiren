package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"jiqiren/bot/battlearchive"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/auth"
	"jiqiren/bot/panel/templates"

	"github.com/go-chi/chi/v5"
)

const fractionBattlesPath = "/panel/fraction/battles"

type fractionBattleDayView struct {
	battleArchiveRowView
	// Targets is each squad's target in one line: "YX 🔐 · AB 🟥".
	Targets string
}

type fractionBattlesData struct {
	Month     string
	Days      []fractionBattleDayView
	OlderHref string
	NewerHref string
}

type fractionBattleSquadView struct {
	Code           string
	Name           string
	Href           string
	Target         string
	Summary        battlearchive.Summary
	AttackCount    int
	AttackSuccess  int
	DefenseCount   int
	DefenseSuccess int
}

type fractionBattleDayData struct {
	Date      string
	MonthHref string
	Squads    []fractionBattleSquadView
	Total     battlearchive.Details
}

// FractionBattles lists the fraction's battles by day for a month — every
// squad's snapshot of that day summed up, with the squads' targets.
func FractionBattles(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)
	if (!permissions.CanViewFraction()) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	now := time.Now()
	month := battleArchiveMonth(r.URL.Query().Get("month"), now)
	nextMonth := month.AddDate(0, 1, 0)

	snapshots, err := repository.FindFractionBattleSnapshotsInRange(permissions.FractionId(), month, nextMonth)
	if (err != nil) {
		http.Error(w, "Не удалось загрузить битвы", http.StatusInternalServerError)
		return
	}

	allFractions, fractionsErr := repository.FindAllFractions()
	if (fractionsErr != nil) {
		http.Error(w, "Ошибка загрузки фракций", http.StatusInternalServerError)
		return
	}

	squadById := fractionSquadsById(permissions.FractionId())
	days := groupFractionBattleDays(snapshots, func(squadId uint, target uint) string {
		return squadCode(squadById, squadId) + " " + targetIcon(allFractions, &target)
	})

	data := fractionBattlesData{
		Month:     monthLabel(month),
		Days:      days,
		OlderHref: fractionBattlesPath + "?month=" + month.AddDate(0, -1, 0).Format(battleMonthFormat),
	}
	if (month.Before(battleArchiveMonth("", now))) {
		data.NewerHref = fractionBattlesPath + "?month=" + nextMonth.Format(battleMonthFormat)
	}

	templates.Render(w, r, "fraction_battles", data)
}

// groupFractionBattleDays folds snapshots (newest day first, as the
// repository returns them) into one row per day.
func groupFractionBattleDays(snapshots []model.BattleSnapshot, targetLabel func(squadId uint, target uint) string) []fractionBattleDayView {
	days := make([]fractionBattleDayView, 0)
	var summaries []battlearchive.Summary
	var targets []string
	var current time.Time

	flush := func() {
		if (len(summaries) == 0) {
			return
		}
		total := battlearchive.Total(summaries)
		days = append(days, fractionBattleDayView{
			battleArchiveRowView: summaryRow(total, current, fractionBattlesPath+"/"+current.Format(dateOnlyFormat), ""),
			Targets:              strings.Join(targets, " · "),
		})
		summaries = nil
		targets = nil
	}

	for _, snapshot := range snapshots {
		var summary battlearchive.Summary
		if (json.Unmarshal([]byte(snapshot.Summary), &summary) != nil) {
			continue
		}

		if (!snapshot.BattleDate.Equal(current)) {
			flush()
			current = snapshot.BattleDate
		}

		summaries = append(summaries, summary)
		targets = append(targets, targetLabel(snapshot.SquadId, summary.Target))
	}
	flush()

	return days
}

// FractionBattleDay is one battle across the fraction: the totals, then a
// line per squad.
func FractionBattleDay(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)
	if (!permissions.CanViewFraction()) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	battleDate, dateErr := time.Parse(dateOnlyFormat, chi.URLParam(r, "date"))
	if (dateErr != nil) {
		http.Error(w, "Некорректная дата", http.StatusBadRequest)
		return
	}

	snapshots, err := repository.FindFractionBattleSnapshots(permissions.FractionId(), battleDate)
	if (err != nil) {
		http.Error(w, "Не удалось загрузить битву", http.StatusInternalServerError)
		return
	}
	if (len(snapshots) == 0) {
		http.Error(w, "Битва не найдена", http.StatusNotFound)
		return
	}

	allFractions, fractionsErr := repository.FindAllFractions()
	if (fractionsErr != nil) {
		http.Error(w, "Ошибка загрузки фракций", http.StatusInternalServerError)
		return
	}

	squadById := fractionSquadsById(permissions.FractionId())
	squads := make([]fractionBattleSquadView, 0, len(snapshots))
	all := make([]battlearchive.Details, 0, len(snapshots))
	for _, snapshot := range snapshots {
		var details battlearchive.Details
		if (json.Unmarshal([]byte(snapshot.Details), &details) != nil) {
			continue
		}
		all = append(all, details)

		view := fractionBattleSquadView{
			Code:           squadCode(squadById, snapshot.SquadId),
			Target:         targetLabel(allFractions, &details.Summary.Target),
			Summary:        details.Summary,
			AttackCount:    details.AttackCount,
			AttackSuccess:  details.AttackSuccess,
			DefenseCount:   details.DefenseCount,
			DefenseSuccess: details.DefenseSuccess,
		}
		if squad, ok := squadById[snapshot.SquadId]; (ok) {
			view.Name = squad.Name
			if (permissions.CanViewSquad(squad.Id)) {
				view.Href = "/panel/squads/" + squad.Code + "/battles/" + battleDate.Format(dateOnlyFormat)
			}
		}
		squads = append(squads, view)
	}

	templates.Render(w, r, "fraction_battle_day", fractionBattleDayData{
		Date:      battleDate.Format("02.01.2006"),
		MonthHref: fractionBattlesPath + "?month=" + battleDate.Format(battleMonthFormat),
		Squads:    squads,
		Total:     battlearchive.TotalDetails(all),
	})
}

// fractionSquadsById includes deleted squads — their old battles still
// need a name.
func fractionSquadsById(fractionId uint) map[uint]model.Team {
	squads, _ := repository.FindTeamsByFractionId(fractionId)
	byId := make(map[uint]model.Team, len(squads))
	for _, squad := range squads {
		byId[squad.Id] = squad
	}

	return byId
}

func squadCode(squadById map[uint]model.Team, squadId uint) string {
	if squad, ok := squadById[squadId]; (ok) {
		return squad.Code
	}

	return fmt.Sprintf("#%d", squadId)
}

// summaryRow is the shared list row of both battle lists; target is the
// already formatted label, empty for the fraction (squads differ).
func summaryRow(summary battlearchive.Summary, battleDate time.Time, href string, target string) battleArchiveRowView {
	return battleArchiveRowView{
		Date:               battleDate.Format("02.01"),
		Href:               href,
		Target:             target,
		Reported:           summary.Reported,
		Ready:              summary.Ready,
		Roster:             summary.Roster,
		Attack:             summary.AttackPower,
		Defense:            summary.DefensePower,
		Income:             summary.Income(),
		Transaction:        summary.TransactionAttack,
		TransactionDefense: summary.TransactionDefense,
		Lost:               summary.Lost(),
		Stamina:            summary.StaminaSpent,
	}
}
