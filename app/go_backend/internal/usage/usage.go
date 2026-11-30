// Package usage estimates remaining battery life from discharge observations.
package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	maxGap     = 90 * 60
	historyAge = 7 * 24 * 3600
	minDrop    = 2
	minSeconds = 15 * 60
)

type Request struct {
	Mode     string          `json:"mode"`
	State    json.RawMessage `json:"state"`
	Level    *int            `json:"level"`
	Valid    bool            `json:"valid"`
	Charging bool            `json:"charging"`
	Now      float64         `json:"now"`
	Activity *Activity       `json:"activity"`
}

type Activity struct {
	Session       string  `json:"session"`
	ActiveSeconds float64 `json:"active_seconds"`
	Active        bool    `json:"active"`
}

type Result struct {
	Hours *float64 `json:"hours"`
	Hint  string   `json:"hint,omitempty"`
	State *State   `json:"state,omitempty"`
}

type State struct {
	Version          int        `json:"version"`
	Previous         *Point     `json:"previous"`
	Boundary         *Point     `json:"boundary"`
	ProjectionAnchor *Point     `json:"projection_anchor"`
	Intervals        []Interval `json:"intervals"`
}

type Point struct {
	At            float64  `json:"at"`
	Level         int      `json:"level"`
	Session       *string  `json:"session,omitempty"`
	ActiveSeconds *float64 `json:"active_seconds,omitempty"`
}

type Interval struct {
	At            float64  `json:"at"`
	Seconds       float64  `json:"seconds"`
	Drop          int      `json:"drop"`
	ActiveSeconds *float64 `json:"active_seconds"`
}

// Calculate performs an observation or calculates the current runtime view.
// It does not read or write the state file.
func Calculate(req Request) (Result, error) {
	if !finite(req.Now) {
		return Result{}, fmt.Errorf("invalid observation time")
	}
	if req.Activity != nil && (!finite(req.Activity.ActiveSeconds) || req.Activity.ActiveSeconds < 0) {
		return Result{}, fmt.Errorf("invalid active seconds")
	}

	switch req.Mode {
	case "observe":
		if !req.Valid {
			return Result{}, nil
		}
		state := restore(req.State)
		return Result{Hours: state.observe(req.Level, req.Charging, req.Now, req.Activity), State: &state}, nil
	case "view":
		if !req.Valid {
			return Result{Hint: "等待设备连接"}, nil
		}
		if req.Charging {
			return Result{Hint: "充电时暂停使用估算"}, nil
		}
		state := restore(req.State)
		return state.view(req.Level, req.Now, req.Activity), nil
	default:
		return Result{}, fmt.Errorf("unknown usage mode %q", req.Mode)
	}
}

func restore(data json.RawMessage) State {
	state := State{Version: 2, Intervals: []Interval{}}
	obj := object(data)
	version, ok := readFloat(obj["version"], false)
	if !ok || (version != 1 && version != 2) {
		return state
	}
	state.Previous = restorePoint(obj["previous"])
	state.Boundary = restorePoint(obj["boundary"])
	state.ProjectionAnchor = restorePoint(obj["projection_anchor"])
	var rows []json.RawMessage
	if json.Unmarshal(obj["intervals"], &rows) != nil {
		return state
	}
	for _, row := range rows {
		obj := object(row)
		at, atOK := readFloat(obj["at"], true)
		seconds, secondsOK := readFloat(obj["seconds"], true)
		var drop *int
		if json.Unmarshal(obj["drop"], &drop) != nil || drop == nil || *drop < 1 || *drop > 5 ||
			!atOK || at <= 0 || !secondsOK || seconds < 60 || seconds > historyAge {
			continue
		}
		interval := Interval{At: at, Seconds: seconds, Drop: *drop}
		if active, ok := readFloat(obj["active_seconds"], false); ok && active >= 0 && active <= seconds {
			interval.ActiveSeconds = &active
		}
		state.Intervals = append(state.Intervals, interval)
	}
	return state
}

func restorePoint(data json.RawMessage) *Point {
	obj := object(data)
	at, ok := readFloat(obj["at"], true)
	var level *int
	if !ok || at <= 0 || json.Unmarshal(obj["level"], &level) != nil || level == nil || *level < 0 || *level > 100 {
		return nil
	}
	point := &Point{At: at, Level: *level}
	var session *string
	if active, ok := readFloat(obj["active_seconds"], false); ok && active >= 0 &&
		json.Unmarshal(obj["session"], &session) == nil && session != nil {
		point.Session = session
		point.ActiveSeconds = &active
	}
	return point
}

func object(data json.RawMessage) map[string]json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(data, &obj) != nil {
		return nil
	}
	return obj
}

func readFloat(data json.RawMessage, allowString bool) (float64, bool) {
	text := string(data)
	switch text {
	case "true":
		return 1, true
	case "false":
		return 0, true
	}
	if allowString && strings.HasPrefix(text, `"`) && json.Unmarshal(data, &text) != nil {
		return 0, false
	}
	number, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return number, err == nil && finite(number)
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func (s *State) prune(now float64) {
	kept := s.Intervals[:0]
	for _, interval := range s.Intervals {
		if age := now - interval.At; age >= 0 && age <= historyAge {
			kept = append(kept, interval)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].At < kept[j].At })
	if len(kept) > 12 {
		kept = kept[len(kept)-12:]
	}
	s.Intervals = kept
}

type usageRates struct {
	active float64
	idle   float64
}

