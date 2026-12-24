// Client-facing routes (INTERFACES.md §4, behind Cloudflare Access). Auth = Access user email.
import { Env, SpeciesGuess, VisitRecord, IdStatus, SCHEMA_VERSION } from "./types";
import { accessUser } from "./auth";
import { deleteShare, putShare } from "./share";
import { getPushKey, putAlerts, testAlert } from "./alerts";
import { getSettings, putSettings } from "./settings";
import { deleteVisits, makeThumbKey, retentionDays } from "./storage";
import { processJob } from "./id";
import { HttpError, json, match, matchRest, nowIso, ulid } from "./util";

export async function handleApi(req: Request, env: Env, url: URL): Promise<Response | null> {
  const p = url.pathname;
  const method = req.method;

  // media proxy (Access-gated): stream an R2 object
  if (method === "GET" && p.startsWith("/v1/media/")) return getMedia(req, env, url);

  if (method === "GET" && p === "/v1/events") return listEvents(req, env, url);
  if (method === "POST" && p === "/v1/events/bulk") return bulkEvents(req, env);
  {
    const m = match("/v1/events/:id", p);
    if (method === "GET" && m) return getEvent(req, env, url, m.id);
    if (method === "DELETE" && m) return deleteEvent(req, env, m.id);
  }
  {
    const m = match("/v1/events/:id/keep", p);
    if (method === "PUT" && m) return putKeep(req, env, m.id);
  }
  {
    const m = match("/v1/events/:id/share", p);
    if (method === "PUT" && m) {
      await putShare(req, env, m.id);
      return getEvent(req, env, url, m.id);
    }
    if (method === "DELETE" && m) {
      await deleteShare(req, env, m.id);
      return getEvent(req, env, url, m.id);
    }
  }
  {
    const m = match("/v1/events/:id/label", p);
    if (method === "POST" && m) return postLabel(req, env, m.id);
  }
  if (method === "GET" && p === "/v1/species") return species(req, env);
  if (method === "GET" && p === "/v1/stats") return stats(req, env, url);
  if (method === "GET" && p === "/v1/summary") return summary(req, env, url);
  if (method === "GET" && p === "/v1/devices") return devices(req, env);
  {
    const m = match("/v1/devices/:id/wake", p);
    if (method === "POST" && m) return deviceWake(req, env, m.id);
  }
  {
    const m = match("/v1/devices/:id/settings", p);
    if (method === "GET" && m) return getSettings(req, env, m.id);
    if (method === "PUT" && m) return putSettings(req, env, m.id);
  }
  if (method === "GET" && p === "/v1/push/key") return getPushKey(req, env);
  {
    const m = match("/v1/devices/:id/alerts", p);
    if (method === "PUT" && m) return putAlerts(req, env, url, m.id);
  }
  {
    const m = match("/v1/devices/:id/alerts/test", p);
    if (method === "POST" && m) return testAlert(req, env, m.id);
  }
  {
    const m = match("/v1/devices/:id/snap", p);
    if (method === "POST" && m) return snap(req, env, url, m.id);
  }
  {
    const m = match("/v1/devices/:id/sound", p);
    if (method === "POST" && m) return sound(req, env, m.id);
  }
  {
    const m = match("/v1/devices/:id/battery", p);
    if (method === "GET" && m) return battery(req, env, url, m.id);
  }
  {
    const m = match("/v1/devices/:id/link", p);
    if (method === "GET" && m) return deviceLinkState(req, env, m.id);
  }
  if (method === "GET" && p === "/v1/live/watch") return watch(req, env, url);
  if (method === "GET" && p === "/v1/live/frame") return liveFrame(req, env, url);
  if (method === "GET" && p === "/v1/live") return live(req, env, url);
  return null;
}

