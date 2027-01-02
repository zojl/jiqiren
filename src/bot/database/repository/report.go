package repository

import (
	"time"

	"jiqiren/bot/database"
	"jiqiren/bot/database/model"
)

func FindReportsByUserIdsAndDate(userIds []uint, date *time.Time) ([]model.Report, error) {
	db := database.GetDb()
	reports := []model.Report{}
	err := db.Where("user_id IN ? AND battle_date = ?", userIds, date).Find(&reports).Error
	if (err != nil) {
		return nil, err
	}

	return reports, nil
}

func FindReportsByIds(ids []uint) ([]model.Report, error) {
	reports := []model.Report{}
	if (len(ids) == 0) {
		return reports, nil
	}

	db := database.GetDb()
	err := db.Where("id IN ?", ids).Find(&reports).Error

	return reports, err
}

// FindLatestReportDates returns each user's most recent report moment
// (by MessageDate); users without reports are absent from the map.
func FindLatestReportDates(userIds []uint) (map[uint]time.Time, error) {
	result := make(map[uint]time.Time, len(userIds))
	if (len(userIds) == 0) {
		return result, nil
	}

	rows := []struct {
		UserId uint
		Last   time.Time
	}{}
	db := database.GetDb()
	err := db.Model(&model.Report{}).Select("user_id, MAX(message_date) AS last").
		Where("user_id IN ?", userIds).Group("user_id").Scan(&rows).Error
	if (err != nil) {
		return nil, err
	}

	for _, row := range rows {
		result[row.UserId] = row.Last
	}

	return result, nil
}
