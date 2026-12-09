// A fake acoustic-bot Host: the part of /api/v1 the plugin calls, served over
// real HTTP on 127.0.0.1, answering as docs/companion-app-api.md says. Tests
// set what it answers and read what it was asked. It also serves the events
// WebSocket (GET /api/v1/events), on which tests send what they like.
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import type { Duplex } from "node:stream";
import { WebSocketServer, type WebSocket } from "ws";

/** A request; query is its search string without the "?", "" for none. */
export type Asked = { method: string; path: string; query: string; token: string | null; body: unknown };
export type Answer = { status: number; error: string; code?: string; retryAfter?: number };

/** An Instance of the fake Host, with what it plays. */
export type FakeInstance = {
  id: number;
  name: string;
  volume: number;
  paused: boolean;
  playing: { title: string; artist: string } | null;
};

export const revokedMessage = "The token is unknown or was revoked. Authorise the app again.";
export const notWhereIAm = "You aren't in a channel with an Instance you may use.";

/** The Instance as GET /api/v1/instances/{id} and the WebSocket show it (cut short). */
export function instanceInfo(i: FakeInstance) {
  return {
    id: i.id,
    name: i.name,
    connected: true,
    volume: i.volume,
    status: {
      state: "connected",
      playing: i.playing && { id: 7, ...i.playing, station: false, stream: false },
      queue: [],
      paused: i.paused,
      sound: null,
    },
    permissions: ["playback.control"],
  };
}

export class FakeHost {
  /** Every request, oldest first. */
  readonly asked: Asked[] = [];
  /** The token pairing hands out and every other call accepts. */
  token = "acb_fake-token";
  userCode = "BCDF-GHJK";
  deviceCode = "secret-device-code";
  interval = 5;
  /** How many polls answer "pending" before the pairing is decided. */
  pendingPolls = 1;
  /** How the pairing is decided. */
  decision: "approved" | "denied" | "expired" = "approved";
  /** Polls answered "slow_down" (with this interval) before anything else. */
  slowDowns: number[] = [];
  sounds = [
    { id: 1, name: "Airhorn" },
    { id: 2, name: "Rimshot" },
  ];
  instances: FakeInstance[] = [
    { id: 1, name: "Lounge", volume: 50, paused: false, playing: { title: "Song", artist: "Band" } },
    { id: 2, name: "Gaming", volume: 30, paused: false, playing: null },
  ];
  /** How many events WebSockets were opened, refused ones not counted. */
  eventsOpened = 0;
  /** Set to refuse the events WebSocket's upgrade with this answer. */
  refuseEvents: Answer | null = null;
  /** Where "where I am" finds the User, or null when in no such channel. */
  whereIAm: number | null = 1;
  /**
   * Where "where I am" finds the User for ?for=control, when the User may
   * control playback elsewhere than they may read it; undefined for the same.
   */
  controlWhereIAm: number | null | undefined = undefined;
  /** Set to refuse the next calls of a route ("METHOD /path" with ids as {id}). */
  readonly refuse = new Map<string, Answer>();

  private polls = 0;
  private readonly wss = new WebSocketServer({ noServer: true });

  private constructor(
    private readonly server: Server,
    readonly url: string,
  ) {}

  static async start(): Promise<FakeHost> {
    const started: { host?: FakeHost } = {};
    const server = createServer((req, res) => void started.host?.serve(req, res));
    server.on("upgrade", (req, socket, head) => started.host?.upgrade(req, socket, head));
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
    const { port } = server.address() as AddressInfo;
    started.host = new FakeHost(server, `http://127.0.0.1:${port}`);
    return started.host;
  }

  close(): Promise<void> {
    for (const ws of this.wss.clients) ws.terminate();
    this.server.closeAllConnections();
    return new Promise((resolve) => this.server.close(() => resolve()));
  }

  /** The events WebSockets open now. */
  get sockets(): WebSocket[] {
    return [...this.wss.clients];
  }

  /** Sends an event to every open events WebSocket. */
  send(event: unknown) {
    for (const ws of this.wss.clients) ws.send(JSON.stringify(event));
  }

  /** Tells every open events WebSocket that the Instance changed. */
  changed(instance: FakeInstance) {
    this.send({ type: "instance", instance: instanceInfo(instance) });
  }

  /** Closes every events WebSocket, with a close code, or drops it without one. */
  dropEvents(code?: number, reason = "") {
    for (const ws of this.wss.clients) {
      if (code === undefined) ws.terminate();
      else ws.close(code, reason);
    }
  }

  private instance(id: number): FakeInstance | undefined {
    return this.instances.find((i) => i.id === id);
  }

  private upgrade(req: IncomingMessage, socket: Duplex, head: Buffer) {
    const refuse = (status: number, error: string) => {
      const body = JSON.stringify({ error });
      socket.end(`HTTP/1.1 ${status} Refused\r\nContent-Type: application/json\r\nContent-Length: ${body.length}\r\n\r\n${body}`);
    };
    if (new URL(req.url ?? "/", this.url).pathname !== "/api/v1/events") return refuse(404, "Not found.");
    if (req.headers.authorization !== `Bearer ${this.token}`) return refuse(401, revokedMessage);
    if (this.refuseEvents) return refuse(this.refuseEvents.status, this.refuseEvents.error);
    this.wss.handleUpgrade(req, socket, head, (ws) => {
      this.eventsOpened++;
      this.wss.emit("connection", ws, req);
      ws.send(JSON.stringify({ type: "instances", instances: this.instances.map(instanceInfo) }));
    });
  }

