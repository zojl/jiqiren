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
)

var ErrInsufficientCoins = errors.New("casino: insufficient coins")

const (
	CryptoBuy = "buy"
	CryptoSell = "sell"
)

type CryptoTradeResult struct {
	Trade model.CasinoCryptoTrade
	Balance int64
	// Units: how many of that coin the player holds after the trade.
	Units int64
	// Replayed — this request had already been traded; nothing changed.
	Replayed bool
}

func findCryptoTradeByRequest(tx *gorm.DB, userId uint, requestId string) (*model.CasinoCryptoTrade, error) {
	trades := []model.CasinoCryptoTrade{}
	if err := tx.Where("user_id = ? AND request_id = ?", userId, requestId).Limit(1).Find(&trades).Error; (err != nil) {
		return nil, err
	}
	if (len(trades) == 0) {
		return nil, nil
	}

	return &trades[0], nil
}

// BuyCrypto spends money on symbol at usdPrice (priceText as the feed
// wrote it) in one locked transaction: debit the money, add the coins,
// record the trade. The fee and rounding are casino.CoinsForMoney's.
func BuyCrypto(userId uint, requestId string, symbol string, money int64, usdPrice *big.Rat, priceText string) (*CryptoTradeResult, error) {
	if (!casino.IsCryptoSymbol(symbol)) {
		return nil, fmt.Errorf("casino: unknown coin %q", symbol)
	}
	units, err := casino.CoinsForMoney(money, usdPrice)
	if (err != nil) {
		return nil, err
	}

	return cryptoTrade(userId, requestId, func(tx *gorm.DB) (*model.CasinoCryptoTrade, error) {
		trade := model.CasinoCryptoTrade{UserId: userId, RequestId: requestId, Symbol: symbol, Side: CryptoBuy, Money: money, Units: units, Price: priceText}
		if err := tx.Create(&trade).Error; (err != nil) {
			return nil, err
		}
		if _, err := casinoDebit(tx, userId, money, model.CasinoKindCryptoBuy+":"+symbol, &trade.Id, fmt.Sprintf("crypto:%d", trade.Id)); (err != nil) {
			return nil, err
		}

		err := tx.Exec(`INSERT INTO casino_crypto_holdings (user_id, symbol, units, updated) VALUES (?, ?, ?, now())
			ON CONFLICT (user_id, symbol) DO UPDATE SET units = casino_crypto_holdings.units + EXCLUDED.units, updated = now()`,
			userId, symbol, units).Error

		return &trade, err
	})
}

// SellCrypto sells units of symbol at usdPrice in one locked transaction:
// take the coins (a conditional UPDATE — never more than held), credit the
// money, record the trade. The fee and rounding are casino.MoneyForCoins'.
func SellCrypto(userId uint, requestId string, symbol string, units int64, usdPrice *big.Rat, priceText string) (*CryptoTradeResult, error) {
	if (!casino.IsCryptoSymbol(symbol)) {
		return nil, fmt.Errorf("casino: unknown coin %q", symbol)
	}
	money, err := casino.MoneyForCoins(units, usdPrice)
	if (err != nil) {
		return nil, err
	}

	return cryptoTrade(userId, requestId, func(tx *gorm.DB) (*model.CasinoCryptoTrade, error) {
		left := []int64{}
		err := tx.Raw(`UPDATE casino_crypto_holdings SET units = units - ?, updated = now()
			WHERE user_id = ? AND symbol = ? AND units >= ?
			RETURNING units`, units, userId, symbol, units).Scan(&left).Error
		if (err != nil) {
			return nil, err
		}
		if (len(left) == 0) {
			return nil, ErrInsufficientCoins
		}

		trade := model.CasinoCryptoTrade{UserId: userId, RequestId: requestId, Symbol: symbol, Side: CryptoSell, Money: money, Units: units, Price: priceText}
		if err := tx.Create(&trade).Error; (err != nil) {
			return nil, err
		}
		if _, err := casinoCredit(tx, userId, money, model.CasinoKindCryptoSell+":"+symbol, &trade.Id, fmt.Sprintf("crypto:%d", trade.Id)); (err != nil) {
			return nil, err
		}

		return &trade, nil
	})
}

// cryptoTrade runs trade under the user's lock unless requestId was
// already traded, then reads the resulting balance and holding.
func cryptoTrade(userId uint, requestId string, trade func(tx *gorm.DB) (*model.CasinoCryptoTrade, error)) (*CryptoTradeResult, error) {
	if (!validRequestId(requestId)) {
		return nil, errors.New("casino: invalid request id")
	}

	db := database.GetDb()
	result := CryptoTradeResult{}

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		done, err := findCryptoTradeByRequest(tx, userId, requestId)
		if (err != nil) {
			return err
		}
		if (done != nil) {
			result.Trade = *done
			result.Replayed = true
			return nil
		}

		made, err := trade(tx)
		if (err != nil) {
			return err
		}
		result.Trade = *made
		return nil
	})
	if (err != nil) {
		return nil, err
	}

	if result.Balance, err = CasinoBalance(userId); (err != nil) {
		return nil, err
	}
	holdings, err := FindCryptoHoldings(userId)
	if (err != nil) {
		return nil, err
	}
	result.Units = holdings[result.Trade.Symbol]

	return &result, nil
}

// validRequestId: 8–64 letters, digits and dashes — what the page sends.
func validRequestId(requestId string) bool {
	if (len(requestId) < 8 || len(requestId) > 64) {
		return false
	}
	for _, r := range requestId {
		if (!(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '-') {
			return false
		}
	}

	return true
}

// FindCryptoHoldings: units held per symbol (missing means none).
func FindCryptoHoldings(userId uint) (map[string]int64, error) {
	db := database.GetDb()
	holdings := []model.CasinoCryptoHolding{}
	if err := db.Where("user_id = ?", userId).Find(&holdings).Error; (err != nil) {
		return nil, err
	}

	result := map[string]int64{}
	for _, holding := range holdings {
		result[holding.Symbol] = holding.Units
	}

	return result, nil
}

// FindCryptoTrades returns the user's latest trades, newest first.
func FindCryptoTrades(userId uint, limit int) ([]model.CasinoCryptoTrade, error) {
	db := database.GetDb()
	trades := []model.CasinoCryptoTrade{}
	err := db.Where("user_id = ?", userId).Order("created DESC, id DESC").Limit(limit).Find(&trades).Error

	return trades, err
}

type CasinoTopHolding struct {
	CasinoTopPlayer
	Units int64
}

// FindTopCryptoHolders returns who holds the most of symbol, empty
// holdings left out.
func FindTopCryptoHolders(symbol string, limit int) ([]CasinoTopHolding, error) {
	db := database.GetDb()
	rows := []CasinoTopHolding{}
	err := db.Raw(`
		SELECT holdings.user_id, holdings.units, `+latestPlayerColumns+`
		FROM casino_crypto_holdings holdings
		`+latestPlayerJoin("holdings.user_id")+`
		WHERE holdings.symbol = ? AND holdings.units > 0
		ORDER BY holdings.units DESC, holdings.user_id
		LIMIT ?
	`, symbol, limit).Scan(&rows).Error

	return rows, err
}

// FindCryptoTradesSince: the user's trades of symbol since since, oldest
// first — for marking them on the price chart.
func FindCryptoTradesSince(userId uint, symbol string, since time.Time) ([]model.CasinoCryptoTrade, error) {
	db := database.GetDb()
	trades := []model.CasinoCryptoTrade{}
	err := db.Where("user_id = ? AND symbol = ? AND created >= ?", userId, symbol, since).Order("created, id").Find(&trades).Error

	return trades, err
}
