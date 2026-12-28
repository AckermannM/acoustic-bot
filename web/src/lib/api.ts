// The web UI's only way to the Host: everything goes through /api/v1.
import type { Buffering } from "./buffering";
import type { FeatureKey, Features } from "./features";
import type { Card } from "./problems";
import { retryAfterSeconds } from "./retry-after";

export type About = {
  name: string;
  version: string;
  licence: string;
  sourceUrl: string;
  /** Whether the Host can send email; its email features are hidden otherwise. */
  emailEnabled: boolean;
  /** Whether to offer a password reset by email: its Feature switch is on and the Host can send email. */
  passwordResetByEmail: boolean;
  /** Every Feature switch, by key; the web UI hides what is off and says why. */
  features: Features;
};

export type Session = {
  user: { id: number; username: string; owner: boolean };
  permissions: string[];
  /** The confirmed email address, used for password resets and invites. */
  email: string | null;
  /** An address waiting for its confirmation link to be opened. */
  pendingEmail: string | null;
};

/**
 * An error answer from the API, with its HTTP status, the code a refusal
 * carries, such as "sound-cooldown", and the seconds its Retry-After
 * header asks to wait.
 */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly code: string | null = null,
    readonly retryAfter: number | null = null,
  ) {
    super(message);
  }
}

// Told when the Host refuses a request for lack of a Permission, which
// means the User's Permissions changed since the session was loaded.
const forbiddenListeners = new Set<() => void>();

