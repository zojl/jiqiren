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

var ErrPositionNotOpen = errors.New("casino: position is not open")

// LeverageRules turns a stored position into the casino rules' view of it.
func LeverageRules(position model.CasinoLeveragePosition) (casino.LeveragePosition, error) {
	entry, err := casino.ParseUSDPrice(position.EntryPrice)
	if (err != nil) {
		return casino.LeveragePosition{}, err
	}

	return casino.LeveragePosition{Side: position.Side, Leverage: position.Leverage, Margin: position.Margin, Entry: entry, Opened: position.Opened}, nil
}

type LeverageResult struct {
	Position model.CasinoLeveragePosition
	Balance int64
	Replayed bool
}

// OpenLeveragePosition opens a position at usdPrice in one locked
// transaction: debit margin + opening fee, store the position.
func OpenLeveragePosition(userId uint, requestId string, symbol string, side string, leverage int, margin int64, usdPrice *big.Rat, priceText string) (*LeverageResult, error) {
	if (!casino.IsCryptoSymbol(symbol)) {
		return nil, fmt.Errorf("casino: unknown coin %q", symbol)
	}
	if err := casino.ValidLeveragePosition(side, leverage, margin); (err != nil) {
		return nil, err
	}
	if (!validRequestId(requestId)) {
		return nil, errors.New("casino: invalid request id")
	}
	if (usdPrice.Sign() <= 0) {
		return nil, casino.ErrBadPrice
	}

	notional := margin * int64(leverage)
	db := database.GetDb()
	result := LeverageResult{}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		done := []model.CasinoLeveragePosition{}
		if err := tx.Where("user_id = ? AND request_id = ?", userId, requestId).Limit(1).Find(&done).Error; (err != nil) {
			return err
		}
		if (len(done) > 0) {
			result.Position = done[0]
			result.Replayed = true
			return nil
		}

		position := model.CasinoLeveragePosition{
			UserId: userId,
			RequestId: requestId,
			Symbol: symbol,
			Side: side,
			Leverage: leverage,
			Margin: margin,
			Notional: notional,
			EntryPrice: priceText,
			OpenFee: casino.TradeFee(notional),
			Status: model.LeverageStatusOpen,
		}
		if err := tx.Create(&position).Error; (err != nil) {
			return err
		}
		if _, err := casinoDebit(tx, userId, margin+position.OpenFee, model.CasinoKindLeverageOpen+":"+symbol, &position.Id, fmt.Sprintf("leverage:%d:open", position.Id)); (err != nil) {
			return err
		}

		result.Position = position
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

// CloseLeveragePosition closes the user's open position at usdPrice, now.
// If the position is already under water at that price, it closes as
// liquidated (paying nothing) — same as the liquidation check would.
func CloseLeveragePosition(userId uint, positionId uint, usdPrice *big.Rat, priceText string, now time.Time) (*LeverageResult, error) {
	return settleLeveragePosition(userId, positionId, usdPrice, priceText, now, false)
}

// LiquidateLeveragePosition liquidates the position at usdPrice if it's
// under water there; otherwise it's left open (applied == false).
func LiquidateLeveragePosition(userId uint, positionId uint, usdPrice *big.Rat, priceText string, now time.Time) (applied bool, err error) {
	result, err := settleLeveragePosition(userId, positionId, usdPrice, priceText, now, true)
	if (errors.Is(err, ErrPositionNotOpen)) {
		return false, nil
	}
	if (err != nil || result == nil) {
		return false, err
	}

	return true, nil
}

// settleLeveragePosition closes a position under the owner's lock — so a
// manual close and the liquidation check can't both settle it. With
// onlyIfLiquidated, a position still above water is left alone and nil is
// returned.
func settleLeveragePosition(userId uint, positionId uint, usdPrice *big.Rat, priceText string, now time.Time, onlyIfLiquidated bool) (*LeverageResult, error) {
	db := database.GetDb()
	result := LeverageResult{}
	settled := false

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		positions := []model.CasinoLeveragePosition{}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ?", positionId, userId).Limit(1).Find(&positions).Error; (err != nil) {
			return err
		}
		if (len(positions) == 0 || positions[0].Status != model.LeverageStatusOpen) {
			return ErrPositionNotOpen
		}
		position := positions[0]

		rules, err := LeverageRules(position)
		if (err != nil) {
			return err
		}
		liquidated := rules.Liquidated(usdPrice, now)
		if (onlyIfLiquidated && !liquidated) {
			return nil
		}

		position.ExitPrice = priceText
		position.Funding = rules.Funding(now)
		position.CloseFee = casino.TradeFee(position.Notional)
		position.Payout = rules.Payout(usdPrice, now)
		position.Status = model.LeverageStatusClosed
		if (liquidated) {
			position.Status = model.LeverageStatusLiquidated
			position.Payout = 0
		}
		closed := now
		position.Closed = &closed

		err = tx.Model(&model.CasinoLeveragePosition{}).Where("id = ?", position.Id).Updates(map[string]interface{}{
			"exit_price": position.ExitPrice, "funding": position.Funding, "close_fee": position.CloseFee,
			"payout": position.Payout, "status": position.Status, "closed": position.Closed,
		}).Error
		if (err != nil) {
			return err
		}

		if (position.Payout > 0) {
			if _, err := casinoCredit(tx, userId, position.Payout, model.CasinoKindLeverageClose+":"+position.Symbol, &position.Id, fmt.Sprintf("leverage:%d:close", position.Id)); (err != nil) {
				return err
			}
		}

		result.Position = position
		settled = true
		return nil
	})
	if (err != nil) {
		return nil, err
	}
	if (!settled) {
		return nil, nil
	}

	if result.Balance, err = CasinoBalance(userId); (err != nil) {
		return nil, err
	}

	return &result, nil
}

