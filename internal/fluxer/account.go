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
		return voice.Account{}, fmt.Errorf("look up the bot account: %w", err)
	}
	account := voice.Account{
		Address:     in.Origin,
		Identity:    voice.Identity{Secret: token, Public: user.ID},
		Name:        user.DisplayName(),
		Communities: []voice.Community{},
	}
	guilds, err := allGuilds(ctx, client)
	if err != nil {
		return voice.Account{}, fmt.Errorf("list the bot account's communities: %w", err)
	}
	for _, g := range guilds {
		channels, err := client.GuildChannels(ctx, g.ID)
		if err != nil {
			return voice.Account{}, fmt.Errorf("list the channels of a community: %w", err)
		}
		account.Communities = append(account.Communities, voice.Community{ID: g.ID, Name: g.Name, Channels: voiceChannels(channels)})
	}
	if len(guilds) == 0 {
		app, err := client.Application(ctx)
		if err != nil {
			return voice.Account{}, fmt.Errorf("look up the bot's application: %w", err)
		}
		account.InviteLink = fluxer.BotInviteURL(in.API, app.ID, invitePermissions, "")
	}
	return account, nil
}

// guildPage is how many communities Fluxer lists at once.
const guildPage = 200

func allGuilds(ctx context.Context, client *fluxer.Client) ([]fluxer.Guild, error) {
	var all []fluxer.Guild
	q := fluxer.GuildQuery{Limit: guildPage}
	for {
		page, err := client.Guilds(ctx, q)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < guildPage {
			return all, nil
		}
		q.After = page[len(page)-1].ID
	}
}
