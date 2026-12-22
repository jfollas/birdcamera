# Birdfeeder Camera — Self-Hosted, Cloud-Optional

A project to repurpose a rooted **VicoHome CG625A3** battery camera (Ingenic T23) into a
**bird-feeder camera** that runs on infrastructure *we* own: live video on demand, event
clips, AI bird/animal identification, and a species log — with **no vendor cloud, no
telemetry off to third parties, and near-zero operating cost**.

This repository holds the **specifications** for the three independently-buildable
components. Each lives in its own folder and can be developed, versioned, and deployed on
its own schedule. They agree on the contracts defined in [`INTERFACES.md`](INTERFACES.md).

```
birdcamera/
├── README.md          ← you are here (overview, architecture, roadmap, cost)
├── INTERFACES.md      ← SHARED CONTRACT: event schema, REST API, auth, storage layout
├── firmware/          ← on-device software (the camera itself)
│   └── SPEC.md
├── cloud/             ← Cloudflare stack (storage, ID, API, auth)
│   └── SPEC.md
├── client/            ← web/PWA app (live view, gallery, life-list, stats)
│   └── SPEC.md
│
├── fw_analysis/       ← (existing) reverse-engineering: extracted rootfs, dev_app, tools
├── flash_backup/      ← (existing) full 16 MB flash backup + carved partitions
└── logs/              ← (existing) serial capture
```

> The reverse-engineering that makes this possible (root access, firmware decryption,
> flash backup, keep-awake, local networking) is recorded in `fw_analysis/` and in the
> project memory file. The `firmware/` spec builds directly on those findings.

---

## Architecture at a glance

```
   ┌─────────────────────────────┐
   │  CAMERA  (firmware/)         │
   │  Ingenic T23 · rooted        │
   │                              │
   │  • capture + pre-roll buffer │
   │  • motion / zone trigger     │
   │  • H.264 clip + keyframe     │
   │  • local RTSP / WebRTC       │
   │  • SD buffer (store-&-fwd)   │
   │  • upload agent (HTTPS)      │
   │  • power policy              │
   │  • NO vendor cloud           │
   └───────────┬─────────────────┘
               │  HTTPS (keyframe + clip + event JSON)
               │  outbound only, bearer-token auth
               ▼
   ┌─────────────────────────────┐        ┌───────────────────────┐
   │  CLOUD  (cloud/)            │        │  CLIENT  (client/)     │
   │  Cloudflare — free tier     │        │  web app / PWA         │
   │                              │        │                        │
   │  • Ingest Worker            │◄──────►│  • live view           │
   │  • R2  (clips / stills)     │  REST  │  • event gallery       │
   │  • Workers AI  bird gate    │  +WS   │  • species life-list   │
   │  • Haiku 5.5  species ID    │        │  • stats / charts      │
   │  • D1  (visit log)          │        │  • notifications       │
   │  • Tunnel (remote live)     │        │                        │
   │  • Access (auth)            │        │  served by Pages/Worker│
   └─────────────────────────────┘        └───────────────────────┘
```

**Dataflow (one bird visit):**
1. Camera's motion detector fires on the feeder zone; a clip is cut *with pre-roll*.
2. Camera picks the sharpest keyframe, writes both to SD, then uploads keyframe + clip +
   an **event JSON** to the Ingest Worker (store-and-forward if offline).
3. Worker stores media in **R2**, runs a cheap **Workers AI** "bird / not-bird" gate.
4. If a bird is present, one **Claude Haiku 5.5** call returns species + confidence.
5. Worker writes the visit to **D1** and (optionally) pushes a notification.
6. Client reads the log/media through the API; live view goes through the **Tunnel**.

---

## Design principles

1. **Local-first.** The camera must deliver live video and record to SD with the internet
   down. The cloud is an *enhancement* (identification, remote access, archive), never a
   dependency for core function.
2. **Outbound-only, least-privilege.** The camera opens connections *out* to our cloud
   with a scoped token. It is never reachable from the public internet; remote access is
   mediated by Cloudflare Tunnel + Access.
