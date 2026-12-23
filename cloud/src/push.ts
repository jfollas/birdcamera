// Web Push: encrypt a message for one browser (RFC 8291, aes128gcm) and sign the request (RFC 8292, VAPID).
const text = new TextEncoder();
const P256 = { name: "ECDH", namedCurve: "P-256" };

export interface PushTarget {
  endpoint: string;
  p256dh: string;
  auth: string;
}

export function b64url(b: ArrayBuffer | Uint8Array): string {
  return btoa(String.fromCharCode(...new Uint8Array(b as ArrayBuffer))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function unb64url(s: string): Uint8Array {
  return Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
}

function join(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
}

/** The public half of PUSH_KEY, as browsers want it. */
export function publicKey(jwk: JsonWebKey): string {
  return b64url(join(new Uint8Array([4]), unb64url(jwk.x!), unb64url(jwk.y!)));
}

async function hkdf(salt: Uint8Array, ikm: Uint8Array, info: Uint8Array, bytes: number): Promise<Uint8Array> {
  const key = await crypto.subtle.importKey("raw", ikm, "HKDF", false, ["deriveBits"]);
  return new Uint8Array(await crypto.subtle.deriveBits({ name: "HKDF", hash: "SHA-256", salt, info }, key, bytes * 8));
}

/** `fixed` is only for checking against the example in the RFC. */
export async function encrypt(to: PushTarget, message: Uint8Array, fixed?: { salt: Uint8Array; key: CryptoKeyPair }): Promise<Uint8Array> {
  const theirs = unb64url(to.p256dh);
  const mine = fixed?.key ?? ((await crypto.subtle.generateKey(P256, true, ["deriveBits"])) as CryptoKeyPair);
  const salt = fixed?.salt ?? crypto.getRandomValues(new Uint8Array(16));
  const mineRaw = new Uint8Array((await crypto.subtle.exportKey("raw", mine.publicKey)) as ArrayBuffer);
  const theirKey = await crypto.subtle.importKey("raw", theirs, P256, false, []);
  const shared = new Uint8Array(await crypto.subtle.deriveBits({ name: "ECDH", public: theirKey } as any, mine.privateKey, 256));
  const ikm = await hkdf(unb64url(to.auth), shared, join(text.encode("WebPush: info\0"), theirs, mineRaw), 32);
  const cek = await hkdf(salt, ikm, text.encode("Content-Encoding: aes128gcm\0"), 16);
  const nonce = await hkdf(salt, ikm, text.encode("Content-Encoding: nonce\0"), 12);
  const aes = await crypto.subtle.importKey("raw", cek, "AES-GCM", false, ["encrypt"]);
  // 2 marks the last (here: only) record.
  const body = await crypto.subtle.encrypt({ name: "AES-GCM", iv: nonce }, aes, join(message, new Uint8Array([2])));
  return join(salt, new Uint8Array([0, 0, 16, 0, mineRaw.length]), mineRaw, new Uint8Array(body));
}

async function signature(jwk: JsonWebKey, endpoint: string, contact: string): Promise<string> {
  const es256 = { name: "ECDSA", namedCurve: "P-256" };
  const key = await crypto.subtle.importKey("jwk", { kty: "EC", crv: "P-256", x: jwk.x, y: jwk.y, d: jwk.d }, es256, false, ["sign"]);
  const part = (o: unknown) => b64url(text.encode(JSON.stringify(o)));
  const claims = { aud: new URL(endpoint).origin, exp: Math.floor(Date.now() / 1000) + 12 * 3600, sub: contact };
  const head = `${part({ typ: "JWT", alg: "ES256" })}.${part(claims)}`;
  return `${head}.${b64url(await crypto.subtle.sign({ name: "ECDSA", hash: "SHA-256" }, key, text.encode(head)))}`;
}

/** Returns the push service's status: 2xx = accepted, 404 or 410 = this browser is gone. */
export async function push(jwk: JsonWebKey, to: PushTarget, contact: string, data: unknown, ttlS: number): Promise<number> {
  const r = await fetch(to.endpoint, {
    method: "POST",
    redirect: "manual",
    signal: AbortSignal.timeout(10_000),
    headers: {
      authorization: `vapid t=${await signature(jwk, to.endpoint, contact)}, k=${publicKey(jwk)}`,
      "content-encoding": "aes128gcm",
      "content-type": "application/octet-stream",
      ttl: String(ttlS),
      urgency: "high",
    },
    body: await encrypt(to, text.encode(JSON.stringify(data))),
  });
  await r.body?.cancel();
  return r.status;
}
