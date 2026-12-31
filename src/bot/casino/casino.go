// Package casino holds the pure rules of the casino balance — what a
// battle pays, and when. Storage and locking live in repository/casino.go.
package casino

import (
	"fmt"
	"time"

	"jiqiren/bot/battletime"
	"jiqiren/bot/database/model"
)

// BattleReward is the full casino reward for a battle: income (reward plus
// intercepted transaction) minus losses (a breached defense and a failed
// attack), never below zero. A skipped battle has no income, so it pays 0.
func BattleReward(report model.Report) int64 {
	income := int64(report.RewardMoney) + int64(report.TransactionMoney)
	losses := int64(report.LostMoney) + int64(report.AttackLostMoney)
	if (income <= losses) {
		return 0
	}

	return income - losses
}

// BattleShare is what the player gets for a battle right now: the full
// reward with a pre-battle profile, otherwise half of it, rounded down.
func BattleShare(fullReward int64, hasProfile bool) int64 {
	if (hasProfile) {
		return fullReward
	}

	return fullReward / 2
}

// BattleTopUp is what is still owed for a battle once the pre-battle
// profile is there, given what has already been credited for it.
func BattleTopUp(fullReward int64, alreadyCredited int64) int64 {
	if (alreadyCredited >= fullReward) {
		return 0
	}

	return fullReward - alreadyCredited
}

// IsLastBattle reports whether battleDate (a report's date, UTC midnight)
// is the most recent battle that has already happened. Reports of any
// earlier battle never touch the balance.
func IsLastBattle(battleDate time.Time, now time.Time) bool {
	return battleDate.Equal(LastBattleDate(now))
}

// LastBattleDate is the date of the most recent battle that has already
// happened, in the same UTC-midnight form a report's date is parsed into.
func LastBattleDate(now time.Time) time.Time {
	return battletime.Today(battletime.Last(now))
}

func BattleKey(userId uint, battleDate time.Time) string {
	return fmt.Sprintf("battle:%d:%s", userId, battleDate.Format("2006-01-02"))
}

func BattleTopUpKey(userId uint, battleDate time.Time) string {
	return fmt.Sprintf("battle_top_up:%d:%s", userId, battleDate.Format("2006-01-02"))
}

// WelcomeBonus is credited once to every player, the first time they open
// the casino.
const WelcomeBonus = int64(1000)

func WelcomeBonusKey(userId uint) string {
	return fmt.Sprintf("welcome:%d", userId)
}