/** Live video and sound over a WebSocket (INTERFACES §6a). */
async function watch(req: Request, env: Env, url: URL): Promise<Response> {
  await accessUser(req, env);
  if (req.headers.get("Upgrade") !== "websocket") throw new HttpError(426, "expected_websocket");
  // Browsers let any site open a WebSocket with our cookies, but they do say which one it is.
  const origin = req.headers.get("Origin");
  if (origin && origin !== url.origin) throw new HttpError(403, "bad_origin");
  const device = url.searchParams.get("device") ?? "feeder-01";
  if (!/^[\w-]{1,64}$/.test(device)) throw new HttpError(400, "bad_device");
  const stub = env.DEVICE_HUB.get(env.DEVICE_HUB.idFromName(device));
  return stub.fetch(new Request("https://hub/watch" + (url.searchParams.has("hd") ? "?hd=1" : ""), { headers: { Upgrade: "websocket" } }));
}

/** The latest near-live snapshot the camera pushed (INTERFACES §6a). 204 when there is none yet.
 * `X-Frame-Age-Ms` tells the client how stale the frame is so it can show "live" vs "last seen". */
async function liveFrame(req: Request, env: Env, url: URL): Promise<Response> {
  await accessUser(req, env);
  const device = url.searchParams.get("device") ?? "feeder-01";
  const obj = await env.BUCKET.get(`${device}/live/latest.jpg`);
  if (!obj) return new Response(null, { status: 204 });
  const h = new Headers();
  h.set("content-type", "image/jpeg");
  h.set("cache-control", "no-store");
  h.set("x-frame-age-ms", String(Math.max(Date.now() - obj.uploaded.getTime(), 0)));
  return new Response(obj.body, { headers: h });
}

/** Ask a camera to wake for a live look (INTERFACES.md §6). Delivered now if the camera is linked,
 * else queued until its next check-in. The DeviceHub owns delivery and the queue. */
async function deviceWake(req: Request, env: Env, deviceId: string): Promise<Response> {
  await accessUser(req, env);
  const body = await req.text();
  const stub = env.DEVICE_HUB.get(env.DEVICE_HUB.idFromName(deviceId));
  return stub.fetch(
    new Request("https://hub/wake", { method: "POST", body: body || "{}", headers: { "content-type": "application/json" } })
  );
}

/** Play a sound on the camera's speaker. Answers when it is over. */
async function sound(req: Request, env: Env, deviceId: string): Promise<Response> {
  await accessUser(req, env);
  if (!/^[\w-]{1,64}$/.test(deviceId)) throw new HttpError(400, "bad_device");
  const b = (await req.json().catch(() => null)) as { sound?: unknown; volume?: unknown } | null;
  if (!["chirp", "chime", "scare", "hawk", "whinny", "trill"].includes(b?.sound as string) || !["quiet", "medium", "loud"].includes(b?.volume as string)) {
    throw new HttpError(400, "bad_sound");
  }
  const stub = env.DEVICE_HUB.get(env.DEVICE_HUB.idFromName(deviceId));
  return stub.fetch("https://hub/sound", { method: "POST", body: JSON.stringify({ sound: b!.sound, volume: b!.volume }) });
}

/** Link status for a camera: connected now, last seen, queued wakes. */
async function deviceLinkState(req: Request, env: Env, deviceId: string): Promise<Response> {
  await accessUser(req, env);
  const stub = env.DEVICE_HUB.get(env.DEVICE_HUB.idFromName(deviceId));
  return stub.fetch(new Request("https://hub/state"));
}

interface VisitRow {
  event_id: string;
  device_id: string;
  started_at: string;
  duration_ms: number | null;
  status: string;
  still_key: string | null;
  clip_key: string | null;
  thumb_key: string | null;
  id_source: string | null;
  id_notes: string | null;
  ided_at: string | null;
  keep: number;
  created_at: string;
  share_url: string | null;
  share_until: number | null;
}

function mediaUrl(origin: string, key: string | null): string | undefined {
  return key ? `${origin}/v1/media/${key}` : undefined;
}

