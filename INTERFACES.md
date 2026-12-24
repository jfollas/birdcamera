# Shared Interface Contract

This is the **single source of truth** for how `firmware/`, `cloud/`, and `client/`
communicate. Change it here first, then update the components. Versioned so that an older
camera and a newer cloud can detect a mismatch.

**Contract version:** `1` (send as `schemaVersion` everywhere).

---

## 1. Identifiers

| Field | Format | Example | Source of truth |
|---|---|---|---|
| `deviceId` | opaque string, stable per camera | `feeder-01` | assigned at provisioning |
| `eventId` | `evt_` + ULID (sortable, time-ordered) | `evt_01JF...` | firmware |
| `clipId` / `stillId` | `eventId` + suffix | `evt_01JF..._clip` | firmware |
| `speciesId` | lowercase slug | `northern_cardinal` | cloud (from ID step) |

ULID is preferred over UUID so IDs sort by time and double as a cursor.

---

## 2. Event JSON (firmware → cloud)

Posted by the camera's upload agent to `POST /v1/events`. The media (keyframe, clip) are
uploaded separately (see §4) and referenced here by key.

```jsonc
{
  "schemaVersion": 1,
  "eventId": "evt_01JF8Z9Q2X7K3M4N5P6R7S8T9V",
  "deviceId": "feeder-01",
  "startedAt": "2026-12-21T14:03:11.820Z",   // ISO-8601 UTC, event start (incl. pre-roll)
  "endedAt":   "2026-12-21T14:03:19.400Z",
  "durationMs": 7580,
  "trigger": "motion_zone",                    // motion_zone | pir | manual | schedule
  "zone": "perch",                             // optional named detection zone
  "keyframe": {                                // the still sent to the AI
    "key": "feeder-01/2026/12/21/evt_01JF.../still.jpg",
    "w": 1536, "h": 1536, "bytes": 184320,
    "sharpness": 0.81,                         // 0..1, firmware's focus metric for frame pick
    "full": { "key": "feeder-01/2026/12/21/evt_01JF.../full.mp4", "w": 2304, "h": 1296, "bytes": 140003 }
                                               // optional: the same moment in full size. The cloud makes
                                               // the photo from it, or keeps still.jpg if it cannot.
  },
  "clip": {
    "key": "feeder-01/2026/12/21/evt_01JF.../clip.mp4",
    "w": 2304, "h": 1296, "bytes": 4194304,
    "codec": "h264", "fps": 15, "preRollMs": 2000
  },
  "audio": { "present": true, "key": "feeder-01/.../audio.aac" },  // optional, phase 5
  "device": {                                  // lightweight telemetry (OURS, stays private)
    "battery": 0.86, "batteryMv": 3950, "charging": true, "rssi": -58, "uptimeS": 1234,
    "fwVersion": "bc-fw-0.3.1", "tempC": 7.2
  }
}
```

Rules:
- Timestamps are **UTC ISO-8601**. The client localizes.
- The camera assigns `eventId` and all media keys; the cloud never renames them.
- Unknown fields must be ignored by the receiver (forward-compatible).

---

## 3. Visit record (cloud → client)

Stored in D1 and returned by the API. It is the **event JSON enriched** with the ID result.

```jsonc
{
  "schemaVersion": 1,
  "eventId": "evt_01JF...",
  "deviceId": "feeder-01",
  "startedAt": "2026-12-21T14:03:11.820Z",
  "durationMs": 7580,
  "media": {
    "stillUrl": "https://.../still.jpg",       // short-lived signed URL or via Access
    "clipUrl":  "https://.../clip.mp4",
    "thumbUrl": "https://.../thumb.jpg"         // cloud-generated small thumb
  },
  "id": {
    "status": "identified",                     // pending | identified | no_bird | unknown | error
    "species": [                                // ranked, best first
      { "speciesId": "northern_cardinal",
        "commonName": "Northern Cardinal",
        "sciName": "Cardinalis cardinalis",
        "confidence": 0.94 }
    ],
    "source": "haiku-5-5",                       // workers-ai | haiku-5-5 | local-classifier | birdnet
    "notes": "male, on left perch",             // optional free text from the multimodal pass
    "idedAt": "2026-12-21T14:03:24.100Z"
  },
  "flags": { "firstOfSpecies": false, "rare": false },
  "keep": false,
  "purgeAt": "2027-01-04T14:03:22.000Z"        // when the cleanup may delete it; absent when kept
}
```

