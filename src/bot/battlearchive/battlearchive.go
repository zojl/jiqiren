// Package battlearchive builds the per-squad battle snapshot kept in
// model.BattleSnapshot: a small Summary for the month list and the full
// Details for a single battle's page. It's pure — callers load the
// profiles and reports — so the scheduler, which writes snapshots, and
// tests share the exact same math.
package battlearchive

import (
	"sort"
	"time"

	"jiqiren/bot/database/model"
	"jiqiren/bot/readiness"
)

// Summary is the list row: everything the battles table shows for one
// battle, and nothing more.
type Summary struct {
	// Target is the squad's directive at the battle (model.TargetNone,
	// model.TargetDefense or a fraction id).
	Target uint `json:"target"`
	// Roster counts the squad's members outside the ❄️ at the battle;
	// Reported and Ready count among them.
	Roster   int `json:"roster"`
	Reported int `json:"reported"`
	Ready    int `json:"ready"`
	// AttackPower and DefensePower are ⚔️/🛡️ multiplied by the stamina
	// each player went in with, summed over those who reported in that
	// role.
	AttackPower        uint `json:"attackPower"`
	DefensePower       uint `json:"defensePower"`
	IncomeAttack       uint `json:"incomeAttack"`
	IncomeDefense      uint `json:"incomeDefense"`
	TransactionAttack  uint `json:"transactionAttack"`
	TransactionDefense uint `json:"transactionDefense"`
	LostAttack         uint `json:"lostAttack"`
	LostDefense        uint `json:"lostDefense"`
	// StaminaSpent is profile stamina minus what the report says was left,
	// over those who fought — a skipped battle spends nothing, even though
	// its report shows 0 left.
	StaminaSpent uint `json:"staminaSpent"`
}

func (summary Summary) Income() uint {
	return summary.IncomeAttack + summary.IncomeDefense
}

func (summary Summary) Lost() uint {
	return summary.LostAttack + summary.LostDefense
}

// Player is one roster member's line: their profile as it stood for the
// battle and their report of it, either of which may be missing.
type Player struct {
	UserId uint   `json:"userId"`
	VkId   uint   `json:"vkId"`
	Name   string `json:"name"`

	HasProfile bool  `json:"hasProfile"`
	Way        uint  `json:"way,omitempty"`
	Level      uint  `json:"level,omitempty"`
	Practice   uint  `json:"practice,omitempty"`
	Theory     uint  `json:"theory,omitempty"`
	Cunning    uint  `json:"cunning,omitempty"`
	Wisdom     uint  `json:"wisdom,omitempty"`
	Stamina    uint  `json:"stamina,omitempty"`
	Money      uint  `json:"money,omitempty"`
	TargetId   *uint `json:"targetId,omitempty"`
	TargetOk   bool  `json:"targetOk,omitempty"`
	Ready      bool  `json:"ready,omitempty"`

	HasReport             bool    `json:"hasReport"`
	IsSkipped             bool    `json:"isSkipped,omitempty"`
	IsAttack              bool    `json:"isAttack,omitempty"`
	IsSuccess             bool    `json:"isSuccess,omitempty"`
	StaminaLeft           uint    `json:"staminaLeft,omitempty"`
	RewardMoney           uint    `json:"rewardMoney,omitempty"`
	RewardExperience      uint    `json:"rewardExperience,omitempty"`
	RewardVkc             float64 `json:"rewardVkc,omitempty"`
	TransactionMoney      uint    `json:"transactionMoney,omitempty"`
	TransactionExperience uint    `json:"transactionExperience,omitempty"`
	LostMoney             uint    `json:"lostMoney,omitempty"`
	AttackLostMoney       uint    `json:"attackLostMoney,omitempty"`
}

func (player Player) Attack() uint {
	return player.Practice*2 + player.Cunning*3
}

func (player Player) Defense() uint {
	return player.Theory*2 + player.Wisdom*3
}

