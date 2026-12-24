// DeviceHub: one Durable Object per camera (keyed by deviceId). It holds the camera's live
// WebSocket link (INTERFACES.md §6) and brokers "wake" commands:
//   - camera connects (while awake) via GET /v1/link  -> routed here as /accept
//   - the camera's Wi-Fi chip connects via GET /v1/chip/:id -> routed here as /chip. It stays
//     connected while the camera sleeps, and powers the camera on when told to (firmware/SLEEP.md)
//   - a client posts   POST /v1/devices/:id/wake      -> routed here as /wake
//   - a client posts   POST /v1/devices/:id/sound     -> routed here as /sound, for the speaker
//   - a client reads    GET /v1/devices/:id/link      -> routed here as /state
//   - while awake and asked to, the camera opens GET /v1/live/push -> /push and sends video and sound
//   - clients open     GET /v1/live/watch              -> /watch and get what the camera sends (§6a)
// If the camera is connected the wake is delivered at once; otherwise it is queued (bounded, with
// an expiry), the chip is told to wake the camera, and the queue is flushed when the camera next connects. Uses hibernatable WebSockets + the DO's
// SQLite-backed storage, so it runs on the free Workers plan.
import { Env } from "./types";
import { json, sha256Hex } from "./util";

interface Wake {
  id: string;
  reason: string;
  untilMs: number;
  exp: number; // epoch ms after which a queued wake is stale and dropped
}

const QUEUE_PREFIX = "q:";
const MAX_QUEUE = 20;
const QUEUE_TTL_MS = 10 * 60 * 1000; // deliver a queued wake within 10 minutes or drop it

const SOUND_WAIT_MS = 10_000; // the camera answers when the sound is over, in 5 s at most

const CHIP = "chip"; // socket tag
const CHIP_AUTH_MS = 15_000; // a chip socket that has not logged in by then is dropped
const MAX_CHIP_MSG = 4096;

// Nothing stored here is worth holding up the video for: without this, all outgoing messages wait until
// the storage confirms each write.
const LAZY = { allowUnconfirmed: true };
const CAM = "cam"; // socket tag: the camera's stream
const VIEWER = "viewer"; // socket tag
const VIDEO = 1; // first byte of a stream message; the second is 1 for a key frame
const MAX_STREAM_MSG = 768 * 1024;
const MAX_VIEWERS = 20;
const MAX_BEHIND = 120; // messages a viewer may have outstanding, about 6 s

// Kept on the socket itself, so it survives hibernation without storage writes.
interface ChipState {
  tokenHash: string;
  at: number;
  seen: number;
  authed: boolean;
}

export class DeviceHub implements DurableObject {
  // Kept in memory only: while a stream runs the object is not evicted.
  private sinceKey: ArrayBuffer[] = []; // the newest key frame and what followed, for new viewers
  private behind = new Map<WebSocket, { n: number; skip: boolean; hd: boolean }>();

  private sounds = new Map<string, (error: string) => void>(); // waiting for the camera's answer

  constructor(private state: DurableObjectState, private env: Env) {}

  async fetch(req: Request): Promise<Response> {
    const p = new URL(req.url).pathname;
    if (p === "/accept") return this.accept(req);
    if (p === "/chip") return this.acceptChip(req);
    if (p === "/settings") {
      for (const ws of this.live()) {
        try {
          ws.send('{"t":"settings"}'); // there are new ones: check in now
        } catch {
          // going away; it gets them at its next check-in
        }
      }
      return json({ ok: true });
    }
    if (p === "/wake") return this.wake(req);
    if (p === "/sound") return this.sound(req);
    if (p === "/state") return this.state_();
    if (p === "/push") return this.push(req);
    if (p === "/watch") return this.watch(req);
    return new Response("not found", { status: 404 });
  }

  private live(): WebSocket[] {
    return this.state.getWebSockets().filter((ws) => !this.state.getTags(ws).length);
  }

  // --- live video: the camera's messages go to every viewer as they are. ---

  private async push(req: Request): Promise<Response> {
    if (req.headers.get("Upgrade") !== "websocket") return new Response("expected websocket", { status: 426 });
    for (const old of this.state.getWebSockets(CAM)) this.drop(old);
    this.sinceKey = [];
    const pair = new WebSocketPair();
    this.state.acceptWebSocket(pair[1], [CAM]);
    this.tellViewers(pair[1]);
    return new Response(null, { status: 101, webSocket: pair[0] });
  }

