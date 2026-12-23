// Device-facing routes (INTERFACES.md §4, firmware-facing). Auth = device bearer token.
import { Env, EventInput, SCHEMA_VERSION, IdOutcome } from "./types";
import { deviceAuth } from "./auth";
import { HttpError, json, match, matchRest, nowIso } from "./util";
import { developFull, generateThumb, makeFullKey, makeThumbKey } from "./storage";
import { syncSettings } from "./settings";
import { alertVisit } from "./alerts";
import { waitUntil } from "cloudflare:workers";
import { processJob } from "./id";

/** Returns a Response if this request is an ingest route, else null (not ours). */
export async function handleIngest(req: Request, env: Env, url: URL): Promise<Response | null> {
  const p = url.pathname;
  const method = req.method;

  if (method === "POST" && p === "/v1/events") return postEvent(req, env, url);
  if (method === "PUT" && p.startsWith("/v1/upload/")) return putUpload(req, env, url);
  {
    const m = match("/v1/events/:id/complete", p);
    if (method === "POST" && m) return completeEvent(req, env, m.id);
  }
  if (method === "GET" && p === "/v1/config") return getConfig(req, env);
  if (method === "POST" && p === "/v1/heartbeat") return heartbeat(req, env);
  if (method === "GET" && p === "/v1/link") return deviceLink(req, env, "/accept");
  {
    const m = match("/v1/chip/:id", p);
    if (method === "GET" && m) return chipLink(req, env, m.id);
  }
  if (method === "GET" && p === "/v1/live/push") return deviceLink(req, env, "/push");
  if (method === "PUT" && p === "/v1/live") return putLiveFrame(req, env);
  return null;
}

const MAX_LIVE_FRAME = 512 * 1024; // a 640x360 JPEG is a few tens of KB; cap a runaway

/**
 * The camera pushes a near-live snapshot here (~1 fps) while a wake window is open (INTERFACES
 * §6a). Latest-wins: it overwrites one R2 object per device, whose upload time tells the client
 * the frame's age. Not an event — nothing is kept in D1.
 */
async function putLiveFrame(req: Request, env: Env): Promise<Response> {
  const { deviceId } = await deviceAuth(req, env);
  const body = await req.arrayBuffer();
  if (body.byteLength < 2 || body.byteLength > MAX_LIVE_FRAME) throw new HttpError(413, "bad_live_frame");
  await env.BUCKET.put(`${deviceId}/live/latest.jpg`, body, {
    httpMetadata: { contentType: "image/jpeg" },
  });
  return json({ ok: true, bytes: body.byteLength });
}

/**
 * The camera's WebSockets: the link for wakes (INTERFACES.md §6) and the live stream (§6a).
 * Authenticated by the device token, then handed to the per-camera DeviceHub Durable Object.
 */
async function deviceLink(req: Request, env: Env, to: "/accept" | "/push"): Promise<Response> {
  const { deviceId } = await deviceAuth(req, env);
  if (req.headers.get("Upgrade") !== "websocket") throw new HttpError(426, "expected_websocket");
  const url = new URL(req.url);
  url.pathname = to;
  const stub = env.DEVICE_HUB.get(env.DEVICE_HUB.idFromName(deviceId));
  return stub.fetch(new Request(url, req)); // forwards the Upgrade + the WebSocket to the DO
}

/**
 * The Wi-Fi chip's own link, held while the camera sleeps. The chip cannot send our bearer header; it
 * logs in with its first message, which DeviceHub checks. Its token arrives unencrypted (plain ws), so
 * it is a separate one, good only for this, kept in STATE as chip:<deviceId> = SHA-256 hex.
 */
async function chipLink(req: Request, env: Env, deviceId: string): Promise<Response> {
  if (req.headers.get("Upgrade") !== "websocket") throw new HttpError(426, "expected_websocket");
  const hash = await env.STATE.get(`chip:${deviceId}`);
  if (!hash) throw new HttpError(404, "not_found"); // also keeps strangers from creating hubs
  const headers = new Headers(req.headers);
  headers.set("x-chip-token-hash", hash);
  const stub = env.DEVICE_HUB.get(env.DEVICE_HUB.idFromName(deviceId));
  return stub.fetch(new Request("https://hub/chip", { headers }));
}

