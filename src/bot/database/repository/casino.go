package repository

import (
	"errors"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database"
	"jiqiren/bot/database/model"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// Casino money rules:
//
//   - A balance changes only together with a ledger entry, in one
//     transaction — so balance == SUM(ledger.amount) per user.
//   - Credits run under the user's row lock (lockUser) and check the
//     idempotency key first: whatever arrives concurrently for the same
//     user (two copies of a report, a report and a late profile) is
//     serialized, and each operation is applied at most once.
//   - Debits never read-then-write in Go: a single conditional UPDATE
//     (balance >= amount) both checks and spends. Postgres re-evaluates the
//     WHERE on the latest row version after waiting for a concurrent
//     writer, so two spends can't both use the same money; the CHECK
//     on casino_accounts backs this up.

var ErrInsufficientFunds = errors.New("casino: insufficient funds")
var ErrDuplicateOperation = errors.New("casino: operation already applied")

func lockUser(tx *gorm.DB, userId uint) error {
	return tx.Exec("SELECT id FROM users WHERE id = ? FOR UPDATE", userId).Error
}

func hasLedgerKey(tx *gorm.DB, key string) (bool, error) {
	var count int64
	err := tx.Model(&model.CasinoLedgerEntry{}).Where("idempotency_key = ?", key).Count(&count).Error

	return count > 0, err
}

// casinoCredit adds amount (> 0) to the user's balance, creating the
// account on first use. The caller must hold lockUser. Returns false
// (and changes nothing) when key was already applied.
func casinoCredit(tx *gorm.DB, userId uint, amount int64, kind string, refId *uint, key string) (bool, error) {
	if exists, err := hasLedgerKey(tx, key); (err != nil || exists) {
		return false, err
	}

	var balance int64
	err := tx.Raw(`INSERT INTO casino_accounts (user_id, balance, updated) VALUES (?, ?, now())
		ON CONFLICT (user_id) DO UPDATE SET balance = casino_accounts.balance + EXCLUDED.balance, updated = now()
		RETURNING balance`, userId, amount).Scan(&balance).Error
	if (err != nil) {
		return false, err
	}

	entry := model.CasinoLedgerEntry{
		UserId: userId,
		Amount: amount,
		BalanceAfter: balance,
		Kind: kind,
		RefId: refId,
		IdempotencyKey: key,
	}

	return true, tx.Create(&entry).Error
}

// CasinoDebit spends amount (> 0) from the user's balance in its own
// transaction, or fails with ErrInsufficientFunds leaving it untouched. A
// repeated key fails with ErrDuplicateOperation — e.g. a double-submitted
// bet. Returns the balance after the debit.
func CasinoDebit(userId uint, amount int64, kind string, refId *uint, key string) (int64, error) {
	db := database.GetDb()
	var balance int64

	err := db.Transaction(func(tx *gorm.DB) error {
		var err error
		balance, err = casinoDebit(tx, userId, amount, kind, refId, key)
		return err
	})

	return balance, err
}

// casinoDebit is CasinoDebit inside the caller's transaction. On any
// error the caller must roll back — that's what restores the balance
// when the ledger entry loses a race on its key.
func casinoDebit(tx *gorm.DB, userId uint, amount int64, kind string, refId *uint, key string) (int64, error) {
	if exists, err := hasLedgerKey(tx, key); (err != nil) {
		return 0, err
	} else if (exists) {
		return 0, ErrDuplicateOperation
	}

	balances := []int64{}
	err := tx.Raw(`UPDATE casino_accounts SET balance = balance - ?, updated = now()
		WHERE user_id = ? AND balance >= ?
		RETURNING balance`, amount, userId, amount).Scan(&balances).Error
	if (err != nil) {
		return 0, err
	}
	if (len(balances) == 0) {
		return 0, ErrInsufficientFunds
	}

	entry := model.CasinoLedgerEntry{
		UserId: userId,
		Amount: -amount,
		BalanceAfter: balances[0],
		Kind: kind,
		RefId: refId,
		IdempotencyKey: key,
	}
	if err := tx.Create(&entry).Error; (err != nil) {
		if (isUniqueViolation(err)) {
			return 0, ErrDuplicateOperation
		}
		return 0, err
	}

	return balances[0], nil
}

// GrantCasinoWelcomeBonus credits casino.WelcomeBonus unless the user has
// already had it, and reports whether it was credited now. Called on
// every casino page view: the unlocked key check keeps the usual case to
// one cheap read, the locked one inside the transaction makes two tabs
// opened at once still pay once.
func GrantCasinoWelcomeBonus(userId uint) (bool, error) {
	db := database.GetDb()
	key := casino.WelcomeBonusKey(userId)

	if exists, err := hasLedgerKey(db, key); (err != nil || exists) {
		return false, err
	}

	granted := false
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		var err error
		granted, err = casinoCredit(tx, userId, casino.WelcomeBonus, model.CasinoKindWelcomeBonus, nil, key)
		return err
	})
	if (err != nil) {
		return false, err
	}

	return granted, nil
}

// CasinoBalance is the user's current balance; 0 without an account yet.
func CasinoBalance(userId uint) (int64, error) {
	db := database.GetDb()
	balances := []int64{}
	err := db.Model(&model.CasinoAccount{}).Where("user_id = ?", userId).Pluck("balance", &balances).Error
	if (err != nil || len(balances) == 0) {
		return 0, err
	}

	return balances[0], nil
}

