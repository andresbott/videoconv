package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDirectories(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v0/fs/directories" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		switch r.URL.RawQuery {
		case "":
			writeJSON(w, http.StatusOK, `{"path":"","parent":"","entries":[{"name":"/data","path":"/data"}]}`)
		case "hidden=true&path=%2Fdata%2Fa+b":
			writeJSON(w, http.StatusOK, `{"path":"/data/a b","parent":"/data","entries":[{"name":".x","path":"/data/a b/.x"}]}`)
		case "path=%2Fnope":
			writeProblem(w, http.StatusNotFound, "not_found", "folder /nope not found")
		default:
			writeProblem(w, http.StatusUnprocessableEntity, "validation_error", "the folder cannot be listed")
		}
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	roots, err := c.Directories(ctx, "", false)
	if err != nil || len(roots.Entries) != 1 || roots.Entries[0].Path != "/data" || roots.Path != "" {
		t.Errorf("roots: got %+v, %v", roots, err)
	}
	l, err := c.Directories(ctx, "/data/a b", true)
	if err != nil || l.Path != "/data/a b" || l.Parent != "/data" || l.Entries[0].Name != ".x" {
		t.Errorf("folder: got %+v, %v", l, err)
	}
	if _, err := c.Directories(ctx, "/nope", false); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: got %v, want ErrNotFound", err)
	}
	if _, err := c.Directories(ctx, "/etc", false); !errors.Is(err, ErrValidation) {
		t.Errorf("outside: got %v, want ErrValidation", err)
	}
}
