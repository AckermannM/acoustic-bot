package instance_test

import (
	"testing"
	"testing/synctest"

	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

// Nobody else needs to come or go for it.
func TestAChangeOfTheInstancesOwnChannelIsAnnounced(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &voicetest.Platform{Channels: channels}
		m := instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.TeamSpeak3: p}, Backoff: backoff})
		t.Cleanup(func() { m.Shutdown(t.Context()) })
		m.Connect(7, cfg)
		synctest.Wait()
		s := p.Live()[0]

		w := m.Watch()
		t.Cleanup(w.Close)
		s.Drag(channels[0].ID)
		synctest.Wait()
		if len(w.Changed()) == 0 {
			t.Error("being dragged wasn't announced")
		}
		s.Silence("a moderator muted it")
		synctest.Wait()
		if len(w.Changed()) == 0 {
			t.Error("being muted wasn't announced")
		}
		if ch := m.Status(7).Channel; ch == nil || ch.Silenced == "" {
			t.Errorf("channel = %+v, want it to say the Instance is silenced", ch)
		}
	})
}
