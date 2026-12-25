package watch

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
)

func newServerWatchCommandEvent(t *testing.T, guildID, userID, subcommand, optionsJSON string) *dc.CommandEvent {
	t.Helper()
	payload := fmt.Sprintf(`{
		"id": "1",
		"application_id": "2",
		"type": 2,
		"token": "test-token",
		"version": 1,
		"guild_id": %q,
		"channel": {"id": "3", "type": 0},
		"member": {"user": {"id": %q, "username": "tester", "discriminator": "0"}},
		"data": {
			"id": "5",
			"name": "server-watch",
			"type": 1,
			"resolved": {
				"channels": {
					"900000000000000020": {"id": "900000000000000020", "name": "writable", "type": 0},
					"900000000000000021": {"id": "900000000000000021", "name": "readonly", "type": 0}
				}
			},
			"options": [{
				"name": %q,
				"type": 1,
				"options": [%s]
			}]
		}
	}`, guildID, userID, subcommand, optionsJSON)

	ev, err := dc.NewCommandEventFromPayload([]byte(payload))
	if err != nil {
		t.Fatalf("NewCommandEventFromPayload() error: %v", err)
	}
	return ev
}

func TestGetSlashServerWatchCommand(t *testing.T) {
	cmd := GetSlashServerWatchCommand("server-watch")
	if cmd.DefaultMemberPermissions == nil || *cmd.DefaultMemberPermissions != 0 {
		t.Fatalf("expected DefaultMemberPermissions=0, got %v", cmd.DefaultMemberPermissions)
	}
	if len(cmd.Contexts) != 1 || cmd.Contexts[0] != dc.ContextGuild {
		t.Fatalf("expected ContextGuild only, got %v", cmd.Contexts)
	}
	if len(cmd.IntegrationTypes) != 1 || cmd.IntegrationTypes[0] != dc.IntegrationGuildInstall {
		t.Fatalf("expected IntegrationGuildInstall only, got %v", cmd.IntegrationTypes)
	}

	subNames := make(map[string]bool)
	for _, opt := range cmd.Options {
		if sc, ok := opt.(dc.SubCommand); ok {
			subNames[sc.Name] = true
		}
	}
	for _, want := range []string{"colleggtibles", "contracts", "events", "clear", "status"} {
		if !subNames[want] {
			t.Errorf("missing subcommand %q", want)
		}
	}
}

