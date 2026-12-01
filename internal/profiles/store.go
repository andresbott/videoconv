package profiles

import (
	"time"
)

// profileRow is the persistence model of a Profile; private to this module.
// Column sizes mirror the validation limits.
type profileRow struct {
	ID            string `gorm:"primaryKey;size:36"`
	Name          string `gorm:"size:64;not null;uniqueIndex:idx_profiles_name"`
	VideoCodec    string `gorm:"size:32;not null"`
	Encoder       string `gorm:"size:32;not null"`
	Container     string `gorm:"size:32;not null"`
	QualityMode   string `gorm:"size:32;not null"`
	H265Profile   string `gorm:"size:32;not null"`
	BitrateSmall  *int64
	BitrateMedium *int64
	BitrateHigh   *int64
	Bitrate       *int64
	QualityLevel  *int
	MaxHeight     *int
	CopySubtitles bool      `gorm:"not null"`
	CreatedAt     time.Time `gorm:"not null;autoCreateTime:false"`
	UpdatedAt     time.Time `gorm:"not null;autoUpdateTime:false"`
}

// TableName pins the table, so renaming the Go type does not move data.
func (profileRow) TableName() string { return "profiles" }

func toRow(id string, in Input, created, updated time.Time) profileRow {
	return profileRow{
		ID: id, Name: in.Name, VideoCodec: in.VideoCodec, Encoder: in.Encoder, Container: in.Container,
		QualityMode: in.QualityMode, H265Profile: in.H265Profile,
		BitrateSmall: in.BitrateSmall, BitrateMedium: in.BitrateMedium, BitrateHigh: in.BitrateHigh,
		Bitrate: in.Bitrate, QualityLevel: in.QualityLevel, MaxHeight: in.MaxHeight,
		CopySubtitles: in.CopySubtitles, CreatedAt: created, UpdatedAt: updated,
	}
}

func (r profileRow) toProfile() Profile {
	return Profile{
		ID: r.ID,
		Input: Input{
			Name: r.Name, VideoCodec: r.VideoCodec, Encoder: r.Encoder, Container: r.Container,
			QualityMode: r.QualityMode, H265Profile: r.H265Profile,
			BitrateSmall: r.BitrateSmall, BitrateMedium: r.BitrateMedium, BitrateHigh: r.BitrateHigh,
			Bitrate: r.Bitrate, QualityLevel: r.QualityLevel, MaxHeight: r.MaxHeight,
			CopySubtitles: r.CopySubtitles,
		},
		// Postgres returns the session's zone; the domain is UTC.
		CreatedAt: r.CreatedAt.UTC(),
		UpdatedAt: r.UpdatedAt.UTC(),
	}
}

// dbTime is t as stored: UTC, truncated to the finest precision every
// supported database keeps.
func dbTime(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }
