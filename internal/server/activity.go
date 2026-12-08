package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/activity"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// activityPageMax is the most entries one page of the activity log holds,
// and how many it holds unless asked for fewer.
const activityPageMax = 100

// record adds to the activity log that u did action to subject, on the
// Instance named instance if any. The change has happened by then, so a
// failure to log it is only logged.
func (a *api) record(r *http.Request, u store.User, action activity.Action, subject, instance string) {
	e := activity.Entry{At: time.Now(), UserID: u.ID, Actor: u.Username, Action: action, Subject: subject, Instance: instance}
	if err := a.o.Store.RecordActivity(r.Context(), e); err != nil {
		slog.ErrorContext(r.Context(), "record activity", "action", action, "user_id", u.ID, "err", err)
	}
}

// activityInfo is an activity log entry as the API shows it. UserID is
// null for someone who isn't a User, or no longer is.
type activityInfo struct {
	ID       int64           `json:"id"`
	At       time.Time       `json:"at"`
	UserID   *int64          `json:"userId"`
	Actor    string          `json:"actor"`
	Action   activity.Action `json:"action"`
	Subject  string          `json:"subject"`
	Instance string          `json:"instance"`
}

type activityPage struct {
	// Entries are newest first.
	Entries []activityInfo `json:"entries"`
	// RetentionDays is how long entries are kept.
	RetentionDays int `json:"retentionDays"`
}

// listActivity returns a page of the activity log, newest first: the
// newest, or with ?before=<id> those older than that entry; ?limit= asks
// for fewer than activityPageMax.
func (a *api) listActivity(w http.ResponseWriter, r *http.Request, _ *caller) {
	q := r.URL.Query()
	var before int64
	if s := q.Get("before"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "before is the ID of an entry.")
			return
		}
		before = n
	}
	limit := activityPageMax
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > activityPageMax {
			writeError(w, http.StatusBadRequest, "limit is 1 to "+strconv.Itoa(activityPageMax)+".")
			return
		}
		limit = n
	}
	entries, err := a.o.Store.Activity(r.Context(), before, limit)
	if err != nil {
		internalError(w, r, "list activity", err)
		return
	}
	days, err := a.o.Store.ActivityRetention(r.Context())
	if err != nil {
		internalError(w, r, "look up activity retention", err)
		return
	}
	out := activityPage{Entries: make([]activityInfo, 0, len(entries)), RetentionDays: days}
	for _, e := range entries {
		info := activityInfo{ID: e.ID, At: e.At, Actor: e.Actor, Action: e.Action, Subject: e.Subject, Instance: e.Instance}
		if e.UserID != 0 {
			info.UserID = &e.UserID
		}
		out.Entries = append(out.Entries, info)
	}
	writeJSON(w, http.StatusOK, out)
}

// retentionInfo is how many days the activity log keeps entries.
type retentionInfo struct {
	Days int `json:"days"`
}

// setActivityRetention sets how long the activity log keeps entries, and
// drops those older at once.
func (a *api) setActivityRetention(w http.ResponseWriter, r *http.Request, c *caller) {
	var body retentionInfo
	if !readJSON(w, r, &body, "Send a JSON object with days.") {
		return
	}
	err := a.o.Store.SetActivityRetention(r.Context(), body.Days)
	if errors.Is(err, store.ErrRetentionOutOfRange) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("The activity log keeps entries %d to %d days.",
			activity.MinRetentionDays, activity.MaxRetentionDays))
		return
	}
	if err != nil {
		internalError(w, r, "set activity retention", err)
		return
	}
	slog.InfoContext(r.Context(), "activity retention set", "days", body.Days, "by", c.user.ID)
	if err := a.o.Store.PruneActivity(r.Context(), time.Now()); err != nil {
		internalError(w, r, "prune activity", err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}
