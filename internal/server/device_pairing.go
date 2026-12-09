package server

import (
	"crypto/rand"
	"encoding/base64"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/access"
	"github.com/AckermannM/acoustic-bot/internal/feature"
	"github.com/AckermannM/acoustic-bot/internal/store"
)

// Device-code pairing, modelled on RFC 8628: an app asks for a code, the
// User approves it in the web UI, and the app, polling, receives its
// token. Pairings live in memory: they last minutes, and a restart only
// makes the app ask again.
const (
	// pairingLifetime is how long a device code waits for the User.
	pairingLifetime = 10 * time.Minute
	// pollInterval is how long an app waits between two polls at least.
	pollInterval = 5 * time.Second
	// slowDownStep is how much longer an app must wait each time it
	// polls too fast.
	slowDownStep = 5 * time.Second
	// userCodeAlphabet has no vowels, so a code spells no word, and no
	// letters easily mistaken for digits or each other.
	userCodeAlphabet = "BCDFGHJKLMNPQRSTVWXZ"
	userCodeLen      = 8
)

var (
	// The device-code routes an app calls are public: it has no token
	// yet. The web UI's routes need a session that may authorise apps.
	deviceCodeNeed   = public.when(feature.CompanionApps)
	approvePairsNeed = requires(access.AuthoriseCompanion).when(feature.CompanionApps)
)

// pairingState is where a pairing is in its life.
type pairingState int

const (
	pairingPending pairingState = iota
	// pairingApproving is approved by a User, its grant being created.
	pairingApproving
	pairingApproved
	pairingDenied
)

// pairing is one app's request to pair.
type pairing struct {
	device, user string
	name         string
	scopes       []access.Scope
	expires      time.Time
	interval     time.Duration
	lastPoll     time.Time
	state        pairingState
	// token is the approved grant's, until the app collects it.
	token string
}

// pairings holds the pending device codes, by device code and by user
// code (without its dash).
type pairings struct {
	mu       sync.Mutex
	byDevice map[string]*pairing
	byUser   map[string]*pairing
}

func newPairings() *pairings {
	return &pairings{byDevice: map[string]*pairing{}, byUser: map[string]*pairing{}}
}

// add starts a pairing for the app name asking for scopes, at now.
func (ps *pairings) add(name string, scopes []access.Scope, now time.Time) pairing {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.forgetExpired(now)
	user := newUserCode()
	for ps.byUser[user] != nil {
		user = newUserCode()
	}
	p := &pairing{
		device: newDeviceCode(), user: user, name: name, scopes: scopes,
		expires: now.Add(pairingLifetime), interval: pollInterval, lastPoll: now,
	}
	ps.byDevice[p.device] = p
	ps.byUser[p.user] = p
	return *p
}

func (ps *pairings) forgetExpired(now time.Time) {
	for _, p := range ps.byDevice {
		if !now.Before(p.expires) {
			ps.remove(p)
		}
	}
}

func (ps *pairings) remove(p *pairing) {
	delete(ps.byDevice, p.device)
	delete(ps.byUser, p.user)
}

// drop forgets every pairing: Companion Apps were switched off.
func (ps *pairings) drop() {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	clear(ps.byDevice)
	clear(ps.byUser)
}

// pollAnswer is what an app learns when it polls.
type pollAnswer struct {
	// Status is pending, slow_down, denied, expired or approved.
	Status string `json:"status"`
	// Interval is how many seconds the app waits before it polls again;
	// longer after a slow_down.
	Interval int `json:"interval,omitempty"`
	// Token is the app's token, once approved, handed out once.
	Token string `json:"token,omitempty"`
}

// poll answers the app holding device at now. A device code that is
// unknown, spent or past its time is expired.
func (ps *pairings) poll(device string, now time.Time) pollAnswer {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	p := ps.byDevice[device]
	if p == nil || !now.Before(p.expires) {
		if p != nil {
			ps.remove(p)
		}
		return pollAnswer{Status: "expired"}
	}
	tooSoon := now.Sub(p.lastPoll) < p.interval
	p.lastPoll = now
	if tooSoon {
		p.interval += slowDownStep
		return pollAnswer{Status: "slow_down", Interval: wholeSeconds(p.interval)}
	}
	switch p.state {
	case pairingApproved:
		ps.remove(p)
		return pollAnswer{Status: "approved", Token: p.token}
	case pairingDenied:
		ps.remove(p)
		return pollAnswer{Status: "denied"}
	default:
		return pollAnswer{Status: "pending", Interval: wholeSeconds(p.interval)}
	}
}

