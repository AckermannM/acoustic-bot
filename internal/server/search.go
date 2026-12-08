package server

import "net/http"

// searchLimit bounds the Tracks a search returns.
const searchLimit = 200

// searchResult is what a search of the Library found: the folders whose
// name matches, then the best Tracks, each with the matched characters
// (Unicode code points, counted from the start of each field), and whether
// more Tracks matched than are listed.
type searchResult struct {
	Folders []folderHit `json:"folders"`
	Tracks  []trackHit  `json:"tracks"`
	More    bool        `json:"more"`
}

type folderHit struct {
	folderInfo
	Matches struct {
		Name []int `json:"name"`
	} `json:"matches"`
}

type trackHit struct {
	trackInfo
	Matches struct {
		Title  []int `json:"title"`
		Artist []int `json:"artist"`
		Album  []int `json:"album"`
	} `json:"matches"`
}

// search ranks the whole Library for ?q= fzf-style.
func (a *api) search(w http.ResponseWriter, r *http.Request, _ *caller) {
	hits, err := a.o.Store.SearchLibrary(r.Context(), r.URL.Query().Get("q"), searchLimit)
	if err != nil {
		internalError(w, r, "search the Library", err)
		return
	}
	out := searchResult{Folders: []folderHit{}, Tracks: []trackHit{}, More: hits.More}
	for _, f := range hits.Folders {
		h := folderHit{folderInfo: newFolderInfo(f.Folder)}
		h.Matches.Name = orEmpty(f.NameMatches)
		out.Folders = append(out.Folders, h)
	}
	for _, t := range hits.Tracks {
		h := trackHit{trackInfo: newTrackInfo(t.Track)}
		h.Matches.Title, h.Matches.Artist, h.Matches.Album = orEmpty(t.Matches.Title), orEmpty(t.Matches.Artist), orEmpty(t.Matches.Album)
		out.Tracks = append(out.Tracks, h)
	}
	writeJSON(w, http.StatusOK, out)
}

// orEmpty is pos, or an empty list for JSON instead of null.
func orEmpty(pos []int) []int {
	if pos == nil {
		return []int{}
	}
	return pos
}
