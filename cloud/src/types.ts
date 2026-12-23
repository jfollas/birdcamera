import type { ShareService } from "./share";

/// Shared types + bindings. Payload shapes mirror ../../INTERFACES.md.

export interface Env {
  // bindings
  BUCKET: R2Bucket;
  DB: D1Database;
  TOKENS: KVNamespace; // key: device token string -> value: deviceId
  STATE: KVNamespace; // small hot state: per-device config override, heartbeat cache
  DEVICE_HUB: DurableObjectNamespace; // per-camera WebSocket link + wake queue (hub.ts)
  AI: Ai;
  MEDIA?: MediaBinding; // turns full-size video frames into JPEGs (storage.ts); optional
  SHARES?: ShareService; // public links (share.ts); optional
  // vars
  SCHEMA_VERSION: string;
  ID_BACKEND: "haiku" | "local" | string;
  CONF_THRESHOLD: string;
  AI_MODEL: string;
  GATE_MODEL: string;
  LOCAL_ID_URL: string;
  RARE_SPECIES: string;
  SHARE_DAYS: string; // how long a public link lasts
  RETENTION_DAYS: string; // visits not marked "keep" are deleted this many days after upload
  // Cloudflare Access, set as secrets to keep account details out of the repo
  ACCESS_TEAM_URL?: string; // https://<team>.cloudflareaccess.com
  ACCESS_AUD?: string; // the Access application's audience tag
  // secret
  ANTHROPIC_API_KEY?: string;
  PUSH_KEY?: string; // signs alerts (scripts/push-key.mjs); without it there are none
  PUSH_HOSTS?: string; // more push services to allow, for tests
}

export const SCHEMA_VERSION = 1;

/** Event JSON posted by the camera (INTERFACES.md §2). */
export interface EventInput {
  schemaVersion: number;
  eventId: string;
  deviceId: string;
  startedAt: string;
  endedAt?: string;
  durationMs?: number;
  trigger?: string;
  zone?: string;
  keyframe?: MediaRef & { sharpness?: number; full?: MediaRef };
  clip?: MediaRef & { codec?: string; fps?: number; preRollMs?: number };
  audio?: { present: boolean; key?: string };
  device?: {
    battery?: number;
    charging?: boolean;
    rssi?: number;
    fwVersion?: string;
    tempC?: number;
  };
}

export interface MediaRef {
  key: string;
  w?: number;
  h?: number;
  bytes?: number;
}

export type IdStatus =
  | "pending"
  | "queued"
  | "no_bird"
  | "identified"
  | "unknown"
  | "error"
  | "failed"; // inline ID threw (e.g. backend down); no auto-retry

export interface SpeciesGuess {
  speciesId: string;
  commonName?: string;
  sciName?: string;
  confidence: number;
  bird?: boolean; // false for squirrels and the like; not stored
}

/** What naming a visit came to. */
export interface IdOutcome {
  status: IdStatus;
  name?: string; // of the best guess
  bird: boolean;
  isNew: boolean; // a bird species never named before on this camera
  notes?: string;
}

/** Visit record returned to the client (INTERFACES.md §3). */
export interface VisitRecord {
  schemaVersion: number;
  eventId: string;
  deviceId: string;
  startedAt: string;
  durationMs?: number;
  media: { stillUrl?: string; clipUrl?: string; thumbUrl?: string };
  id: {
    status: IdStatus;
    species: SpeciesGuess[];
    source?: string;
    notes?: string;
    idedAt?: string;
  };
  flags: { firstOfSpecies: boolean; rare: boolean };
  keep: boolean;
  purgeAt?: string; // when the cleanup may delete it; absent when kept
  share?: { url: string; until: string }; // the public link, while there is one
}

/** Work item for the ID pipeline (run inline from /complete). */
export interface IdJob {
  eventId: string;
  deviceId: string;
  stillKey: string;
}
