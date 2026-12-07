package pipelines

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Cfg holds the dependencies of the Service.
type Cfg struct {
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
	// Prober reads the media of the files load folder finds; nil fails every
	// load folder with ErrProberUnavailable.
	Prober Prober
}

// Service manages the pipelines and their previews; it is the only code that
// touches the pipelines and pipeline_previews tables.
type Service struct {
	db     *gorm.DB
	now    func() time.Time
	prober Prober
}

func errDuplicateName() error {
	return &ValidationError{Errors: []FieldError{{Field: "name", Msg: "a pipeline with this name already exists"}}}
}

// New migrates the pipelines and pipeline_previews tables.
func New(db *gorm.DB, cfg Cfg) (*Service, error) {
	if db == nil {
		return nil, errors.New("pipelines: db is required")
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	prober := cfg.Prober
	if prober == nil {
		prober = UnavailableProber(errors.New("no prober configured"))
	}
	if err := db.AutoMigrate(&pipelineRow{}, &previewRow{}); err != nil {
		return nil, fmt.Errorf("pipelines: migrate: %w", err)
	}
	return &Service{db: db, now: now, prober: prober}, nil
}

// Catalogue returns the node types a graph can use.
func (s *Service) Catalogue() []NodeType { return Catalogue() }

// List returns every pipeline, ordered by name.
func (s *Service) List(ctx context.Context) ([]Summary, error) {
	var rows []pipelineRow
	if err := s.db.WithContext(ctx).Order("name ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("select pipelines: %w", err)
	}
	out := make([]Summary, 0, len(rows))
	for _, r := range rows {
		p, err := r.toPipeline()
		if err != nil {
			return nil, err
		}
		out = append(out, Summary{
			ID: p.ID, Name: p.Name, Description: p.Description,
			NodeCount: len(p.Graph.Nodes), Valid: p.Valid, UpdatedAt: p.UpdatedAt,
		})
	}
	return out, nil
}

// Get returns one pipeline, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (Pipeline, error) {
	r, err := s.get(s.db.WithContext(ctx), id)
	if err != nil {
		return Pipeline{}, err
	}
	return r.toPipeline()
}

func (s *Service) get(tx *gorm.DB, id string) (pipelineRow, error) {
	var r pipelineRow
	err := tx.Where("id = ?", id).Take(&r).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return pipelineRow{}, ErrNotFound
	case err != nil:
		return pipelineRow{}, fmt.Errorf("select pipeline: %w", err)
	}
	return r, nil
}

// Create validates and stores a new pipeline. A graph with problems is saved.
func (s *Service) Create(ctx context.Context, in Input) (Pipeline, error) {
	in, err := normalize(in)
	if err != nil {
		return Pipeline{}, err
	}
	t := dbTime(s.now())
	row, err := toRow(uuid.NewString(), in, t, t)
	if err != nil {
		return Pipeline{}, err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkNameFree(tx, in.Name, ""); err != nil {
			return err
		}
		return insertErr(tx.Create(&row).Error)
	})
	if err != nil {
		return Pipeline{}, err
	}
	return row.toPipeline()
}

// Update replaces a pipeline in full.
func (s *Service) Update(ctx context.Context, id string, in Input) (Pipeline, error) {
	in, verr := normalize(in)
	var row pipelineRow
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
		row, err = toRow(id, in, old.CreatedAt, dbTime(s.now()))
		if err != nil {
			return err
		}
		return insertErr(tx.Model(&pipelineRow{ID: id}).Select("*").Updates(&row).Error)
	})
	if err != nil {
		return Pipeline{}, err
	}
	return row.toPipeline()
}

// Validate checks doc as saving would and stores nothing: a broken document
// shape is a *ValidationError with the fields Create and Update name, and
// any other broken rule is a problem of the answer.
func (s *Service) Validate(doc Document) (Validation, error) {
	var errs fieldErrors
	doc = prepareGraph(&errs, doc)
	if len(errs) > 0 {
		return Validation{}, &ValidationError{Errors: errs}
	}
	probs := problems(doc)
	return Validation{Valid: len(probs) == 0, Problems: probs}, nil
}

// Delete removes a pipeline and its previews, or answers ErrNotFound.
func (s *Service) Delete(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The pipeline goes first: its row lock waits for a preview being
		// stored (savePreview), whose row the next statement then sees.
		res := tx.Where("id = ?", id).Delete(&pipelineRow{})
		if res.Error != nil {
			return fmt.Errorf("delete pipeline: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrNotFound
		}
		if err := tx.Where("pipeline_id = ?", id).Delete(&previewRow{}).Error; err != nil {
			return fmt.Errorf("delete previews: %w", err)
		}
		return nil
	})
}

