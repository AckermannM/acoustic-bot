package fluxer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/AckermannM/acoustic-bot/internal/voice"
	"github.com/invaliduser231/fluxer-go"
)

// invitePermissions are what the invite link asks for: everything an Instance
// does in a community.
const invitePermissions = fluxer.PermViewChannel | fluxer.PermConnect | fluxer.PermSpeak | fluxer.PermUseVAD |
	fluxer.PermSendMessages | fluxer.PermReadMessageHistory | fluxer.PermChangeNickname

// CheckAccount signs in with token and lists the account's communities with
// their voice channels.
func (p Platform) CheckAccount(ctx context.Context, address, token string) (voice.Account, error) {
	in, err := discover(ctx, address)
	if err != nil {
		return voice.Account{}, fmt.Errorf("%w: %w", voice.ErrNoInstallation, err)
	}
	// The gateway wants the bare token.
	token = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "Bot "))
	client := in.NewClient(token)
	user, err := client.CurrentUser(ctx)
	if errors.Is(err, fluxer.ErrTokenRejected) {
		return voice.Account{}, voice.ErrBadToken
	}
	if err != nil {
		return voice.Account{}, fmt.Errorf("look up the bot account: %w", explain(err))
	}
	account := voice.Account{
		Address:     in.Origin,
		Identity:    voice.Identity{Secret: token, Public: user.ID},
		Name:        user.DisplayName(),
		Communities: []voice.Community{},
	}
	communities, err := allCommunities(ctx, client)
	if err != nil {
		return voice.Account{}, fmt.Errorf("list the bot account's communities: %w", explain(err))
	}
	for _, g := range communities {
		channels, err := client.GuildChannels(ctx, g.ID)
		if err != nil {
			return voice.Account{}, fmt.Errorf("list the channels of a community: %w", explain(err))
		}
		a, err := accessIn(ctx, client, g.ID, user.ID)
		if err != nil {
			return voice.Account{}, fmt.Errorf("look up the bot account's permissions in a community: %w", explain(err))
		}
		account.Communities = append(account.Communities, voice.Community{ID: g.ID, Name: g.Name, Channels: voiceChannels(a, channels)})
	}
	if len(communities) == 0 {
		app, err := client.Application(ctx)
		if err != nil {
			return voice.Account{}, fmt.Errorf("look up the bot's application: %w", explain(err))
		}
		account.InviteLink = fluxer.BotInviteURL(in.API, app.ID, invitePermissions, "")
	}
	return account, nil
}

// accessIn asks for what decides what the bot account with that user ID may do
// in a community.
func accessIn(ctx context.Context, client *fluxer.Client, communityID, self string) (*access, error) {
	g, err := client.Guild(ctx, communityID)
	if err != nil {
		return nil, err
	}
	roles, err := client.Roles(ctx, communityID)
	if err != nil {
		return nil, err
	}
	me, err := client.CurrentMember(ctx, communityID)
	if err != nil {
		return nil, err
	}
	a := &access{communityID: communityID, owner: g.OwnerID, roles: map[string]fluxer.Role{}, self: self, mine: append([]string{}, me.Roles...)}
	a.setRoles(roles)
	return a, nil
}

// communityPage is how many communities Fluxer lists at once.
const communityPage = 200

func allCommunities(ctx context.Context, client *fluxer.Client) ([]fluxer.Guild, error) {
	var all []fluxer.Guild
	q := fluxer.GuildQuery{Limit: communityPage}
	for {
		page, err := client.Guilds(ctx, q)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < communityPage {
			return all, nil
		}
		q.After = page[len(page)-1].ID
	}
}