`id.status`:
- `pending` — accepted, ID not run yet
- `no_bird` — the Workers AI gate found no bird (clip kept but not species-labeled)
- `identified` — at least one species above threshold
- `unknown` — bird present but below confidence threshold
- `error` — ID step failed (retryable)

---

## 4. REST API (cloud, consumed by firmware + client)

Base path `/v1`. All responses JSON. Auth in §5.

### Firmware-facing (device token)
| Method | Path | Purpose |
|---|---|---|
| `POST` | `/v1/events` | submit an event JSON (§2); returns upload targets for its media |
| `PUT`  | `/v1/upload/{key}` | (or presigned R2 URL) upload a media object |
| `POST` | `/v1/events/{eventId}/complete` | signal all media uploaded; triggers ID pipeline |
| `GET`  | `/v1/config` | device pulls its own config (zones, schedule, thresholds) |
| `POST` | `/v1/heartbeat` | liveness + telemetry (battery, rssi); carries settings both ways (§4a) |
| `GET`  | `/v1/link` | WebSocket upgrade; the camera holds this open while awake (§6a) |
| `GET`  | `/v1/live/push` | WebSocket upgrade; live video and sound while awake for viewers (§6a) |
| `PUT`  | `/v1/live` | latest 640×360 JPEG, about one a second, while nobody watches the video |

`POST /v1/events` response:
```jsonc
{ "eventId": "evt_...",
  "uploads": {                 // presigned PUTs, or relative paths to PUT via the Worker
    "keyframe": { "method": "PUT", "url": "https://.../still.jpg?sig=..." },
    "full":     { "method": "PUT", "url": "https://.../full.mp4" },   // only if keyframe.full was sent
    "clip":     { "method": "PUT", "url": "https://.../clip.mp4?sig=..." }
  },
  "ttlSeconds": 900 }
```

