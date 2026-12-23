// R2 helpers. Thumbnail + model-downsize.
//
// TODO(images): real JPEG resizing needs the Cloudflare Images binding (env.IMAGES.input(...)
// .transform({ width }).output()) or Image Resizing via fetch. Until that's enabled, generateThumb
// just copies the full still to the thumb key, and downsizeForModel returns the still bytes as-is
// (so Haiku sees a larger image and costs a bit more — see INTERFACES.md §7 / cloud SPEC §5).
import { stopShare } from "./share";
import { Env } from "./types";

export function makeThumbKey(stillKey: string): string {
  // replace the final path segment (…/still.jpg) with thumb.jpg
  return stillKey.replace(/[^/]+$/, "thumb.jpg");
}

/** The same moment as the still in the camera's full 2304x1296: one H.264 picture in an MP4. */
export function makeFullKey(stillKey: string): string {
  return stillKey.replace(/[^/]+$/, "full.mp4");
}

/**
 * Replace the camera's still, enlarged from 640x360, with a JPEG of the full-size frame, and make the
 * thumbnail from it too. Returns false, leaving the still as it was, if there is no such frame or it
 * cannot be converted. The frame itself is kept: Cloudflare makes pictures of at most 2000 pixels.
 */
export async function developFull(env: Env, stillKey: string, thumbKey: string): Promise<boolean> {
  if (!env.MEDIA) return false;
  const media = env.MEDIA;
  const picture = async (width: number, height: number): Promise<ArrayBuffer | null> => {
    const src = await env.BUCKET.get(makeFullKey(stillKey));
    if (!src) return null;
    const r = await media
      .input(src.body)
      .transform({ width, height, fit: "scale-down" })
      .output({ mode: "frame", time: "0s", format: "jpg" })
      .response();
    const b = await r.arrayBuffer();
    const h = new Uint8Array(b, 0, Math.min(2, b.byteLength));
    if (!r.ok || h[0] !== 0xff || h[1] !== 0xd8) throw new Error(`no JPEG: ${r.status}`);
    return b;
  };
  try {
    const [still, thumb] = await Promise.all([picture(2000, 1125), picture(640, 360)]);
    if (!still || !thumb) return false;
    const httpMetadata = { contentType: "image/jpeg" };
    await Promise.all([
      env.BUCKET.put(stillKey, still, { httpMetadata }),
      env.BUCKET.put(thumbKey, thumb, { httpMetadata }),
    ]);
    return true;
  } catch (e) {
    console.error("full-size photo", stillKey, String(e));
    return false;
  }
}

export async function generateThumb(env: Env, stillKey: string, thumbKey: string): Promise<void> {
  const src = await env.BUCKET.get(stillKey);
  if (!src) return;
  // TODO(images): downsize to ~320px long edge. For now, passthrough copy.
  await env.BUCKET.put(thumbKey, src.body, {
    httpMetadata: { contentType: "image/jpeg" },
  });
}

/** Return the keyframe bytes to hand the model, downsized to <=768px long edge if possible. */
export async function downsizeForModel(env: Env, stillKey: string): Promise<ArrayBuffer | null> {
  const obj = await env.BUCKET.get(stillKey);
  if (!obj) return null;
  // TODO(images): transform to <=768px here to cut token cost.
  return await obj.arrayBuffer();
}

/** Days a visit is stored unless kept. A missing or senseless setting gives 14, never a shorter time. */
export function retentionDays(env: Env): number {
  const n = Number(env.RETENTION_DAYS);
  return Number.isFinite(n) && n >= 1 ? n : 14;
}

interface VisitMedia {
  event_id: string;
  still_key: string | null;
  clip_key: string | null;
  thumb_key: string | null;
  share_url: string | null;
}

/** Delete visits for good: links first, then media, so a failure leaves the rows to try again with. */
export async function deleteVisits(env: Env, rows: VisitMedia[]): Promise<void> {
  if (!rows.length) return;
  for (const r of rows) if (r.share_url) await stopShare(env, r.event_id);
  const keys = rows.flatMap((r) => [r.still_key, r.still_key && makeFullKey(r.still_key), r.clip_key, r.thumb_key]).filter((k): k is string => !!k);
  if (keys.length) await env.BUCKET.delete(keys);
  const marks = rows.map(() => "?").join(",");
  await env.DB.batch(
    ["visit_species", "labels", "visits"].map((t) =>
      env.DB.prepare(`DELETE FROM ${t} WHERE event_id IN (${marks})`).bind(...rows.map((r) => r.event_id)),
    ),
  );
}

const PURGE_BATCH = 90; // D1 allows 100 values per statement
const PURGE_ROUNDS = 10; // the free plan allows 50 storage calls per run; the rest waits a day

/** Counts from the upload (created_at), not started_at, which a camera with a wrong clock could set. */
export async function purgeOldVisits(env: Env): Promise<number> {
  const before = new Date(Date.now() - retentionDays(env) * 24 * 60 * 60 * 1000).toISOString();
  let n = 0;
  for (let i = 0; i < PURGE_ROUNDS; i++) {
    const rows = (
      await env.DB.prepare(
        `SELECT event_id, still_key, clip_key, thumb_key, NULL AS share_url FROM visits
          WHERE keep = 0 AND created_at < ? AND (share_until IS NULL OR share_until < ?) ORDER BY created_at LIMIT ?`,
      )
        .bind(before, Date.now(), PURGE_BATCH)
        .all<VisitMedia>()
    ).results;
    await deleteVisits(env, rows);
    n += rows.length;
    if (rows.length < PURGE_BATCH) break;
  }
  return n;
}
