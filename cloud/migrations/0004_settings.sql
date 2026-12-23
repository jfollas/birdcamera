-- What the web app's Settings page chose, and what the camera says it is using.
CREATE TABLE IF NOT EXISTS settings (
  device_id   TEXT PRIMARY KEY,
  rev         INTEGER NOT NULL DEFAULT 0,  -- counts changes to "wanted"
  wanted      TEXT,                        -- JSON CameraSettings, NULL = never set here
  region      TEXT NOT NULL DEFAULT '',    -- used by the cloud only, for naming birds
  reported    TEXT,                        -- JSON CameraSettings with rev, from the last check-in
  reported_at TEXT
);
