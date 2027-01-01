package plain

import (
	"log"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/repository"
)

type ActivityResponse struct {
	IsUserExist bool
	IsStale bool
	IsStored bool
	Credit repository.CasinoActivityCredit
	// DoubledActivity: what the player's fraction pays double for now,
	// "" for nothing.
	DoubledActivity string
}

// HandleActivity credits a forwarded work/walk message to the casino. The
// caller has already checked it's one (casino.ParseActivity).
func HandleActivity(reward casino.ActivityReward, messageText string, senderId int, messageTime time.Time, now time.Time) *ActivityResponse {
	response := ActivityResponse{}

	user := repository.FindOneUserByVkId(senderId)
	if (user == nil) {
		return &response
	}
	response.IsUserExist = true

	if (!casino.ActivityIsFresh(messageTime, now)) {
		response.IsStale = true
		return &response
	}

	response.DoubledActivity = doubledActivityOf(senderId)
	credit, err := repository.CreditCasinoActivity(user.Id, messageTime, messageText, reward, response.DoubledActivity)
	if (err != nil) {
		log.Printf("credit activity from %d: %v", senderId, err)
		return &response
	}

	response.IsStored = true
	response.Credit = credit
	return &response
}

// doubledActivityOf: the activity the player's fraction pays double for,
// "" when none (or when the fraction can't be found).
func doubledActivityOf(senderId int) string {
	profile, err := repository.FindLastProfileByVkId(uint(senderId))
	if (err != nil) {
		return ""
	}

	fraction, err := repository.FindOneFractionById(profile.FractionId)
	if (err != nil) {
		return ""
	}

	return fraction.CasinoDoubledActivity
}
