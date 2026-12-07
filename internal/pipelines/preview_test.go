package pipelines

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
)

func countPreviews(t *testing.T, db *gorm.DB, pipelineID string) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&previewRow{}).Where("pipeline_id = ?", pipelineID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPreviewStoresResult(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		dir := exampleDir(t)
		movie := filepath.Join(dir, "movie.mkv")
		var buf bytes.Buffer
		log := slog.New(slog.NewTextHandler(&buf, nil))
		if err := s.Preview(ctx, "run-1", p.ID, map[string]any{"in": dir}, log); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`previewing pipeline \"Example\"`, "input " + movie, "would write /out/movie.high.mp4",
			"done: 2 input(s), 10 planned output(s)"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("log lacks %q:\n%s", want, buf.String())
			}
		}

		pv, err := s.GetPreview(ctx, p.ID, "run-1")
		if err != nil {
			t.Fatal(err)
		}
		if pv.RunID != "run-1" || pv.PipelineID != p.ID || pv.Status != PreviewComplete || pv.Error != "" ||
			!pv.CreatedAt.Equal(dbTime(t0)) || pv.CreatedAt.Location() != time.UTC {
			t.Errorf("preview = %+v", pv)
		}
		if len(pv.Inputs) != 2 || pv.InputsTotal != 2 || len(pv.Outputs) != 10 || pv.OutputsTotal != 10 ||
			len(pv.Errors) != 0 || pv.Truncated {
			t.Fatalf("lists: %d/%d inputs, %d/%d outputs, %d errors, truncated %v",
				len(pv.Inputs), pv.InputsTotal, len(pv.Outputs), pv.OutputsTotal, len(pv.Errors), pv.Truncated)
		}
		src := fakeMedia("movie.mkv")
		in := pv.Inputs[0]
		if in.Path != movie || in.Source != "" || in.Media.Container != "mkv" || len(in.Media.Tracks) != 4 ||
			in.Media.Tracks[0] != src.Tracks[0] || in.Media.Tracks[3] != src.Tracks[3] ||
			in.Media.DurationSec != src.DurationSec || in.Media.SizeBytes != src.SizeBytes {
			t.Errorf("input = %+v", in)
		}
		out := pv.Outputs[0]
		// The Container holds the re-encoded video, then the source's two audio
		// tracks in AAC, renumbered.
		hevc := mustReencode(t, src, codecHEVC, encodeSettings{Mode: modeFixedBitrate, Bitrate: 5000}).Tracks[0]
		aac := src.audioEncoded(audioAAC(), audioSettings{Channels: "keep", Mono: 96, Stereo: 160, Surround: 384})
		want := []Track{hevc, aac.Tracks[1], aac.Tracks[2]}
		const rate = 5_000_000 + 160_000 + 384_000
		// The store keeps only the track fields a preview shows: no profile or pixel format.
		if out.Path != "/out/movie.high.mp4" || out.Source != movie || out.Media.Container != "mp4" ||
			len(out.Media.Tracks) != 3 || out.Media.BitRate != rate || out.Media.SizeBytes != int64(rate*src.DurationSec/8) {
			t.Errorf("output = %+v", out)
		}
		for i := range min(len(want), len(out.Media.Tracks)) {
			if out.Media.Tracks[i] != toTrackJSON(want[i]).track() {
				t.Errorf("track %d = %+v, want %+v", i, out.Media.Tracks[i], toTrackJSON(want[i]).track())
			}
		}
	})
}