func TestHandleServerWatchPermissionsAndCRUD(t *testing.T) {
	origAppID := config.DiscordAppID
	config.DiscordAppID = "bot-app-1"
	t.Cleanup(func() { config.DiscordAppID = origAppID })

	guildID := "900000000000000001"
	adminID := "900000000000000010"
	nonAdminID := "900000000000000011"
	writableChan := "900000000000000020"
	readonlyChan := "900000000000000021"
	_ = guildstate.DeleteServerWatchesForGuild(guildID)
	t.Cleanup(func() { _ = guildstate.DeleteServerWatchesForGuild(guildID) })

	const permAdmin = dc.Permissions(1 << 3)
	const permSend = dc.Permissions(1 << 11)

	client := dctest.New().
		WithPermissions(adminID, "3", permAdmin).
		WithPermissions(nonAdminID, "3", permSend).
		WithPermissions(config.DiscordAppID, writableChan, permSend).
		WithPermissions(config.DiscordAppID, readonlyChan, 0)

	// 1. Non-admin is rejected
	nonAdminEv := newServerWatchCommandEvent(t, guildID, nonAdminID, "colleggtibles",
		fmt.Sprintf(`{"name":"channel","type":7,"value":%q}`, writableChan))
	HandleServerWatch(client, nonAdminEv)
	if len(nonAdminEv.Followups) == 0 || !strings.Contains(nonAdminEv.Followups[len(nonAdminEv.Followups)-1].Content, "Only server administrators") {
		t.Fatalf("expected non-admin rejection, got %+v", nonAdminEv.Followups)
	}

	// 2. Unwritable channel is rejected with feedback
	unwritableEv := newServerWatchCommandEvent(t, guildID, adminID, "colleggtibles",
		fmt.Sprintf(`{"name":"channel","type":7,"value":%q}`, readonlyChan))
	HandleServerWatch(client, unwritableEv)
	if len(unwritableEv.Followups) == 0 || !strings.Contains(unwritableEv.Followups[len(unwritableEv.Followups)-1].Content, "cannot write") {
		t.Fatalf("expected unwritable channel feedback, got %+v", unwritableEv.Followups)
	}
	if _, err := guildstate.GetServerWatch(ServerWatchTypeColleggtibles, guildID); err == nil {
		t.Fatal("expected watch not to be saved when bot lacks write permissions")
	}

	// 3. Admin configures contracts watch with leggy, te-override, ultra
	contractsEv := newServerWatchCommandEvent(t, guildID, adminID, "contracts",
		fmt.Sprintf(`{"name":"channel","type":7,"value":%q},{"name":"include-leggy","type":5,"value":true},{"name":"te-override","type":4,"value":250},{"name":"ultra","type":5,"value":false}`, writableChan))
	HandleServerWatch(client, contractsEv)
	if len(contractsEv.Followups) == 0 || !strings.Contains(contractsEv.Followups[len(contractsEv.Followups)-1].Content, "write permissions verified") {
		t.Fatalf("expected success feedback, got %+v", contractsEv.Followups)
	}

	w, err := guildstate.GetServerWatch(ServerWatchTypeContracts, guildID)
	if err != nil {
		t.Fatalf("expected contracts watch in DB: %v", err)
	}
	opts := parseServerWatchOptions(w.OptionsJson.String)
	if !opts.IncludeLeggy || opts.TEOverride == nil || *opts.TEOverride != 250 || opts.IncludeUltra {
		t.Fatalf("unexpected saved contract options: %+v", opts)
	}

	// 4. Updating contracts watch replaces the single watch for that type
	contractsUpdateEv := newServerWatchCommandEvent(t, guildID, adminID, "contracts",
		fmt.Sprintf(`{"name":"channel","type":7,"value":%q}`, writableChan))
	HandleServerWatch(client, contractsUpdateEv)
	if len(contractsUpdateEv.Followups) == 0 || !strings.Contains(contractsUpdateEv.Followups[len(contractsUpdateEv.Followups)-1].Content, "Updated **contracts**") {
		t.Fatalf("expected Updated feedback, got %+v", contractsUpdateEv.Followups)
	}

	// 5. Status shows configured watch
	statusEv := newServerWatchCommandEvent(t, guildID, adminID, "status", "")
	HandleServerWatch(client, statusEv)
	if len(statusEv.Followups) == 0 || !strings.Contains(statusEv.Followups[len(statusEv.Followups)-1].Content, writableChan) {
		t.Fatalf("expected status to include channel, got %+v", statusEv.Followups)
	}

	// 6. Clear removes the watch
	clearEv := newServerWatchCommandEvent(t, guildID, adminID, "clear", `{"name":"type","type":3,"value":"contracts"}`)
	HandleServerWatch(client, clearEv)
	if len(clearEv.Followups) == 0 || !strings.Contains(clearEv.Followups[len(clearEv.Followups)-1].Content, "Cleared **contracts**") {
		t.Fatalf("expected clear confirmation, got %+v", clearEv.Followups)
	}
	if _, err := guildstate.GetServerWatch(ServerWatchTypeContracts, guildID); err == nil {
		t.Fatal("expected contracts watch to be deleted")
	}
}

