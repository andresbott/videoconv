package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/AndresBott/videoconv/libs/fsbrowse"
	"github.com/go-bumbu/http/problemjson"
)

// FoldersService is what the folders handler needs from libs/fsbrowse.
type FoldersService interface {
	List(path string, opts fsbrowse.Options) (fsbrowse.Listing, error)
}

// FoldersHandler translates GET /fs/directories into a listing of the server's
// folders, confined to the configured roots.
type FoldersHandler struct {
	Folders  FoldersService
	Problems *problemjson.Writer
	Logger   *slog.Logger
}

// directoryListingResponse is schema DirectoryListing.
type directoryListingResponse struct {
	Path    string                   `json:"path"`
	Parent  string                   `json:"parent"`
	Entries []directoryEntryResponse `json:"entries"`
}

// directoryEntryResponse is schema DirectoryEntry.
type directoryEntryResponse struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// List handles GET /fs/directories?path=&hidden=.
func (h *FoldersHandler) List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if len(q["path"]) > 1 {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, "path must be given at most once")
		return
	}
	hidden := false
	if raw, set := q["hidden"]; set {
		if len(raw) != 1 || (raw[0] != "true" && raw[0] != "false") {
			h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, "hidden must be true or false")
			return
		}
		hidden = raw[0] == "true"
	}

	path := q.Get("path")
	l, err := h.Folders.List(path, fsbrowse.Options{Hidden: hidden})
	if err != nil {
		h.writeError(w, r, path, err)
		return
	}
	resp := directoryListingResponse{Path: l.Path, Parent: l.Parent,
		Entries: make([]directoryEntryResponse, 0, len(l.Entries))}
	for _, e := range l.Entries {
		resp.Entries = append(resp.Entries, directoryEntryResponse{Name: e.Name, Path: e.Path})
	}
	writeJSON(w, http.StatusOK, resp)
}

// writeError maps every libs/fsbrowse error onto its problem.
func (h *FoldersHandler) writeError(w http.ResponseWriter, r *http.Request, path string, err error) {
	switch {
	case errors.Is(err, fsbrowse.ErrNotFound):
		h.Problems.Write(w, r, http.StatusNotFound, problemjson.SlugNotFound, "folder "+path+" not found")
	case errors.Is(err, fsbrowse.ErrOutsideRoots), errors.Is(err, fsbrowse.ErrNotDirectory),
		errors.Is(err, fsbrowse.ErrNotReadable):
		h.Problems.WriteValidation(w, r, "the folder cannot be listed",
			problemjson.FieldError{Pointer: "/path", Detail: fieldDetail(err)})
	default:
		h.Logger.Error("folders handler", slog.String("path", r.URL.Path), slog.String("query_path", path),
			slog.String("error", err.Error()))
		h.Problems.Write(w, r, http.StatusInternalServerError, problemjson.SlugInternal, "unexpected error")
	}
}

// fieldDetail names which rule a listing broke, without the server's paths.
func fieldDetail(err error) string {
	switch {
	case errors.Is(err, fsbrowse.ErrNotDirectory):
		return fsbrowse.ErrNotDirectory.Error()
	case errors.Is(err, fsbrowse.ErrNotReadable):
		return fsbrowse.ErrNotReadable.Error()
	default:
		return fsbrowse.ErrOutsideRoots.Error()
	}
}