/** Calls f whenever the Host answers 403; returns a function that stops it. */
export function onForbidden(f: () => void) {
  forbiddenListeners.add(f);
  return () => forbiddenListeners.delete(f);
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  // A FormData body goes as multipart/form-data; fetch sets its boundary.
  const form = body instanceof FormData;
  const res = await fetch(`/api/v1${path}`, {
    method,
    headers: {
      Accept: "application/json",
      ...(body === undefined || form ? {} : { "Content-Type": "application/json" }),
    },
    body: body === undefined ? undefined : form ? body : JSON.stringify(body),
  });
  if (!res.ok) {
    let message = `${method} /api/v1${path}: ${res.status} ${res.statusText}`;
    let code: string | null = null;
    try {
      const err = (await res.json()) as { error?: string; code?: string };
      if (err.error) message = err.error;
      if (err.code) code = err.code;
    } catch {
      // not JSON: keep the status line
    }
    if (res.status === 403) forbiddenListeners.forEach((f) => f());
    throw new ApiError(res.status, message, code, retryAfterSeconds(res.headers.get("Retry-After")));
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export const getAbout = () => call<About>("GET", "/about");

/** Whether the Host is fresh and waits for its first User, who becomes an Owner. */
export const getSetupRequired = () =>
  call<{ required: boolean }>("GET", "/setup").then((s) => s.required);

/** Creates the first User as an Owner and signs them in. */
export const setUp = (username: string, password: string) =>
  call<Session>("POST", "/setup", { username, password });

/** The signed-in User, or null when nobody is signed in. */
export async function getSession(): Promise<Session | null> {
  try {
    return await call<Session>("GET", "/session");
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) return null;
    throw e;
  }
}

export const signIn = (username: string, password: string) =>
  call<Session>("POST", "/session", { username, password });

export const signOut = () => call<void>("DELETE", "/session");

/** A channel on a Voice server. */
export type Channel = {
  id: string;
  parentId?: string;
  name: string;
  path: string;
  /** Why the Instance can't join it, if so. */
  unavailable?: string;
  /** Why nobody would hear the Instance there, if so. */
  silenced?: string;
};

/** The Voice platform an Instance is on, fixed when it is created. */
export type Platform = "teamspeak3" | "fluxer";

export type InstanceState = "disconnected" | "connecting" | "connected" | "reconnecting";

/** An Instance. Passwords and the identity's secret, such as a bot token, never leave the Host. */
export type Instance = {
  id: number;
  platform: Platform;
  /** The ID of the community it belongs to, or "" on TeamSpeak. */
  communityId: string;
  name: string;
  nickname: string;
  serverAddress: string;
  hasServerPassword: boolean;
  /** The channel's path, or "" when it is given by ID or not at all. */
  channel: string;
  /** The channel's ID, or "" when it is given by path or not at all. */
  channelId: string;
  hasChannelPassword: boolean;
  /** The public TeamSpeak UID, or the user ID of its bot account. */
  identity: string;
  /** Whether a User wants it connected. */
  connected: boolean;
  /** Playback volume in percent. */
  volume: number;
  /** What every chat command starts with, such as "!". */
  commandPrefix: string;
  /** Whether a Track that starts is announced in the channel's chat. */
  nowPlayingInChat: boolean;
  /** Whether the Track playing is shown in the Instance's description on TeamSpeak, or its custom status on Fluxer. */
  nowPlayingInDescription: boolean;
  /** What it repeats: nothing, the Track that plays (ahead of the Queue), or its Playlist when it ends. */
  repeat: RepeatMode;
  /** Whether it plays Playlists in a random order. */
  shuffle: boolean;
  /** What plays when it has nothing to play; null for nothing. */
  idleSource: Source | null;
  /** What plays when it connects; null for nothing (then the idle source plays). */
  startupSource: Source | null;
  /** The volume music plays at while others talk in its channel, in percent of its volume. */
  talkDuckVolume: number;
  /** The volume music plays at while a Sound plays, in percent of its volume. */
  soundDuckVolume: number;
  /** What it does while alone in its channel. */
  aloneMode: AloneMode;
  /** The TeamSpeak UID, or the Fluxer user ID, of whose channel it follows; "" for nobody. */
  followUid: string;
  /** Whether a channel it is moved to becomes its channel. */
  rememberChannel: boolean;
  /** Whether it reconnects after a server kick. */
  returnAfterKick: boolean;
  status: {
    state: InstanceState;
    channel: Channel | null;
    error?: string;
    /** Why it goes by another name than its nickname while connected, if so. */
    nicknameProblem?: string;
    /** The Track it plays, paused while it reconnects. */
    playing: PlayingTrack | null;
    /** Why playing has no audio yet, or null once it has. */
    buffering: Buffering | null;
    /** What plays next, in order. */
    queue: QueueItem[];
    /**
     * How far into the Track it was at positionAt, in ms. While connected
     * and not paused, it moves on in real time from there; each event
     * reports it afresh.
     */
    position: number;
    positionAt: string;
    /** Whether playback holds still by request. */
    paused: boolean;
    /** How long the Track is, in ms; 0 when unknown or live. */
    duration: number;
    /** The Playlist it plays whenever the Queue is empty, or null. */
    playlist: PlaylistStatus | null;
    repeat: RepeatMode;
    shuffle: boolean;
    /** The Sound it plays over the music, or null. */
    sound: PlayingSound | null;
  };
  /** What the signed-in User may do on this Instance. */
  permissions: string[];
  /**
   * Whether one of the User's linked Voice identities is in the
   * Instance's channel: a Sound plays only there.
   */
  youAreHere: boolean;
};

export type RepeatMode = "off" | "one" | "playlist";

/** An Instance's idle or startup source: a Track or a Playlist. */
export type Source = { trackId: number } | { playlistId: number };

/** The Playlist an Instance plays. */
export type PlaylistStatus = {
  id: number;
  name: string;
  /** Where in the Playlist the Track that played last from it is, from 1; 0 before the first. */
  position: number;
  length: number;
};

/**
 * A Track, a Station (live, by its Station ID) or a Stream (from a link, not in the
 * Library: its id is 0), as an Instance plays it. A pending item, one of a playlist save's
 * items not saved yet, has pending: the save's Link job ID, and id 0.
 */
export type PlayingTrack = {
  id: number;
  title: string;
  artist: string;
  station: boolean;
  stream: boolean;
  pending?: number;
};

/** One item in an Instance's Queue. */
export type QueueItem = {
  /** Names the item while it is queued. */
  id: number;
  track: PlayingTrack;
  /** The User who added it, or 0 for someone in voice chat who isn't one. */
  addedBy: number;
  /** Who added it, for people to read. */
  by: string;
};

/** Settings to create or edit an Instance with. A field left out keeps its value; "" clears a password. */
export type InstanceSettings = Partial<{
  /** With communityId, only for a new Instance. */
  platform: Platform;
  /** An existing Instance takes only a new token of the same bot account. */
  token: string;
  communityId: string;
  name: string;
  nickname: string;
  serverAddress: string;
  serverPassword: string;
  channel: string;
  channelId: string;
  channelPassword: string;
  commandPrefix: string;
  nowPlayingInChat: boolean;
  nowPlayingInDescription: boolean;
  idleSource: Source | null;
  startupSource: Source | null;
  talkDuckVolume: number;
  soundDuckVolume: number;
  aloneMode: AloneMode;
  followUid: string;
  rememberChannel: boolean;
  returnAfterKick: boolean;
}>;

/** What an Instance does while alone in its channel: nothing, play on silently, or hold the Track until someone joins. */
export type AloneMode = "off" | "mute" | "stop";

export const listInstances = () => call<Instance[]>("GET", "/instances");

export const createInstance = (s: InstanceSettings) => call<Instance>("POST", "/instances", s);

/** A bot account on a Voice platform, and where an Instance could use it. */
export type Account = {
  /** The installation's address as an Instance stores it. */
  serverAddress: string;
  id: string;
  name: string;
  /** The communities it is in, each with its voice channels. */
  communities: { id: string; name: string; channels: Channel[] }[];
  /** Where to add it to a community; "" unless it is in none. */
  inviteLink: string;
};

/** Checks an installation's address and a bot token, which the Host doesn't keep. */
export const checkAccount = (platform: Platform, serverAddress: string, token: string) =>
  call<Account>("POST", "/instances/check-account", { platform, serverAddress, token });

export const editInstance = (id: number, s: InstanceSettings) =>
  call<Instance>("PATCH", `/instances/${id}`, s);

export const deleteInstance = (id: number) => call<void>("DELETE", `/instances/${id}`);

export const connectInstance = (id: number) => call<Instance>("POST", `/instances/${id}/connect`);

export const disconnectInstance = (id: number) =>
  call<Instance>("POST", `/instances/${id}/disconnect`);

/** The channels of its Voice server; on Fluxer also while it isn't connected. */
export const listChannels = (id: number) => call<Channel[]>("GET", `/instances/${id}/channels`);

export const moveInstance = (id: number, channelId: string, channelPassword = "") =>
  call<Instance>("POST", `/instances/${id}/move`, { channelId, channelPassword });

export const playOnInstance = (id: number, trackId: number) =>
  call<Instance>("POST", `/instances/${id}/play`, { trackId });

export const stopInstance = (id: number) => call<Instance>("POST", `/instances/${id}/stop`);

export const setInstanceVolume = (id: number, volume: number) =>
  call<Instance>("POST", `/instances/${id}/volume`, { volume });

/** Holds what plays at its position until resumed; next, play now and stop end the pause too. */
export const pauseInstance = (id: number) => call<Instance>("POST", `/instances/${id}/pause`);

/** Plays on what was paused, from where it stopped. */
export const resumeInstance = (id: number) => call<Instance>("POST", `/instances/${id}/resume`);

/** Skips to the first Queue item, or stops when the Queue is empty. */
export const nextOnInstance = (id: number) => call<Instance>("POST", `/instances/${id}/next`);

/**
 * Goes back to the Track before, putting the current one back at Queue
 * position 1; after a Track's first 3 s, starts it again instead.
 */
export const previousOnInstance = (id: number) => call<Instance>("POST", `/instances/${id}/previous`);

/** Plays what plays from positionMs on; at or past its end it acts like next. */
export const seekInstance = (id: number, positionMs: number) =>
  call<Instance>("POST", `/instances/${id}/seek`, { positionMs });

/** Adds a Track to the end of the Queue; while nothing plays, it plays at once. */
export const enqueue = (id: number, trackId: number) =>
  call<Instance>("POST", `/instances/${id}/queue`, { trackId });

/** Adds a Track at position 1 of the Queue. */
export const enqueueFront = (id: number, trackId: number) =>
  call<Instance>("POST", `/instances/${id}/queue/front`, { trackId });

/** Plays a Station on the Instance now, in place of what plays. */
export const playStationOnInstance = (id: number, stationId: number) =>
  call<Instance>("POST", `/instances/${id}/play`, { stationId });

/** Adds a Station to the Instance's Queue, at its end or at its front. */
export const enqueueStation = (id: number, stationId: number, front = false) =>
  call<Instance>("POST", `/instances/${id}/queue${front ? "/front" : ""}`, { stationId });

/**
 * Plays a link (YouTube, SoundCloud, …) as a Stream now, or adds it to the end of the Queue.
 * Answers once it can play, which may take a while. A playlist link it doesn't queue: it answers
 * with an offer, for confirmStream. skip, a link to a video that played already, leaves that
 * video out of the playlist.
 */
export const streamLink = (id: number, url: string, queue = false, skip?: string) =>
  call<(Instance & InPlaylist) | Offered>("POST", `/instances/${id}/streams`, { url, queue, skip });

/**
 * Confirms a playlist streamLink offered: its first item plays now and the others next, or all are
 * added to the end of the Queue. Answers once the first can play.
 */
export const confirmStream = (id: number, job: number, queue = false) =>
  call<Instance & InPlaylist>("POST", `/instances/${id}/streams/${job}/confirm`, { queue });

/** A playlist a link request read and offers, queueing nothing until it is confirmed. */
export type Offer = {
  /** The ID of the Link job that waits for the confirmation. */
  job: number;
  kind: LinkJob["kind"];
  link: string;
  /** The playlist's name and item count, and how many of them would be queued (the Host's cap). */
  playlist: string;
  items: number;
  count: number;
  /** How many of its items were left out of count as the request's skip asked: the video handled already. */
  skipped?: number;
};

/** A link request's answer when its link is a playlist. */
export type Offered = { offer: Offer };

/** Whether a link request's answer is an offer. */
export const isOffer = (answer: object): answer is Offered => "offer" in answer;

/**
 * For a link that named a video and the playlist it was opened from: only the video plays or is
 * saved, and playlistLink is the playlist's own link, which queues all of it. Absent otherwise.
 */
export type InPlaylist = { playlistLink?: string };

/** A Link job's phases: those it runs in, then one it ends in. */
export type LinkJobPhase =
  | "starting"
  | "waiting-for-egress"
  | "reading"
  | "fetching"
  | "offered"
  | "saving"
  | "done"
  | "failed"
  | "cancelled";

/** One state of a Link job: one link request in progress, as the live events tell its owner. */
export type LinkJob = {
  id: number;
  kind: "stream" | "save";
  link: string;
  phase: LinkJobPhase;
  /** The Egress waited for, and for at most how long (waiting-for-egress). */
  egress?: string;
  waitSeconds?: number;
  /** A playlist's name and item count, once read; how many of them it would queue (offered). */
  playlist?: string;
  items?: number;
  count?: number;
  /** The title of the item fetched (fetching). */
  item?: string;
  /** How many of a playlist save's items are saved, of how many (saving). */
  saved?: number;
  total?: number;
  /**
   * How many of a playlist save's items couldn't be downloaded, and how many weren't saved as
   * downloading links was switched off; reason is why it was, whenever that stopped the save.
   */
  failed?: number;
  stopped?: number;
  reason?: string;
  /** Why a failed job failed. */
  error?: string;
};

/**
 * Cancels a running Link job: yt-dlp stops and its Egress is released. The request that waits for
 * it fails with the code "link-job-cancelled".
 */
export const cancelLinkJob = (id: number) => call<void>("POST", `/link-jobs/${id}/cancel`);

/** What Play & save saved, and the Instance after it played. */
export type Saved = {
  instance: Instance;
  /** How many Tracks are new to the Library; how many of a playlist's items couldn't be downloaded. */
  added: number;
  failed: number;
  /** How many of a playlist's items weren't started as downloading links was switched off meanwhile, and why ("" if none). */
  stopped: number;
  reason: string;
  /** The Library Playlist a playlist link became, or null for one video. */
  playlist: Playlist | null;
  tracks: Track[];
} & InPlaylist;

/**
 * Play & save: downloads a link into the Library, then plays it now or adds it to the end of the
 * Queue. A link already in the Library isn't downloaded again. A new playlist link it doesn't
 * save: it answers with an offer, for confirmSave. skip, a link to a video saved already, is
 * still added to the playlist's Playlist but not queued again.
 */
export const downloadLink = (id: number, url: string, queue = false, skip?: string) =>
  call<Saved | Offered>("POST", `/instances/${id}/downloads`, { url, queue, skip });

/**
 * Confirms a playlist downloadLink offered, and answers at once: the save runs in the background.
 * Its items go into the Queue as pending items, the first played now and the others next, or all
 * at the end of the Queue, and become their Tracks as they are saved, into the Library and its
 * Playlist. Its "linkJob" events say how far it got.
 */
export const confirmSave = (id: number, job: number, queue = false) =>
  call<{ job: LinkJob }>("POST", `/instances/${id}/downloads/${job}/confirm`, { queue });

/** Saves the Stream the Instance plays now to the Library, from the Stream cache. */
export const saveNowPlaying = (id: number) =>
  call<{ track: Track; added: boolean }>("POST", `/instances/${id}/now-playing/save`);

export const removeFromQueue = (id: number, item: number) =>
  call<Instance>("DELETE", `/instances/${id}/queue/${item}`);

/** Plays a folder's Tracks in tree order: the first now, the rest at the front of the Queue. */
export const playFolderOnInstance = (id: number, folderId: number) =>
  call<Instance>("POST", `/instances/${id}/play`, { folderId });

/** Adds a folder's Tracks, in tree order, to the end of the Queue or from position 1. */
export const enqueueFolder = (id: number, folderId: number, front = false) =>
  call<Instance>("POST", `/instances/${id}/queue${front ? "/front" : ""}`, { folderId });

/**
 * Where a Playlist starts: the index of its Track (from 0, as a Playlist can
 * hold a Track twice) and that Track's ID, which the Host checks to catch a
 * Playlist edited since it was loaded.
 */
export type PlaylistStart = { index: number; trackId: number };

/**
 * Plays a Playlist from its start, or from start; the Queue still wins
 * whenever a Track ends.
 */
export const playPlaylist = (id: number, playlistId: number, start?: PlaylistStart) =>
  call<Instance>("POST", `/instances/${id}/playlist`, start ? { playlistId, start } : { playlistId });

export const setRepeat = (id: number, mode: RepeatMode) =>
  call<Instance>("PUT", `/instances/${id}/repeat`, { mode });

export const setShuffle = (id: number, shuffle: boolean) =>
  call<Instance>("PUT", `/instances/${id}/shuffle`, { shuffle });

/** Removes every upcoming Queue item; what plays now plays on. */
export const clearQueue = (id: number) =>
  call<{ removed: number; instance: Instance }>("DELETE", `/instances/${id}/queue`);

/** Moves a Queue item to a position, counted from 1. */
export const moveInQueue = (id: number, item: number, position: number) =>
  call<Instance>("POST", `/instances/${id}/queue/${item}/move`, { position });

/** A live event from the Host. */
export type LiveEvent =
  | { type: "instances"; instances: Instance[] }
  | { type: "instance"; instance: Instance }
  | { type: "instanceRemoved"; id: number }
  /**
   * The contents of these folders changed, null for the top of the
   * Library. It carries no Library data: whoever shows one of them fetches
   * it again. Only Users who may view the Library get it.
   */
  | { type: "library"; folders: (number | null)[] }
  /**
   * A Sound was added, edited or deleted. It carries no Sounds: whoever
   * shows them fetches them again. Only Users who may list Sounds get it.
   */
  | { type: "sounds" }
  /** A Link job the User started entered a phase. Only that User gets it. */
  | { type: "linkJob"; job: LinkJob };

/**
 * Listens to the Host's live events over the /api/v1/events WebSocket,
 * reconnecting with backoff when it drops; each connection starts with
 * every Instance. Returns a function that stops listening.
 */
export function watchEvents(onEvent: (e: LiveEvent) => void, onLive?: (live: boolean) => void) {
  let ws: WebSocket | null = null;
  let stopped = false;
  let retry = 1000;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const open = () => {
    const scheme = location.protocol === "https:" ? "wss:" : "ws:";
    ws = new WebSocket(`${scheme}//${location.host}/api/v1/events`);
    ws.onopen = () => {
      retry = 1000;
      onLive?.(true);
    };
    ws.onmessage = (m) => onEvent(JSON.parse(m.data as string) as LiveEvent);
    ws.onclose = () => {
      onLive?.(false);
      if (stopped) return;
      timer = setTimeout(open, retry);
      retry = Math.min(retry * 2, 30000);
    };
  };
  open();
  return () => {
    stopped = true;
    clearTimeout(timer);
    ws?.close();
  };
}

/** A Track in the Library: metadata only, never its audio. */
export type Track = {
  id: number;
  title: string;
  artist: string;
  album: string;
  durationMs: number;
  /** The folder it is in, null at the top of the Library. */
  folderId: number | null;
  /** Whether trackCoverUrl has its cover art. */
  hasCover: boolean;
  /** Who added it, null once that User is gone. */
  addedBy: { id: number; username: string } | null;
  createdAt: string;
  /** How often it has started playing, on any Instance. */
  playCount: number;
};

/** Every Track. */
export const listTracks = () => call<Track[]>("GET", "/tracks");

/** A Sound: a short clip for the soundboard, metadata only, never its audio. */
export type Sound = {
  id: number;
  name: string;
  durationMs: number;
  /** Its own volume in percent, null for the default. */
  volume: number | null;
  /** Who added it, null once that User is gone. */
  addedBy: { id: number; username: string } | null;
  createdAt: string;
};

/** Every Sound, by name. */
export const listSounds = () => call<Sound[]>("GET", "/sounds");

/** A Sound as an Instance plays it. */
export type PlayingSound = { id: number; name: string };

/** Plays a Sound on an Instance, in place of any Sound playing there. */
export const playSound = (id: number, instance: number) =>
  call<Instance>("POST", `/sounds/${id}/play`, { instance });

/** Stops the Sound playing on an Instance, whoever started it. */
export const stopSound = (instance: number) => call<Instance>("POST", "/sounds/stop", { instance });

/**
 * What uploading one file did: the Track it added, or with duplicate the
 * Track already on the same audio in that folder, which it didn't add again.
 */
export type Uploaded = Track & { duplicate: boolean };

/**
 * Uploads one audio file into a folder, or at the top of the Library for
 * null, telling onProgress the fraction sent so far. It fails with an
 * ApiError, status 415 for a file that isn't audio.
 */
export function uploadTrack(
  file: File,
  folderId: number | null,
  onProgress: (sent: number) => void,
): Promise<Uploaded> {
  const path = folderId === null ? "/tracks" : `/tracks?folder=${folderId}`;
  return postFile<Uploaded[]>(path, file, onProgress, (b) => Array.isArray(b) && b.length === 1).then((b) => b[0]);
}

/**
 * Posts one file as multipart/form-data in the field "file", telling
 * onProgress the fraction sent so far, and resolves with the answer if
 * fits says it is the one expected. It fails with an ApiError otherwise.
 */
function postFile<T>(
  path: string,
  file: File,
  onProgress: (sent: number) => void,
  fits: (body: unknown) => boolean,
): Promise<T> {
  // fetch can't report upload progress; XMLHttpRequest can.
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open("POST", `/api/v1${path}`);
    xhr.setRequestHeader("Accept", "application/json");
    xhr.responseType = "json";
    xhr.upload.onprogress = (e) => e.lengthComputable && onProgress(e.loaded / e.total);
    xhr.onload = () => {
      const body = xhr.response as unknown;
      if (xhr.status >= 200 && xhr.status < 300 && fits(body)) {
        resolve(body as T);
        return;
      }
      if (xhr.status === 403) forbiddenListeners.forEach((f) => f());
      const error = (body as { error?: unknown } | null)?.error;
      const message = typeof error === "string" && error ? error : `POST /api/v1${path}: ${xhr.status} ${xhr.statusText}`;
      reject(new ApiError(xhr.status, message));
    };
    xhr.onerror = () => reject(new Error("The upload broke off."));
    const form = new FormData();
    form.append("file", file);
    xhr.send(form);
  });
}

