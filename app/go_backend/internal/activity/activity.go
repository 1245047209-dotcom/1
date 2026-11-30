// Package activity stores aggregate activity time for the F87 Pro receiver.
package activity

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"nexus.local/backend/internal/usage"
)

const (
	idleTimeout  = time.Minute
	maxSampleGap = 5 * time.Second
	heartbeatAge = 4 * time.Second
	maxStateSize = 64 * 1024
)

type heartbeat struct {
	usage.Activity
	At        float64 `json:"at"`
	Available bool    `json:"available"`
}

type clock struct {
	accountedAt time.Time
	lastEvent   time.Time
	active      time.Duration
	session     string
}

var sessionSequence atomic.Uint64

func newClock(now time.Time) *clock {
	c := &clock{}
	c.reset(now)
	return c
}

func (c *clock) reset(now time.Time) {
	c.accountedAt = now
	c.lastEvent = time.Time{}
	c.active = 0
	var identifier [16]byte
	if _, err := rand.Read(identifier[:]); err == nil {
		c.session = hex.EncodeToString(identifier[:])
	} else {
		c.session = strconv.FormatInt(now.UnixNano(), 16) + "-" + strconv.FormatUint(sessionSequence.Add(1), 16)
	}
}

func (c *clock) advance(now time.Time) {
	if gap := now.Sub(c.accountedAt); gap < 0 || gap > maxSampleGap {
		c.reset(now)
		return
	}
	if !c.lastEvent.IsZero() {
		end := c.lastEvent.Add(idleTimeout)
		if now.Before(end) {
			end = now
		}
		if delta := end.Sub(c.accountedAt); delta > 0 {
			c.active += delta
		}
	}
	c.accountedAt = now
}

func (c *clock) note(now time.Time) {
	c.advance(now)
	c.lastEvent = now
}

func (c *clock) snapshot(now time.Time, available bool) heartbeat {
	c.advance(now)
	return heartbeat{
		Activity: usage.Activity{Session: c.session, ActiveSeconds: c.active.Seconds(),
			Active: !c.lastEvent.IsZero() && now.Sub(c.lastEvent) < idleTimeout},
		At: unixSeconds(now), Available: available,
	}
}

func unixSeconds(t time.Time) float64 {
	return float64(t.Unix()) + float64(t.Nanosecond())/float64(time.Second)
}

func isTargetName(name string) bool {
	return strings.Contains(strings.ToUpper(name), "VID_3554&PID_FA09")
}

// Read returns a recent shared observation. Stale state, unavailable hardware,
// and invalid files represent an unknown activity level.
func Read(file string, now time.Time) *usage.Activity {
	input, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer input.Close()
	data, err := io.ReadAll(io.LimitReader(input, maxStateSize+1))
	if err != nil || len(data) > maxStateSize {
		return nil
	}
	var record heartbeat
	if json.Unmarshal(data, &record) != nil || record.Session == "" || !record.Available ||
		math.IsNaN(record.ActiveSeconds) || record.ActiveSeconds < 0 || record.ActiveSeconds >= 1e10 {
		return nil
	}
	age := unixSeconds(now) - record.At
	if age < 0 || age > heartbeatAge.Seconds() {
		return nil
	}
	return &record.Activity
}

func writeHeartbeat(file string, record heartbeat) error {
	temporary, err := os.CreateTemp(filepath.Dir(file), ".nexus-activity-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	defer temporary.Close()
	if err := json.NewEncoder(temporary).Encode(record); err != nil {
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), file)
}
