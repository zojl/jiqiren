package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"jiqiren/bot/activity"
	"jiqiren/bot/audit"
	"jiqiren/bot/battletime"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/panel/auth"
	"jiqiren/bot/panel/templates"
	"jiqiren/bot/readiness"

	"github.com/go-chi/chi/v5"
)

var moscow = battletime.Moscow

const inactiveHiddenAfter = 30 * 24 * time.Hour

type squadMemberView struct {
	Name string
	VkId uint
	WayIcon string
	Stale bool
	Frozen bool
	CanFreeze bool
	CanThaw bool
	LastSeen string

	Level uint
	Practice uint
	Theory uint
	Cunning uint
	Wisdom uint
	Attack uint
	Defense uint

	Stamina uint
	StaminaLabel string
	StaminaClass string

	Money uint
	MoneyLabel string
	MoneyClass string

	TargetLabel string
	TargetClass string

	SleepAt string
	SleepWarning bool

	HasReport bool
	ReportSkipped bool
	ReportStamina uint
	ReportMoney string

	IsOverride bool
}

type squadHiddenMemberView struct {
	Name string
	VkId uint
	Info string
	IsOverride bool
}

type squadFormData struct {
	Action string
	Name string
	ShowCodeFields bool
}

type squadPageData struct {
	Id uint
	Name string
	Code string
	ChatName string
	ChatNameFull string
	CanUnbindChat bool
	TargetLabel string
	CurrentTargetIcon string
	TargetOptions []targetIconOption
	HasToken bool
	CanSetTarget bool
	CanRename bool
	CanSetToken bool
	CanViewSchedule bool
	CanManageMembers bool
	ShowBackLink bool
	Members []squadMemberView
	HiddenMembers []squadHiddenMemberView
	BattleSummary *battleSummaryView
	TargetPlan targetPlanSectionData
}