function sharedUntil(row: VisitRow): number {
  return row.share_url && row.share_until && row.share_until > Date.now() ? row.share_until : 0;
}

/** When the cleanup may delete it: not while kept or shared. */
function purgeAt(env: Env, row: VisitRow): string | undefined {
  if (row.keep) return undefined;
  return new Date(Math.max(Date.parse(row.created_at) + retentionDays(env) * DAY_MS, sharedUntil(row))).toISOString();
}

async function toVisit(
  env: Env,
  origin: string,
  row: VisitRow,
  speciesByEvent?: Map<string, SpeciesGuess[]>,
): Promise<VisitRecord> {
  const sp =
    speciesByEvent?.get(row.event_id) ??
    (
      await env.DB.prepare(
        `SELECT species_id, common_name, sci_name, confidence
           FROM visit_species WHERE event_id=? ORDER BY rank ASC`,
      )
        .bind(row.event_id)
        .all<{ species_id: string; common_name: string; sci_name: string; confidence: number }>()
    ).results.map((r) => ({
      speciesId: r.species_id,
      commonName: r.common_name,
      sciName: r.sci_name,
      confidence: r.confidence,
    }));

  const shared = sharedUntil(row);
  return {
    schemaVersion: SCHEMA_VERSION,
    eventId: row.event_id,
    deviceId: row.device_id,
    startedAt: row.started_at,
    durationMs: row.duration_ms ?? undefined,
    media: {
      stillUrl: mediaUrl(origin, row.still_key),
      clipUrl: mediaUrl(origin, row.clip_key),
      thumbUrl: mediaUrl(origin, row.thumb_key),
    },
    id: {
      status: row.status as IdStatus,
      species: sp,
      source: row.id_source ?? undefined,
      notes: row.id_notes ?? undefined,
      idedAt: row.ided_at ?? undefined,
    },
    flags: { firstOfSpecies: false, rare: false }, // computed at ID time; summarized here later
    keep: !!row.keep,
    purgeAt: purgeAt(env, row),
    share: shared ? { url: row.share_url!, until: new Date(shared).toISOString() } : undefined,
  };
}

const DAY_MS = 24 * 60 * 60 * 1000;

async function listEvents(req: Request, env: Env, url: URL): Promise<Response> {
  await accessUser(req, env);
  const q = url.searchParams;
  const limit = Math.min(Number(q.get("limit") ?? "50") || 50, 200);
  const cursor = q.get("cursor"); // event_id; return rows strictly older (DESC)
  const speciesId = q.get("species");
  const device = q.get("device");

  const where: string[] = [];
  const binds: unknown[] = [];
  if (cursor) { where.push("v.event_id < ?"); binds.push(cursor); }
  if (device) { where.push("v.device_id = ?"); binds.push(device); }
  if (q.get("media") === "clip") where.push("v.clip_key IS NOT NULL");
  if (q.get("media") === "photo") where.push("v.clip_key IS NULL");
  if (q.get("kept") === "1") where.push("v.keep = 1");
  if (q.get("birds") === "1") where.push("v.status <> 'no_bird'");
  let sql = `SELECT v.* FROM visits v`;
  if (speciesId) {
    sql += ` JOIN visit_species s ON s.event_id = v.event_id AND s.rank = 1 AND s.species_id = ?`;
    binds.unshift(speciesId); // first bind
  }
  if (where.length) sql += ` WHERE ${where.join(" AND ")}`;
  sql += ` ORDER BY v.event_id DESC LIMIT ?`;
  binds.push(limit + 1);

  const rows = (await env.DB.prepare(sql).bind(...binds).all<VisitRow>()).results;
  const hasMore = rows.length > limit;
  const page = rows.slice(0, limit);

  // batch species for the page
  const ids = page.map((r) => r.event_id);
  const byEvent = new Map<string, SpeciesGuess[]>();
  if (ids.length) {
    const placeholders = ids.map(() => "?").join(",");
    const srows = (
      await env.DB.prepare(
        `SELECT event_id, species_id, common_name, sci_name, confidence
           FROM visit_species WHERE event_id IN (${placeholders}) ORDER BY rank ASC`,
      )
        .bind(...ids)
        .all<{ event_id: string; species_id: string; common_name: string; sci_name: string; confidence: number }>()
    ).results;
    for (const r of srows) {
      const arr = byEvent.get(r.event_id) ?? [];
      arr.push({ speciesId: r.species_id, commonName: r.common_name, sciName: r.sci_name, confidence: r.confidence });
      byEvent.set(r.event_id, arr);
    }
  }

  const items = await Promise.all(page.map((r) => toVisit(env, url.origin, r, byEvent)));
  return json({
    schemaVersion: SCHEMA_VERSION,
    items,
    nextCursor: hasMore ? page[page.length - 1].event_id : null,
  });
}

