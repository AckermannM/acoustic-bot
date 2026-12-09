package feature

import (
	"context"
	"errors"
)

// ErrForced refuses to change a switch the environment forces.
var ErrForced = errors.New("the switch is forced by the environment")

// Store keeps the choices saved in the web UI; the store is one.
type Store interface {
	// FeatureSwitch returns the saved choice for the switch key, on if
	// none was saved.
	FeatureSwitch(ctx context.Context, key string) (bool, error)
	SetFeatureSwitch(ctx context.Context, key string, on bool) error
}

// Switches answers whether a feature is on, from what the environment
// forces and what the web UI saved.
type Switches struct {
	store  Store
	forced Overrides
}

// New returns the Host's switches, with forced from the environment over
// the choices saved in store.
func New(store Store, forced Overrides) *Switches {
	return &Switches{store: store, forced: forced}
}

// State is a switch as it stands.
type State struct {
	Switch
	// On tells whether the feature is on.
	On bool
	// Saved is the web UI's choice, which applies while not forced.
	Saved bool
	// Forced is what the environment says.
	Forced Force
}

// On reports whether the feature id is on.
func (s *Switches) On(ctx context.Context, id ID) (bool, error) {
	st, err := s.State(ctx, id)
	return st.On, err
}

// Check reports whether the feature id is on; (*Switches).On is one. It
// is what packages outside the server are given, so they ask without
// depending on Switches. A nil Check has every feature on.
type Check func(ctx context.Context, id ID) (bool, error)

// On reports whether the feature id is on: always, if c is nil.
func (c Check) On(ctx context.Context, id ID) (bool, error) {
	if c == nil {
		return true, nil
	}
	return c(ctx, id)
}

// State returns where the switch id stands.
func (s *Switches) State(ctx context.Context, id ID) (State, error) {
	sw := Get(id)
	saved, err := s.store.FeatureSwitch(ctx, sw.Key)
	if err != nil {
		return State{}, err
	}
	st := State{Switch: sw, Saved: saved, Forced: s.forced[id], On: saved}
	switch st.Forced {
	case ForcedOn:
		st.On = true
	case ForcedOff:
		st.On = false
	}
	return st, nil
}

// Reason is the answer to a request for the feature id while it is off.
func (s *Switches) Reason(id ID) string { return s.forced.Reason(id) }

// Set saves the web UI's choice for the switch id, or returns ErrForced
// if the environment forces it.
func (s *Switches) Set(ctx context.Context, id ID, on bool) error {
	if s.forced[id] != Unforced {
		return ErrForced
	}
	return s.store.SetFeatureSwitch(ctx, Get(id).Key, on)
}
