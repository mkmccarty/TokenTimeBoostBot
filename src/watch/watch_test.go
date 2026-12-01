package watch

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

func TestParseEventWatchTarget(t *testing.T) {
	tests := []struct {
		targetID  string
		wantType  string
		wantUltra bool
		wantRep   bool
	}{
		{"boost-duration:false:false", "boost-duration", false, false},
		{"earnings-boost:true:true", "earnings-boost", true, true},
		{"prestige-boost:true:true", "prestige-boost", true, true},
		{"vehicle-sale", "vehicle-sale", false, false},
		{"hab-sale:true", "hab-sale", true, false},
	}

	for _, tt := range tests {
		gotType, gotUltra, gotRep := parseEventWatchTarget(tt.targetID)
		if gotType != tt.wantType || gotUltra != tt.wantUltra || gotRep != tt.wantRep {
			t.Errorf("parseEventWatchTarget(%q) = (%q, %t, %t), want (%q, %t, %t)",
				tt.targetID, gotType, gotUltra, gotRep, tt.wantType, tt.wantUltra, tt.wantRep)
		}
	}
}

func TestMarkEventNotified(t *testing.T) {
	userID := "test-user-mark-notified"
	eventID := "double-prestige-event-id-999"

	// Clear out any old test data from farmerstate
	farmerstate.SetMiscSettingString(userID, "notified_events", "")

	// 1. Should notify first time
	if !markEventNotified(userID, eventID) {
		t.Errorf("Expected markEventNotified to return true for first notification of %s", eventID)
	}

	// 2. Should NOT notify second time
	if markEventNotified(userID, eventID) {
		t.Errorf("Expected markEventNotified to return false for second notification of %s", eventID)
	}

	// 3. Different event ID should notify
	if !markEventNotified(userID, "another-event-id") {
		t.Errorf("Expected markEventNotified to return true for new event ID")
	}
}

func TestWatchActAs(t *testing.T) {
	mainUser := "100000000000000071"
	altUser := "100000000000000072"
	stranger := "100000000000000079"
	channelID := "3"

	// Clean up any old state
	farmerstate.DeleteUserWatches(mainUser)
	farmerstate.DeleteUserWatches(altUser)
	_ = farmerstate.ClearActAsSwitch(mainUser, channelID)
	_ = farmerstate.RemoveActAsLink(mainUser, altUser)

	// Link accounts and switch to altUser in channelID
	_ = farmerstate.AddActAsLink(mainUser, altUser)
	_ = farmerstate.SetActAsSwitch(mainUser, channelID, altUser, time.Now().Add(2*time.Hour))

	// 1. /watch contract while acting as altUser
	contractEvent := dctest.SubcommandEventWithUser("watch", "contract", mainUser,
		dctest.StringOption{Name: "contract-id", Value: "test-c-999"},
	)
	HandleWatch(contractEvent)

	// Verify watch was added to altUser, not mainUser
	watchesAlt := farmerstate.GetWatchesForUser(altUser)
	if len(watchesAlt) != 1 || watchesAlt[0].TargetID != "test-c-999" {
		t.Fatalf("expected 1 watch for altUser test-c-999, got %+v", watchesAlt)
	}
	watchesMain := farmerstate.GetWatchesForUser(mainUser)
	if len(watchesMain) != 0 {
		t.Errorf("expected 0 watches for mainUser, got %+v", watchesMain)
	}
	if len(contractEvent.Followups) == 0 || !strings.Contains(contractEvent.Followups[len(contractEvent.Followups)-1].Content, altUser) {
		t.Errorf("expected act-as notice for altUser in response, got: %+v", contractEvent.Followups)
	}

	// 2. /watch colleggtible while acting as altUser
	collEvent := dctest.SubcommandEventWithUser("watch", "colleggtible", mainUser,
		dctest.StringOption{Name: "colleggtible-id", Value: "test-coll-888"},
	)
	HandleWatch(collEvent)

	watchesAlt = farmerstate.GetWatchesForUser(altUser)
	if len(watchesAlt) != 2 {
		t.Fatalf("expected 2 watches for altUser, got %d", len(watchesAlt))
	}

	// 3. /watch status while acting as altUser
	statusEvent := dctest.SubcommandEventWithUser("watch", "status", mainUser)
	HandleWatch(statusEvent)

	if len(statusEvent.Followups) == 0 {
		t.Fatalf("expected followups from /watch status")
	}
	lastStatusMsg := statusEvent.Followups[len(statusEvent.Followups)-1].Content
	if !strings.Contains(lastStatusMsg, altUser) {
		t.Errorf("expected status page header to mention altUser, got: %s", lastStatusMsg)
	}

	// 4. Test button interactions: mainUser interacting with altUser's status page
	sortButtonEvent := dctest.ComponentButtonEventWithUser(
		"watch-toggle-sort#"+altUser+"#0",
		mainUser,
	)
	HandleToggleSort(sortButtonEvent)
	if sortButtonEvent.LastResponse != nil && strings.Contains(sortButtonEvent.LastResponse.Content, "only interact") {
		t.Errorf("expected linked mainUser to be authorized to click toggle sort, but was rejected")
	}

	// 5. Test button interaction by an unauthorized stranger
	unauthButtonEvent := dctest.ComponentButtonEventWithUser(
		"watch-toggle-sort#"+altUser+"#0",
		stranger,
	)
	HandleToggleSort(unauthButtonEvent)
	if unauthButtonEvent.LastResponse == nil || !strings.Contains(unauthButtonEvent.LastResponse.Content, "only interact") {
		t.Errorf("expected unauthorized user to be rejected, got: %+v", unauthButtonEvent.LastResponse)
	}

	// Clean up
	farmerstate.DeleteUserWatches(mainUser)
	farmerstate.DeleteUserWatches(altUser)
	_ = farmerstate.ClearActAsSwitch(mainUser, channelID)
	_ = farmerstate.RemoveActAsLink(mainUser, altUser)
}

