package fluxer

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

const (
	// renameTimeout bounds asking Fluxer for a nickname, which includes
	// waiting out its rate limit.
	renameTimeout = 30 * time.Second
	// renameRetry is how long after Fluxer didn't answer it is asked again.
	renameRetry = time.Minute
)

var _ voice.Renamer = (*session)(nil)

// SetNickname sets the bot account's nickname in the Session's community, in
// the background: a Session is worth having under any name.
func (s *session) SetNickname(nickname string) { s.nickname.set(nickname) }

func (s *session) NicknameProblem() string { return s.nickname.why() }

// nickname keeps the bot account's nickname in the community what it was last
// set to. A moderator may change it, and it then stays that way until the next
// connect or another nickname.
type nickname struct {
	client    *fluxer.Client
	community *community
	// changed is called when problem did. It must not block.
	changed func()
	log     *slog.Logger
	// wake has a value while there may be a nickname to ask for.
	wake chan struct{}

	mu sync.Mutex
	// wanted is the nickname to have, and due is set until Fluxer has been
	// asked for it.
	wanted string
	due    bool
	// barred is set while the nickname waits for the permission to change it.
	barred  bool
	problem string
}

func newNickname(client *fluxer.Client, c *community, changed func(), log *slog.Logger) *nickname {
	return &nickname{client: client, community: c, changed: changed, log: log, wake: make(chan struct{}, 1)}
}

// set asks for a nickname; "" leaves the one there is.
func (n *nickname) set(name string) {
	if name == "" {
		return
	}
	n.mu.Lock()
	n.wanted, n.due = name, true
	n.mu.Unlock()
	wake(n.wake)
}

// recheck asks for the nickname again if the bot account has been given the
// permission it lacked. It doesn't block.
func (n *nickname) recheck() {
	_, may := n.community.nickname()
	n.mu.Lock()
	again := n.barred && may
	if again {
		n.barred, n.due = false, true
	}
	n.mu.Unlock()
	if again {
		wake(n.wake)
	}
}

func (n *nickname) why() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.problem
}

// run asks for each nickname, or the latest of several that come quickly,
// until done is closed. The community must be known by then.
func (n *nickname) run(done <-chan struct{}) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-done:
			cancel()
		case <-ctx.Done():
		}
	}()
	var retry <-chan time.Time
	// Later, the community's events may not have caught up with what the bot
	// itself changed.
	if has, _ := n.community.nickname(); has != "" {
		n.mu.Lock()
		n.due = n.due && n.wanted != has
		n.mu.Unlock()
	}
	for {
		select {
		case <-n.wake:
		case <-retry:
			n.mu.Lock()
			n.due = true
			n.mu.Unlock()
		case <-done:
			return
		}
		retry = nil
		if !n.ask(ctx) {
			retry = time.After(renameRetry)
		}
	}
}

// ask asks for the wanted nickname if that is due, and notes what stands in
// its way. It reports false if Fluxer should be asked again later.
func (n *nickname) ask(ctx context.Context) bool {
	n.mu.Lock()
	name, due := n.wanted, n.due
	n.due = false
	n.mu.Unlock()
	if !due {
		return true
	}
	before, _ := n.community.nickname()
	ctx, cancel := context.WithTimeout(ctx, renameTimeout)
	defer cancel()
	m, err := n.client.ModifyCurrentMember(ctx, n.community.id, fluxer.MemberEdit{Nick: &name})
	problem, barred, answered := "", false, true
	refused, isRefusal := errors.AsType[*fluxer.APIError](err)
	switch {
	case isRefusal && refused.Code == "COMMUNICATION_DISABLED":
		problem = "the bot account is timed out in the community"
	case isRefusal && refused.Status >= http.StatusBadRequest && refused.Status < http.StatusInternalServerError:
		problem = "Fluxer refused the nickname, with " + statusOf(refused)
	case err != nil:
		problem, answered = "Fluxer didn't take the nickname; it is tried again in a minute", false
	default:
		// Without the permission, Fluxer ignores the nickname and says
		// nothing. It may also write one a little differently.
		if got := nicknameOf(*m); got != name && got == before {
			_, may := n.community.nickname()
			problem, barred = reasonMayNotRename, !may
			if may {
				problem = "Fluxer didn't take the nickname"
			}
		}
	}
	if err != nil {
		n.log.Warn("couldn't set the nickname on Fluxer", "err", err)
	}
	n.mu.Lock()
	changed := n.problem != problem
	n.problem, n.barred = problem, barred
	n.mu.Unlock()
	if changed {
		n.changed()
	}
	if barred {
		// The permission may have come while Fluxer was asked.
		n.recheck()
	}
	return answered
}
