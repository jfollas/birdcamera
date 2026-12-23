// Client-facing routes (INTERFACES.md §4, behind Cloudflare Access). Auth = Access user email.
import { Env, SpeciesGuess, VisitRecord, IdStatus, SCHEMA_VERSION } from "./types";
import { accessUser } from "./auth";
import { HttpError, json, match, matchRest, nowIso } from "./util";

export async function handleApi(req: Request, env: Env, url: URL): Promise<Response | null> {
  const p = url.pathname;
  const method = req.method;

  // media proxy (Access-gated): stream an R2 object
  if (method === "GET" && p.startsWith("/v1/media/")) return getMedia(req, env, url);

  if (method === "GET" && p === "/v1/events") return listEvents(req, env, url);
  {
    const m = match("/v1/events/:id", p);
    if (method === "GET" && m) return getEvent(req, env, url, m.id);
  }
  {
    const m = match("/v1/events/:id/label", p);
    if (method === "POST" && m) return postLabel(req, env, m.id);
  }
  if (method === "GET" && p === "/v1/species") return species(req, env);
  if (method === "GET" && p === "/v1/stats") return stats(req, env, url);
  if (method === "GET" && p === "/v1/devices") return devices(req, env);
  {
    const m = match("/v1/devices/:id/wake", p);
    if (method === "POST" && m) return deviceWake(req, env, m.id);
  }
  {
    const m = match("/v1/devices/:id/link", p);
    if (method === "GET" && m) return deviceLinkState(req, env, m.id);
  }
  if (method === "GET" && p === "/v1/live/frame") return liveFrame(req, env, url);
  if (method === "GET" && p === "/v1/live") return live(req, env, url);
  return null;
}

/** The latest near-live snapshot the camera pushed (INTERFACES §6a). 204 when there is none yet.
 * `X-Frame-Age-Ms` tells the client how stale the frame is so it can show "live" vs "last seen". */
async function liveFrame(req: Request, env: Env, url: URL): Promise<Response> {
  await accessUser(req, env);
  const device = url.searchParams.get("device") ?? "feeder-01";
  const obj = await env.BUCKET.get(`${device}/live/latest.jpg`);
  if (!obj) return new Response(null, { status: 204 });
  const ts = await env.STATE.get(`live:ts:${device}`);
  const h = new Headers();
  h.set("content-type", "image/jpeg");
  h.set("cache-control", "no-store");
  if (ts) h.set("x-frame-age-ms", String(Date.now() - Number(ts)));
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
}

function mediaUrl(origin: string, key: string | null): string | undefined {
  return key ? `${origin}/v1/media/${key}` : undefined;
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
  };
}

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
  let sql = `SELECT v.* FROM visits v`;
  if (speciesId) {
    sql += ` JOIN visit_species s ON s.event_id = v.event_id AND s.species_id = ?`;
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

async function devices(req: Request, env: Env): Promise<Response> {
  await accessUser(req, env);
  const rows = (await env.DB.prepare(
    `SELECT d.*, (SELECT t.battery_mv FROM telemetry t WHERE t.device_id = d.device_id
                   ORDER BY t.at DESC LIMIT 1) AS battery_mv
       FROM devices d ORDER BY d.last_seen DESC`,
  ).all()).results;
  return json({ schemaVersion: SCHEMA_VERSION, devices: rows });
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
