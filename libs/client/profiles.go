package client

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// ProfileInput holds the settings of a conversion profile. Set only the
// numbers of the chosen QualityMode; an empty H265Profile is auto.
type ProfileInput struct {
	Name string `json:"name"`
	// VideoCodec is h265.
	VideoCodec string `json:"videoCodec"`
	// Encoder is software, vaapi or nvenc.
	Encoder string `json:"encoder"`
	// Container is mkv or mp4.
	Container string `json:"container"`
	// QualityMode is bitrate_by_height, fixed_bitrate or quality_level.
	QualityMode string `json:"qualityMode"`
	// Bits per second, bitrate_by_height.
	BitrateSmall  *int64 `json:"bitrateSmall,omitempty"`
	BitrateMedium *int64 `json:"bitrateMedium,omitempty"`
	BitrateHigh   *int64 `json:"bitrateHigh,omitempty"`
	// Bits per second, fixed_bitrate.
	Bitrate *int64 `json:"bitrate,omitempty"`
	// CRF/QP 0–51, quality_level.
	QualityLevel *int `json:"qualityLevel,omitempty"`
	// MaxHeight downscales taller sources; nil keeps the size.
	MaxHeight *int `json:"maxHeight,omitempty"`
	// H265Profile is auto, main or main10.
	H265Profile string `json:"h265Profile,omitempty"`
	// CopySubtitles must be false with mp4.
	CopySubtitles bool `json:"copySubtitles"`
}

// Profile is a stored conversion profile.
type Profile struct {
	ID string `json:"id"`
	ProfileInput
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Profiles returns every profile, ordered by name.
func (c *Client) Profiles(ctx context.Context) ([]Profile, error) {
	var out struct {
		Items []Profile `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/profiles", nil, http.StatusOK, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

// Profile returns one profile; an unknown one is ErrNotFound.
func (c *Client) Profile(ctx context.Context, id string) (Profile, error) {
	var out Profile
	err := c.do(ctx, http.MethodGet, profilePath(id), nil, http.StatusOK, &out)
	return out, err
}

// CreateProfile adds a profile; a broken rule (a duplicate name included) is ErrValidation.
func (c *Client) CreateProfile(ctx context.Context, in ProfileInput) (Profile, error) {
	var out Profile
	err := c.do(ctx, http.MethodPost, "/profiles", in, http.StatusCreated, &out)
	return out, err
}

// UpdateProfile replaces every setting of a profile; a missing one is
// ErrNotFound, a broken rule ErrValidation.
func (c *Client) UpdateProfile(ctx context.Context, id string, in ProfileInput) (Profile, error) {
	var out Profile
	err := c.do(ctx, http.MethodPut, profilePath(id), in, http.StatusOK, &out)
	return out, err
}

// DeleteProfile deletes a profile; a missing one is ErrNotFound.
func (c *Client) DeleteProfile(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, profilePath(id), nil, http.StatusNoContent, nil)
}

func profilePath(id string) string { return "/profiles/" + url.PathEscape(id) }
