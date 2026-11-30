package profiles

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-bumbu/testdbs"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TestMain prepares the databases every test runs against: SQLite always, and
// Postgres (in a container, needs docker) with TESTDBS_ALL=1.
func TestMain(m *testing.M) {
	testdbs.InitCustomDbs(
		[]testdbs.TargetDb{&testdbs.SqliteNoCgo{}},
		[]testdbs.TargetDb{testdbs.NewPostgres("")},
	)
	code := m.Run()
	if err := testdbs.Clean(); err != nil {
		fmt.Fprintf(os.Stderr, "clean test dbs: %v\n", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// forEachDB runs fn once per test database, each with a fresh database of its own.
func forEachDB(t *testing.T, fn func(t *testing.T, db *gorm.DB)) {
	t.Helper()
	for _, target := range testdbs.DBs() {
		t.Run(target.DbType(), func(t *testing.T) {
			fn(t, target.ConnDbName(t.Name()))
		})
	}
}

// clock is a settable test clock.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

var t0 = time.Date(2026, 11, 30, 10, 0, 0, 123456789, time.FixedZone("x", 3600))

func newSvc(t *testing.T, db *gorm.DB) (*Service, *clock) {
	t.Helper()
	c := &clock{t: t0}
	s, err := New(db, Cfg{Now: c.now})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s, c
}

// emptySvc returns a Service whose starter profiles were deleted.
func emptySvc(t *testing.T, db *gorm.DB) (*Service, *clock) {
	t.Helper()
	s, c := newSvc(t, db)
	list, err := s.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if err := s.Delete(context.Background(), p.ID); err != nil {
			t.Fatal(err)
		}
	}
	return s, c
}

func fixedInput(name string) Input {
	return Input{
		Name: name, VideoCodec: CodecH265, Encoder: EncoderSoftware, Container: ContainerMKV,
		QualityMode: ModeFixedBitrate, Bitrate: i64(2000000),
	}
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	var verr *ValidationError
	if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != field {
		t.Fatalf("want a ValidationError on %q, got %v", field, err)
	}
}

func TestNewRequiresDB(t *testing.T) {
	if _, err := New(nil, Cfg{}); err == nil {
		t.Fatal("want an error for a nil db")
	}
}

func TestSeedOnlyOnTableCreation(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		list, err := s.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 2 || list[0].Name != "H.265 NVENC" || list[1].Name != "H.265 VAAPI" {
			t.Fatalf("starters: got %+v", list)
		}
		nv, va := list[0], list[1]
		for _, p := range list {
			if p.VideoCodec != CodecH265 || p.Container != ContainerMKV || p.QualityMode != ModeBitrateByHeight ||
				*p.BitrateSmall != 1500000 || *p.BitrateMedium != 1900000 || *p.BitrateHigh != 2200000 ||
				p.MaxHeight == nil || *p.MaxHeight != 1080 || p.Bitrate != nil || p.QualityLevel != nil {
				t.Errorf("starter %q: got %+v", p.Name, p)
			}
		}
		if nv.Encoder != EncoderNVENC || nv.CopySubtitles || nv.H265Profile != H265Main {
			t.Errorf("NVENC starter: got %+v", nv)
		}
		if va.Encoder != EncoderVAAPI || !va.CopySubtitles || va.H265Profile != H265Auto {
			t.Errorf("VAAPI starter: got %+v", va)
		}

		for _, p := range list {
			if err := s.Delete(ctx, p.ID); err != nil {
				t.Fatal(err)
			}
		}
		s2, _ := newSvc(t, db)
		list, err = s2.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 0 {
			t.Fatalf("starters came back after a restart: %+v", list)
		}
	})
}

func TestCreateGetList(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := emptySvc(t, db)
		p, err := s.Create(ctx, fixedInput("Fast"))
		if err != nil {
			t.Fatal(err)
		}
		if p.ID == "" || p.H265Profile != H265Auto {
			t.Fatalf("created: %+v", p)
		}
		wantTime := t0.UTC().Truncate(time.Microsecond)
		got, err := s.Get(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !got.CreatedAt.Equal(wantTime) || got.CreatedAt.Location() != time.UTC || !got.UpdatedAt.Equal(wantTime) {
			t.Errorf("times: got %v / %v, want %v UTC", got.CreatedAt, got.UpdatedAt, wantTime)
		}
		if got.Name != "Fast" || got.Bitrate == nil || *got.Bitrate != 2000000 || got.BitrateSmall != nil || got.MaxHeight != nil {
			t.Errorf("got %+v", got)
		}
		list, err := s.List(ctx)
		if err != nil || len(list) != 1 || list[0].ID != p.ID {
			t.Fatalf("list: %+v, %v", list, err)
		}
	})
}

