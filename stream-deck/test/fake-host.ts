// A fake acoustic-bot Host: the part of /api/v1 the plugin calls, served over
// real HTTP on 127.0.0.1, answering as docs/companion-app-api.md says. Tests
// set what it answers and read what it was asked.
import { createServer, type IncomingMessage, type Server, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";

export type Asked = { method: string; path: string; token: string | null; body: unknown };
export type Answer = { status: number; error: string; retryAfter?: number };

export const revokedMessage = "The token is unknown or was revoked. Authorise the app again.";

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
  instances = [
    { id: 1, name: "Lounge" },
    { id: 2, name: "Gaming" },
  ];
  /** Where "where I am" finds the User, or null when in no such channel. */
  whereIAm: number | null = 1;
  /** Set to refuse the next calls of a route ("METHOD /path" with ids as {id}). */
  readonly refuse = new Map<string, Answer>();

  private polls = 0;

  private constructor(
    private readonly server: Server,
    readonly url: string,
  ) {}

  static async start(): Promise<FakeHost> {
    const started: { host?: FakeHost } = {};
    const server = createServer((req, res) => void started.host?.serve(req, res));
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
    const { port } = server.address() as AddressInfo;
    started.host = new FakeHost(server, `http://127.0.0.1:${port}`);
    return started.host;
  }

  close(): Promise<void> {
    return new Promise((resolve) => this.server.close(() => resolve()));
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
    const path = new URL(req.url ?? "/", this.url).pathname;
    const auth = req.headers.authorization ?? "";
    const token = auth.startsWith("Bearer ") ? auth.slice("Bearer ".length) : null;
    const body = raw ? JSON.parse(raw) : null;
    this.asked.push({ method: req.method ?? "", path, token, body });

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
      return send(refusal.status, { error: refusal.error }, headers);
    }
    switch (route) {
      case "GET /api/v1/sounds":
        return send(200, this.sounds.map((s) => ({ ...s, durationMs: 1200, volume: null, addedBy: null })));
      case "GET /api/v1/instances":
        return send(200, this.instances.map((i) => ({ ...i, connected: true, permissions: [] })));
      case "POST /api/v1/sounds/{id}/play": {
        const id = body?.instance ?? this.whereIAm;
        if (id === null) return send(409, { error: "You aren't in a channel with an Instance you may use." });
        const instance = this.instances.find((i) => i.id === id);
        return send(200, { ...instance, connected: true, permissions: [] });
      }
    }
    send(404, { error: "Not found." });
  }
}
