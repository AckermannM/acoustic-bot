// The web UI's only way to the Host: everything goes through /api/v1.

export type About = {
  name: string;
  version: string;
  licence: string;
  sourceUrl: string;
};

export type Session = {
  user: { id: number; username: string; owner: boolean };
  permissions: string[];
};

/** An error answer from the API, with its HTTP status. */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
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
    try {
      const err = (await res.json()) as { error?: string };
      if (err.error) message = err.error;
    } catch {
      // not JSON: keep the status line
    }
    if (res.status === 403) forbiddenListeners.forEach((f) => f());
    throw new ApiError(res.status, message);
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
export type Channel = { id: string; parentId?: string; name: string; path: string };

export type InstanceState = "disconnected" | "connecting" | "connected" | "reconnecting";

/** An Instance. Passwords and the identity's secret never leave the Host. */
export type Instance = {
  id: number;
  name: string;
  nickname: string;
  serverAddress: string;
  hasServerPassword: boolean;
  /** The channel's path, or "" when it is given by ID or not at all. */
  channel: string;
  /** The channel's ID, or "" when it is given by path or not at all. */
  channelId: string;
  hasChannelPassword: boolean;
  /** The public TeamSpeak UID. */
  identity: string;
  /** Whether a User wants it connected. */
  connected: boolean;
  /** Playback volume in percent. */
  volume: number;
  /** What every chat command starts with, such as "!". */
  commandPrefix: string;
  /** Whether a Track that starts is announced in the channel's chat. */
  nowPlayingInChat: boolean;
  /** Whether the Track playing is shown in the Instance's TeamSpeak description. */
  nowPlayingInDescription: boolean;
  status: {
    state: InstanceState;
    channel: Channel | null;
    error?: string;
    /** The Track it plays, paused while it reconnects. */
    playing: PlayingTrack | null;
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
  };
  /** What the signed-in User may do on this Instance. */
  permissions: string[];
};

/** A Track as an Instance plays it. */
export type PlayingTrack = { id: number; title: string; artist: string };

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
}>;

export const listInstances = () => call<Instance[]>("GET", "/instances");

export const createInstance = (s: InstanceSettings) => call<Instance>("POST", "/instances", s);

export const editInstance = (id: number, s: InstanceSettings) =>
  call<Instance>("PATCH", `/instances/${id}`, s);

export const deleteInstance = (id: number) => call<void>("DELETE", `/instances/${id}`);

export const connectInstance = (id: number) => call<Instance>("POST", `/instances/${id}/connect`);

export const disconnectInstance = (id: number) =>
  call<Instance>("POST", `/instances/${id}/disconnect`);

export const listChannels = (id: number) => call<Channel[]>("GET", `/instances/${id}/channels`);

export const moveInstance = (id: number, channelId: string, channelPassword = "") =>
  call<Instance>("POST", `/instances/${id}/move`, { channelId, channelPassword });

export const playOnInstance = (id: number, trackId: number) =>
  call<Instance>("POST", `/instances/${id}/play`, { trackId });

export const stopInstance = (id: number) => call<Instance>("POST", `/instances/${id}/stop`);

export const setInstanceVolume = (id: number, volume: number) =>
  call<Instance>("POST", `/instances/${id}/volume`, { volume });

/** Skips to the first Queue item, or stops when the Queue is empty. */
export const nextOnInstance = (id: number) => call<Instance>("POST", `/instances/${id}/next`);

/** Adds a Track to the end of the Queue; while nothing plays, it plays at once. */
export const enqueue = (id: number, trackId: number) =>
  call<Instance>("POST", `/instances/${id}/queue`, { trackId });

/** Adds a Track at position 1 of the Queue. */
export const enqueueFront = (id: number, trackId: number) =>
  call<Instance>("POST", `/instances/${id}/queue/front`, { trackId });

export const removeFromQueue = (id: number, item: number) =>
  call<Instance>("DELETE", `/instances/${id}/queue/${item}`);

/** Moves a Queue item to a position, counted from 1. */
export const moveInQueue = (id: number, item: number, position: number) =>
  call<Instance>("POST", `/instances/${id}/queue/${item}/move`, { position });

/** A live event from the Host. */
export type LiveEvent =
  | { type: "instances"; instances: Instance[] }
  | { type: "instance"; instance: Instance }
  | { type: "instanceRemoved"; id: number };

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

/** Every Track, or with a query those with every word of it in their title, artist or album. */
export const listTracks = (query = "") =>
  call<Track[]>("GET", query ? `/tracks?q=${encodeURIComponent(query)}` : "/tracks");

/** Uploads audio files to the Library, one Track each, into a folder or at the top. */
export function uploadTracks(files: Iterable<File>, folderId: number | null = null) {
  const form = new FormData();
  for (const f of files) form.append("file", f);
  return call<Track[]>("POST", folderId === null ? "/tracks" : `/tracks?folder=${folderId}`, form);
}

/** Changes a Track's metadata or moves it to a folder (null: the top). Its audio stays as uploaded. */
export const editTrack = (
  id: number,
  edit: Partial<{ title: string; artist: string; album: string; folderId: number | null }>,
) => call<Track>("PATCH", `/tracks/${id}`, edit);

export const deleteTrack = (id: number) => call<void>("DELETE", `/tracks/${id}`);

/** Where a Track's cover art is, when it has any. */
export const trackCoverUrl = (id: number) => `/api/v1/tracks/${id}/cover`;

/** A folder in the Library; parentId is null at the top. */
export type Folder = { id: number; name: string; parentId: number | null };

export const listFolders = () => call<Folder[]>("GET", "/folders");

export const createFolder = (name: string, parentId: number | null) =>
  call<Folder>("POST", "/folders", { name, parentId });

/** Renames a folder or moves it into another (null: the top). */
export const editFolder = (id: number, edit: Partial<{ name: string; parentId: number | null }>) =>
  call<Folder>("PATCH", `/folders/${id}`, edit);

/** Deletes an empty folder. */
export const deleteFolder = (id: number) => call<void>("DELETE", `/folders/${id}`);

/** A Permission of the catalogue. */
export type PermissionInfo = {
  name: string;
  /** Whether an Instance-scoped Grant confers it. */
  instanceLevel: boolean;
};

export const listPermissions = () => call<PermissionInfo[]>("GET", "/permissions");

/** A User's identity on a Voice platform, such as a TeamSpeak UID. */
export type VoiceIdentity = { id: number; uid: string; createdAt: string };

/** A code the User sends to an Instance in chat to link the Voice identity they send it from. */
export type LinkCode = { code: string; expiresAt: string };

/** Issues a new link code for the signed-in User, replacing any earlier one. */
export const createLinkCode = () => call<LinkCode>("POST", "/session/link-code");

export const listOwnVoiceIdentities = () =>
  call<VoiceIdentity[]>("GET", "/session/voice-identities");

export const unlinkOwnVoiceIdentity = (id: number) =>
  call<void>("DELETE", `/session/voice-identities/${id}`);

/** Links a Voice identity to a User by hand (manage Users). */
export const linkVoiceIdentity = (userId: number, uid: string) =>
  call<VoiceIdentity>("POST", `/users/${userId}/voice-identities`, { uid });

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
