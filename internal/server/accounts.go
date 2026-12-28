package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/AckermannM/acoustic-bot/internal/store"
	"github.com/AckermannM/acoustic-bot/internal/voice"
)

// accountTimeout bounds how long a request waits for a Voice platform's
// installation to say what a bot account can reach.
const accountTimeout = 20 * time.Second

// accountCheck is a request to look at a bot account before an Instance uses
// it.
type accountCheck struct {
	Platform      voice.PlatformID `json:"platform"`
	ServerAddress string           `json:"serverAddress"`
	Token         string           `json:"token"`
}

// accountInfo is a bot account as the API shows it: never with its token.
type accountInfo struct {
	// ServerAddress is the installation's address as an Instance stores it.
	ServerAddress string `json:"serverAddress"`
	// ID is the account's user ID, and Name what it is called.
	ID   string `json:"id"`
	Name string `json:"name"`
	// Communities are those the account is in, with their voice channels.
	Communities []voice.Community `json:"communities"`
	// InviteLink adds the account to a community; "" unless it is in none.
	InviteLink string `json:"inviteLink"`
}

// checkAccount tells whoever may create Instances whether an address and a
// token are right, and which communities and voice channels an Instance with
// them could use. It keeps nothing.
func (a *api) checkAccount(w http.ResponseWriter, r *http.Request, _ *caller) {
	var req accountCheck
	if !readJSON(w, r, &req, "Send a JSON object with platform, serverAddress and token.") {
		return
	}
	if !a.o.Instances.Supports(req.Platform) || !req.Platform.Properties().BotAccounts {
		writeError(w, http.StatusBadRequest, "This Host has no such Voice platform with bot accounts.")
		return
	}
	account, ok := a.account(w, r, req.Platform, req.ServerAddress, req.Token)
	if !ok {
		return
	}
	info := accountInfo{
		ServerAddress: account.Address,
		ID:            account.Identity.Public,
		Name:          account.Name,
		Communities:   account.Communities,
		InviteLink:    account.InviteLink,
	}
	if info.Communities == nil {
		info.Communities = []voice.Community{}
	}
	writeJSON(w, http.StatusOK, info)
}

// noInstallationMsg asks for the address of an installation.
func noInstallationMsg(platform voice.PlatformID) string {
	p := platform.Properties()
	return "Give the address of the " + p.Name + " installation, such as " + p.ExampleAddress + "."
}

// account looks up the bot account with that token, or answers what is wrong
// with the address or the token.
func (a *api) account(w http.ResponseWriter, r *http.Request, platform voice.PlatformID, address, token string) (voice.Account, bool) {
	name := platform.Properties().Name
	switch {
	case address == "":
		writeError(w, http.StatusBadRequest, noInstallationMsg(platform))
		return voice.Account{}, false
	case token == "":
		writeError(w, http.StatusBadRequest, "Give the bot token.")
		return voice.Account{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), accountTimeout)
	defer cancel()
	account, err := a.o.Instances.CheckAccount(ctx, platform, address, token)
	switch {
	case errors.Is(err, voice.ErrNoInstallation):
		writeError(w, http.StatusBadRequest, "There is no "+name+" installation at this address, or the Host can't reach it.")
	case errors.Is(err, voice.ErrBadToken):
		writeError(w, http.StatusBadRequest, name+" doesn't accept this bot token.")
	case err != nil:
		writeError(w, http.StatusBadGateway, fmt.Sprintf("Couldn't check the bot account: %v", err))
	}
	return account, err == nil
}

