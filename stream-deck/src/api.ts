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

export type Sound = { id: number; name: string };
export type Instance = { id: number; name: string };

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
    throw new ApiError(res.status, await errorMessage(res), retryAfter(res));
  }
}

/** The Host's {"error": "…"} sentence, or one made up from the status. */
async function errorMessage(res: Response): Promise<string> {
  try {
    const body = (await res.json()) as { error?: unknown };
    if (typeof body.error === "string" && body.error) return body.error;
  } catch {
    // Not JSON: a proxy's error page, say.
  }
  return `The Host answered ${res.status} ${res.statusText}.`.replace(/ \.$/, ".");
}

function retryAfter(res: Response): number | null {
  const secs = Number(res.headers.get("Retry-After"));
  return Number.isFinite(secs) && secs > 0 ? secs : null;
}
