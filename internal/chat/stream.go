package chat

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/fuzzy"
	"github.com/AckermannM/acoustic-bot/internal/instance"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// stationListMax is how many Stations !stream lists.
const stationListMax = 10

// stream plays the named Station now, or lists the Stations when none is
// named. A Station is named by "#12" or "12", or by the best fuzzy match
// of its name, if that is a close one (see fuzzy.Close).
func (r *Router) stream(c Call) string {
	all, err := r.o.Store.Stations(c.Ctx)
	if err != nil {
		r.log.Error("chat: list Stations", "err", err)
		return internalErrorReply
	}
	if c.Args == "" {
		return listStations(c, all)
	}
	var found *store.Station
	if id, perr := strconv.ParseInt(strings.TrimPrefix(c.Args, "#"), 10, 64); perr == nil {
		for i := range all {
			if all[i].ID == id {
				found = &all[i]
			}
		}
	} else {
		q, best := fuzzy.NewQuery(c.Args), -1
		for i := range all {
			m, ok := q.Match(fuzzy.NewText(all[i].Name))
			if ok && m.Score > best && fuzzy.Close(c.Args, m.Score) {
				found, best = &all[i], m.Score
			}
		}
	}
	if found == nil {
		return fmt.Sprintf("No Station matches %q. Send %sstream for the list.", c.Args, c.Prefix())
	}
	if err := r.o.Player.Play(c.Instance.ID, instance.NewStation(*found)); err != nil {
		return r.playerError("play Station", err)
	}
	return "Playing the Station " + found.Name + "."
}

// listStations lists the first Stations of all, with the IDs to play them
// by.
func listStations(c Call, all []store.Station) string {
	if len(all) == 0 {
		return "There are no Stations yet."
	}
	var b strings.Builder
	b.WriteString("Stations:")
	for _, s := range all[:min(len(all), stationListMax)] {
		fmt.Fprintf(&b, "\n#%d %s", s.ID, s.Name)
	}
	if len(all) > stationListMax {
		fmt.Fprintf(&b, "\n… and %d more.", len(all)-stationListMax)
	}
	fmt.Fprintf(&b, "\nPlay one with %sstream #ID.", c.Prefix())
	return b.String()
}
