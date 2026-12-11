package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/feature"
)

// serves is what the server does for one Feature switch besides refusing
// its routes while it is off (need.when).
type serves struct {
	// setup is what the feature needs from the Host besides its switch
	// being on; nil if nothing. Forced on without it, it is a Host
	// problem.
	setup *setup
	// drop drops the work queued for the feature when it is switched off
	// and when the Host starts with it off; nil if none. Work already
	// started finishes.
	drop func(a *api)
}

// setup is what a feature needs from the Host besides its switch being
// on.
type setup struct {
	// missing says what of it is missing, "" if nothing.
	missing func(a *api, ctx context.Context) (string, error)
	// card is the Host settings card that supplies it.
	card card
}

// ytdlpRuns is the setup of the features that run yt-dlp.
var ytdlpRuns = &setup{missing: (*api).cantRunYtDlp, card: cardYtDlp}

// serving lists, per Feature switch that needs any, what the server does
// for it. A new switch adds its entry here.
var serving = map[feature.ID]serves{
	feature.PasswordReset: {setup: &setup{missing: (*api).cantEmail, card: cardSMTP}},
	// Queued Streams go, so yt-dlp doesn't run for them later.
	feature.Streaming: {setup: ytdlpRuns, drop: func(a *api) {
		if a.o.Instances != nil {
			a.o.Instances.ForgetStreams()
		}
	}},
	// Playlist saves stop as if cancelled, the item they download
	// included (story 31 of #119, over ADR-0004's "work already started
	// finishes"): yt-dlp stops and its Route is released, their pending
	// items leave the Queues, and each requester is told why.
	feature.Downloads: {setup: ytdlpRuns, drop: func(a *api) { a.o.Jobs.StopSaves() }},
	// Apps waiting to pair have to ask again once Companion Apps are back.
	feature.CompanionApps: {drop: func(a *api) { a.pairings.drop() }},
}

// featureInfo is a Feature switch as the Features card shows it.
type featureInfo struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// On tells whether the feature is on.
	On bool `json:"on"`
	// Saved is the web UI's choice, which applies while not forced.
	Saved bool `json:"saved"`
	// Forced tells whether the environment forces On.
	Forced bool `json:"forced"`
	// Notes go under the switch: which variable forces it, and what
	// keeps the feature from working while on.
	Notes []string `json:"notes"`
}

// unusable says what keeps the feature id from working even while its
// switch is on, or "" if nothing does. A switch allows a feature; it never
// supplies its setup.
func (a *api) unusable(ctx context.Context, id feature.ID) (string, error) {
	if s := serving[id].setup; s != nil {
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
	f := featureInfo{
		Key: st.Key, Name: st.Name, Description: st.Description,
		On: st.On, Saved: st.Saved, Forced: st.Forced != feature.Unforced,
		Notes: []string{},
	}
	if f.Forced {
		f.Notes = append(f.Notes, st.ForcedNote())
	}
	if f.On && why != "" {
		f.Notes = append(f.Notes, "On, but "+why+".")
	}
	return f, nil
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
	a.accessChanged.wake()
	if before.Saved != *req.On {
		a.o.Log.InfoContext(r.Context(), "Feature switch saved", "feature", sw.Key, "on", *req.On, "by", c.user.ID)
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
		a.writeFeatureOff(w, id)
	}
	return on
}

// dropWork drops the work queued for the feature id, which is off.
func (a *api) dropWork(id feature.ID) {
	if drop := serving[id].drop; drop != nil {
		drop(a)
	}
}

// dropWorkOfFeaturesOff drops the work queued for every feature that is
// off.
func (a *api) dropWorkOfFeaturesOff(ctx context.Context) {
	for _, sw := range feature.All() {
		on, err := a.features.On(ctx, sw.ID)
		if err != nil {
			a.o.Log.ErrorContext(ctx, "read Feature switch", "feature", sw.Key, "err", err)
			continue
		}
		if !on {
			a.dropWork(sw.ID)
		}
	}
}

// switchState is a Feature switch as the web UI is told of it, to hide
// what is off and say why.
type switchState struct {
	On bool `json:"on"`
	// Name is what it turns on and off, such as "streaming links".
	Name string `json:"name"`
	// Reason is why what it covers isn't offered while off.
	Reason string `json:"reason"`
	// Forced tells whether the environment forces On, so no one can
	// change it in the web UI.
	Forced bool `json:"forced"`
}

// switchStates returns every Feature switch by key, for /about.
func (a *api) switchStates(ctx context.Context) map[string]switchState {
	out := map[string]switchState{}
	for _, sw := range feature.All() {
		st, err := a.features.State(ctx, sw.ID)
		if err != nil {
			a.o.Log.WarnContext(ctx, "read Feature switch", "feature", sw.Key, "err", err)
		}
		out[sw.Key] = switchState{On: st.On, Name: sw.Name, Reason: a.features.Reason(sw.ID), Forced: a.o.Features[sw.ID] != feature.Unforced}
	}
	return out
}
