// Alerts about visits, as notifications from the web app (INTERFACES.md §4b). Each phone or computer signs up for
// itself and picks its own level.
import { accessUser } from "./auth";
import { publicKey, push, unb64url } from "./push";
import { Env, IdOutcome } from "./types";
import { HttpError, json } from "./util";

const LEVELS = ["new", "birds", "any"];
const GAP_MS = 15 * 60 * 1000; // at most one alert per device in this time; a new species always gets through
const STALE_MS = 30 * 60 * 1000; // photos that waited on the camera's card are no news
const MAX_SUBS = 20;
// Only the browser makers' own services, as the address comes from the client. PUSH_HOSTS adds more, for tests.
const HOSTS = /^(fcm\.googleapis\.com|([\w-]+\.)*push\.apple\.com|([\w-]+\.)*push\.services\.mozilla\.com|([\w-]+\.)+notify\.windows\.com)$/;

interface Sub {
  endpoint: string;
  p256dh: string;
  auth: string;
  level: string;
  origin: string;
}

function signingKey(env: Env): JsonWebKey | null {
  return env.PUSH_KEY ? (JSON.parse(env.PUSH_KEY) as JsonWebKey) : null;
}

/** The key browsers need to sign up; null when alerts are not set up. */
export async function getPushKey(req: Request, env: Env): Promise<Response> {
  await accessUser(req, env);
  const k = signingKey(env);
  return json({ key: k ? publicKey(k) : null });
}

function checkEndpoint(env: Env, v: unknown): string {
  let u: URL | null = null;
  try {
    u = new URL(String(v));
  } catch {
    // refused below
  }
  const extra = !!u && (env.PUSH_HOSTS ?? "").split(",").includes(u.host);
  if (!u || u.href.length > 1000 || !(extra || (u.protocol === "https:" && !u.port && HOSTS.test(u.hostname))))
    throw new HttpError(400, "bad_subscription");
  return u.href;
}

function isKey(v: unknown, bytes: number): v is string {
  try {
    return typeof v === "string" && /^[\w-]+$/.test(v) && unb64url(v).length === bytes;
  } catch {
    return false;
  }
}

/** Set this browser's level ("off" forgets it), or only ask for it when `level` is absent. */
export async function putAlerts(req: Request, env: Env, url: URL, device: string): Promise<Response> {
  const user = await accessUser(req, env);
  if (!/^[\w-]{1,64}$/.test(device)) throw new HttpError(400, "bad_device");
  const body = (await req.json().catch(() => null)) as {
    level?: unknown;
    subscription?: { endpoint?: unknown; keys?: { p256dh?: unknown; auth?: unknown } };
  } | null;
  const endpoint = checkEndpoint(env, body?.subscription?.endpoint);
  const level = body!.level;
  if (level === undefined) {
    const row = await env.DB.prepare(`SELECT level FROM push_subs WHERE endpoint=? AND device_id=?`)
      .bind(endpoint, device)
      .first<{ level: string }>();
    return json({ level: row?.level ?? "off" });
  }
  if (level === "off") {
    await env.DB.prepare(`DELETE FROM push_subs WHERE endpoint=?`).bind(endpoint).run();
    return json({ level });
  }
  if (typeof level !== "string" || !LEVELS.includes(level)) throw new HttpError(400, "bad_level");
  const { p256dh, auth } = body!.subscription!.keys ?? {};
  if (!isKey(p256dh, 65) || !isKey(auth, 16)) throw new HttpError(400, "bad_subscription");
  const r = await env.DB.prepare(
    `INSERT INTO push_subs (endpoint, device_id, p256dh, auth, level, user, origin)
     SELECT ?1,?2,?3,?4,?5,?6,?7 WHERE (SELECT COUNT(*) FROM push_subs WHERE device_id=?2 AND endpoint<>?1) < ?8
     ON CONFLICT(endpoint) DO UPDATE SET device_id=?2, p256dh=?3, auth=?4, level=?5, user=?6, origin=?7`,
  )
    .bind(endpoint, device, p256dh, auth, level, user, url.origin, MAX_SUBS)
    .run();
  if (!r.meta.changes) throw new HttpError(409, "too_many_devices");
  return json({ level });
}

