package server

import (
	"errors"
	"net/http"
	"strconv"
	"time"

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

// soundRequest names the Instance a Sound plays or stops on.
type soundRequest struct {
	// Instance is its ID. null, or none, is "where I am".
	Instance *int64 `json:"instance"`
}

// notWhereIAmMessage refuses a "where I am" request that finds no Instance.
const notWhereIAmMessage = "You aren't in a channel with an Instance you may use."

// soundInstance returns the Instance the request body names, once c may
// play a Sound there, or answers. An unknown Instance is checked against
// c's Permissions on the Host, as the guard does for a path's, so a
// refusal doesn't tell whether it exists.
//
// With no Instance named it is "where I am": see whereIAm.
//
// It is the one place that picks the Instance for the soundboard, and
// maySound the one filter on it.
func (a *api) soundInstance(w http.ResponseWriter, r *http.Request, c *caller) (store.Instance, bool) {
	var req soundRequest
	if !readJSON(w, r, &req, "Send a JSON object with instance, the Instance's ID, or null for where you are.") {
		return store.Instance{}, false
	}
	if req.Instance == nil {
		return a.whereIAm(w, r, c, func(in store.Instance) bool { return maySound(c, in) })
	}
	in, err := a.o.Store.Instance(r.Context(), *req.Instance)
	found := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		internalError(w, r, "look up Instance", err)
		return store.Instance{}, false
	}
	allowed := onSoundInstance.allows(c.onUnknown())
	if found {
		allowed = maySound(c, in)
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

// whereIAm returns the Instance "where I am": of the connected Instances
// in a channel with one of c's linked Voice identities, the one with the
// lowest ID that admits lets through. With none it answers 409.
func (a *api) whereIAm(w http.ResponseWriter, r *http.Request, c *caller, admits func(store.Instance) bool) (store.Instance, bool) {
	vis, err := a.o.Store.UserVoiceIdentities(r.Context(), c.user.ID)
	if err != nil {
		internalError(w, r, "list Voice identities", err)
		return store.Instance{}, false
	}
	uids := make([]string, 0, len(vis))
	for _, v := range vis {
		uids = append(uids, v.UID)
	}
	for _, id := range a.o.Instances.Where(uids) {
		in, err := a.o.Store.Instance(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			internalError(w, r, "look up Instance", err)
			return store.Instance{}, false
		}
		if admits(in) {
			return in, true
		}
	}
	writeError(w, http.StatusConflict, notWhereIAmMessage)
	return store.Instance{}, false
}

// maySound reports whether c may play or stop a Sound on in: play a
// Sound there and, for a Companion App, in within its grant. It filters
// both a picked Instance and the ones "where I am" finds.
func maySound(c *caller, in store.Instance) bool {
	return c.mayUse(in.ID) && onSoundInstance.allows(c.on(in))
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
	undo, ok := a.startSoundCooldown(w, r, c)
	if !ok {
		return
	}
	err = a.o.Instances.PlaySound(in.ID, instance.NewSound(s, path))
	if err != nil {
		undo()
	}
	a.answerControl(w, r, c, in, "play Sound", err)
}

// startSoundCooldown starts c's User's cooldown between Sounds, Host-wide,
// and returns a func that takes it back should the Sound not start. Within
// the cooldown it answers 429 with the seconds left.
func (a *api) startSoundCooldown(w http.ResponseWriter, r *http.Request, c *caller) (func(), bool) {
	d, err := a.o.Store.SoundCooldown(r.Context())
	if err != nil {
		internalError(w, r, "look up the Sound cooldown", err)
		return nil, false
	}
	wait, undo := a.soundCooldown.start(c.user.ID, a.o.Now(), d)
	if wait > 0 {
		secs := strconv.Itoa(int((wait + time.Second - 1) / time.Second))
		w.Header().Set("Retry-After", secs)
		writeError(w, http.StatusTooManyRequests, "Wait "+secs+" s before your next Sound.")
		return nil, false
	}
	return undo, true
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
