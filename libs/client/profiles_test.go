package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const profileJSON = `{"id":"p1","name":"H.265 VAAPI","videoCodec":"h265","encoder":"vaapi","container":"mkv",` +
	`"qualityMode":"bitrate_by_height","bitrateSmall":1500000,"bitrateMedium":1900000,"bitrateHigh":2200000,` +
	`"maxHeight":1080,"h265Profile":"auto","copySubtitles":true,` +
	`"createdAt":"2026-01-02T03:04:05Z","updatedAt":"2026-01-02T03:04:05Z"}`

// profilesServer answers the profiles paths with canned responses and records
// the last request body.
func profilesServer(t *testing.T, body *string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*body = string(b)
		switch r.Method + " " + r.URL.EscapedPath() {
		case "GET /api/v0/profiles":
			writeJSON(w, http.StatusOK, `{"items":[`+profileJSON+`]}`)
		case "GET /api/v0/profiles/p1", "PUT /api/v0/profiles/p1":
			writeJSON(w, http.StatusOK, profileJSON)
		case "POST /api/v0/profiles":
			if strings.Contains(*body, `"name":""`) {
				writeProblem(w, http.StatusUnprocessableEntity, "validation_error", "invalid profile")
				return
			}
			writeJSON(w, http.StatusCreated, profileJSON)
		case "DELETE /api/v0/profiles/p1":
			w.WriteHeader(http.StatusNoContent)
		case "GET /api/v0/profiles/a%2Fb":
			writeProblem(w, http.StatusNotFound, "not_found", "profile a/b not found")
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
			http.NotFound(w, r)
		}
	})
}

func TestProfiles(t *testing.T) {
	var body string
	srv := httptest.NewServer(profilesServer(t, &body))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	list, err := c.Profiles(ctx)
	if err != nil || len(list) != 1 || list[0].BitrateHigh == nil || *list[0].BitrateHigh != 2200000 ||
		list[0].Bitrate != nil || list[0].H265Profile != "auto" {
		t.Fatalf("profiles: got %+v, %v", list, err)
	}
	if p, err := c.Profile(ctx, "p1"); err != nil || p.ID != "p1" || p.MaxHeight == nil || *p.MaxHeight != 1080 {
		t.Errorf("profile: got %+v, %v", p, err)
	}
	if _, err := c.Profile(ctx, "a/b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("escaped id: got %v, want ErrNotFound", err)
	}

	level := 22
	in := ProfileInput{Name: "Q", VideoCodec: "h265", Encoder: "software", Container: "mp4",
		QualityMode: "quality_level", QualityLevel: &level}
	if p, err := c.CreateProfile(ctx, in); err != nil || p.ID != "p1" {
		t.Errorf("create: got %+v, %v", p, err)
	}
	// absent numbers are omitted, not sent as null; copySubtitles is always sent
	if strings.Contains(body, "bitrate") || strings.Contains(body, "maxHeight") || !strings.Contains(body, `"qualityLevel":22`) ||
		!strings.Contains(body, `"copySubtitles":false`) {
		t.Errorf("create body: %s", body)
	}
	if _, err := c.CreateProfile(ctx, ProfileInput{}); !errors.Is(err, ErrValidation) {
		t.Errorf("invalid create: got %v, want ErrValidation", err)
	}
	if p, err := c.UpdateProfile(ctx, "p1", in); err != nil || p.ID != "p1" {
		t.Errorf("update: got %+v, %v", p, err)
	}
	if err := c.DeleteProfile(ctx, "p1"); err != nil {
		t.Errorf("delete: %v", err)
	}
}
