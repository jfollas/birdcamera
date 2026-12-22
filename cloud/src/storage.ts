// R2 helpers. Thumbnail + model-downsize.
//
// TODO(images): real JPEG resizing needs the Cloudflare Images binding (env.IMAGES.input(...)
// .transform({ width }).output()) or Image Resizing via fetch. Until that's enabled, generateThumb
// just copies the full still to the thumb key, and downsizeForModel returns the still bytes as-is
// (so Haiku sees a larger image and costs a bit more — see INTERFACES.md §7 / cloud SPEC §5).
import { Env } from "./types";

export function makeThumbKey(stillKey: string): string {
  // replace the final path segment (…/still.jpg) with thumb.jpg
  return stillKey.replace(/[^/]+$/, "thumb.jpg");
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
