package repository

import (
	"errors"
	"time"

	"jiqiren/bot/database"
	"jiqiren/bot/database/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FindBattleSnapshot returns nil, nil when there's no snapshot yet.
func FindBattleSnapshot(squadId uint, battleDate time.Time) (*model.BattleSnapshot, error) {
	db := database.GetDb()
	snapshot := model.BattleSnapshot{}
	err := db.Where("squad_id = ? AND battle_date = ?", squadId, battleDate).First(&snapshot).Error
	if (errors.Is(err, gorm.ErrRecordNotFound)) {
		return nil, nil
	}
	if (err != nil) {
		return nil, err
	}

	return &snapshot, nil
}

// FindBattleSnapshotsInRange loads a squad's snapshots with from <=
// battle_date < to, newest first, without the big Details column.
func FindBattleSnapshotsInRange(squadId uint, from time.Time, to time.Time) ([]model.BattleSnapshot, error) {
	db := database.GetDb()
	snapshots := []model.BattleSnapshot{}
	err := db.Select("id", "fraction_id", "squad_id", "battle_date", "summary").
		Where("squad_id = ? AND battle_date >= ? AND battle_date < ?", squadId, from, to).
		Order("battle_date DESC").Find(&snapshots).Error

	return snapshots, err
}

// SaveBattleSnapshot inserts or, for the same squad and battle, replaces
// both JSON objects.
func SaveBattleSnapshot(snapshot *model.BattleSnapshot) error {
	db := database.GetDb()
	return db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "squad_id"}, {Name: "battle_date"}},
		DoUpdates: clause.AssignmentColumns([]string{"summary", "details", "updated_at"}),
	}).Create(snapshot).Error
}

// FindFractionBattleSnapshotsInRange is FindBattleSnapshotsInRange across
// every squad of a fraction, oldest squad id first within a day.
func FindFractionBattleSnapshotsInRange(fractionId uint, from time.Time, to time.Time) ([]model.BattleSnapshot, error) {
	db := database.GetDb()
	snapshots := []model.BattleSnapshot{}
	err := db.Select("id", "fraction_id", "squad_id", "battle_date", "summary").
		Where("fraction_id = ? AND battle_date >= ? AND battle_date < ?", fractionId, from, to).
		Order("battle_date DESC, squad_id").Find(&snapshots).Error

	return snapshots, err
}

// FindFractionBattleSnapshots loads one battle's full snapshots for every
// squad of a fraction.
func FindFractionBattleSnapshots(fractionId uint, battleDate time.Time) ([]model.BattleSnapshot, error) {
	db := database.GetDb()
	snapshots := []model.BattleSnapshot{}
	err := db.Where("fraction_id = ? AND battle_date = ?", fractionId, battleDate).
		Order("squad_id").Find(&snapshots).Error

	return snapshots, err
}
