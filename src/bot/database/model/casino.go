package model

import "time"

// CasinoAccount is a player's casino balance — one row per user, created
// on the first credit. Balance must only ever change together with a
// CasinoLedgerEntry, in one transaction (see repository/casino.go), so it
// always equals the sum of that user's ledger amounts.
//
// The CHECK is the last line of defense against overdraft: debits are
// already conditional (balance >= amount), but should any code path get it
// wrong, the database refuses rather than letting a balance go negative.
type CasinoAccount struct {
	UserId uint `gorm:"primaryKey;autoIncrement:false"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	Balance int64 `gorm:"not null;default:0;check:chk_casino_accounts_balance_non_negative,balance >= 0"`
	Updated time.Time `gorm:"autoUpdateTime"`
}

const (
	CasinoKindBattle = "battle"
	// CasinoKindBattleTopUp — the rest of a battle reward, credited when
	// the pre-battle profile arrived after the report did.
	CasinoKindBattleTopUp = "battle_top_up"
)

// CasinoLedgerEntry is one movement of casino money, append-only: never
// updated or deleted. Amount is signed (+ credit, − debit).
//
// IdempotencyKey makes every operation happen at most once: a battle
// reward is keyed by user and battle date, so a report forwarded twice —
// even concurrently — is paid once.
type CasinoLedgerEntry struct {
	Id uint `gorm:"primaryKey"`
	UserId uint `gorm:"not null;index:idx_casino_ledger_user_created,priority:1"`
	User *User `gorm:"foreignKey:UserId;constraint:OnDelete:CASCADE"`
	Amount int64 `gorm:"not null"`
	BalanceAfter int64 `gorm:"not null"`
	Kind string `gorm:"not null;size:32"`
	// RefId points at what caused the entry — for battle kinds, the report.
	RefId *uint `gorm:"null"`
	IdempotencyKey string `gorm:"not null;size:128;uniqueIndex"`
	Created time.Time `gorm:"autoCreateTime;index:idx_casino_ledger_user_created,priority:2"`
}
