// ID pipeline — Queue consumer (INTERFACES.md §7, cloud SPEC §3.2). Pluggable backend.
import { Env, IdJob, IdOutcome, IdStatus, SpeciesGuess } from "./types";
import { regionOf } from "./settings";
import { downsizeForModel, makeThumbKey } from "./storage";

export async function processJob(env: Env, job: IdJob): Promise<IdOutcome> {
  const buf = await downsizeForModel(env, job.stillKey);
  if (!buf) {
    return finish(env, job, "error", [], "still_missing");
  }

  // 1) Free Workers AI gate: short-circuit obvious non-bird frames. The model works at 224x224, so the
  // thumbnail will do and costs far less processor time to pass on.
  if (env.GATE_MODEL) {
    const thumb = await env.BUCKET.get(makeThumbKey(job.stillKey));
    if (!(await birdLikely(env, thumb ? await thumb.arrayBuffer() : buf))) {
      return finish(env, job, "no_bird", [], undefined, "workers-ai");
    }
  }

  // 2) Species ID via the configured backend.
  const { species, notes, source } =
    env.ID_BACKEND === "local" ? await identifyLocal(env, buf) : await identifyHaiku(env, buf, await regionOf(env, job.deviceId));

  species.sort((a, b) => b.confidence - a.confidence);
  const top = species[0];
  const threshold = Number(env.CONF_THRESHOLD) || 0.6;
  const status: IdStatus = !top ? "unknown" : top.confidence >= threshold ? "identified" : "unknown";

  return finish(env, job, status, species, notes, source);
}

async function birdLikely(env: Env, buf: ArrayBuffer): Promise<boolean> {
  // resnet-50 returns [{label, score}]. ImageNet has ~59 bird classes; match loosely.
  // TODO(gate): swap for a purpose-built detector, or drop the gate and let the species pass decide.
  const out = (await env.AI.run(env.GATE_MODEL as any, {
    image: [...new Uint8Array(buf)],
  })) as unknown as Array<{ label: string; score: number }>;
  const top = out.slice(0, 5);
  const BIRD =
    /bird|finch|jay|magpie|chickadee|titmouse|sparrow|robin|cardinal|wren|warbler|woodpecker|nuthatch|junco|grosbeak|bunting|starling|dove|pigeon|hummingbird|jackdaw|bulbul|ouzel|coucal|lorikeet|macaw|cockatoo|kite|vulture|hen|quail|partridge|chickadee|goldfinch|squirrel|chipmunk/i;
  return top.some((t) => BIRD.test(t.label));
}

interface IdResult {
  species: SpeciesGuess[];
  notes?: string;
  source: string;
}

const ID_SCHEMA = {
  type: "object",
  properties: {
    species: {
      type: "array",
      items: {
        type: "object",
        properties: {
          speciesId: { type: "string", description: "lower_snake_case common name" },
          commonName: { type: "string" },
          sciName: { type: "string" },
          confidence: { type: "number", description: "0 to 1" },
          bird: { type: "boolean", description: "false for a squirrel, person or other non-bird" },
        },
        required: ["speciesId", "commonName", "sciName", "confidence", "bird"],
        additionalProperties: false,
      },
    },
    notes: { type: "string", description: "short scene note" },
  },
  required: ["species", "notes"],
  additionalProperties: false,
};

