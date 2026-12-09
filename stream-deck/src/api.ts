// The client for the Host's /api/v1, as docs/companion-app-api.md describes
// it. It knows HTTP and JSON, nothing about keys: a refused call throws an
// ApiError carrying the Host's sentence for the User.

export type Scope = "sounds:read" | "sounds:play" | "playback:read" | "playback:control";
export const allScopes: Scope[] = ["sounds:read", "sounds:play", "playback:read", "playback:control"];

export type DeviceCode = {
  deviceCode: string;
  userCode: string;
  verificationUrl: string;
  /** Seconds the code lasts. */
  expiresIn: number;
  /** Seconds to wait before the first poll and between polls. */
  interval: number;
};

export type DevicePoll =
  | { status: "pending" | "slow_down"; interval: number }
  | { status: "approved"; token: string }
  | { status: "denied" | "expired" };

/** What the Instance "where I am" is looked up for: showing it, or a press. */
export type WhereIAmPurpose = "read" | "control";

export type Sound = { id: number; name: string };
export type Instance = { id: number; name: string };

/** What an Instance plays, as far as the keys show it. */
export type InstanceStatus = Instance & {
  volume: number;
  paused: boolean;
  /** The Track, Station or Stream it plays, or null. artist may be "". */
  playing: { title: string; artist: string } | null;
};

/**
 * The part of an Instance the keys use, from the Host's JSON for it (as
 * GET /api/v1/instances/{id} and the WebSocket show it).
 */
export function instanceStatus(raw: unknown): InstanceStatus {
  const r = (raw ?? {}) as {
    id?: unknown;
    name?: unknown;
    volume?: unknown;
    status?: { paused?: unknown; playing?: { title?: unknown; artist?: unknown } | null };
  };
  const p = r.status?.playing;
  return {
    id: Number(r.id),
    name: typeof r.name === "string" ? r.name : "",
    volume: typeof r.volume === "number" ? r.volume : 0,
    paused: r.status?.paused === true,
    playing: p
      ? { title: typeof p.title === "string" ? p.title : "", artist: typeof p.artist === "string" ? p.artist : "" }
      : null,
  };
}

/**
 * A call the Host refused, or that never reached it (status 0). message is
 * a sentence fit to show the User.
 */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    /** Seconds the Host asked to wait (Retry-After), if it said. */
    readonly retryAfter: number | null = null,
    /**
     * The refusal's stable code, such as "not-where-i-am", if it has one
     * (docs/companion-app-api.md, Errors).
     */
    readonly code: string | null = null,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

/**
 * Normalises what the User typed as the Host's URL: an http(s) URL without
 * a trailing slash. Throws an ApiError (status 0) when it isn't one.
 */
export function hostUrl(typed: string): string {
  let url: URL;
  try {
    url = new URL(typed.trim());
  } catch {
    throw new ApiError(0, "Enter the Host's URL, such as https://music.example.org.");
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    throw new ApiError(0, "The Host's URL must start with http:// or https://.");
  }
  return url.href.replace(/\/+$/, "");
}

export class ApiClient {
  /**
   * host: the Host's URL as hostUrl returns it. token: the app's token, or
   * null for the calls that need none (pairing).
   */
  constructor(
    readonly host: string,
    private readonly token: string | null,
    private readonly fetchFn: typeof fetch = fetch,
  ) {}

  /** Asks for a device code to pair with (no token needed). */
  requestDeviceCode(name: string, scopes: Scope[]): Promise<DeviceCode> {
    return this.call("POST", "/apps/device-codes", { name, scopes });
  }

  /** Asks whether the User decided on the device code (no token needed). */
  pollDeviceCode(deviceCode: string): Promise<DevicePoll> {
    return this.call("POST", "/apps/device-codes/token", { deviceCode });
  }

  /** The Host's Sounds (sounds:read). */
  async sounds(): Promise<Sound[]> {
    const sounds = await this.call<Sound[]>("GET", "/sounds");
    return sounds.map(({ id, name }) => ({ id, name }));
  }

  /** The Instances the app may use (playback:read). */
  async instances(): Promise<Instance[]> {
    const instances = await this.call<Instance[]>("GET", "/instances");
    return instances.map(({ id, name }) => ({ id, name }));
  }

  /**
   * Plays the Sound on the Instance, or where the User is when instance is
   * null (sounds:play). Answers the Instance it played on.
   */
  async playSound(sound: number, instance: number | null): Promise<Instance> {
    const { id, name } = await this.call<Instance>("POST", `/sounds/${sound}/play`, { instance });
    return { id, name };
  }

  /** Stops the Sound on the Instance, or where the User is when null (sounds:play). */
  async stopSound(instance: number | null): Promise<InstanceStatus> {
    return instanceStatus(await this.call("POST", "/sounds/stop", { instance }));
  }

  /**
   * The Instance "where I am" that the app may use for purpose: "read" its
   * status (playback:read) or "control" its playback (playback:control, and
   * the User's control playback there). 409 when there is none.
   */
  async whereIAm(purpose: WhereIAmPurpose): Promise<InstanceStatus> {
    return instanceStatus(await this.call("GET", `/instances/where-i-am?for=${purpose}`));
  }

  /** One Instance (playback:read). */
  async instance(id: number): Promise<InstanceStatus> {
    return instanceStatus(await this.call("GET", `/instances/${id}`));
  }

  /** The playback controls (playback:control). Each answers the Instance. */
  async pause(id: number): Promise<InstanceStatus> {
    return instanceStatus(await this.call("POST", `/instances/${id}/pause`));
  }

  async resume(id: number): Promise<InstanceStatus> {
    return instanceStatus(await this.call("POST", `/instances/${id}/resume`));
  }

  async next(id: number): Promise<InstanceStatus> {
    return instanceStatus(await this.call("POST", `/instances/${id}/next`));
  }

  /** Sets the volume, 0 to 100. */
  async setVolume(id: number, volume: number): Promise<InstanceStatus> {
    return instanceStatus(await this.call("POST", `/instances/${id}/volume`, { volume }));
  }

  private async call<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = { Accept: "application/json" };
    if (this.token) headers.Authorization = `Bearer ${this.token}`;
    if (body !== undefined) headers["Content-Type"] = "application/json";
    let res: Response;
    try {
      res = await this.fetchFn(`${this.host}/api/v1${path}`, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
      });
    } catch {
      throw new ApiError(0, `Can't reach the Host at ${this.host}.`);
    }
    if (res.ok) return (await res.json()) as T;
    const { message, code } = await refusal(res);
    throw new ApiError(res.status, message, retryAfter(res), code);
  }
}

/**
 * The Host's {"error": "…", "code": "…"}: its sentence, or one made up from
 * the status, and its code, if any.
 */
async function refusal(res: Response): Promise<{ message: string; code: string | null }> {
  let message = `The Host answered ${res.status} ${res.statusText}.`.replace(/ \.$/, ".");
  try {
    const body = (await res.json()) as { error?: unknown; code?: unknown };
    if (typeof body.error === "string" && body.error) message = body.error;
    return { message, code: typeof body.code === "string" && body.code ? body.code : null };
  } catch {
    // Not JSON: a proxy's error page, say.
    return { message, code: null };
  }
}

function retryAfter(res: Response): number | null {
  const secs = Number(res.headers.get("Retry-After"));
  return Number.isFinite(secs) && secs > 0 ? secs : null;
}
