package repository

import (
	"errors"
	"fmt"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"

	"gorm.io/gorm"
)

func PendingLotterySeedHash(userId uint) (string, error) {
	return pendingSeedHash(lotterySeedsTable, userId)
}

type LotteryTicketResult struct {
	Ticket model.CasinoLotteryTicket
	Balance int64
	NextSeedHash string
	// Replayed — this exact ticket had already been bought (a repeated
	// request); nothing was charged again.
	Replayed bool
}

// BuyLotteryTicket buys one ticket at price on the seed whose hash the
// player was shown — the same single locked transaction as the other
// games: take the seed, draw the ticket, debit the price, pay the prize,
// store the ticket with the revealed seed, replace the seed. Any failure
// leaves the seed as it was; repeating a bought shownHash replays that
// ticket.
func BuyLotteryTicket(userId uint, shownHash string, clientSeed string, price int64) (*LotteryTicketResult, error) {
	if (!casino.ValidClientSeed(clientSeed)) {
		return nil, errors.New("casino: invalid client seed")
	}
	if err := casino.ValidTicketPrice(price); (err != nil) {
		return nil, err
	}

	db := database.GetDb()
	result := LotteryTicketResult{}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		bought := []model.CasinoLotteryTicket{}
		if err := tx.Where("user_id = ? AND server_seed_hash = ?", userId, shownHash).Limit(1).Find(&bought).Error; (err != nil) {
			return err
		}
		if (len(bought) > 0) {
			result.Ticket = bought[0]
			result.Replayed = true
			return nil
		}

		serverSeed, err := takePendingSeed(tx, lotterySeedsTable, userId, shownHash)
		if (err != nil) {
			return err
		}

		drawn := casino.DrawTicket(serverSeed, clientSeed)
		ticket := model.CasinoLotteryTicket{
			UserId: userId,
			ServerSeed: serverSeed,
			ServerSeedHash: shownHash,
			ClientSeed: clientSeed,
			Number: drawn.Number,
			Cells: string(drawn.Cells[:]),
			Price: price,
			Payout: drawn.Multiplier * price,
		}
		if err := tx.Create(&ticket).Error; (err != nil) {
			return err
		}

		if _, err := casinoDebit(tx, userId, price, model.CasinoKindLotteryBet, &ticket.Id, fmt.Sprintf("lottery:%d:bet", ticket.Id)); (err != nil) {
			return err
		}

		if (ticket.Payout > 0) {
			if _, err := casinoCredit(tx, userId, ticket.Payout, model.CasinoKindLotteryWin, &ticket.Id, fmt.Sprintf("lottery:%d:win", ticket.Id)); (err != nil) {
				return err
			}
		}

		if err := replacePendingSeed(tx, lotterySeedsTable, userId); (err != nil) {
			return err
		}

		result.Ticket = ticket
		return nil
	})
	if (err != nil) {
		return nil, err
	}

	if result.Balance, err = CasinoBalance(userId); (err != nil) {
		return nil, err
	}
	if result.NextSeedHash, err = PendingLotterySeedHash(userId); (err != nil) {
		return nil, err
	}

	return &result, nil
}

// FindLotteryTickets returns the user's latest tickets, newest first.
func FindLotteryTickets(userId uint, limit int) ([]model.CasinoLotteryTicket, error) {
	db := database.GetDb()
	tickets := []model.CasinoLotteryTicket{}
	err := db.Where("user_id = ?", userId).Order("created DESC, id DESC").Limit(limit).Find(&tickets).Error

	return tickets, err
}