function assertOwns(deviceId: string, key: string) {
  if (!key || !key.startsWith(deviceId + "/")) throw new HttpError(403, "key_not_owned");
}

async function postEvent(req: Request, env: Env, url: URL): Promise<Response> {
  const { deviceId } = await deviceAuth(req, env);
  const body = (await req.json()) as EventInput;

  if (typeof body.schemaVersion !== "number") throw new HttpError(400, "missing_schema_version");
  if (body.schemaVersion > SCHEMA_VERSION)
    throw new HttpError(409, "schema_too_new", { supported: SCHEMA_VERSION });
  if (!body.eventId || !body.startedAt) throw new HttpError(400, "missing_fields");
  if (body.deviceId !== deviceId) throw new HttpError(403, "device_mismatch");

  const stillKey = body.keyframe?.key;
  const clipKey = body.clip?.key;
  if (stillKey) assertOwns(deviceId, stillKey);
  if (clipKey) assertOwns(deviceId, clipKey);
  // Not stored in the database: its place next to the still is fixed.
  const fullKey = stillKey && body.keyframe?.full ? makeFullKey(stillKey) : undefined;

  // Idempotent (CL-2): a device retry of the same eventId must not duplicate.
  await env.DB.prepare(
    `INSERT INTO visits
       (event_id, device_id, started_at, ended_at, duration_ms, trigger, zone, status,
        still_key, clip_key, audio_key, battery, rssi, fw_version, temp_c)
     VALUES (?,?,?,?,?,?,?, 'pending', ?,?,?,?,?,?,?)
     ON CONFLICT(event_id) DO NOTHING`,
  )
    .bind(
      body.eventId,
      deviceId,
      body.startedAt,
      body.endedAt ?? null,
      body.durationMs ?? null,
      body.trigger ?? null,
      body.zone ?? null,
      stillKey ?? null,
      clipKey ?? null,
      body.audio?.key ?? null,
      body.device?.battery ?? null,
      body.device?.rssi ?? null,
      body.device?.fwVersion ?? null,
      body.device?.tempC ?? null,
    )
    .run();

  // Upload targets: PUT back through this Worker (authenticated), not public presign.
  const base = url.origin;
  const uploads: Record<string, { method: "PUT"; url: string }> = {};
  if (stillKey) uploads.keyframe = { method: "PUT", url: `${base}/v1/upload/${stillKey}` };
  if (fullKey) uploads.full = { method: "PUT", url: `${base}/v1/upload/${fullKey}` };
  if (clipKey) uploads.clip = { method: "PUT", url: `${base}/v1/upload/${clipKey}` };

  return json({ eventId: body.eventId, uploads, ttlSeconds: 900 });
}

async function putUpload(req: Request, env: Env, url: URL): Promise<Response> {
  const { deviceId } = await deviceAuth(req, env);
  const key = matchRest("/v1/upload/", url.pathname)!;
  assertOwns(deviceId, key);
  if (!req.body) throw new HttpError(400, "empty_body");
  const ct = req.headers.get("content-type") || "application/octet-stream";
  await env.BUCKET.put(key, req.body, { httpMetadata: { contentType: ct } });
  return json({ ok: true, key });
}

