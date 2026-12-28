package fluxer

import "github.com/AckermannM/acoustic-bot/internal/voice"

// Clients returns nobody yet. A Voice identity is still known by its UID
// alone, and a Fluxer user ID could equal one linked on another platform or
// installation: whoever that is would pass for the linked User.
func (s *session) Clients() []voice.Client { return nil }

func (s *session) Changes() <-chan struct{} { return s.changes }

// changed signals a change, unless one already waits or the Session ended.
func (s *session) changed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	select {
	case s.changes <- struct{}{}:
	default:
	}
}
