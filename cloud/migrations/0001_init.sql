-- Birdcam D1 schema (INTERFACES.md §3, cloud/SPEC.md §4). Contract schemaVersion = 1.

-- visits: one row per event (ingest inserts 'pending'; ID worker enriches)
CREATE TABLE IF NOT EXISTS visits (
  event_id     TEXT PRIMARY KEY,      -- "evt_" + ULID, time-sortable (doubles as cursor)
  device_id    TEXT NOT NULL,
  started_at   TEXT NOT NULL,         -- ISO-8601 UTC
  ended_at     TEXT,
  duration_ms  INTEGER,
  trigger      TEXT,
  zone         TEXT,
  status       TEXT NOT NULL,         -- pending|queued|no_bird|identified|unknown|error|failed
  still_key    TEXT,
  clip_key     TEXT,
  thumb_key    TEXT,
  audio_key    TEXT,
  id_source    TEXT,
  id_notes     TEXT,
  ided_at      TEXT,
  battery      REAL,
  rssi         INTEGER,
  fw_version   TEXT,
  temp_c       REAL,
  keep         INTEGER NOT NULL DEFAULT 0,  -- pin from 30-day lifecycle deletion
  created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS visits_device_time ON visits(device_id, event_id DESC);
CREATE INDEX IF NOT EXISTS visits_status ON visits(status);

-- visit_species: ranked guesses, many per visit
CREATE TABLE IF NOT EXISTS visit_species (
  event_id    TEXT NOT NULL REFERENCES visits(event_id) ON DELETE CASCADE,
  rank        INTEGER NOT NULL,
  species_id  TEXT NOT NULL,
  common_name TEXT,
  sci_name    TEXT,
  confidence  REAL NOT NULL,
  PRIMARY KEY (event_id, rank)
);
CREATE INDEX IF NOT EXISTS vs_species ON visit_species(species_id);

-- labels: user corrections (feedback loop)
CREATE TABLE IF NOT EXISTS labels (
  event_id   TEXT NOT NULL,
  species_id TEXT NOT NULL,
  user       TEXT,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
CREATE INDEX IF NOT EXISTS labels_event ON labels(event_id);

-- devices: last-seen telemetry (heartbeat + ingest updates)
CREATE TABLE IF NOT EXISTS devices (
  device_id    TEXT PRIMARY KEY,
  last_seen    TEXT,
  battery      REAL,
  charging     INTEGER,
  rssi         INTEGER,
  fw_version   TEXT,
  temp_c       REAL
);