/** What uploading files as Sounds did: the Sounds added and the files rejected, with why. */
export type SoundUpload = { added: Sound[]; rejected: { file: string; reason: string }[] };

/**
 * Uploads one file as a Sound, named after the file, telling onProgress
 * the fraction sent so far. A file that isn't audio, or is longer than the
 * maximum Sound length, comes back among the rejected.
 */
export const uploadSound = (file: File, onProgress: (sent: number) => void) =>
  postFile<SoundUpload>("/sounds", file, onProgress, (b) => typeof b === "object" && b !== null && "added" in b);

/** Renames a Sound or sets its own volume, 1 to 100, or null for the default. */
export const editSound = (id: number, edit: Partial<{ name: string; volume: number | null }>) =>
  call<Sound>("PATCH", `/sounds/${id}`, edit);

/** Deletes a Sound. If it is playing, it plays to its end. */
export const deleteSound = (id: number) => call<void>("DELETE", `/sounds/${id}`);

/** Changes a Track's metadata or moves it to a folder (null: the top). Its audio stays as uploaded. */
export const editTrack = (
  id: number,
  edit: Partial<{ title: string; artist: string; album: string; folderId: number | null }>,
) => call<Track>("PATCH", `/tracks/${id}`, edit);

/** Where a Track's cover art is, when it has any. */
export const trackCoverUrl = (id: number) => `/api/v1/tracks/${id}/cover`;

