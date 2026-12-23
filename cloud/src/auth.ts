import { Env } from "./types";
import { HttpError } from "./util";

/**
 * Device auth: `Authorization: Bearer <device-token>`. The token is looked up in the TOKENS
 * KV namespace; the value is the deviceId it is scoped to (INTERFACES.md §5). A device may
 * only touch its own eventIds / media keys — callers must check the deviceId prefix.
 */
export async function deviceAuth(req: Request, env: Env): Promise<{ deviceId: string }> {
  const h = req.headers.get("authorization") || "";
  const m = h.match(/^Bearer\s+(.+)$/i);
  if (!m) throw new HttpError(401, "missing_bearer");
  const deviceId = await env.TOKENS.get(m[1].trim());
  if (!deviceId) throw new HttpError(401, "bad_token");
  return { deviceId };
}

/**
 * Client auth: Cloudflare Access sits in front of the client hostname and adds a signed JWT to each
 * request. We check it ourselves, so the client routes are safe on every hostname that reaches this
 * Worker (workers.dev is not behind Access). Without the two ACCESS_ settings nobody gets in.
 */
export async function accessUser(req: Request, env: Env): Promise<string> {
  if (!env.ACCESS_TEAM_URL || !env.ACCESS_AUD) throw new HttpError(500, "access_not_configured");
  const jwt = req.headers.get("cf-access-jwt-assertion");
  if (!jwt) throw new HttpError(401, "access_required");
  const email = await verifyAccessJwt(jwt, env.ACCESS_TEAM_URL.replace(/\/+$/, ""), env.ACCESS_AUD);
  if (!email) throw new HttpError(401, "bad_access_token");
  return email;
}

const KEYS_TTL_MS = 60 * 60 * 1000;
const KEYS_RETRY_MS = 60 * 1000; // an unknown key ID fetches again at most this often
const CLOCK_SKEW_S = 60;
let keyCache: { team: string; at: number; keys: Map<string, CryptoKey> } | null = null;

async function accessKey(team: string, kid: string): Promise<CryptoKey | undefined> {
  const age = keyCache?.team === team ? Date.now() - keyCache.at : Infinity;
  const hit = keyCache?.team === team ? keyCache.keys.get(kid) : undefined;
  if (hit && age < KEYS_TTL_MS) return hit;
  if (!hit && age < KEYS_RETRY_MS) return undefined;
  const r = await fetch(`${team}/cdn-cgi/access/certs`);
  if (!r.ok) throw new HttpError(503, "access_keys_unavailable");
  const { keys } = (await r.json()) as { keys: (JsonWebKey & { kid: string })[] };
  const map = new Map<string, CryptoKey>();
  for (const k of keys) {
    if (k.kty !== "RSA") continue;
    map.set(k.kid, await crypto.subtle.importKey("jwk", k, RS256, false, ["verify"]));
  }
  keyCache = { team, at: Date.now(), keys: map };
  return map.get(kid);
}

const RS256 = { name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" };

function b64url(s: string): Uint8Array {
  return Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
}

/** Returns the user's email, or null if the token is not a valid one for this app. */
async function verifyAccessJwt(jwt: string, team: string, aud: string): Promise<string | null> {
  const p = jwt.split(".");
  if (p.length !== 3) return null;
  let head: { alg?: unknown; kid?: unknown };
  let claims: { aud?: unknown; iss?: unknown; exp?: unknown; nbf?: unknown; email?: unknown };
  let sig: Uint8Array;
  try {
    const text = new TextDecoder();
    head = JSON.parse(text.decode(b64url(p[0]))) ?? {};
    claims = JSON.parse(text.decode(b64url(p[1]))) ?? {};
    sig = b64url(p[2]);
  } catch {
    return null;
  }
  if (head.alg !== "RS256" || typeof head.kid !== "string") return null;
  const key = await accessKey(team, head.kid);
  if (!key || !(await crypto.subtle.verify(RS256, key, sig, new TextEncoder().encode(`${p[0]}.${p[1]}`)))) return null;
  const now = Date.now() / 1000;
  if (claims.iss !== team) return null;
  if (!(Array.isArray(claims.aud) ? claims.aud : [claims.aud]).includes(aud)) return null;
  if (typeof claims.exp !== "number" || claims.exp < now - CLOCK_SKEW_S) return null;
  if (typeof claims.nbf === "number" && claims.nbf > now + CLOCK_SKEW_S) return null;
  return typeof claims.email === "string" && claims.email ? claims.email : null;
}
