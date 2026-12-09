// The live state of the Host's Instances, which keys such as Pause/Resume and
// Now playing show. One WebSocket per paired Host (GET /api/v1/events, as
// docs/companion-app-api.md describes it) feeds it, shared by every key and
// opened however often keys appear. It reconnects with backoff, forgets the
// token when the Host closes it as revoked, and keeps it otherwise.
//
// The playback routes name their Instance, so "where I am" is looked up
// (GET /api/v1/instances/where-i-am): for=control on every press that needs
// it, and for=read every hereRefreshMs while a key shows what plays there, as
// the WebSocket doesn't say when the User moves to another channel.
//
// Node 20 has no WebSocket of its own (without a flag), and a browser-style
// one can't send the token header: the ws package does both.
import WebSocket from "ws";
import { ApiError, instanceStatus, type InstanceStatus, type WhereIAmPurpose } from "./api";
import type { Clock } from "./clock";
import { revokedReason, type Session } from "./session";

/** The waits before each reconnect in a row; the last repeats. */
export const reconnectDelaysMs = [1000, 2000, 5000, 10_000, 30_000];

/** How often "where I am" is looked up again while a key shows it. */
export const hereRefreshMs = 15_000;

/**
 * The close codes of the events WebSocket, part of the Host's API contract
 * (docs/companion-app-api.md, "Live updates (WebSocket)"): the token was
 * revoked, so forget it; or Companion Apps are off, so keep it and reconnect
 * later, as after any other close.
 */
export const revokedClose = 4401;
export const appsOffClose = 4409;

type Ended = { revoked: boolean };

export class Live {
  private readonly instances = new Map<number, InstanceStatus>();
  /** The Instance "where I am": its ID, null for none, undefined if not known. */
  private here: number | null | undefined = undefined;
  private readonly listeners = new Set<() => void>();
  private open = false;
  /** Which credentials the WebSocket is for, and how to end it. */
  private socket: { key: string; stop: AbortController } | null = null;
  private hereWatchers = 0;
  /** Ends the "where I am" loop, or its current wait. */
  private hereLoop: AbortController | null = null;
  private hereWake: AbortController | null = null;
  private stopped = false;
  private unsubscribe: (() => void) | null = null;

  constructor(
    private readonly session: Session,
    private readonly clock: Clock,
  ) {}

  /** Follows the session: open while paired, closed otherwise. */
  start() {
    this.unsubscribe = this.session.onChange(() => this.sync());
    this.sync();
  }

  /** Closes the WebSocket and stops looking up "where I am". */
  stop() {
    this.stopped = true;
    this.unsubscribe?.();
    this.socket?.stop.abort();
    this.socket = null;
    this.hereLoop?.abort();
    this.hereLoop = null;
  }

  /** Whether the WebSocket is open, so that what it told is up to date. */
  get connected(): boolean {
    return this.open;
  }

  /** The Instance as last heard of, if it was. */
  instance(id: number): InstanceStatus | undefined {
    return this.instances.get(id);
  }

  /** The Instance "where I am": null for none, undefined while not known. */
  get whereIAm(): InstanceStatus | null | undefined {
    if (this.here === null || this.here === undefined) return this.here;
    return this.instances.get(this.here);
  }

