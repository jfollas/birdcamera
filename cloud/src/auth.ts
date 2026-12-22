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
 * Client auth: Cloudflare Access sits in front of the client routes and injects the verified
 * user email header. We trust it only because these routes are reachable solely through Access
 * (enforced at the zone / tunnel, not here). If the header is absent, reject.
 *
 * TODO(hardening): verify the `Cf-Access-Jwt-Assertion` JWT against the team's JWKS so a
 * direct-to-origin request can't spoof the header. For now Access must gate the hostname.
 */
export function accessUser(req: Request): string {
  const email = req.headers.get("cf-access-authenticated-user-email");
  if (!email) throw new HttpError(401, "access_required");
  return email;
}
