package activity

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWin32CollectorPublishesAndStops(t *testing.T) {
	// The message-only window does not need the receiver to publish a heartbeat.
	file := filepath.Join(t.TempDir(), "battery_activity.json")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- Run(ctx, file) }()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	waiting := true
	for waiting {
		select {
		case err := <-finished:
			t.Fatalf("collector exited before being canceled: %v", err)
		case <-deadline.C:
			t.Fatal("collector did not publish an activity heartbeat")
		case <-poll.C:
			if data, err := os.ReadFile(file); err == nil && len(data) > 0 {
				waiting = false
			}
		}
	}
	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-deadline.C:
		t.Fatal("collector did not stop after cancellation")
	}
}
