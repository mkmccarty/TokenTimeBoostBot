package watch

import (
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

func newEventCommandEvent(t *testing.T) *dc.CommandEvent {
	t.Helper()
	payload := `{
		"id": "1",
		"application_id": "2",
		"type": 2,
		"token": "test-token",
		"version": 1,
		"guild_id": "900000000000000001",
		"channel": {"id": "3", "type": 0},
		"member": {"user": {"id": "900000000000000002", "username": "tester", "discriminator": "0"}},
		"data": {
			"id": "5",
			"name": "event",
			"type": 1
		}
	}`
	ev, err := dc.NewCommandEventFromPayload([]byte(payload))
	if err != nil {
		t.Fatalf("NewCommandEventFromPayload failed: %v", err)
	}
	return ev
}

func TestGetSlashEventCommand(t *testing.T) {
	cmd := GetSlashEventCommand("event")
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	if cmd.Name != "event" {
		t.Fatalf("cmd.Name = %q, want %q", cmd.Name, "event")
	}
	if cmd.Description == "" {
		t.Fatal("expected non-empty description")
	}
}

func TestHandleEvent(t *testing.T) {
	ei.EventMutex.Lock()
	origEvents := ei.EggIncEvents
	ei.EggIncEvents = nil
	ei.EventMutex.Unlock()
	t.Cleanup(func() {
		ei.EventMutex.Lock()
		ei.EggIncEvents = origEvents
		ei.EventMutex.Unlock()
	})

	// Test empty events
	evEmpty := newEventCommandEvent(t)
	HandleEvent(evEmpty)
	if len(evEmpty.Followups) != 1 || evEmpty.Followups[0].Content != "No active events found." {
		t.Fatalf("unexpected followups for empty events: %+v", evEmpty.Followups)
	}

	// Test active events
	now := time.Now()
	ei.EventMutex.Lock()
	ei.EggIncEvents = []ei.EggEvent{
		{
			ID:         "test-event-1",
			EventType:  "earnings-boost",
			Message:    "2x Earnings Boost!",
			Multiplier: 2.0,
			Ultra:      false,
			StartTime:  now,
			EndTime:    now.Add(24 * time.Hour),
		},
	}
	ei.EventMutex.Unlock()

	evActive := newEventCommandEvent(t)
	HandleEvent(evActive)
	if len(evActive.Followups) != 1 {
		t.Fatalf("expected 1 followup, got %d", len(evActive.Followups))
	}
	if len(evActive.Followups[0].Components) == 0 {
		t.Fatal("expected event components in followup message")
	}
}
