package watch

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

func newEventSubcommandEvent(t *testing.T, subcommand, optionsJSON string) *dc.CommandEvent {
	t.Helper()
	payload := fmt.Sprintf(`{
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
			"type": 1,
			"options": [{
				"name": %q,
				"type": 1,
				"options": [%s]
			}]
		}
	}`, subcommand, optionsJSON)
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

	subs := make(map[string]dc.SubCommand, len(cmd.Options))
	for _, opt := range cmd.Options {
		sub, ok := opt.(dc.SubCommand)
		if !ok {
			t.Fatalf("expected SubCommand option, got %T", opt)
		}
		subs[sub.Name] = sub
	}
	for _, want := range []string{"today", "last-occurrence", "history"} {
		if _, ok := subs[want]; !ok {
			t.Fatalf("missing subcommand %q", want)
		}
	}
}

func TestParseEventHistoryDate(t *testing.T) {
	tests := []struct {
		input   string
		want    string
		wantErr bool
	}{
		{input: "2026-07-14", want: "2026-07-14"},
		{input: "Egg Day 2026", want: "2026-07-14"},
		{input: "Egg Day 25", want: "2025-07-14"},
		{input: "eggday 24", want: "2024-07-14"},
		{input: "New Year's Day 2026", want: "2026-01-01"},
		{input: "new years 25", want: "2025-01-01"},
		{input: "Christmas 25", want: "2025-12-25"},
		{input: "Xmas 2024", want: "2024-12-25"},
		{input: "Halloween 2026", want: "2026-10-31"},
		{input: "Valentine's Day 26", want: "2026-02-14"},
		{input: "St. Patrick's Day 2025", want: "2025-03-17"},
		{input: "Independence Day 25", want: "2025-07-04"},
		{input: "4th of July 2026", want: "2026-07-04"},
		{input: "Easter 2025", want: "2025-04-20"},
		{input: "Easter 26", want: "2026-04-05"},
		{input: "Good Friday 2025", want: "2025-04-18"},
		{input: "Thanksgiving 2025", want: "2025-11-27"},
		{input: "Thanksgiving 26", want: "2026-11-26"},
		{input: "Black Friday 2025", want: "2025-11-28"},
		{input: "Memorial Day 2025", want: "2025-05-26"},
		{input: "Labor Day 2025", want: "2025-09-01"},
		{input: "Mother's Day 2025", want: "2025-05-11"},
		{input: "Father's Day 2025", want: "2025-06-15"},
		{input: "Canada Day 26", want: "2026-07-01"},
		{input: "Australia Day 2025", want: "2025-01-26"},
		{input: "ANZAC Day 25", want: "2025-04-25"},
		{input: "May Day 2026", want: "2026-05-01"},
		{input: "Bastille Day 25", want: "2025-07-14"},
		{input: "Bonfire Night 2025", want: "2025-11-05"},
		{input: "fawkes day 22", want: "2022-11-05"},
		{input: "fawkes 24", want: "2024-11-05"},
		{input: "Remembrance Day 25", want: "2025-11-11"},
		{input: "China National Day 2025", want: "2025-10-01"},
		{input: "Double Ten Day 26", want: "2026-10-10"},
		{input: "228 Day 2025", want: "2025-02-28"},
		{input: "Lunar New Year 2025", want: "2025-01-29"},
		{input: "CNY 26", want: "2026-02-17"},
		{input: "Lunar New Year's Eve 2026", want: "2026-02-16"},
		{input: "Lantern Festival 2026", want: "2026-03-03"},
		{input: "Qingming 2026", want: "2026-04-05"},
		{input: "Dragon Boat Festival 25", want: "2025-05-31"},
		{input: "Mid-Autumn Festival 2026", want: "2026-09-25"},
		{input: "Singles' Day 2026", want: "2026-11-11"},
		{input: "Diwali 2026", want: "2026-11-08"},
		{input: "Eid al-Fitr 2026", want: "2026-03-20"},
		{input: "Children's Day 2026", want: "2026-05-05"},
		{input: "Coming of Age Day 2026", want: "2026-01-12"},
		{input: "Seollal 2026", want: "2026-02-17"},
		{input: "Chuseok 2026", want: "2026-09-25"},
		{input: "Hangeul Day 25", want: "2025-10-09"},
		{input: "German Unity Day 2026", want: "2026-10-03"},
		{input: "Ascension Day 2025", want: "2025-05-29"},
		{input: "Corpus Christi 2025", want: "2025-06-19"},
		{input: "Poland Independence Day 25", want: "2025-11-11"},
		{input: "St. Brigid's Day 2026", want: "2026-02-01"},
		{input: "Bloomsday 25", want: "2025-06-16"},
		{input: "Burns Night 2026", want: "2026-01-25"},
		{input: "Summer Bank Holiday 2025", want: "2025-08-25"},
		{input: "St. Andrew's Day 2026", want: "2026-11-30"},
		{input: "Lunar New Year 2035", wantErr: true},
		{input: "not a date", wantErr: true},
		{input: "Unknown Holiday 2026", wantErr: true},
		{input: "", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got, label, err := parseEventHistoryDate(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got %v (%s)", tc.input, got, label)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.input, err)
			}
			if got.Format("2006-01-02") != tc.want {
				t.Fatalf("parseEventHistoryDate(%q) = %s, want %s", tc.input, got.Format("2006-01-02"), tc.want)
			}
		})
	}
}

