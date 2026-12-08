package sinusbot

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// ImportReport is what one Import run did, or would do in a dry run.
type ImportReport struct {
	// Source is "SinusBot".
	Source  string    `json:"source"`
	DataDir string    `json:"dataDir"`
	BotID   string    `json:"botId"`
	At      time.Time `json:"at"`
	DryRun  bool      `json:"dryRun"`
	// Owner is the username of the Owner who ran it.
	Owner string `json:"owner"`
	// Counts are per kind ("folder", "track", "station", "stream",
	// "sound", "playlist", "playlist entry", "url") and action
	// ("added", "updated", "unchanged", "kept", "deleted", "listed",
	// "skipped").
	Counts map[string]map[string]int `json:"counts"`
	// Items are what it imported or found imported.
	Items []ImportedItem `json:"items"`
	// Skipped are SinusBot items it didn't import, with the reason.
	Skipped []SkippedItem `json:"skipped"`
	// Streams are the SinusBot YouTube URL entries, which acoustic-bot
	// plays as Streams: listed so they can be saved to the Library later.
	Streams []StreamEntry `json:"streams"`
	// RehashFailures are blobs whose content doesn't match their name.
	RehashFailures []RehashFailure `json:"rehashFailures"`
	// Notes are anything else worth knowing, such as a Track put at the
	// top of the Library because its folder wasn't imported.
	Notes []string `json:"notes"`
}

// ImportedItem is an item the import handled.
type ImportedItem struct {
	Kind       string `json:"kind"`
	SinusBotID string `json:"sinusbotId"`
	// ID is its acoustic-bot id, 0 in a dry run or once deleted.
	ID     int64              `json:"id,omitempty"`
	Name   string             `json:"name"`
	Action store.ImportAction `json:"action"`
	Note   string             `json:"note,omitempty"`
}

// SkippedItem is a SinusBot item the import didn't import.
type SkippedItem struct {
	Kind       string `json:"kind"`
	SinusBotID string `json:"sinusbotId"`
	Name       string `json:"name"`
	Reason     string `json:"reason"`
}

// StreamEntry is a SinusBot YouTube URL entry.
type StreamEntry struct {
	SinusBotID string `json:"sinusbotId"`
	Title      string `json:"title"`
	URL        string `json:"url"`
}

// RehashFailure is a blob whose SHA-256 isn't its name.
type RehashFailure struct {
	// Blob is its name, the SHA-256 it should have; Actual the one it has.
	Blob   string `json:"blob"`
	Actual string `json:"actual"`
}

// Actions in the order reports list them.
var reportActions = []string{"added", "updated", "unchanged", "kept", "deleted", "listed", "skipped"}

// Kinds in the order reports list them.
var reportKinds = []string{"folder", "track", "station", "stream", "sound", "playlist", "playlist entry", "url"}

func newImportReport(o ImportOptions, botID string) ImportReport {
	return ImportReport{
		Source: "SinusBot", DataDir: o.DataDir, BotID: botID, At: o.Now.UTC(), DryRun: o.DryRun,
		Owner: o.Owner.Username, Counts: map[string]map[string]int{},
		Items: []ImportedItem{}, Skipped: []SkippedItem{}, Streams: []StreamEntry{}, RehashFailures: []RehashFailure{}, Notes: []string{},
	}
}

func (r *ImportReport) count(kind, action string) {
	if r.Counts[kind] == nil {
		r.Counts[kind] = map[string]int{}
	}
	r.Counts[kind][action]++
}

func (r *ImportReport) skip(kind, id, name, reason string) {
	r.Skipped = append(r.Skipped, SkippedItem{Kind: kind, SinusBotID: id, Name: name, Reason: reason})
	r.count(kind, "skipped")
}

func (r *ImportReport) note(n string) { r.Notes = append(r.Notes, n) }

func (r *ImportReport) addOutcomes(outcomes []store.SinusBotOutcome) {
	for _, o := range outcomes {
		r.Items = append(r.Items, ImportedItem{
			Kind: o.Kind, SinusBotID: o.SinusBotID, ID: o.ID, Name: o.Name, Action: o.Action, Note: o.Note,
		})
		r.count(o.Kind, string(o.Action))
	}
}

// kindNames are the kinds as a report names them.
var kindNames = map[string]string{
	"folder": "Folders", "track": "Tracks", "station": "Stations", "stream": "Streams (YouTube URL entries)",
	"sound": "Sounds", "playlist": "Playlists", "playlist entry": "Playlist entries", "url": "URL entries",
}

// actionNames explain the actions.
var actionNames = map[string]string{
	"added":     "added",
	"updated":   "updated",
	"unchanged": "unchanged",
	"kept":      "kept (edited in acoustic-bot)",
	"deleted":   "not brought back (deleted in acoustic-bot)",
	"listed":    "listed",
	"skipped":   "skipped",
}

// kinds returns the report's kinds in order, unknown ones last.
func (r ImportReport) kinds() []string {
	out := []string{}
	seen := map[string]bool{}
	for _, k := range reportKinds {
		if r.Counts[k] != nil {
			out = append(out, k)
			seen[k] = true
		}
	}
	for _, k := range sortedKeys(r.Counts) {
		if !seen[k] {
			out = append(out, k)
		}
	}
	return out
}