func TestWatchStatusShowsSiloAndContractWatches(t *testing.T) {
	origVirtueFile := virtueSiloWatchesFile
	origContractSiloFile := contractSiloWatchesFile
	origContractCompFile := contractCompletionWatchesFile
	tmpDir := t.TempDir()
	virtueSiloWatchesFile = filepath.Join(tmpDir, "virtue_silo_watches.json")
	contractSiloWatchesFile = filepath.Join(tmpDir, "contract_silo_watches.json")
	contractCompletionWatchesFile = filepath.Join(tmpDir, "contract_completion_watches.json")
	t.Cleanup(func() {
		virtueSiloWatchesFile = origVirtueFile
		contractSiloWatchesFile = origContractSiloFile
		contractCompletionWatchesFile = origContractCompFile
	})

	userID := "100000000000000210"
	farmerstate.DeleteUserWatches(userID)
	t.Cleanup(func() {
		farmerstate.DeleteUserWatches(userID)
	})

	nextCheck := time.Now().Add(2 * time.Hour).Unix()
	// Quiet hours +4 to +14 EST => 13:00 to 23:00 America/Los_Angeles
	startTOD := int64(eggStandardHour(4) * 3600)
	endTOD := int64(eggStandardHour(14) * 3600)

	upsertVirtueSiloWatch(virtueSiloWatch{
		UserID:        userID,
		NotifyUserID:  userID,
		OffsetSeconds: 1800,
		NextCheckAt:   nextCheck,
		QuietHoursSet: true,
		QuietStartTOD: startTOD,
		QuietEndTOD:   endTOD,
	})
	upsertContractSiloWatch(contractSiloWatch{
		UserID:        userID,
		NotifyUserID:  userID,
		ContractID:    "test-contract-1",
		CoopID:        "coop-alpha",
		OffsetSeconds: 900,
		NextCheckAt:   nextCheck,
		QuietHoursSet: true,
		QuietStartTOD: startTOD,
		QuietEndTOD:   endTOD,
	})
	upsertContractCompletionWatch(contractCompletionWatch{
		UserID:        userID,
		NotifyUserID:  userID,
		ContractID:    "test-contract-2",
		CoopID:        "coop-beta",
		OffsetSeconds: 3600,
		NextCheckAt:   nextCheck,
		QuietHoursSet: false,
	})

	// 1. User has ONLY timer watches (no regular watches).
	statusEv := dctest.SubcommandEventWithUser("watch", "status", userID)
	HandleWatch(statusEv)
	if len(statusEv.Followups) == 0 {
		t.Fatalf("expected followup from /watch status")
	}
	content := statusEv.Followups[len(statusEv.Followups)-1].Content
	for _, want := range []string{
		"Active Silo & Contract Watches",
		"Virtue Silos",
		"30m before",
		"Contract Silos",
		"test-contract-1/coop-alpha",
		"15m before",
		"+4 to +14 EST",
		"Contract Completion",
		"test-contract-2/coop-beta",
		"1h before",
		"Quiet: None",
		"notify before quiet hours start using their configured offset",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("expected /watch status output to contain %q, got:\n%s", want, content)
		}
	}

	// 2. User also has a regular contract watch -> both sections appear together.
	farmerstate.AddWatch(userID, WatchTypeContract, "test-c-status")
	statusEv2 := dctest.SubcommandEventWithUser("watch", "status", userID)
	HandleWatch(statusEv2)
	if len(statusEv2.Followups) == 0 {
		t.Fatalf("expected followup from /watch status with combined watches")
	}
	content2 := statusEv2.Followups[len(statusEv2.Followups)-1].Content
	timerIdx := strings.Index(content2, "Active Silo & Contract Watches")
	regularIdx := strings.Index(content2, "test-c-status")
	if timerIdx == -1 || regularIdx == -1 || timerIdx > regularIdx {
		t.Errorf("expected Active Silo & Contract Watches to appear before regular watches, got:\n%s", content2)
	}
}

