// Birdcam cloud Worker entry. One Worker, two route groups:
//   - ingest  (device bearer token)  — INTERFACES.md §4 firmware-facing
//   - api     (Cloudflare Access)     — INTERFACES.md §4 client-facing
// Species ID runs inline inside POST /v1/events/:id/complete (see ingest.ts) — no Queues.
import { Env } from "./types";
import { handleIngest } from "./ingest";
import { handleApi } from "./api";
import { HttpError, err, json } from "./util";
import { APP_HTML } from "./app";
import { purgeOldVisits } from "./storage";

// Durable Object class must be exported from the Worker entry module.
export { DeviceHub } from "./hub";

export default {
  /** Daily (wrangler.jsonc "triggers"): delete visits past their retention that nobody kept. */
  async scheduled(_c: ScheduledController, env: Env): Promise<void> {
    console.log("purged visits:", await purgeOldVisits(env));
  },

  async fetch(req: Request, env: Env): Promise<Response> {
    const url = new URL(req.url);

    if (req.method === "OPTIONS") return new Response(null, { status: 204, headers: cors() });

    try {
      if (url.pathname === "/v1/health") {
        return json({ ok: true, service: "birdcam-cloud", schemaVersion: Number(env.SCHEMA_VERSION) });
      }
      // The live-view web app (behind Access in production; the API calls it makes are gated).
      if (req.method === "GET" && (url.pathname === "/" || url.pathname === "/live")) {
        return new Response(APP_HTML, { headers: { "content-type": "text/html; charset=utf-8" } });
      }
      // ingest routes first (device token), then client API (Access)
      const r = (await handleIngest(req, env, url)) ?? (await handleApi(req, env, url));
      if (r) return r.status === 101 ? r : withCors(r); // 101 carries a webSocket; don't rebuild it
      return err("not_found", 404);
    } catch (e) {
      if (e instanceof HttpError) return withCors(e.toResponse());
      console.error("unhandled", e);
      return err("internal", 500);
    }
  },
};

function cors(): Record<string, string> {
  return {
    "access-control-allow-origin": "*",
    "access-control-allow-methods": "GET,POST,PUT,OPTIONS",
    "access-control-allow-headers": "authorization,content-type",
  };
}
function withCors(r: Response): Response {
  const h = new Headers(r.headers);
  for (const [k, v] of Object.entries(cors())) h.set(k, v);
  return new Response(r.body, { status: r.status, headers: h });
}
