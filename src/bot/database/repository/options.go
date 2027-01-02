package repository

import (
	"errors"
	"fmt"
	"math/big"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OptionRound is what a bet goes on: a round's start, its start price as
// the feed gave it, and its fork.
type OptionRound struct {
	Symbol string
	Start time.Time
	PriceText string
	Fork casino.OptionFork
}

type OptionBetResult struct {
	Bet model.CasinoOptionBet
	Balance int64
	// Replayed — this request had already placed the bet; nothing was
	// charged again.
	Replayed bool
}

// PlaceOptionBet bets stake on side of round, in one locked transaction:
// the round's start tick is kept (once per round), the bet stored and the
// stake debited. A repeated requestId replays the bet it placed.
func PlaceOptionBet(userId uint, round OptionRound, side string, stake int64, requestId string) (*OptionBetResult, error) {
	if (!casino.ValidOptionSide(side) || !casino.IsCryptoSymbol(round.Symbol) || requestId == "" || len(requestId) > 64) {
		return nil, errors.New("casino: invalid option bet")
	}
	if err := casino.ValidOptionStake(stake); (err != nil) {
		return nil, err
	}

	db := database.GetDb()
	result := OptionBetResult{}
	decimals := casino.OptionPriceDecimals(round.Fork.Start)

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		placed := []model.CasinoOptionBet{}
		if err := tx.Where("user_id = ? AND request_id = ?", userId, requestId).Limit(1).Find(&placed).Error; (err != nil) {
			return err
		}
		if (len(placed) > 0) {
			result.Bet = placed[0]
			result.Replayed = true
			return nil
		}

		if err := keepOptionTick(tx, round.Symbol, round.Start, round.PriceText); (err != nil) {
			return err
		}

		bet := model.CasinoOptionBet{
			UserId: userId,
			RequestId: requestId,
			Symbol: round.Symbol,
			Side: side,
			Stake: stake,
			StartAt: round.Start,
			FinishAt: round.Start.Add(casino.OptionDuration),
			StartPrice: round.PriceText,
			Upper: round.Fork.Upper.FloatString(decimals),
			Lower: round.Fork.Lower.FloatString(decimals),
			Status: model.OptionStatusOpen,
		}
		if err := tx.Create(&bet).Error; (err != nil) {
			return err
		}
		if _, err := casinoDebit(tx, userId, stake, model.CasinoKindOptionBet+":"+round.Symbol, &bet.Id, fmt.Sprintf("option:%d:bet", bet.Id)); (err != nil) {
			return err
		}

		result.Bet = bet
		return nil
	})
	if (err != nil) {
		return nil, err
	}

	if result.Balance, err = CasinoBalance(userId); (err != nil) {
		return nil, err
	}

	return &result, nil
}

// keepOptionTick stores a tick's price, once: the first price kept for a
// tick is the one every bet on it uses.
func keepOptionTick(tx *gorm.DB, symbol string, at time.Time, priceText string) error {
	return tx.Exec(`INSERT INTO casino_option_ticks (symbol, at, price, created) VALUES (?, ?, ?, now())
		ON CONFLICT (symbol, at) DO NOTHING`, symbol, at, priceText).Error
}

// OptionSymbolsDue: the coins with open bets finished by now.
func OptionSymbolsDue(now time.Time) ([]string, error) {
	db := database.GetDb()
	symbols := []string{}
	err := db.Model(&model.CasinoOptionBet{}).
		Where("status = ? AND finish_at <= ?", model.OptionStatusOpen, now).
		Distinct().Pluck("symbol", &symbols).Error

	return symbols, err
}

// SettleOptionBets settles the open bets on symbol finished by tickAt —
// and not longer than casino.OptionSettleWithin before it — at price, the
// price at that tick, which is kept with them. Each bet settles in its own
// transaction, under the player's lock and the bet's row lock, so a bet
// is paid at most once. Returns how many it settled.
func SettleOptionBets(symbol string, tickAt time.Time, priceText string, price *big.Rat) (int, error) {
	db := database.GetDb()
	if err := keepOptionTick(db, symbol, tickAt, priceText); (err != nil) {
		return 0, err
	}

	due := []model.CasinoOptionBet{}
	err := db.Where("symbol = ? AND status = ? AND finish_at <= ? AND finish_at > ?",
		symbol, model.OptionStatusOpen, tickAt, tickAt.Add(-casino.OptionSettleWithin)).
		Order("id").Find(&due).Error
	if (err != nil) {
		return 0, err
	}

	settled := 0
	for _, bet := range due {
		applied, err := settleOptionBet(bet.UserId, bet.Id, func(bet *model.CasinoOptionBet) (string, int64, error) {
			fork, err := betFork(*bet)
			if (err != nil) {
				return "", 0, err
			}
			if (casino.OptionWins(bet.Side, fork, price)) {
				return model.OptionStatusWon, bet.Stake * casino.OptionPayoutMultiplier, nil
			}
			return model.OptionStatusLost, 0, nil
		}, priceText, &tickAt)
		if (err != nil) {
			return settled, err
		}
		if (applied) {
			settled++
		}
	}

	return settled, nil
}