func TestListEmptyIsNotNil(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		s, _ := emptySvc(t, db)
		list, err := s.List(context.Background())
		if err != nil || list == nil || len(list) != 0 {
			t.Fatalf("got %#v, %v", list, err)
		}
	})
}

func TestCreateInvalid(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := emptySvc(t, db)
		_, err := s.Create(ctx, fixedInput(""))
		wantField(t, err, "name")
		list, _ := s.List(ctx)
		if len(list) != 0 {
			t.Fatalf("an invalid profile was stored: %+v", list)
		}
	})
}

func TestNameTrimmedAndUnique(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := emptySvc(t, db)
		if _, err := s.Create(ctx, fixedInput("Foo")); err != nil {
			t.Fatal(err)
		}
		_, err := s.Create(ctx, fixedInput("  Foo "))
		wantField(t, err, "name")
	})
}

func TestUpdateKeepsOwnName(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, c := emptySvc(t, db)
		in := fixedInput("Foo")
		in.QualityMode, in.Bitrate = ModeBitrateByHeight, nil
		in.BitrateSmall, in.BitrateMedium, in.BitrateHigh = i64(1), i64(2), i64(3)
		p, err := s.Create(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		c.t = t0.Add(time.Hour)
		upd := fixedInput("Foo")
		upd.QualityMode, upd.Bitrate, upd.QualityLevel = ModeQualityLevel, nil, ip(22)
		if _, err := s.Update(ctx, p.ID, upd); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.BitrateSmall != nil || got.BitrateMedium != nil || got.BitrateHigh != nil ||
			got.QualityLevel == nil || *got.QualityLevel != 22 {
			t.Errorf("numbers after the mode change: %+v", got)
		}
		if !got.CreatedAt.Equal(p.CreatedAt) || !got.UpdatedAt.Equal(c.t.UTC().Truncate(time.Microsecond)) {
			t.Errorf("times: created %v (was %v), updated %v", got.CreatedAt, p.CreatedAt, got.UpdatedAt)
		}
	})
}

func TestUpdateInvalid(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := emptySvc(t, db)
		p, err := s.Create(ctx, fixedInput("Foo"))
		if err != nil {
			t.Fatal(err)
		}
		in := fixedInput("Foo")
		in.Container, in.CopySubtitles = ContainerMP4, true
		_, err = s.Update(ctx, p.ID, in)
		wantField(t, err, "copySubtitles")
	})
}

func TestUpdateRenameClash(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := emptySvc(t, db)
		if _, err := s.Create(ctx, fixedInput("A")); err != nil {
			t.Fatal(err)
		}
		b, err := s.Create(ctx, fixedInput("B"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Update(ctx, b.ID, fixedInput("A"))
		wantField(t, err, "name")
	})
}

func TestNotFound(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		for _, id := range []string{"nope", uuid.NewString()} {
			if _, err := s.Get(ctx, id); !errors.Is(err, ErrNotFound) {
				t.Errorf("Get %q: %v", id, err)
			}
			if _, err := s.Update(ctx, id, fixedInput("X")); !errors.Is(err, ErrNotFound) {
				t.Errorf("Update %q: %v", id, err)
			}
			if err := s.Delete(ctx, id); !errors.Is(err, ErrNotFound) {
				t.Errorf("Delete %q: %v", id, err)
			}
		}
	})
}

func TestDelete(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := emptySvc(t, db)
		p, err := s.Create(ctx, fixedInput("Gone"))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Delete(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Get(ctx, p.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("after delete: %v", err)
		}
	})
}

func TestNameMaxFits(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := emptySvc(t, db)
		name := strings.Repeat("é", MaxNameLen)
		p, err := s.Create(ctx, fixedInput(name))
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, p.ID)
		if err != nil || got.Name != name {
			t.Fatalf("got %q, %v", got.Name, err)
		}
	})
}