async function getEvent(req: Request, env: Env, url: URL, id: string): Promise<Response> {
  await accessUser(req, env);
  const row = await env.DB.prepare(`SELECT * FROM visits WHERE event_id=?`).bind(id).first<VisitRow>();
  if (!row) throw new HttpError(404, "unknown_event");
  return json(await toVisit(env, url.origin, row));
}

/** Keep a visit from the automatic cleanup, or stop keeping it. */
async function putKeep(req: Request, env: Env, id: string): Promise<Response> {
  await accessUser(req, env);
  const body = (await req.json().catch(() => null)) as { keep?: unknown } | null;
  if (typeof body?.keep !== "boolean") throw new HttpError(400, "missing_keep");
  const row = await env.DB.prepare(`UPDATE visits SET keep=? WHERE event_id=? RETURNING *`)
    .bind(body.keep ? 1 : 0, id)
    .first<VisitRow>();
  if (!row) throw new HttpError(404, "unknown_event");
  return json(await toVisit(env, new URL(req.url).origin, row));
}

/** Delete a visit and its photo and clip for good. */
const BULK_MAX = 50;

/** Keep, stop keeping or delete many visits at once. Ones that are gone already are no error. */
async function bulkEvents(req: Request, env: Env): Promise<Response> {
  await accessUser(req, env);
  // Other sites cannot send this type with our cookies.
  if (!req.headers.get("content-type")?.startsWith("application/json")) throw new HttpError(415, "json_only");
  const body = (await req.json().catch(() => null)) as { ids?: unknown; action?: unknown } | null;
  const ids = body?.ids;
  if (!Array.isArray(ids) || !ids.length || ids.length > BULK_MAX || !ids.every((x) => typeof x === "string" && x.length <= 100))
    throw new HttpError(400, "bad_ids", { max: BULK_MAX });
  const marks = ids.map(() => "?").join(",");
  if (body!.action === "delete") {
    const rows = (await env.DB.prepare(`SELECT * FROM visits WHERE event_id IN (${marks})`).bind(...ids).all<VisitRow>()).results;
    await deleteVisits(env, rows);
    return json({ ok: true, deleted: rows.length });
  }
  if (body!.action !== "keep" && body!.action !== "unkeep") throw new HttpError(400, "bad_action");
  const rows = (
    await env.DB.prepare(`UPDATE visits SET keep=? WHERE event_id IN (${marks}) RETURNING *`)
      .bind(body!.action === "keep" ? 1 : 0, ...ids)
      .all<VisitRow>()
  ).results;
  return json({ items: rows.map((r) => ({ eventId: r.event_id, keep: !!r.keep, purgeAt: purgeAt(env, r) })) });
}

async function deleteEvent(req: Request, env: Env, id: string): Promise<Response> {
  await accessUser(req, env);
  const row = await env.DB.prepare(`SELECT * FROM visits WHERE event_id=?`).bind(id).first<VisitRow>();
  if (!row) throw new HttpError(404, "unknown_event");
  await deleteVisits(env, [row]);
  return json({ ok: true });
}