// pending returns the pairing whose user code is user, if it waits for a
// User's answer at now.
func (ps *pairings) pending(user string, now time.Time) (pairing, bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	p := ps.waiting(user, now)
	if p == nil {
		return pairing{}, false
	}
	return *p, true
}

func (ps *pairings) waiting(user string, now time.Time) *pairing {
	p := ps.byUser[normaliseUserCode(user)]
	if p == nil || p.state != pairingPending || !now.Before(p.expires) {
		return nil
	}
	return p
}

// claim marks the pending pairing user as being approved, so no one else
// answers it meanwhile.
func (ps *pairings) claim(user string, now time.Time) (pairing, bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	p := ps.waiting(user, now)
	if p == nil {
		return pairing{}, false
	}
	p.state = pairingApproving
	return *p, true
}

// settle ends the approval of the claimed pairing device: approved with
// token, or pending again for "".
func (ps *pairings) settle(device, token string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	p := ps.byDevice[device]
	if p == nil {
		return
	}
	if token == "" {
		p.state = pairingPending
		return
	}
	p.state, p.token = pairingApproved, token
}

// deny denies the pending pairing user.
func (ps *pairings) deny(user string, now time.Time) bool {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	p := ps.waiting(user, now)
	if p != nil {
		p.state = pairingDenied
	}
	return p != nil
}

func newDeviceCode() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw) // never fails (crypto/rand)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func newUserCode() string {
	raw := make([]byte, userCodeLen)
	_, _ = rand.Read(raw) // never fails (crypto/rand)
	var b strings.Builder
	for _, c := range raw {
		// 256 is no multiple of 20; the bias is too small to matter
		// for a code that lives ten minutes behind a rate limit.
		b.WriteByte(userCodeAlphabet[int(c)%len(userCodeAlphabet)])
	}
	return b.String()
}

// normaliseUserCode turns a user code as typed, in any case, with or
// without its dash and spaces, into the form pairings are kept by.
func normaliseUserCode(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(s))
}

// formatUserCode shows a user code as XXXX-XXXX.
func formatUserCode(s string) string {
	return s[:userCodeLen/2] + "-" + s[userCodeLen/2:]
}

func wholeSeconds(d time.Duration) int { return int(d / time.Second) }

// deviceCodeRequest is an app asking to pair.
type deviceCodeRequest struct {
	Name   string         `json:"name"`
	Scopes []access.Scope `json:"scopes"`
}

// deviceCode is the answer to an app asking to pair.
type deviceCode struct {
	// DeviceCode is the app's secret, which it polls with.
	DeviceCode string `json:"deviceCode"`
	// UserCode is what the User approves, shown XXXX-XXXX.
	UserCode string `json:"userCode"`
	// VerificationURL is the web UI's pair page with the code filled in.
	VerificationURL string `json:"verificationUrl"`
	ExpiresIn       int    `json:"expiresIn"`
	Interval        int    `json:"interval"`
}

// requestDeviceCode starts a pairing for an app.
func (a *api) requestDeviceCode(w http.ResponseWriter, r *http.Request, _ *caller) {
	var req deviceCodeRequest
	if !readJSON(w, r, &req, "Send a JSON object with name and scopes.") {
		return
	}
	name, ok := appName(w, req.Name)
	if !ok {
		return
	}
	if !validScopes(w, req.Scopes) {
		return
	}
	now := a.o.Now()
	if !a.deviceCodesPerClient.allow(clientIP(r), now) {
		writeError(w, http.StatusTooManyRequests, "Too many pairing requests from here. Try again in an hour.")
		return
	}
	p := a.pairings.add(name, access.OrderedScopes(req.Scopes), now)
	user := formatUserCode(p.user)
	writeJSON(w, http.StatusOK, deviceCode{
		DeviceCode:      p.device,
		UserCode:        user,
		VerificationURL: a.webURL(r) + "/pair?code=" + user,
		ExpiresIn:       wholeSeconds(pairingLifetime),
		Interval:        wholeSeconds(p.interval),
	})
}

// validScopes reports whether scopes are some and all exist, and
// otherwise answers 400.
func validScopes(w http.ResponseWriter, scopes []access.Scope) bool {
	if !someScopes(w, scopes) {
		return false
	}
	for _, s := range scopes {
		if !access.ValidScope(s) {
			writeError(w, http.StatusBadRequest, "There is no scope "+strconv.Quote(string(s))+".")
			return false
		}
	}
	return true
}

