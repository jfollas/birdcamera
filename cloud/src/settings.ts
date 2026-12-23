// Settings from the web app (INTERFACES.md §4a). The camera gets them with the answer to a heartbeat, checks
// them itself, and reports the ones it uses.
import { accessUser } from "./auth";
import { Env } from "./types";
import { HttpError, json, nowIso } from "./util";

export interface CameraSettings {
  motion: boolean; // photos on motion
  sensitivity: "low" | "medium" | "high" | ""; // "" only from a camera with a number of its own
  gapS: number; // least time between motion photos
  clipS: number; // 0 = photos only
  sound: boolean; // in clips and live view
}

// The camera's own defaults.
const DEFAULTS: CameraSettings = { motion: false, sensitivity: "high", gapS: 30, clipS: 8, sound: true };

const int = (lo: number, hi: number) => (v: unknown) => Number.isInteger(v) && (v as number) >= lo && (v as number) <= hi;
const bool = (v: unknown) => typeof v === "boolean";
// The camera refuses anything outside the same limits (agent/settings.go).
const VALID: { [K in keyof CameraSettings]: (v: unknown) => boolean } = {
  motion: bool,
  sensitivity: (v) => v === "low" || v === "medium" || v === "high",
  gapS: int(5, 3600),
  clipS: int(0, 20),
  sound: bool,
};
const KEYS = Object.keys(VALID) as (keyof CameraSettings)[];
// It goes into the prompt for naming birds, so: a place name and nothing else.
const REGION = /^[\p{L}\p{M} .,'’()-]{0,60}$/u;

interface Row {
  rev: number;
  wanted: string | null;
  region: string;
  reported: string | null;
  reported_at: string | null;
}

async function load(env: Env, device: string): Promise<Row | null> {
  return env.DB.prepare(`SELECT rev, wanted, region, reported, reported_at FROM settings WHERE device_id=?`)
    .bind(device)
    .first<Row>();
}

function view(row: Row | null) {
  const reported = row?.reported ? (JSON.parse(row.reported) as CameraSettings & { rev: number }) : null;
  const wanted = row?.wanted ? (JSON.parse(row.wanted) as CameraSettings) : null;
  const camera = {} as Record<string, unknown>;
  for (const k of KEYS) camera[k] = (wanted ?? reported ?? DEFAULTS)[k];
  return {
    camera: camera as unknown as CameraSettings,
    region: row?.region ?? "",
    // The camera has not confirmed the last change yet.
    waiting: !!wanted && reported?.rev !== row!.rev,
    reportedAt: row?.reported_at ?? null,
  };
}

export async function getSettings(req: Request, env: Env, device: string): Promise<Response> {
  await accessUser(req, env);
  checkDevice(device);
  return json(view(await load(env, device)));
}

/** Change some of them: any of the camera's, and `region`. */
export async function putSettings(req: Request, env: Env, device: string): Promise<Response> {
  await accessUser(req, env);
  checkDevice(device);
  const body = (await req.json().catch(() => null)) as Record<string, unknown> | null;
  if (!body || typeof body !== "object" || Array.isArray(body)) throw new HttpError(400, "bad_settings");
  const { region, ...camera } = body;
  for (const [k, v] of Object.entries(camera)) {
    if (!Object.hasOwn(VALID, k) || !VALID[k as keyof CameraSettings](v)) throw new HttpError(400, "bad_settings", { field: k });
  }
  if (region !== undefined) {
    if (typeof region !== "string" || !REGION.test(region.trim())) throw new HttpError(400, "bad_settings", { field: "region" });
    await env.DB.prepare(
      `INSERT INTO settings (device_id, region) VALUES (?1,?2) ON CONFLICT(device_id) DO UPDATE SET region=?2`,
    )
      .bind(device, region.trim())
      .run();
  }
  if (Object.keys(camera).length) {
    const now = view(await load(env, device)).camera;
    const next = { ...now, ...camera };
    next.sensitivity ||= DEFAULTS.sensitivity;
    await env.DB.prepare(
      `INSERT INTO settings (device_id, rev, wanted) VALUES (?1,1,?2)
       ON CONFLICT(device_id) DO UPDATE SET rev=rev+1, wanted=?2`,
    )
      .bind(device, JSON.stringify(next))
      .run();
    // If it is awake it checks in at once, else when it next wakes.
    await env.DEVICE_HUB.get(env.DEVICE_HUB.idFromName(device)).fetch("https://hub/settings", { method: "POST" });
  }
  return json(view(await load(env, device)));
}

/** Store what the camera says it uses. Returns what it should use, or undefined if nothing was chosen. */
export async function syncSettings(env: Env, device: string, reported: unknown): Promise<unknown> {
  if (!reported || typeof reported !== "object") return undefined; // an older program
  const r = reported as Record<string, unknown>;
  const clean: Record<string, unknown> = { rev: Number.isSafeInteger(r.rev) ? r.rev : 0 };
  for (const k of KEYS) clean[k] = VALID[k](r[k]) ? r[k] : k === "sensitivity" ? "" : DEFAULTS[k];
  const row = await env.DB.prepare(
    `INSERT INTO settings (device_id, reported, reported_at) VALUES (?1,?2,?3)
     ON CONFLICT(device_id) DO UPDATE SET reported=?2, reported_at=?3 RETURNING rev, wanted`,
  )
    .bind(device, JSON.stringify(clean), nowIso())
    .first<{ rev: number; wanted: string | null }>();
  return row?.wanted ? { ...JSON.parse(row.wanted), rev: row.rev } : undefined;
}

export async function regionOf(env: Env, device: string): Promise<string> {
  return (await load(env, device))?.region ?? "";
}

function checkDevice(device: string): void {
  if (!/^[\w-]{1,64}$/.test(device)) throw new HttpError(400, "bad_device");
}
