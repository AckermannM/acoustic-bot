package server_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestAFluxerInstanceTakesANewNicknameAtOnceOrSaysWhyNot(t *testing.T) {
	h, fluxer := newFluxerHost(t)
	in := h.create(stageJSON)
	path := fmt.Sprintf("/api/v1/instances/%d", in.ID)
	h.owner.do(http.MethodPost, path+"/connect", "")
	h.waitFor(in.ID, "connected")
	session := fluxer.Live()[0]

	if res := h.owner.do(http.MethodPatch, path, `{"nickname":"Night DJ"}`); res.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", res.Code, res.Body)
	}
	if got := session.Nickname(); got != "Night DJ" || session.Ended() {
		t.Errorf("nickname = %q, want the new one on the same connection", got)
	}
	if body := h.owner.do(http.MethodGet, path, "").Body.String(); strings.Contains(body, "nicknameProblem") {
		t.Errorf("a problem is reported though there is none: %s", body)
	}
	session.Misname("it isn't allowed to")
	if body := h.owner.do(http.MethodGet, path, "").Body.String(); !strings.Contains(body, `"nicknameProblem":"it isn't allowed to"`) {
		t.Errorf("the answer doesn't say why the name is another: %s", body)
	}
}
