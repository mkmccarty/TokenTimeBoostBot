package watch

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

func setupContractSilosTestEnv(t *testing.T) {
	t.Helper()

	origFile := contractSiloWatchesFile
	contractSiloWatchesFile = filepath.Join(t.TempDir(), "contract_silo_watches.json")

	origResearches := ei.EggIncResearchesMap
	ei.EggIncResearchesMap = map[string]ei.EggResearches{
		"silo_capacity": {
			ID:             "silo_capacity",
			EffectType:     "additive",
			LevelsCompound: "additive",
			PerLevel:       6,
		},
	}

	origFetch := fetchContractCoopStatus
	origFetchUncached := fetchContractCoopStatusUncached

	t.Cleanup(func() {
		contractSiloMu.Lock()
		for k, tm := range contractSiloTimers {
			tm.Stop()
			delete(contractSiloTimers, k)
		}
		contractSiloMu.Unlock()

		contractSiloWatchesFile = origFile
		ei.EggIncResearchesMap = origResearches
		fetchContractCoopStatus = origFetch
		fetchContractCoopStatusUncached = origFetchUncached
	})
}

func makeTestCoopStatus(contributors []*ei.ContractCoopStatusResponse_ContributionInfo, secRem float64, allGoals bool) *ei.ContractCoopStatusResponse {
	status := ei.ContractCoopStatusResponse_NO_ERROR
	return &ei.ContractCoopStatusResponse{
		ResponseStatus:   &status,
		Contributors:     contributors,
		SecondsRemaining: &secRem,
		AllGoalsAchieved: &allGoals,
	}
}

func TestContractSilosPromptFlowAndClear(t *testing.T) {
	setupContractSilosTestEnv(t)

	userID := "100000000000000101"
	farmerstate.SetEggIncName(userID, "StdFarmerTest")

	u32 := func(v uint32) *uint32 { return &v }
	f64 := func(v float64) *float64 { return &v }
	sptr := func(v string) *string { return &v }

	now := time.Now()
	toggleEv := dctest.ComponentButtonEventWithUser("watch-csilos-toggle#test-contract#test-coop", userID)
	ackedBeforeFetch := false
	fetchContractCoopStatus = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, time.Time, string, error) {
		if toggleEv.LastResponse != nil && toggleEv.LastResponse.Ephemeral {
			ackedBeforeFetch = true
		}
		return makeTestCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserName: sptr("StdFarmerTest"),
				FarmInfo: &ei.PlayerFarmInfo{
					PermitLevel: u32(ei.StandardPermitLevel),
					SilosOwned:  u32(2),
					EpicResearch: []*ei.Backup_ResearchItem{
						{Id: sptr("silo_capacity"), Level: u32(20)}, // 6h total
					},
					Timestamp: f64(-3600), // synced 1h ago -> expires in 5h
				},
			},
		}, 24*3600, false), now, "", nil
	}

	// 1. Toggle immediately acks ephemerally, then updates with offset menu (4 options) + 2 quiet menus + Confirm/Cancel
	HandleContractSilosToggle(toggleEv)
	if !ackedBeforeFetch {
		t.Fatalf("expected immediate ephemeral ack before fetchContractCoopStatus was called")
	}
	if toggleEv.LastResponse == nil || !toggleEv.LastResponse.Ephemeral {
		t.Fatalf("expected ephemeral response from HandleContractSilosToggle")
	}
	if len(toggleEv.LastResponse.Components) != 5 {
		t.Fatalf("expected 5 layout components, got %d", len(toggleEv.LastResponse.Components))
	}

	offsetRow := toggleEv.LastResponse.Components[1].(dc.ActionRow)
	offsetMenu := offsetRow.Components[0].(dc.SelectMenu)
	if len(offsetMenu.Options) != 4 {
		t.Fatalf("expected 4 offset options (5m, 10m, 15m, 30m), got %d", len(offsetMenu.Options))
	}
	wantVals := []string{"300", "600", "900", "1800"}
	for i, w := range wantVals {
		if offsetMenu.Options[i].Value != w {
			t.Errorf("offset option %d value = %q, want %q", i, offsetMenu.Options[i].Value, w)
		}
	}

	// 2. Select 10m offset (600s)
	offsetEv := dctest.ComponentSelectEventWithUser(offsetMenu.CustomID, userID, "600")
	HandleContractSilosSelect(offsetEv)
	if offsetEv.LastResponse == nil {
		t.Fatalf("expected update after selecting offset")
	}
	td := offsetEv.LastResponse.Components[0].(dc.TextDisplay)
	if !strings.Contains(td.Content, "10m") {
		t.Errorf("expected prompt text to reflect 10m offset, got: %s", td.Content)
	}

	// 3. Select Quiet Start = +2 and Quiet End = +10
	startMenu := offsetEv.LastResponse.Components[2].(dc.ActionRow).Components[0].(dc.SelectMenu)
	startEv := dctest.ComponentSelectEventWithUser(startMenu.CustomID, userID, "2")
	HandleContractSilosSelect(startEv)

	endMenu := startEv.LastResponse.Components[3].(dc.ActionRow).Components[0].(dc.SelectMenu)
	endEv := dctest.ComponentSelectEventWithUser(endMenu.CustomID, userID, "10")
	HandleContractSilosSelect(endEv)

	// 4. Confirm saves watch with OffsetSeconds = 600 and QuietHoursSet = true
	confirmBtn := endEv.LastResponse.Components[4].(dc.ActionRow).Components[0].(dc.Button)
	confirmEv := dctest.ComponentButtonEventWithUser(confirmBtn.CustomID, userID)
	HandleContractSilosConfirm(nil, confirmEv)

	contractSiloMu.Lock()
	list := loadContractSiloWatchesLocked()
	contractSiloMu.Unlock()
	if len(list) != 1 {
		t.Fatalf("expected 1 saved watch, got %d", len(list))
	}
	if list[0].OffsetSeconds != 600 || !list[0].QuietHoursSet || list[0].ContractID != "test-contract" || list[0].CoopID != "test-coop" {
		t.Fatalf("unexpected saved watch: %+v", list[0])
	}

	// 5. Clicking Silo Watch again prompts to clear the existing watch
	toggleAgainEv := dctest.ComponentButtonEventWithUser("watch-csilos-toggle#test-contract#test-coop", userID)
	HandleContractSilosToggle(toggleAgainEv)
	clearRow := toggleAgainEv.LastResponse.Components[1].(dc.ActionRow)
	clearBtn := clearRow.Components[0].(dc.Button)
	if clearBtn.Label != "Clear Watch" {
		t.Fatalf("expected Clear Watch button, got %+v", clearBtn)
	}

	clearEv := dctest.ComponentButtonEventWithUser(clearBtn.CustomID, userID)
	HandleContractSilosClear(clearEv)

	contractSiloMu.Lock()
	list = loadContractSiloWatchesLocked()
	contractSiloMu.Unlock()
	if len(list) != 0 {
		t.Fatalf("expected 0 watches after clear, got %d", len(list))
	}
}