func TestPreviewFailures(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		// movie.mkv and movie.mp4 write the same outputs twice.
		dupDir := videoDir(t, "movie.mkv", "movie.mp4")
		draftP, err := s.Create(ctx, draft("Draft"))
		if err != nil {
			t.Fatal(err)
		}

		tests := []struct {
			name     string
			pipeline string
			props    map[string]any
			errText  string
			outputs  int
			errors   int
			errNode  string // node of the first item error
			errMsg   string // a substring of its message
		}{
			{"missing property", p.ID, nil, "properties/in: a value is required", 0, 0, "", ""},
			{"wrong-typed property", p.ID, map[string]any{"in": 5}, "properties/in", 0, 0, "", ""},
			{"invalid pipeline", draftP.ID, nil, "pipeline is not valid", 0, 0, "", ""},
			{"failed items keep the partial result", p.ID, map[string]any{"in": dupDir}, "5 item(s) failed", 5, 5,
				"save", "already written"},
			{"a missing folder", p.ID, map[string]any{"in": filepath.Join(dupDir, "missing")}, "1 item(s) failed", 0, 1,
				"load", "load folder: "},
		}
		for i, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				runID := fmt.Sprintf("run-%d", i)
				err := s.Preview(ctx, runID, tc.pipeline, tc.props, discard())
				if err == nil || !strings.Contains(err.Error(), tc.errText) {
					t.Fatalf("err = %v, want %q", err, tc.errText)
				}
				pv, err := s.GetPreview(ctx, tc.pipeline, runID)
				if err != nil {
					t.Fatal(err)
				}
				if pv.Status != PreviewFailed || !strings.Contains(pv.Error, tc.errText) ||
					len(pv.Outputs) != tc.outputs || len(pv.Errors) != tc.errors {
					t.Errorf("preview = %+v", pv)
				}
				if tc.errors > 0 && (pv.Errors[0].NodeID != tc.errNode || !strings.Contains(pv.Errors[0].Msg, tc.errMsg)) {
					t.Errorf("item error = %+v", pv.Errors[0])
				}
			})
		}
	})
}

func TestPreviewCanceled(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		s, _ := newSvc(t, db)
		p, err := s.Create(context.Background(), Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := s.Preview(ctx, "run-1", p.ID, map[string]any{"in": exampleDir(t)}, discard()); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		pv, err := s.GetPreview(context.Background(), p.ID, "run-1")
		if err != nil {
			t.Fatal(err)
		}
		if pv.Status != PreviewCanceled {
			t.Errorf("status = %q", pv.Status)
		}
	})
}

func TestPreviewsArePruned(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, c := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		other, err := s.Create(ctx, Input{Name: "Other", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		props := map[string]any{"in": exampleDir(t)}
		if err := s.Preview(ctx, "other-0", other.ID, props, discard()); err != nil {
			t.Fatal(err)
		}
		for i := range MaxPreviewsPerPipeline + 1 {
			c.t = c.t.Add(time.Minute)
			if err := s.Preview(ctx, fmt.Sprintf("run-%d", i), p.ID, props, discard()); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.GetPreview(ctx, p.ID, "run-0"); !errors.Is(err, ErrNotFound) {
			t.Errorf("the oldest preview: err = %v, want ErrNotFound", err)
		}
		for i := 1; i <= MaxPreviewsPerPipeline; i++ {
			if _, err := s.GetPreview(ctx, p.ID, fmt.Sprintf("run-%d", i)); err != nil {
				t.Errorf("run-%d: %v", i, err)
			}
		}
		if n := countPreviews(t, db, p.ID); n != MaxPreviewsPerPipeline {
			t.Errorf("previews = %d", n)
		}
		if _, err := s.GetPreview(ctx, other.ID, "other-0"); err != nil {
			t.Errorf("another pipeline's preview was pruned: %v", err)
		}
	})
}

func TestGetPreviewNotFound(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		other, err := s.Create(ctx, draft("Other"))
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Preview(ctx, "run-1", p.ID, map[string]any{"in": exampleDir(t)}, discard()); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ pipeline, run string }{{other.ID, "run-1"}, {p.ID, "nope"}, {"nope", "run-1"}} {
			if _, err := s.GetPreview(ctx, tc.pipeline, tc.run); !errors.Is(err, ErrNotFound) {
				t.Errorf("GetPreview(%s, %s): err = %v, want ErrNotFound", tc.pipeline, tc.run, err)
			}
		}
	})
}

func TestDeleteRemovesPreviews(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		props := map[string]any{"in": exampleDir(t)}
		if err := s.Preview(ctx, "run-1", p.ID, props, discard()); err != nil {
			t.Fatal(err)
		}
		if err := s.Delete(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
		if n := countPreviews(t, db, p.ID); n != 0 {
			t.Errorf("previews after delete = %d", n)
		}
		// A preview of a deleted pipeline stores nothing.
		if err := s.Preview(ctx, "run-2", p.ID, props, discard()); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
		if n := countPreviews(t, db, p.ID); n != 0 {
			t.Errorf("previews of a deleted pipeline = %d", n)
		}
	})
}

