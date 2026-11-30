package jobs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-bumbu/tempo/schedule"
	"github.com/google/uuid"
)

// MaxCronLen caps the length of a cron expression.
const MaxCronLen = 100

// Schedule runs a job whenever Cron fires.
type Schedule struct {
	ID  string
	Job string
	// Cron is the stored 6-field form (seconds first).
	Cron    string
	Enabled bool
	// NextRunAt is when it fires next; zero while it is disabled.
	NextRunAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ScheduleInput holds the fields of a new schedule.
type ScheduleInput struct {
	Cron    string
	Enabled bool
}

// SchedulePatch changes a schedule; a nil field is left as it is.
type SchedulePatch struct {
	Cron    *string
	Enabled *bool
}

// Jobs returns every job of the catalogue with its schedules.
func (s *Service) Jobs(ctx context.Context) ([]Job, error) {
	owned, err := s.schedules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Job, 0, len(s.defs))
	for _, d := range s.defs {
		if d.hidden {
			continue
		}
		j := Job{Name: d.name, Title: d.title, Description: d.description, Schedules: []Schedule{}}
		for _, sc := range owned {
			if sc.Job == d.name {
				j.Schedules = append(j.Schedules, sc)
			}
		}
		out = append(out, j)
	}
	return out, nil
}

// CreateSchedule adds a schedule that runs the job.
func (s *Service) CreateSchedule(ctx context.Context, job string, in ScheduleInput) (Schedule, error) {
	if err := s.checkJob(job); err != nil {
		return Schedule{}, err
	}
	cron, err := validateCron(in.Cron)
	if err != nil {
		return Schedule{}, err
	}
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	owned, err := s.schedules(ctx)
	if err != nil {
		return Schedule{}, err
	}
	n := 0
	for _, sc := range owned {
		if sc.Job == job {
			n++
		}
	}
	if n >= MaxSchedulesPerJob {
		return Schedule{}, ErrTooManySchedules
	}
	info, err := s.sched.Create(ctx, schedule.Schedule{TaskName: job, Cron: cron, Enabled: in.Enabled})
	if err != nil {
		return Schedule{}, fmt.Errorf("create schedule: %w", err)
	}
	return toSchedule(info), nil
}

// UpdateSchedule changes the cron expression or the enabled flag of one of
// the job's schedules.
func (s *Service) UpdateSchedule(ctx context.Context, job, id string, p SchedulePatch) (Schedule, error) {
	if err := s.checkJob(job); err != nil {
		return Schedule{}, err
	}
	var cron string
	if p.Cron != nil {
		c, err := validateCron(*p.Cron)
		if err != nil {
			return Schedule{}, err
		}
		cron = c
	}

	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	info, err := s.jobSchedule(ctx, job, id)
	if err != nil {
		return Schedule{}, err
	}
	// tempo's Update replaces the whole schedule: start from the stored one
	upd := info.Schedule
	if p.Cron != nil {
		upd.Cron = cron
	}
	if p.Enabled != nil {
		upd.Enabled = *p.Enabled
	}
	out, err := s.sched.Update(ctx, upd)
	if errors.Is(err, schedule.ErrScheduleNotFound) {
		return Schedule{}, ErrScheduleNotFound
	}
	if err != nil {
		return Schedule{}, fmt.Errorf("update schedule: %w", err)
	}
	return toSchedule(out), nil
}

// DeleteSchedule deletes one of the job's schedules. Runs it queued already
// are not affected.
func (s *Service) DeleteSchedule(ctx context.Context, job, id string) error {
	if err := s.checkJob(job); err != nil {
		return err
	}
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	info, err := s.jobSchedule(ctx, job, id)
	if err != nil {
		return err
	}
	err = s.sched.Delete(ctx, info.ID)
	if errors.Is(err, schedule.ErrScheduleNotFound) {
		return ErrScheduleNotFound
	}
	if err != nil {
		return fmt.Errorf("delete schedule: %w", err)
	}
	return nil
}

func (s *Service) checkJob(job string) error {
	if _, ok := s.publicDefinition(job); !ok {
		return ErrJobNotFound
	}
	return nil
}

// schedules returns the schedules of every job, oldest first.
func (s *Service) schedules(ctx context.Context) ([]Schedule, error) {
	all, err := s.sched.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list schedules: %w", err)
	}
	out := make([]Schedule, 0, len(all))
	for _, info := range all {
		out = append(out, toSchedule(info))
	}
	slices.SortFunc(out, func(x, y Schedule) int {
		if c := x.CreatedAt.Compare(y.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	return out, nil
}

// jobSchedule returns the schedule id names when it is a schedule of job;
// anything else is ErrScheduleNotFound.
func (s *Service) jobSchedule(ctx context.Context, job, id string) (schedule.ScheduleInfo, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return schedule.ScheduleInfo{}, ErrScheduleNotFound
	}
	info, err := s.sched.Get(ctx, uid)
	if errors.Is(err, schedule.ErrScheduleNotFound) {
		return schedule.ScheduleInfo{}, ErrScheduleNotFound
	}
	if err != nil {
		return schedule.ScheduleInfo{}, fmt.Errorf("read schedule: %w", err)
	}
	if info.TaskName != job {
		return schedule.ScheduleInfo{}, ErrScheduleNotFound
	}
	return info, nil
}

// validateCron checks a cron expression and returns its stored 6-field form.
// Besides being valid, it must fire at most once a minute: the seconds field
// is one number, so a schedule cannot keep the workers busy every second.
func validateCron(expr string) (string, error) {
	expr = strings.TrimSpace(expr)
	switch {
	case expr == "":
		return "", &ValidationError{Field: "cron", Msg: "must not be empty"}
	case utf8.RuneCountInString(expr) > MaxCronLen:
		return "", &ValidationError{Field: "cron", Msg: fmt.Sprintf("must be at most %d characters", MaxCronLen)}
	}
	if err := schedule.ValidateCron(expr); err != nil {
		return "", &ValidationError{Field: "cron", Msg: err.Error()}
	}
	cron := schedule.NormalizeCron(expr)
	seconds := strings.Fields(cron)[0]
	if strings.Trim(seconds, "0123456789") != "" {
		return "", &ValidationError{Field: "cron", Msg: "may fire at most once a minute: the seconds field must be one number"}
	}
	return cron, nil
}

// toSchedule maps a tempo schedule onto a Schedule. Its times are truncated to
// microseconds, the finest every database keeps: tempo returns a created
// schedule with nanoseconds, which Postgres would not give back on a later read.
func toSchedule(info schedule.ScheduleInfo) Schedule {
	sc := Schedule{
		ID:        info.ID.String(),
		Job:       info.TaskName,
		Cron:      info.Cron,
		Enabled:   info.Enabled,
		CreatedAt: utc(info.CreatedAt).Truncate(time.Microsecond),
		UpdatedAt: utc(info.UpdatedAt).Truncate(time.Microsecond),
	}
	if info.NextFireAt != nil {
		sc.NextRunAt = info.NextFireAt.UTC()
	}
	return sc
}
