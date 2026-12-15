package notify

import "testing"

func TestSupportedNotificationEventConstants(t *testing.T) {
	events := []string{EventSyncFailed, EventSyncCompleted, EventHealthOffline, EventCloudPushed}
	seen := make(map[string]bool)
	for _, ev := range events {
		if ev == "" {
			t.Fatal("empty event constant")
		}
		if seen[ev] {
			t.Fatalf("duplicate event constant: %s", ev)
		}
		seen[ev] = true
	}
}
