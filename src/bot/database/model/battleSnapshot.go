package model

import "time"

// BattleSnapshot archives one squad's battle: Summary is the small JSON
// object for the month list, Details the full one for the battle's own
// page (see package battlearchive for both shapes). BattleDate is the MSK
// calendar day as a UTC-midnight date, same as Report.BattleDate.
//
// The scheduler creates it at the battle — that's when the roster and the
// target are frozen — and keeps refreshing it as reports come in until
// the next battle.
type BattleSnapshot struct {
	Id         uint      `gorm:"primaryKey"`
	FractionId uint      `gorm:"index"`
	SquadId    uint      `gorm:"uniqueIndex:idx_battle_snapshot_squad_date,priority:1"`
	BattleDate time.Time `gorm:"uniqueIndex:idx_battle_snapshot_squad_date,priority:2"`
	Summary    string    `gorm:"type:text"`
	Details    string    `gorm:"type:text"`
	CreatedAt  time.Time `gorm:"autoCreateTime"`
	UpdatedAt  time.Time `gorm:"autoUpdateTime"`
}
