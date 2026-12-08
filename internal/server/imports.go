package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// lastImportReport answers with the last SinusBot import's report, which
// the CLI saved as JSON and Markdown: only Owners may see it, as only they
// can run imports.
func (a *api) lastImportReport(w http.ResponseWriter, r *http.Request, c *caller) {
	if !c.user.Owner {
		writeError(w, http.StatusForbidden, "Only an Owner can see import reports.")
		return
	}
	noReport := func() { writeError(w, http.StatusNotFound, "No SinusBot import has run on this Host yet.") }
	if a.o.ImportReports == "" {
		noReport()
		return
	}
	// Report names hold their UTC time, so the last one sorts last.
	names, err := filepath.Glob(filepath.Join(a.o.ImportReports, "sinusbot-*.json"))
	if err != nil {
		internalError(w, r, "list import reports", err)
		return
	}
	if len(names) == 0 {
		noReport()
		return
	}
	slices.Sort(names)
	last := names[len(names)-1]
	report, err := os.ReadFile(last)
	if errors.Is(err, os.ErrNotExist) {
		noReport()
		return
	}
	if err != nil {
		internalError(w, r, "read import report", err)
		return
	}
	if !json.Valid(report) {
		internalError(w, r, "read import report", errors.New(last+" isn't JSON"))
		return
	}
	md, err := os.ReadFile(strings.TrimSuffix(last, ".json") + ".md")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		internalError(w, r, "read import report", err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Report   json.RawMessage `json:"report"`
		Markdown string          `json:"markdown"`
	}{report, string(md)})
}