// accountIdentity is the identity of a new Instance that uses the bot account
// with that token, and the address to store. It answers with the reason if
// the account can't be used, or not with that community and channel.
func (a *api) accountIdentity(w http.ResponseWriter, r *http.Request, platform voice.PlatformID, e instanceEdit, set store.InstanceSettings) (store.InstanceIdentity, string, bool) {
	refuse := func(status int, msg string) (store.InstanceIdentity, string, bool) {
		writeError(w, status, msg)
		return store.InstanceIdentity{}, "", false
	}
	var token, communityID string
	if e.Token != nil {
		token = *e.Token
	}
	if e.CommunityID != nil {
		communityID = *e.CommunityID
	}
	account, ok := a.account(w, r, platform, set.ServerAddress, token)
	if !ok {
		return store.InstanceIdentity{}, "", false
	}
	i := slices.IndexFunc(account.Communities, func(c voice.Community) bool { return c.ID == communityID })
	if i < 0 {
		return refuse(http.StatusBadRequest, "Pick a community the bot account is in.")
	}
	if !slices.ContainsFunc(account.Communities[i].Channels, func(ch voice.Channel) bool { return ch.ID == set.ChannelID }) {
		return refuse(http.StatusBadRequest, "Pick a voice channel of the community.")
	}
	all, err := a.o.Store.Instances(r.Context())
	if err != nil {
		internalError(w, r, "list Instances", err)
		return store.InstanceIdentity{}, "", false
	}
	for _, in := range all {
		if in.Identity.Platform == platform && in.Settings.ServerAddress == account.Address && in.Identity.Public == account.Identity.Public {
			return refuse(http.StatusConflict, fmt.Sprintf("The Instance %q already uses this bot account. Each Instance needs its own.", in.Settings.Name))
		}
	}
	return store.InstanceIdentity{
		Platform: platform, Community: communityID, Secret: account.Identity.Secret, Public: account.Identity.Public,
	}, account.Address, true
}

// replacementToken checks a new token for an Instance's bot account, such as
// after a reset, and returns it as it is stored. It answers with the reason if
// the installation doesn't accept it or it is another account's.
func (a *api) replacementToken(w http.ResponseWriter, r *http.Request, in store.Instance, token string) (string, bool) {
	account, ok := a.account(w, r, in.Identity.Platform, in.Settings.ServerAddress, token)
	if !ok {
		return "", false
	}
	if account.Identity.Public != in.Identity.Public {
		writeError(w, http.StatusBadRequest, fmt.Sprintf(
			"This token belongs to another bot account, %q. To use that account, create a new Instance.", account.Name))
		return "", false
	}
	return account.Identity.Secret, true
}

// offlineChannels lists the voice channels of an Instance that isn't
// connected, which its bot account can see all the same.
func (a *api) offlineChannels(w http.ResponseWriter, r *http.Request, in store.Instance) {
	account, ok := a.account(w, r, in.Identity.Platform, in.Settings.ServerAddress, in.Identity.Secret)
	if !ok {
		return
	}
	for _, c := range account.Communities {
		if c.ID == in.Identity.Community {
			writeJSON(w, http.StatusOK, c.Channels)
			return
		}
	}
	writeError(w, http.StatusConflict, "The bot account is no longer in the Instance's community.")
}

// refuseIdentityEdit returns why an edit can't change what an Instance's
// identity is tied to, in words for the User, or "".
func refuseIdentityEdit(e instanceEdit, in store.Instance) string {
	platform := in.Identity.Platform
	if msg := refuseAccountFields(platform, e); msg != "" || !platform.Properties().BotAccounts {
		return msg
	}
	switch {
	case e.CommunityID != nil && *e.CommunityID != in.Identity.Community:
		return "An Instance's community can't be changed. Create a new Instance instead."
	// Anyone who may edit the Instance could otherwise have its token sent
	// to a server of their own.
	case e.ServerAddress != nil && platform.NormaliseAddress(*e.ServerAddress) != platform.NormaliseAddress(in.Settings.ServerAddress):
		return "An Instance's " + platform.Properties().Name + " installation can't be changed. Create a new Instance instead."
	}
	return ""
}

// refuseAccountFields refuses a bot account on a platform that has none.
func refuseAccountFields(platform voice.PlatformID, e instanceEdit) string {
	if platform.Properties().BotAccounts || (e.Token == nil && e.CommunityID == nil) {
		return ""
	}
	return platform.Properties().Name + " has no bot tokens or communities."
}
