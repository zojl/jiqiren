package plain

import (
	"crypto/rand"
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
	// Rule: the player's fraction's doubling rule (see
	// casino.ValidDoublingRule), "" for none; Way: the player's path.
	Rule string
	Way uint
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

	response.Rule, response.Way = doublingOf(senderId)
	doubled := map[casino.Activity]bool{}
	for activity := range reward {
		doubled[activity] = casino.ActivityDoubled(activity, response.Rule, response.Way, tossCoin)
	}
	credit, err := repository.CreditCasinoActivity(user.Id, messageTime, messageText, reward, doubled)
	if (err != nil) {
		log.Printf("credit activity from %d: %v", senderId, err)
		return &response
	}

	response.IsStored = true
	response.Credit = credit
	return &response
}

// doublingOf: the player's fraction's doubling rule ("" when none, or
// when the fraction can't be found) and the player's path, both from
// their latest profile.
func doublingOf(senderId int) (string, uint) {
	profile, err := repository.FindLastProfileByVkId(uint(senderId))
	if (err != nil) {
		return "", 0
	}

	fraction, err := repository.FindOneFractionById(profile.FractionId)
	if (err != nil) {
		return "", profile.Way
	}

	return fraction.CasinoDoubledActivity, profile.Way
}

// tossCoin is a fair coin from crypto/rand; on the off chance it fails,
// no doubling.
func tossCoin() bool {
	var b [1]byte
	if _, err := rand.Read(b[:]); (err != nil) {
		return false
	}

	return b[0]&1 == 1
}
