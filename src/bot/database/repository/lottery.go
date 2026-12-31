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

type LotteryPurchaseResult struct {
	// Tickets in purchase order (BatchIndex 0, 1, …).
	Tickets []model.CasinoLotteryTicket
	Balance int64
	NextSeedHash string
	// Replayed — this exact purchase had already been made (a repeated
	// request); nothing was charged again.
	Replayed bool
}

// BuyLotteryTickets buys count tickets (1–6) at price each on the seed
// whose hash the player was shown, all in one locked transaction: take
// the seed, draw ticket i with casino.TicketClientSeed(clientSeed, i),
// debit every price, then pay the prizes, store the tickets with the
// revealed seed and replace the seed.
//
// All prices are debited before any prize is paid, so a win can't fund
// the rest of the same purchase — without money for all of them, none is
// bought. Any failure leaves the seed as it was; repeating a bought
// shownHash replays that purchase.
func BuyLotteryTickets(userId uint, shownHash string, clientSeed string, price int64, count int) (*LotteryPurchaseResult, error) {
	if (!casino.ValidClientSeed(clientSeed)) {
		return nil, errors.New("casino: invalid client seed")
	}
	if err := casino.ValidTicketPrice(price); (err != nil) {
		return nil, err
	}
	if err := casino.ValidTicketCount(count); (err != nil) {
		return nil, err
	}

	db := database.GetDb()
	result := LotteryPurchaseResult{}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		bought := []model.CasinoLotteryTicket{}
		if err := tx.Where("user_id = ? AND server_seed_hash = ?", userId, shownHash).Order("batch_index").Find(&bought).Error; (err != nil) {
			return err
		}
		if (len(bought) > 0) {
			result.Tickets = bought
			result.Replayed = true
			return nil
		}

		serverSeed, err := takePendingSeed(tx, lotterySeedsTable, userId, shownHash)
		if (err != nil) {
			return err
		}

		tickets := make([]model.CasinoLotteryTicket, 0, count)
		for index := 0; index < count; index++ {
			drawn := casino.DrawTicket(serverSeed, casino.TicketClientSeed(clientSeed, index))
			ticket := model.CasinoLotteryTicket{
				UserId: userId,
				ServerSeed: serverSeed,
				ServerSeedHash: shownHash,
				BatchIndex: index,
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
			tickets = append(tickets, ticket)
		}

		for _, ticket := range tickets {
			if (ticket.Payout > 0) {
				if _, err := casinoCredit(tx, userId, ticket.Payout, model.CasinoKindLotteryWin, &ticket.Id, fmt.Sprintf("lottery:%d:win", ticket.Id)); (err != nil) {
					return err
				}
			}
		}

		if err := replacePendingSeed(tx, lotterySeedsTable, userId); (err != nil) {
			return err
		}

		result.Tickets = tickets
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
