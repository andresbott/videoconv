package pipelines

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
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

// newSvc returns a service on db with a settable clock, probing with
// brokenProber.
func newSvc(t *testing.T, db *gorm.DB) (*Service, *clock) {
	t.Helper()
	c := &clock{t: t0}
	s, err := New(db, Cfg{Now: c.now, Prober: brokenProber()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s, c
}

func draft(name string) Input { return Input{Name: name} }

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	if got := fieldsOf(t, err); !reflect.DeepEqual(got, []string{field}) {
		t.Fatalf("fields = %v, want [%s] (err %v)", got, field, err)
	}
}

func TestNewRequiresDB(t *testing.T) {
	if _, err := New(nil, Cfg{}); err == nil {
		t.Fatal("want an error for a nil db")
	}
}

func TestCreateEmptyIsSavedInvalid(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, draft("Draft"))
		if err != nil {
			t.Fatal(err)
		}
		if p.Valid || len(p.Problems) == 0 || p.Problems[0].Pointer != "/graph" {
			t.Fatalf("created: valid=%v problems=%v", p.Valid, p.Problems)
		}
		list, err := s.List(ctx)
		if err != nil || len(list) != 1 {
			t.Fatalf("list: %+v, %v", list, err)
		}
		if list[0].NodeCount != 0 || list[0].Valid || list[0].ID != p.ID {
			t.Errorf("summary: %+v", list[0])
		}
	})
}

func TestListEmptyIsNotNil(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		s, _ := newSvc(t, db)
		list, err := s.List(context.Background())
		if err != nil || list == nil || len(list) != 0 {
			t.Fatalf("got %#v, %v", list, err)
		}
	})
}

// withMaps gives nil Settings/Inputs the empty map they round-trip as.
func withMaps(d Document) Document {
	nodes := make([]DocNode, len(d.Nodes))
	for i, n := range d.Nodes {
		n.Settings, n.Inputs = orEmpty(n.Settings), orEmpty(n.Inputs)
		nodes[i] = n
	}
	d.Nodes = nodes
	return d
}

func TestCreateGetRoundTrip(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		doc := userExample()
		doc.Nodes[1].Position = Position{X: 12.5, Y: -3}
		p, err := s.Create(ctx, Input{Name: "Example", Description: "d", Graph: doc})
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Graph, withMaps(doc)) {
			t.Errorf("graph differs:\n got %+v\nwant %+v", got.Graph, withMaps(doc))
		}
		if !got.Valid || len(got.Problems) != 0 {
			t.Errorf("valid=%v problems=%v", got.Valid, got.Problems)
		}
		want := t0.UTC().Truncate(time.Microsecond)
		if !got.CreatedAt.Equal(want) || got.CreatedAt.Location() != time.UTC || !got.UpdatedAt.Equal(want) {
			t.Errorf("times: %v / %v, want %v UTC", got.CreatedAt, got.UpdatedAt, want)
		}
		if got.Name != "Example" || got.Description != "d" {
			t.Errorf("got %+v", got.Input)
		}
	})
}

// TestOldGraphRoundTrip saves a graph shaped before list properties and
// optional inputs (load folder's extensions as a setting, no options on the
// property) and reads it back exactly as sent, valid.
func TestOldGraphRoundTrip(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		doc := userExample()
		if ps := problems(doc); len(ps) != 0 {
			t.Fatalf("problems = %v", ps)
		}
		p, err := s.Create(ctx, draft("Old"))
		if err != nil {
			t.Fatal(err)
		}
		for _, save := range []func() (Pipeline, error){
			func() (Pipeline, error) { return s.Create(ctx, Input{Name: "Created", Graph: doc}) },
			func() (Pipeline, error) { return s.Update(ctx, p.ID, Input{Name: "Old", Graph: doc}) },
		} {
			saved, err := save()
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, saved.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Graph, withMaps(doc)) || !got.Valid {
				t.Errorf("%s: valid=%v graph differs:\n got %+v\nwant %+v", got.Name, got.Valid, got.Graph, withMaps(doc))
			}
		}
	})
}

func TestUnknownNodeTypeIsAProblemNotAnError(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		row := pipelineRow{
			ID: uuid.NewString(), Name: "Old",
			Graph:     `{"version":1,"nodes":[{"id":"n","type":"mock.gone","position":{"x":0,"y":0},"settings":{},"inputs":{}}],"edges":[]}`,
			CreatedAt: dbTime(t0), UpdatedAt: dbTime(t0),
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Valid {
			t.Fatal("want invalid")
		}
		found := false
		for _, p := range got.Problems {
			found = found || p.Pointer == "/graph/nodes/0/type"
		}
		if !found {
			t.Errorf("problems = %v", got.Problems)
		}
	})
}