func TestContractSilosPlayerDoesNotNeedWatch(t *testing.T) {
	setupContractSilosTestEnv(t)

	userID := "100000000000000102"
	farmerstate.SetEggIncName(userID, "ProFarmerTest")

	u32 := func(v uint32) *uint32 { return &v }
	f64 := func(v float64) *float64 { return &v }
	sptr := func(v string) *string { return &v }

	now := time.Now()
	fetchContractCoopStatus = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, time.Time, string, error) {
		return makeTestCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserName: sptr("ProFarmerTest"),
				FarmInfo: &ei.PlayerFarmInfo{
					PermitLevel: u32(ei.ProPermitLevel),
					SilosOwned:  u32(10),
					EpicResearch: []*ei.Backup_ResearchItem{
						{Id: sptr("silo_capacity"), Level: u32(20)}, // 30h total
					},
					Timestamp: f64(-3600), // synced 1h ago -> expires in 29h
				},
			},
		}, 10*3600, false), now, "", nil // contract ends in 10h
	}

	toggleEv := dctest.ComponentButtonEventWithUser("watch-csilos-toggle#short-contract#pro-coop", userID)
	HandleContractSilosToggle(toggleEv)
	if toggleEv.LastResponse == nil || !toggleEv.LastResponse.Ephemeral {
		t.Fatalf("expected ephemeral response")
	}
	if len(toggleEv.LastResponse.Components) != 1 {
		t.Fatalf("expected 1 informational TextDisplay component, got %d", len(toggleEv.LastResponse.Components))
	}
	td := toggleEv.LastResponse.Components[0].(dc.TextDisplay)
	if !strings.Contains(td.Content, "don't need a Silo Watch") || !strings.Contains(td.Content, "Pro Permit") || !strings.Contains(td.Content, "10") {
		t.Errorf("expected explanation of why silos aren't needed, got: %s", td.Content)
	}
}