  private async watch(req: Request): Promise<Response> {
    if (req.headers.get("Upgrade") !== "websocket") return new Response("expected websocket", { status: 426 });
    if (this.state.getWebSockets(VIEWER).length >= MAX_VIEWERS) return new Response("too many viewers", { status: 503 });
    const pair = new WebSocketPair();
    this.state.acceptWebSocket(pair[1], [VIEWER]);
    this.behind.set(pair[1], { n: this.sinceKey.length, skip: false, hd: new URL(req.url).searchParams.has("hd") });
    for (const m of this.sinceKey) pair[1].send(m); // a picture at once, not at the next key frame
    this.tellCamera();
    return new Response(null, { status: 101, webSocket: pair[0] });
  }

  // The camera sends video only while somebody watches.
  private tellCamera(gone?: WebSocket): void {
    for (const cam of this.state.getWebSockets(CAM)) this.tellViewers(cam, gone);
  }

  private tellViewers(cam: WebSocket, gone?: WebSocket): void {
    const viewers = this.state.getWebSockets(VIEWER).filter((ws) => ws !== gone && ws.readyState === WebSocket.OPEN);
    const n = viewers.length;
    const hd = viewers.some((ws) => this.behind.get(ws)?.hd); // one stream for all: the best anybody wants
    if (!n) this.sinceKey = [];
    try {
      cam.send(JSON.stringify({ t: "viewers", n, hd }));
    } catch {
      // the camera has gone; it is told again when it is back
    }
  }

  private camMessage(ws: WebSocket, message: string | ArrayBuffer): void {
    if (typeof message === "string") {
      ws.send('{"t":"pong"}');
      return;
    }
    if (message.byteLength < 7 || message.byteLength > MAX_STREAM_MSG) return this.drop(ws);
    const [kind, flags] = new Uint8Array(message, 0, 2);
    const viewers = this.state.getWebSockets(VIEWER);
    if (!viewers.length) return; // still on its way when the last one left; do not show it to the next
    const key = kind === VIDEO && flags === 1;
    if (kind === VIDEO) {
      if (key) this.sinceKey = [message];
      else if (this.sinceKey.length && this.sinceKey.length < MAX_BEHIND) this.sinceKey.push(message);
    }
    for (const v of viewers) {
      let b = this.behind.get(v);
      if (!b) this.behind.set(v, (b = { n: 0, skip: true, hd: false }));
      // A slow connection gets nothing until it has caught up, then goes on at a key frame.
      if (b.n > MAX_BEHIND) b.skip = true;
      else if (b.skip && key && b.n < MAX_BEHIND / 4) b.skip = false;
      if (b.skip) continue;
      try {
        v.send(message);
        b.n++;
      } catch {
        // closing; the close callback counts it out
      }
    }
  }

  // A viewer says now and then how many messages it has received since the last time, with an "h" if it
  // wants large pictures.
  private viewerMessage(ws: WebSocket, message: string | ArrayBuffer): void {
    const m = typeof message === "string" && /^(\d{1,6})(h?)$/.exec(message);
    if (!m) return this.drop(ws);
    const b = this.behind.get(ws) ?? { n: 0, skip: true, hd: false };
    this.behind.set(ws, b);
    b.n = Math.max(b.n - Number(m[1]), 0);
    if (b.hd !== !!m[2]) {
      b.hd = !!m[2];
      this.tellCamera();
    }
  }

  // True if it was a stream socket.
  private streamGone(ws: WebSocket): boolean {
    const tags = this.state.getTags(ws);
    if (tags.includes(VIEWER)) {
      this.behind.delete(ws);
      this.tellCamera(ws);
    }
    if (tags.includes(CAM)) this.sinceKey = [];
    return tags.includes(VIEWER) || tags.includes(CAM);
  }

  // --- the Wi-Fi chip's link. Its protocol is fixed by the vendor's firmware: it sends AUTH, wants
  // AUTH_RESPONSE with code 0, then sends KEEP_ALIVE; WAKE_UP makes it power the camera on. ---