func (r ImportReport) countLine(kind string) string {
	var parts []string
	for _, a := range reportActions {
		if n := r.Counts[kind][a]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, actionNames[a]))
		}
	}
	name := kindNames[kind]
	if name == "" {
		name = kind
	}
	return name + ": " + strings.Join(parts, ", ")
}

func (r ImportReport) title() string {
	t := "SinusBot import"
	if r.DryRun {
		t += " (dry run: nothing was changed)"
	}
	return t
}

// WriteSummary prints the CLI summary: counts, skipped items and failed
// re-hashes.
func (r ImportReport) WriteSummary(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", r.title())
	for _, k := range r.kinds() {
		fmt.Fprintf(&b, "  %s\n", r.countLine(k))
	}
	if len(r.Skipped) > 0 {
		fmt.Fprintf(&b, "\nSkipped (%d):\n", len(r.Skipped))
		for _, s := range r.Skipped {
			fmt.Fprintf(&b, "  - %s %q (%s): %s\n", s.Kind, s.Name, s.SinusBotID, s.Reason)
		}
	}
	if len(r.Streams) > 0 {
		fmt.Fprintf(&b, "\nSinusBot YouTube URL entries, to save to the Library later (%d):\n", len(r.Streams))
		for _, s := range r.Streams {
			fmt.Fprintf(&b, "  - %q: %s\n", s.Title, s.URL)
		}
	}
	if len(r.RehashFailures) > 0 {
		fmt.Fprintf(&b, "\nBlobs that failed their SHA-256 re-hash (%d):\n", len(r.RehashFailures))
		for _, f := range r.RehashFailures {
			fmt.Fprintf(&b, "  - %s is %s\n", f.Blob, f.Actual)
		}
	}
	if len(r.Notes) > 0 {
		fmt.Fprintf(&b, "\nNotes:\n")
		for _, n := range r.Notes {
			fmt.Fprintf(&b, "  - %s\n", n)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// Markdown renders the full report.
func (r ImportReport) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", r.title())
	fmt.Fprintf(&b, "- Run at: %s by %s\n", r.At.Format(time.RFC3339), r.Owner)
	fmt.Fprintf(&b, "- SinusBot data: `%s` (bot %s)\n\n", r.DataDir, r.BotID)
	b.WriteString("## Counts\n\n")
	for _, k := range r.kinds() {
		fmt.Fprintf(&b, "- %s\n", r.countLine(k))
	}
	if len(r.RehashFailures) > 0 {
		b.WriteString("\n## Blobs that failed their SHA-256 re-hash\n\n| Blob | Actual SHA-256 |\n|---|---|\n")
		for _, f := range r.RehashFailures {
			fmt.Fprintf(&b, "| `%s` | `%s` |\n", f.Blob, f.Actual)
		}
	}
	if len(r.Streams) > 0 {
		b.WriteString("\n## SinusBot YouTube URL entries\n\nacoustic-bot plays these as Streams; save them to the Library to keep them.\n\n| Title | Link | SinusBot id |\n|---|---|---|\n")
		for _, s := range r.Streams {
			fmt.Fprintf(&b, "| %s | %s | `%s` |\n", cell(s.Title), cell(s.URL), s.SinusBotID)
		}
	}
	if len(r.Skipped) > 0 {
		b.WriteString("\n## Skipped\n\n| Kind | Name | SinusBot id | Reason |\n|---|---|---|---|\n")
		for _, s := range r.Skipped {
			fmt.Fprintf(&b, "| %s | %s | `%s` | %s |\n", s.Kind, cell(s.Name), s.SinusBotID, cell(s.Reason))
		}
	}
	if len(r.Notes) > 0 {
		b.WriteString("\n## Notes\n\n")
		for _, n := range r.Notes {
			fmt.Fprintf(&b, "- %s\n", n)
		}
	}
	if len(r.Items) > 0 {
		b.WriteString("\n## Items\n\n| Kind | Name | SinusBot id | acoustic-bot id | Action | Note |\n|---|---|---|---|---|---|\n")
		for _, it := range r.Items {
			id := ""
			if it.ID != 0 {
				id = fmt.Sprint(it.ID)
			}
			fmt.Fprintf(&b, "| %s | %s | `%s` | %s | %s | %s |\n", it.Kind, cell(it.Name), it.SinusBotID, id, it.Action, cell(it.Note))
		}
	}
	return b.String()
}

// cell escapes s for a Markdown table cell.
func cell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.ReplaceAll(s, "\n", " ")
}

// ReportsDir is the directory in the Host's data directory that holds
// import reports.
const ReportsDir = "import-reports"

// Save writes the report as Markdown and JSON into dir, named by its
// time, and returns the two paths.
func (r ImportReport) Save(dir string) (md, js string, err error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", "", err
	}
	base := filepath.Join(dir, "sinusbot-"+r.At.UTC().Format("20060102T150405.000000000Z"))
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", "", err
	}
	md, js = base+".md", base+".json"
	if err := os.WriteFile(md, []byte(r.Markdown()), 0o640); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(js, append(data, '\n'), 0o640); err != nil {
		return "", "", err
	}
	return md, js, nil
}
