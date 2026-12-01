package client

import (
	"context"
	"net/http"
	"net/url"
)

// DirectoryListing is the subfolders of one server folder, or the roots.
type DirectoryListing struct {
	// Path is the folder listed; empty for the list of roots.
	Path string `json:"path"`
	// Parent is the folder above Path; empty at a root and for the roots.
	Parent  string           `json:"parent"`
	Entries []DirectoryEntry `json:"entries"`
}

// DirectoryEntry is one folder of a listing.
type DirectoryEntry struct {
	// Name is the folder's name; for a root, its whole path.
	Name string `json:"name"`
	// Path is the folder's absolute path.
	Path string `json:"path"`
}

// Directories lists the subfolders of the server folder path, sorted by
// name; an empty path lists the configured roots. hidden includes the folders
// whose name starts with a dot. A missing folder is ErrNotFound; one outside
// the roots or not a folder is ErrValidation.
func (c *Client) Directories(ctx context.Context, path string, hidden bool) (DirectoryListing, error) {
	q := url.Values{}
	if path != "" {
		q.Set("path", path)
	}
	if hidden {
		q.Set("hidden", "true")
	}
	p := "/fs/directories"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	var out DirectoryListing
	err := c.do(ctx, http.MethodGet, p, nil, http.StatusOK, &out)
	return out, err
}