  private async acceptChip(req: Request): Promise<Response> {
    const tokenHash = req.headers.get("x-chip-token-hash");
    if (!tokenHash || req.headers.get("Upgrade") !== "websocket") {
      return new Response("expected websocket", { status: 426 });
    }
    const now = Date.now();
    for (const ws of this.state.getWebSockets(CHIP)) {
      const c = ws.deserializeAttachment() as ChipState;
      if (!c.authed && now - c.at > CHIP_AUTH_MS) this.drop(ws);
    }
    const pair = new WebSocketPair();
    this.state.acceptWebSocket(pair[1], [CHIP]);
    pair[1].serializeAttachment({ tokenHash, at: now, seen: now, authed: false } satisfies ChipState);
    return new Response(null, { status: 101, webSocket: pair[0] });
  }

  private async chipMessage(ws: WebSocket, c: ChipState, message: string | ArrayBuffer): Promise<void> {
    if (typeof message !== "string" || message.length > MAX_CHIP_MSG) return this.drop(ws);
    let m: { method?: unknown; accessToken?: unknown };
    try {
      m = JSON.parse(message) ?? {};
    } catch {
      return this.drop(ws);
    }
    if (m.method === "AUTH") {
      // Comparing hashes: how long it takes says nothing useful about the token.
      if ((await sha256Hex(String(m.accessToken ?? ""))) !== c.tokenHash) return this.drop(ws);
      for (const old of this.state.getWebSockets(CHIP)) {
        if (old !== ws && (old.deserializeAttachment() as ChipState).authed) this.drop(old);
      }
      c.authed = true;
      ws.send(JSON.stringify({ method: "AUTH_RESPONSE", code: 0 }));
      // Asked for while the chip was reconnecting, for example after a deploy, which cuts its connection.
      const q = await this.state.storage.list<Wake>({ prefix: QUEUE_PREFIX });
      if ([...q.values()].some((w) => w.exp > Date.now())) ws.send(JSON.stringify({ method: "WAKE_UP" }));
    } else if (!c.authed) {
      return this.drop(ws);
    }
    c.seen = Date.now();
    ws.serializeAttachment(c);
  }

  private drop(ws: WebSocket): void {
    try {
      ws.close(1008);
    } catch {
      // already closed
    }
  }

  private chips(): WebSocket[] {
    return this.state
      .getWebSockets(CHIP)
      .filter((ws) => ws.readyState === WebSocket.OPEN && (ws.deserializeAttachment() as ChipState).authed);
  }

  // wakeChip asks the chip to power the camera on. True only means that the message was sent.
  private wakeChip(): boolean {
    let sent = false;
    for (const ws of this.chips()) {
      try {
        ws.send(JSON.stringify({ method: "WAKE_UP" }));
        sent = true;
      } catch {
        // socket going away
      }
    }
    return sent;
  }

  private async accept(req: Request): Promise<Response> {
    if (req.headers.get("Upgrade") !== "websocket") {
      return new Response("expected websocket", { status: 426 });
    }
    const pair = new WebSocketPair();
    const client = pair[0];
    const server = pair[1];
    this.state.acceptWebSocket(server);
    await this.state.storage.put("connectedAt", Date.now(), LAZY);
    await this.flush(server);
    return new Response(null, { status: 101, webSocket: client });
  }

  // flush delivers queued, non-expired wakes to a socket, then clears the queue.
  private async flush(ws: WebSocket): Promise<void> {
    const now = Date.now();
    const q = await this.state.storage.list<Wake>({ prefix: QUEUE_PREFIX });
    const drop: string[] = [];
    for (const [key, w] of q) {
      drop.push(key);
      if (w.exp > now) this.trySend(ws, w);
    }
    if (drop.length) await this.state.storage.delete(drop, LAZY);
  }

  private trySend(ws: WebSocket, w: Wake): boolean {
    try {
      ws.send(JSON.stringify({ t: "wake", id: w.id, reason: w.reason, untilMs: w.untilMs }));
      return true;
    } catch {
      return false;
    }
  }

  private async wake(req: Request): Promise<Response> {
    const body = (await req.json().catch(() => ({}))) as { reason?: string; ttlS?: number; id?: string };
    const w: Wake = {
      id: body.id || crypto.randomUUID(),
      reason: String(body.reason || "watch").slice(0, 32),
      untilMs: Math.min(Math.max(Number(body.ttlS ?? 120), 10), 900) * 1000,
      exp: Date.now() + QUEUE_TTL_MS,
    };
    const live = this.live();
    if (live.length && live.some((ws) => this.trySend(ws, w))) {
      return json({ deviceConnected: true, delivered: true, queued: false, waking: false, id: w.id });
    }
    await this.state.storage.put(QUEUE_PREFIX + Date.now().toString().padStart(14, "0") + ":" + w.id, w, LAZY);
    await this.trim();
    const waking = this.wakeChip(); // after queueing, so the camera finds the wake when it connects
    return json({ deviceConnected: false, delivered: false, queued: true, waking, id: w.id });
  }