// RefundStaleOptionBets refunds the open bets no price could be had for
// within casino.OptionSettleWithin of their finish. Returns how many.
func RefundStaleOptionBets(now time.Time) (int, error) {
	db := database.GetDb()
	stale := []model.CasinoOptionBet{}
	err := db.Where("status = ? AND finish_at <= ?", model.OptionStatusOpen, now.Add(-casino.OptionSettleWithin)).
		Order("id").Find(&stale).Error
	if (err != nil) {
		return 0, err
	}

	refunded := 0
	for _, bet := range stale {
		applied, err := settleOptionBet(bet.UserId, bet.Id, func(bet *model.CasinoOptionBet) (string, int64, error) {
			return model.OptionStatusRefunded, bet.Stake, nil
		}, "", nil)
		if (err != nil) {
			return refunded, err
		}
		if (applied) {
			refunded++
		}
	}

	return refunded, nil
}

// settleOptionBet decides an open bet with decide (its new status and
// what it pays) and pays it, under the player's and the bet's locks;
// false when the bet was no longer open.
func settleOptionBet(userId uint, betId uint, decide func(*model.CasinoOptionBet) (string, int64, error), priceText string, tickAt *time.Time) (bool, error) {
	db := database.GetDb()
	applied := false

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		bets := []model.CasinoOptionBet{}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", betId).Limit(1).Find(&bets).Error; (err != nil) {
			return err
		}
		if (len(bets) == 0 || bets[0].Status != model.OptionStatusOpen) {
			return nil
		}
		bet := bets[0]

		status, payout, err := decide(&bet)
		if (err != nil) {
			return err
		}

		now := time.Now()
		updates := map[string]interface{}{"status": status, "payout": payout, "settled": now}
		if (tickAt != nil) {
			updates["finish_price"] = priceText
			updates["finish_tick_at"] = *tickAt
		}
		if err := tx.Model(&model.CasinoOptionBet{}).Where("id = ?", bet.Id).Updates(updates).Error; (err != nil) {
			return err
		}

		if (payout > 0) {
			kind, key := model.CasinoKindOptionWin, fmt.Sprintf("option:%d:win", bet.Id)
			if (status == model.OptionStatusRefunded) {
				kind, key = model.CasinoKindOptionRefund, fmt.Sprintf("option:%d:refund", bet.Id)
			}
			if _, err := casinoCredit(tx, userId, payout, kind+":"+bet.Symbol, &bet.Id, key); (err != nil) {
				return err
			}
		}

		applied = true
		return nil
	})

	return applied, err
}

// betFork: the fork a bet was placed on, from its stored prices.
func betFork(bet model.CasinoOptionBet) (casino.OptionFork, error) {
	start, err1 := casino.ParseUSDPrice(bet.StartPrice)
	upper, err2 := casino.ParseUSDPrice(bet.Upper)
	lower, err3 := casino.ParseUSDPrice(bet.Lower)
	if (err1 != nil || err2 != nil || err3 != nil) {
		return casino.OptionFork{}, fmt.Errorf("casino: option bet %d has a bad price", bet.Id)
	}

	return casino.OptionFork{Start: start, Upper: upper, Lower: lower}, nil
}

// FindOpenOptionBets returns the user's bets still running, soonest
// finish first.
func FindOpenOptionBets(userId uint) ([]model.CasinoOptionBet, error) {
	db := database.GetDb()
	bets := []model.CasinoOptionBet{}
	err := db.Where("user_id = ? AND status = ?", userId, model.OptionStatusOpen).Order("finish_at, id").Find(&bets).Error

	return bets, err
}

// FindSettledOptionBets returns the user's latest decided bets, newest
// first.
func FindSettledOptionBets(userId uint, limit int) ([]model.CasinoOptionBet, error) {
	db := database.GetDb()
	bets := []model.CasinoOptionBet{}
	err := db.Where("user_id = ? AND status <> ?", userId, model.OptionStatusOpen).Order("settled DESC, id DESC").Limit(limit).Find(&bets).Error

	return bets, err
}
