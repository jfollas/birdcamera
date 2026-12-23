// Public links to one visit. A separate Worker ("shared-pages") serves them on its own hostname; we tell
// it what to show over a service binding. Without that binding (SHARES) the app has no sharing.
import { Env } from "./types";
import { accessUser } from "./auth";
import { HttpError } from "./util";

const SOURCE = "birdcam";

/** The part of the other Worker's "Shares" class that we use. */
export interface ShareService {
  share(s: { source: string; ref: string; payload: unknown; days: number }): Promise<{ url: string; expiresAt: number }>;
  stop(s: { source: string; ref: string }): Promise<void>;
}

interface Row {
  event_id: string;
  started_at: string;
  status: string;
  still_key: string | null;
  clip_key: string | null;
  common_name: string | null;
}

/** Create or renew the link. The page shows the bird's name, the day, and the photo or clip. */
export async function putShare(req: Request, env: Env, id: string): Promise<void> {
  await accessUser(req, env);
  if (!env.SHARES) throw new HttpError(501, "sharing_off");
  const body = (await req.json().catch(() => null)) as { tz?: unknown } | null;
  const row = await env.DB.prepare(
    `SELECT v.event_id, v.started_at, v.status, v.still_key, v.clip_key, s.common_name FROM visits v
       LEFT JOIN visit_species s ON s.event_id = v.event_id AND s.rank = 1 WHERE v.event_id = ?`,
  )
    .bind(id)
    .first<Row>();
  if (!row) throw new HttpError(404, "unknown_event");

  const name = row.status === "no_bird" ? null : row.common_name;
  const s = await env.SHARES.share({
    source: SOURCE,
    ref: row.event_id,
    days: Number(env.SHARE_DAYS) || 30,
    payload: {
      title: !name ? "At the feeder" : row.status === "identified" ? name : `Possibly ${name}`,
      date: longDate(row.started_at, body?.tz),
      stillKey: row.still_key ?? undefined,
      clipKey: row.clip_key ?? undefined,
    },
  });
  const saved = await env.DB.prepare(`UPDATE visits SET share_url = ?, share_until = ? WHERE event_id = ?`)
    .bind(s.url, s.expiresAt, id)
    .run();
  if (!saved.meta.changes) {
    await env.SHARES.stop({ source: SOURCE, ref: id }); // deleted meanwhile
    throw new HttpError(404, "unknown_event");
  }
}

export async function deleteShare(req: Request, env: Env, id: string): Promise<void> {
  await accessUser(req, env);
  await stopShare(env, id);
  await env.DB.prepare(`UPDATE visits SET share_url = NULL, share_until = NULL WHERE event_id = ?`).bind(id).run();
}

export async function stopShare(env: Env, id: string): Promise<void> {
  if (env.SHARES) await env.SHARES.stop({ source: SOURCE, ref: id });
}

/** The day where the user is; the camera's own clock is UTC. */
function longDate(iso: string, tz: unknown): string {
  const f = (timeZone: string) => new Intl.DateTimeFormat("en-US", { dateStyle: "long", timeZone }).format(new Date(iso));
  try {
    return f(typeof tz === "string" ? tz : "UTC");
  } catch {
    return f("UTC");
  }
}
