package server

import (
	"context"
	"net/http"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// listSoundsNeed is what listing the Sounds needs: play a Sound, on the
// Host or on any Instance, or manage Sounds, while the soundboard is on.
// The "sounds" event goes to the same callers.
var listSoundsNeed = anywhere(access.PlaySound, access.ManageSounds).when(feature.Soundboard)

// mayHearOfSounds reports whether c hears the "sounds" event: whether
// they may list the Sounds now.
func (a *api) mayHearOfSounds(ctx context.Context, c *caller) (bool, error) {
	on, err := a.features.On(ctx, feature.Soundboard)
	if err != nil || !on {
		return false, err
	}
	return a.allowedAnywhere(ctx, listSoundsNeed, c)
}

// soundInfo is a Sound as the API shows it.
type soundInfo struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	DurationMs int64  `json:"durationMs"`
	// Volume is its own volume in percent, null for the default.
	Volume *int `json:"volume"`
	// AddedBy is who added it, null once that User is gone.
	AddedBy   *userRef  `json:"addedBy"`
	CreatedAt time.Time `json:"createdAt"`
}

func newSoundInfo(s store.Sound) soundInfo {
	info := soundInfo{ID: s.ID, Name: s.Name, DurationMs: s.Duration.Milliseconds(), CreatedAt: s.CreatedAt}
	if s.Volume != 0 {
		v := s.Volume
		info.Volume = &v
	}
	if s.AddedBy != 0 {
		info.AddedBy = &userRef{ID: s.AddedBy, Username: s.AddedByName}
	}
	return info
}

// listSounds returns every Sound, by name.
func (a *api) listSounds(w http.ResponseWriter, r *http.Request, _ *caller) {
	sounds, err := a.o.Store.Sounds(r.Context())
	if err != nil {
		internalError(w, r, "list Sounds", err)
		return
	}
	out := make([]soundInfo, 0, len(sounds))
	for _, s := range sounds {
		out = append(out, newSoundInfo(s))
	}
	writeJSON(w, http.StatusOK, out)
}