func TestCheckServerWatchesNotificationsAndDedup(t *testing.T) {
	origAppID := config.DiscordAppID
	config.DiscordAppID = "bot-app-1"
	t.Cleanup(func() { config.DiscordAppID = origAppID })

	guildID := "900000000000000002"
	contractsChan := "900000000000000030"
	colleggtiblesChan := "900000000000000031"
	eventsChan := "900000000000000032"
	_ = guildstate.DeleteServerWatchesForGuild(guildID)
	t.Cleanup(func() { _ = guildstate.DeleteServerWatchesForGuild(guildID) })

	origContracts := ei.EggIncContracts
	origContractsAll := ei.EggIncContractsAll
	origCustomEggs := ei.CustomEggMap
	ei.EventMutex.Lock()
	origEvents := ei.EggIncEvents
	ei.EventMutex.Unlock()

	t.Cleanup(func() {
		ei.EggIncContracts = origContracts
		ei.EggIncContractsAll = origContractsAll
		ei.CustomEggMap = origCustomEggs
		ei.EventMutex.Lock()
		ei.EggIncEvents = origEvents
		ei.EventMutex.Unlock()
	})

	now := time.Now().UTC()
	testContract := ei.EggIncContract{
		ID:                        "sw-test-contract",
		Name:                      "Server Watch Test",
		EggName:                   "sw-custom-egg",
		MaxCoopSize:               4,
		LengthInSeconds:           86400,
		MinutesPerToken:           60,
		ChickenRuns:               4,
		ChickenRunCooldownMinutes: 60,
		TargetAmount:              []float64{1e15},
		ValidFrom:                 now.Add(-time.Hour),
		ValidUntil:                now.Add(48 * time.Hour),
		ContractVersion:           2,
		Grade: func() []ei.ContractGrade {
			g := make([]ei.ContractGrade, 6)
			g[ei.Contract_GRADE_AAA] = ei.ContractGrade{
				TargetAmount:    []float64{1e15},
				LengthInSeconds: 86400,
			}
			return g
		}(),
		ModifierSR:     1.0,
		ModifierELR:    1.0,
		ModifierHabCap: 1.0,
	}
	ei.EggIncContracts = []ei.EggIncContract{testContract}
	ei.EggIncContractsAll = map[string]ei.EggIncContract{
		testContract.ID: testContract,
	}
	ei.CustomEggMap = map[string]*ei.EggIncCustomEgg{
		"sw-custom-egg": {
			ID:                   "sw-custom-egg",
			Name:                 "Test Egg",
			Value:                1.5,
			DimensionName:        "IHR",
			DimensionValueString: []string{"+5%"},
		},
	}
	ei.EventMutex.Lock()
	ei.EggIncEvents = []ei.EggEvent{
		{
			ID:         "sw-ev-common",
			EventType:  "earnings-boost",
			Message:    "2x Earnings",
			Multiplier: 2.0,
			Ultra:      false,
			StartTime:  now.Add(-time.Minute),
			EndTime:    now.Add(time.Hour),
		},
		{
			ID:         "sw-ev-ultra",
			EventType:  "research-sale",
			Message:    "Ultra Research Sale",
			Multiplier: 0.3,
			Ultra:      true,
			StartTime:  now.Add(-time.Minute),
			EndTime:    now.Add(time.Hour),
		},
	}
	ei.EventMutex.Unlock()

	if err := guildstate.UpsertServerWatch(ServerWatchTypeContracts, guildID, contractsChan, `{"include_leggy":true,"te_override":200,"include_ultra":true}`, ""); err != nil {
		t.Fatalf("UpsertServerWatch(contracts) error: %v", err)
	}
	if err := guildstate.UpsertServerWatch(ServerWatchTypeColleggtibles, guildID, colleggtiblesChan, `{}`, ""); err != nil {
		t.Fatalf("UpsertServerWatch(colleggtibles) error: %v", err)
	}
	if err := guildstate.UpsertServerWatch(ServerWatchTypeEvents, guildID, eventsChan, `{"include_ultra":false}`, ""); err != nil {
		t.Fatalf("UpsertServerWatch(events) error: %v", err)
	}

	client := dctest.New()
	checkServerWatches(client, map[string]bool{"sw-custom-egg": true})

	var gotContracts, gotColleggtibles, gotEvents int
	msgIdx := 0
	for _, call := range client.Calls {
		if call.Method != "SendMessage" {
			continue
		}
		chID := call.Args[0]
		msg := client.SentMessages[msgIdx]
		msgIdx++
		switch chID {
		case contractsChan:
			gotContracts++
			var contractText string
			if len(msg.Components) == 1 {
				if td, ok := msg.Components[0].(dc.TextDisplay); ok {
					contractText = td.Content
				}
			}
			if !strings.Contains(contractText, "Leggy set 200 TE") {
				t.Errorf("expected TE override 200 in contract estimate, got components=%+v content=%q", msg.Components, msg.Content)
			}
			if !strings.Contains(contractText, "Leggy Set:") {
				t.Errorf("expected Leggy Set in contract estimate, got:\n%s", contractText)
			}
		case colleggtiblesChan:
			gotColleggtibles++
		case eventsChan:
			gotEvents++
			if len(msg.Components) != 1 {
				t.Errorf("expected 1 container component for common events, got %d", len(msg.Components))
			} else if container, ok := msg.Components[0].(dc.Container); !ok {
				t.Errorf("expected dc.Container, got %T", msg.Components[0])
			} else {
				if container.AccentColor != eventNormalAccentColor {
					t.Errorf("expected normal event accent color 0x%X, got 0x%X", eventNormalAccentColor, container.AccentColor)
				}
				var allText strings.Builder
				hasThumb := false
				for _, sub := range container.Components {
					switch s := sub.(type) {
					case dc.TextDisplay:
						allText.WriteString(s.Content)
					case dc.Section:
						for _, td := range s.Components {
							allText.WriteString(td.Content)
						}
						if thumb, ok := s.Accessory.(dc.Thumbnail); ok && strings.HasPrefix(thumb.URL, "attachment://event_") {
							hasThumb = true
						}
					}
				}
				text := allText.String()
				if strings.Contains(text, "Ultra Research Sale") {
					t.Errorf("did not expect Ultra event when include_ultra=false, got:\n%s", text)
				}
				if !strings.Contains(text, "<t:") {
					t.Errorf("expected Discord timestamps in event container, got:\n%s", text)
				}
				if !hasThumb || len(msg.Files) != 1 {
					t.Errorf("expected 1 event icon thumbnail attachment, got hasThumb=%t files=%d", hasThumb, len(msg.Files))
				}
			}
		}
	}

	if gotContracts != 1 {
		t.Errorf("expected 1 contract message, got %d", gotContracts)
	}
	if gotColleggtibles != 1 {
		t.Errorf("expected 1 colleggtible message (new egg only, not contract), got %d", gotColleggtibles)
	}
	if gotEvents != 1 {
		t.Errorf("expected 1 event message, got %d", gotEvents)
	}

	// Second run must deduplicate and send nothing new.
	prevCalls := len(client.Calls)
	checkServerWatches(client, map[string]bool{"sw-custom-egg": true})
	for _, call := range client.Calls[prevCalls:] {
		if call.Method == "SendMessage" {
			t.Errorf("expected no duplicate SendMessage calls on second run, got %+v", call)
		}
	}

	// Third run with a newly added common event should only post the new event (not repeat sw-ev-common).
	ei.EventMutex.Lock()
	ei.EggIncEvents = append(ei.EggIncEvents, ei.EggEvent{
		ID:         "sw-ev-common-2",
		EventType:  "drone-boost",
		Message:    "4x Drone Rewards",
		Multiplier: 4.0,
		Ultra:      false,
		StartTime:  now,
		EndTime:    now.Add(24 * time.Hour),
	})
	ei.EventMutex.Unlock()

	prevMsgs := len(client.SentMessages)
	checkServerWatches(client, nil)
	if len(client.SentMessages) != prevMsgs+1 {
		t.Fatalf("expected 1 new event message, got %d", len(client.SentMessages)-prevMsgs)
	}
	newMsg := client.SentMessages[prevMsgs]
	var newText strings.Builder
	for _, comp := range newMsg.Components {
		if c, ok := comp.(dc.Container); ok {
			for _, sub := range c.Components {
				if s, ok := sub.(dc.Section); ok {
					for _, td := range s.Components {
						newText.WriteString(td.Content)
					}
				}
			}
		}
	}
	if !strings.Contains(newText.String(), "4x Drone Rewards") {
		t.Errorf("expected new event in message, got:\n%s", newText.String())
	}
	if strings.Contains(newText.String(), "2x Earnings") {
		t.Errorf("expected previously notified event not to be repeated, got:\n%s", newText.String())
	}
}