/** A folder in the Library; parentId is null at the top. */
export type Folder = {
  id: number;
  name: string;
  parentId: number | null;
  /** Who created it, null once that User is gone or for an older folder. */
  createdBy: { id: number; username: string } | null;
};

/** Every folder, for the Move to… picker. */
export const listFolders = () => call<Folder[]>("GET", "/folders");

/** A folder as its parent lists it, with the length of everything inside. */
export type Subfolder = Folder & { durationMs: number };

/** What the Library view shows of one folder. */
export type FolderContents = {
  /** The open folder, null at the top of the Library. */
  folder: Folder | null;
  /** The folders it is in, from the top down, for the breadcrumb. */
  ancestors: Folder[];
  /** Its subfolders, its Tracks and its Stations, each A–Z in natural order. */
  folders: Subfolder[];
  tracks: Track[];
  stations: Station[];
};

/** A saved link to a live audio stream, such as internet radio. It is never downloaded. */
export type Station = {
  id: number;
  name: string;
  url: string;
  folderId: number | null;
  /** Who added it, null once that User is gone. */
  addedBy: { id: number; username: string } | null;
  createdAt: string;
};

/** Adds a Station for the http(s) link url to a folder (null: the top). */
export const createStation = (name: string, url: string, folderId: number | null) =>
  call<Station>("POST", "/stations", { name, url, folderId });