/** Show an example on the browser that asks. */
export async function testAlert(req: Request, env: Env, device: string): Promise<Response> {
  await accessUser(req, env);
  const body = (await req.json().catch(() => null)) as { endpoint?: unknown } | null;
  const sub = await env.DB.prepare(`SELECT * FROM push_subs WHERE endpoint=? AND device_id=?`)
    .bind(checkEndpoint(env, body?.endpoint), device)
    .first<Sub>();
  if (!sub) throw new HttpError(404, "not_signed_up");
  if (!(await deliver(env, sub, { title: "Alerts are on", body: "This is what an alert from PerchCam looks like." })))
    throw new HttpError(502, "not_delivered");
  return json({ ok: true });
}

async function deliver(env: Env, sub: Sub, message: unknown): Promise<boolean> {
  const key = signingKey(env);
  if (!key) return false;
  let status = 0;
  try {
    status = await push(key, sub, sub.origin, message, 3600);
  } catch (e) {
    console.error("alert", String(e));
  }
  if (status >= 200 && status < 300) return true;
  // Not the address: whoever has it could send there.
  console.error("alert refused", new URL(sub.endpoint).hostname, status);
  if (status === 404 || status === 410) await env.DB.prepare(`DELETE FROM push_subs WHERE endpoint=?`).bind(sub.endpoint).run();
  return false;
}

/** Tell the devices that want to know about this visit. `found` is null if naming it failed. */
export async function alertVisit(env: Env, eventId: string, found: IdOutcome | null): Promise<void> {
  if (!env.PUSH_KEY) return;
  const visit = await env.DB.prepare(`SELECT device_id, started_at, trigger, thumb_key FROM visits WHERE event_id=?`)
    .bind(eventId)
    .first<{ device_id: string; started_at: string; trigger: string | null; thumb_key: string | null }>();
  if (!visit || visit.trigger === "manual" || Date.now() - Date.parse(visit.started_at) > STALE_MS) return;

  const bird = !!found?.name && found.bird;
  const levels = found?.isNew ? LEVELS : bird ? ["birds", "any"] : ["any"];
  const subs = (
    await env.DB.prepare(`SELECT * FROM push_subs WHERE device_id=? AND level IN (${levels.map(() => "?").join(",")})`)
      .bind(visit.device_id, ...levels)
      .all<Sub>()
  ).results;

  const name = found?.name && (found.status === "identified" ? found.name : `Possibly ${found.name}`);
  const message = {
    title: found?.isNew ? `New species: ${name}` : name ? `${name} at the feeder` : "Motion at the feeder",
    body: (found?.status === "no_bird" ? "No bird in the photo." : found?.notes || "Tap to see the visit.").slice(0, 160),
    visit: eventId,
    image: visit.thumb_key ? `/v1/media/${visit.thumb_key}` : undefined,
  };
  await Promise.all(
    subs.map(async (s) => {
      // Claim it first: the camera may report a visit twice, and visits may overlap.
      const now = Date.now();
      const claim = await env.DB.prepare(
        `UPDATE push_subs SET last_at=?1, last_event=?2
          WHERE endpoint=?3 AND last_event IS NOT ?2 AND (?4 OR last_at IS NULL OR last_at <= ?5)`,
      )
        .bind(now, eventId, s.endpoint, found?.isNew ? 1 : 0, now - GAP_MS)
        .run();
      if (!claim.meta.changes) return;
      if (!(await deliver(env, s, message)))
        await env.DB.prepare(`UPDATE push_subs SET last_at=NULL WHERE endpoint=? AND last_event=?`).bind(s.endpoint, eventId).run();
    }),
  );
}