func TestHandleEventSubcommands(t *testing.T) {
	ei.EventMutex.Lock()
	origEvents := ei.EggIncEvents
	origHistory := ei.EventHistory
	origLast := ei.LastEvent
	ei.EggIncEvents = nil
	ei.EventHistory = nil
	ei.LastEvent = nil
	ei.EventMutex.Unlock()
	t.Cleanup(func() {
		ei.EventMutex.Lock()
		ei.EggIncEvents = origEvents
		ei.EventHistory = origHistory
		ei.LastEvent = origLast
		ei.EventMutex.Unlock()
	})

	// today: empty events
	evEmpty := newEventSubcommandEvent(t, "today", "")
	HandleEvent(evEmpty)
	if len(evEmpty.Followups) != 1 || evEmpty.Followups[0].Content != "No active events found." {
		t.Fatalf("unexpected followups for empty events: %+v", evEmpty.Followups)
	}

	// today: active events
	now := time.Now().UTC()
	eggDay25 := time.Date(2025, time.July, 14, 16, 0, 0, 0, time.UTC)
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
	ei.LastEvent = []ei.EggEvent{
		{
			ID:         "test-last-1",
			EventType:  "prestige-boost",
			Message:    "2x Prestige!",
			Multiplier: 2.0,
			Ultra:      false,
			StartTime:  eggDay25,
			EndTime:    eggDay25.Add(24 * time.Hour),
		},
	}
	ei.EventHistory = []ei.EggEvent{
		{
			ID:         "eggday-2025-prestige",
			EventType:  "prestige-boost",
			Message:    "9x Prestige!",
			Multiplier: 9.0,
			Ultra:      false,
			StartTime:  eggDay25,
			EndTime:    eggDay25.Add(24 * time.Hour),
		},
		{
			ID:         "other-day-event",
			EventType:  "crafting-sale",
			Message:    "30% Off Crafting!",
			Multiplier: 0.7,
			Ultra:      false,
			StartTime:  eggDay25.AddDate(0, 0, -1),
			EndTime:    eggDay25,
		},
	}
	ei.EventMutex.Unlock()

	evActive := newEventSubcommandEvent(t, "today", "")
	HandleEvent(evActive)
	if len(evActive.Followups) != 1 || len(evActive.Followups[0].Components) == 0 {
		t.Fatalf("expected event components for today, got %+v", evActive.Followups)
	}

	// last-occurrence
	evLast := newEventSubcommandEvent(t, "last-occurrence", `{"name":"ultra","type":5,"value":false},{"name":"private","type":5,"value":false}`)
	HandleEvent(evLast)
	if len(evLast.Followups) != 1 {
		t.Fatalf("expected 1 followup for last-occurrence, got %d", len(evLast.Followups))
	}
	if !strings.Contains(evLast.Followups[0].Content, "2x Earnings Boost!") {
		t.Fatalf("expected current event in last-occurrence content, got %q", evLast.Followups[0].Content)
	}
	if len(evLast.Followups[0].Embeds) == 0 || !strings.Contains(evLast.Followups[0].Embeds[0].Fields[0].Value, "2x Prestige!") {
		t.Fatalf("expected last event in embed field, got %+v", evLast.Followups[0].Embeds)
	}

	// history: holiday with 2-digit year
	evHist := newEventSubcommandEvent(t, "history", `{"name":"date","type":3,"value":"Egg Day 25"}`)
	HandleEvent(evHist)
	if len(evHist.Followups) != 1 || len(evHist.Followups[0].Components) == 0 {
		t.Fatalf("expected event components for Egg Day 25, got %+v", evHist.Followups)
	}

	// history: date before 2020-01-01
	evOld := newEventSubcommandEvent(t, "history", `{"name":"date","type":3,"value":"2019-12-31"}`)
	HandleEvent(evOld)
	if evOld.LastResponse == nil || !evOld.LastResponse.Ephemeral || !strings.Contains(evOld.LastResponse.Content, "2020-01-01") {
		t.Fatalf("expected ephemeral minimum date response for 2019-12-31, got %+v", evOld.LastResponse)
	}

	// history: no events on that day
	evNone := newEventSubcommandEvent(t, "history", `{"name":"date","type":3,"value":"2020-01-01"}`)
	HandleEvent(evNone)
	if len(evNone.Followups) != 1 || !strings.Contains(evNone.Followups[0].Content, "No events found") {
		t.Fatalf("expected no events message, got %+v", evNone.Followups)
	}

	// history: invalid date
	evBad := newEventSubcommandEvent(t, "history", `{"name":"date","type":3,"value":"gibberish"}`)
	HandleEvent(evBad)
	if evBad.LastResponse == nil || !evBad.LastResponse.Ephemeral {
		t.Fatalf("expected ephemeral error response for invalid date, got %+v", evBad.LastResponse)
	}

	// history: help
	evHelp := newEventSubcommandEvent(t, "history", `{"name":"date","type":3,"value":"help"}`)
	HandleEvent(evHelp)
	if evHelp.LastResponse == nil || !evHelp.LastResponse.Ephemeral {
		t.Fatalf("expected ephemeral help response, got %+v", evHelp.LastResponse)
	}
	if !strings.Contains(evHelp.LastResponse.Content, "Egg Day") || !strings.Contains(evHelp.LastResponse.Content, "Guy Fawkes Night") {
		t.Fatalf("expected holiday list in help response, got %q", evHelp.LastResponse.Content)
	}
	if len(evHelp.LastResponse.Content) > 2000 {
		t.Fatalf("help response exceeds Discord 2000-char limit: %d", len(evHelp.LastResponse.Content))
	}
}
