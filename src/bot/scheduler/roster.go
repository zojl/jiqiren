package scheduler

import (
	"fmt"
	"time"

	"jiqiren/bot/activity"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
)

// activeSquadProfiles returns each current member's latest profile —
// effective squad (model.Profile.EffectiveSquadId: a manual override wins
// over the profile's own TeamId) matching this one, skipping anyone who's
// left, gone silent for a week (activity.IsSilent — no profile, report or
// manual thaw), or been manually frozen (model.User.Frozen
// — a pre-emptive version of the same silence exclusion, for a player who
// announced an absence before going quiet long enough to trigger it) —
// plus a UserId → VkId lookup for building mentions.
func activeSquadProfiles(squad *model.Team, now time.Time) ([]model.Profile, map[uint]uint, error) {
	profiles, err := repository.FindLatestProfilesForTeam(squad.Id)
	if (err != nil) {
		return nil, nil, err
	}

	candidateIds := make([]uint, 0, len(profiles))
	for _, profile := range profiles {
		candidateIds = append(candidateIds, profile.UserId)
	}

	users, _ := repository.FindUsersByIds(candidateIds)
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

	lastReportByUserId, reportsErr := repository.FindLatestReportDates(candidateIds)
	if (reportsErr != nil) {
		return nil, nil, reportsErr
	}

	active := make([]model.Profile, 0, len(profiles))
	for _, profile := range profiles {
		effectiveSquadId := profile.EffectiveSquadId(overrideByUserId[profile.UserId])
		if (effectiveSquadId == nil || *effectiveSquadId != squad.Id) {
			continue
		}

		if (activity.IsSilent(lastActivity(profile, lastReportByUserId, thawedAtByUserId[profile.UserId]), now)) {
			continue
		}

		if (frozenByUserId[profile.UserId]) {
			continue
		}

		active = append(active, profile)
	}

	return active, vkIdByUserId, nil
}

func lastActivity(profile model.Profile, lastReportByUserId map[uint]time.Time, thawedAt *time.Time) time.Time {
	var reportAt *time.Time
	if last, ok := lastReportByUserId[profile.UserId]; (ok) {
		reportAt = &last
	}

	return activity.Last(profile.MessageDate, reportAt, thawedAt)
}

func mention(vkId uint, name string) string {
	return fmt.Sprintf("[id%d|%s]", vkId, name)
}
