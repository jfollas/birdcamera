// Prints a new signing key for alerts. Never look at it, store it:
//   node scripts/push-key.mjs | npx wrangler secret put PUSH_KEY
// A new key ends all alerts until each device turns them on again.
const k = await crypto.subtle.generateKey({ name: "ECDSA", namedCurve: "P-256" }, true, ["sign"]);
const { kty, crv, x, y, d } = await crypto.subtle.exportKey("jwk", k.privateKey);
process.stdout.write(JSON.stringify({ kty, crv, x, y, d }));
