package ei

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadLegacyEventDataMergesAndDeduplicates(t *testing.T) {
	EventMutex.Lock()
	origHistory := EventHistory
	origLegacy := legacyEventHistory
	EventHistory = []EggEvent{
		{
			ID:             "primary-event-1",
			EventType:      "prestige-boost",
			Message:        "DOUBLE PRESTIGE!",
			Multiplier:     2,
			Ultra:          false,
			StartTimestamp: 1679756400,
			EndTimestamp:   1679842800,
			StartTime:      time.Unix(1679756400, 0),
			EndTime:        time.Unix(1679842800, 0),
		},
	}
	legacyEventHistory = nil
	EventMutex.Unlock()
	t.Cleanup(func() {
		EventMutex.Lock()
		EventHistory = origHistory
		legacyEventHistory = origLegacy
		EventMutex.Unlock()
	})

	tmp := filepath.Join(t.TempDir(), "legacy_events.json")
	payload := `[
		{"endTimestamp": 1679842829, "id": "", "message": "DOUBLE PRESTIGE!", "multiplier": 2, "startTimestamp": 1679756422, "type": "prestige-boost"},
		{"endTimestamp": 1577980800, "id": "", "message": "UNLIMITED PIGGY!", "multiplier": 0, "startTimestamp": 1577894400, "type": "piggy-cap-boost"}
	]`
	if err := os.WriteFile(tmp, []byte(payload), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	LoadLegacyEventData(tmp)

	EventMutex.Lock()
	defer EventMutex.Unlock()
	if len(EventHistory) != 2 {
		t.Fatalf("len(EventHistory) = %d, want 2: %+v", len(EventHistory), EventHistory)
	}
	if EventHistory[0].ID != "legacy-piggy-cap-boost-1577894400" {
		t.Fatalf("expected synthetic legacy ID first, got %q", EventHistory[0].ID)
	}
	if EventHistory[1].ID != "primary-event-1" {
		t.Fatalf("expected primary event kept for overlapping day, got %q", EventHistory[1].ID)
	}
}