  // Plays a sound now or not at all: later, nobody would expect it.
  private async sound(req: Request): Promise<Response> {
    const { sound, volume } = (await req.json()) as { sound: string; volume: string };
    const id = crypto.randomUUID();
    let sent = false;
    for (const ws of this.live()) {
      try {
        ws.send(JSON.stringify({ t: "play", id, sound, volume }));
        sent = true;
      } catch {
        // socket going away
      }
    }
    if (!sent) return json({ error: "asleep" }, 409);
    const error = await new Promise<string>((done) => {
      const timer = setTimeout(() => done("no_answer"), SOUND_WAIT_MS); // also from an older program
      this.sounds.set(id, (e) => {
        clearTimeout(timer);
        done(e);
      });
    });
    this.sounds.delete(id);
    if (!error) return json({ ok: true });
    return json({ error }, error === "busy" ? 409 : error === "no_answer" ? 504 : 502);
  }

  private async trim(): Promise<void> {
    const keys = [...(await this.state.storage.list({ prefix: QUEUE_PREFIX })).keys()];
    if (keys.length > MAX_QUEUE) await this.state.storage.delete(keys.slice(0, keys.length - MAX_QUEUE), LAZY);
  }

  private async state_(): Promise<Response> {
    const [connectedAt, disconnectedAt, lastSeen, hello] = await Promise.all([
      this.state.storage.get<number>("connectedAt"),
      this.state.storage.get<number>("disconnectedAt"),
      this.state.storage.get<number>("lastSeen"),
      this.state.storage.get<{ fw: string; uptimeS: number; at: number }>("hello"),
    ]);
    const q = await this.state.storage.list({ prefix: QUEUE_PREFIX });
    const chips = this.chips();
    return json({
      connected: this.live().length > 0,
      wakeable: chips.length > 0,
      chipSeenMs: chips.length ? Math.max(...chips.map((ws) => (ws.deserializeAttachment() as ChipState).seen)) : null,
      connectedAtMs: connectedAt ?? null,
      disconnectedAtMs: disconnectedAt ?? null,
      lastSeenMs: lastSeen ?? null,
      queued: q.size,
      fw: hello?.fw ?? null,
    });
  }

  // --- hibernatable WebSocket callbacks ---

  async webSocketMessage(ws: WebSocket, message: string | ArrayBuffer): Promise<void> {
    const chip = ws.deserializeAttachment() as ChipState | null; // only chip sockets have one
    if (chip) return this.chipMessage(ws, chip, message);
    const tags = this.state.getTags(ws);
    if (tags.includes(CAM)) return this.camMessage(ws, message);
    if (tags.includes(VIEWER)) return this.viewerMessage(ws, message);
    await this.state.storage.put("lastSeen", Date.now(), LAZY);
    if (typeof message !== "string") return;
    let m: { t?: string; fw?: unknown; uptimeS?: unknown; id?: unknown; error?: unknown };
    try {
      m = JSON.parse(message);
    } catch {
      return;
    }
    if (m.t === "hello") {
      await this.state.storage.put("hello", { fw: String(m.fw ?? ""), uptimeS: Number(m.uptimeS ?? 0), at: Date.now() }, LAZY);
      await this.flush(ws); // in case a wake queued between accept() and hello
    } else if (m.t === "played") {
      const e = m.error;
      this.sounds.get(String(m.id))?.(!e ? "" : e === "busy" || e === "unknown" ? e : "failed");
    } else if (m.t === "ping") {
      try {
        ws.send(JSON.stringify({ t: "pong" }));
      } catch {
        // socket going away; the close callback will record it
      }
    }
  }

  async webSocketClose(ws: WebSocket, code: number, _reason: string, _clean: boolean): Promise<void> {
    if (!this.streamGone(ws) && !ws.deserializeAttachment()) await this.state.storage.put("disconnectedAt", Date.now(), LAZY);
    try {
      ws.close(code < 1000 || code > 4999 ? 1000 : code);
    } catch {
      // already closed
    }
  }

  async webSocketError(ws: WebSocket): Promise<void> {
    if (!this.streamGone(ws) && !ws.deserializeAttachment()) await this.state.storage.put("disconnectedAt", Date.now(), LAZY);
  }
}
