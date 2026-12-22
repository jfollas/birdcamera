-- One row per heartbeat, to follow battery drain and Wi-Fi signal over time.
CREATE TABLE IF NOT EXISTS telemetry (
  device_id  TEXT NOT NULL,
  at         TEXT NOT NULL,      -- ISO-8601 UTC
  battery    REAL,               -- 0..1 as the camera estimates it (unreliable; prefer battery_mv)
  battery_mv INTEGER,
  charging   INTEGER,
  rssi       INTEGER,
  uptime_s   INTEGER,
  PRIMARY KEY (device_id, at)
);
