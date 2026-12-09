// The plugin's standing with its Host: the Host URL and token kept in the
// app's global settings, pairing to get a token, and forgetting it when the
// Host says it was revoked (401). Every action calls the Host through
// Session.call, so a 401 anywhere asks the User to pair again everywhere.
import { allScopes, ApiClient, ApiError, hostUrl } from "./api";
import type { Clock } from "./clock";
import type { PairingView } from "./inspector-protocol";
import type { StreamDeck } from "./streamdeck";

/** The name the Host lists the plugin under in My apps. */
export const appName = "Stream Deck";

/** Thrown by Session.call while there is no token. */
export class NotPaired extends Error {
  constructor(message = "Pair the plugin with your Host first: open any acoustic-bot key's settings.") {
    super(message);
    this.name = "NotPaired";
  }
}

export const revokedReason = "The Host no longer accepts this plugin's token. Pair again.";

type Stored = { host: string; token: string | null };

export type SessionOptions = { clock: Clock; fetch?: typeof fetch };

export class Session {
  private stored: Stored = { host: "", token: null };
  private view: PairingView = { state: "unpaired", host: "", reason: null };
  private readonly listeners = new Set<() => void>();
  /** Cancels the pairing under way, if any. */
  private pairing: AbortController | null = null;

  constructor(
    private readonly deck: StreamDeck,
    private readonly opts: SessionOptions,
  ) {}

  /** Reads the Host and token from the global settings. */
  async load() {
    const g = await this.deck.getGlobalSettings();
    const host = typeof g.host === "string" ? g.host : "";
    const token = typeof g.token === "string" && g.token ? g.token : null;
    this.stored = { host, token };
    this.view = token ? { state: "paired", host } : { state: "unpaired", host, reason: null };
    this.changed();
  }

  get pairingView(): PairingView {
    return this.view;
  }

  /** The Host and token while paired, for the events WebSocket; else null. */
  get credentials(): { host: string; token: string } | null {
    const { host, token } = this.stored;
    return token ? { host, token } : null;
  }

  /** Calls listener whenever the pairing view changes. Returns an unsubscribe. */
  onChange(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  /**
   * Calls the Host with the token. Throws NotPaired without one, and on a
   * 401 forgets the token, asks the User to pair again and throws NotPaired
   * with that reason. Other ApiErrors pass through.
   */
  async call<T>(fn: (api: ApiClient) => Promise<T>): Promise<T> {
    const { host, token } = this.stored;
    if (!token) {
      const revoked = this.view.state === "unpaired" && this.view.reason === revokedReason;
      throw new NotPaired(revoked ? revokedReason : undefined);
    }
    try {
      return await fn(new ApiClient(host, token, this.opts.fetch));
    } catch (e) {
      if (e instanceof ApiError && e.status === 401 && this.stored.token === token) {
        await this.forget(revokedReason);
      }
      if (e instanceof ApiError && e.status === 401) throw new NotPaired(revokedReason);
      throw e;
    }
  }

  /** Forgets the token, keeping the Host URL to pair with again. */
  async forget(reason: string | null = null) {
    this.pairing?.abort();
    this.stored = { host: this.stored.host, token: null };
    await this.deck.setGlobalSettings({ host: this.stored.host });
    this.show({ state: "unpaired", host: this.stored.host, reason });
  }

  /**
   * Pairs with the Host the User typed: asks for a device code, shows its
   * link and user code, asks the app to open the link, and polls until the
   * User decides. A new pair() cancels the one under way.
   */
  async pair(typed: string) {
    this.pairing?.abort();
    const abort = new AbortController();
    this.pairing = abort;
    const { signal } = abort;

    let host: string;
    try {
      host = hostUrl(typed);
    } catch (e) {
      this.show({ state: "unpaired", host: typed.trim(), reason: (e as Error).message });
      return;
    }
    this.show({ state: "asking", host });
    const api = new ApiClient(host, null, this.opts.fetch);
    try {
      const code = await api.requestDeviceCode(appName, allScopes);
      if (signal.aborted) return;
      this.show({ state: "waiting", host, userCode: code.userCode, verificationUrl: code.verificationUrl });
      // The link and code show in the inspector whether or not this works.
      await this.deck.openUrl(code.verificationUrl).catch(() => undefined);

      const clock = this.opts.clock;
      const expires = clock.now() + code.expiresIn * 1000;
      let interval = code.interval;
      while (clock.now() < expires) {
        await clock.sleep(interval * 1000, signal);
        if (signal.aborted) return;
        let poll;
        try {
          poll = await api.pollDeviceCode(code.deviceCode);
        } catch (e) {
          // A Host that is briefly away is polled again; a refusal ends it.
          if (e instanceof ApiError && e.status === 0) continue;
          throw e;
        }
        if (signal.aborted) return;
        switch (poll.status) {
          case "pending":
          case "slow_down":
            interval = poll.interval;
            continue;
          case "approved":
            this.stored = { host, token: poll.token };
            await this.deck.setGlobalSettings({ host, token: poll.token });
            this.show({ state: "paired", host });
            return;
          case "denied":
            this.show({ state: "unpaired", host, reason: "Pairing was denied in the web UI." });
            return;
          case "expired":
            break;
        }
        break;
      }
      this.show({ state: "unpaired", host, reason: "The code expired before it was approved. Pair again." });
    } catch (e) {
      if (signal.aborted) return;
      this.show({ state: "unpaired", host, reason: (e as Error).message });
    } finally {
      if (this.pairing === abort) this.pairing = null;
    }
  }

  private show(view: PairingView) {
    this.view = view;
    this.changed();
  }

  private changed() {
    for (const l of this.listeners) l();
  }
}
