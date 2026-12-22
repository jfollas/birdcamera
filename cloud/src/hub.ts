// DeviceHub: one Durable Object per camera (keyed by deviceId). It holds the camera's live
// WebSocket link (INTERFACES.md §6) and brokers "wake" commands:
//   - camera connects (while awake) via GET /v1/link  -> routed here as /accept
//   - a client posts   POST /v1/devices/:id/wake      -> routed here as /wake
//   - a client reads    GET /v1/devices/:id/link      -> routed here as /state
// If the camera is connected the wake is delivered at once; otherwise it is queued (bounded, with
// an expiry) and flushed when the camera next connects. Uses hibernatable WebSockets + the DO's
// SQLite-backed storage, so it runs on the free Workers plan.
import { Env } from "./types";
import { json } from "./util";

interface Wake {
  id: string;
  reason: string;
  untilMs: number;
  exp: number; // epoch ms after which a queued wake is stale and dropped
}

const QUEUE_PREFIX = "q:";
const MAX_QUEUE = 20;
const QUEUE_TTL_MS = 10 * 60 * 1000; // deliver a queued wake within 10 minutes or drop it

export class DeviceHub implements DurableObject {
  constructor(private state: DurableObjectState, private env: Env) {}

  async fetch(req: Request): Promise<Response> {
    const p = new URL(req.url).pathname;
    if (p === "/accept") return this.accept(req);
    if (p === "/wake") return this.wake(req);
    if (p === "/state") return this.state_();
    return new Response("not found", { status: 404 });
  }

  private live(): WebSocket[] {
    return this.state.getWebSockets();
  }

  private async accept(req: Request): Promise<Response> {
    if (req.headers.get("Upgrade") !== "websocket") {
      return new Response("expected websocket", { status: 426 });
    }
    const pair = new WebSocketPair();
    const client = pair[0];
    const server = pair[1];
    this.state.acceptWebSocket(server);
    await this.state.storage.put("connectedAt", Date.now());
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
    if (drop.length) await this.state.storage.delete(drop);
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
      return json({ deviceConnected: true, delivered: true, queued: false, id: w.id });
    }
    await this.state.storage.put(QUEUE_PREFIX + Date.now().toString().padStart(14, "0") + ":" + w.id, w);
    await this.trim();
    return json({ deviceConnected: false, delivered: false, queued: true, id: w.id });
  }

  private async trim(): Promise<void> {
    const keys = [...(await this.state.storage.list({ prefix: QUEUE_PREFIX })).keys()];
    if (keys.length > MAX_QUEUE) await this.state.storage.delete(keys.slice(0, keys.length - MAX_QUEUE));
  }

  private async state_(): Promise<Response> {
    const [connectedAt, disconnectedAt, lastSeen, hello] = await Promise.all([
      this.state.storage.get<number>("connectedAt"),
      this.state.storage.get<number>("disconnectedAt"),
      this.state.storage.get<number>("lastSeen"),
      this.state.storage.get<{ fw: string; uptimeS: number; at: number }>("hello"),
    ]);
    const q = await this.state.storage.list({ prefix: QUEUE_PREFIX });
    return json({
      connected: this.live().length > 0,
      connectedAtMs: connectedAt ?? null,
      disconnectedAtMs: disconnectedAt ?? null,
      lastSeenMs: lastSeen ?? null,
      queued: q.size,
      fw: hello?.fw ?? null,
    });
  }

  // --- hibernatable WebSocket callbacks ---

  async webSocketMessage(ws: WebSocket, message: string | ArrayBuffer): Promise<void> {
    await this.state.storage.put("lastSeen", Date.now());
    if (typeof message !== "string") return;
    let m: { t?: string; fw?: unknown; uptimeS?: unknown };
    try {
      m = JSON.parse(message);
    } catch {
      return;
    }
    if (m.t === "hello") {
      await this.state.storage.put("hello", { fw: String(m.fw ?? ""), uptimeS: Number(m.uptimeS ?? 0), at: Date.now() });
      await this.flush(ws); // in case a wake queued between accept() and hello
    } else if (m.t === "ping") {
      try {
        ws.send(JSON.stringify({ t: "pong" }));
      } catch {
        // socket going away; the close callback will record it
      }
    }
  }

  async webSocketClose(ws: WebSocket, code: number, _reason: string, _clean: boolean): Promise<void> {
    await this.state.storage.put("disconnectedAt", Date.now());
    try {
      ws.close(code < 1000 || code > 4999 ? 1000 : code);
    } catch {
      // already closed
    }
  }

  async webSocketError(_ws: WebSocket): Promise<void> {
    await this.state.storage.put("disconnectedAt", Date.now());
  }
}
