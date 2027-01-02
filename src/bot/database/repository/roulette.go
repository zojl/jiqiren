package repository

import (
	"encoding/json"
	"errors"
	"fmt"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"

	"gorm.io/gorm"
)

// ErrRouletteSeedChanged is ErrSeedChanged, kept under the roulette's name.
var ErrRouletteSeedChanged = ErrSeedChanged

// PendingRouletteSeedHash — see pendingSeedHash.
func PendingRouletteSeedHash(userId uint) (string, error) {
	return pendingSeedHash(rouletteSeedsTable, userId)
}

type RouletteSpinResult struct {
	Spin model.CasinoRouletteSpin
	Balance int64
	NextSeedHash string
	// Replayed — this exact spin had already been played (a repeated
	// request); nothing was charged again.
	Replayed bool
}

// SpinRoulette plays one spin on the seed whose hash the player was shown
// (shownHash), all in one transaction under the user's lock: take the
// pending seed, compute the number, debit the stake, credit the payout,
// store the spin with the revealed seed and replace the pending seed.
//
// Any failure — not enough money included — rolls everything back and
// leaves the pending seed as it was, so retrying gives the same number:
// a result can't be rerolled. A request repeating an already played
// shownHash gets that spin back (Replayed) instead of a second one.
//
// bets must already be normalized (casino.NormalizeBets), stake their total.
func SpinRoulette(userId uint, shownHash string, clientSeed string, bets []casino.RouletteBet, stake int64) (*RouletteSpinResult, error) {
	if (!casino.ValidClientSeed(clientSeed)) {
		return nil, errors.New("casino: invalid client seed")
	}

	betsJson, err := json.Marshal(bets)
	if (err != nil) {
		return nil, err
	}

	db := database.GetDb()
	result := RouletteSpinResult{}

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		played := []model.CasinoRouletteSpin{}
		if err := tx.Where("user_id = ? AND server_seed_hash = ?", userId, shownHash).Limit(1).Find(&played).Error; (err != nil) {
			return err
		}
		if (len(played) > 0) {
			result.Spin = played[0]
			result.Replayed = true
			return nil
		}

		serverSeed, err := takePendingSeed(tx, rouletteSeedsTable, userId, shownHash)
		if (err != nil) {
			return err
		}

		number := casino.SpinNumber(serverSeed, clientSeed)
		spin := model.CasinoRouletteSpin{
			UserId: userId,
			ServerSeed: serverSeed,
			ServerSeedHash: shownHash,
			ClientSeed: clientSeed,
			Number: number,
			Bets: string(betsJson),
			Stake: stake,
			Payout: casino.RoulettePayout(bets, number),
		}
		if err := tx.Create(&spin).Error; (err != nil) {
			return err
		}

		if _, err := casinoDebit(tx, userId, stake, model.CasinoKindRouletteBet, &spin.Id, fmt.Sprintf("roulette:%d:bet", spin.Id)); (err != nil) {
			return err
		}

		if (spin.Payout > 0) {
			if _, err := casinoCredit(tx, userId, spin.Payout, model.CasinoKindRouletteWin, &spin.Id, fmt.Sprintf("roulette:%d:win", spin.Id)); (err != nil) {
				return err
			}
		}

		if err := replacePendingSeed(tx, rouletteSeedsTable, userId); (err != nil) {
			return err
		}

		result.Spin = spin
		return nil
	})
	if (err != nil) {
		return nil, err
	}

	if result.Balance, err = CasinoBalance(userId); (err != nil) {
		return nil, err
	}
	if result.NextSeedHash, err = PendingRouletteSeedHash(userId); (err != nil) {
		return nil, err
	}

	return &result, nil
}

// FindRouletteSpins returns the user's latest spins, newest first.
func FindRouletteSpins(userId uint, limit int) ([]model.CasinoRouletteSpin, error) {
	db := database.GetDb()
	spins := []model.CasinoRouletteSpin{}
	err := db.Where("user_id = ?", userId).Order("created DESC, id DESC").Limit(limit).Find(&spins).Error

	return spins, err
}