func TestHandleServerWatchTestSubcommand(t *testing.T) {
	origAppID := config.DiscordAppID
	config.DiscordAppID = "bot-app-1"
	t.Cleanup(func() { config.DiscordAppID = origAppID })

	guildID := "900000000000000003"
	adminID := "900000000000000010"
	contractsChan := "900000000000000040"
	colleggtiblesChan := "900000000000000041"
	eventsChan := "900000000000000042"
	_ = guildstate.DeleteServerWatchesForGuild(guildID)
	t.Cleanup(func() { _ = guildstate.DeleteServerWatchesForGuild(guildID) })

	origHome := guildstate.GetGuildSettingString("DEFAULT", "home_guild")
	guildstate.SetGuildSettingString("DEFAULT", "home_guild", guildID)
	t.Cleanup(func() { guildstate.SetGuildSettingString("DEFAULT", "home_guild", origHome) })

	origContracts := ei.EggIncContracts
	origContractsAll := ei.EggIncContractsAll
	origCustomEggs := ei.CustomEggMap
	t.Cleanup(func() {
		ei.EggIncContracts = origContracts
		ei.EggIncContractsAll = origContractsAll
		ei.CustomEggMap = origCustomEggs
	})

	now := time.Now().UTC()
	testContract := ei.EggIncContract{
		ID:                        "sw-sample-contract",
		Name:                      "Sample Contract",
		EggName:                   "medical",
		MaxCoopSize:               4,
		LengthInSeconds:           86400,
		MinutesPerToken:           60,
		ChickenRuns:               4,
		ChickenRunCooldownMinutes: 60,
		TargetAmount:              []float64{1e15},
		ValidFrom:                 now.Add(-time.Hour),
		ValidUntil:                now.Add(48 * time.Hour),
		ContractVersion:           2,
		Grade: func() []ei.ContractGrade {
			g := make([]ei.ContractGrade, 6)
			g[ei.Contract_GRADE_AAA] = ei.ContractGrade{
				TargetAmount:    []float64{1e15},
				LengthInSeconds: 86400,
			}
			return g
		}(),
		ModifierSR:     1.0,
		ModifierELR:    1.0,
		ModifierHabCap: 1.0,
	}
	ei.EggIncContracts = []ei.EggIncContract{testContract}
	ei.EggIncContractsAll = map[string]ei.EggIncContract{testContract.ID: testContract}
	ei.CustomEggMap = map[string]*ei.EggIncCustomEgg{
		"sw-sample-egg": {
			ID:                   "sw-sample-egg",
			Name:                 "Sample Egg",
			Value:                1.5,
			DimensionName:        "IHR",
			DimensionValueString: []string{"+5%"},
		},
	}

	_ = guildstate.UpsertServerWatch(ServerWatchTypeContracts, guildID, contractsChan, `{"include_leggy":true,"te_override":150}`, "")
	_ = guildstate.UpsertServerWatch(ServerWatchTypeColleggtibles, guildID, colleggtiblesChan, `{}`, "")
	_ = guildstate.UpsertServerWatch(ServerWatchTypeEvents, guildID, eventsChan, `{}`, "")

	const permAdmin = dc.Permissions(1 << 3)
	client := dctest.New().WithPermissions(adminID, "3", permAdmin)

	testEv := newServerWatchCommandEvent(t, guildID, adminID, "test", "")
	HandleServerWatch(client, testEv)

	if len(testEv.Followups) == 0 || !strings.Contains(testEv.Followups[len(testEv.Followups)-1].Content, "Server Watch Test Output") {
		t.Fatalf("expected test output summary, got %+v", testEv.Followups)
	}

	sentByChan := make(map[string]int)
	for _, call := range client.Calls {
		if call.Method == "SendMessage" {
			sentByChan[call.Args[0]]++
		}
	}
	if sentByChan[contractsChan] != 1 || sentByChan[colleggtiblesChan] != 1 || sentByChan[eventsChan] != 1 {
		t.Fatalf("expected 1 sample message per configured channel, got %+v", sentByChan)
	}

	// Non-dev guild is rejected when not running as dev bot
	if !config.IsDevBot() {
		otherEv := newServerWatchCommandEvent(t, "900000000000000099", adminID, "test", "")
		HandleServerWatch(client, otherEv)
		if len(otherEv.Followups) == 0 || !strings.Contains(otherEv.Followups[len(otherEv.Followups)-1].Content, "only available on the dev server") {
			t.Fatalf("expected dev-server restriction message, got %+v", otherEv.Followups)
		}
	}
}