// someScopes reports whether scopes are some, and otherwise answers 400:
// for an app asking for Scopes and a User approving some of them alike.
func someScopes(w http.ResponseWriter, scopes []access.Scope) bool {
	if len(scopes) == 0 {
		writeError(w, http.StatusBadRequest, "Pick at least one scope.")
		return false
	}
	return true
}

// webURL is where the web UI is: the public URL, or else where r came to.
func (a *api) webURL(r *http.Request) string {
	if a.o.PublicURL != "" {
		return a.o.PublicURL
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// pollDeviceCode answers an app polling with its device code.
func (a *api) pollDeviceCode(w http.ResponseWriter, r *http.Request, _ *caller) {
	var req struct {
		DeviceCode string `json:"deviceCode"`
	}
	if !readJSON(w, r, &req, "Send a JSON object with deviceCode.") {
		return
	}
	writeJSON(w, http.StatusOK, a.pairings.poll(req.DeviceCode, a.o.Now()))
}

// pairingInfo is a pending pairing as the pair page shows it.
type pairingInfo struct {
	UserCode  string         `json:"userCode"`
	Name      string         `json:"name"`
	Scopes    []access.Scope `json:"scopes"`
	ExpiresAt time.Time      `json:"expiresAt"`
}

// pendingPairing returns the pairing the path's user code names, or
// answers 404, or 429 for a User who got too many codes wrong.
func (a *api) pendingPairing(w http.ResponseWriter, r *http.Request, c *caller, find func(string, time.Time) (pairing, bool)) (pairing, bool) {
	now := a.o.Now()
	who := strconv.FormatInt(c.user.ID, 10)
	if a.wrongUserCodes.exhausted(who, now) {
		writeError(w, http.StatusTooManyRequests, "Too many wrong codes. Try again in a few minutes.")
		return pairing{}, false
	}
	p, ok := find(r.PathValue("userCode"), now)
	if !ok {
		a.wrongUserCodes.allow(who, now)
		writeError(w, http.StatusNotFound, "No app waits with this code. It may have expired; ask the app for a new one.")
	}
	return p, ok
}

// showPairing shows the app and Scopes a user code asks for.
func (a *api) showPairing(w http.ResponseWriter, r *http.Request, c *caller) {
	p, ok := a.pendingPairing(w, r, c, a.pairings.pending)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, pairingInfo{UserCode: formatUserCode(p.user), Name: p.name, Scopes: p.scopes, ExpiresAt: p.expires})
}

// approval is a User's approval of a pairing: the Scopes kept, some of
// those asked for, and the Instances (none for all).
type approval struct {
	Scopes    []access.Scope `json:"scopes"`
	Instances []int64        `json:"instances"`
}

// approvePairing authorises the app waiting with the path's user code for
// the caller, and hands its token to the app's next poll.
func (a *api) approvePairing(w http.ResponseWriter, r *http.Request, c *caller) {
	var req approval
	if !readJSON(w, r, &req, "Send a JSON object with scopes and optionally instances.") {
		return
	}
	if !someScopes(w, req.Scopes) {
		return
	}
	p, ok := a.pendingPairing(w, r, c, a.pairings.claim)
	if !ok {
		return
	}
	token := ""
	defer func() { a.pairings.settle(p.device, token) }()
	for _, s := range req.Scopes {
		if !slices.Contains(p.scopes, s) {
			writeError(w, http.StatusBadRequest, "The app didn't ask for the scope "+strconv.Quote(string(s))+".")
			return
		}
	}
	g, token, ok := a.createApp(w, r, c, store.AppGrant{
		User: c.user.ID, Name: p.name, Kind: store.AppPaired,
		Scopes: access.OrderedScopes(req.Scopes), Instances: store.InstancesOrAll(req.Instances),
	})
	if ok {
		writeJSON(w, http.StatusCreated, newAppInfo(g))
	}
}

// denyPairing denies the app waiting with the path's user code.
func (a *api) denyPairing(w http.ResponseWriter, r *http.Request, c *caller) {
	deny := func(user string, now time.Time) (pairing, bool) { return pairing{}, a.pairings.deny(user, now) }
	if _, ok := a.pendingPairing(w, r, c, deny); !ok {
		return
	}
	slog.InfoContext(r.Context(), "Companion App pairing denied", "by", c.user.ID)
	w.WriteHeader(http.StatusNoContent)
}
