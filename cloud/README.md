# birdcam-cloud

Cloudflare Worker that ingests camera events, stores media in R2, identifies the bird
(Workers AI gate → Haiku 5.5 or a local classifier), keeps a visit log in D1, and serves the
client API. One Worker, two route groups (see `../cloud/SPEC.md`, contract `../INTERFACES.md`).

**Species ID runs INLINE** inside `POST /v1/events/:id/complete` — no Cloudflare Queues, so the
whole stack runs on the **free Workers plan**. Trade-off: `complete` waits for the ID (~1–2 s)
and there is no automatic retry (an ID error marks the visit `failed`; the media is safe in R2).
To decouple ID later, either upgrade to Workers Paid + Queues, or add a free Cron Trigger that
re-runs ID over `status IN ('queued','failed')` rows.

## Deployed resources
- **URL**: `https://birdcam-cloud.<your-subdomain>.workers.dev`  (health: `GET /v1/health`)
- R2 `birdcam` · D1 `birdcam` (`5e2be544-df03-4382-be02-481e4594450e`)
- KV `TOKENS` (`b6c6864889f1407fb0a29f604a3fb1b9`) · KV `STATE` (`c3f6c42a424948b494497e6f2d601f6e`)
- Workers AI binding `AI`
- A `feeder-01` device token is registered in TOKENS KV (held locally, not in this repo).

## Layout
```
wrangler.jsonc        bindings (R2/D1/KV/AI), vars
migrations/0001_init.sql   D1 schema
src/index.ts          entry: fetch router (no queue consumer — ID is inline)
src/ingest.ts         device routes: /v1/events, /v1/upload, /v1/complete (runs ID), /v1/config, /v1/heartbeat
src/api.ts            client routes (behind Access): events, species, stats, devices, media, live
src/id.ts             processJob(): Workers AI gate + Haiku/local species ID (called inline from /complete)
src/alerts.ts        who wants alerts, and what is worth one; src/push.ts encrypts and signs them
public/sw.js         shows them in the browser
src/settings.ts      the Settings page: stored here, handed to the camera with its heartbeat
src/storage.ts        R2: photo and thumbnail from the full-size frame (Media binding), deletion
src/auth.ts           device bearer token (KV) + Access user
```

## Reprovision from scratch (if ever needed)
```bash
cd cloud
npm install
npx wrangler login            # authorize your Cloudflare account

# Create resources (copy the printed ids into wrangler.jsonc):
npx wrangler r2 bucket create birdcam
npx wrangler d1 create birdcam
npx wrangler kv namespace create TOKENS
npx wrangler kv namespace create STATE
# (no Queues — free plan; ID is inline)

npm run migrate:remote                     # apply D1 schema
npx wrangler secret put ANTHROPIC_API_KEY  # Haiku backend secret
npm run deploy
```

## Register a device token
The camera authenticates with a bearer token mapped to its `deviceId` in the TOKENS KV.
Note: on wrangler 3.x use `--namespace-id` (the `--binding` form can misparse), and KV writes
go to remote by default (no `--remote` flag):
```bash
TOKEN="bc_$(openssl rand -hex 24)"
npx wrangler kv key put --namespace-id b6c6864889f1407fb0a29f604a3fb1b9 "$TOKEN" "feeder-01"
echo "device token: $TOKEN"     # put this in the camera's /config/birdcam-agent.conf
```

## Cleanup
A daily job (`triggers` in `wrangler.jsonc`, `purgeOldVisits` in `src/storage.ts`) deletes visits and their
media 14 days after upload (`RETENTION_DAYS`) unless they are marked Keep. Do not also add an R2
lifecycle rule for these files: it goes by age and folder only, so it would delete kept ones.

## Public links
"Share" makes a link to one visit that works without signing in, for `SHARE_DAYS` (30). The pages are served
by a separate Worker, `shared-pages`, on its own hostname; it is not in this repo. This Worker calls its
`Shares` class (`share`, `stop`; the shape is in `src/share.ts`) over the `SHARES` service binding. Remove
`services` from `wrangler.jsonc` to run without sharing. A shared visit is not cleaned up while its link lasts.

## Notes / TODO
- **Photos**: the camera cannot make a JPEG larger than 640x360 worth of detail, so it also sends one key
  frame of its 2304x1296 stream (`full.mp4`). The `media` binding turns that into the photo and the thumbnail.
  Cloudflare's limit is 2000 pixels, so the photo is 2000x1124; the frame itself stays in R2 until the visit is
  deleted. Without the binding, or if converting fails, the camera's own photo is used.
- **Access**: client routes verify the signed `Cf-Access-Jwt-Assertion` token (`src/auth.ts`). They need
  `npx wrangler secret put ACCESS_TEAM_URL` (`https://<team>.cloudflareaccess.com`) and `ACCESS_AUD`
  (the application's audience tag); without them every client route answers 500. The email header
  alone is not trusted. Renaming the Zero Trust team changes the first value.
- **Live**: video and sound go through the `DeviceHub` Durable Object (`src/hub.ts`, INTERFACES §6a); the
  page decodes them with WebCodecs and falls back to JPEGs from R2.
- Uploads go **through the Worker** (`PUT /v1/upload/{key}`, authed) rather than presigned R2
  URLs — simpler and keeps media private. Switch to presigned later if upload volume grows.
- **Gate tuning**: the resnet-50 gate (`src/id.ts` `birdLikely`) is loose and passed a blank
  96×96 test frame as bird-like. Fine for now (Haiku is the real classifier); tighten or swap
  for a purpose-built detector if the gate lets too much through and wastes Haiku calls.

Local dev: `npm run dev` (uses local D1/R2 simulation).

## Alerts
They need a signing key, stored as a secret. Nobody has to see it:
```
node scripts/push-key.mjs | npx wrangler secret put PUSH_KEY
```
Without it the app says alerts are not set up. A new key ends all alerts until each device turns them on again.
Browser makers' services (Google, Apple, Mozilla, Microsoft) pass the alerts on. They cannot read them, but do see
the app's address. On an iPhone or iPad the app must be on the Home Screen. Removing someone from Access does not
stop alerts on their devices: delete their rows from `push_subs`.
