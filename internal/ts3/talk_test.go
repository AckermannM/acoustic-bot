package ts3

import (
	"testing"
	"time"
)

func TestSomeoneTalksFromTheirFirstFrameUntilTheirEndOrSilence(t *testing.T) {
	var tk talkers
	t0 := time.Unix(1000, 0)

	if !tk.heard(5, t0, false) || !tk.talking(5) {
		t.Fatal("a voice frame doesn't start talking")
	}
	if tk.heard(5, t0.Add(20*time.Millisecond), false) {
		t.Error("a second frame reports a change")
	}
	if !tk.heard(5, t0.Add(40*time.Millisecond), true) || tk.talking(5) {
		t.Error("the end of speech doesn't stop talking")
	}

	tk.heard(6, t0, false)
	if tk.expire(t0.Add(talkSilence - time.Millisecond)) {
		t.Error("talking stopped before the silence was long enough")
	}
	if !tk.expire(t0.Add(talkSilence)) || tk.talking(6) {
		t.Error("talking didn't stop after a silence, with the end of speech lost")
	}
}
