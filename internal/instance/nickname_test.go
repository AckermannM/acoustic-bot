package instance_test

import (
	"testing"
	"testing/synctest"

	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

func newFluxerManager(t *testing.T) (*instance.Manager, *voicetest.Platform) {
	t.Helper()
	p := &voicetest.Platform{Channels: channels}
	m := instance.NewManager(instance.Options{Platforms: voice.Platforms{voice.Fluxer: p}, Backoff: backoff})
	t.Cleanup(func() { m.Shutdown(t.Context()) })
	return m, p
}

func TestAnEditedNicknameReachesAConnectedInstance(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newFluxerManager(t)
		m.Connect(1, fluxerCfg)
		synctest.Wait()
		edited := fluxerCfg
		edited.Nickname = "Night DJ"
		m.Reconfigure(1, edited)
		synctest.Wait()
		if got := p.Live()[0].Nickname(); got != "Night DJ" || len(p.Attempts()) != 1 {
			t.Errorf("nickname = %q after %d attempts, want the new one without connecting again", got, len(p.Attempts()))
		}
	})
}

func TestANicknameEditedWhileConnectingIsUsed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newFluxerManager(t)
		edited := fluxerCfg
		edited.Nickname = "Night DJ"
		p.Refuse = func(voice.Config) error {
			m.Reconfigure(1, edited)
			return nil
		}
		m.Connect(1, fluxerCfg)
		synctest.Wait()
		if got := p.Live()[0].Nickname(); got != "Night DJ" {
			t.Errorf("nickname = %q, want the one edited meanwhile", got)
		}
	})
}

func TestTheStatusSaysWhyTheNicknameIsAnother(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, p := newFluxerManager(t)
		m.Connect(1, fluxerCfg)
		synctest.Wait()
		w := m.Watch()
		t.Cleanup(w.Close)
		p.Live()[0].Misname("it isn't allowed to")
		synctest.Wait()
		if len(w.Changed()) == 0 {
			t.Error("the problem wasn't announced")
		}
		if st := m.Status(1); st.State != instance.Connected || st.NicknameProblem != "it isn't allowed to" {
			t.Errorf("status = %+v, want it connected with the reason", st)
		}
		p.Live()[0].Misname("")
		synctest.Wait()
		if len(w.Changed()) == 0 || m.Status(1).NicknameProblem != "" {
			t.Error("the end of the problem wasn't announced")
		}
	})
}
