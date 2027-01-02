package repository

import (
	"sort"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"

	"gorm.io/gorm"
)

// CasinoActivityCredit is what a forwarded activity message put on the
// balance.
type CasinoActivityCredit struct {
	Amount int64
	// Doubled: the activities that paid double.
	Doubled []casino.Activity
	// Duplicate: the message had already been credited.
	Duplicate bool
}

// CreditCasinoActivity credits the money of one activity message, doubled
// for the activities in doubled, once per message: the user's lock
// serializes copies forwarded at once, the keys make a repeat a no-op —
// so a repeat can't re-toss a chance-based doubling either.
func CreditCasinoActivity(userId uint, sent time.Time, text string, reward casino.ActivityReward, doubled map[casino.Activity]bool) (CasinoActivityCredit, error) {
	db := database.GetDb()
	credit := CasinoActivityCredit{}

	activities := make([]casino.Activity, 0, len(reward))
	for activity, money := range reward {
		if (money > 0) {
			activities = append(activities, activity)
		}
	}
	sort.Slice(activities, func(i, j int) bool { return activities[i] < activities[j] })

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		for _, activity := range activities {
			multiplier := int64(1)
			if (doubled[activity]) {
				multiplier = 2
			}
			kind := model.CasinoKindActivity + ":" + string(activity)
			if (multiplier > 1) {
				kind += ":x2"
			}

			amount := reward[activity] * multiplier
			applied, err := casinoCredit(tx, userId, amount, kind, nil, casino.ActivityKey(userId, sent, text, activity))
			if (err != nil) {
				return err
			}
			if (!applied) {
				credit.Duplicate = true
				continue
			}

			credit.Amount += amount
			if (multiplier > 1) {
				credit.Doubled = append(credit.Doubled, activity)
			}
		}

		return nil
	})
	if (err != nil) {
		return CasinoActivityCredit{}, err
	}

	return credit, nil
}
