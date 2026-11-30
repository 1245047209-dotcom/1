package update

import "time"

const CheckInterval = 6 * time.Hour

// State keeps the same on-disk fields and Unix seconds as the original backend.
type State struct {
	AutoCheck   bool    `json:"auto_check"`
	LastCheck   float64 `json:"last_check"`
	NotifiedTag string  `json:"notified_tag"`
	IgnoredTag  string  `json:"ignored_tag"`
}

func (state State) Due(now time.Time, force bool) bool {
	seconds := float64(now.Unix()) + float64(now.Nanosecond())/float64(time.Second)
	elapsed := seconds - state.LastCheck
	return force || (state.AutoCheck && (elapsed < 0 || elapsed >= CheckInterval.Seconds()))
}

func (state State) Notify(tag string, force bool) bool {
	return force || (state.AutoCheck && tag != state.NotifiedTag && tag != state.IgnoredTag)
}