3. **No third-party cloud, no telemetry.** All stock VicoHome/addx cloud, MQTT, frp
   tunnel, and the hardcoded Chinese DNS fallbacks are disabled or firewalled.
4. **Near-zero cost.** Everything but species-ID fits Cloudflare's free tier at feeder
   scale; species-ID is either free (self-hosted) or ~$1/month (Haiku 5.5). See below.
5. **Clips, not streams, to the AI.** Identification runs on a single downsized keyframe
   per event — the rule that keeps AI cost in the pennies.
6. **Reversible.** A verified 16 MB flash backup exists; the device can always be restored
   to stock.

---

## Phased roadmap

The phases are ordered so that something useful works at the end of each, and so the three
components can progress in parallel once the contract in `INTERFACES.md` is fixed.

| Phase | Goal | firmware | cloud | client |
|---|---|---|---|---|
| **0 — Foundation** | Persistent root, no cloud, stays reachable | persistence via `/config/app.sh`, SSH/telnet, block stock cloud + CN DNS, keep-awake policy | — | — |
| **1 — Local live** | Watch the feeder on the LAN | local RTSP/WebRTC up, fixed IP | — | minimal LAN live-view page |
| **2 — Events to R2** | Clips land in our storage | motion trigger + pre-roll, clip+keyframe, upload agent, SD store-&-forward | Ingest Worker + R2 + D1, Access | gallery reads events |
| **3 — Identification** | Birds get names | (send keyframe only) | Workers AI gate + Haiku 5.5 ID, notifications | species shown, life-list, stats |
| **4 — Remote + polish** | Use it from anywhere | power tuning (solar/battery) | Tunnel remote live, retention lifecycle | PWA, push notifications, highlight reels |
| **5 — Audio (optional)** | Sound-based ID | expose audio track | BirdNET worker (needs always-on host) | audio badges on events |

---

## Operating cost (feeder scale)

| Layer | Cost |
|---|---|
| R2, Workers, D1, KV, Tunnel, Access | **$0** — within free tier if media is pruned (30-day lifecycle) |
| Workers AI bird/no-bird gate | **$0** — within 10,000 free Neurons/day |
| Species ID — self-hosted classifier | **$0** (requires an always-on home box) |
| Species ID — Claude Haiku 5.5 | **~$0.0001 / bird** → ~$0.15/mo quiet, ~$0.60/mo typical, ~$3/mo very busy |

**Pivot question:** if an always-on machine exists at home, the whole system can be
**$0/month** (self-hosted AI). If not, it stays fully serverless at **under ~$1/month**.
Verify live prices: [Cloudflare](https://developers.cloudflare.com/workers-ai/platform/pricing/) ·
[Claude](https://platform.claude.com/docs/en/about-claude/pricing).

---

## Hardware summary (the thing on the bench)

| | |
|---|---|
| SoC | Ingenic T23 (XBurst MIPS), kernel Linux 3.10.14-Archon |
| Board / platform | CG625A3 · VicoHome / addx.ai "A4X" · build ZRT (Zeratul fast-boot) |
| Sensor | GC3003 (~3 MP), IR-cut + IR LEDs (night vision) |
| Power | Battery + solar; always-on WiFi/MCU module (WF-A2131, Hi3861L-class) power-gates the T23; sub-MCU HC32L110 brokers sleep/wake |
| Radio | Wi-Fi via the Hi3861 module over a custom `hichannel` link (NOT a standard Linux wifi device) |
| Audio | Mic + speaker (two-way); siren |
| Extras | Floodlight, PTZ hooks (model-dependent) |
| Storage | microSD; 16 MB SPI-NOR flash (full backup captured) |
| USB-C | dwc2 OTG — charging by default; UVC-webcam / RNDIS-ethernet gadget modes available |
| Access | root via serial (vendor default login) and telnet; `/config` (jffs2) is writable and persists |

See each component's `SPEC.md` for detail, and `INTERFACES.md` for the contracts that bind
them together.