/** Renames a Station, changes its link, or moves it to a folder (null: the top). */
export const editStation = (id: number, edit: Partial<{ name: string; url: string; folderId: number | null }>) =>
  call<Station>("PATCH", `/stations/${id}`, edit);

/** What a folder holds, or the top of the Library for null; 404 for a missing folder. */
export const folderContents = (id: number | null) =>
  call<FolderContents>("GET", id === null ? "/library" : `/library?folder=${id}`);

/** What a search of the whole Library found, ranked fzf-style by the Host. */
export type SearchResult = {
  /** Every folder whose name matches, best first. */
  folders: (Folder & { matches: { name: number[] } })[];
  /** The best matching Tracks, best first, at most 200. */
  tracks: (Track & { matches: { title: number[]; artist: number[]; album: number[] } })[];
  /** Whether more Tracks matched than are listed. */
  more: boolean;
};

/**
 * Searches the whole Library. Each hit's matches are the matched characters
 * of each field, as code point indexes (Array.from(text)), not UTF-16 ones.
 */
export const searchLibrary = (query: string) =>
  call<SearchResult>("GET", `/search?q=${encodeURIComponent(query)}`);

/**
 * Creates a folder in parentId (null: the top). With reuse, a folder of that
 * name already there, ignoring case, is returned instead of refused.
 */
export const createFolder = (name: string, parentId: number | null, reuse = false) =>
  call<Folder>("POST", "/folders", { name, parentId, reuse });

/** Renames a folder or moves it into another (null: the top). */
export const editFolder = (id: number, edit: Partial<{ name: string; parentId: number | null }>) =>
  call<Folder>("PATCH", `/folders/${id}`, edit);

/** Folders, Tracks and Stations, by ID, for an operation on several at once. */
export type LibraryItems = { folderIds: number[]; trackIds: number[]; stationIds?: number[] };

/** Folders, Tracks and Stations a bulk move moved, each with the folder it was in (null: the top). */
export type MovedItems = {
  folders: { id: number; from: number | null }[];
  tracks: { id: number; from: number | null }[];
  stations: { id: number; from: number | null }[];
};

/**
 * Moves folders, Tracks and Stations into target (null: the top), all or
 * nothing. Items inside a listed folder stay inside it.
 */
export const moveItems = ({ folderIds, trackIds, stationIds = [] }: LibraryItems, target: number | null) =>
  call<MovedItems>("POST", "/library/move", { folderIds, trackIds, stationIds, target });

/** What a delete would take away, and the Tracks and Stations that stop it. */
export type DeletionSummary = {
  /** How many folders, Tracks and Stations would go, everything inside the folders included. */
  folders: number;
  tracks: number;
  stations: number;
  /** The first 10 names listed, without those inside a listed folder. */
  names: string[];
  /** Tracks and Stations the User may not delete: while there are any, nothing is deleted. */
  blockers: { id: number; title: string; station?: boolean }[];
};

/** What deleting folders, with everything inside them, Tracks and Stations would take away. */
export const previewDelete = ({ folderIds, trackIds, stationIds = [] }: LibraryItems) =>
  call<DeletionSummary>("POST", "/library/delete", { folderIds, trackIds, stationIds, dryRun: true });

/** Deletes folders, with everything inside them, Tracks and Stations, all or nothing. */
export const deleteItems = ({ folderIds, trackIds, stationIds = [] }: LibraryItems) =>
  call<void>("POST", "/library/delete", { folderIds, trackIds, stationIds });