func TestCreateInvalid(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		_, err := s.Create(ctx, draft(""))
		wantField(t, err, "name")
		if list, _ := s.List(ctx); len(list) != 0 {
			t.Fatalf("an invalid pipeline was stored: %+v", list)
		}
	})
}

func TestNameTrimmedAndUnique(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, draft("  Foo "))
		if err != nil || p.Name != "Foo" {
			t.Fatalf("got %q, %v", p.Name, err)
		}
		_, err = s.Create(ctx, draft("Foo"))
		wantField(t, err, "name")
	})
}

func TestUpdateKeepsOwnName(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, c := newSvc(t, db)
		p, err := s.Create(ctx, draft("Foo"))
		if err != nil {
			t.Fatal(err)
		}
		c.t = t0.Add(time.Hour)
		if _, err := s.Update(ctx, p.ID, Input{Name: "Foo", Description: "new", Graph: userExample()}); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Description != "new" || len(got.Graph.Nodes) != len(userExample().Nodes) || !got.Valid {
			t.Errorf("got %+v", got)
		}
		if !got.CreatedAt.Equal(p.CreatedAt) || !got.UpdatedAt.Equal(c.t.UTC().Truncate(time.Microsecond)) {
			t.Errorf("times: created %v (was %v), updated %v", got.CreatedAt, p.CreatedAt, got.UpdatedAt)
		}
	})
}

func TestUpdateInvalid(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, draft("Foo"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Update(ctx, p.ID, Input{Name: "Foo", Graph: Document{Version: 2}})
		wantField(t, err, "graph/version")
	})
}

func TestUpdateRenameClash(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		if _, err := s.Create(ctx, draft("A")); err != nil {
			t.Fatal(err)
		}
		b, err := s.Create(ctx, draft("B"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Update(ctx, b.ID, draft("A"))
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
			if _, err := s.Update(ctx, id, draft("X")); !errors.Is(err, ErrNotFound) {
				t.Errorf("Update %q: %v", id, err)
			}
			if err := s.Delete(ctx, id); !errors.Is(err, ErrNotFound) {
				t.Errorf("Delete %q: %v", id, err)
			}
			if err := s.Execute(ctx, id, nil, discard()); !errors.Is(err, ErrNotFound) {
				t.Errorf("Execute %q: %v", id, err)
			}
		}
	})
}

func TestDelete(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, draft("Gone"))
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

func TestNameAndDescriptionMaxFit(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		name, desc := strings.Repeat("é", MaxNameLen), strings.Repeat("é", MaxDescriptionLen)
		p, err := s.Create(ctx, Input{Name: name, Description: desc})
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, p.ID)
		if err != nil || got.Name != name || got.Description != desc {
			t.Fatalf("round trip failed: %v", err)
		}
	})
}

func TestListOrder(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		for _, n := range []string{"b", "c", "a"} {
			if _, err := s.Create(ctx, draft(n)); err != nil {
				t.Fatal(err)
			}
		}
		list, err := s.List(ctx)
		if err != nil || len(list) != 3 || list[0].Name != "a" || list[2].Name != "c" {
			t.Fatalf("got %+v, %v", list, err)
		}
	})
}

func TestCatalogue(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		s, _ := newSvc(t, db)
		if len(s.Catalogue()) != len(Catalogue()) || len(s.Catalogue()) == 0 {
			t.Fatal("catalogue mismatch")
		}
	})
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func TestExecute(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		dir := videoDir(t, "movie.mkv", "show.mp4", "trailer.avi", "notes.srt", "noext", "extra.mkv/")
		var buf bytes.Buffer
		log := slog.New(slog.NewTextHandler(&buf, nil))
		if err := s.Execute(ctx, p.ID, map[string]any{"in": dir}, log); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`running pipeline \"Example\"`, "wrote /out/movie.high.mp4", "wrote /out/show.low.mkv",
			"wrote /out/show.av1.mkv", "done: 10 output(s)"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("log lacks %q:\n%s", want, buf.String())
			}
		}
		for _, skipped := range []string{"trailer", "notes", "noext", "extra"} {
			if strings.Contains(buf.String(), skipped) {
				t.Errorf("log names %q:\n%s", skipped, buf.String())
			}
		}

		buf.Reset()
		err = s.Execute(ctx, p.ID, map[string]any{"in": filepath.Join(dir, "missing")}, log)
		if err == nil || !strings.Contains(err.Error(), "1 item(s) failed") {
			t.Errorf("a missing folder: err = %v", err)
		}
		if !strings.Contains(buf.String(), "source load failed in node load: load folder: ") {
			t.Errorf("log lacks the source failure:\n%s", buf.String())
		}

		if err := s.Execute(ctx, p.ID, map[string]any{"in": 5}, discard()); err == nil {
			t.Error("a property of the wrong type should fail the run")
		}

		d, err := s.Create(ctx, draft("Draft"))
		if err != nil {
			t.Fatal(err)
		}
		buf.Reset()
		if err := s.Execute(ctx, d.ID, nil, log); !errors.Is(err, ErrInvalid) {
			t.Fatalf("want ErrInvalid, got %v", err)
		}
		if !strings.Contains(buf.String(), "problem") {
			t.Errorf("problems not logged:\n%s", buf.String())
		}
	})
}

