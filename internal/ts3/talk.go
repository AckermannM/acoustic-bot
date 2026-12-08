package ts3

import (
	"context"
	"time"

	"github.com/honeybbq/teamspeak-go"
	"github.com/honeybbq/teamspeak-go/client"
)

// talkSilence is how long without a voice frame ends someone's talking
// when their end-of-speech frame was lost.
const talkSilence = 500 * time.Millisecond

// talkers tracks who talks, from the voice frames the Session receives. The
// zero value is ready; it isn't safe for concurrent use.
type talkers struct {
	last map[teamspeak.ClientID]time.Time
}

// heard records a frame from id at at, the end of their speech if end, and
// reports whether that started or stopped their talking.
func (t *talkers) heard(id teamspeak.ClientID, at time.Time, end bool) bool {
	_, was := t.last[id]
	if end {
		delete(t.last, id)
		return was
	}
	if t.last == nil {
		t.last = map[teamspeak.ClientID]time.Time{}
	}
	t.last[id] = at
	return !was
}

// expire stops the talking of everyone not heard for talkSilence by now,
// and reports whether anyone stopped.
func (t *talkers) expire(now time.Time) bool {
	changed := false
	for id, at := range t.last {
		if now.Sub(at) >= talkSilence {
			delete(t.last, id)
			changed = true
		}
	}
	return changed
}

func (t *talkers) talking(id teamspeak.ClientID) bool {
	_, ok := t.last[id]
	return ok
}

// listen tracks who talks in the Session's channel from the voice frames r
// receives, until ctx ends. Whispers don't count.
func (s *session) listen(ctx context.Context, r *client.VoiceReceiver) {
	frames := make(chan client.VoicePacket)
	go func() {
		defer close(frames)
		for {
			var p client.VoicePacket
			if err := r.Read(ctx, &p); err != nil {
				return
			}
			select {
			case frames <- p:
			case <-ctx.Done():
				return
			}
		}
	}()
	tick := time.NewTicker(talkSilence / 5)
	defer tick.Stop()
	for {
		changed := false
		select {
		case p, ok := <-frames:
			if !ok {
				return
			}
			if p.Whisper {
				continue
			}
			s.mu.Lock()
			changed = s.talk.heard(p.ClientID, p.ReceivedAt, len(p.Data) == 0)
			s.mu.Unlock()
		case now := <-tick.C:
			s.mu.Lock()
			changed = s.talk.expire(now)
			s.mu.Unlock()
		case <-ctx.Done():
			return
		}
		if changed {
			s.changed()
		}
	}
}