/** A Playlist in the Library. */
export type Playlist = {
  id: number;
  name: string;
  /** Who created it, null once that User is gone. */
  createdBy: { id: number; username: string } | null;
  createdAt: string;
  /** How many Tracks it has, and how long they last together. */
  length: number;
  durationMs: number;
  /** The playlist link it was downloaded from, which Refresh fetches new items from; null if none. */
  sourceUrl: string | null;
};

/** A Playlist with its Tracks, in order; a Track may appear more than once. */
export type PlaylistDetail = Playlist & { tracks: Track[] };

/** Every Playlist, or those a Track is in (the warning before deleting it). */
export const listPlaylists = (trackId?: number) =>
  call<Playlist[]>("GET", trackId === undefined ? "/playlists" : `/playlists?track=${trackId}`);

export const getPlaylist = (id: number) => call<PlaylistDetail>("GET", `/playlists/${id}`);

/** Tracks and folders (each standing for its Tracks in tree order) to put in a Playlist. */
export type PlaylistItems = Partial<LibraryItems>;

export const createPlaylist = (name: string, items: PlaylistItems = {}) =>
  call<PlaylistDetail>("POST", "/playlists", { name, ...items });

/** Renames a Playlist or replaces its Tracks with trackIds, in order. */
export const editPlaylist = (id: number, edit: { name?: string; trackIds?: number[] }) =>
  call<PlaylistDetail>("PATCH", `/playlists/${id}`, edit);

/** Adds Tracks and folders to the end of a Playlist. */
export const addToPlaylist = (id: number, items: PlaylistItems) =>
  call<PlaylistDetail>("POST", `/playlists/${id}/tracks`, items);

export const deletePlaylist = (id: number) => call<void>("DELETE", `/playlists/${id}`);

/** Fetches the items of a Playlist's link that it doesn't hold yet and adds them to its end. */
export const refreshPlaylist = (id: number) =>
  call<Playlist & { added: number; failed: number; stopped: number; reason: string }>(
    "POST",
    `/playlists/${id}/refresh`,
  );

/** A Permission of the catalogue. */
export type PermissionInfo = {
  name: string;
  /** Whether an Instance-scoped Grant confers it. */
  instanceLevel: boolean;
};

export const listPermissions = () => call<PermissionInfo[]>("GET", "/permissions");

/** A User's identity on a Voice platform, such as a TeamSpeak UID. */
export type VoiceIdentity = {
  id: number;
  platform: Platform;
  /** The address of the installation it is an account on; "" on TeamSpeak 3. */
  installation: string;
  uid: string;
  createdAt: string;
};

/** A code the User sends to an Instance in chat to link the Voice identity they send it from. */
export type LinkCode = { code: string; expiresAt: string };

/** Issues a new link code for the signed-in User, replacing any earlier one. */
export const createLinkCode = () => call<LinkCode>("POST", "/session/link-code");

export const listOwnVoiceIdentities = () =>
  call<VoiceIdentity[]>("GET", "/session/voice-identities");

export const unlinkOwnVoiceIdentity = (id: number) =>
  call<void>("DELETE", `/session/voice-identities/${id}`);

/** What a Companion App may call; each route admits at most one. */
export type Scope = "sounds:read" | "sounds:play" | "playback:read" | "playback:control";

/** A Companion App the signed-in User authorised. Its token is never shown again. */
export type App = {
  id: number;
  name: string;
  /** Paired through a code, or a personal token the User created. */
  kind: "paired" | "personal";
  scopes: Scope[];
  /** The Instances it may use; null for all. */
  instances: number[] | null;
  createdAt: string;
  /** null until its token is first used; it moves at most once a minute. */
  lastUsedAt: string | null;
};

/** The signed-in User's own Companion Apps (My apps). */
export const listApps = () => call<App[]>("GET", "/apps");

/** Creates a personal token; the answer holds the token, shown this once. */
export const createPersonalToken = (name: string, scopes: Scope[], instances: number[]) =>
  call<App & { token: string }>("POST", "/apps", { name, scopes, instances });

/** Revokes one of the signed-in User's apps: its token stops working at once. */
export const revokeApp = (id: number) => call<void>("DELETE", `/apps/${id}`);

/** An app waiting to pair, as its user code shows it. */
export type Pairing = {
  /** XXXX-XXXX */
  userCode: string;
  name: string;
  /** The scopes it asks for; the User may keep fewer. */
  scopes: Scope[];
  expiresAt: string;
};

/** The app waiting with a user code, typed in any case, with or without its dash. */
export const getPairing = (userCode: string) =>
  call<Pairing>("GET", `/apps/device-codes/${encodeURIComponent(userCode)}`);

/** Approves a pairing with some of the scopes asked for, on instances (none for all). */
export const approvePairing = (userCode: string, scopes: Scope[], instances: number[]) =>
  call<App>("POST", `/apps/device-codes/${encodeURIComponent(userCode)}/approve`, { scopes, instances });

/** Denies a pairing: the app hears so and gets no token. */
export const denyPairing = (userCode: string) =>
  call<void>("POST", `/apps/device-codes/${encodeURIComponent(userCode)}/deny`);

/** Links a Voice identity to a User by hand (manage Users). installation is "" on TeamSpeak 3. */
export const linkVoiceIdentity = (userId: number, v: Pick<VoiceIdentity, "platform" | "installation" | "uid">) =>
  call<VoiceIdentity>("POST", `/users/${userId}/voice-identities`, v);

export const unlinkVoiceIdentity = (userId: number, id: number) =>
  call<void>("DELETE", `/users/${userId}/voice-identities/${id}`);

/** A User. Their password never leaves the Host. */
export type User = {
  id: number;
  username: string;
  owner: boolean;
  createdAt: string;
  voiceIdentities: VoiceIdentity[];
};

export const listUsers = () => call<User[]>("GET", "/users");

export const createUser = (username: string, password: string) =>
  call<User>("POST", "/users", { username, password });

/** Makes a User an Owner or not; only an Owner may. */
export const setOwner = (id: number, owner: boolean) =>
  call<User>("PATCH", `/users/${id}`, { owner });

export const deleteUser = (id: number) => call<void>("DELETE", `/users/${id}`);

/** A one-time link's token and when it stops working. */
export type TokenLink = { token: string; expiresAt: string };

