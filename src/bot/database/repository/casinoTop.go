package repository

import (
	"time"

	"jiqiren/bot/database"
	"jiqiren/bot/database/model"
)

// Casino leaderboards. Who a player is — name, fraction icon, level —
// comes from their latest visible profile, found with one LIMIT 1 LATERAL
// lookup per row that walks idx_profiles_user_date — the same trick as
// FindLatestProfilesForTeam.

// CasinoTopPlayer is who a leaderboard row belongs to, per their latest
// visible profile (zero values without one).
type CasinoTopPlayer struct {
	UserId uint
	Username string
	FractionIcon string
	Level uint
	Prestige uint
}

// latestPlayerColumns/latestPlayerJoin add CasinoTopPlayer's columns for
// the user_id in userColumn.
const latestPlayerColumns = `COALESCE(latest.username, '') AS username, COALESCE(fractions.icon, '') AS fraction_icon,
	COALESCE(latest.level, 0) AS level, COALESCE(latest.prestige, 0) AS prestige`

func latestPlayerJoin(userColumn string) string {
	return `LEFT JOIN LATERAL (
			SELECT username, level, prestige, fraction_id FROM profiles
			WHERE profiles.user_id = ` + userColumn + ` AND NOT profiles.hidden
			ORDER BY profiles.message_date DESC, profiles.id DESC
			LIMIT 1
		) latest ON true
		LEFT JOIN fractions ON fractions.id = latest.fraction_id`
}

type CasinoTopBalance struct {
	CasinoTopPlayer
	Balance int64
}

// FindTopCasinoBalances returns the biggest balances among the players
// of the viewer's fraction (by each one's latest visible profile), zero
// ones left out. Other fractions' balances stay hidden: how a balance
// grows after a battle would tell how much that player made on it.
// Empty when the viewer has no visible profile.
func FindTopCasinoBalances(viewerId uint, limit int) ([]CasinoTopBalance, error) {
	db := database.GetDb()
	rows := []CasinoTopBalance{}
	err := db.Raw(`
		SELECT accounts.user_id, accounts.balance, `+latestPlayerColumns+`
		FROM casino_accounts accounts
		`+latestPlayerJoin("accounts.user_id")+`
		WHERE accounts.balance > 0 AND latest.fraction_id = (
			SELECT fraction_id FROM profiles
			WHERE profiles.user_id = ? AND NOT profiles.hidden
			ORDER BY profiles.message_date DESC, profiles.id DESC
			LIMIT 1
		)
		ORDER BY accounts.balance DESC, accounts.user_id
		LIMIT ?
	`, viewerId, limit).Scan(&rows).Error

	return rows, err
}

// Games a win can come from, as stored in CasinoTopWin.Game.
const (
	CasinoGameRoulette = "roulette"
	CasinoGameSlots = "slots"
	CasinoGameLottery = "lottery"
	CasinoGameBingo = "bingo"
	CasinoGameOptions = "options"
)

type CasinoTopWin struct {
	CasinoTopPlayer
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
			UNION ALL
			SELECT user_id, '`+CasinoGameBingo+`', stake, payout, created
			FROM casino_bingo_games WHERE created >= ? AND payout > stake
			UNION ALL
			SELECT user_id, '`+CasinoGameOptions+`', stake, payout, settled
			FROM casino_option_bets WHERE settled >= ? AND status = '`+model.OptionStatusWon+`'
		)
		SELECT wins.user_id, wins.game, wins.stake, wins.payout, wins.payout - wins.stake AS net, wins.created,
			`+latestPlayerColumns+`
		FROM wins
		`+latestPlayerJoin("wins.user_id")+`
		ORDER BY net DESC, wins.created
		LIMIT ?
	`, since, since, since, since, since, limit).Scan(&rows).Error

	return rows, err
}
