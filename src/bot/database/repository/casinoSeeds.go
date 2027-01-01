package repository

import (
	"errors"
	"fmt"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"

	"gorm.io/gorm"
)

// Pending server seeds — one per user per game, shared mechanics for every
// provably fair game:
//
//   - before a bet the player sees only the pending seed's hash;
//   - a spin takes the seed only if the bet names that very hash, and
//     replaces it in the same transaction as everything else;
//   - nothing else ever replaces it, so a failed spin can't reroll.
//
// The table names below are constants, never user input.
const (
	rouletteSeedsTable = "casino_roulette_seeds"
	slotsSeedsTable = "casino_slots_seeds"
	lotterySeedsTable = "casino_lottery_seeds"
	bingoSeedsTable = "casino_bingo_seeds"
)

// ErrSeedChanged — the bet names a server seed hash that isn't the
// player's pending one (e.g. another tab spun first). The player must see
// the new commitment before betting on it.
var ErrSeedChanged = errors.New("casino: seed changed")

// pendingSeedHash returns the hash of the seed the user's next spin will
// use, creating the seed on first use. The seed itself never leaves the
// repository before its spin.
func pendingSeedHash(table string, userId uint) (string, error) {
	db := database.GetDb()

	seed, err := casino.GenerateServerSeed()
	if (err != nil) {
		return "", err
	}

	err = db.Exec("INSERT INTO "+table+" (user_id, server_seed, server_seed_hash, created) VALUES (?, ?, ?, now()) ON CONFLICT (user_id) DO NOTHING",
		userId, seed, casino.ServerSeedHash(seed)).Error
	if (err != nil) {
		return "", err
	}

	hashes := []string{}
	if err := db.Raw("SELECT server_seed_hash FROM "+table+" WHERE user_id = ?", userId).Scan(&hashes).Error; (err != nil) {
		return "", err
	}
	if (len(hashes) == 0) {
		return "", fmt.Errorf("casino: no pending seed in %s for user %d", table, userId)
	}

	return hashes[0], nil
}

// takePendingSeed returns the pending seed if its hash is shownHash, or
// ErrSeedChanged. The caller must hold lockUser.
func takePendingSeed(tx *gorm.DB, table string, userId uint, shownHash string) (string, error) {
	type pendingSeed struct {
		ServerSeed string
		ServerSeedHash string
	}

	pending := []pendingSeed{}
	if err := tx.Raw("SELECT server_seed, server_seed_hash FROM "+table+" WHERE user_id = ?", userId).Scan(&pending).Error; (err != nil) {
		return "", err
	}
	if (len(pending) == 0 || pending[0].ServerSeedHash != shownHash) {
		return "", ErrSeedChanged
	}

	return pending[0].ServerSeed, nil
}

// replacePendingSeed puts a fresh seed in place of the one just spun.
func replacePendingSeed(tx *gorm.DB, table string, userId uint) error {
	seed, err := casino.GenerateServerSeed()
	if (err != nil) {
		return err
	}

	return tx.Exec("UPDATE "+table+" SET server_seed = ?, server_seed_hash = ?, created = now() WHERE user_id = ?",
		seed, casino.ServerSeedHash(seed), userId).Error
}