func TestExecuteLogsMissingProperties(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		err = s.Execute(ctx, p.ID, nil, slog.New(slog.NewTextHandler(&buf, nil)))
		var verr *ValidationError
		if !errors.As(err, &verr) || len(verr.Errors) != 1 || verr.Errors[0].Field != "properties/in" {
			t.Fatalf("want a ValidationError on properties/in, got %v", err)
		}
		for _, want := range []string{"level=ERROR", `property \"in\": a value is required`} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("log lacks %q:\n%s", want, buf.String())
			}
		}
		if strings.Contains(buf.String(), "running pipeline") {
			t.Errorf("a run with a missing property must not start:\n%s", buf.String())
		}
	})
}

func TestExecuteLogsFailedItems(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Dup", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		// two loaded files with the same name write the same outputs twice
		dir := videoDir(t, "movie.mkv", "movie.mp4")
		var buf bytes.Buffer
		err = s.Execute(ctx, p.ID, map[string]any{"in": dir}, slog.New(slog.NewTextHandler(&buf, nil)))
		if err == nil || !strings.Contains(err.Error(), "failed") || !strings.Contains(buf.String(), "already written") ||
			!strings.Contains(buf.String(), "item 1 of load failed in node save") {
			t.Fatalf("err=%v log=%s", err, buf.String())
		}
	})
}

func TestExecuteHandledFailures(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		dir := videoDir(t, "broken.mkv", "movie.mkv")
		p, err := s.Create(ctx, Input{Name: "Aside", Graph: failedChain(dir, true)})
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := s.Execute(ctx, p.ID, nil, slog.New(slog.NewTextHandler(&buf, nil))); err != nil {
			t.Fatalf("err = %v, log:\n%s", err, buf.String())
		}
		var handled []string
		for _, line := range strings.Split(buf.String(), "\n") {
			if strings.Contains(line, "sent to the error output") {
				handled = append(handled, line)
			}
		}
		if len(handled) != 1 {
			t.Fatalf("want one handled failure in the log, got %d:\n%s", len(handled), buf.String())
		}
		for _, want := range []string{"level=WARN",
			"item 0 of load failed in node load: " + filepath.Join(dir, "broken.mkv") + ": ffprobe: "} {
			if !strings.Contains(handled[0], want) {
				t.Errorf("handled failure %q lacks %q", handled[0], want)
			}
		}
		if !strings.Contains(buf.String(), "done: 2 output(s), 1 handled failure(s)") {
			t.Errorf("log lacks the final count:\n%s", buf.String())
		}
	})
}

func TestExecuteUnwiredFailedFailsTheRun(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, _ := newSvc(t, db)
		p, err := s.Create(ctx, Input{Name: "Plain", Graph: failedChain(videoDir(t, "broken.mkv", "movie.mkv"), false)})
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		err = s.Execute(ctx, p.ID, nil, slog.New(slog.NewTextHandler(&buf, nil)))
		if err == nil || !strings.Contains(err.Error(), "1 item(s) failed") {
			t.Errorf("err = %v, want 1 item(s) failed", err)
		}
		for _, want := range []string{"level=ERROR", "item 0 of load failed in node load"} {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("log lacks %q:\n%s", want, buf.String())
			}
		}
	})
}

// TestServiceWithoutProber checks a service built without a prober fails
// load folder as a whole source instead of making media up.
func TestServiceWithoutProber(t *testing.T) {
	forEachDB(t, func(t *testing.T, db *gorm.DB) {
		ctx := context.Background()
		s, err := New(db, Cfg{})
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Create(ctx, Input{Name: "Example", Graph: userExample()})
		if err != nil {
			t.Fatal(err)
		}
		props := map[string]any{"in": videoDir(t, "movie.mkv")}
		if err := s.Preview(ctx, "run-1", p.ID, props, slog.New(slog.DiscardHandler)); err == nil {
			t.Fatal("want the preview to fail")
		}
		pv, err := s.GetPreview(ctx, p.ID, "run-1")
		if err != nil {
			t.Fatal(err)
		}
		if len(pv.Errors) != 1 || pv.Errors[0].Item != -1 ||
			!strings.HasPrefix(pv.Errors[0].Msg, "ffprobe not available: no prober configured") {
			t.Errorf("errors = %+v", pv.Errors)
		}
	})
}
