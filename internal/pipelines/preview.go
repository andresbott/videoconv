package pipelines

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Limits of the stored previews; the store's column sizes mirror them.
const (
	// MaxPreviewsPerPipeline is how many previews a pipeline keeps; storing
	// one more drops the oldest.
	MaxPreviewsPerPipeline = 5
	// MaxPreviewItems is how many inputs, outputs and item errors a stored
	// preview keeps of each.
	MaxPreviewItems = 1000
	// MaxPreviewErrorLen is how many characters of the error a stored preview
	// keeps.
	MaxPreviewErrorLen = 1000
)

// PreviewStatus is how a preview ended.
type PreviewStatus string

// The ends of a preview.
const (
	PreviewComplete PreviewStatus = "complete"
	PreviewFailed   PreviewStatus = "failed"
	PreviewCanceled PreviewStatus = "canceled"
)

// Preview is the stored result of a preview run, kept by the id of the job
// run that made it. A failed or canceled preview keeps what it found until it
// stopped. The lists hold at most MaxPreviewItems each; InputsTotal and
// OutputsTotal count what was found, and Truncated tells that a list was cut.
type Preview struct {
	RunID, PipelineID string
	Status            PreviewStatus
	Error             string
	CreatedAt         time.Time
	PreviewResult
	InputsTotal, OutputsTotal int
	Truncated                 bool
}

// Preview dry-runs a stored pipeline with the given property values: nothing
// is written, and the inputs found and the outputs planned are logged and
// stored as the preview of run runID, read back with GetPreview. It checks
// and fails like Execute, so handled failures alone do not fail it; the
// preview is stored whether it completes, fails or is canceled, unless the
// pipeline is gone. A pipeline keeps its last MaxPreviewsPerPipeline previews.
func (s *Service) Preview(ctx context.Context, runID, pipelineID string, props map[string]any, log *slog.Logger) (err error) {
	var res PreviewResult
	defer func() {
		pv := Preview{RunID: runID, PipelineID: pipelineID, Status: PreviewComplete, PreviewResult: res}
		switch {
		case err == nil:
		case ctx.Err() != nil:
			pv.Status = PreviewCanceled
		default:
			pv.Status, pv.Error = PreviewFailed, err.Error()
		}
		if serr := s.savePreview(context.WithoutCancel(ctx), pv); serr != nil {
			log.Error("store preview: " + serr.Error())
			err = errors.Join(err, serr)
		}
	}()

	p, err := s.runnable(ctx, pipelineID, props, log)
	if err != nil {
		return err
	}
	log.Info(fmt.Sprintf("previewing pipeline %q", p.Name))
	res, err = PreviewDocument(ctx, p.Graph, props, s.prober)
	for _, f := range res.Inputs {
		log.Info("input " + f.Path)
	}
	for _, f := range res.Outputs {
		log.Info("would write " + f.Path)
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
	log.Info(fmt.Sprintf("done: %d input(s), %d planned output(s), %d handled failure(s)",
		len(res.Inputs), len(res.Outputs), len(res.Errors)))
	return nil
}

// GetPreview returns the preview run runID made of pipeline pipelineID, or
// ErrNotFound when there is none, also when the run previewed another one.
func (s *Service) GetPreview(ctx context.Context, pipelineID, runID string) (Preview, error) {
	var r previewRow
	err := s.db.WithContext(ctx).Where("run_id = ? AND pipeline_id = ?", runID, pipelineID).Take(&r).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return Preview{}, ErrNotFound
	case err != nil:
		return Preview{}, fmt.Errorf("select preview: %w", err)
	}
	return r.toPreview()
}

// savePreview stores pv, replacing a row of the same run, and drops the
// pipeline's previews beyond MaxPreviewsPerPipeline, in one transaction. It
// stores nothing when the pipeline is gone; the pipeline row is locked, so a
// concurrent Delete either runs first or removes this preview too.
func (s *Service) savePreview(ctx context.Context, pv Preview) error {
	row, err := toPreviewRow(pv, dbTime(s.now()))
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, err := s.get(tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}), pv.PipelineID)
		switch {
		case errors.Is(err, ErrNotFound):
			return nil
		case err != nil:
			return err
		}
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
			return fmt.Errorf("write preview: %w", err)
		}
		var ids []string
		err = tx.Model(&previewRow{}).Where("pipeline_id = ?", pv.PipelineID).
			Order("created_at DESC, run_id ASC").Pluck("run_id", &ids).Error
		if err != nil {
			return fmt.Errorf("select previews: %w", err)
		}
		if len(ids) <= MaxPreviewsPerPipeline {
			return nil
		}
		if err := tx.Where("run_id IN ?", ids[MaxPreviewsPerPipeline:]).Delete(&previewRow{}).Error; err != nil {
			return fmt.Errorf("prune previews: %w", err)
		}
		return nil
	})
}
