# Client Component Spec

The user-facing app: **live view, event gallery, species life-list, stats, notifications**.
A web app (installable **PWA**) served from Cloudflare Pages/Workers, authenticated by
Cloudflare Access.

> Reads the shared [`../INTERFACES.md`](../INTERFACES.md). Talks only to the cloud's
> client-facing REST API (§4) — never directly to the camera.

---

## 1. Purpose & scope

Make the feeder delightful to watch and to look back on. The client is a **thin consumer**
of the cloud API: it holds no secrets beyond the Access session, does no identification, and
degrades gracefully when the camera is asleep or offline.

Out of scope: capture (firmware), storage/ID/auth issuance (cloud).

---

## 2. Platform

- **Web / PWA** first: one codebase, installable on phone and desktop, push notifications
  via the Web Push API. No app-store friction.
- Served from **Cloudflare Pages** (or a Worker) behind **Access**; same origin as the API
  avoids CORS and keeps the Access session simple.
- Framework: a light SPA (e.g., SvelteKit/React) — choice deferred to implementation; the
  spec constrains behavior, not framework.

---

## 3. Views (feature requirements)

### 3.1 Live (Phase 1 LAN, Phase 4 remote)
- `CLI-1` Low-latency live view via **WebRTC**; fall back to HLS/RTSP-over-WS if needed.
- `CLI-2` Show **camera state**: online/asleep, battery %, charging, signal. If asleep in an
  eco/balanced power mode, show "sleeping — wakes on motion" rather than a dead player.
- `CLI-3` LAN direct when on the home network; **Tunnel** URL (from `GET /v1/live`) when remote.
- `CLI-4` Snapshot button; optional "keep awake for N minutes" request (if firmware allows).

### 3.2 Gallery / timeline (Phase 2)
- `CLI-5` Reverse-chronological grid of visits using `thumbUrl`; infinite scroll via
  **cursor pagination** (`INTERFACES.md` §4).
- `CLI-6` Each card: thumbnail, time (localized), species chip + confidence, duration.
- `CLI-7` Tap → detail: play the **clip**, full still, all ranked guesses, `notes`, telemetry.
- `CLI-8` **Filters:** by species, date range, "first-of-species", "rare", "favorites".
- `CLI-9` Favorite/pin a visit (sets `keep` so the cloud won't expire it).
- `CLI-10` Handle `status` states gracefully: `pending`/`queued` → "identifying…";
  `no_bird` → hide by default (toggle to show); `unknown` → "unidentified visitor".

### 3.3 Species life-list (Phase 3)
- `CLI-11` A "life list": every species ever seen, with count, first-seen, last-seen, best
  photo. The signature feature of a bird cam.
- `CLI-12` Species page: all visits of that species, trend over time, best stills.

### 3.4 Stats & charts (Phase 3)
- `CLI-13` Activity by hour-of-day, by day, by season; visits per species (bar), new-species
  timeline. Use the `dataviz` guidance for accessible, consistent charts.
- `CLI-14` Data comes from `GET /v1/stats`; the client renders, the cloud aggregates.

### 3.5 Notifications (Phase 3–4)
- `CLI-15` Opt-in **Web Push**: "A Northern Cardinal just visited," with the thumbnail.
- `CLI-16` Alert rules the user controls: all visits / only new species / only rare / quiet
  hours. Rules stored server-side (simple KV), surfaced in settings.

### 3.6 Correction / feedback (Phase 3)
- `CLI-17` "Not a cardinal?" → `POST /v1/events/{id}/label` with the right species; feeds the
  correction log for future tuning and fixes the life-list immediately.

### 3.7 Settings (Phase 2+)
- `CLI-18` Camera config surfaced from/to cloud config: detection zones (draw on a still),
  schedule, sensitivity, power mode, confidence threshold.
- `CLI-19` Device list with per-camera health (`GET /v1/devices`).

---

## 4. Non-functional

- `CLI-20` **Local-first feel:** cache the last gallery page and life-list (service worker)
  so the app opens instantly and shows *something* offline.
- `CLI-21` **No secrets in the client** beyond the Access session; all media via signed URLs
  the API returns.
- `CLI-22` **Accessible:** keyboard nav, alt text (use `id.notes`/species as captions),
  color choices per `dataviz` palette, light/dark.
- `CLI-23` **Cheap to serve:** static assets on Pages' CDN; no server rendering required;
  thumbnails (not clips) drive the grid to keep data light.
- `CLI-24` **Forward-compatible:** ignore unknown response fields; show a gentle banner if
  the API reports a newer `schemaVersion` than the client knows.

---

## 5. Information architecture

```
/                → Live (default) + "recent visits" strip
/gallery         → timeline grid + filters
/event/:id       → clip player + full detail + correct-species
/species         → life-list
/species/:id     → one species' visits + trend
/stats           → charts
/settings        → zones, schedule, power, notifications, devices
```

---

## 6. Open questions

- Framework choice (SvelteKit vs. React/Next-on-Pages) — pick for bundle size + PWA ease.
- WebRTC signaling path for remote: through a Worker, or a dedicated signaling endpoint over
  the Tunnel? (Coordinate with `cloud/SPEC.md` §7 and `firmware/SPEC.md` §4.2.)
- Zone editor: draw on a recent still fetched from the API — needs a representative frame
  endpoint (add to the contract if so).

---

## 7. Deliverables

- PWA served from Pages/Worker behind Access.
- Views in §3, consuming only `INTERFACES.md` §4 client routes.
- Service-worker caching + Web Push.
- Charts per the `dataviz` skill; accessible, light/dark.
