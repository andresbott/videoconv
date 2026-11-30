package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/AndresBott/videoconv/internal/profiles"
	"github.com/go-bumbu/http/problemjson"
	"github.com/gorilla/mux"
)

// ProfilesService is what the profiles handler needs from the internal/profiles module.
type ProfilesService interface {
	List(ctx context.Context) ([]profiles.Profile, error)
	Get(ctx context.Context, id string) (profiles.Profile, error)
	Create(ctx context.Context, in profiles.Input) (profiles.Profile, error)
	Update(ctx context.Context, id string, in profiles.Input) (profiles.Profile, error)
	Delete(ctx context.Context, id string) error
}

// ProfilesHandler translates the /profiles HTTP API into calls to the
// profiles module.
type ProfilesHandler struct {
	Profiles ProfilesService
	Problems *problemjson.Writer
	Logger   *slog.Logger
}

// profileRequest is schema ProfileInput.
type profileRequest struct {
	Name          string `json:"name"`
	VideoCodec    string `json:"videoCodec"`
	Encoder       string `json:"encoder"`
	Container     string `json:"container"`
	QualityMode   string `json:"qualityMode"`
	BitrateSmall  *int64 `json:"bitrateSmall"`
	BitrateMedium *int64 `json:"bitrateMedium"`
	BitrateHigh   *int64 `json:"bitrateHigh"`
	Bitrate       *int64 `json:"bitrate"`
	QualityLevel  *int   `json:"qualityLevel"`
	MaxHeight     *int   `json:"maxHeight"`
	H265Profile   string `json:"h265Profile"`
	CopySubtitles bool   `json:"copySubtitles"`
}

// profileResponse is schema Profile.
type profileResponse struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	VideoCodec    string    `json:"videoCodec"`
	Encoder       string    `json:"encoder"`
	Container     string    `json:"container"`
	QualityMode   string    `json:"qualityMode"`
	BitrateSmall  *int64    `json:"bitrateSmall,omitempty"`
	BitrateMedium *int64    `json:"bitrateMedium,omitempty"`
	BitrateHigh   *int64    `json:"bitrateHigh,omitempty"`
	Bitrate       *int64    `json:"bitrate,omitempty"`
	QualityLevel  *int      `json:"qualityLevel,omitempty"`
	MaxHeight     *int      `json:"maxHeight,omitempty"`
	H265Profile   string    `json:"h265Profile"`
	CopySubtitles bool      `json:"copySubtitles"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

type profileListResponse struct {
	Items []profileResponse `json:"items"`
}

func (req profileRequest) toInput() profiles.Input {
	return profiles.Input{
		Name: req.Name, VideoCodec: req.VideoCodec, Encoder: req.Encoder, Container: req.Container,
		QualityMode: req.QualityMode, H265Profile: req.H265Profile,
		BitrateSmall: req.BitrateSmall, BitrateMedium: req.BitrateMedium, BitrateHigh: req.BitrateHigh,
		Bitrate: req.Bitrate, QualityLevel: req.QualityLevel, MaxHeight: req.MaxHeight,
		CopySubtitles: req.CopySubtitles,
	}
}

func toProfileResponse(p profiles.Profile) profileResponse {
	return profileResponse{
		ID: p.ID, Name: p.Name, VideoCodec: p.VideoCodec, Encoder: p.Encoder, Container: p.Container,
		QualityMode: p.QualityMode, H265Profile: p.H265Profile,
		BitrateSmall: p.BitrateSmall, BitrateMedium: p.BitrateMedium, BitrateHigh: p.BitrateHigh,
		Bitrate: p.Bitrate, QualityLevel: p.QualityLevel, MaxHeight: p.MaxHeight,
		CopySubtitles: p.CopySubtitles, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// List handles GET /profiles.
func (h *ProfilesHandler) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.Profiles.List(r.Context())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	resp := profileListResponse{Items: make([]profileResponse, 0, len(list))}
	for _, p := range list {
		resp.Items = append(resp.Items, toProfileResponse(p))
	}
	writeJSON(w, http.StatusOK, resp)
}

// Create handles POST /profiles.
func (h *ProfilesHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req profileRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	p, err := h.Profiles.Create(r.Context(), req.toInput())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Location", r.URL.Path+"/"+p.ID)
	writeJSON(w, http.StatusCreated, toProfileResponse(p))
}

// Get handles GET /profiles/{profileId}.
func (h *ProfilesHandler) Get(w http.ResponseWriter, r *http.Request) {
	p, err := h.Profiles.Get(r.Context(), mux.Vars(r)["profileId"])
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toProfileResponse(p))
}

// Update handles PUT /profiles/{profileId}: a full replace.
func (h *ProfilesHandler) Update(w http.ResponseWriter, r *http.Request) {
	var req profileRequest
	if err := decodeJSON(w, r, &req); err != nil {
		h.Problems.Write(w, r, http.StatusBadRequest, SlugBadRequest, err.Error())
		return
	}
	p, err := h.Profiles.Update(r.Context(), mux.Vars(r)["profileId"], req.toInput())
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toProfileResponse(p))
}

// Delete handles DELETE /profiles/{profileId}.
func (h *ProfilesHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if err := h.Profiles.Delete(r.Context(), mux.Vars(r)["profileId"]); err != nil {
		h.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeError maps every internal/profiles error onto its problem.
func (h *ProfilesHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *profiles.ValidationError
	switch {
	case errors.Is(err, profiles.ErrNotFound):
		h.Problems.Write(w, r, http.StatusNotFound, problemjson.SlugNotFound,
			"profile "+mux.Vars(r)["profileId"]+" not found")
	case errors.As(err, &verr):
		fields := make([]problemjson.FieldError, 0, len(verr.Errors))
		for _, f := range verr.Errors {
			fields = append(fields, problemjson.FieldError{Pointer: "/" + f.Field, Detail: f.Msg})
		}
		h.Problems.WriteValidation(w, r, verr.Error(), fields...)
	default:
		h.Logger.Error("profiles handler", slog.String("path", r.URL.Path), slog.String("error", err.Error()))
		h.Problems.Write(w, r, http.StatusInternalServerError, problemjson.SlugInternal, "unexpected error")
	}
}