func FindOpenLeveragePositions(userId uint) ([]model.CasinoLeveragePosition, error) {
	db := database.GetDb()
	positions := []model.CasinoLeveragePosition{}
	err := db.Where("user_id = ? AND status = ?", userId, model.LeverageStatusOpen).Order("opened, id").Find(&positions).Error

	return positions, err
}

// FindAllOpenLeveragePositions — every open position, for the liquidation
// check.
func FindAllOpenLeveragePositions() ([]model.CasinoLeveragePosition, error) {
	db := database.GetDb()
	positions := []model.CasinoLeveragePosition{}
	err := db.Where("status = ?", model.LeverageStatusOpen).Order("id").Find(&positions).Error

	return positions, err
}

// FindClosedLeveragePositions returns the user's latest closed (or
// liquidated) positions, newest first.
func FindClosedLeveragePositions(userId uint, limit int) ([]model.CasinoLeveragePosition, error) {
	db := database.GetDb()
	positions := []model.CasinoLeveragePosition{}
	err := db.Where("user_id = ? AND status <> ?", userId, model.LeverageStatusOpen).Order("closed DESC, id DESC").Limit(limit).Find(&positions).Error

	return positions, err
}

type CasinoTopLeverage struct {
	CasinoTopPlayer
	Symbol string
	Side string
	Leverage int
	Net int64
	Closed time.Time
}

// FindTopLeverageWins returns the most profitable positions closed since
// since, net of fees; one player may place more than once.
func FindTopLeverageWins(since time.Time, limit int) ([]CasinoTopLeverage, error) {
	db := database.GetDb()
	rows := []CasinoTopLeverage{}
	err := db.Raw(`
		SELECT positions.user_id, positions.symbol, positions.side, positions.leverage,
			positions.payout - positions.margin - positions.open_fee AS net, positions.closed,
			`+latestPlayerColumns+`
		FROM casino_leverage_positions positions
		`+latestPlayerJoin("positions.user_id")+`
		WHERE positions.status = ? AND positions.closed >= ? AND positions.payout - positions.margin - positions.open_fee > 0
		ORDER BY net DESC, positions.closed
		LIMIT ?
	`, model.LeverageStatusClosed, since, limit).Scan(&rows).Error

	return rows, err
}
