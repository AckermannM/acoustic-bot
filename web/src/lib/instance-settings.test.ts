import { describe, expect, it } from "vitest";
import type { Account } from "./api";
import { channelsOf, onlyCommunity, settingsFor, type InstanceFields } from "./instance-settings";

const fields: InstanceFields = {
  name: "Stage",
  nickname: "Stage Bot",
  serverAddress: "voice.example.org",
  serverPassword: "server-secret",
  channelBy: "path",
  channel: "Music",
  channelId: "20",
  channelPassword: "channel-secret",
  token: "bot-token",
  communityId: "500",
  commandPrefix: "!",
  nowPlayingInChat: true,
  nowPlayingInDescription: true,
  talkDuckVolume: 40,
  aloneMode: "mute",
  followUid: "uid=",
  rememberChannel: true,
  returnAfterKick: false,
};

const friends = { id: "500", name: "Friends", channels: [{ id: "20", name: "Stage", path: "Music/Stage" }] };
const work = { id: "501", name: "Work", channels: [] };
const account = (...communities: Account["communities"]): Account => ({
  serverAddress: "https://fluxer.example.org",
  id: "9001",
  name: "music",
  communities,
  inviteLink: "",
});

describe("settingsFor", () => {
  it("sends TeamSpeak's own fields, and no bot account", () => {
    const s = settingsFor("teamspeak3", fields, true);
    expect(s).toMatchObject({
      platform: "teamspeak3",
      serverAddress: "voice.example.org",
      serverPassword: "server-secret",
      channel: "Music",
      channelId: "",
      channelPassword: "channel-secret",
      followUid: "uid=",
    });
    expect(s).not.toHaveProperty("token");
    expect(s).not.toHaveProperty("communityId");
  });

  it("gives a TeamSpeak channel by path or by ID, not both", () => {
    expect(settingsFor("teamspeak3", { ...fields, channelBy: "id" }, true)).toMatchObject({ channel: "", channelId: "20" });
  });

  it("sends a new Fluxer Instance its bot account, community and channel, and nothing only TeamSpeak has", () => {
    const s = settingsFor("fluxer", fields, true);
    expect(s).toMatchObject({
      platform: "fluxer",
      name: "Stage",
      serverAddress: "voice.example.org",
      token: "bot-token",
      communityId: "500",
      channelId: "20",
      nowPlayingInChat: true,
      nowPlayingInDescription: true,
    });
    for (const f of ["serverPassword", "channelPassword", "channel"]) expect(s).not.toHaveProperty(f);
  });

  it.each(["teamspeak3", "fluxer"] as const)("sends how an Instance on %s behaves in its channel", (platform) => {
    expect(settingsFor(platform, fields, false)).toMatchObject({
      talkDuckVolume: 40,
      aloneMode: "mute",
      followUid: "uid=",
      rememberChannel: true,
      returnAfterKick: false,
    });
  });

  it("sends an existing Fluxer Instance a new token once one is typed", () => {
    expect(settingsFor("fluxer", fields, false)).toMatchObject({ token: "bot-token" });
  });

  it("leaves a Fluxer Instance's account and installation alone when editing", () => {
    const s = settingsFor("fluxer", { ...fields, token: "" }, false);
    expect(s).toMatchObject({ name: "Stage", channelId: "20", rememberChannel: true });
    for (const f of ["platform", "token", "communityId", "serverAddress"]) expect(s).not.toHaveProperty(f);
  });
});

describe("the community", () => {
  it("is picked by itself when there is only one", () => {
    expect(onlyCommunity(account(friends))).toBe("500");
    expect(onlyCommunity(account(friends, work))).toBe("");
    expect(onlyCommunity(account())).toBe("");
  });

  it("has the voice channels to pick from", () => {
    expect(channelsOf(account(friends, work), "500")).toEqual(friends.channels);
    expect(channelsOf(account(friends, work), "")).toEqual([]);
    expect(channelsOf(null, "500")).toEqual([]);
  });
});