func SquadPage(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if (!permissions.CanViewSquad(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionViewSquad,
		fmt.Sprintf("просмотр отряда %s «%s»", squad.Code, squad.Name))

	allFractions, fractionsErr := repository.FindAllFractions()
	if (fractionsErr != nil) {
		http.Error(w, "Ошибка загрузки фракций", http.StatusInternalServerError)
		return
	}

	fraction := &model.Fraction{}
	for i := range allFractions {
		if (allFractions[i].Id == squad.FractionId) {
			fraction = &allFractions[i]
			break
		}
	}
	thresholds := readiness.ThresholdsFor(fraction)

	members, hiddenMembers, activeUserIds, membersErr := buildSquadMembers(squad, allFractions, thresholds)
	if (membersErr != nil) {
		http.Error(w, "Не удалось загрузить участников", http.StatusInternalServerError)
		return
	}

	// Best-effort: a battle summary that fails to build (e.g. no battles
	// yet) just doesn't show, it shouldn't break the rest of the page.
	battleSummary, _ := buildBattleSummary(squad, activeUserIds, time.Now(), thresholds)

	target := model.TargetNone
	if (squad.Target != nil) {
		target = *squad.Target
	}

	homeSquadId, isHome := permissions.HomeSquadId()

	chatName := squadChatLabel(squad)

	plannedTargets, plannedTargetsErr := repository.FindPlannedTargetsBySquadId(squad.Id)
	if (plannedTargetsErr != nil) {
		plannedTargets = nil
	}
	targetPlan := buildTargetPlanSection(plannedTargets, time.Now(), allFractions, "/panel/squads/"+squad.Code+"/targets", permissions.CanSetSquadTarget(squad.Id))

	templates.Render(w, r, "squad_page", squadPageData{
		Id: squad.Id,
		Name: squad.Name,
		Code: squad.Code,
		ChatName: truncateLabel(chatName, 18),
		ChatNameFull: chatName,
		CanUnbindChat: squad.ChatId != nil && permissions.CanRenameSquad(squad.Id),
		TargetLabel: targetLabel(allFractions, squad.Target),
		CurrentTargetIcon: targetIcon(allFractions, squad.Target),
		TargetOptions: buildTargetIconOptions(allFractions, squad.FractionId, target),
		HasToken: squad.TargetToken != "",
		CanSetTarget: permissions.CanSetSquadTarget(squad.Id),
		CanRename: permissions.CanRenameSquad(squad.Id),
		CanSetToken: permissions.CanSetSquadToken(squad.Id),
		CanViewSchedule: permissions.CanViewSchedule(squad.Id),
		CanManageMembers: permissions.CanManageMembers(squad.Id),
		ShowBackLink: !isHome || homeSquadId != squad.Id,
		Members: members,
		HiddenMembers: hiddenMembers,
		BattleSummary: battleSummary,
		TargetPlan: targetPlan,
	})
}

// buildSquadMembers derives the squad roster from each player's own most
// recently reported profile — there is no authoritative membership list.
// Effective squad is TeamId unless the player has a manual override
// (model.Profile.EffectiveSquadId), which always wins. Besides the main
// roster, it separately returns two kinds of "hidden" members whose
// natural TeamId is this squad: ones overridden elsewhere (reversible —
// shown so they can be brought back) and ones silent for a month (shown
// so it's clear where they went, not just silently dropped).
func buildSquadMembers(squad *model.Team, allFractions []model.Fraction, thresholds readiness.Thresholds) ([]squadMemberView, []squadHiddenMemberView, []uint, error) {
	profiles, err := repository.FindLatestProfilesForTeam(squad.Id)
	if (err != nil) {
		return nil, nil, nil, err
	}

	userIds := make([]uint, 0, len(profiles))
	for _, profile := range profiles {
		userIds = append(userIds, profile.UserId)
	}

	users, _ := repository.FindUsersByIds(userIds)
	vkIdByUserId := make(map[uint]uint, len(users))
	overrideByUserId := make(map[uint]*uint, len(users))
	frozenByUserId := make(map[uint]bool, len(users))
	thawedAtByUserId := make(map[uint]*time.Time, len(users))
	for _, user := range users {
		vkIdByUserId[user.Id] = user.VkId
		overrideByUserId[user.Id] = user.SquadOverrideId
		frozenByUserId[user.Id] = user.Frozen
		thawedAtByUserId[user.Id] = user.ThawedAt
	}

	// A failed lookup only means reports don't count towards activity —
	// profiles alone still drive the roster.
	lastReportByUserId, _ := repository.FindLatestReportDates(userIds)

	now := time.Now()
	nextBattle := battletime.Next(now)
	lastBattle := nextBattle.Add(-24 * time.Hour)
	sleepWarningStart := nextBattle.Add(-12 * time.Hour)

	lastBattleMsk := lastBattle.In(moscow)
	lastBattleDate := time.Date(lastBattleMsk.Year(), lastBattleMsk.Month(), lastBattleMsk.Day(), 0, 0, 0, 0, time.UTC)
	reportByUserId := make(map[uint]model.Report, len(profiles))
	if reports, reportsErr := repository.FindReportsByUserIdsAndDate(userIds, &lastBattleDate); (reportsErr == nil) {
		for _, report := range reports {
			// Guard against a report whose battle_date happens to match by
			// coincidence but whose message predates the battle itself.
			if (report.MessageDate.After(lastBattle)) {
				reportByUserId[report.UserId] = report
			}
		}
	}

	members := make([]squadMemberView, 0, len(profiles))
	hidden := make([]squadHiddenMemberView, 0)
	activeUserIds := make([]uint, 0, len(profiles))
	for _, profile := range profiles {
		override := overrideByUserId[profile.UserId]
		effectiveSquadId := profile.EffectiveSquadId(override)
		isEffective := effectiveSquadId != nil && *effectiveSquadId == squad.Id
		isNatural := profile.TeamId != nil && *profile.TeamId == squad.Id

		var lastReportAt *time.Time
		if last, ok := lastReportByUserId[profile.UserId]; (ok) {
			lastReportAt = &last
		}
		lastActive := activity.Last(profile.MessageDate, lastReportAt, thawedAtByUserId[profile.UserId])
		inactiveFor := now.Sub(lastActive)
		silentLong := inactiveFor > inactiveHiddenAfter

		if (!isEffective || silentLong) {
			if (!isNatural) {
				continue // neither naturally nor effectively this squad's — irrelevant
			}

			if (override != nil && *override != squad.Id) {
				hidden = append(hidden, squadHiddenMemberView{
					Name: profile.Username,
					VkId: vkIdByUserId[profile.UserId],
					Info: "перекинут в " + overrideSquadLabel(*override),
					IsOverride: true,
				})
			} else if (silentLong) {
				hidden = append(hidden, squadHiddenMemberView{
					Name: profile.Username,
					VkId: vkIdByUserId[profile.UserId],
					Info: fmt.Sprintf("не активен %d дн.", int(inactiveFor.Hours()/24)),
				})
			}

			continue
		}

		// A profile sent before the last battle says nothing about
		// readiness for the next one — grey out the battle-relevant
		// fields instead of showing a stale good/bad verdict.
		beforeLastBattle := profile.MessageDate.Before(lastBattle)

		staminaLabel := readiness.StaminaRating(profile.Stamina, thresholds)
		moneyLabel := readiness.MoneyRating(profile.Money, thresholds)
		staminaClass := ratingClass(staminaLabel)
		moneyClass := ratingClass(moneyLabel)
		targetClass := "rating-bad"
		if (readiness.TargetMatches(profile, squad, nil)) {
			targetClass = "rating-good"
		}

		if (beforeLastBattle) {
			staminaClass = "rating-stale"
			moneyClass = "rating-stale"
			targetClass = "rating-stale"
		}

		stale := activity.IsSilent(lastActive, now)
		frozen := frozenByUserId[profile.UserId]

		member := squadMemberView{
			Name: profile.Username,
			VkId: vkIdByUserId[profile.UserId],
			WayIcon: wayIcon(profile.Way),
			Stale: stale,
			Frozen: frozen,
			CanFreeze: !frozen && !stale,
			CanThaw: frozen || stale,
			LastSeen: formatMskMoment(profile.MessageDate, now),
			Level: profile.Level,
			Practice: profile.Practice,
			Theory: profile.Theory,
			Cunning: profile.Cunning,
			Wisdom: profile.Wisdom,
			Attack: profile.Practice*2 + profile.Cunning*3,
			Defense: profile.Theory*2 + profile.Wisdom*3,
			Stamina: profile.Stamina,
			StaminaLabel: staminaLabel,
			StaminaClass: staminaClass,
			Money: profile.Money,
			MoneyLabel: moneyLabel,
			MoneyClass: moneyClass,
			TargetLabel: playerTargetLabel(profile, allFractions, squad),
			TargetClass: targetClass,
			SleepAt: "—",
			IsOverride: !isNatural,
		}

		if (profile.SleepAt != nil) {
			member.SleepAt = formatMskMoment(*profile.SleepAt, now)
			member.SleepWarning = !profile.SleepAt.Before(sleepWarningStart) && !profile.SleepAt.After(nextBattle)
		}

		if report, hasReport := reportByUserId[profile.UserId]; (hasReport) {
			member.HasReport = true
			member.ReportSkipped = report.IsSkipped
			member.ReportStamina = report.Stamina
			member.ReportMoney = formatReportMoney(report)
		}

		members = append(members, member)
		activeUserIds = append(activeUserIds, profile.UserId)
	}

	sort.Slice(members, func(i, j int) bool { return members[i].Name < members[j].Name })
	sort.Slice(hidden, func(i, j int) bool { return hidden[i].Name < hidden[j].Name })

	return members, hidden, activeUserIds, nil
}

type battleSummaryView struct {
	BattleDate string
	ActiveCount int
	ParticipatedCount int
	IdealCount int
	AttackPower uint
	DefensePower uint
	StaminaSpent uint
	StaminaSpentAvg float64
	MoneyIncome uint
	MoneyTransaction uint
	MoneyLostAttack uint
	MoneyLostDefense uint
}

// buildBattleSummary rolls up the last battle across activeUserIds (the
// squad's current main roster) using each player's profile as it stood
// for that battle, not whatever they've since updated to — same window
// as the contest-points calculation.
func buildBattleSummary(squad *model.Team, activeUserIds []uint, now time.Time, thresholds readiness.Thresholds) (*battleSummaryView, error) {
	if (len(activeUserIds) == 0) {
		return nil, nil
	}

	lastBattle := battletime.Last(now)
	lastBattleMsk := lastBattle.In(moscow)
	lastBattleDate := time.Date(lastBattleMsk.Year(), lastBattleMsk.Month(), lastBattleMsk.Day(), 0, 0, 0, 0, time.UTC)

	battleProfiles, profilesErr := repository.FindProfilesByUserIdsForBattleDate(activeUserIds, lastBattleDate)
	if (profilesErr != nil) {
		return nil, profilesErr
	}

	battleProfileByUserId := make(map[uint]model.Profile, len(battleProfiles))
	for _, profile := range battleProfiles {
		battleProfileByUserId[profile.UserId] = profile
	}

	reports, reportsErr := repository.FindReportsByUserIdsAndDate(activeUserIds, &lastBattleDate)
	if (reportsErr != nil) {
		return nil, reportsErr
	}

	reportByUserId := make(map[uint]model.Report, len(reports))
	for _, report := range reports {
		if (report.MessageDate.After(lastBattle)) {
			reportByUserId[report.UserId] = report
		}
	}

	summary := &battleSummaryView{
		BattleDate: lastBattleMsk.Format("02.01.2006"),
		ActiveCount: len(activeUserIds),
	}

	var staminaSpentTotal uint
	staminaSampleCount := 0

	for _, userId := range activeUserIds {
		battleProfile, hasProfile := battleProfileByUserId[userId]
		if (hasProfile && readiness.IsIdeallyPrepared(battleProfile, squad, thresholds)) {
			summary.IdealCount++
		}

		report, participated := reportByUserId[userId]
		if (!participated) {
			continue
		}

		summary.ParticipatedCount++
		summary.MoneyIncome += report.RewardMoney
		summary.MoneyTransaction += report.TransactionMoney
		summary.MoneyLostAttack += report.AttackLostMoney
		summary.MoneyLostDefense += report.LostMoney

		// A skipped battle spent nothing and fought for no one, though its
		// report reads 0 stamina left.
		if (!hasProfile || report.IsSkipped) {
			continue
		}

		if (report.Stamina <= battleProfile.Stamina) {
			staminaSpentTotal += battleProfile.Stamina - report.Stamina
			staminaSampleCount++
		}

		if (report.IsAttack) {
			summary.AttackPower += (battleProfile.Practice*2 + battleProfile.Cunning*3) * battleProfile.Stamina
		} else {
			summary.DefensePower += (battleProfile.Theory*2 + battleProfile.Wisdom*3) * battleProfile.Stamina
		}
	}

	summary.StaminaSpent = staminaSpentTotal
	if (staminaSampleCount > 0) {
		summary.StaminaSpentAvg = float64(staminaSpentTotal) / float64(staminaSampleCount)
	}

	return summary, nil
}

func overrideSquadLabel(squadId uint) string {
	squad, err := repository.FindOneTeamById(squadId)
	if (err != nil) {
		return fmt.Sprintf("#%d", squadId)
	}

	return squad.Code + " " + squad.Name
}

// formatReportMoney renders the battle's money delta as labeled parts —
// income, intercepted-transaction bonus (or defense reward), loss from a
// breached defense, and loss from a failed attack — omitting whichever
// parts were zero.
func formatReportMoney(report model.Report) string {
	return formatMoneyParts(report.RewardMoney, report.TransactionMoney, report.LostMoney, report.AttackLostMoney, report.IsAttack)
}

// formatMskMoment omits the date only when it's today — otherwise "15:04"
// alone reads as "tonight"/"just now" even when the moment is far off.
func formatMskMoment(moment time.Time, now time.Time) string {
	sleepMsk := moment.In(moscow)
	nowMsk := now.In(moscow)
	if (sleepMsk.Year() == nowMsk.Year() && sleepMsk.YearDay() == nowMsk.YearDay()) {
		return sleepMsk.Format("15:04")
	}

	return sleepMsk.Format("02.01 15:04")
}

func ratingClass(label string) string {
	switch (label) {
	case "отлично", "хорошо":
		return "rating-good"
	case "приемлемо":
		return "rating-warn"
	default:
		return "rating-bad"
	}
}

func wayIcon(way uint) string {
	switch (way) {
	case 1:
		return "⬛"
	case 2:
		return "⬜"
	case 3:
		return "🔲"
	case 4:
		return "🔳"
	default:
		return ""
	}
}


// truncateLabel cuts label to at most max runes (not bytes — chat names
// are frequently Cyrillic), appending an ellipsis when it had to.
func truncateLabel(label string, max int) string {
	runes := []rune(label)
	if (len(runes) <= max) {
		return label
	}

	return string(runes[:max]) + "…"
}

// squadChatLabel falls back to the raw chat id when a chat is bound but
// its title wasn't captured (e.g. bound before this field existed).
func squadChatLabel(squad *model.Team) string {
	if (squad.ChatId == nil) {
		return ""
	}

	if (squad.ChatName != nil && *squad.ChatName != "") {
		return *squad.ChatName
	}

	return fmt.Sprintf("#%d", *squad.ChatId)
}

func playerTargetLabel(profile model.Profile, allFractions []model.Fraction, squad *model.Team) string {
	if (profile.TargetId == nil) {
		return "—"
	}

	if (*profile.TargetId == squad.FractionId) {
		return "🔐 защита"
	}

	for _, fraction := range allFractions {
		if (fraction.Id == *profile.TargetId) {
			return fraction.Icon + " " + fraction.Name
		}
	}

	return "?"
}

func NewSquadForm(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)
	if (!permissions.CanManageSquads()) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	templates.Render(w, r, "squad_form", squadFormData{Action: "/panel/squads", ShowCodeFields: true})
}