  /** The requests to a route ("METHOD /path"), oldest first. */
  requests(route: string): Asked[] {
    return this.asked.filter((a) => `${a.method} ${a.path}` === route);
  }

  /** The path the web UI's pairing page has for the user code. */
  get verificationUrl(): string {
    return `${this.url}/pair?code=${this.userCode}`;
  }

  private async serve(req: IncomingMessage, res: ServerResponse) {
    let raw = "";
    for await (const chunk of req) raw += chunk;
    const url = new URL(req.url ?? "/", this.url);
    const path = url.pathname;
    const auth = req.headers.authorization ?? "";
    const token = auth.startsWith("Bearer ") ? auth.slice("Bearer ".length) : null;
    const body = raw ? JSON.parse(raw) : null;
    this.asked.push({ method: req.method ?? "", path, query: url.search.slice(1), token, body });

    const send = (status: number, value: unknown, headers: Record<string, string> = {}) => {
      res.writeHead(status, { "Content-Type": "application/json", ...headers });
      res.end(JSON.stringify(value));
    };
    const route = `${req.method} ${path.replace(/\/\d+(?=\/|$)/g, "/{id}")}`;

    if (route === "POST /api/v1/apps/device-codes") {
      this.polls = 0;
      return send(200, {
        deviceCode: this.deviceCode,
        userCode: this.userCode,
        verificationUrl: this.verificationUrl,
        expiresIn: 600,
        interval: this.interval,
      });
    }
    if (route === "POST /api/v1/apps/device-codes/token") {
      if (body?.deviceCode !== this.deviceCode) return send(200, { status: "expired" });
      const slow = this.slowDowns.shift();
      if (slow !== undefined) {
        this.interval = slow;
        return send(200, { status: "slow_down", interval: slow });
      }
      if (this.polls++ < this.pendingPolls) return send(200, { status: "pending", interval: this.interval });
      if (this.decision === "approved") {
        this.deviceCode = "spent";
        return send(200, { status: "approved", token: this.token });
      }
      return send(200, { status: this.decision });
    }

    if (token !== this.token) return send(401, { error: revokedMessage });
    const refusal = this.refuse.get(route);
    if (refusal) {
      const headers: Record<string, string> = {};
      if (refusal.retryAfter !== undefined) headers["Retry-After"] = String(refusal.retryAfter);
      return send(refusal.status, { error: refusal.error, code: refusal.code }, headers);
    }
    switch (route) {
      case "GET /api/v1/sounds":
        return send(200, this.sounds.map((s) => ({ ...s, durationMs: 1200, volume: null, addedBy: null })));
      case "GET /api/v1/instances":
        return send(200, this.instances.map(instanceInfo));
      case "GET /api/v1/instances/where-i-am":
      case "POST /api/v1/sounds/{id}/play":
      case "POST /api/v1/sounds/stop": {
        const purpose = url.searchParams.get("for") ?? "read";
        if (route.startsWith("GET") && purpose !== "read" && purpose !== "control") {
          return send(400, { error: 'Set for to "read" or "control".' });
        }
        const here = purpose === "control" && this.controlWhereIAm !== undefined ? this.controlWhereIAm : this.whereIAm;
        const id = route.startsWith("GET") ? here : (body?.instance ?? this.whereIAm);
        if (id === null) return send(409, { error: notWhereIAm, code: "not-where-i-am" });
        const instance = this.instance(id);
        return instance ? send(200, instanceInfo(instance)) : send(404, { error: "No such Instance." });
      }
    }
    const instance = this.instance(Number(path.split("/")[4]));
    if (!instance) return send(404, { error: "Not found." });
    const answer = () => {
      this.changed(instance);
      send(200, instanceInfo(instance));
    };
    switch (route) {
      case "GET /api/v1/instances/{id}":
        return send(200, instanceInfo(instance));
      case "POST /api/v1/instances/{id}/pause":
        if (!instance.playing) return send(409, { error: "Nothing is playing.", code: "nothing-playing" });
        instance.paused = true;
        return answer();
      case "POST /api/v1/instances/{id}/resume":
        if (!instance.paused) return send(409, { error: "Nothing is paused.", code: "nothing-paused" });
        instance.paused = false;
        return answer();
      case "POST /api/v1/instances/{id}/next":
        instance.playing = null;
        instance.paused = false;
        return answer();
      case "POST /api/v1/instances/{id}/volume":
        if (typeof body?.volume !== "number" || body.volume < 0 || body.volume > 100) {
          return send(400, { error: "The volume is 0 to 100." });
        }
        instance.volume = body.volume;
        return answer();
    }
    send(404, { error: "Not found." });
  }
}
