package repository

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"

	"gorm.io/gorm"
)

func PendingSlotsSeedHash(userId uint) (string, error) {
	return pendingSeedHash(slotsSeedsTable, userId)
}

type SlotsSpinResult struct {
	Spin model.CasinoSlotsSpin
	Balance int64
	NextSeedHash string
	// Replayed — this exact spin had already been played (a repeated
	// request); nothing was charged again.
	Replayed bool
}

// SpinSlots plays one spin at lineBet on each of the first lines (1–5) on
// the seed whose hash the player was shown — the same single locked
// transaction as SpinRoulette: take the seed, compute the stops, debit
// lines × lineBet, pay the winning lines played, store the spin with the
// revealed seed, replace the seed. Any failure leaves the seed as it was;
// repeating a played shownHash replays that spin.
func SpinSlots(userId uint, shownHash string, clientSeed string, lineBet int64, lines int) (*SlotsSpinResult, error) {
	if (!casino.ValidClientSeed(clientSeed)) {
		return nil, errors.New("casino: invalid client seed")
	}
	if err := casino.ValidLineBet(lineBet); (err != nil) {
		return nil, err
	}
	if err := casino.ValidLineCount(lines); (err != nil) {
		return nil, err
	}

	db := database.GetDb()
	result := SlotsSpinResult{}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		played := []model.CasinoSlotsSpin{}
		if err := tx.Where("user_id = ? AND server_seed_hash = ?", userId, shownHash).Limit(1).Find(&played).Error; (err != nil) {
			return err
		}
		if (len(played) > 0) {
			result.Spin = played[0]
			result.Replayed = true
			return nil
		}

		serverSeed, err := takePendingSeed(tx, slotsSeedsTable, userId, shownHash)
		if (err != nil) {
			return err
		}

		stops := casino.SlotsStops(serverSeed, clientSeed)
		stake := lineBet * int64(lines)
		spin := model.CasinoSlotsSpin{
			UserId: userId,
			ServerSeed: serverSeed,
			ServerSeedHash: shownHash,
			ClientSeed: clientSeed,
			Stops: FormatSlotsStops(stops),
			LineBet: lineBet,
			Lines: lines,
			Stake: stake,
			Payout: casino.SlotsPayout(casino.SlotsWindow(stops), lineBet, lines),
		}
		if err := tx.Create(&spin).Error; (err != nil) {
			return err
		}

		if _, err := casinoDebit(tx, userId, stake, model.CasinoKindSlotsBet, &spin.Id, fmt.Sprintf("slots:%d:bet", spin.Id)); (err != nil) {
			return err
		}

		if (spin.Payout > 0) {
			if _, err := casinoCredit(tx, userId, spin.Payout, model.CasinoKindSlotsWin, &spin.Id, fmt.Sprintf("slots:%d:win", spin.Id)); (err != nil) {
				return err
			}
		}

		if err := replacePendingSeed(tx, slotsSeedsTable, userId); (err != nil) {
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
	if result.NextSeedHash, err = PendingSlotsSeedHash(userId); (err != nil) {
		return nil, err
	}

	return &result, nil
}

// FindSlotsSpins returns the user's latest slots spins, newest first.
func FindSlotsSpins(userId uint, limit int) ([]model.CasinoSlotsSpin, error) {
	db := database.GetDb()
	spins := []model.CasinoSlotsSpin{}
	err := db.Where("user_id = ?", userId).Order("created DESC, id DESC").Limit(limit).Find(&spins).Error

	return spins, err
}

func FormatSlotsStops(stops [3]int) string {
	return fmt.Sprintf("%d,%d,%d", stops[0], stops[1], stops[2])
}

func ParseSlotsStops(raw string) ([3]int, error) {
	stops := [3]int{}
	parts := strings.Split(raw, ",")
	if (len(parts) != 3) {
		return stops, fmt.Errorf("casino: bad slots stops %q", raw)
	}
	for i, part := range parts {
		stop, err := strconv.Atoi(part)
		if (err != nil || stop < 0 || stop >= casino.SlotsReelLength) {
			return stops, fmt.Errorf("casino: bad slots stops %q", raw)
		}
		stops[i] = stop
	}

	return stops, nil
}
