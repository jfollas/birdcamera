# Cloud Component Spec

The **Cloudflare** back end: ingest, storage, identification, API, auth, remote access.
Designed to run within the **free tier** (plus ~$1/month of optional Haiku 5.5 calls).

> Reads the shared [`../INTERFACES.md`](../INTERFACES.md).

---

## 1. Purpose & scope

Receive events from the camera, store media durably and cheaply, identify the bird/animal,
keep a queryable visit log, notify the user, and broker secure remote live access — all on
infrastructure the user owns, with no vendor lock-in and no egress fees.

Out of scope: capturing video (firmware), rendering the UI (client). The cloud exposes the
REST API in `INTERFACES.md` §4 and nothing bird-specific leaks into the contract beyond §7.

---

## 2. Cloudflare building blocks & why

| Service | Role | Free-tier headroom at feeder scale |
|---|---|---|
| **Workers** | Ingest + REST API + pipeline orchestration | 100k req/day (we use hundreds) |
| **R2** | Clip / still / thumb storage | 10 GB-mo, 1M Class-A, 10M Class-B, **$0 egress** |
| **D1** | Visit log, species life-list, stats (SQLite) | 5 GB; ample |
| **KV** | Device tokens, config, small hot state | 100k reads/day |
| **Queues** | Decouple ingest from the (slower) ID step | within free allowance |
| **Workers AI** | Cheap "bird / not-bird" gate | 10,000 Neurons/day free |
| **Tunnel** (`cloudflared`) | Remote live view without opening ports | free |
| **Access** | User auth in front of client + client API | free up to 50 users |

**Claude Haiku 5.5** (external API) does species ID: ~$0.0001/bird. See §5.

---

## 3. Services (Workers)

### 3.1 Ingest Worker (`/v1/events`, `/v1/upload`, `/v1/complete`, `/v1/config`, `/v1/heartbeat`)
- Authenticates the **device bearer token** (KV lookup → `deviceId` scope).
- On `POST /v1/events`: validate `schemaVersion`, persist a `pending` visit row in D1,
  return **presigned R2 PUT** URLs for keyframe + clip (`INTERFACES.md` §4).
- On `POST /v1/events/{id}/complete`: verify objects exist in R2, generate a **thumbnail**
  (resize keyframe) into R2, enqueue an **ID job** on Queues, flip status to `pending`→queued.
- Serves `GET /v1/config` (zones, schedule, thresholds, confidence cutoff, base URLs,
  supported `schemaVersion`) and accepts `POST /v1/heartbeat` (telemetry → KV/D1).

### 3.2 ID Worker (Queue consumer) — the identification pipeline (`INTERFACES.md` §7)
1. Load the keyframe from R2; **downsize to long-edge ≤ 768 px** (cost control).
2. **Workers AI gate:** generic image classification → if no animal/bird, write
   `status=no_bird`, keep media, stop. (Free; removes empty-frame events before any paid call.)
3. **Species ID:** call the configured identifier:
   - *self-hosted classifier* endpoint (if deployed) — returns ranked species; **or**
   - **Claude Haiku 5.5** vision call → JSON `{species[], notes}`.
4. Apply **confidence threshold** (default 0.60): below → `status=unknown`.
5. Compute `flags` (`firstOfSpecies` via D1 lookup, `rare` via a configurable species list).
6. Write the enriched visit record (`INTERFACES.md` §3) to D1; fire notification if warranted.
   Retry on transient error with backoff; after N tries, `status=error`.

### 3.3 API Worker (client-facing, behind Access)
- Implements the client-facing routes in `INTERFACES.md` §4: `GET /v1/events` (cursor
  paging on ULID), `/v1/events/{id}`, `/v1/species`, `/v1/stats`, `/v1/live`,
  `POST /v1/events/{id}/label`, `/v1/devices`.
- Returns media as **short-lived signed R2 URLs**.
- `GET /v1/live` returns the current Tunnel-brokered live endpoint for the requested device.

> Ingest and API are separate Workers (or one Worker, two route groups) with **different
> auth**: device tokens vs. Access. Never let a device token reach client routes or vice versa.

---

## 4. Data model (D1)

