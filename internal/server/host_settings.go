package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// linkSettings are the Host settings for saving links.
type linkSettings struct {
	// PlaylistMax is how many items of a playlist link are saved.
	PlaylistMax int `json:"playlistMax"`
}

// activitySettings are the activity log's Host settings.
type activitySettings struct {
	// RetentionDays is how many days entries are kept.
	RetentionDays int `json:"retentionDays"`
}

// soundboardSettings are the soundboard's Host settings. PUT
// /api/v1/settings/soundboard replaces the whole object, so a client sends
// both fields: one left out is 0, which the maximum length refuses and the
// cooldown takes as no wait.
type soundboardSettings struct {
	// MaxLengthSeconds is the longest Sound an upload may add. Sounds
	// already there play whatever their length.
	MaxLengthSeconds int `json:"maxLengthSeconds"`
	// CooldownSeconds is how long a User waits after starting a Sound
	// before they may start another; 0 is no wait.
	CooldownSeconds int `json:"cooldownSeconds"`
}

// hostSettings are the Host settings with nothing to them but a value:
// they share one shape of endpoints, under /api/v1/settings/, and need
// Host settings.
func (a *api) hostSettings() []route {
	need := requires(access.EditHostSettings)
	var out []route
	out = append(out, hostSetting[store.StreamCacheLimits]{
		name:    "the Stream cache's limits",
		shape:   "a JSON object with maxAgeDays and maxGB",
		get:     a.o.Store.StreamCacheLimits,
		set:     a.o.Store.SetStreamCacheLimits,
		invalid: store.ErrBadStreamCacheLimits,
		why:     "The Stream cache keeps audio for at least a day and up to some GB above 0.",
	}.routes("stream-cache", need)...)
	out = append(out, hostSetting[linkSettings]{
		name:  "the playlist cap",
		shape: "a JSON object with playlistMax",
		get: func(ctx context.Context) (linkSettings, error) {
			n, err := a.o.Store.LinkPlaylistMax(ctx)
			return linkSettings{PlaylistMax: n}, err
		},
		set: func(ctx context.Context, s linkSettings) error {
			return a.o.Store.SetLinkPlaylistMax(ctx, s.PlaylistMax)
		},
		invalid: store.ErrBadLinkPlaylistMax,
		why:     "A playlist link saves between 1 and 5000 items.",
	}.routes("links", need)...)
	out = append(out, hostSetting[activitySettings]{
		name:  "the activity log's retention",
		shape: "a JSON object with retentionDays",
		get: func(ctx context.Context) (activitySettings, error) {
			days, err := a.o.Store.ActivityRetention(ctx)
			return activitySettings{RetentionDays: days}, err
		},
		set: func(ctx context.Context, s activitySettings) error {
			return a.o.Store.SetActivityRetention(ctx, s.RetentionDays)
		},
		invalid: store.ErrRetentionOutOfRange,
		why: fmt.Sprintf("The activity log keeps entries %d to %d days.",
			activity.MinRetentionDays, activity.MaxRetentionDays),
		// Entries older than the new retention go at once.
		saved: func(ctx context.Context) error { return a.o.Store.PruneActivity(ctx, time.Now()) },
	}.routes("activity", need)...)
	out = append(out, hostSetting[soundboardSettings]{
		name:  "the soundboard's settings",
		shape: "a JSON object with maxLengthSeconds and cooldownSeconds",
		get: func(ctx context.Context) (soundboardSettings, error) {
			maxLen, err := a.o.Store.SoundMaxLength(ctx)
			if err != nil {
				return soundboardSettings{}, err
			}
			cooldown, err := a.o.Store.SoundCooldown(ctx)
			return soundboardSettings{
				MaxLengthSeconds: int(maxLen / time.Second),
				CooldownSeconds:  int(cooldown / time.Second),
			}, err
		},
		set: func(ctx context.Context, s soundboardSettings) error {
			return a.o.Store.SetSoundboardSettings(ctx, store.SoundboardSettings{
				MaxLength: time.Duration(s.MaxLengthSeconds) * time.Second,
				Cooldown:  time.Duration(s.CooldownSeconds) * time.Second,
			})
		},
		invalid: store.ErrBadSoundboardSettings,
		why: fmt.Sprintf("A Sound is at most %d to %d seconds long, and the cooldown between Sounds is 0 to %d seconds.",
			store.MinSoundMaxLength/time.Second, store.MaxSoundMaxLength/time.Second, store.MaxSoundCooldown/time.Second),
	}.routes("soundboard", need.when(feature.Soundboard))...)
	return out
}

// hostSetting is a Host setting that its endpoints read with GET and
// replace with PUT, as one JSON object of type T.
type hostSetting[T any] struct {
	// name says what the setting is, in logs, such as "the Stream cache's
	// limits".
	name string
	// shape says how to send it, such as "a JSON object with playlistMax".
	shape string
	get   func(ctx context.Context) (T, error)
	// set saves a value, or refuses it with invalid.
	set     func(ctx context.Context, v T) error
	invalid error
	// why is the answer to a value set refuses.
	why string
	// saved, if set, runs once a value is saved, such as dropping what
	// it no longer keeps.
	saved func(ctx context.Context) error
}

// routes returns the setting's GET and PUT endpoints at path, under
// /api/v1/settings/, for callers who pass need.
func (s hostSetting[T]) routes(path string, need need) []route {
	return []route{
		{"GET /api/v1/settings/" + path, need, s.read},
		{"PUT /api/v1/settings/" + path, need, s.write},
	}
}

func (s hostSetting[T]) read(w http.ResponseWriter, r *http.Request, _ *caller) {
	v, err := s.get(r.Context())
	if err != nil {
		internalError(w, r, "look up "+s.name, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s hostSetting[T]) write(w http.ResponseWriter, r *http.Request, c *caller) {
	var v T
	if !readJSON(w, r, &v, "Send "+s.shape+".") {
		return
	}
	err := s.set(r.Context(), v)
	if errors.Is(err, s.invalid) {
		writeError(w, http.StatusBadRequest, s.why)
		return
	}
	if err != nil {
		internalError(w, r, "set "+s.name, err)
		return
	}
	slog.InfoContext(r.Context(), "Host setting saved", "setting", s.name, "value", v, "by", c.user.ID)
	if s.saved != nil {
		if err := s.saved(r.Context()); err != nil {
			internalError(w, r, "apply "+s.name, err)
			return
		}
	}
	s.read(w, r, c)
}
