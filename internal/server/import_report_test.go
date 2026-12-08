package server_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/voice/voicetest"
)

func TestOwnersSeeTheLastImportReport(t *testing.T) {
	db := openStore(t)
	o := options(t, db)
	o.ImportReports = t.TempDir()
	h := startHost(t, db, &voicetest.Platform{}, o, nil)
	if res := h.owner.do(http.MethodPost, "/api/v1/setup", credentials("alice", "correct horse")); res.Code != http.StatusCreated {
		t.Fatalf("setup: status = %d", res.Code)
	}
	bob, _ := h.addUser("bob")

	if res := h.owner.do(http.MethodGet, "/api/v1/imports/sinusbot/last", ""); res.Code != http.StatusNotFound {
		t.Errorf("without a report: status = %d, want 404", res.Code)
	}
	for name, body := range map[string]string{
		"sinusbot-20261201T100000.000000000Z.json": `{"owner":"alice","dryRun":true}`,
		"sinusbot-20261201T100000.000000000Z.md":   "# older",
		"sinusbot-20261208T100000.000000000Z.json": `{"owner":"alice","dryRun":false}`,
		"sinusbot-20261208T100000.000000000Z.md":   "# SinusBot import",
	} {
		if err := os.WriteFile(filepath.Join(o.ImportReports, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	res := h.owner.do(http.MethodGet, "/api/v1/imports/sinusbot/last", "")
	if res.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", res.Code, res.Body)
	}
	got := decodeAs[struct {
		Report struct {
			DryRun *bool `json:"dryRun"`
		} `json:"report"`
		Markdown string `json:"markdown"`
	}](t, res)
	if got.Report.DryRun == nil || *got.Report.DryRun || got.Markdown != "# SinusBot import" {
		t.Errorf("report = dryRun %v, markdown %q; want the latest, not a dry run, with its Markdown", got.Report.DryRun, got.Markdown)
	}
	if res := bob.do(http.MethodGet, "/api/v1/imports/sinusbot/last", ""); res.Code != http.StatusForbidden {
		t.Errorf("for a non-Owner: status = %d, want 403", res.Code)
	}
}
