package feature_test

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

func on(t *testing.T, s *feature.Switches, id feature.ID) bool {
	t.Helper()
	ok, err := s.On(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func TestEachForcedSwitchIsLoggedOnce(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey || a.Key == slog.LevelKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	feature.LogForced(log, feature.Overrides{})
	if buf.Len() != 0 {
		t.Errorf("nothing forced, but logged %q", buf.String())
	}
	feature.LogForced(log, feature.Overrides{feature.PasswordReset: feature.ForcedOff})
	if got, want := buf.String(), `msg="feature password reset forced off by ACOUSTIC_BOT_PASSWORD_RESET_ENABLED"`+"\n"; got != want {
		t.Errorf("logged %q, want %q", got, want)
	}
}

func TestASwitchIsOnUntilTurnedOff(t *testing.T) {
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	s := feature.New(db, feature.Overrides{})
	if !on(t, s, feature.PasswordReset) {
		t.Error("a switch never saved is off")
	}
	if err := s.Set(t.Context(), feature.PasswordReset, false); err != nil {
		t.Fatal(err)
	}
	if on(t, s, feature.PasswordReset) {
		t.Error("turned off, it is still on")
	}
	if err := s.Set(t.Context(), feature.PasswordReset, true); err != nil {
		t.Fatal(err)
	}
	if !on(t, s, feature.PasswordReset) {
		t.Error("turned on again, it is still off")
	}
}

func TestTheEnvironmentWinsAndTheSavedChoiceStaysUnderneath(t *testing.T) {
	db, err := store.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := feature.New(db, feature.Overrides{}).Set(t.Context(), feature.PasswordReset, false); err != nil {
		t.Fatal(err)
	}

	forcedOn := feature.New(db, feature.Overrides{feature.PasswordReset: feature.ForcedOn})
	if !on(t, forcedOn, feature.PasswordReset) {
		t.Error("forced on, but off")
	}
	if err := forcedOn.Set(t.Context(), feature.PasswordReset, true); !errors.Is(err, feature.ErrForced) {
		t.Errorf("changing a forced switch: err = %v, want ErrForced", err)
	}
	st, err := forcedOn.State(t.Context(), feature.PasswordReset)
	if err != nil {
		t.Fatal(err)
	}
	if !st.On || st.Saved || st.Forced != feature.ForcedOn {
		t.Errorf("state = %+v, want on, forced on, saved off", st)
	}

	forcedOff := feature.New(db, feature.Overrides{feature.PasswordReset: feature.ForcedOff})
	if err := feature.New(db, feature.Overrides{}).Set(t.Context(), feature.PasswordReset, true); err != nil {
		t.Fatal(err)
	}
	if on(t, forcedOff, feature.PasswordReset) {
		t.Error("forced off, but on")
	}

	// Without the variable, the saved choice applies again.
	if !on(t, feature.New(db, feature.Overrides{}), feature.PasswordReset) {
		t.Error("unforced, the saved choice (on) doesn't apply")
	}
}

func TestWithoutACheckEveryFeatureIsOn(t *testing.T) {
	var none feature.Check
	for _, sw := range feature.All() {
		if ok, err := none.On(t.Context(), sw.ID); !ok || err != nil {
			t.Errorf("%s: on = %v, err = %v; want on", sw.Key, ok, err)
		}
	}
}