func TestContractSilosAutoCancelOnCompletion(t *testing.T) {
	setupContractSilosTestEnv(t)

	scheduleContractSiloTimer(contractSiloWatch{
		UserID:        "test-user-a",
		NotifyUserID:  "test-user-a",
		ContractID:    "contract-alpha",
		CoopID:        "coop-1",
		OffsetSeconds: 900,
		NextCheckAt:   time.Now().Add(time.Hour).Unix(),
	})
	scheduleContractSiloTimer(contractSiloWatch{
		UserID:        "test-user-b",
		NotifyUserID:  "test-user-b",
		ContractID:    "contract-alpha",
		CoopID:        "coop-1",
		OffsetSeconds: 1800,
		NextCheckAt:   time.Now().Add(time.Hour).Unix(),
	})
	scheduleContractSiloTimer(contractSiloWatch{
		UserID:        "test-user-c",
		NotifyUserID:  "test-user-c",
		ContractID:    "contract-beta",
		CoopID:        "coop-2",
		OffsetSeconds: 900,
		NextCheckAt:   time.Now().Add(time.Hour).Unix(),
	})

	// Completed coop status for contract-alpha/coop-1 should cancel both watches for that coop only.
	completedStatus := makeTestCoopStatus(nil, 0, true)
	UpdateContractSiloWatchesFromCoopStatus("contract-alpha", "coop-1", completedStatus)

	contractSiloMu.Lock()
	remaining := loadContractSiloWatchesLocked()
	contractSiloMu.Unlock()

	if len(remaining) != 1 {
		t.Fatalf("expected 1 remaining watch (for other coop), got %d: %+v", len(remaining), remaining)
	}
	if remaining[0].ContractID != "contract-beta" || remaining[0].CoopID != "coop-2" {
		t.Errorf("unexpected remaining watch: %+v", remaining[0])
	}
}

func TestContractSiloWatchNotificationIncludesAccountName(t *testing.T) {
	setupContractSilosTestEnv(t)

	mainUserID := "100000000000000203"
	altUserID := "100000000000000204"
	u32 := func(v uint32) *uint32 { return &v }
	f64 := func(v float64) *float64 { return &v }
	sptr := func(v string) *string { return &v }

	now := time.Now()
	fetchContractCoopStatusUncached = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, time.Time, string, error) {
		return makeTestCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserName: sptr("ContractAltFarmer"),
				FarmInfo: &ei.PlayerFarmInfo{
					PermitLevel: u32(ei.StandardPermitLevel),
					SilosOwned:  u32(2),
					EpicResearch: []*ei.Backup_ResearchItem{
						{Id: sptr("silo_capacity"), Level: u32(20)}, // 6h total
					},
					Timestamp: f64(-5*3600 - 50*60), // expires in 10m
				},
			},
		}, 24*3600, false), now, "", nil
	}

	client := dctest.New()
	contractSiloMu.Lock()
	contractSiloClient = client
	contractSiloMu.Unlock()
	t.Cleanup(func() {
		contractSiloMu.Lock()
		contractSiloClient = nil
		contractSiloMu.Unlock()
	})

	rec := contractSiloWatch{
		UserID:        altUserID,
		NotifyUserID:  mainUserID,
		ChannelID:     "chan-contract",
		ContractID:    "contract-gamma",
		CoopID:        "coop-3",
		EggIncName:    "ContractAltFarmer",
		OffsetSeconds: 1800,
		NextCheckAt:   now.Add(-time.Minute).Unix(),
	}
	upsertContractSiloWatch(rec)

	checkContractSiloWatch(contractSiloKey(altUserID, rec.ContractID, rec.CoopID))

	if len(client.SentMessages) != 1 {
		t.Fatalf("expected 1 DM sent, got %d", len(client.SentMessages))
	}
	got := client.SentMessages[0].Content
	if !strings.Contains(got, "for **ContractAltFarmer**") {
		t.Errorf("expected notification to include account name 'for **ContractAltFarmer**', got: %s", got)
	}
}