const SNAP_MAX_AGE_MS = 10_000;

const MAX_SNAP = 2 * 1024 * 1024;

/** Save the current live picture as a kept photo: the JPEG in the request, taken from the video by the
 * client, or else the last one from the camera, which must be sending them right now. */
async function snap(req: Request, env: Env, url: URL, deviceId: string): Promise<Response> {
  await accessUser(req, env);
  if (!/^[\w-]{1,64}$/.test(deviceId)) throw new HttpError(400, "bad_device");
  let bytes: ArrayBuffer;
  if (req.headers.get("content-type") === "image/jpeg") {
    if (Number(req.headers.get("content-length")) > MAX_SNAP) throw new HttpError(413, "too_large");
    bytes = await req.arrayBuffer();
    if (bytes.byteLength > MAX_SNAP) throw new HttpError(413, "too_large");
    const head = new Uint8Array(bytes, 0, Math.min(3, bytes.byteLength));
    if (head[0] !== 0xff || head[1] !== 0xd8 || head[2] !== 0xff) throw new HttpError(400, "not_a_jpeg");
  } else {
    const frame = await env.BUCKET.get(`${deviceId}/live/latest.jpg`);
    if (!frame || Date.now() - frame.uploaded.getTime() > SNAP_MAX_AGE_MS) throw new HttpError(409, "no_live_frame");
    bytes = await frame.arrayBuffer();
  }

  const eventId = "evt_" + ulid();
  const at = nowIso();
  const stillKey = `${deviceId}/${at.slice(0, 10).replace(/-/g, "/")}/${eventId}/still.jpg`;
  const thumbKey = makeThumbKey(stillKey);
  const jpeg = { httpMetadata: { contentType: "image/jpeg" } };
  await Promise.all([env.BUCKET.put(stillKey, bytes, jpeg), env.BUCKET.put(thumbKey, bytes, jpeg)]);
  await env.DB.prepare(
    `INSERT INTO visits (event_id, device_id, started_at, trigger, status, still_key, thumb_key, keep)
     VALUES (?,?,?,'snap','queued',?,?,1)`,
  )
    .bind(eventId, deviceId, at, stillKey, thumbKey)
    .run();
  try {
    await processJob(env, { eventId, deviceId, stillKey });
  } catch (e) {
    console.error("inline id failed", eventId, e); // the photo is saved either way
    await env.DB.prepare(`UPDATE visits SET status='failed', id_notes=? WHERE event_id=?`)
      .bind(String(e).slice(0, 200), eventId)
      .run();
  }
  const row = await env.DB.prepare(`SELECT * FROM visits WHERE event_id=?`).bind(eventId).first<VisitRow>();
  if (!row) throw new HttpError(404, "unknown_event"); // deleted meanwhile
  return json(await toVisit(env, url.origin, row));
}

async function getMedia(req: Request, env: Env, url: URL): Promise<Response> {
  await accessUser(req, env);
  const key = matchRest("/v1/media/", url.pathname)!;
  const headers = new Headers({ "accept-ranges": "bytes", "cache-control": "private, max-age=3600" });

  // Safari plays video only from a server that answers Range requests.
  const want = req.headers.get("range");
  if (want) {
    const info = await env.BUCKET.head(key);
    if (!info) throw new HttpError(404, "not_found");
    const r = parseRange(want, info.size);
    if (r === "unsatisfiable") {
      headers.set("content-range", `bytes */${info.size}`);
      return new Response(null, { status: 416, headers });
    }
    if (r) {
      const part = await env.BUCKET.get(key, { range: r });
      if (!part) throw new HttpError(404, "not_found");
      part.writeHttpMetadata(headers);
      headers.set("content-range", `bytes ${r.offset}-${r.offset + r.length - 1}/${info.size}`);
      headers.set("content-length", String(r.length));
      return new Response(part.body, { status: 206, headers });
    }
  }
  const obj = await env.BUCKET.get(key);
  if (!obj) throw new HttpError(404, "not_found");
  obj.writeHttpMetadata(headers);
  headers.set("content-length", String(obj.size));
  return new Response(obj.body, { headers });
}