func CreateSquad(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)
	if (!permissions.CanManageSquads()) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	squad := model.Team{
		Name: r.FormValue("name"),
		Code: r.FormValue("code"),
		FractionId: permissions.FractionId(),
	}

	if chatIdRaw := r.FormValue("chat_id"); chatIdRaw != "" {
		if chatId, parseErr := strconv.ParseInt(chatIdRaw, 10, 64); parseErr == nil {
			squad.ChatId = &chatId
		}
	}

	if _, err := repository.FindOneTeamByCodeAndFraction(squad.Code, squad.FractionId); (err == nil) {
		http.Error(w, "Отряд с таким кодом уже есть", http.StatusConflict)
		return
	}

	if createErr := repository.CreateTeam(&squad); createErr != nil {
		http.Error(w, "Не удалось создать отряд", http.StatusInternalServerError)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionCreateSquad,
		fmt.Sprintf("создан отряд %s «%s»", squad.Code, squad.Name))
	http.Redirect(w, r, "/panel", http.StatusFound)
}

func RenameSquadForm(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if (!permissions.CanRenameSquad(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	templates.Render(w, r, "squad_form", squadFormData{
		Action: "/panel/squads/" + squad.Code + "/rename",
		Name: squad.Name,
	})
}

func RenameSquad(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if (!permissions.CanRenameSquad(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	oldName := squad.Name
	newName := r.FormValue("name")
	if renameErr := repository.RenameTeam(squad, newName); renameErr != nil {
		http.Error(w, "Не удалось переименовать отряд", http.StatusInternalServerError)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionRenameSquad,
		fmt.Sprintf("отряд %s: «%s» → «%s»", squad.Code, oldName, newName))
	http.Redirect(w, r, "/panel", http.StatusFound)
}

func UnbindSquadChat(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if (!permissions.CanRenameSquad(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	if unbindErr := repository.SetTeamChat(squad, nil, nil); (unbindErr != nil) {
		http.Error(w, "Не удалось отвязать чат", http.StatusInternalServerError)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionBindSquadChat,
		fmt.Sprintf("отряд %s: чат отвязан", squad.Code))
	http.Redirect(w, r, "/panel/squads/"+squad.Code, http.StatusFound)
}

// AddSquadMemberOverride pulls a player (by vk id) into this squad
// regardless of what their own profile reports, as long as they already
// have a profile on record in the same fraction — otherwise there's
// nothing to validate the move against.
func AddSquadMemberOverride(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if (!permissions.CanManageMembers(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	vkId, vkErr := strconv.ParseUint(strings.TrimSpace(r.FormValue("vk_id")), 10, 64)
	if (vkErr != nil) {
		http.Error(w, "Некорректный VK id", http.StatusBadRequest)
		return
	}

	// One answer for "no such player" and "another fraction's player", so
	// the form can't be used to find out who plays for whom.
	user := repository.FindOneUserByVkId(int(vkId))
	profile, profileErr := repository.FindLastProfileByVkId(uint(vkId))
	if (user == nil || profileErr != nil || profile.FractionId != squad.FractionId) {
		http.Error(w, errFractionPlayerNotFound.Error(), http.StatusNotFound)
		return
	}

	if setErr := repository.SetUserSquadOverride(user, &squad.Id); (setErr != nil) {
		http.Error(w, "Не удалось переопределить отряд", http.StatusInternalServerError)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionSetSquadOverride,
		fmt.Sprintf("vk%d → отряд %s", vkId, squad.Code))
	http.Redirect(w, r, "/panel/squads/"+squad.Code, http.StatusFound)
}

// RemoveSquadMemberOverride clears a player's override, restoring their
// profile-derived squad. Callable from either side of the move — the
// squad currently holding them via override, or their natural squad —
// but not from an unrelated third squad.
func RemoveSquadMemberOverride(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if (!permissions.CanManageMembers(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	vkId, vkErr := strconv.ParseUint(chi.URLParam(r, "vk_id"), 10, 64)
	if (vkErr != nil) {
		http.Error(w, "Некорректный VK id", http.StatusBadRequest)
		return
	}

	// An override onto this squad can always be taken off — even one left
	// over from before the player moved to another fraction.
	user := repository.FindOneUserByVkId(int(vkId))
	if (user == nil || user.SquadOverrideId == nil || *user.SquadOverrideId != squad.Id) {
		var memberErr error
		if user, memberErr = findSquadMember(uint(vkId), squad); (memberErr != nil) {
			http.Error(w, memberErr.Error(), http.StatusNotFound)
			return
		}
	}

	if setErr := repository.SetUserSquadOverride(user, nil); (setErr != nil) {
		http.Error(w, "Не удалось снять переопределение", http.StatusInternalServerError)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionClearSquadOverride,
		fmt.Sprintf("vk%d: снято переопределение (отряд %s)", vkId, squad.Code))
	http.Redirect(w, r, "/panel/squads/"+squad.Code, http.StatusFound)
}

// FreezeSquadMember excludes a player from the bot's missing-profile/
// report/sleep reminder pings ahead of them actually going silent — for
// an announced absence, say — without waiting out the natural staleness
// window. It clears the moment a fresh profile or report comes in (see
// storeParsedProfile / HandleReport), or by hand via ThawSquadMember.
func FreezeSquadMember(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if (!permissions.CanManageMembers(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	vkId, vkErr := strconv.ParseUint(chi.URLParam(r, "vk_id"), 10, 64)
	if (vkErr != nil) {
		http.Error(w, "Некорректный VK id", http.StatusBadRequest)
		return
	}

	user, memberErr := findSquadMember(uint(vkId), squad)
	if (memberErr != nil) {
		http.Error(w, memberErr.Error(), http.StatusNotFound)
		return
	}

	if setErr := repository.SetUserFrozen(user, true); (setErr != nil) {
		http.Error(w, "Не удалось заморозить игрока", http.StatusInternalServerError)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionFreezePlayer,
		fmt.Sprintf("vk%d: заморожен (отряд %s)", vkId, squad.Code))
	http.Redirect(w, r, "/panel/squads/"+squad.Code, http.StatusFound)
}

// ThawSquadMember takes the ❄️ off by hand — both a manual freeze and the
// natural one from a week without profiles or reports. The thaw itself
// counts as activity (activity.Last), so the player is pinged again for
// at least another week even if they still send nothing.
func ThawSquadMember(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if (!permissions.CanManageMembers(squad.Id)) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	vkId, vkErr := strconv.ParseUint(chi.URLParam(r, "vk_id"), 10, 64)
	if (vkErr != nil) {
		http.Error(w, "Некорректный VK id", http.StatusBadRequest)
		return
	}

	user, memberErr := findSquadMember(uint(vkId), squad)
	if (memberErr != nil) {
		http.Error(w, memberErr.Error(), http.StatusNotFound)
		return
	}

	if thawErr := repository.ThawUser(user, time.Now()); (thawErr != nil) {
		http.Error(w, "Не удалось разморозить игрока", http.StatusInternalServerError)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionThawPlayer,
		fmt.Sprintf("vk%d: разморожен (отряд %s)", vkId, squad.Code))
	http.Redirect(w, r, "/panel/squads/"+squad.Code, http.StatusFound)
}

func DeleteSquad(w http.ResponseWriter, r *http.Request) {
	permissions := auth.PermissionsFromRequest(r)
	if (!permissions.CanManageSquads()) {
		http.Error(w, "Access denied / 访问被拒绝", http.StatusForbidden)
		return
	}

	squad, squadErr := repository.FindOneTeamByCodeAndFraction(chi.URLParam(r, "code"), permissions.FractionId())
	if (squadErr != nil) {
		http.Error(w, "Отряд не найден", http.StatusNotFound)
		return
	}

	if deleteErr := repository.DeleteTeam(squad.Id); deleteErr != nil {
		http.Error(w, "Не удалось удалить отряд", http.StatusInternalServerError)
		return
	}

	audit.Record(permissions.FractionId(), permissions.ManagerId(), model.AuditActionDeleteSquad,
		fmt.Sprintf("удалён отряд %s «%s»", squad.Code, squad.Name))
	http.Redirect(w, r, "/panel", http.StatusFound)
}

var errFractionPlayerNotFound = errors.New("Игрок не найден в вашей фракции — у него должен быть хотя бы один присланный профиль")
var errSquadMemberNotFound = errors.New("Игрок не найден в этом отряде")

// findSquadMember resolves a VK id to a player of squad: one whose latest
// profile is from the squad's fraction and who counts in the squad either
// by that profile or by an override. Anyone else — another fraction's
// player, another squad's, a VK id nobody uses — gets the same error, so
// the member actions can neither touch nor probe players they don't
// manage.
func findSquadMember(vkId uint, squad *model.Team) (*model.User, error) {
	user := repository.FindOneUserByVkId(int(vkId))
	if (user == nil) {
		return nil, errSquadMemberNotFound
	}

	profile, err := repository.FindLastProfileByVkId(vkId)
	if (err != nil || !countsInSquad(*profile, user.SquadOverrideId, squad)) {
		return nil, errSquadMemberNotFound
	}

	return user, nil
}

// countsInSquad: the player whose latest profile this is belongs to squad
// — by the profile or by an override — and is in the squad's fraction.
func countsInSquad(profile model.Profile, overrideSquadId *uint, squad *model.Team) bool {
	if (profile.FractionId != squad.FractionId) {
		return false
	}

	isNatural := profile.TeamId != nil && *profile.TeamId == squad.Id
	isOverride := overrideSquadId != nil && *overrideSquadId == squad.Id

	return isNatural || isOverride
}