// Details is the full battle page. Summary is repeated in it so the page
// never needs the small object.
type Details struct {
	Summary         Summary  `json:"summary"`
	AttackCount     int      `json:"attackCount"`
	AttackSuccess   int      `json:"attackSuccess"`
	DefenseCount    int      `json:"defenseCount"`
	DefenseSuccess  int      `json:"defenseSuccess"`
	SkippedCount    int      `json:"skippedCount"`
	StaminaSpentAvg float64  `json:"staminaSpentAvg"`
	// StaminaSamples counts the players Summary.StaminaSpent was measured
	// on, so
	// several squads' averages can be combined.
	StaminaSamples int `json:"staminaSamples"`
	Experience      uint     `json:"experience"`
	Vkc             float64  `json:"vkc"`
	Players         []Player `json:"players"`
}

// Member is a roster entry: who was in the squad, outside the ❄️, when the
// snapshot was first taken. Later refreshes reuse the same roster.
type Member struct {
	UserId uint
	VkId   uint
	Name   string
}

type Input struct {
	// Squad's Target must be the one in effect at the battle (see
	// Summary.Target) — it decides TargetOk and Ready.
	Squad      model.Team
	Battle     time.Time
	Roster     []Member
	Profiles   []model.Profile
	Reports    []model.Report
	Thresholds readiness.Thresholds
}

// Build rolls the battle up. A report only counts if it was sent after the
// battle itself — same guard as the squad page, against a battle_date that
// matches by coincidence.
func Build(in Input) (Summary, Details) {
	profileByUserId := make(map[uint]model.Profile, len(in.Profiles))
	for _, profile := range in.Profiles {
		profileByUserId[profile.UserId] = profile
	}

	reportByUserId := make(map[uint]model.Report, len(in.Reports))
	for _, report := range in.Reports {
		if (report.MessageDate.After(in.Battle)) {
			reportByUserId[report.UserId] = report
		}
	}

	summary := Summary{Roster: len(in.Roster)}
	if (in.Squad.Target != nil) {
		summary.Target = *in.Squad.Target
	}

	details := Details{Players: make([]Player, 0, len(in.Roster))}
	staminaSamples := 0

	for _, member := range in.Roster {
		player := Player{UserId: member.UserId, VkId: member.VkId, Name: member.Name}

		profile, hasProfile := profileByUserId[member.UserId]
		if (hasProfile) {
			player.HasProfile = true
			player.Name = profile.Username
			player.Way = profile.Way
			player.Level = profile.Level
			player.Practice = profile.Practice
			player.Theory = profile.Theory
			player.Cunning = profile.Cunning
			player.Wisdom = profile.Wisdom
			player.Stamina = profile.Stamina
			player.Money = profile.Money
			player.TargetId = profile.TargetId
			player.TargetOk = profile.TargetId != nil && readiness.TargetMatches(profile, &in.Squad, nil)
			player.Ready = readiness.IsIdeallyPrepared(profile, &in.Squad, in.Thresholds)
			if (player.Ready) {
				summary.Ready++
			}
		}

		report, hasReport := reportByUserId[member.UserId]
		if (hasReport) {
			player.HasReport = true
			player.IsSkipped = report.IsSkipped
			player.IsAttack = report.IsAttack
			player.IsSuccess = report.IsSuccess
			player.StaminaLeft = report.Stamina
			player.RewardMoney = report.RewardMoney
			player.RewardExperience = report.RewardExperience
			player.RewardVkc = report.RewardVkc
			player.TransactionMoney = report.TransactionMoney
			player.TransactionExperience = report.TransactionExperience
			player.LostMoney = report.LostMoney
			player.AttackLostMoney = report.AttackLostMoney

			summary.Reported++
			addReport(&summary, &details, player)

			if (hasProfile && !report.IsSkipped && report.Stamina <= profile.Stamina) {
				summary.StaminaSpent += profile.Stamina - report.Stamina
				staminaSamples++
			}

			if (hasProfile && !report.IsSkipped) {
				if (report.IsAttack) {
					summary.AttackPower += player.Attack() * profile.Stamina
				} else {
					summary.DefensePower += player.Defense() * profile.Stamina
				}
			}
		}

		details.Players = append(details.Players, player)
	}

	details.StaminaSamples = staminaSamples
	if (staminaSamples > 0) {
		details.StaminaSpentAvg = float64(summary.StaminaSpent) / float64(staminaSamples)
	}

	sort.SliceStable(details.Players, func(i, j int) bool { return details.Players[i].Name < details.Players[j].Name })

	details.Summary = summary
	return summary, details
}

