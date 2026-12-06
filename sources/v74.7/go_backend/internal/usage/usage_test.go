package usage

import (
	"encoding/json"
	"math"
	"testing"
)

const start = 1_700_000_000

func resultFor(t *testing.T, req Request) Result {
	t.Helper()
	result, err := Calculate(req)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func asJSON(t *testing.T, state *State) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertHours(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("hours were unavailable, want %g", want)
	}
	if math.Abs(*got-want) > 1e-9 {
		t.Fatalf("got %g hours, want %g", *got, want)
	}
}

func learnedState(t *testing.T) Result {
	t.Helper()
	var state json.RawMessage
	var result Result
	for i, sample := range []struct{ offset, level int }{{0, 100}, {600, 99}, {2400, 98}, {4200, 97}} {
		result = resultFor(t, Request{Mode: "observe", State: state, Level: &sample.level, Valid: true,
			Now: start + float64(sample.offset), Activity: &Activity{Session: "test", ActiveSeconds: float64(sample.offset)}})
		if i < 3 && result.Hours != nil {
			t.Fatal("initial partial percentage contributed to the estimate")
		}
		state = asJSON(t, result.State)
	}
	assertHours(t, result.Hours, 48.5)
	return result
}

func TestObservationResumesStoredHistoryAndPausesWhenCharging(t *testing.T) {
	learned := learnedState(t)
	last := asJSON(t, learned.State)
	invalid := resultFor(t, Request{Mode: "observe", State: last, Now: start + 4250})
	if invalid.State != nil || invalid.Hours != nil {
		t.Fatal("a missing reply should leave history untouched")
	}
	charging := resultFor(t, Request{Mode: "observe", State: last, Valid: true, Charging: true, Now: start + 4300})
	if charging.Hours != nil || charging.State.Boundary != nil || charging.State.Previous != nil ||
		charging.State.ProjectionAnchor != nil {
		t.Fatal("charging should pause estimation and clear anchors")
	}
	full := 100
	resumed := resultFor(t, Request{Mode: "observe", State: asJSON(t, charging.State), Level: &full, Valid: true,
		Now: start + 4400, Activity: &Activity{Session: "test", ActiveSeconds: 4400}})
	assertHours(t, resumed.Hours, 50)
	if len(resumed.State.Intervals) != 2 {
		t.Fatalf("got %d retained intervals, want 2", len(resumed.State.Intervals))
	}
}

func TestLiveProjectionAndContinuousLongIdle(t *testing.T) {
	state := asJSON(t, learnedState(t).State)
	level := 97
	idle := resultFor(t, Request{Mode: "view", State: state, Level: &level, Valid: true, Now: start + 4320,
		Activity: &Activity{Session: "test", ActiveSeconds: 4200}})
	assertHours(t, idle.Hours, 48.5)
	if idle.Hint != "闲置中 · 不计入使用时间" || idle.State != nil {
		t.Fatalf("unexpected idle view: %+v", idle)
	}
	typing := resultFor(t, Request{Mode: "view", State: state, Level: &level, Valid: true, Now: start + 4380,
		Activity: &Activity{Session: "test", ActiveSeconds: 4260, Active: true}})
	assertHours(t, typing.Hours, 48.5-1.0/60)
	capped := resultFor(t, Request{Mode: "view", State: state, Level: &level, Valid: true, Now: start + 7800,
		Activity: &Activity{Session: "test", ActiveSeconds: 7800, Active: true}})
	assertHours(t, capped.Hours, (97-0.99)/2)
	afterIdle := 96
	continuous := resultFor(t, Request{Mode: "observe", State: state, Level: &afterIdle, Valid: true, Now: start + 11400,
		Activity: &Activity{Session: "test", ActiveSeconds: 4200}})
	found := continuous.State.Intervals
	if len(found) != 3 || found[2].Seconds != 7200 || found[2].ActiveSeconds == nil || *found[2].ActiveSeconds != 0 {
		t.Fatalf("continuous long idle should contribute an interval: %+v", found)
	}
}

func TestV1AndMalformedRowsDoNotInventAnActivityRate(t *testing.T) {
	state := json.RawMessage(`{
		"version":1, "previous":42, "boundary":{"at":1700000000,"level":90.0},
		"intervals":[null,{},{"at":1700003600,"seconds":3600,"drop":2},
		{"at":1700003600,"seconds":1e308,"drop":2},{"at":1700003600,"seconds":3600,"drop":1.0}]}`)
	level := 97
	result := resultFor(t, Request{Mode: "observe", State: state, Level: &level, Valid: true, Now: start + 3600})
	intervals := result.State.Intervals
	if result.Hours != nil || result.State.Version != 2 || result.State.Boundary != nil ||
		len(intervals) != 1 || intervals[0].ActiveSeconds != nil {
		t.Fatalf("unexpected legacy state recovery: %+v", result.State)
	}
}

func TestMixedUseLearnsStandbyPower(t *testing.T) {
	state := json.RawMessage(`{
		"version":2,
		"projection_anchor":{"at":1700007200,"level":97,"session":"test","active_seconds":3600},
		"intervals":[{"at":1700003600,"seconds":3600,"drop":2,"active_seconds":1200},
		             {"at":1700007200,"seconds":3600,"drop":3,"active_seconds":2400}]}`)
	level := 97
	view := resultFor(t, Request{Mode: "view", State: state, Level: &level, Valid: true, Now: start + 9000,
		Activity: &Activity{Session: "test", ActiveSeconds: 3600}})
	assertHours(t, view.Hours, 96.5/4)
}