/** One "bytes=a-b", "bytes=a-" or "bytes=-n" range. null = something else, so send the whole file. */
function parseRange(h: string, size: number): { offset: number; length: number } | "unsatisfiable" | null {
  const m = /^bytes=(\d*)-(\d*)$/.exec(h.trim());
  if (!m || (!m[1] && !m[2])) return null;
  const offset = m[1] ? Number(m[1]) : Math.max(size - Number(m[2]), 0);
  const end = m[1] && m[2] ? Math.min(Number(m[2]), size - 1) : size - 1;
  if (m[1] && m[2] && Number(m[2]) < offset) return null;
  if (offset > end || (!m[1] && Number(m[2]) === 0)) return "unsatisfiable";
  return { offset, length: end - offset + 1 };
}

async function species(req: Request, env: Env): Promise<Response> {
  await accessUser(req, env);
  const rows = (
    await env.DB.prepare(
      `SELECT species_id,
              MAX(common_name) AS common_name, MAX(sci_name) AS sci_name,
              COUNT(DISTINCT event_id) AS visits,
              MIN(event_id) AS first_event, MAX(event_id) AS last_event
         FROM visit_species GROUP BY species_id ORDER BY visits DESC`,
    ).all()
  ).results;
  return json({ schemaVersion: SCHEMA_VERSION, species: rows });
}

async function stats(req: Request, env: Env, url: URL): Promise<Response> {
  await accessUser(req, env);
  const range = url.searchParams.get("range") ?? "week";
  const byHour = (
    await env.DB.prepare(
      `SELECT substr(started_at, 12, 2) AS hour, COUNT(*) AS n
         FROM visits GROUP BY hour ORDER BY hour`,
    ).all()
  ).results;
  const topSpecies = (
    await env.DB.prepare(
      `SELECT species_id, COUNT(DISTINCT event_id) AS n
         FROM visit_species GROUP BY species_id ORDER BY n DESC LIMIT 10`,
    ).all()
  ).results;
  return json({ schemaVersion: SCHEMA_VERSION, range, byHour, topSpecies });
}

/** Counts for the web app: today (from `since`, the start of the user's day) and the whole gallery. */
async function summary(req: Request, env: Env, url: URL): Promise<Response> {
  await accessUser(req, env);
  const device = url.searchParams.get("device") ?? "feeder-01";
  const t = Date.parse(url.searchParams.get("since") ?? "");
  if (Number.isNaN(t)) throw new HttpError(400, "bad_since");
  const since = new Date(t).toISOString();
  const [counts, todaySpecies, speciesList] = await env.DB.batch<Record<string, unknown>>([
    env.DB.prepare(
      `SELECT COUNT(*) AS total, COUNT(clip_key) AS clips,
              COUNT(CASE WHEN started_at >= ?1 AND status <> 'no_bird' THEN 1 END) AS visits,
              COUNT(CASE WHEN started_at >= ?1 AND keep = 1 THEN 1 END) AS kept
         FROM visits WHERE device_id = ?2`,
    ).bind(since, device),
    env.DB.prepare(
      `SELECT COUNT(DISTINCT s.species_id) AS n FROM visits v
         JOIN visit_species s ON s.event_id = v.event_id AND s.rank = 1
        WHERE v.device_id = ? AND v.started_at >= ? AND v.status = 'identified'`,
    ).bind(device, since),
    env.DB.prepare(
      `SELECT s.species_id AS speciesId, MAX(s.common_name) AS commonName, COUNT(*) AS n FROM visits v
         JOIN visit_species s ON s.event_id = v.event_id AND s.rank = 1
        WHERE v.device_id = ? GROUP BY s.species_id ORDER BY n DESC LIMIT 8`,
    ).bind(device),
  ]);
  const c = counts.results[0] as { total: number; clips: number; visits: number; kept: number };
  return json({
    schemaVersion: SCHEMA_VERSION,
    today: { visits: c.visits, species: todaySpecies.results[0].n, kept: c.kept },
    gallery: { total: c.total, clips: c.clips, photos: c.total - c.clips, species: speciesList.results },
    retentionDays: retentionDays(env),
    shareDays: env.SHARES ? Number(env.SHARE_DAYS) || 30 : 0, // 0: no sharing
  });
}