/** Issues a one-time password-reset link for a User, to pass on by hand. */
export const issuePasswordReset = (userId: number) =>
  call<TokenLink>("POST", `/users/${userId}/password-reset`);

/** An invite not yet used. token is set only in the answer that creates a link invite. */
export type Invite = {
  id: number;
  token?: string;
  email: string | null;
  createdAt: string;
  expiresAt: string;
};

export const listInvites = () => call<Invite[]>("GET", "/invites");

/** Invites by link, or by email to email when the Host can send email. */
export const createInvite = (email?: string) => call<Invite>("POST", "/invites", email ? { email } : {});

export const revokeInvite = (id: number) => call<void>("DELETE", `/invites/${id}`);

/** Creates a User from an invite and signs them in. */
export const acceptInvite = (token: string, username: string, password: string) =>
  call<Session>("POST", "/invites/accept", { token, username, password });

/** Sets a new password with a reset link's token and signs in. */
export const resetPassword = (token: string, password: string) =>
  call<Session>("POST", "/password-reset", { token, password });

/** Asks for a reset link by email; login is a username or confirmed address. */
export const emailPasswordReset = (login: string) =>
  call<void>("POST", "/password-reset/email", { login });

/** Sends a confirmation link to a new address for the signed-in User. */
export const setEmail = (email: string) => call<void>("PUT", "/session/email", { email });

export const removeEmail = () => call<void>("DELETE", "/session/email");

export const confirmEmail = (token: string) => call<void>("POST", "/email/confirm", { token });

export type SmtpSecurity = "starttls" | "tls";

/** The Host's SMTP settings. The password never leaves the Host. */
export type Smtp = {
  host: string;
  port: number;
  security: SmtpSecurity;
  username: string;
  passwordSet: boolean;
  from: string;
  /** Whether an Owner saved them; unset when they come from the environment. */
  saved: boolean;
};

export const getSmtp = () => call<Smtp>("GET", "/settings/smtp");

/** How long, and how much, the Stream cache keeps the audio of links played as Streams. */
export type StreamCacheLimits = { maxAgeDays: number; maxGB: number };

export const getStreamCache = () => call<StreamCacheLimits>("GET", "/settings/stream-cache");

export const saveStreamCache = (l: StreamCacheLimits) =>
  call<StreamCacheLimits>("PUT", "/settings/stream-cache", l);

/** Host settings for saving links: how many items of a playlist link are saved. */
export type LinkSettings = { playlistMax: number };

export const getLinkSettings = () => call<LinkSettings>("GET", "/settings/links");

export const saveLinkSettings = (s: LinkSettings) => call<LinkSettings>("PUT", "/settings/links", s);

/**
 * The soundboard's Host settings: the longest Sound an upload may add, and
 * how long a User waits between Sounds (0 for no wait).
 */
export type SoundboardSettings = { maxLengthSeconds: number; cooldownSeconds: number };

export const getSoundboardSettings = () => call<SoundboardSettings>("GET", "/settings/soundboard");

/** Replaces the whole object: send both fields, not only the one that changed. */
export const saveSoundboardSettings = (s: SoundboardSettings) =>
  call<SoundboardSettings>("PUT", "/settings/soundboard", s);

/** Whether YouTube cookies are set for yt-dlp; once saved, they are never shown again. */
export const getYtDlpCookies = () => call<{ set: boolean }>("GET", "/settings/ytdlp/cookies");

export const saveYtDlpCookies = (cookies: string) =>
  call<{ set: boolean }>("PUT", "/settings/ytdlp/cookies", { cookies });

export const removeYtDlpCookies = () => call<{ set: boolean }>("DELETE", "/settings/ytdlp/cookies");

/** Saves the SMTP settings; password undefined keeps the saved one. */
export const saveSmtp = (s: Omit<Smtp, "passwordSet" | "saved"> & { password?: string }) =>
  call<Smtp>("PUT", "/settings/smtp", s);

export const removeSmtp = () => call<void>("DELETE", "/settings/smtp");

export const sendTestMail = (to: string) => call<void>("POST", "/settings/smtp/test", { to });

export type YtDlpChannel = "stable" | "nightly";

/** How a yt-dlp update ended. */
export type YtDlpOutcome = "updated" | "up_to_date" | "rolled_back" | "not_tested" | "failed";

/** What one yt-dlp update did; to is the version it installed, if any. */
export type YtDlpUpdate = {
  at: string;
  channel: YtDlpChannel;
  outcome: YtDlpOutcome;
  from: string;
  to?: string;
  message: string;
};

/** yt-dlp's daily self-update, as Owners see and set it. */
export type YtDlp = {
  /** The yt-dlp in use; "" if it doesn't run. */
  version: string;
  channel: YtDlpChannel;
  /** The Egress the update's check runs through; null if none is picked. */
  egressId: number | null;
  /** The last update; null before the first. */
  lastUpdate: YtDlpUpdate | null;
};

export const getYtDlp = () => call<YtDlp>("GET", "/settings/ytdlp");

export const saveYtDlp = (s: { channel: YtDlpChannel; egressId: number | null }) =>
  call<YtDlp>("PUT", "/settings/ytdlp", s);

/** A named set of Permissions. Shipped Roles can be edited but not deleted. */
export type Role = { id: number; name: string; shipped: boolean; permissions: string[] };

export const listRoles = () => call<Role[]>("GET", "/roles");

export const createRole = (name: string, permissions: string[]) =>
  call<Role>("POST", "/roles", { name, permissions });

export const editRole = (id: number, name: string, permissions: string[]) =>
  call<Role>("PATCH", `/roles/${id}`, { name, permissions });

export const deleteRole = (id: number) => call<void>("DELETE", `/roles/${id}`);

/** Who a Grant gives its Role to. */
export type Subject =
  | { kind: "user"; userId: number }
  | { kind: "serverGroup"; voiceServer: string; serverGroup: number }
  | { kind: "guests" };

/** A Role given to a Subject, Host-wide (instanceId null) or on one Instance. */
export type Grant = { id: number; roleId: number; subject: Subject; instanceId: number | null };

export const listGrants = () => call<Grant[]>("GET", "/grants");

