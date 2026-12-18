package scheduler

import (
	"encoding/json"
	"log"
	"time"

	"jiqiren/bot/battlearchive"
	"jiqiren/bot/battletime"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/readiness"
)

// tickBattleSnapshots archives the last battle of every squad. Runs on
// the 5-minute grid, so the 18:00 tick itself takes the snapshot — before
// tickPlannedTargets gets to change any target — and later ticks refresh
// it as reports come in, until the next battle moves "last" on.
//
// The roster (members outside the ❄️) and the target are fixed when the
// snapshot is first taken; refreshes only re-read profiles and reports.
// After downtime over 18:00 the first tick back still takes it, with the
// state as of then.
func tickBattleSnapshots(now time.Time) {
	if (now.In(moscow).Minute()%budgetSnapshotGridMinutes != 0) {
		return
	}

	battle := battletime.Last(now)
	battleDate := battletime.Today(battle)

	fractions, err := repository.FindAllFractions()
	if (err != nil) {
		log.Println("scheduler: " + err.Error())
		return
	}

	for i := range fractions {
		fraction := fractions[i]
		squads, squadsErr := repository.FindTeamsByFractionId(fraction.Id)
		if (squadsErr != nil) {
			log.Println("scheduler: " + squadsErr.Error())
			continue
		}

		thresholds := readiness.ThresholdsFor(&fraction)
		for j := range squads {
			if snapshotErr := snapshotSquadBattle(squads[j], battle, battleDate, thresholds); (snapshotErr != nil) {
				log.Printf("scheduler: battle snapshot for squad %d: %v", squads[j].Id, snapshotErr)
			}
		}
	}
}

func snapshotSquadBattle(squad model.Team, battle time.Time, battleDate time.Time, thresholds readiness.Thresholds) error {
	existing, findErr := repository.FindBattleSnapshot(squad.Id, battleDate)
	if (findErr != nil) {
		return findErr
	}

	var roster []battlearchive.Member
	if (existing == nil) {
		profiles, vkIdByUserId, rosterErr := activeSquadProfiles(&squad, battle)
		if (rosterErr != nil) {
			return rosterErr
		}
		if (len(profiles) == 0) {
			return nil // nobody to archive; try again next tick
		}

		roster = make([]battlearchive.Member, 0, len(profiles))
		for _, profile := range profiles {
			roster = append(roster, battlearchive.Member{UserId: profile.UserId, VkId: vkIdByUserId[profile.UserId], Name: profile.Username})
		}
	} else {
		var stored battlearchive.Details
		if unmarshalErr := json.Unmarshal([]byte(existing.Details), &stored); (unmarshalErr != nil) {
			return unmarshalErr
		}

		roster = battlearchive.RosterOf(stored)
		target := stored.Summary.Target
		squad.Target = &target
	}

	userIds := battlearchive.UserIds(roster)
	profiles, profilesErr := repository.FindProfilesByUserIdsForBattleDate(userIds, battleDate)
	if (profilesErr != nil) {
		return profilesErr
	}

	reports, reportsErr := repository.FindReportsByUserIdsAndDate(userIds, &battleDate)
	if (reportsErr != nil) {
		return reportsErr
	}

	summary, details := battlearchive.Build(battlearchive.Input{
		Squad:      squad,
		Battle:     battle,
		Roster:     roster,
		Profiles:   profiles,
		Reports:    reports,
		Thresholds: thresholds,
	})

	summaryJson, summaryErr := json.Marshal(summary)
	if (summaryErr != nil) {
		return summaryErr
	}

	detailsJson, detailsErr := json.Marshal(details)
	if (detailsErr != nil) {
		return detailsErr
	}

	return repository.SaveBattleSnapshot(&model.BattleSnapshot{
		FractionId: squad.FractionId,
		SquadId:    squad.Id,
		BattleDate: battleDate,
		Summary:    string(summaryJson),
		Details:    string(detailsJson),
	})
}