```sql
-- visits: one row per event
CREATE TABLE visits (
  event_id     TEXT PRIMARY KEY,     -- ULID, sortable
  device_id    TEXT NOT NULL,
  started_at   TEXT NOT NULL,        -- ISO-8601 UTC
  duration_ms  INTEGER,
  trigger      TEXT, zone TEXT,
  status       TEXT NOT NULL,        -- pending|queued|no_bird|identified|unknown|error
  still_key    TEXT, clip_key TEXT, thumb_key TEXT, audio_key TEXT,
  id_source    TEXT, id_notes TEXT, ided_at TEXT,
  battery REAL, rssi INTEGER, fw_version TEXT,
  keep         INTEGER DEFAULT 0     -- pin from lifecycle deletion
);
CREATE INDEX visits_device_time ON visits(device_id, event_id DESC);

-- species guesses: ranked, many per visit
CREATE TABLE visit_species (
  event_id    TEXT NOT NULL REFERENCES visits(event_id) ON DELETE CASCADE,
  rank        INTEGER NOT NULL,
  species_id  TEXT NOT NULL, common_name TEXT, sci_name TEXT,
  confidence  REAL NOT NULL,
  PRIMARY KEY (event_id, rank)
);
CREATE INDEX vs_species ON visit_species(species_id);

-- user corrections (label feedback)
CREATE TABLE labels (
  event_id TEXT, species_id TEXT, user TEXT, created_at TEXT
);
```

Life-list and stats are queries over these (e.g., `GET /v1/species` =
`SELECT species_id, COUNT(*), MIN(started_at), MAX(started_at) ... GROUP BY species_id`).

---

## 5. Identification cost & config

- **Keyframe billing** (Haiku 5.5): image tokens = `⌈w/28⌉ × ⌈h/28⌉`. A 512×512 still ≈ 360
  tokens; with a ~250-token prompt and ~80-token JSON out, at **$0.10/M in, $0.50/M out** →
  **≈ $0.0001 per identification**. Use the **Batch API** (50% off) for non-urgent catalog
  passes where latency doesn't matter.
- **Workers AI gate** keeps paid calls off empty frames and stays in the free Neuron pool.
- **Pluggable identifier** (`ID_BACKEND` config): `haiku` (default, serverless, ~$1/mo) or
  `local` (point at a self-hosted classifier URL for $0). The ID Worker treats both behind
  the §7 contract, so switching is a config change, not a rewrite.
- Prompt for the multimodal pass: constrain output to strict JSON (species slug, common +
  scientific name, confidence 0–1, short `notes`); optionally bias with a **regional species
  list** to cut false IDs.

---

## 6. Storage lifecycle & cost discipline

- R2 **lifecycle rule:** expire objects after 30 days unless tagged `keep`.
- Tag `keep` on: first-of-species, user favorites, rare visitors.
- One event ≈ 3–4 Class-A writes (still, clip, thumb, [audio]); prune aggressively via the
  Workers AI gate so junk events don't consume ops or storage.
- Target steady-state < 10 GB so storage stays free; overflow is ~$0.015/GB-mo (pennies).

---

## 7. Remote access

- `cloudflared` **Tunnel** from the camera's LAN (run on the camera if feasible, else on a
  small LAN host) exposes the RTSP/WebRTC live endpoint as an internal hostname.
- The API Worker's `GET /v1/live` hands the client a Tunnel URL gated by **Access**, so live
  view works from anywhere with **no inbound ports** on the home network.

---

## 8. Non-functional

- `CL-1` **Least privilege:** device tokens scoped per device; client behind Access; media
  via signed URLs only.
- `CL-2` **Idempotent ingest:** re-POST of an `eventId` (device retry) must not duplicate
  rows or media.
- `CL-3` **Backpressure:** ID runs off a Queue so an upload burst never blocks ingest.
- `CL-4` **Observability:** log pipeline stages + a daily cost/usage counter (Neurons,
  Haiku spend, R2 ops) to catch free-tier overruns early.
- `CL-5` **Portability:** keep bird logic in the ID Worker; the rest is a generic
  event-media backend, so the same stack could serve other cameras.

---

## 9. Open questions

- Run `cloudflared` on the T23 (resources?) or on a LAN helper box?
- Signed R2 URLs vs. proxy-through-Worker for media — balance simplicity vs. Access control.
- Which regional species list to bias the identifier with (improves accuracy cheaply).

---

## 10. Deliverables

- Wrangler project(s): Ingest Worker, ID Worker (Queue consumer), API Worker.
- D1 schema + migrations; R2 bucket + lifecycle rules; KV namespaces; Queue.
- Access policy + Tunnel config.
- An `ID_BACKEND` abstraction with both `haiku` and `local` implementations.
- Usage/cost dashboard query.