func TestContractSiloWatchQuietWindowNotifiesOncePerOccurrence(t *testing.T) {
	setupContractSilosTestEnv(t)

	userID := "100000000000000205"
	u32 := func(v uint32) *uint32 { return &v }
	f64 := func(v float64) *float64 { return &v }
	sptr := func(v string) *string { return &v }

	// Construct a quiet window [now-2h, now+8h) in Egg Standard Time so we are currently inside it.
	loc := eggStandardLocation()
	nowEST := time.Now().In(loc)
	startHour := (nowEST.Hour() - 2 + 24) % 24
	endHour := (nowEST.Hour() + 8) % 24
	startTOD := int64(startHour * 3600)
	endTOD := int64(endHour * 3600)

	// Silos have 6h capacity; synced 0s ago -> expires in 6h, normalNotifyAt = now+5h30m (inside quiet window).
	offlineSec := 0.0
	now := time.Now()
	fetchContractCoopStatusUncached = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, time.Time, string, error) {
		return makeTestCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserName: sptr("QuietContractFarmer"),
				FarmInfo: &ei.PlayerFarmInfo{
					PermitLevel: u32(ei.StandardPermitLevel),
					SilosOwned:  u32(2),
					EpicResearch: []*ei.Backup_ResearchItem{
						{Id: sptr("silo_capacity"), Level: u32(20)}, // 6h total
					},
					Timestamp: f64(-offlineSec),
				},
			},
		}, 48*3600, false), now, "", nil
	}

	client := dctest.New()
	contractSiloMu.Lock()
	contractSiloClient = client
	contractSiloMu.Unlock()
	t.Cleanup(func() {
		contractSiloMu.Lock()
		contractSiloClient = nil
		contractSiloMu.Unlock()
	})

	rec := contractSiloWatch{
		UserID:        userID,
		NotifyUserID:  userID,
		ChannelID:     "chan-quiet-contract",
		ContractID:    "contract-quiet",
		CoopID:        "coop-quiet",
		EggIncName:    "QuietContractFarmer",
		OffsetSeconds: 1800,
		NextCheckAt:   now.Add(-time.Minute).Unix(),
		QuietHoursSet: true,
		QuietStartTOD: startTOD,
		QuietEndTOD:   endTOD,
	}
	upsertContractSiloWatch(rec)
	key := contractSiloKey(userID, rec.ContractID, rec.CoopID)

	// 1. First check during quiet window: sends 1 DM and schedules NextCheckAt at quiet window end.
	offlineSec = 3600 // synced 1h ago -> expires in 5h (normalNotifyAt = now+4h30m, inside quiet window)
	checkContractSiloWatch(key)
	if len(client.SentMessages) != 1 {
		t.Fatalf("expected 1 DM on first quiet-window trigger, got %d", len(client.SentMessages))
	}

	_, expectedQEnd, inQuiet := findContainingQuietWindow(now.Add(4*time.Hour+30*time.Minute), startTOD, endTOD)
	if !inQuiet {
		t.Fatalf("test setup error: expected normalNotifyAt inside quiet window")
	}

	contractSiloMu.Lock()
	saved := loadContractSiloWatchesLocked()
	contractSiloMu.Unlock()
	if len(saved) != 1 {
		t.Fatalf("expected 1 saved watch, got %d", len(saved))
	}
	if saved[0].NextCheckAt != expectedQEnd.Unix() {
		t.Errorf("NextCheckAt = %d (%v), want quiet end %d (%v)", saved[0].NextCheckAt, time.Unix(saved[0].NextCheckAt, 0), expectedQEnd.Unix(), expectedQEnd)
	}
	if saved[0].LastNotifiedNotifyAt == 0 {
		t.Errorf("expected LastNotifiedNotifyAt to be recorded")
	}

	// 2. Player keeps playing and syncs 30m later (still inside same quiet window): must NOT send another DM.
	offlineSec = 1800 // synced 30m ago -> expires in 5h30m (normalNotifyAt = now+5h, still inside same quiet window)
	checkContractSiloWatch(key)
	if len(client.SentMessages) != 1 {
		t.Fatalf("expected no additional DM when syncing within same quiet window, got %d", len(client.SentMessages))
	}

	// 3. Another sync 30m later (still inside same quiet window): still no extra DM.
	offlineSec = 0 // synced now -> expires in 6h (normalNotifyAt = now+5h30m, still inside same quiet window)
	checkContractSiloWatch(key)
	if len(client.SentMessages) != 1 {
		t.Fatalf("expected still 1 DM total for same quiet window, got %d", len(client.SentMessages))
	}
}

