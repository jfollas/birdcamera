package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Spool is the on-SD store-and-forward queue. Each event is a directory named by its eventId
// (ULID -> sorts oldest-first) holding event.json + still.jpg + clip.mp4. Media is captured
// straight into the dir, so an upload survives reboots and offline periods.
type Spool struct {
	dir  string
	kick chan struct{}
	// Progress is called after each upload.
	Progress func()
}

func NewSpool(dir string) (*Spool, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Spool{dir: dir, kick: make(chan struct{}, 1)}, nil
}

func (s *Spool) EventDir(id string) string { return filepath.Join(s.dir, id) }

func (s *Spool) NewEventDir(id string) (string, error) {
	d := s.EventDir(id)
	return d, os.MkdirAll(d, 0o755)
}

// Finalize makes the event durable and visible to the uploader. The media is already on the card.
func (s *Spool) Finalize(dirID string, ev *spooledEvent) error {
	if err := s.writeEvent(dirID, "event.json", ev); err != nil {
		return err
	}
	return syncDir(s.dir)
}

func (s *Spool) writeEvent(dirID, name string, ev *spooledEvent) error {
	b, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		return err
	}
	return writeFileSync(filepath.Join(s.EventDir(dirID), name), b)
}

// fixedName holds an event whose time was corrected. It takes precedence over event.json, which
// stays as it was in case a power cut leaves this one incomplete.
const fixedName = "event.fixed.json"

// Clean removes captures that a power cut interrupted before they were finalized. Call it before
// capturing starts.
func (s *Spool) Clean(logf func(string, ...any)) {
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "evt_") {
			continue
		}
		if _, err := os.Stat(filepath.Join(s.dir, e.Name(), "event.json")); os.IsNotExist(err) {
			logf("spool: removing unfinished capture %s", e.Name())
			_ = os.RemoveAll(s.EventDir(e.Name()))
		}
	}
}

// errUnreadable marks an event whose files are damaged, so that retrying cannot help.
var errUnreadable = errors.New("unreadable on the card")

// load reads an event, first giving it its real time if it was taken before the clock was set.
// The corrected event is saved before it is ever sent, so retries reuse the same event ID.
func (s *Spool) load(id string) (*Event, error) {
	if st, err := os.Stat(filepath.Join(s.EventDir(id), "still.jpg")); os.IsNotExist(err) || err == nil && st.Size() == 0 {
		return nil, fmt.Errorf("%w: still.jpg is missing or empty", errUnreadable)
	}
	if raw, err := os.ReadFile(filepath.Join(s.EventDir(id), fixedName)); err == nil {
		var ev spooledEvent
		if json.Unmarshal(raw, &ev) == nil && ev.EventID != "" {
			return &ev.Event, nil
		}
	}
	raw, err := os.ReadFile(filepath.Join(s.EventDir(id), "event.json"))
	if err != nil {
		return nil, err
	}
	var ev spooledEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return nil, fmt.Errorf("%w: %v", errUnreadable, err)
	}
	if ev.fixTime(time.Now()) {
		if err := s.writeEvent(id, fixedName, &ev); err != nil {
			return nil, err
		}
	}
	return &ev.Event, nil
}

func (s *Spool) Kick() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *Spool) pending() []string {
	entries, _ := os.ReadDir(s.dir)
	var ids []string
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), "evt_") {
			if _, err := os.Stat(filepath.Join(s.dir, e.Name(), "event.json")); err == nil {
				ids = append(ids, e.Name())
			}
		}
	}
	sort.Strings(ids) // ULID sorts by time -> oldest first
	return ids
}

// RunUploader drains the spool forever: oldest-first, deleting each event dir on success.
// On a failure it backs off and retries the whole queue later (preserving order).
func (s *Spool) RunUploader(cl *Client, logf func(string, ...any)) {
	const base = 5 * time.Second
	const maxBackoff = 5 * time.Minute
	backoff := base
	for {
		failed := false
		for _, id := range s.pending() {
			sentID, err := s.uploadOne(cl, id)
			if errors.Is(err, errUnreadable) {
				// Set it aside so it cannot hold up the photos behind it.
				if rerr := os.Rename(s.EventDir(id), filepath.Join(s.dir, "bad_"+id)); rerr == nil {
					logf("spool: set aside %s: %v", id, err)
					continue
				}
			}
			if err != nil {
				logf("upload %s failed: %v (retry in %s)", id, err, backoff)
				failed = true
				break
			}
			if sentID != id {
				logf("uploaded %s as %s (time corrected)", id, sentID)
			} else {
				logf("uploaded %s", id)
			}
			_ = os.RemoveAll(s.EventDir(id))
			if s.Progress != nil {
				s.Progress()
			}
		}
		if failed {
			t := time.NewTimer(backoff)
			select {
			case <-s.kick:
				t.Stop()
			case <-t.C:
			}
			if backoff *= 2; backoff > maxBackoff {
				backoff = maxBackoff
			}
		} else {
			backoff = base
			<-s.kick // idle until the next capture
		}
	}
}

func (s *Spool) uploadOne(cl *Client, id string) (string, error) {
	dir := s.EventDir(id)
	ev, err := s.load(id)
	if err != nil {
		return "", err
	}
	if ev.Clip != nil {
		// A clip damaged by a power cut must not hold up its photo.
		if st, err := os.Stat(filepath.Join(dir, "clip.mp4")); os.IsNotExist(err) || err == nil && st.Size() == 0 {
			ev.Clip = nil
		}
	}
	if ev.Keyframe != nil && ev.Keyframe.Full != nil {
		if st, err := os.Stat(filepath.Join(dir, "full.mp4")); os.IsNotExist(err) || err == nil && st.Size() == 0 {
			ev.Keyframe.Full = nil
		}
	}
	er, err := cl.PostEvent(ev)
	if err != nil {
		return "", err
	}
	if t, ok := er.Uploads["keyframe"]; ok {
		if err := cl.UploadFile(t, filepath.Join(dir, "still.jpg"), "image/jpeg"); err != nil {
			return "", err
		}
	}
	if t, ok := er.Uploads["full"]; ok {
		if err := cl.UploadFile(t, filepath.Join(dir, "full.mp4"), "video/mp4"); err != nil {
			return "", err
		}
	}
	if t, ok := er.Uploads["clip"]; ok {
		if err := cl.UploadFile(t, filepath.Join(dir, "clip.mp4"), "video/mp4"); err != nil {
			return "", err
		}
	}
	return ev.EventID, cl.Complete(ev.EventID)
}
