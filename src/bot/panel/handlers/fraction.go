package handlers

import (
	"net/http"
	"time"

	"jiqiren/bot/audit"
	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/auth"
	"jiqiren/bot/panel/templates"
	"jiqiren/bot/readiness"
)

type fractionPageData struct {
	Name               string
	Icon               string
	CurrentTargetIcon  string
	TargetOptions      []targetIconOption
	CanSetTarget       bool
	HasToken           bool
	CanSetToken        bool
	Message            string
	CanSetMessage       bool

	StaminaVerySevere  uint
	StaminaSevere      uint
	StaminaRecommended uint
	MoneyRecommended   uint
	MoneySevere        uint
	MoneyVerySevere    uint
	CanSetSettings     bool

	TargetPlan targetPlanSectionData

	CasinoActivities   []casinoActivityOption
	CanSetCasinoActivity bool
}

type casinoActivityOption struct {
	Value    string
	Label    string
	Selected bool
}

// casinoActivityOptions: the choice of the activity the fraction gets
// double casino money for, "нет" first.
func casinoActivityOptions(selected string) []casinoActivityOption {
	options := []casinoActivityOption{
		{Value: "", Label: "нет"},
		{Value: string(casino.ActivityWork), Label: "💼 работа"},
		{Value: string(casino.ActivityWalk), Label: "🚶 прогулка"},
		{Value: casino.DoubleByWay, Label: "🎩 по пути"},
		{Value: casino.DoubleRandom, Label: "🎲 рандом"},
	}
	for i := range options {
		options[i].Selected = options[i].Value == selected
	}

	return options
}

// FractionPage is "Команда" — the fraction-wide counterpart of a squad
// page, deliberately minimal: target, token and the team message, with
// none of a squad's battle/member/schedule concerns.
func FractionPage(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)
	if (!permissions.CanViewFraction()) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	fraction, err := repository.FindOneFractionById(permissions.FractionId())
	if (err != nil) {
		http.Error(w, "Фракция не найдена", http.StatusInternalServerError)
		return
	}

	allFractions, allErr := repository.FindAllFractions()
	if (allErr != nil) {
		http.Error(w, "Ошибка загрузки фракций", http.StatusInternalServerError)
		return
	}

	target := model.TargetNone
	if (fraction.Target != nil) {
		target = *fraction.Target
	}

	thresholds := readiness.ThresholdsFor(fraction)

	plannedTargets, plannedTargetsErr := repository.FindPlannedTargetsByFractionId(fraction.Id)
	if (plannedTargetsErr != nil) {
		plannedTargets = nil
	}
	targetPlan := buildTargetPlanSection(plannedTargets, time.Now(), allFractions, "/panel/fraction/targets", permissions.CanSetFractionTarget())

	templates.Render(w, r, "fraction_page", fractionPageData{
		Name:              fraction.Name,
		Icon:              fraction.Icon,
		CurrentTargetIcon: targetIcon(allFractions, fraction.Target),
		TargetOptions:     buildTargetIconOptions(allFractions, fraction.Id, target),
		CanSetTarget:      permissions.CanSetFractionTarget(),
		HasToken:          fraction.TargetToken != "",
		CanSetToken:       permissions.CanSetFractionToken(),
		Message:           fraction.Message,
		CanSetMessage:     permissions.CanSetFractionMessage(),

		StaminaVerySevere:  thresholds.StaminaVerySevere,
		StaminaSevere:      thresholds.StaminaSevere,
		StaminaRecommended: thresholds.StaminaRecommended,
		MoneyRecommended:   thresholds.MoneyRecommended,
		MoneySevere:        thresholds.MoneySevere,
		MoneyVerySevere:    thresholds.MoneyVerySevere,
		CanSetSettings:     permissions.CanSetFractionSettings(),

		TargetPlan: targetPlan,

		CasinoActivities:     casinoActivityOptions(fraction.CasinoDoubledActivity),
		CanSetCasinoActivity: permissions.CanSetFractionSettings(),
	})
}

// SetFractionCasinoActivity picks the activity the fraction's players get
// double casino money for.
func SetFractionCasinoActivity(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)
	if (!permissions.CanSetFractionSettings()) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	activity := r.FormValue("activity")
	if (!casino.ValidDoublingRule(activity)) {
		http.Error(w, "Неизвестная активность", http.StatusBadRequest)
		return
	}

	fraction, err := repository.FindOneFractionById(permissions.FractionId())
	if (err != nil) {
		http.Error(w, "Фракция не найдена", http.StatusInternalServerError)
		return
	}

	if setErr := repository.SetFractionCasinoActivity(fraction, activity); (setErr != nil) {
		http.Error(w, "Не удалось сохранить", http.StatusInternalServerError)
		return
	}

	label := "нет"
	for _, option := range casinoActivityOptions(activity) {
		if (option.Selected) {
			label = option.Label
		}
	}
	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionSetCasinoActivity, "×2 в казино: "+label)
	http.Redirect(w, r, "/panel/fraction", http.StatusFound)
}