// FindCasinoLedger returns one page of the user's ledger, newest first,
// together with the total number of entries (for paging).
func FindCasinoLedger(userId uint, offset int, limit int) ([]model.CasinoLedgerEntry, int64, error) {
	db := database.GetDb()

	var total int64
	if err := db.Model(&model.CasinoLedgerEntry{}).Where("user_id = ?", userId).Count(&total).Error; (err != nil) {
		return nil, 0, err
	}

	entries := []model.CasinoLedgerEntry{}
	err := db.Where("user_id = ?", userId).
		Order("created DESC, id DESC").
		Offset(offset).
		Limit(limit).
		Find(&entries).Error

	return entries, total, err
}

// CasinoBattleCredit describes what a battle report put on the balance.
type CasinoBattleCredit struct {
	Amount int64
	FullReward int64
	HasProfile bool
}

// StoreReport saves a battle report unless the user already has one for
// that date (stored == false), and — for the last battle only — credits
// its casino reward in the same transaction. The user's row lock makes the
// duplicate check race-free, so two copies of a report forwarded at once
// store (and pay) once. credit is nil when nothing was credited.
func StoreReport(report *model.Report, now time.Time) (stored bool, credit *CasinoBattleCredit, err error) {
	db := database.GetDb()

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, report.UserId); (err != nil) {
			return err
		}

		var count int64
		if err := tx.Model(&model.Report{}).Where("user_id = ? AND battle_date = ?", report.UserId, report.BattleDate).Count(&count).Error; (err != nil) {
			return err
		}
		if (count > 0) {
			return nil
		}

		if err := tx.Create(report).Error; (err != nil) {
			return err
		}
		stored = true

		if (report.BattleDate == nil || !casino.IsLastBattle(*report.BattleDate, now)) {
			return nil
		}

		hasProfile, err := hasProfileForBattle(tx, report.UserId, *report.BattleDate)
		if (err != nil) {
			return err
		}

		full := casino.BattleReward(*report)
		amount := casino.BattleShare(full, hasProfile)
		if (amount <= 0) {
			return nil
		}

		applied, err := casinoCredit(tx, report.UserId, amount, model.CasinoKindBattle, &report.Id, casino.BattleKey(report.UserId, *report.BattleDate))
		if (err != nil) {
			return err
		}
		if (applied) {
			credit = &CasinoBattleCredit{Amount: amount, FullReward: full, HasProfile: hasProfile}
		}

		return nil
	})

	if (err != nil) {
		return false, nil, err
	}

	return stored, credit, nil
}

// TopUpCasinoBattleReward pays the rest of the last battle's reward once a
// pre-battle profile is there — for a player whose report came first and
// got only half. Called after a profile is stored; a no-op when there's
// no report for the last battle, no pre-battle profile, or nothing owed.
// Returns the amount credited.
//
// Runs under the same user lock as StoreReport: the profile is committed
// before this starts, so a concurrent report either sees it (and pays in
// full) or commits first (and this sees the report).
func TopUpCasinoBattleReward(userId uint, now time.Time) (int64, error) {
	db := database.GetDb()
	battleDate := casino.LastBattleDate(now)
	var amount int64

	err := db.Transaction(func(tx *gorm.DB) error {
		if err := lockUser(tx, userId); (err != nil) {
			return err
		}

		reports := []model.Report{}
		if err := tx.Where("user_id = ? AND battle_date = ?", userId, battleDate).Order("id").Limit(1).Find(&reports).Error; (err != nil) {
			return err
		}
		if (len(reports) == 0) {
			return nil
		}
		report := reports[0]

		// Only a report that itself paid (half) for this battle can be
		// topped up. A report stored before the casino existed, or one
		// that paid nothing, has no battle entry — and must not turn the
		// next profile into a full payout for that battle.
		if paid, err := hasLedgerKey(tx, casino.BattleKey(userId, battleDate)); (err != nil || !paid) {
			return err
		}

		hasProfile, err := hasProfileForBattle(tx, userId, battleDate)
		if (err != nil || !hasProfile) {
			return err
		}

		var credited int64
		err = tx.Model(&model.CasinoLedgerEntry{}).
			Where("idempotency_key IN ?", []string{casino.BattleKey(userId, battleDate), casino.BattleTopUpKey(userId, battleDate)}).
			Select("COALESCE(SUM(amount), 0)").Scan(&credited).Error
		if (err != nil) {
			return err
		}

		owed := casino.BattleTopUp(casino.BattleReward(report), credited)
		if (owed <= 0) {
			return nil
		}

		applied, err := casinoCredit(tx, userId, owed, model.CasinoKindBattleTopUp, &report.Id, casino.BattleTopUpKey(userId, battleDate))
		if (applied) {
			amount = owed
		}

		return err
	})

	if (err != nil) {
		return 0, err
	}

	return amount, nil
}

// hasProfileForBattle — the same "profile before this battle" rule as
// FindLastProfileByVkIdForBattleDate, read inside the caller's transaction.
func hasProfileForBattle(tx *gorm.DB, userId uint, battleDate time.Time) (bool, error) {
	after, before := BattleProfileWindow(battleDate)

	var count int64
	err := tx.Model(&model.Profile{}).
		Where("user_id = ? AND message_date < ? AND message_date > ? AND NOT hidden", userId, before, after).
		Count(&count).Error

	return count > 0, err
}

// isUniqueViolation — the postgres driver reports it as
// gorm.ErrDuplicatedKey; a raw PgError is accepted too, in case it doesn't.
func isUniqueViolation(err error) bool {
	if (errors.Is(err, gorm.ErrDuplicatedKey)) {
		return true
	}

	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