async function identifyHaiku(env: Env, buf: ArrayBuffer, region: string): Promise<IdResult> {
  if (!env.ANTHROPIC_API_KEY) throw new Error("ANTHROPIC_API_KEY not set");
  const b64 = base64(buf);
  const prompt = [
    "Identify the bird or animal in this backyard feeder photo.",
    "List up to 3 candidates, best first, confidence 0..1. If no animal is present, return an empty species array.",
    ...(region
      ? [
          `The feeder is in ${region}, and it is ${new Date().toLocaleString("en-US", { month: "long" })}.`,
          "Prefer species that occur there at this time of year, unless the picture clearly shows another.",
        ]
      : []),
  ].join(" ");

  const resp = await fetch("https://api.anthropic.com/v1/messages", {
    method: "POST",
    headers: {
      "x-api-key": env.ANTHROPIC_API_KEY,
      "anthropic-version": "2023-06-01",
      "content-type": "application/json",
    },
    body: JSON.stringify({
      model: env.AI_MODEL, // claude-haiku-5-5
      // Haiku 5.5 thinks by default and thinking counts toward max_tokens, so leave headroom.
      max_tokens: 4000,
      output_config: { effort: "low", format: { type: "json_schema", schema: ID_SCHEMA } },
      messages: [
        {
          role: "user",
          content: [
            { type: "image", source: { type: "base64", media_type: "image/jpeg", data: b64 } },
            { type: "text", text: prompt },
          ],
        },
      ],
    }),
  });
  if (!resp.ok) throw new Error(`anthropic ${resp.status}: ${await resp.text()}`);
  const data = (await resp.json()) as {
    stop_reason: string;
    usage?: unknown;
    content: Array<{ type: string; text?: string }>;
  };
  console.log("haiku", data.stop_reason, JSON.stringify(data.usage));
  if (data.stop_reason !== "end_turn") throw new Error(`haiku stopped early: ${data.stop_reason}`);
  const text = data.content.find((c) => c.type === "text")?.text ?? "{}";
  const parsed = JSON.parse(text) as { species?: SpeciesGuess[]; notes?: string };
  return { species: parsed.species ?? [], notes: parsed.notes, source: "haiku-5-5" };
}

async function identifyLocal(env: Env, buf: ArrayBuffer): Promise<IdResult> {
  if (!env.LOCAL_ID_URL) throw new Error("LOCAL_ID_URL not set");
  const resp = await fetch(env.LOCAL_ID_URL, {
    method: "POST",
    headers: { "content-type": "image/jpeg" },
    body: buf,
  });
  if (!resp.ok) throw new Error(`local-id ${resp.status}`);
  const parsed = (await resp.json()) as { species?: SpeciesGuess[]; notes?: string };
  return { species: parsed.species ?? [], notes: parsed.notes, source: "local-classifier" };
}

async function finish(
  env: Env,
  job: IdJob,
  status: IdStatus,
  species: SpeciesGuess[],
  notes?: string,
  source?: string,
): Promise<IdOutcome> {
  const idedAt = new Date().toISOString();
  const stmts: D1PreparedStatement[] = [
    env.DB.prepare(
      `UPDATE visits SET status=?, id_source=?, id_notes=?, ided_at=? WHERE event_id=?`,
    ).bind(status, source ?? null, notes ?? null, idedAt, job.eventId),
    env.DB.prepare(`DELETE FROM visit_species WHERE event_id=?`).bind(job.eventId),
  ];
  species.slice(0, 3).forEach((s, i) => {
    stmts.push(
      env.DB.prepare(
        `INSERT INTO visit_species (event_id, rank, species_id, common_name, sci_name, confidence)
         VALUES (?,?,?,?,?,?)`,
      ).bind(job.eventId, i + 1, s.speciesId, s.commonName ?? null, s.sciName ?? null, s.confidence),
    );
  });
  await env.DB.batch(stmts);

  const top = species[0];
  const bird = !!top && top.bird !== false;
  let isNew = false;
  if (status === "identified" && bird) {
    const r = await env.DB.prepare(`INSERT OR IGNORE INTO species_seen (device_id, species_id, first_at) VALUES (?,?,?)`)
      .bind(job.deviceId, top.speciesId, idedAt)
      .run();
    isNew = r.meta.changes > 0;
  }
  return { status, name: top && (top.commonName || top.speciesId), bird, isNew, notes };
}

function base64(buf: ArrayBuffer): string {
  let s = "";
  const bytes = new Uint8Array(buf);
  for (let i = 0; i < bytes.length; i += 0x8000) {
    s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(s);
}