async function devices(req: Request, env: Env): Promise<Response> {
  await accessUser(req, env);
  const rows = (await env.DB.prepare(
    `SELECT d.*, (SELECT t.battery_mv FROM telemetry t WHERE t.device_id = d.device_id
                   ORDER BY t.at DESC LIMIT 1) AS battery_mv
       FROM devices d ORDER BY d.last_seen DESC`,
  ).all()).results;
  return json({ schemaVersion: SCHEMA_VERSION, devices: rows });
}

// range: [how far back, seconds per point]
const BATTERY_RANGES: Record<string, [number, number]> = { day: [DAY_MS, 900], week: [7 * DAY_MS, 3600], month: [30 * DAY_MS, 14400] };

/** Battery voltage over time, averaged into evenly spaced points. A spell without check-ins has none. */
async function battery(req: Request, env: Env, url: URL, deviceId: string): Promise<Response> {
  await accessUser(req, env);
  const range = url.searchParams.get("range") ?? "day";
  if (!Object.hasOwn(BATTERY_RANGES, range)) throw new HttpError(400, "bad_range");
  const [back, step] = BATTERY_RANGES[range]; // D1 binds numbers as floats, hence the cast
  const to = Date.now();
  const rows = (
    await env.DB.prepare(
      `SELECT CAST(strftime('%s', at) AS INTEGER) / CAST(?1 AS INTEGER) AS slot, CAST(ROUND(AVG(battery_mv)) AS INTEGER) AS mv,
              MAX(COALESCE(charging, 0)) AS charging, COUNT(*) AS n, MAX(at) AS last
         FROM telemetry WHERE device_id = ?2 AND at >= ?3 AND battery_mv > 0 GROUP BY slot ORDER BY slot`,
    )
      .bind(step, deviceId, new Date(to - back).toISOString())
      .all<{ slot: number; mv: number; charging: number; n: number; last: string }>()
  ).results;
  return json({
    schemaVersion: SCHEMA_VERSION,
    range,
    from: to - back,
    to,
    stepS: step,
    points: rows.map((r) => ({ at: Date.parse(r.last), mv: r.mv, charging: r.charging === 1, checkIns: r.n })),
  });
}

async function postLabel(req: Request, env: Env, id: string): Promise<Response> {
  const user = await accessUser(req, env);
  const body = (await req.json()) as { speciesId: string };
  if (!body.speciesId) throw new HttpError(400, "missing_species");
  await env.DB.prepare(`INSERT INTO labels (event_id, species_id, user, created_at) VALUES (?,?,?,?)`)
    .bind(id, body.speciesId, user, nowIso())
    .run();
  return json({ ok: true });
}

async function live(req: Request, env: Env, url: URL): Promise<Response> {
  await accessUser(req, env);
  const device = url.searchParams.get("device") ?? "feeder-01";
  // TODO(tunnel): return the cloudflared Tunnel-brokered WebRTC/HLS endpoint for this device.
  const liveUrl = await env.STATE.get(`live:${device}`);
  if (!liveUrl) throw new HttpError(503, "live_unconfigured");
  return json({ schemaVersion: SCHEMA_VERSION, device, liveUrl, protocol: "webrtc" });
}