func TestContractSiloAlertFormatAndSyncButton(t *testing.T) {
	setupContractSilosTestEnv(t)

	userID := "100000000000000209"
	otherUserID := "100000000000000210"
	u32 := func(v uint32) *uint32 { return &v }
	f64 := func(v float64) *float64 { return &v }
	sptr := func(v string) *string { return &v }

	now := time.Now()
	offlineSec := float64(5*3600 + 50*60) // synced 5h50m ago -> expires in 10m
	fetchContractCoopStatusUncached = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, time.Time, string, error) {
		return makeTestCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserName: sptr("ContractSyncFarmer"),
				FarmInfo: &ei.PlayerFarmInfo{
					PermitLevel: u32(ei.StandardPermitLevel),
					SilosOwned:  u32(2),
					EpicResearch: []*ei.Backup_ResearchItem{
						{Id: sptr("silo_capacity"), Level: u32(20)}, // 6h total
					},
					Timestamp: f64(-offlineSec),
				},
			},
		}, 24*3600, false), now, "", nil
	}

	client := dctest.New()
	contractSiloMu.Lock()
	contractSiloClient = client
	contractSiloMu.Unlock()
	t.Cleanup(func() {
		contractSiloMu.Lock()
		contractSiloClient = nil
		contractSiloMu.Unlock()
	})

	rec := contractSiloWatch{
		UserID:        userID,
		NotifyUserID:  userID,
		ChannelID:     "chan-sync-contract",
		ContractID:    "contract-sync",
		CoopID:        "coop-sync",
		EggIncName:    "ContractSyncFarmer",
		OffsetSeconds: 1800,
		NextCheckAt:   now.Add(-time.Minute).Unix(),
	}
	upsertContractSiloWatch(rec)
	key := contractSiloKey(userID, rec.ContractID, rec.CoopID)

	checkContractSiloWatch(key)
	if len(client.SentMessages) != 1 {
		t.Fatalf("expected 1 DM sent, got %d", len(client.SentMessages))
	}
	msg := client.SentMessages[0]
	if strings.Contains(msg.Content, "will run out") {
		t.Errorf("expected neutral grammar without 'will run out', got: %s", msg.Content)
	}
	if !strings.Contains(msg.Content, "**Silos empty:** <t:") {
		t.Errorf("expected Silos empty timestamp, got: %s", msg.Content)
	}
	expectedLastSync := now.Add(-time.Duration(offlineSec) * time.Second).Unix()
	if !strings.Contains(msg.Content, fmt.Sprintf("**Last sync:** <t:%d:R> (<t:%d:t>)", expectedLastSync, expectedLastSync)) {
		t.Errorf("expected Last sync timestamp %d, got: %s", expectedLastSync, msg.Content)
	}

	row := msg.Components[0].(dc.ActionRow)
	if len(row.Components) != 2 {
		t.Fatalf("expected Sync and Dismiss buttons, got %d", len(row.Components))
	}
	syncBtn := row.Components[0].(dc.Button)
	wantSyncID := "watch-csilos-sync#" + userID + "#contract-sync#coop-sync"
	if syncBtn.Label != "Sync" || syncBtn.CustomID != wantSyncID {
		t.Errorf("unexpected sync button: %+v", syncBtn)
	}

	// Unauthorized user cannot sync another player's alert.
	otherEv := dctest.ComponentButtonEventWithUser(wantSyncID, otherUserID)
	HandleContractSilosSync(client, otherEv)
	if otherEv.LastResponse == nil || !otherEv.LastResponse.Ephemeral {
		t.Fatalf("expected ephemeral refusal for unauthorized user")
	}

	// Sync before player checks in shows no newer sync yet.
	staleEv := dctest.ComponentButtonEventWithUser(wantSyncID, userID)
	HandleContractSilosSync(client, staleEv)
	if staleEv.LastResponse == nil || !strings.Contains(staleEv.LastResponse.Content, "no newer farm sync yet") {
		t.Fatalf("expected stale sync feedback, got: %+v", staleEv.LastResponse)
	}

	// Player checks in; clicking Sync updates alert and extends NextCheckAt.
	offlineSec = 0
	freshEv := dctest.ComponentButtonEventWithUser(wantSyncID, userID)
	HandleContractSilosSync(client, freshEv)
	if freshEv.LastResponse == nil || !strings.Contains(freshEv.LastResponse.Content, "✅ Synced!") {
		t.Fatalf("expected synced confirmation, got: %+v", freshEv.LastResponse)
	}
	if !strings.Contains(freshEv.LastResponse.Content, fmt.Sprintf("**Last sync:** <t:%d:R> (<t:%d:t>)", now.Unix(), now.Unix())) {
		t.Errorf("expected updated Last sync timestamp %d, got: %s", now.Unix(), freshEv.LastResponse.Content)
	}
	saved := getContractSiloWatchesForUser(userID)
	wantNextCheck := now.Add(6*time.Hour - 30*time.Minute).Unix()
	if len(saved) != 1 || saved[0].NextCheckAt != wantNextCheck {
		t.Errorf("expected NextCheckAt=%d, got %+v", wantNextCheck, saved)
	}
}
