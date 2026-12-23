export function json(data: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "content-type": "application/json; charset=utf-8", ...headers },
  });
}

export function err(code: string, status = 400, extra: Record<string, unknown> = {}): Response {
  return json({ error: code, ...extra }, status);
}

export class HttpError extends Error {
  constructor(public status: number, public code: string, public extra: Record<string, unknown> = {}) {
    super(code);
  }
  toResponse(): Response {
    return err(this.code, this.status, this.extra);
  }
}

/** Minimal path matcher: pattern like "/v1/events/:id/complete" -> params or null. */
export function match(pattern: string, path: string): Record<string, string> | null {
  const pp = pattern.split("/").filter(Boolean);
  const xp = path.split("/").filter(Boolean);
  if (pp.length !== xp.length) return null;
  const out: Record<string, string> = {};
  for (let i = 0; i < pp.length; i++) {
    if (pp[i].startsWith(":")) out[pp[i].slice(1)] = decodeURIComponent(xp[i]);
    else if (pp[i] !== xp[i]) return null;
  }
  return out;
}

/** Wildcard matcher: "/v1/upload/*rest" captures the remaining path (with slashes). */
export function matchRest(prefix: string, path: string): string | null {
  if (!path.startsWith(prefix)) return null;
  return decodeURIComponent(path.slice(prefix.length));
}

export function nowIso(): string {
  return new Date().toISOString();
}

export async function sha256Hex(s: string): Promise<string> {
  const d = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(s));
  return [...new Uint8Array(d)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

const B32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";

/** A ULID: sorts by time, like the ones the camera makes. */
export function ulid(now = Date.now()): string {
  let t = "";
  for (let i = 0; i < 10; i++) {
    t = B32[now % 32] + t;
    now = Math.floor(now / 32);
  }
  return t + [...crypto.getRandomValues(new Uint8Array(16))].map((b) => B32[b % 32]).join("");
}