func TestPreviewRowLimits(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, draft("Big"))
		if err != nil {
			t.Fatal(err)
		}
		files := make([]PreviewFile, MaxPreviewItems+1)
		for i := range files {
			files[i] = PreviewFile{Path: fmt.Sprintf("/f/%d.mkv", i), Media: fakeMedia("f.mkv")}
		}
		errs := make([]ItemError, MaxPreviewItems+1)
		pv := Preview{
			RunID: strings.Repeat("r", 36), PipelineID: p.ID, Status: PreviewFailed,
			Error:         strings.Repeat("é", MaxPreviewErrorLen+10),
			PreviewResult: PreviewResult{Inputs: files, Outputs: files[:3], Errors: errs},
		}
		if err := s.savePreview(ctx, pv); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetPreview(ctx, p.ID, pv.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if utf8.RuneCountInString(got.Error) != MaxPreviewErrorLen || !strings.HasPrefix(got.Error, "é") {
			t.Errorf("error is %d runes", utf8.RuneCountInString(got.Error))
		}
		if len(got.Inputs) != MaxPreviewItems || got.InputsTotal != MaxPreviewItems+1 || len(got.Outputs) != 3 ||
			got.OutputsTotal != 3 || len(got.Errors) != MaxPreviewItems || !got.Truncated {
			t.Errorf("%d/%d inputs, %d/%d outputs, %d errors, truncated %v",
				len(got.Inputs), got.InputsTotal, len(got.Outputs), got.OutputsTotal, len(got.Errors), got.Truncated)
		}

		// The same run stored again replaces its row.
		pv.Status, pv.Error, pv.PreviewResult = PreviewComplete, "", PreviewResult{}
		if err := s.savePreview(ctx, pv); err != nil {
			t.Fatal(err)
		}
		got, err = s.GetPreview(ctx, p.ID, pv.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != PreviewComplete || got.Error != "" || len(got.Inputs) != 0 || got.Truncated ||
			countPreviews(t, db, p.ID) != 1 {
			t.Errorf("replaced preview = %+v", got)
		}
	})
}

func TestPreviewHandledFailureCompletes(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Aside", Graph: failedChain(videoDir(t, "broken.mkv", "movie.mkv"), true)})
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := s.Preview(ctx, "run-1", p.ID, nil, slog.New(slog.NewTextHandler(&buf, nil))); err != nil {
			t.Fatalf("err = %v, log:\n%s", err, buf.String())
		}
		if want := "done: 2 input(s), 2 planned output(s), 1 handled failure(s)"; !strings.Contains(buf.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, buf.String())
		}
		pv, err := s.GetPreview(ctx, p.ID, "run-1")
		if err != nil {
			t.Fatal(err)
		}
		if pv.Status != PreviewComplete || len(pv.Inputs) != 2 || len(pv.Errors) != 1 || !pv.Errors[0].Handled {
			t.Errorf("preview = %+v", pv)
		}
	})
}

func TestPreviewOldRowsReadUnhandled(t *testing.T) {
	r := previewRow{RunID: "run-1", PipelineID: "p", Status: string(PreviewFailed),
		Result: `{"inputs":[],"outputs":[],"errors":[{"source":"load","item":0,"node":"save","message":"boom"}]}`}
	pv, err := r.toPreview()
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Errors) != 1 || pv.Errors[0].Handled || pv.Errors[0].Msg != "boom" {
		t.Errorf("errors = %+v", pv.Errors)
	}
}

func TestPreviewStoresTheShownTrackFields(t *testing.T) {
	shown := Track{
		Index: 3, Kind: TrackAudio, Codec: "ac3", Language: "eng", Title: "Main", BitRate: 448_000,
		Width: 1, Height: 2, FrameRate: 3, Channels: 6, SampleRate: 48_000,
	}
	full := shown
	full.Profile, full.PixelFormat, full.ChannelLayout = "LC", "yuv420p", "5.1(side)"
	full.Default, full.Forced, full.AttachedPic = true, true, true

	got := filesFromJSON(filesJSON([]PreviewFile{{Path: "/v/a.mkv", Media: Media{Tracks: []Track{full}}}}))
	if len(got) != 1 || len(got[0].Media.Tracks) != 1 || got[0].Media.Tracks[0] != shown {
		t.Errorf("stored track: got %+v, want %+v (no flags, profile, pixel format or layout)", got, shown)
	}
}
