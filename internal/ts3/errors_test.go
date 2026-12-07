package ts3

import (
	"errors"
	"fmt"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/honeybbq/teamspeak-go"
	"github.com/honeybbq/teamspeak-go/client"
	"github.com/honeybbq/teamspeak-go/errcode"
)

func TestFailuresAreSortedIntoWhatIsWorthRetrying(t *testing.T) {
	serverErr := func(c errcode.Code) error {
		return fmt.Errorf("connect: %w", &teamspeak.ServerError{Code: c, Message: c.Error()})
	}
	removed := func(r teamspeak.Reason) error { return &client.RemovedError{Reason: r} }
	cases := []struct {
		name string
		err  error
		want error // nil: worth retrying
	}{
		{"too many clones (521)", serverErr(errcode.ClientTooManyClonesConnected), nil},
		{"timeout", client.ErrConnectionTimeout, nil},
		{"server stopped", removed(teamspeak.ReasonServerStop), nil},
		{"server shut down", removed(teamspeak.ReasonServerShutdown), nil},
		{"banned when connecting", serverErr(errcode.ConnectFailedBanned), voice.ErrBanned},
		{"flood-banned", serverErr(errcode.BanFlooding), voice.ErrBanned},
		{"banned while connected", removed(teamspeak.ReasonKickServerBan), voice.ErrBanned},
		{"kicked from the server", removed(teamspeak.ReasonKickServer), voice.ErrKicked},
		{"wrong server password", serverErr(errcode.ServerInvalidPassword), voice.ErrRefused},
		{"wrong channel password", serverErr(errcode.ChannelInvalidPassword), voice.ErrRefused},
		{"insufficient permissions", serverErr(errcode.PermissionsClientInsufficient), voice.ErrRefused},
		{"invalid address", fmt.Errorf("resolve: %w", client.ErrInvalidAddress), voice.ErrRefused},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := classify(c.err)
			if !errors.Is(got, c.err) {
				t.Errorf("classify lost the cause: %v", got)
			}
			if c.want == nil {
				if voice.Permanent(got) {
					t.Errorf("classify(%v) = %v, want worth retrying", c.err, got)
				}
				return
			}
			if !errors.Is(got, c.want) {
				t.Errorf("classify(%v) = %v, want %v", c.err, got, c.want)
			}
		})
	}
	if classify(nil) != nil {
		t.Error("classify(nil) != nil")
	}
}