async function completeEvent(req: Request, env: Env, eventId: string): Promise<Response> {
  const { deviceId } = await deviceAuth(req, env);
  const row = await env.DB.prepare(
    `SELECT device_id, still_key, clip_key, status FROM visits WHERE event_id = ?`,
  )
    .bind(eventId)
    .first<{ device_id: string; still_key: string | null; clip_key: string | null; status: string }>();
  if (!row) throw new HttpError(404, "unknown_event");
  if (row.device_id !== deviceId) throw new HttpError(403, "device_mismatch");

  // verify media landed in R2
  if (row.still_key && !(await env.BUCKET.head(row.still_key)))
    throw new HttpError(409, "still_missing");
  if (row.clip_key && !(await env.BUCKET.head(row.clip_key)))
    throw new HttpError(409, "clip_missing");

  // server-side thumbnail (best-effort; see storage.ts TODO on real resizing)
  let thumbKey: string | null = null;
  if (row.still_key) {
    thumbKey = makeThumbKey(row.still_key);
    if (!(await developFull(env, row.still_key, thumbKey))) await generateThumb(env, row.still_key, thumbKey);
  }

  await env.DB.prepare(`UPDATE visits SET status='queued', thumb_key=? WHERE event_id=?`)
    .bind(thumbKey, eventId)
    .run();

  // Inline species ID (free-plan path: no Queues). processJob sets the final status
  // (identified|unknown|no_bird|error). On an exception (backend down, etc.) we mark the
  // visit 'failed' and still return 200 — the media is safely stored; there is no auto-retry.
  let status = "queued";
  let found: IdOutcome | null = null;
  if (row.still_key) {
    try {
      found = await processJob(env, { eventId, deviceId, stillKey: row.still_key });
      status = found.status;
    } catch (e) {
      console.error("inline id failed", eventId, e);
      await env.DB.prepare(`UPDATE visits SET status='failed', id_notes=? WHERE event_id=?`)
        .bind(String(e).slice(0, 200), eventId)
        .run();
      status = "failed";
    }
    // Afterwards, so that the camera need not stay awake for it.
    waitUntil(alertVisit(env, eventId, found).catch((e) => console.error("alerts", String(e))));
  }
  return json({ ok: true, status });
}

async function getConfig(req: Request, env: Env): Promise<Response> {
  const { deviceId } = await deviceAuth(req, env);
  // per-device override stored as JSON in STATE KV, else defaults
  const override = await env.STATE.get(`config:${deviceId}`, "json");
  const defaults = {
    schemaVersion: SCHEMA_VERSION,
    supportedSchemaVersion: SCHEMA_VERSION,
    confidenceThreshold: Number(env.CONF_THRESHOLD),
    zones: [] as string[],
    schedule: { alwaysOn: true },
    preRollMs: 2000,
    heartbeatSeconds: 300,
  };
  return json({ ...defaults, ...(override as object | null) });
}

async function heartbeat(req: Request, env: Env): Promise<Response> {
  const { deviceId } = await deviceAuth(req, env);
  const t = (await req.json().catch(() => ({}))) as {
    battery?: number;
    charging?: boolean;
    rssi?: number;
    fwVersion?: string;
    tempC?: number;
    batteryMv?: number;
    uptimeS?: number;
    settings?: unknown;
  };
  const seen = nowIso();
  const device = env.DB.prepare(
    `INSERT INTO devices (device_id, last_seen, battery, charging, rssi, fw_version, temp_c)
     VALUES (?,?,?,?,?,?,?)
     ON CONFLICT(device_id) DO UPDATE SET
       last_seen=excluded.last_seen, battery=excluded.battery, charging=excluded.charging,
       rssi=excluded.rssi, fw_version=excluded.fw_version, temp_c=excluded.temp_c`,
  )
    .bind(
      deviceId,
      seen,
      t.battery ?? null,
      t.charging ? 1 : 0,
      t.rssi ?? null,
      t.fwVersion ?? null,
      t.tempC ?? null,
    );
  const history = env.DB.prepare(
    `INSERT OR IGNORE INTO telemetry (device_id, at, battery, battery_mv, charging, rssi, uptime_s)
     VALUES (?,?,?,?,?,?,?)`,
  ).bind(
    deviceId,
    seen,
    t.battery ?? null,
    t.batteryMv ?? null,
    t.charging ? 1 : 0,
    t.rssi ?? null,
    t.uptimeS ?? null,
  );
  await env.DB.batch([device, history]);
  // Settings must not keep the camera from checking in, or it would stay awake.
  const settings = await syncSettings(env, deviceId, t.settings).catch((e) => console.error("settings", String(e)));
  return json({ ok: true, serverTime: seen, settings: settings ?? undefined });
}
