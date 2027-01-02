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

func PendingBingoSeedHash(userId uint) (string, error) {
	return pendingSeedHash(bingoSeedsTable, userId)
}

type BingoPlayResult struct {
	Game model.CasinoBingoGame
	Balance int64
	NextSeedHash string
	// Replayed — this exact purchase had already been played (a repeated
	// request); nothing was charged again.
	Replayed bool
}

// PlayBingo buys count cards (1–6) at price each on the seed whose hash
// the player was shown and plays them, all in one locked transaction:
// take the seed, draw the balls and cards, debit the whole stake, pay the
// prize, store the game with the revealed seed and replace the seed. Any
// failure leaves the seed as it was; repeating a played shownHash
// replays that game.
func PlayBingo(userId uint, shownHash string, clientSeed string, price int64, count int) (*BingoPlayResult, error) {
	if (!casino.ValidClientSeed(clientSeed)) {
		return nil, errors.New("casino: invalid client seed")
	}
	if err := casino.ValidBingoPrice(price); (err != nil) {
		return nil, err
	}
	if err := casino.ValidBingoCount(count); (err != nil) {
		return nil, err
	}

	db := database.GetDb()
	result := BingoPlayResult{}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		played := []model.CasinoBingoGame{}
		if err := tx.Where("user_id = ? AND server_seed_hash = ?", userId, shownHash).Limit(1).Find(&played).Error; (err != nil) {
			return err
		}
		if (len(played) > 0) {
			result.Game = played[0]
			result.Replayed = true
			return nil
		}

		serverSeed, err := takePendingSeed(tx, bingoSeedsTable, userId, shownHash)
		if (err != nil) {
			return err
		}

		round := casino.PlayBingo(serverSeed, clientSeed, count)
		game := model.CasinoBingoGame{
			UserId: userId,
			ServerSeed: serverSeed,
			ServerSeedHash: shownHash,
			ClientSeed: clientSeed,
			Cards: count,
			Price: price,
			Balls: joinInts(round.Balls),
			Stake: price * int64(count),
		}
		lineCounts := make([]int, 0, count)
		for i, lines := range round.Lines {
			lineCounts = append(lineCounts, len(lines))
			game.Payout += round.Multipliers[i] * price
		}
		game.Lines = joinInts(lineCounts)

		if err := tx.Create(&game).Error; (err != nil) {
			return err
		}
		if _, err := casinoDebit(tx, userId, game.Stake, model.CasinoKindBingoBet, &game.Id, fmt.Sprintf("bingo:%d:bet", game.Id)); (err != nil) {
			return err
		}
		if (game.Payout > 0) {
			if _, err := casinoCredit(tx, userId, game.Payout, model.CasinoKindBingoWin, &game.Id, fmt.Sprintf("bingo:%d:win", game.Id)); (err != nil) {
				return err
			}
		}

		if err := replacePendingSeed(tx, bingoSeedsTable, userId); (err != nil) {
			return err
		}

		result.Game = game
		return nil
	})
	if (err != nil) {
		return nil, err
	}

	if result.Balance, err = CasinoBalance(userId); (err != nil) {
		return nil, err
	}
	if result.NextSeedHash, err = PendingBingoSeedHash(userId); (err != nil) {
		return nil, err
	}

	return &result, nil
}

// FindBingoGames returns the user's latest games, newest first.
func FindBingoGames(userId uint, limit int) ([]model.CasinoBingoGame, error) {
	db := database.GetDb()
	games := []model.CasinoBingoGame{}
	err := db.Where("user_id = ?", userId).Order("created DESC, id DESC").Limit(limit).Find(&games).Error

	return games, err
}

func joinInts(values []int) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = strconv.Itoa(value)
	}

	return strings.Join(parts, ",")
}