  /** Calls listener whenever what an Instance plays, or where the User is, may have changed. */
  onUpdate(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  /** Takes in an Instance as the Host answered it. */
  update(status: InstanceStatus): InstanceStatus {
    this.instances.set(status.id, status);
    this.changed();
    return status;
  }

  /**
   * Looks up the Instance "where I am" for purpose. One for "read" is kept for
   * the keys that show it; one for "control", where a press acts, may be
   * another, as the User may control playback on fewer Instances than they
   * see. Throws as Session.call does, the Host's 409 when there is none.
   */
  async lookUpWhereIAm(purpose: WhereIAmPurpose): Promise<InstanceStatus> {
    try {
      const status = await this.session.call((api) => api.whereIAm(purpose));
      if (purpose === "read") this.here = status.id;
      return this.update(status);
    } catch (e) {
      if (purpose === "read" && e instanceof ApiError && e.status === 409 && this.here !== null) {
        this.here = null;
        this.changed();
      }
      throw e;
    }
  }

  /**
   * Keeps "where I am" up to date until the returned function is called:
   * for a key that shows what plays there.
   */
  watchWhereIAm(): () => void {
    this.hereWatchers++;
    if (this.hereWatchers === 1) void this.watchLoop();
    let done = false;
    return () => {
      if (done) return;
      done = true;
      this.hereWatchers--;
      if (this.hereWatchers === 0) {
        this.hereLoop?.abort();
        this.hereLoop = null;
      }
    };
  }

  private async watchLoop() {
    if (this.stopped) return;
    const loop = new AbortController();
    this.hereLoop = loop;
    while (!loop.signal.aborted) {
      if (this.session.credentials) await this.lookUpWhereIAm("read").catch(() => undefined);
      if (loop.signal.aborted) return;
      const wake = new AbortController();
      this.hereWake = wake;
      loop.signal.addEventListener("abort", () => wake.abort(), { once: true });
      await this.clock.sleep(hereRefreshMs, wake.signal);
    }
  }

  private changed() {
    for (const l of this.listeners) l();
  }

  /** Opens, closes or replaces the WebSocket to match the session. */
  private sync() {
    if (this.stopped) return;
    const creds = this.session.credentials;
    const key = creds ? `${creds.host} ${creds.token}` : "";
    if (this.socket?.key === key || (!this.socket && !creds)) return;
    this.socket?.stop.abort();
    this.socket = null;
    this.instances.clear();
    this.here = undefined;
    this.changed();
    if (!creds) return;
    const stop = new AbortController();
    this.socket = { key, stop };
    void this.run(creds, stop.signal);
    // Look up "where I am" for the new pairing at once.
    this.hereWake?.abort();
  }

  /** Keeps a WebSocket open until signal aborts or the token is revoked. */
  private async run(creds: { host: string; token: string }, signal: AbortSignal) {
    let failures = 0;
    while (!signal.aborted) {
      const ended = await this.connect(creds, signal, () => (failures = 0));
      if (signal.aborted) return;
      if (ended.revoked) {
        await this.session.forget(revokedReason);
        return;
      }
      const delay = reconnectDelaysMs[Math.min(failures, reconnectDelaysMs.length - 1)];
      failures++;
      await this.clock.sleep(delay, signal);
    }
  }

  /** One WebSocket, from opening it until it ends. */
  private connect(creds: { host: string; token: string }, signal: AbortSignal, heard: () => void): Promise<Ended> {
    return new Promise((resolve) => {
      const url = `${creds.host.replace(/^http/, "ws")}/api/v1/events`;
      const ws = new WebSocket(url, { headers: { Authorization: `Bearer ${creds.token}` } });
      let ended = false;
      const end = (revoked: boolean) => {
        if (ended) return;
        ended = true;
        signal.removeEventListener("abort", abort);
        if (this.open) {
          this.open = false;
          this.changed();
        }
        resolve({ revoked });
      };
      const abort = () => {
        ws.terminate();
        end(false);
      };
      signal.addEventListener("abort", abort, { once: true });

      ws.on("unexpected-response", (_req, res) => {
        // The upgrade was refused as a request would be: 401 is a revoked
        // token; anything else (409 Companion Apps off, a proxy's 502) is
        // worth trying again.
        ws.terminate();
        end(res.statusCode === 401);
      });
      ws.on("error", () => {
        // A close follows, or the upgrade failed: either way it is over.
        end(false);
      });
      ws.on("close", (code) => end(code === revokedClose));
      ws.on("message", (data) => {
        if (ended) return;
        let event: { type?: unknown; instances?: unknown; instance?: unknown; id?: unknown };
        try {
          event = JSON.parse(String(data));
        } catch {
          return;
        }
        this.receive(event, heard);
      });
    });
  }

  private receive(event: { type?: unknown; instances?: unknown; instance?: unknown; id?: unknown }, heard: () => void) {
    switch (event.type) {
      case "instances":
        heard();
        this.instances.clear();
        for (const raw of Array.isArray(event.instances) ? event.instances : []) {
          const status = instanceStatus(raw);
          this.instances.set(status.id, status);
        }
        this.open = true;
        this.changed();
        return;
      case "instance":
        this.update(instanceStatus(event.instance));
        return;
      case "instanceRemoved":
        this.instances.delete(Number(event.id));
        this.changed();
        return;
    }
  }
}