### Client-facing (user session via Access)
| Method | Path | Purpose |
|---|---|---|
| `GET` | `/v1/events?device=&cursor=&limit=&species=&media=clip\|photo&kept=1&birds=1` | paged visit list (newest first); `birds=1` leaves out `no_bird` |
| `PUT` | `/v1/events/{eventId}/keep` | `{"keep":bool}`: keep a visit from the automatic cleanup |
| `PUT` | `/v1/events/{eventId}/share` | create or renew a public link (`{"tz":"America/New_York"}` for the day shown); returns the visit with `share: {url, until}` |
| `DELETE` | `/v1/events/{eventId}/share` | end the link at once |
| `DELETE` | `/v1/events/{eventId}` | delete a visit and its media for good |
| `POST` | `/v1/events/bulk` | `{"ids":[…up to 50], "action":"keep"\|"unkeep"\|"delete"}`; ids that are gone are skipped |
| `GET` | `/v1/summary?device=&since=` | counts for the app: since `since` (start of the user's day), and the whole gallery |
| `GET` | `/v1/events/{eventId}` | one visit record (§3) |
| `GET` | `/v1/devices/{id}/battery?range=day\|week\|month` | battery voltage over time: `points: [{at, mv, charging, checkIns}]`, one per `stepS` seconds that had a check-in |
| `GET` | `/v1/species` | life-list: every species seen + counts + first/last seen |
| `GET` | `/v1/stats?range=day|week|season` | aggregates for charts (by hour, by species) |
| `GET` | `/v1/live` | returns the current live-view endpoint (WebRTC/HLS via Tunnel) |
| `POST`| `/v1/events/{eventId}/label` | user correction of a species (feeds future tuning) |
| `GET`, `PUT` | `/v1/devices/{deviceId}/settings` | the Settings page (§4a); `PUT` takes any subset |
| `GET` | `/v1/push/key` | `{key}` for signing up a browser; null = alerts are not set up |
| `PUT` | `/v1/devices/{deviceId}/alerts` | `{subscription, level: "new"\|"birds"\|"any"\|"off"}` (§4b); without `level` it only answers with the current one |
| `POST` | `/v1/devices/{deviceId}/alerts/test` | `{endpoint}`: send that browser an example |
| `GET` | `/v1/devices` | camera list + last heartbeat/battery |
| `POST`| `/v1/devices/{deviceId}/wake` | ask a camera to wake for a live look (§6a) |
| `GET` | `/v1/live/watch?device=` | WebSocket upgrade: live video and sound (§6a) |
| `GET` | `/v1/live/frame?device=` | the latest JPEG, for browsers that cannot decode the video |
| `POST`| `/v1/devices/{deviceId}/snap` | save a kept photo: the `image/jpeg` body (up to 2 MB, cut from the video by the client), or without one the latest JPEG; then 409 `no_live_frame` if older than 10 s |
| `POST`| `/v1/devices/{deviceId}/sound` | `{"sound":"chirp"\|"chime"\|"scare"\|"hawk"\|"whinny"\|"trill","volume":"quiet"\|"medium"\|"loud"}`: play it on the camera's speaker. Answers when it is over; 409 `asleep` or `busy`, 502 `failed` or `unknown`, 504 `no_answer` |
| `GET` | `/v1/devices/{deviceId}/link` | link status: connected now, last seen, queued wakes, `wakeable` (chip connected) |

Pagination is **cursor-based** on `eventId` (ULID). `limit` default 50, max 200.

---

## 6a. Live link (WebSocket) — the wake channel

One **Durable Object per camera** (`DeviceHub`, keyed by `deviceId`) holds the camera's WebSocket
and brokers wake commands. SQLite-backed, so it runs on the free Workers plan. This is a *command*
channel; live video has its own sockets, below. While the camera sleeps it is not connected, so a wake is
queued and delivered when it next connects (10-minute expiry, newest 20 kept). If the camera's Wi-Fi
chip is connected, it is told to power the camera on at once.

- **Wi-Fi chip → cloud** (`GET /v1/chip/{deviceId}`, through `wake-relay/`; see `firmware/SLEEP.md`):
  held while the camera sleeps. No bearer header: its first message is
  `{"method":"AUTH","accessToken":"<wake token>",...}`, answered `{"method":"AUTH_RESPONSE","code":0}`.
  Then `{"method":"KEEP_ALIVE",...}`. The cloud sends `{"method":"WAKE_UP"}`. The wake token is good for
  this only; STATE holds its SHA-256 (hex) as `chip:<deviceId>`.

- **Device → cloud** (`GET /v1/link`, device bearer, `Upgrade: websocket`): the agent dials this
  while awake and online and holds it open. Text frames, one JSON object each:
  - `{"t":"hello","fw":"<ver>","uptimeS":N}` once on connect
  - `{"t":"ping"}` every ~30 s (keep-alive; the hub replies `{"t":"pong"}`)
  - `{"t":"played","id":"<uuid>","error":""}` after a `play`; the error is `busy`, `unknown` or `failed`
- **Cloud → device:**
  - `{"t":"play","id":"<uuid>","sound":"<str>","volume":"<str>"}` — play a sound now. Never queued. The camera
    has the sounds itself (`agent/speaker`)
  - `{"t":"wake","id":"<uuid>","reason":"<str>","untilMs":N}` — stay awake ~`untilMs` and upload now
  - `{"t":"pong"}`
- **Client → cloud** (`POST /v1/devices/{deviceId}/wake`, Access). Body (all optional):
  `{"reason":"watch","ttlS":120}` (`ttlS` clamped 10..900). Response:
  `{"deviceConnected":bool,"delivered":bool,"queued":bool,"waking":bool,"id":"<uuid>"}` (`waking`: the chip was told).

### Live video and sound

After a wake the camera also opens `GET /v1/live/push` for as long as the wake lasts. The same Durable
Object passes its messages on unchanged to everybody on `GET /v1/live/watch` (at most 20).

- **Binary messages:** byte 0 is the kind, byte 1 flags, bytes 2–5 the time in ms since the camera
  started (big-endian), then the data.
  - kind 1: one H.264 frame, Annex B. Flag 1 marks a key frame, which carries its parameter sets, so
    size and codec are never assumed.
  - kind 2: 200 ms of sound, G.711 µ-law, 16 kHz mono.
- **Cloud → camera:** `{"t":"viewers","n":N,"hd":bool}` on connect and at each change. The camera sends video only
  while `n` > 0 and JPEGs (`PUT /v1/live`) only while it does not, because each JPEG interrupts the video.
  So a browser without WebCodecs sees no new pictures while somebody else watches the video.
- **Camera → cloud:** `{"t":"ping"}` every 30 s, answered `{"t":"pong"}`.
- **Viewer → cloud:** the number of messages received since the last report, as text (`"20"`), with an
  `h` after it (`"20h"`, or `"0h"` at once) while it wants large pictures; `&hd=1` on connect does the same. A viewer
  with more than 120 outstanding gets nothing until it has caught up, then goes on at a key frame.
- `hd` is true if any viewer wants large pictures; all then get 1920×1080 instead of 640×360. The change comes at a
  key frame, within about 2 s. The camera cannot stop its large stream again until it sleeps.
- A new viewer first gets the newest key frame and what followed it.

---

## 4a. Settings
Chosen in the app, stored by the cloud, used and checked by the camera.
```jsonc
{ "rev": 4,              // the cloud counts changes; 0 = the camera still uses birdcam.txt
  "motion": true,        // photos on motion
  "sensitivity": "high", // low | medium | high; not shown in the app, it made no difference
  "gapS": 30,            // 5..3600, least time between motion photos
  "clipS": 8,            // 0..20, 0 = photo only
  "sound": true }        // in clips and live view
```
- Each heartbeat reports the ones in use as `settings`. The answer has `settings` if any were chosen in the app.
  If they differ, the camera stores them and sends a second heartbeat before it may go to sleep.
- An awake camera is told `{"t":"settings"}` on its link (§6a) and then checks in at once.
- The camera refuses values outside the limits, and then goes on reporting the old `rev`.
- App: `{"camera": {…}, "region": "Ohio", "waiting": bool, "reportedAt": …}`. `region` stays in the cloud, where
  it goes into the prompt for naming birds.

## 4b. Alerts
Web Push notifications, sent after a visit was named (`cloud/src/alerts.ts`). Every phone or computer signs up for
itself.
- Levels: `new` (a bird species never named before), `birds`, `any` (also other animals, empty photos and visits
  that could not be named). At most one alert per device in 15 minutes; a new species always gets through.
- None for `trigger: "manual"`, for snaps from the app, or for visits that started over 30 minutes before upload.
- Message, encrypted for the one browser: `{title, body, visit: eventId, image: "/v1/media/…"}`. The app opens a
  visit from `#visit={eventId}`.

## 5. Auth

- **Device → cloud:** a long-lived **bearer token** per camera (`Authorization: Bearer
  <device-token>`), scoped to that `deviceId`. Rotatable. Stored on-device in `/config`
  (persisted, not world-readable). The device never holds user credentials.
- **User → cloud/client:** **Cloudflare Access** (email OTP or IdP) in front of the client
  app and all client-facing API routes. No passwords stored by us.
- **Media URLs:** either short-lived signed R2 URLs (preferred) or proxied through the
  Worker behind Access. Never public-by-default.

---

## 6. R2 storage layout

```
r2://birdcam/
  {deviceId}/{YYYY}/{MM}/{DD}/{eventId}/
      still.jpg          # the photo: 2000x1124 made from full.mp4, else the camera's own 1280x720
      full.mp4           # optional: one H.264 key frame, 2304x1296 (1920x1080 while live view is in HD)
      clip.mp4           # event clip with pre-roll
      thumb.jpg          # cloud-generated, for gallery grids
      audio.aac          # optional (phase 5)
```

- **Lifecycle:** a daily job in the Worker deletes visits and their media `RETENTION_DAYS` (14) after
  upload, except those with `keep` set. Do not add an R2 lifecycle rule: it cannot see `keep`.
- **Class A ops** (writes) are the scarce free-tier resource — one event = ~3 writes; stays
  well under 1M/month at feeder scale.

---

## 7. Species identification contract (cloud internal)

The ID step is pluggable; whatever runs must return the `id` block of §3. Order of
preference, each falling through on low confidence:
1. **Workers AI** generic gate → `no_bird` short-circuit (free).
2. **Local classifier** or **Haiku 5.5** → ranked species + confidence.
3. **Haiku 5.5** multimodal pass may add `notes` (free-text scene description).

**Confidence threshold** (config, default `0.60`): below it, `status = unknown`.
**Keyframe sent to a model** is downsized to a long edge ≤ ~768 px to control token cost.

---

## 8. Versioning & compatibility

- Every payload carries `schemaVersion`. A receiver rejects a **higher major** it does not
  understand with HTTP 409 and a `{ "error": "schema_too_new", "supported": 1 }` body.
- Additive fields do **not** bump the version; removals/renames do.
- The device learns the cloud's supported version from `GET /v1/config`.
