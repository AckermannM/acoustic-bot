package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/feature"
)

// featureInfo is a Feature switch as the Features card shows it.
type featureInfo struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// On tells whether the feature is on.
	On bool `json:"on"`
	// Saved is the web UI's choice, which applies while not forced.
	Saved bool `json:"saved"`
	// Forced tells whether Env forces On.
	Forced bool   `json:"forced"`
	Env    string `json:"env"`
	// Unusable says what keeps the feature from working even while on,
	// such as "SMTP isn't set up"; "" if nothing does.
	Unusable string `json:"unusable"`
}

// unusable says what keeps the feature id from working even while its
// switch is on, or "" if nothing does. A switch allows a feature; it never
// supplies its setup.
func (a *api) unusable(ctx context.Context, id feature.ID) (string, error) {
	if s, ok := setups[id]; ok {
		return s.missing(a, ctx)
	}
	return "", nil
}

func (a *api) featureInfo(ctx context.Context, id feature.ID) (featureInfo, error) {
	st, err := a.features.State(ctx, id)
	if err != nil {
		return featureInfo{}, err
	}
	why, err := a.unusable(ctx, id)
	if err != nil {
		return featureInfo{}, err
	}
	return featureInfo{
		Key: st.Key, Name: st.Name, Description: st.Description,
		On: st.On, Saved: st.Saved, Forced: st.Forced != feature.Unforced, Env: st.Env,
		Unusable: why,
	}, nil
}

func (a *api) listFeatures(w http.ResponseWriter, r *http.Request, _ *caller) {
	out := []featureInfo{}
	for _, sw := range feature.All() {
		f, err := a.featureInfo(r.Context(), sw.ID)
		if err != nil {
			internalError(w, r, "read Feature switches", err)
			return
		}
		out = append(out, f)
	}
	writeJSON(w, http.StatusOK, out)
}

type featureRequest struct {
	On *bool `json:"on"`
}

// setFeature turns a Feature switch on or off, unless the environment
// forces it.
func (a *api) setFeature(w http.ResponseWriter, r *http.Request, c *caller) {
	sw, ok := feature.ByKey(r.PathValue("key"))
	if !ok {
		writeError(w, http.StatusNotFound, "There is no such Feature switch.")
		return
	}
	var req featureRequest
	if !readJSON(w, r, &req, "Send a JSON object with on.") {
		return
	}
	if req.On == nil {
		writeError(w, http.StatusBadRequest, "Send a JSON object with on.")
		return
	}
	before, err := a.features.State(r.Context(), sw.ID)
	if err != nil {
		internalError(w, r, "read Feature switch", err)
		return
	}
	err = a.features.Set(r.Context(), sw.ID, *req.On)
	if errors.Is(err, feature.ErrForced) {
		writeError(w, http.StatusConflict, sw.ForcedNote())
		return
	}
	if err != nil {
		internalError(w, r, "save Feature switch", err)
		return
	}
	if !*req.On {
		a.dropWork(sw.ID)
	}
	if before.Saved != *req.On {
		slog.InfoContext(r.Context(), "Feature switch saved", "feature", sw.Key, "on", *req.On, "by", c.user.ID)
		action := activity.FeatureTurnedOff
		if *req.On {
			action = activity.FeatureTurnedOn
		}
		a.record(r, c.user, action, sw.Name, "")
	}
	f, err := a.featureInfo(r.Context(), sw.ID)
	if err != nil {
		internalError(w, r, "read Feature switch", err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// featureOn reports whether the feature id is on, and otherwise answers
// 409 with the reason.
func (a *api) featureOn(w http.ResponseWriter, r *http.Request, id feature.ID) bool {
	on, err := a.features.On(r.Context(), id)
	if err != nil {
		internalError(w, r, "read Feature switch", err)
		return false
	}
	if !on {
		writeError(w, http.StatusConflict, feature.Get(id).Reason())
	}
	return on
}

// whenOff lists, per Feature switch, the work queued for its feature that
// is dropped when it is switched off and when the Host starts with it
// off. Work already started finishes.
var whenOff = map[feature.ID]func(a *api){
	// Queued Streams go, so yt-dlp doesn't run for them later.
	feature.Streaming: func(a *api) { a.o.Instances.ForgetStreams() },
}

// dropWork drops the work queued for the feature id, which is off.
func (a *api) dropWork(id feature.ID) {
	if drop, ok := whenOff[id]; ok && a.o.Instances != nil {
		drop(a)
	}
}

// dropWorkOfFeaturesOff drops the work queued for every feature that is
// off.
func (a *api) dropWorkOfFeaturesOff(ctx context.Context) {
	for id := range whenOff {
		on, err := a.features.On(ctx, id)
		if err != nil {
			a.problemLog.log.ErrorContext(ctx, "read Feature switch", "feature", feature.Get(id).Key, "err", err)
			continue
		}
		if !on {
			a.dropWork(id)
		}
	}
}
