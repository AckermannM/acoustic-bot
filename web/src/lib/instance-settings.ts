// What an Instance's form asks for and sends, by Voice platform.
import type { Account, AloneMode, Channel, InstanceSettings, Platform } from "./api";

/** What a Voice platform is called, and what an Instance on it can be given. */
export type PlatformTraits = {
  name: string;
  /** What the Voice server calls the Instance's public identity. */
  identity: string;
  /** Whether it uses a bot account in a community, instead of a generated identity and passwords. */
  botAccounts: boolean;
  /** Where the Instance shows what plays, besides its channel's chat. */
  nowPlayingIn: string;
  /** Whether it reacts to who is in its channel: Follow me, Alone mode and ducking. */
  presence: boolean;
};

export const platforms: Record<Platform, PlatformTraits> = {
  teamspeak3: { name: "TeamSpeak 3", identity: "TeamSpeak UID", botAccounts: false, nowPlayingIn: "the Instance's description on the Voice server", presence: true },
  fluxer: { name: "Fluxer", identity: "Bot account ID", botAccounts: true, nowPlayingIn: "the bot account's custom status", presence: false },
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
  const { botAccounts, presence } = platforms[platform];
  const { name, nickname, commandPrefix, nowPlayingInChat, nowPlayingInDescription } = f;
  const { rememberChannel, returnAfterKick, serverAddress } = f;
  return {
    name,
    nickname,
    commandPrefix,
    nowPlayingInChat,
    nowPlayingInDescription,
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
    ...(presence ? { talkDuckVolume: f.talkDuckVolume, aloneMode: f.aloneMode, followUid: f.followUid } : {}),
  };
}

/** The ID of the account's community if it is in just one, or "". */
export const onlyCommunity = (a: Account): string => (a.communities.length === 1 ? a.communities[0].id : "");

/** The voice channels of the account's community with that ID. */
export const channelsOf = (a: Account | null, communityId: string): Channel[] =>
  a?.communities.find((c) => c.id === communityId)?.channels ?? [];
