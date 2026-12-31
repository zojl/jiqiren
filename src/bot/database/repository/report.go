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
