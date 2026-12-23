package main

// Payload shapes mirror ../../INTERFACES.md §2. Field order/JSON tags must match the contract.

const SchemaVersion = 1

type MediaRef struct {
	Key   string `json:"key"`
	W     int    `json:"w,omitempty"`
	H     int    `json:"h,omitempty"`
	Bytes int64  `json:"bytes,omitempty"`
}

type Keyframe struct {
	MediaRef
	Sharpness float64   `json:"sharpness,omitempty"`
	Full      *MediaRef `json:"full,omitempty"` // the same moment in full size, a one-picture MP4
}

type Clip struct {
	MediaRef
	Codec     string `json:"codec,omitempty"`
	Fps       int    `json:"fps,omitempty"`
	PreRollMs int    `json:"preRollMs,omitempty"`
}

type Telemetry struct {
	Battery   float64 `json:"battery,omitempty"`
	BatteryMv int     `json:"batteryMv,omitempty"` // trust this over Battery, the MCU's estimate
	Charging  bool    `json:"charging,omitempty"`
	UptimeS   int64   `json:"uptimeS,omitempty"`
	Rssi      int     `json:"rssi,omitempty"`
	FwVersion string  `json:"fwVersion,omitempty"`
	TempC     float64 `json:"tempC,omitempty"`
}

type Event struct {
	SchemaVersion int        `json:"schemaVersion"`
	EventID       string     `json:"eventId"`
	DeviceID      string     `json:"deviceId"`
	StartedAt     string     `json:"startedAt"`
	EndedAt       string     `json:"endedAt,omitempty"`
	DurationMs    int64      `json:"durationMs,omitempty"`
	Trigger       string     `json:"trigger,omitempty"`
	Zone          string     `json:"zone,omitempty"`
	Keyframe      *Keyframe  `json:"keyframe,omitempty"`
	Clip          *Clip      `json:"clip,omitempty"`
	Device        *Telemetry `json:"device,omitempty"`
}

// POST /v1/events response (INTERFACES §4).
type UploadTarget struct {
	Method string `json:"method"`
	URL    string `json:"url"`
}
type EventResponse struct {
	EventID    string                  `json:"eventId"`
	Uploads    map[string]UploadTarget `json:"uploads"`
	TTLSeconds int                     `json:"ttlSeconds"`
}

// GET /v1/config (subset we act on).
type RemoteConfig struct {
	SupportedSchemaVersion int      `json:"supportedSchemaVersion"`
	ConfidenceThreshold    float64  `json:"confidenceThreshold"`
	Zones                  []string `json:"zones"`
	PreRollMs              int      `json:"preRollMs"`
	HeartbeatSeconds       int      `json:"heartbeatSeconds"`
}
