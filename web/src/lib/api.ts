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

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    method,
    headers: {
      Accept: "application/json",
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    let message = `${method} /api/v1${path}: ${res.status} ${res.statusText}`;
    try {
      const err = (await res.json()) as { error?: string };
      if (err.error) message = err.error;
    } catch {
      // not JSON: keep the status line
    }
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
