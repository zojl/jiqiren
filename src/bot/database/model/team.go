package model

import "time"

type Team struct {
	Id uint `gorm:"primaryKey"`
	Name string
	// The size tag here was malformed (no closing quote), so gorm never
	// applied it and the column is plain text; dropped rather than fixed to
	// avoid an unplanned column type change on existing databases.
	// A code is unique within its fraction only: squads are always looked
	// up by code and fraction together.
	Code string `gorm:"uniqueIndex:idx_teams_fraction_code,priority:2"`
	FractionId uint `gorm:"uniqueIndex:idx_teams_fraction_code,priority:1"`
	Fraction Fraction `gorm:"foreignKey:FractionId"`
	ChatId *int64 `gorm:"null"`
	ChatName *string `gorm:"null"`
	TargetToken string `gorm:"size:255"`
	Target *uint `gorm:"null"`
	UpdatedAt time.Time
}