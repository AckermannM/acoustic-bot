package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/ytdlp"
)

// YtDlp keeps yt-dlp current; *ytdlp.Updater is one.
type YtDlp interface {
	Status(ctx context.Context) (ytdlp.Status, error)
	Configure(ctx context.Context, s ytdlp.Settings) error
	// AfterUpdate has f run after each update, which may start or end
	// a Host problem.
	AfterUpdate(f func(ctx context.Context))
	// SolverMissing says what the yt-dlp in use lacked to solve
	// YouTube's JS challenges when last checked, as the Host started or
	// after an update, "" if nothing. It doesn't run yt-dlp.
	SolverMissing() string
}

// ytdlpInfo is what Owners see of yt-dlp updates.
type ytdlpInfo struct {
	// Version is the yt-dlp in use, "" if it doesn't run.
	Version string        `json:"version"`
	Channel ytdlp.Channel `json:"channel"`
	// EgressID is the Egress the check runs through, nil if none is
	// picked.
	EgressID   *int64        `json:"egressId"`
	LastUpdate *ytdlp.Result `json:"lastUpdate"`
}

// cantRunYtDlp says "yt-dlp doesn't run" if it doesn't, or "".
func (a *api) cantRunYtDlp(ctx context.Context) (string, error) {
	if a.o.YtDlp == nil {
		return "yt-dlp doesn't run", nil
	}
	st, err := a.o.YtDlp.Status(ctx)
	if err != nil {
		return "", err
	}
	if st.Version == "" {
		return "yt-dlp doesn't run", nil
	}
	return "", nil
}

func (a *api) getYtDlp(w http.ResponseWriter, r *http.Request, _ *caller) {
	st, err := a.o.YtDlp.Status(r.Context())
	if err != nil {
		internalError(w, r, "read yt-dlp updates", err)
		return
	}
	info := ytdlpInfo{Version: st.Version, Channel: st.Settings.Channel, LastUpdate: st.Last}
	// While Egresses are off the picked one is kept but not shown.
	egresses, err := a.features.On(r.Context(), feature.Egress)
	if err != nil {
		internalError(w, r, "read Feature switch", err)
		return
	}
	if egresses && st.Settings.Egress != 0 {
		info.EgressID = &st.Settings.Egress
	}
	writeJSON(w, http.StatusOK, info)
}

type ytdlpRequest struct {
	Channel  ytdlp.Channel `json:"channel"`
	EgressID *int64        `json:"egressId"`
}

// putYtDlp saves the channel yt-dlp updates come from and the Egress
// their check runs through.
func (a *api) putYtDlp(w http.ResponseWriter, r *http.Request, c *caller) {
	var req ytdlpRequest
	if !readJSON(w, r, &req, `Send a JSON object with channel ("stable" or "nightly") and egressId.`) {
		return
	}
	s := ytdlp.Settings{Channel: req.Channel, PickedBy: c.user.ID}
	if req.EgressID != nil {
		s.Egress = *req.EgressID
	}
	err := a.o.YtDlp.Configure(r.Context(), s)
	switch {
	case errors.Is(err, ytdlp.ErrUnknownChannel), errors.Is(err, ytdlp.ErrUnknownEgress), errors.Is(err, ytdlp.ErrEgressNotYours):
		writeError(w, http.StatusBadRequest, "Check the yt-dlp settings: "+err.Error()+".")
		return
	case err != nil:
		internalError(w, r, "save yt-dlp settings", err)
		return
	}
	slog.InfoContext(r.Context(), "yt-dlp settings saved", "channel", s.Channel, "egress", s.Egress, "by", c.user.ID)
	a.getYtDlp(w, r, c)
}
