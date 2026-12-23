-- One row per phone or computer that wants alerts (src/alerts.ts).
CREATE TABLE IF NOT EXISTS push_subs (
  endpoint   TEXT PRIMARY KEY,   -- where its browser maker takes messages for it
  device_id  TEXT NOT NULL,      -- the camera
  p256dh     TEXT NOT NULL,      -- its public key: only it can read the alerts
  auth       TEXT NOT NULL,
  level      TEXT NOT NULL,      -- new | birds | any
  user       TEXT NOT NULL,
  origin     TEXT NOT NULL,      -- the app's address when it signed up
  last_at    INTEGER,            -- epoch ms of its last alert
  last_event TEXT
);
CREATE INDEX IF NOT EXISTS push_subs_device ON push_subs(device_id);

-- Every species ever named. Visits cannot tell, as they are deleted after a while.
CREATE TABLE IF NOT EXISTS species_seen (
  device_id  TEXT NOT NULL,
  species_id TEXT NOT NULL,
  first_at   TEXT NOT NULL,
  PRIMARY KEY (device_id, species_id)
);
INSERT OR IGNORE INTO species_seen (device_id, species_id, first_at)
  SELECT v.device_id, s.species_id, MIN(v.started_at) FROM visits v JOIN visit_species s ON s.event_id = v.event_id AND s.rank = 1
   WHERE v.status = 'identified' GROUP BY v.device_id, s.species_id;