func TestWatchStatusQuietHoursEditFlow(t *testing.T) {
	origVirtueFile := virtueSiloWatchesFile
	origContractSiloFile := contractSiloWatchesFile
	origContractCompFile := contractCompletionWatchesFile
	tmpDir := t.TempDir()
	virtueSiloWatchesFile = filepath.Join(tmpDir, "virtue_silo_watches.json")
	contractSiloWatchesFile = filepath.Join(tmpDir, "contract_silo_watches.json")
	contractCompletionWatchesFile = filepath.Join(tmpDir, "contract_completion_watches.json")
	t.Cleanup(func() {
		virtueSiloMu.Lock()
		for k, tm := range virtueSiloTimers {
			tm.Stop()
			delete(virtueSiloTimers, k)
		}
		virtueSiloMu.Unlock()
		contractSiloMu.Lock()
		for k, tm := range contractSiloTimers {
			tm.Stop()
			delete(contractSiloTimers, k)
		}
		contractSiloMu.Unlock()
		contractCompletionMu.Lock()
		for k, tm := range contractCompletionTimers {
			tm.Stop()
			delete(contractCompletionTimers, k)
		}
		contractCompletionMu.Unlock()

		virtueSiloWatchesFile = origVirtueFile
		contractSiloWatchesFile = origContractSiloFile
		contractCompletionWatchesFile = origContractCompFile
	})

	userID := "100000000000000211"
	strangerID := "100000000000000212"
	farmerstate.DeleteUserWatches(userID)
	farmerstate.SetMiscSettingString(userID, "watch_quiet_start", "")
	farmerstate.SetMiscSettingString(userID, "watch_quiet_end", "")
	t.Cleanup(func() {
		farmerstate.DeleteUserWatches(userID)
		farmerstate.SetMiscSettingString(userID, "watch_quiet_start", "")
		farmerstate.SetMiscSettingString(userID, "watch_quiet_end", "")
	})

	nextCheck := time.Now().Add(2 * time.Hour).Unix()
	upsertVirtueSiloWatch(virtueSiloWatch{
		UserID:               userID,
		NotifyUserID:         userID,
		OffsetSeconds:        1800,
		NextCheckAt:          nextCheck,
		LastNotifiedNotifyAt: 12345,
	})
	upsertContractSiloWatch(contractSiloWatch{
		UserID:               userID,
		NotifyUserID:         userID,
		ContractID:           "c-quiet",
		CoopID:               "coop-q",
		OffsetSeconds:        900,
		NextCheckAt:          nextCheck,
		LastNotifiedNotifyAt: 12345,
	})
	upsertContractCompletionWatch(contractCompletionWatch{
		UserID:        userID,
		NotifyUserID:  userID,
		ContractID:    "c-quiet",
		CoopID:        "coop-q",
		OffsetSeconds: 3600,
		NextCheckAt:   nextCheck,
	})

	// 1. /watch status includes the Quiet Hours button even with only timer watches.
	statusEv := dctest.SubcommandEventWithUser("watch", "status", userID)
	HandleWatch(statusEv)
	lastMsg := statusEv.Followups[len(statusEv.Followups)-1]
	if len(lastMsg.Components) == 0 {
		t.Fatalf("expected Quiet Hours button row on /watch status")
	}
	row := lastMsg.Components[0].(dc.ActionRow)
	quietBtn := row.Components[0].(dc.Button)
	if quietBtn.CustomID != "watch-quiet-open#"+userID {
		t.Fatalf("unexpected Quiet Hours button CustomID: %s", quietBtn.CustomID)
	}

	// 2. Unauthorized user cannot open quiet hours editor.
	unauthEv := dctest.ComponentButtonEventWithUser(quietBtn.CustomID, strangerID)
	HandleWatchQuietOpen(unauthEv)
	if unauthEv.LastResponse == nil || !strings.Contains(unauthEv.LastResponse.Content, "only manage your own") {
		t.Fatalf("expected unauthorized rejection, got %+v", unauthEv.LastResponse)
	}

	// 3. Owner opens Quiet Hours editor, selects 10m offset (600s) and +5 to +13, and clicks Save.
	openEv := dctest.ComponentButtonEventWithUser(quietBtn.CustomID, userID)
	HandleWatchQuietOpen(openEv)
	if openEv.LastResponse == nil || !openEv.LastResponse.Ephemeral || len(openEv.LastResponse.Components) != 5 {
		t.Fatalf("expected ephemeral 5-component quiet hours prompt, got %+v", openEv.LastResponse)
	}

	offsetMenu := openEv.LastResponse.Components[1].(dc.ActionRow).Components[0].(dc.SelectMenu)
	for _, opt := range offsetMenu.Options {
		if strings.Contains(opt.Description, "silos run out") {
			t.Errorf("offset option description should apply to both silos and contracts, got: %q", opt.Description)
		}
	}
	offsetEv := dctest.ComponentSelectEventWithUser(offsetMenu.CustomID, userID, "600")
	HandleWatchQuietSelect(offsetEv)

	startMenu := offsetEv.LastResponse.Components[2].(dc.ActionRow).Components[0].(dc.SelectMenu)
	startEv := dctest.ComponentSelectEventWithUser(startMenu.CustomID, userID, "5")
	HandleWatchQuietSelect(startEv)

	endMenu := startEv.LastResponse.Components[3].(dc.ActionRow).Components[0].(dc.SelectMenu)
	endEv := dctest.ComponentSelectEventWithUser(endMenu.CustomID, userID, "13")
	HandleWatchQuietSelect(endEv)

	saveBtn := endEv.LastResponse.Components[4].(dc.ActionRow).Components[0].(dc.Button)
	saveEv := dctest.ComponentButtonEventWithUser(saveBtn.CustomID, userID)
	HandleWatchQuietSave(saveEv)

	wantStartTOD := int64(eggStandardHour(5) * 3600)
	wantEndTOD := int64(eggStandardHour(13) * 3600)

	if s, e := loadSavedQuietOffsets(userID); s != "5" || e != "13" {
		t.Errorf("saved quiet offsets = (%q, %q), want (\"5\", \"13\")", s, e)
	}
	if vw := getVirtueSiloWatchForUser(userID); vw == nil || vw.OffsetSeconds != 600 || !vw.QuietHoursSet || vw.QuietStartTOD != wantStartTOD || vw.QuietEndTOD != wantEndTOD || vw.LastNotifiedNotifyAt != 0 {
		t.Errorf("virtue silo watch not updated properly: %+v", vw)
	}
	if cs := getContractSiloWatchesForUser(userID); len(cs) != 1 || cs[0].OffsetSeconds != 600 || !cs[0].QuietHoursSet || cs[0].QuietStartTOD != wantStartTOD || cs[0].QuietEndTOD != wantEndTOD || cs[0].LastNotifiedNotifyAt != 0 {
		t.Errorf("contract silo watch not updated properly: %+v", cs)
	}
	if cc := getContractCompletionWatchesForUser(userID); len(cc) != 1 || cc[0].OffsetSeconds != 600 || !cc[0].QuietHoursSet || cc[0].QuietStartTOD != wantStartTOD || cc[0].QuietEndTOD != wantEndTOD {
		t.Errorf("contract completion watch not updated properly: %+v", cc)
	}

	// 4. Clearing quiet hours via Save with -1/-1 clears defaults and all active watches.
	clearSaveEv := dctest.ComponentButtonEventWithUser("watch-quiet-save#"+userID+"#900#-1#-1", userID)
	HandleWatchQuietSave(clearSaveEv)
	if s, e := loadSavedQuietOffsets(userID); s != "unset" || e != "unset" {
		t.Errorf("expected cleared quiet offsets, got (%q, %q)", s, e)
	}
	if vw := getVirtueSiloWatchForUser(userID); vw == nil || vw.QuietHoursSet || vw.OffsetSeconds != 900 {
		t.Errorf("expected virtue silo watch quiet hours cleared and offset 900, got %+v", vw)
	}
	if cs := getContractSiloWatchesForUser(userID); len(cs) != 1 || cs[0].QuietHoursSet || cs[0].OffsetSeconds != 900 {
		t.Errorf("expected contract silo watch quiet hours cleared and offset 900, got %+v", cs)
	}
	if cc := getContractCompletionWatchesForUser(userID); len(cc) != 1 || cc[0].QuietHoursSet || cc[0].OffsetSeconds != 900 {
		t.Errorf("expected contract completion watch quiet hours cleared and offset 900, got %+v", cc)
	}
}
