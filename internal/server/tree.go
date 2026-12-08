package server

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/AckermannM/acoustic-bot/internal/store"
)

// folderTracks returns every Track in the folders ids names and their
// subfolders, in tree order, or answers 404 for a folder that doesn't
// exist. Tree order is the Library view's: in each folder its subfolders
// first, each with everything in it, then its own Tracks, A–Z in natural
// order. A folder inside another one listed counts once.
func (a *api) folderTracks(w http.ResponseWriter, r *http.Request, ids []int64) ([]store.Track, bool) {
	folders, err := a.o.Store.Folders(r.Context())
	if err != nil {
		internalError(w, r, "list folders", err)
		return nil, false
	}
	tracks, err := a.o.Store.Tracks(r.Context())
	if err != nil {
		internalError(w, r, "list Tracks", err)
		return nil, false
	}
	children := map[int64][]store.Folder{}
	exists := map[int64]bool{}
	for _, f := range folders {
		children[f.Parent] = append(children[f.Parent], f)
		exists[f.ID] = true
	}
	for _, fs := range children {
		slices.SortStableFunc(fs, func(a, b store.Folder) int { return naturalCompare(a.Name, b.Name) })
	}
	inFolder := map[int64][]store.Track{}
	for _, t := range tracks {
		inFolder[t.Folder] = append(inFolder[t.Folder], t)
	}
	for _, ts := range inFolder {
		slices.SortStableFunc(ts, func(a, b store.Track) int { return naturalCompare(a.Title, b.Title) })
	}

	seen := map[int64]bool{}
	var out []store.Track
	var walk func(id int64)
	walk = func(id int64) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, f := range children[id] {
			walk(f.ID)
		}
		out = append(out, inFolder[id]...)
	}
	for _, id := range ids {
		if !exists[id] {
			writeError(w, http.StatusNotFound, "No such folder.")
			return nil, false
		}
	}
	// A listed folder inside another listed one comes with its parent.
	for _, id := range ids {
		if !insideAny(id, ids, folders) {
			walk(id)
		}
	}
	return out, true
}

// insideAny reports whether folder id is inside another folder of ids.
func insideAny(id int64, ids []int64, folders []store.Folder) bool {
	parent := map[int64]int64{}
	for _, f := range folders {
		parent[f.ID] = f.Parent
	}
	for p, n := parent[id], 0; p != 0 && n <= len(folders); p, n = parent[p], n+1 {
		if slices.Contains(ids, p) {
			return true
		}
	}
	return false
}

// naturalCompare orders names the way people expect: ignoring case, and
// with runs of digits by their value, so "Track 2" comes before
// "Track 10".
func naturalCompare(a, b string) int {
	ar, br := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		if unicode.IsDigit(ar[i]) && unicode.IsDigit(br[j]) {
			si, sj := i, j
			for i < len(ar) && unicode.IsDigit(ar[i]) {
				i++
			}
			for j < len(br) && unicode.IsDigit(br[j]) {
				j++
			}
			na := strings.TrimLeft(string(ar[si:i]), "0")
			nb := strings.TrimLeft(string(br[sj:j]), "0")
			if c := cmp.Compare(len(na), len(nb)); c != 0 {
				return c
			}
			if c := strings.Compare(na, nb); c != 0 {
				return c
			}
			continue
		}
		if c := cmp.Compare(ar[i], br[j]); c != 0 {
			return c
		}
		i, j = i+1, j+1
	}
	if c := cmp.Compare(len(ar)-i, len(br)-j); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}
