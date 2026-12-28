# Setting up a Fluxer Instance

An **Instance** can connect to a community on [Fluxer](https://fluxer.com), a chat and voice platform you can host yourself, instead of a TeamSpeak 3 server. It plays the same Library, and one Host runs both kinds side by side. This page takes you from nothing to music in a Fluxer voice channel. What the Host must be able to reach is in [deployment.md](deployment.md#fluxer-instances).

On Fluxer a bot has an account of its own, a **bot account**, and signs in with a secret, its **bot token**. You create the account in Fluxer, invite it to your community and give acoustic-bot the token. **Each Instance needs its own bot account.**

You need:

- a Fluxer account that may invite bots to the community (*Manage community* there), and that has the permissions the bot is to get;
- an acoustic-bot User who may *create and delete Instances*.

The names of Fluxer's menus and buttons are those of its December 2026 version. Another version may differ a little.

## 1. Create the bot account

1. In Fluxer, open **User settings → Applications** (under *Developer*) and click **Create application**.
2. Name it. The bot account gets this name if it is free. Listeners see the Instance's nickname instead, which you set in acoustic-bot.
3. Open **Secrets & tokens** and copy the **Bot token**. Fluxer shows it only now. If you missed it, **Regenerate** makes a new one.

Leave **Require OAuth2 code grant** off, or the invite link below doesn't work. If you switch **Public bot** off, only you can invite the bot.

**Whoever has the token controls the bot account.** Don't post it in a chat or an issue. acoustic-bot never shows it again, but keeps it on the data volume, so [encrypt the disk and backups](deployment.md#state-and-backups).

## 2. Enter it in acoustic-bot and invite the bot

1. In acoustic-bot, start a **New Instance** and pick **Fluxer** as the Voice platform. This can't be changed later.
2. Give the Instance a name and a nickname.
3. Enter the **Fluxer address**, the one you open Fluxer at, such as `fluxer.example.org`, and the **Bot token**. acoustic-bot checks both. **Always use the same address for an installation**, [here and when linking accounts](#one-address-per-installation).
4. The bot account is in no community yet, so the form shows a link, **Invite it to one**. Open it, sign in to Fluxer if asked, pick the community and approve. This also works on an installation that has only one community.
5. Back in the form, press **Check** again. Pick the community (it is picked for you if there is only one) and the voice channel, and create the Instance.
6. Press **Connect** on the Instance page. The bot appears in the voice channel.

The community and the Fluxer address can't be changed later either; the voice channel, the nickname and everything else can.

## 3. Permissions

The invite link asks for everything an Instance does, and Fluxer puts it in a role named after the application:

| Permission on Fluxer | What it is for |
|---|---|
| *View channel*, *Connect to voice* | Joining a voice channel. Without them the channel is marked unavailable. |
| *Speak* | Being heard. Without it the bot joins, but stays silent, and the Instance page says so. |
| *Use voice activity* | Speaking without push-to-talk. Fluxer leaves this one to the apps, so nothing breaks without it. |
| *Send messages*, *Read message history* | Answering chat commands and announcing what plays. |
| *Change own nickname* | Carrying the Instance's nickname. Without it the bot keeps its account's name, and the Instance page says so. |

It needs no administrator rights. A channel or category with permissions of its own can still shut the bot out: give the bot's role these permissions there too.

Two kinds of channel don't work: bots can't take part in peer-to-peer calls, so a channel set to **P2P calls only** is marked unavailable, and stage channels aren't offered.

## 4. Set the channel's bitrate

The Instance plays at the bitrate the voice channel is set to, up to 128 kbit/s. **Fluxer's default is 64 kbit/s, so raise it for a music channel:** in the channel's settings, under **Overview**, set **Voice quality** to 128 kbps.

If the slider ends at 96, the community lacks the feature that allows more. Whoever runs the installation can switch on `AUDIO_BITRATE_128_KBPS` in Fluxer's admin panel, under the community's **Features**. It only raises the limit: the channel itself still has to be set.

## 5. Link your account

The bot treats everyone in the community as a **Guest** until they link their Fluxer account to their User, and the Guest Role has no Permissions unless you give it some. Linked, they have their own Permissions in chat, their Sounds play, and "Where I am" on the Stream Deck finds them. Everyone does it once per Fluxer installation, whatever number of communities and Instances it has:

1. In acoustic-bot's web UI, open **Voice identities** from the account menu and click **Link a Voice identity**.
2. Send the `!link` line it shows to the bot as a **direct message** on Fluxer. The Instance must be connected, and you must be in its community. If the Instance has another command prefix, use that instead of `!`.
3. The bot answers, and the web UI lists the account.

A linked TeamSpeak identity stays linked; you can use both.

**Linking by hand:** a User manager can also enter someone's Fluxer address and user ID on the **Users** page. acoustic-bot can't check whose ID that is. **With a wrong one, a stranger gets that User's Permissions** in chat, and can reset their password with `!reset`. So let people link themselves with a code where you can. If you do it by hand, have them send you the ID (**Copy user ID** in their own Fluxer account menu), and unlink a wrong one at once.

## One address per installation

An installation may be reachable at several addresses, such as a public one and one in your home network. acoustic-bot tells installations apart by their address, so **use the same one for every Instance and every link by hand**, best the public one. `https://` and capital letters make no difference. With a second address, acoustic-bot takes it for another installation:

- Accounts linked at one address are strangers at the other: their Users are Guests there, their Sounds don't play, and "Where I am" doesn't find them, until they link again.
- acoustic-bot no longer notices when two Instances use the same bot account. They then get in each other's way, so give each its own.

An Instance's address can't be changed. To correct one, create the Instance again and delete the old one.

## Using it

- **Chat commands** work as a direct message to the bot and in the text chat of the voice channel it is in. It ignores other text channels, and direct messages from people outside its community. `!help` lists what you may use. `!reset`, for a new password, works only as a direct message.
- **Moving it:** use **Move** in the web UI, `!join` in chat, or drag it to another voice channel in Fluxer.
- **Sending it away:** after **Disconnect device** in Fluxer it stays away until someone connects it again, unless the Instance is set to *Return after a server kick*.
- **Now playing** can be announced in the voice channel's chat and shown in the bot account's custom status. Both are off until you switch them on in the Instance's settings.
- **Follow me** takes a Fluxer user ID, from **Copy user ID** in your own account menu. The bot can follow you only into channels it may join.
- **Other bots don't count:** with only bots in its channel, the Instance is alone, and what another bot plays doesn't turn its music down.

## Replacing the token

If the token got out, or you lost it, open the application in Fluxer and click **Regenerate** next to the bot token. The old one stops working at once, and the Instance disconnects. Enter the new one under **Edit** on the Instance page and connect the Instance again; its settings stay. It must be a token of the same bot account.

## Not supported

- **Grants to Fluxer roles.** A Role can go to a TeamSpeak server group, but not to a role on Fluxer yet. On Fluxer you give Permissions to linked Users or to the Guests. A Grant to the Guests on one Instance makes them differ between TeamSpeak and Fluxer.
- Slash commands, and commands in ordinary text channels.
- One bot account for several Instances, or one Instance in several communities.
- **Fluxer's own new media server.** Self-hosted Fluxer uses LiveKit to carry the sound, and so does acoustic-bot. Fluxer is working on a media server of its own, which refuses all bots as of December 2026. If your installation moves to it, Instances can't join there any more, and say why ([ADR 0006](adr/0006-fluxer-through-fluxer-go-and-livekit.md)).