export const createGrant = (g: Omit<Grant, "id">) => call<Grant>("POST", "/grants", g);

export const deleteGrant = (id: number) => call<void>("DELETE", `/grants/${id}`);

/** One thing someone did, from the activity log. */
export type ActivityEntry = {
  id: number;
  at: string;
  /** Null for someone who isn't a User, such as a Guest in chat, or no longer is. */
  userId: number | null;
  /** Who did it, as they were called then. */
  actor: string;
  action: string;
  subject: string;
  /** The Instance it was done on, or "". */
  instance: string;
};

/** A page of the activity log, newest first, and how many days entries are kept. */
export type ActivityPage = { entries: ActivityEntry[]; retentionDays: number };

/** The newest entries, or with before those older than that entry. */
export const getActivity = (before?: number) =>
  call<ActivityPage>("GET", before === undefined ? "/activity" : `/activity?before=${before}`);

/** The activity log's Host settings: how many days entries are kept. */
export type ActivitySettings = { retentionDays: number };

export const getActivitySettings = () => call<ActivitySettings>("GET", "/settings/activity");

/** Sets how many days the activity log keeps entries (needs Host settings); older ones go at once. */
export const saveActivitySettings = (s: ActivitySettings) => call<ActivitySettings>("PUT", "/settings/activity", s);

/** A Feature switch: turns one optional feature off for everyone. */
export type FeatureSwitch = {
  key: FeatureKey;
  /** What it turns on and off, such as "password reset by email". */
  name: string;
  description: string;
  on: boolean;
  /** The choice saved here, which applies while not forced. */
  saved: boolean;
  /** Whether the environment forces it, over the saved choice. */
  forced: boolean;
  /** What goes under it: which variable forces it, and what keeps the feature from working while on. */
  notes: string[];
};

export const getFeatures = () => call<FeatureSwitch[]>("GET", "/settings/features");

/** Turns a Feature switch on or off (needs Host settings); refused with 409 while forced. */
export const setFeature = (key: FeatureKey, on: boolean) =>
  call<FeatureSwitch>("PUT", `/settings/features/${encodeURIComponent(key)}`, { on });

/** A Host problem: something keeps the Host from doing what it should, until fixed. */
export type HostProblem = {
  /** Names the problem, such as "password-reset-forced-on". */
  kind: string;
  message: string;
  /** The Host settings card that fixes it. */
  card: Card;
};

/** The Host problems there are now (needs Host settings). */
export const getProblems = () => call<HostProblem[]>("GET", "/settings/problems");

/** A residential Egress: yt-dlp traffic leaves through its home connection. */
export type Egress = {
  id: number;
  name: string;
  /** The User who paired it, and owns it. */
  owner: { id: number; username: string };
  connected: boolean;
  /** When its tunnel was last up; null if it never connected. */
  lastSeenAt: string | null;
  bytesUp: number;
  bytesDown: number;
  /** A paused Egress carries no new job. */
  paused: boolean;
  createdAt: string;
  /** Set for someone else's Egress shared with the caller: they may use and test it. */
  sharedWithYou: boolean;
};

/** An Egress shared with one User; a null quota (per day) is unlimited. */
export type EgressShare = {
  user: { id: number; username: string };
  maxDownloads: number | null;
  maxMB: number | null;
  createdAt: string;
};

/** One yt-dlp job through an Egress; userId is null for a Host job. */
export type EgressUse = {
  userId: number | null;
  who: string;
  url: string;
  at: string;
  bytes: number;
};

/** A one-time token that pairs a new Egress. */
export type EgressPairing = { token: string; expiresAt: string };

/** What the Test button's yt-dlp check through an Egress found. */
export type EgressCheck = { ok: boolean; message: string; durationMs: number };

/** The caller's Egresses and those shared with them; an Owner gets every one. */
export const listEgresses = () => call<Egress[]>("GET", "/egresses");

export const createEgressPairing = (name: string) =>
  call<EgressPairing>("POST", "/egresses/pairings", { name });

export const revokeEgress = (id: number) => call<void>("DELETE", `/egresses/${id}`);

export const testEgress = (id: number) => call<EgressCheck>("POST", `/egresses/${id}/test`);

/** Pauses or resumes an Egress (its owner, or any Owner). */
export const setEgressPaused = (id: number, paused: boolean) =>
  call<Egress>("PATCH", `/egresses/${id}`, { paused });

export const listEgressShares = (id: number) => call<EgressShare[]>("GET", `/egresses/${id}/shares`);

/** Shares the caller's Egress with a User, or changes that share's quota; 0 is unlimited. */
export const shareEgress = (id: number, username: string, maxDownloads: number, maxMB: number) =>
  call<EgressShare>("POST", `/egresses/${id}/shares`, { username, maxDownloads, maxMB });

export const unshareEgress = (id: number, userId: number) =>
  call<void>("DELETE", `/egresses/${id}/shares/${userId}`);

/** The Egress's usage log of the last 30 days, newest first. */
export const listEgressUses = (id: number) => call<EgressUse[]>("GET", `/egresses/${id}/uses`);

/** A SinusBot import run, as the importer's JSON report has it. */
export type ImportReport = {
  source: string;
  dataDir: string;
  botId: string;
  at: string;
  dryRun: boolean;
  /** The Owner who ran it. */
  owner: string;
  /**
   * Per kind ("folder", "track", "station", "stream", "sound", "playlist",
   * "playlist entry", "url"), per action.
   */
  counts: Record<string, Record<string, number>>;
  items: {
    kind: string;
    sinusbotId: string;
    id?: number;
    name: string;
    action: string;
    note?: string;
  }[];
  skipped: { kind: string; sinusbotId: string; name: string; reason: string }[];
  /** SinusBot's YouTube URL entries, played here as Streams: to save to the Library later. */
  streams?: { sinusbotId: string; title: string; url: string }[];
  rehashFailures: { blob: string; actual: string }[];
  notes: string[];
};

export type LastImport = { report: ImportReport; markdown: string };

/** The last SinusBot import's report, or null if none has run (Owners only). */
export async function getLastImportReport(): Promise<LastImport | null> {
  try {
    return await call<LastImport>("GET", "/imports/sinusbot/last");
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return null;
    throw e;
  }
}
