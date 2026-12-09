package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// soundControlNeed is what the guard asks of playing or stopping a
// Sound: the soundboard on and play a Sound somewhere. The Instance is in
// the body, not the path, so soundInstance checks the Permission on it.
var soundControlNeed = anywhere(access.PlaySound).when(feature.Soundboard)

// onSoundInstance is what playing or stopping a Sound needs on the
// Instance it is for.
var onSoundInstance = onInstance(access.PlaySound)

// mayPlaySoundOn reports whether c may play or stop a Sound on in: play
// a Sound there and, for a Companion App, in within its grant. "Where I
// am" keeps only the Instances it allows.
func (c *caller) mayPlaySoundOn(in store.Instance) bool {
	return c.mayUse(in.ID) && onSoundInstance.allows(c.on(in))
}

// soundRequest names the Instance a Sound plays or stops on.
type soundRequest struct {
	// Instance is its ID. null is "where I am", which isn't served yet.
	Instance *int64 `json:"instance"`
}

// soundInstance returns the Instance the request body names, once c may
// play a Sound there, or answers. An unknown Instance is checked against
// c's Permissions on the Host, as the guard does for a path's, so a
// refusal doesn't tell whether it exists.
//
// It is the one place that picks the Instance for the soundboard. A
// Companion App's grant limits it through c.on, which gives an app no
// Permissions on an Instance outside its grant: "where I am" keeps only
// the Instances mayPlaySoundOn allows.
func (a *api) soundInstance(w http.ResponseWriter, r *http.Request, c *caller) (store.Instance, bool) {
	var req soundRequest
	if !readJSON(w, r, &req, "Send a JSON object with instance, the Instance's ID.") {
		return store.Instance{}, false
	}
	if req.Instance == nil {
		writeError(w, http.StatusBadRequest, "Pick the Instance to play on.")
		return store.Instance{}, false
	}
	in, err := a.o.Store.Instance(r.Context(), *req.Instance)
	found := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		internalError(w, r, "look up Instance", err)
		return store.Instance{}, false
	}
	allowed := onSoundInstance.allows(c.onUnknown())
	if found {
		allowed = c.mayPlaySoundOn(in)
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "You lack the Permission "+onSoundInstance.String()+".")
		return store.Instance{}, false
	}
	if !found {
		noSuchInstance(w)
		return store.Instance{}, false
	}
	return in, true
}

// playSound plays the Sound the path names on the Instance the body
// names, in place of any Sound that plays there. It answers with the
// Instance.
func (a *api) playSound(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.soundInstance(w, r, c)
	if !ok {
		return
	}
	s, err := a.pathSound(r)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "No such Sound.")
		return
	}
	if err != nil {
		internalError(w, r, "look up Sound", err)
		return
	}
	path, err := a.o.Blobs.Path(s.Blob)
	if err != nil {
		internalError(w, r, "find the Sound's audio", err)
		return
	}
	a.answerControl(w, r, c, in, "play Sound", a.o.Instances.PlaySound(in.ID, instance.NewSound(s, path)))
}

// pathSound returns the Sound the path's {id} names, or store.ErrNotFound.
func (a *api) pathSound(r *http.Request) (store.Sound, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return store.Sound{}, store.ErrNotFound
	}
	return a.o.Store.Sound(r.Context(), id)
}

// stopSound stops the Sound that plays on the Instance the body names,
// whoever started it. It answers with the Instance.
func (a *api) stopSound(w http.ResponseWriter, r *http.Request, c *caller) {
	in, ok := a.soundInstance(w, r, c)
	if !ok {
		return
	}
	a.answerControl(w, r, c, in, "stop Sound", a.o.Instances.StopSound(in.ID))
}