func (s *State) rates(now float64) *usageRates {
	s.prune(now)
	var drop int
	var seconds, active float64
	minRatio, maxRatio := 1.0, 0.0
	type row struct{ elapsed, active, drop float64 }
	var rows []row
	for _, interval := range s.Intervals {
		if interval.ActiveSeconds == nil {
			continue
		}
		duration := *interval.ActiveSeconds
		drop += interval.Drop
		seconds += interval.Seconds
		active += duration
		ratio := duration / interval.Seconds
		minRatio = math.Min(minRatio, ratio)
		maxRatio = math.Max(maxRatio, ratio)
		rows = append(rows, row{interval.Seconds / 3600, duration / 3600, float64(interval.Drop)})
	}
	if drop < minDrop || seconds < minSeconds || active < 300 {
		return nil
	}
	if minRatio >= 0.9 {
		return &usageRates{active: float64(drop) * 3600 / active}
	}
	if maxRatio-minRatio < 0.2 {
		return nil
	}

	// Nonnegative least squares fits elapsed and extra active discharge.
	var xx, yy, xy, xd, yd float64
	for _, r := range rows {
		xx += r.elapsed * r.elapsed
		yy += r.active * r.active
		xy += r.elapsed * r.active
		xd += r.elapsed * r.drop
		yd += r.active * r.drop
	}
	type candidate struct{ idle, extra float64 }
	candidates := []candidate{{idle: xd / xx}, {extra: yd / yy}}
	if determinant := xx*yy - xy*xy; determinant > 1e-9 {
		idle := (xd*yy - yd*xy) / determinant
		extra := (yd*xx - xd*xy) / determinant
		if idle >= 0 && extra >= 0 {
			candidates = append(candidates, candidate{idle, extra})
		}
	}
	var best candidate
	minError := math.Inf(1)
	for _, c := range candidates {
		var errorSum float64
		for _, r := range rows {
			residual := c.idle*r.elapsed + c.extra*r.active - r.drop
			errorSum += residual * residual
		}
		if errorSum < minError {
			minError = errorSum
			best = c
		}
	}
	if best.idle+best.extra <= 0 {
		return nil
	}
	return &usageRates{active: best.idle + best.extra, idle: best.idle}
}

func sameSession(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (s *State) remainingHours(level int, now float64) *float64 {
	rates := s.rates(now)
	if rates == nil {
		return nil
	}
	hours := float64(level) / rates.active
	return &hours
}

func (s *State) observe(level *int, charging bool, now float64, activity *Activity) *float64 {
	s.prune(now)
	if charging || level == nil || *level < 0 || *level > 100 {
		s.Previous, s.Boundary, s.ProjectionAnchor = nil, nil, nil
		return nil
	}
	point := &Point{At: now, Level: *level}
	if activity != nil {
		point.Session = &activity.Session
		point.ActiveSeconds = &activity.ActiveSeconds
	}
	previous := s.Previous
	continuous := previous != nil && point.Session != nil && sameSession(point.Session, previous.Session) &&
		*point.ActiveSeconds >= *previous.ActiveSeconds
	if previous == nil || now < previous.At || (now-previous.At > maxGap && !continuous) {
		s.Previous, s.Boundary, s.ProjectionAnchor = point, nil, point
		return s.remainingHours(*level, now)
	}
	if now == previous.At {
		return s.remainingHours(*level, now)
	}
	drop := previous.Level - *level
	sessionChanged := !sameSession(point.Session, previous.Session)
	if sessionChanged {
		s.Boundary = nil
	}
	if s.ProjectionAnchor == nil || drop != 0 || sessionChanged {
		s.ProjectionAnchor = point
	}
	if drop < 0 {
		s.Boundary = nil
	} else if drop > 0 {
		// The first drop establishes a boundary for a measured percentage.
		if boundary := s.Boundary; boundary != nil {
			seconds, measuredDrop := now-boundary.At, boundary.Level-*level
			if measuredDrop >= 1 && measuredDrop <= 5 && seconds >= 60 && seconds <= historyAge {
				interval := Interval{At: now, Seconds: seconds, Drop: measuredDrop}
				if point.Session != nil && sameSession(point.Session, boundary.Session) {
					delta := *point.ActiveSeconds - *boundary.ActiveSeconds
					if delta >= 0 && delta <= seconds+2 {
						active := math.Min(delta, seconds)
						interval.ActiveSeconds = &active
					}
				}
				s.Intervals = append(s.Intervals, interval)
			}
		}
		s.Boundary = point
	}
	s.Previous = point
	return s.remainingHours(*level, now)
}

func (s *State) view(level *int, now float64, activity *Activity) Result {
	hint := "活动检测暂不可用"
	if activity != nil {
		hint = "闲置中 · 不计入使用时间"
		if activity.Active {
			hint = "使用中 · 实时推算"
		}
	}
	rates := s.rates(now)
	if rates == nil || level == nil {
		if activity != nil {
			hint = "闲置中 · 学习待机耗电"
			if activity.Active {
				hint = "使用中 · 学习耗电规律"
			}
		}
		return Result{Hint: hint}
	}
	projectedLevel := float64(*level)
	if anchor := s.ProjectionAnchor; activity != nil && anchor != nil && anchor.Level == *level &&
		anchor.Session != nil && *anchor.Session == activity.Session {
		elapsed := now - anchor.At
		if elapsed >= 0 && elapsed <= maxGap {
			active := math.Max(0, math.Min(elapsed, activity.ActiveSeconds-*anchor.ActiveSeconds))
			consumed := (active*rates.active + (elapsed-active)*rates.idle) / 3600
			// Keep the projection within the device's reported percentage.
			projectedLevel -= math.Max(0, math.Min(0.99, consumed))
		}
	}
	hours := math.Max(0, projectedLevel) / rates.active
	return Result{Hours: &hours, Hint: hint}
}
