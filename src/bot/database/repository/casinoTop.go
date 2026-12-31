package repository

import (
	"time"

	"jiqiren/bot/database"
)

// Casino leaderboards. Names come from each player's latest visible
// profile, found with one LIMIT 1 LATERAL lookup per row that walks
// idx_profiles_user_date — the same trick as FindLatestProfilesForTeam.

type CasinoTopBalance struct {
	UserId uint
	Username string
	Balance int64
}

// FindTopCasinoBalances returns the biggest balances, zero ones left out.
func FindTopCasinoBalances(limit int) ([]CasinoTopBalance, error) {
	db := database.GetDb()
	rows := []CasinoTopBalance{}
	err := db.Raw(`
		SELECT accounts.user_id, accounts.balance, COALESCE(latest.username, '') AS username
		FROM casino_accounts accounts
		LEFT JOIN LATERAL (
			SELECT username FROM profiles
			WHERE profiles.user_id = accounts.user_id AND NOT profiles.hidden
			ORDER BY profiles.message_date DESC, profiles.id DESC
			LIMIT 1
		) latest ON true
		WHERE accounts.balance > 0
		ORDER BY accounts.balance DESC, accounts.user_id
		LIMIT ?
	`, limit).Scan(&rows).Error

	return rows, err
}

// Games a win can come from, as stored in CasinoTopWin.Game.
const (
	CasinoGameRoulette = "roulette"
	CasinoGameSlots = "slots"
	CasinoGameLottery = "lottery"
)

type CasinoTopWin struct {
	UserId uint
	Username string
	Game string
	Stake int64
	Payout int64
	// Net is what the bet won on top of its stake.
	Net int64
	Created time.Time
}

// FindTopCasinoWins returns the biggest single wins since since, across
// all games: a spin or ticket counts by its net win (payout − stake), and
// only if it actually came out ahead. One player may appear several times.
func FindTopCasinoWins(since time.Time, limit int) ([]CasinoTopWin, error) {
	db := database.GetDb()
	rows := []CasinoTopWin{}
	err := db.Raw(`
		WITH wins AS (
			SELECT user_id, '`+CasinoGameRoulette+`' AS game, stake, payout, created
			FROM casino_roulette_spins WHERE created >= ? AND payout > stake
			UNION ALL
			SELECT user_id, '`+CasinoGameSlots+`', stake, payout, created
			FROM casino_slots_spins WHERE created >= ? AND payout > stake
			UNION ALL
			SELECT user_id, '`+CasinoGameLottery+`', price, payout, created
			FROM casino_lottery_tickets WHERE created >= ? AND payout > price
		)
		SELECT wins.user_id, wins.game, wins.stake, wins.payout, wins.payout - wins.stake AS net, wins.created,
			COALESCE(latest.username, '') AS username
		FROM wins
		LEFT JOIN LATERAL (
			SELECT username FROM profiles
			WHERE profiles.user_id = wins.user_id AND NOT profiles.hidden
			ORDER BY profiles.message_date DESC, profiles.id DESC
			LIMIT 1
		) latest ON true
		ORDER BY net DESC, wins.created
		LIMIT ?
	`, since, since, since, limit).Scan(&rows).Error

	return rows, err
}
