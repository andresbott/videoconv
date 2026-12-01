package profiles

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Cfg holds the dependencies of the Service.
type Cfg struct {
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
}

// Service manages the conversion profiles; it is the only code that touches
// the profiles table.
type Service struct {
	db  *gorm.DB
	now func() time.Time
}

// errDuplicateName is the validation error of a name another profile has.
func errDuplicateName() error {
	return &ValidationError{Errors: []FieldError{{Field: "name", Msg: "a profile with this name already exists"}}}
}

// starters are the profiles a fresh install gets, after the old CLI's
// templates in zarf/templates.
func starters() []Input {
	tiers := func(in Input) Input {
		in.BitrateSmall, in.BitrateMedium, in.BitrateHigh = ptr[int64](1500000), ptr[int64](1900000), ptr[int64](2200000)
		in.MaxHeight = ptr(1080)
		return in
	}
	return []Input{
		tiers(Input{Name: "H.265 VAAPI", VideoCodec: CodecH265, Encoder: EncoderVAAPI, Container: ContainerMKV,
			QualityMode: ModeBitrateByHeight, H265Profile: H265Auto, CopySubtitles: true}),
		tiers(Input{Name: "H.265 NVENC", VideoCodec: CodecH265, Encoder: EncoderNVENC, Container: ContainerMKV,
			QualityMode: ModeBitrateByHeight, H265Profile: H265Main, CopySubtitles: false}),
	}
}

func ptr[T any](v T) *T { return &v }

// New migrates the profiles table. Only when it had to create the table does
// it add the starter profiles, so deleting them is permanent.
func New(db *gorm.DB, cfg Cfg) (*Service, error) {
	if db == nil {
		return nil, errors.New("profiles: db is required")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	s := &Service{db: db, now: now}

	fresh := !db.Migrator().HasTable(&profileRow{})
	if err := db.AutoMigrate(&profileRow{}); err != nil {
		return nil, fmt.Errorf("profiles: migrate: %w", err)
	}
	if fresh {
		for _, in := range starters() {
			if _, err := s.Create(context.Background(), in); err != nil {
				return nil, fmt.Errorf("profiles: seed %q: %w", in.Name, err)
			}
		}
	}
	return s, nil
}

// List returns every profile, ordered by name.
func (s *Service) List(ctx context.Context) ([]Profile, error) {
	var rows []profileRow
	if err := s.db.WithContext(ctx).Order("name ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("select profiles: %w", err)
	}
	out := make([]Profile, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.toProfile())
	}
	return out, nil
}

// Get returns one profile, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (Profile, error) {
	r, err := s.get(s.db.WithContext(ctx), id)
	if err != nil {
		return Profile{}, err
	}
	return r.toProfile(), nil
}

func (s *Service) get(tx *gorm.DB, id string) (profileRow, error) {
	var r profileRow
	err := tx.Where("id = ?", id).Take(&r).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return profileRow{}, ErrNotFound
	case err != nil:
		return profileRow{}, fmt.Errorf("select profile: %w", err)
	}
	return r, nil
}

// Create validates and stores a new profile.
func (s *Service) Create(ctx context.Context, in Input) (Profile, error) {
	in, err := normalize(in)
	if err != nil {
		return Profile{}, err
	}
	t := dbTime(s.now())
	row := toRow(uuid.NewString(), in, t, t)
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkNameFree(tx, in.Name, ""); err != nil {
			return err
		}
		return insertErr(tx.Create(&row).Error)
	})
	if err != nil {
		return Profile{}, err
	}
	return row.toProfile(), nil
}

// Update replaces every setting of a profile; numbers of other quality modes
// end up cleared.
func (s *Service) Update(ctx context.Context, id string, in Input) (Profile, error) {
	in, verr := normalize(in)
	var row profileRow
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		old, err := s.get(tx, id)
		if err != nil {
			return err
		}
		if verr != nil {
			return verr
		}
		if err := checkNameFree(tx, in.Name, id); err != nil {
			return err
		}
		row = toRow(id, in, old.CreatedAt, dbTime(s.now()))
		// Select("*") writes the nil numbers too, clearing the other modes'.
		return insertErr(tx.Model(&profileRow{ID: id}).Select("*").Updates(&row).Error)
	})
	if err != nil {
		return Profile{}, err
	}
	return row.toProfile(), nil
}

// Delete removes a profile, or answers ErrNotFound.
func (s *Service) Delete(ctx context.Context, id string) error {
	res := s.db.WithContext(ctx).Where("id = ?", id).Delete(&profileRow{})
	if res.Error != nil {
		return fmt.Errorf("delete profile: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// checkNameFree fails when a profile other than exceptID has name.
func checkNameFree(tx *gorm.DB, name, exceptID string) error {
	var n int64
	if err := tx.Model(&profileRow{}).Where("name = ? AND id <> ?", name, exceptID).Count(&n).Error; err != nil {
		return fmt.Errorf("count profiles by name: %w", err)
	}
	if n > 0 {
		return errDuplicateName()
	}
	return nil
}

// insertErr maps a unique-index clash (a concurrent write with the same name)
// onto the duplicate-name validation error.
func insertErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return errDuplicateName()
	default:
		return fmt.Errorf("write profile: %w", err)
	}
}
