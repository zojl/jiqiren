package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"jiqiren/bot/battlearchive"
	"jiqiren/bot/battletime"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/auth"
	"jiqiren/bot/panel/templates"

	"github.com/go-chi/chi/v5"
)

const battleMonthFormat = "2006-01"

var monthNames = [...]string{"январь", "февраль", "март", "апрель", "май", "июнь", "июль", "август", "сентябрь", "октябрь", "ноябрь", "декабрь"}

type battleArchiveRowView struct {
	Date        string
	Href        string
	Target      string
	Reported    int
	Ready       int
	Roster      int
	Attack      uint
	Defense     uint
	Income      uint
	Transaction uint
	TransactionDefense uint
	Lost        uint
	Stamina     uint
}

type battleArchiveData struct {
	SquadCode string
	SquadName string
	Month     string
	Rows      []battleArchiveRowView
	OlderHref string
	NewerHref string
}

type battlePlayerView struct {
	Name        string
	VkId        uint
	WayIcon     string
	Level       uint
	HasProfile  bool
	Attack      uint
	Defense     uint
	Stamina     uint
	Money       uint
	TargetLabel string
	TargetClass string
	Ready       bool
	HasReport   bool
	Skipped     bool
	Role        string
	Result      string
	ResultClass string
	StaminaLeft uint
	ReportMoney string
}

type battleDetailsData struct {
	SquadCode string
	SquadName string
	Date      string
	Target    string
	MonthHref string
	Summary   battlearchive.Summary
	Details   battlearchive.Details
	Players   []battlePlayerView
}

// battleArchiveMonth picks the month to list: ?month=YYYY-MM, else the
// month of the last battle. Returned as the UTC-midnight first day, same
// representation as BattleSnapshot.BattleDate.
func battleArchiveMonth(raw string, now time.Time) time.Time {
	if parsed, err := time.Parse(battleMonthFormat, raw); (err == nil) {
		return parsed
	}

	last := battletime.Today(battletime.Last(now))
	return time.Date(last.Year(), last.Month(), 1, 0, 0, 0, 0, time.UTC)
}

func monthLabel(month time.Time) string {
	return fmt.Sprintf("%s %d", monthNames[month.Month()-1], month.Year())
}

func BattleArchive(w http.ResponseWriter, r *http.Request) {
	squad, ok := squadForBattleArchive(w, r)
	if (!ok) {
		return
	}

	now := time.Now()
	month := battleArchiveMonth(r.URL.Query().Get("month"), now)
	nextMonth := month.AddDate(0, 1, 0)

	snapshots, err := repository.FindBattleSnapshotsInRange(squad.Id, month, nextMonth)
	if (err != nil) {
		http.Error(w, "Не удалось загрузить битвы", http.StatusInternalServerError)
		return
	}

	allFractions, fractionsErr := repository.FindAllFractions()
	if (fractionsErr != nil) {
		http.Error(w, "Ошибка загрузки фракций", http.StatusInternalServerError)
		return
	}

	basePath := "/panel/squads/" + squad.Code + "/battles"
	rows := make([]battleArchiveRowView, 0, len(snapshots))
	for _, snapshot := range snapshots {
		var summary battlearchive.Summary
		if (json.Unmarshal([]byte(snapshot.Summary), &summary) != nil) {
			continue
		}

		rows = append(rows, summaryRow(summary, snapshot.BattleDate,
			basePath+"/"+snapshot.BattleDate.Format(dateOnlyFormat), targetLabel(allFractions, &summary.Target)))
	}

	data := battleArchiveData{
		SquadCode: squad.Code,
		SquadName: squad.Name,
		Month:     monthLabel(month),
		Rows:      rows,
		OlderHref: basePath + "?month=" + month.AddDate(0, -1, 0).Format(battleMonthFormat),
	}
	if (month.Before(battleArchiveMonth("", now))) {
		data.NewerHref = basePath + "?month=" + nextMonth.Format(battleMonthFormat)
	}

	templates.Render(w, r, "battle_archive", data)
}

func BattleDetails(w http.ResponseWriter, r *http.Request) {
	squad, ok := squadForBattleArchive(w, r)
	if (!ok) {
		return
	}

	battleDate, dateErr := time.Parse(dateOnlyFormat, chi.URLParam(r, "date"))
	if (dateErr != nil) {
		http.Error(w, "Некорректная дата", http.StatusBadRequest)
		return
	}

	snapshot, err := repository.FindBattleSnapshot(squad.Id, battleDate)
	if (err != nil) {
		http.Error(w, "Не удалось загрузить битву", http.StatusInternalServerError)
		return
	}
	if (snapshot == nil) {
		http.Error(w, "Битва не найдена", http.StatusNotFound)
		return
	}

	var details battlearchive.Details
	if (json.Unmarshal([]byte(snapshot.Details), &details) != nil) {
		http.Error(w, "Снимок битвы повреждён", http.StatusInternalServerError)
		return
	}

	allFractions, fractionsErr := repository.FindAllFractions()
	if (fractionsErr != nil) {
		http.Error(w, "Ошибка загрузки фракций", http.StatusInternalServerError)
		return
	}

	players := make([]battlePlayerView, 0, len(details.Players))
	for _, player := range details.Players {
		players = append(players, buildBattlePlayerView(player, squad, allFractions))
	}

	templates.Render(w, r, "battle_details", battleDetailsData{
		SquadCode: squad.Code,
		SquadName: squad.Name,
		Date:      battleDate.Format("02.01.2006"),
		Target:    targetLabel(allFractions, &details.Summary.Target),
		MonthHref: "/panel/squads/" + squad.Code + "/battles?month=" + battleDate.Format(battleMonthFormat),
		Summary:   details.Summary,
		Details:   details,
		Players:   players,
	})
}

func squadForBattleArchive(w http.ResponseWriter, r *http.Request) (*model.Team, bool) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return nil, false
	}

	if (!permissions.CanViewSquad(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return nil, false
	}

	return squad, true
}

func buildBattlePlayerView(player battlearchive.Player, squad *model.Team, allFractions []model.Fraction) battlePlayerView {
	view := battlePlayerView{
		Name:       player.Name,
		VkId:       player.VkId,
		HasProfile: player.HasProfile,
		Ready:      player.Ready,
		HasReport:  player.HasReport,
	}

	if (player.HasProfile) {
		view.WayIcon = wayIcon(player.Way)
		view.Level = player.Level
		view.Attack = player.Attack()
		view.Defense = player.Defense()
		view.Stamina = player.Stamina
		view.Money = player.Money
		view.TargetLabel = playerTargetLabel(model.Profile{TargetId: player.TargetId}, allFractions, squad)
		view.TargetClass = "rating-bad"
		if (player.TargetOk) {
			view.TargetClass = "rating-good"
		}
	}

	if (player.HasReport) {
		view.Skipped = player.IsSkipped
		view.StaminaLeft = player.StaminaLeft
		view.ReportMoney = formatMoneyParts(player.RewardMoney, player.TransactionMoney, player.LostMoney, player.AttackLostMoney, player.IsAttack)
		view.Role, view.Result, view.ResultClass = battleOutcome(player)
	}

	return view
}

func battleOutcome(player battlearchive.Player) (string, string, string) {
	if (player.IsSkipped) {
		return "—", "пропустил", "rating-stale"
	}

	role := "🛡️"
	if (player.IsAttack) {
		role = "⚔️"
	}

	if (player.IsSuccess) {
		return role, "успех", "rating-good"
	}

	return role, "провал", "rating-bad"
}

// formatMoneyParts is formatReportMoney for a stored player line, naming
// a defender's TransactionMoney for what it is — the defense reward.
func formatMoneyParts(reward uint, transaction uint, lost uint, attackLost uint, isAttack bool) string {
	parts := make([]string, 0, 4)
	if (reward > 0) {
		parts = append(parts, fmt.Sprintf("доход +%d", reward))
	}
	if (transaction > 0) {
		label := "транза"
		if (!isAttack) {
			label = "транза деф"
		}
		parts = append(parts, fmt.Sprintf("%s +%d", label, transaction))
	}
	if (lost > 0) {
		parts = append(parts, fmt.Sprintf("пробив -%d", lost))
	}
	if (attackLost > 0) {
		parts = append(parts, fmt.Sprintf("атака -%d", attackLost))
	}

	if (len(parts) == 0) {
		return "0"
	}

	return strings.Join(parts, ", ")
}
