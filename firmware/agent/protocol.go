package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

type Client struct {
	base  string
	token string
	hc    *http.Client
	live  *http.Client // short-timeout client for near-live frames
}

func NewClient(c *Config) *Client {
	return &Client{
		base:  c.CloudURL,
		token: c.Token,
		hc:    &http.Client{Timeout: 90 * time.Second},
		live:  &http.Client{Timeout: 15 * time.Second},
	}
}

// PutLiveFrame uploads one near-live snapshot (latest-wins) for live view (INTERFACES §6a).
func (cl *Client) PutLiveFrame(jpg []byte) error {
	req, _ := http.NewRequest("PUT", cl.base+"/v1/live", bytes.NewReader(jpg))
	req.ContentLength = int64(len(jpg))
	req.Header.Set("Content-Type", "image/jpeg")
	cl.auth(req)
	resp, err := cl.live.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("live %d", resp.StatusCode)
	}
	return nil
}

func (cl *Client) auth(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+cl.token)
}

func (cl *Client) PostEvent(ev *Event) (*EventResponse, error) {
	body, _ := json.Marshal(ev)
	req, _ := http.NewRequest("POST", cl.base+"/v1/events", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	cl.auth(req)
	resp, err := cl.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("events %d: %s", resp.StatusCode, b)
	}
	var er EventResponse
	if err := json.NewDecoder(resp.Body).Decode(&er); err != nil {
		return nil, err
	}
	return &er, nil
}

func (cl *Client) UploadFile(t UploadTarget, path, contentType string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, _ := f.Stat()
	req, _ := http.NewRequest("PUT", t.URL, f)
	req.ContentLength = st.Size()
	req.Header.Set("Content-Type", contentType)
	cl.auth(req) // our Worker /v1/upload requires the device token
	resp, err := cl.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("upload %d: %s", resp.StatusCode, b)
	}
	return nil
}

func (cl *Client) Complete(eventID string) error {
	req, _ := http.NewRequest("POST", cl.base+"/v1/events/"+eventID+"/complete", nil)
	cl.auth(req)
	resp, err := cl.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("complete %d: %s", resp.StatusCode, b)
	}
	return nil
}

// Heartbeat reports the camera's state and settings. It returns the settings chosen in the web app, or nil
// if there are none.
func (cl *Client) Heartbeat(t *Telemetry, in Settings) (*Settings, error) {
	body, _ := json.Marshal(struct {
		*Telemetry
		Settings Settings `json:"settings"`
	}{t, in})
	req, _ := http.NewRequest("POST", cl.base+"/v1/heartbeat", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	cl.auth(req)
	resp, err := cl.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("heartbeat %d", resp.StatusCode)
	}
	var out struct {
		Settings *Settings `json:"settings"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		log.Printf("heartbeat: settings: %v", err) // the camera did check in
		return nil, nil
	}
	return out.Settings, nil
}

func (cl *Client) GetConfig() (*RemoteConfig, error) {
	req, _ := http.NewRequest("GET", cl.base+"/v1/config", nil)
	cl.auth(req)
	resp, err := cl.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("config %d", resp.StatusCode)
	}
	var rc RemoteConfig
	if err := json.NewDecoder(resp.Body).Decode(&rc); err != nil {
		return nil, err
	}
	return &rc, nil
}