// ErrInvalid is returned by Execute for a pipeline whose graph has problems.
var ErrInvalid = errors.New("pipeline is not valid")

// Execute runs a stored pipeline with the given property values and logs what
// it does: one line per output written and per failed item, a warning for a
// handled failure (the item went on to a wired error output). It fails when
// the pipeline is missing (ErrNotFound) or not valid (ErrInvalid), when a
// property has no value or a wrong one (a *ValidationError, one error line
// per property in the log), when the run cannot start, and when an item
// failed unhandled; handled failures do not fail it.
func (s *Service) Execute(ctx context.Context, id string, props map[string]any, log *slog.Logger) error {
	p, err := s.runnable(ctx, id, props, log)
	if err != nil {
		return err
	}
	log.Info(fmt.Sprintf("running pipeline %q", p.Name))
	res, err := RunDocument(ctx, p.Graph, props, s.prober)
	for _, o := range res.Outputs {
		log.Info("wrote " + o)
	}
	logItemErrors(log, res.Errors)
	if err != nil {
		return err
	}
	unhandled := unhandledCount(res.Errors)
	if unhandled > 0 {
		return fmt.Errorf("%d item(s) failed", unhandled)
	}
	// Every failure left is a handled one.
	log.Info(fmt.Sprintf("done: %d output(s), %d handled failure(s)", len(res.Outputs), len(res.Errors)))
	return nil
}

// runnable returns pipeline id when it can run with props: it exists
// (ErrNotFound), is valid (ErrInvalid, one log line per problem) and every
// property has a value of its type (a *ValidationError, one log line per
// property).
func (s *Service) runnable(ctx context.Context, id string, props map[string]any, log *slog.Logger) (Pipeline, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return Pipeline{}, err
	}
	if !p.Valid {
		for _, pr := range p.Problems {
			log.Error("problem", slog.String("pointer", pr.Pointer), slog.String("detail", pr.Msg))
		}
		return Pipeline{}, fmt.Errorf("%s: %w", p.Name, ErrInvalid)
	}
	if err := p.CheckProperties(props); err != nil {
		logPropertyErrors(log, err)
		return Pipeline{}, err
	}
	return p, nil
}

// logItemErrors writes one line per failed item, and one per source that
// failed to emit (Item -1): a warning for a handled failure, an error for any
// other.
func logItemErrors(log *slog.Logger, errs []ItemError) {
	for _, e := range errs {
		switch {
		case e.Handled:
			log.Warn(fmt.Sprintf("item %d of %s failed in node %s: %s; sent to the error output",
				e.Item, e.Source, e.NodeID, e.Msg))
		case e.Item < 0:
			log.Error(fmt.Sprintf("source %s failed in node %s: %s", e.Source, e.NodeID, e.Msg))
		default:
			log.Error(fmt.Sprintf("item %d of %s failed in node %s: %s", e.Item, e.Source, e.NodeID, e.Msg))
		}
	}
}

// unhandledCount returns how many of errs are unhandled failures, the ones
// that fail a run or a preview.
func unhandledCount(errs []ItemError) int {
	n := 0
	for _, e := range errs {
		if !e.Handled {
			n++
		}
	}
	return n
}

// logPropertyErrors writes one error line per property a *ValidationError
// from CheckProperties names; any other error is the caller's to report.
func logPropertyErrors(log *slog.Logger, err error) {
	var verr *ValidationError
	if !errors.As(err, &verr) {
		return
	}
	unescape := strings.NewReplacer("~1", "/", "~0", "~")
	for _, fe := range verr.Errors {
		name := unescape.Replace(strings.TrimPrefix(fe.Field, "properties/"))
		log.Error(fmt.Sprintf("property %q: %s", name, fe.Msg))
	}
}

// checkNameFree fails when a pipeline other than exceptID has name.
func checkNameFree(tx *gorm.DB, name, exceptID string) error {
	var n int64
	if err := tx.Model(&pipelineRow{}).Where("name = ? AND id <> ?", name, exceptID).Count(&n).Error; err != nil {
		return fmt.Errorf("count pipelines by name: %w", err)
	}
	if n > 0 {
		return errDuplicateName()
	}
	return nil
}

// insertErr maps a unique-index clash onto the duplicate-name validation error.
func insertErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return errDuplicateName()
	default:
		return fmt.Errorf("write pipeline: %w", err)
	}
}
