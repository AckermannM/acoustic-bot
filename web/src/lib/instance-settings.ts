// What an Instance's form asks for and sends, by Voice platform.
import type { Account, AloneMode, Channel, InstanceSettings, Platform } from "./api";

/** What a Voice platform is called, and what an Instance on it can be given. */
export type PlatformTraits = {
  name: string;
  /** What the Voice server calls the Instance's public identity. */
  identity: string;
  /** Whether it uses a bot account in a community, instead of a generated identity. */
  botAccounts: boolean;
  /** Whether its Voice servers and channels can have passwords. */
  passwords: boolean;
  /** Whether it consists of installations that each have accounts of their own. */
  installations: boolean;
  /** Whether its Voice servers have server groups, which Grants can go to. */
  serverGroups: boolean;
  /** What a Voice identity on it is, as a hint where one is typed. */
  uid: string;
  /** Where the Instance shows what plays, besides its channel's chat. */
  nowPlayingIn: string;
  /** Whom Follow me follows, in the words of the platform. */
  follow: string;
  /** Whether it tells bots from people, so that a bot in the channel is no company. */
  tellsBots: boolean;
};

export const platforms: Record<Platform, PlatformTraits> = {
  teamspeak3: {
    name: "TeamSpeak 3",
    identity: "TeamSpeak UID",
    botAccounts: false,
    passwords: true,
    installations: false,
    serverGroups: true,
    uid: "TeamSpeak UID",
    nowPlayingIn: "the Instance's description on the Voice server",
    follow: "A client's TeamSpeak UID: the Instance moves to whichever channel they move to.",
    tellsBots: false,
  },
  fluxer: {
    name: "Fluxer",
    identity: "Bot account ID",
    botAccounts: true,
    passwords: false,
    installations: true,
    serverGroups: false,
    uid: "User ID",
    nowPlayingIn: "the bot account's custom status",
    follow:
      "Someone's Fluxer user ID, a number they get with \"Copy user ID\" in their own account menu: the Instance moves to whichever voice channel they move to, if the bot account can join it.",
    tellsBots: true,
  },
};

/** Everything the form holds, whichever platform it is for. */
export type InstanceFields = {
  name: string;
  nickname: string;
  serverAddress: string;
  /** undefined keeps the stored password. */
  serverPassword: string | undefined;
  channelBy: "path" | "id";
  channel: string;
  channelId: string;
  /** undefined keeps the stored password. */
  channelPassword: string | undefined;
  /** For an existing Instance, "" keeps the stored token. */
  token: string;
  communityId: string;
  commandPrefix: string;
  nowPlayingInChat: boolean;
  nowPlayingInDescription: boolean;
  talkDuckVolume: number;
  aloneMode: AloneMode;
  followUid: string;
  rememberChannel: boolean;
  returnAfterKick: boolean;
};

/**
 * The settings to send for f: only what the platform has, and for an existing
 * Instance (isNew unset) nothing that is fixed once it is created.
 */
export function settingsFor(platform: Platform, f: InstanceFields, isNew: boolean): InstanceSettings {
  const { botAccounts } = platforms[platform];
  const { name, nickname, commandPrefix, serverAddress, nowPlayingInChat, nowPlayingInDescription } = f;
  const { talkDuckVolume, aloneMode, followUid, rememberChannel, returnAfterKick } = f;
  return {
    name,
    nickname,
    commandPrefix,
    nowPlayingInChat,
    nowPlayingInDescription,
    talkDuckVolume,
    aloneMode,
    followUid,
    rememberChannel,
    returnAfterKick,
    ...(isNew ? { platform } : {}),
    ...(botAccounts
      ? {
          channelId: f.channelId,
          ...(isNew ? { serverAddress, communityId: f.communityId } : {}),
          ...(isNew || f.token !== "" ? { token: f.token } : {}),
        }
      : {
          serverAddress,
          serverPassword: f.serverPassword,
          channel: f.channelBy === "path" ? f.channel : "",
          channelId: f.channelBy === "id" ? f.channelId : "",
          channelPassword: f.channelPassword,
        }),
  };
}

/** The ID of the account's community if it is in just one, or "". */
export const onlyCommunity = (a: Account): string => (a.communities.length === 1 ? a.communities[0].id : "");

/** The voice channels of the account's community with that ID. */
export const channelsOf = (a: Account | null, communityId: string): Channel[] =>
  a?.communities.find((c) => c.id === communityId)?.channels ?? [];