// addReport splits money by role: the game pays a transaction to an
// attacker and a "награда за защиту" to a defender through the same
// report line, so TransactionMoney means one or the other by IsAttack.
func addReport(summary *Summary, details *Details, player Player) {
	details.Experience += player.RewardExperience + player.TransactionExperience
	details.Vkc += player.RewardVkc
	summary.LostDefense += player.LostMoney
	summary.LostAttack += player.AttackLostMoney

	if (player.IsSkipped) {
		details.SkippedCount++
		return
	}

	if (player.IsAttack) {
		details.AttackCount++
		if (player.IsSuccess) {
			details.AttackSuccess++
		}
		summary.IncomeAttack += player.RewardMoney
		summary.TransactionAttack += player.TransactionMoney
	} else {
		details.DefenseCount++
		if (player.IsSuccess) {
			details.DefenseSuccess++
		}
		summary.IncomeDefense += player.RewardMoney
		summary.TransactionDefense += player.TransactionMoney
	}
}

// RosterOf recovers the roster a stored snapshot was built from, so a
// refresh keeps the same members instead of re-deriving them later.
func RosterOf(details Details) []Member {
	roster := make([]Member, 0, len(details.Players))
	for _, player := range details.Players {
		roster = append(roster, Member{UserId: player.UserId, VkId: player.VkId, Name: player.Name})
	}

	return roster
}

// UserIds lists the roster's user ids for the profile and report lookups.
func UserIds(roster []Member) []uint {
	ids := make([]uint, 0, len(roster))
	for _, member := range roster {
		ids = append(ids, member.UserId)
	}

	return ids
}

// Total adds several squads' battles up into one fraction-wide line;
// Target is left at model.TargetNone, since squads each had their own.
func Total(summaries []Summary) Summary {
	total := Summary{}
	for _, summary := range summaries {
		total.Roster += summary.Roster
		total.Reported += summary.Reported
		total.Ready += summary.Ready
		total.AttackPower += summary.AttackPower
		total.DefensePower += summary.DefensePower
		total.IncomeAttack += summary.IncomeAttack
		total.IncomeDefense += summary.IncomeDefense
		total.TransactionAttack += summary.TransactionAttack
		total.TransactionDefense += summary.TransactionDefense
		total.LostAttack += summary.LostAttack
		total.LostDefense += summary.LostDefense
		total.StaminaSpent += summary.StaminaSpent
	}

	return total
}

// TotalDetails is Total for the full objects — the counts the fraction's
// day page shows next to the money; Players stays empty.
func TotalDetails(all []Details) Details {
	total := Details{}
	summaries := make([]Summary, 0, len(all))
	for _, details := range all {
		summaries = append(summaries, details.Summary)
		total.AttackCount += details.AttackCount
		total.AttackSuccess += details.AttackSuccess
		total.DefenseCount += details.DefenseCount
		total.DefenseSuccess += details.DefenseSuccess
		total.SkippedCount += details.SkippedCount
		total.Experience += details.Experience
		total.Vkc += details.Vkc
		total.StaminaSamples += details.StaminaSamples
	}

	total.Summary = Total(summaries)
	if (total.StaminaSamples > 0) {
		total.StaminaSpentAvg = float64(total.Summary.StaminaSpent) / float64(total.StaminaSamples)
	}

	return total
}
