package boost

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

func TestParseCsEstimateParams_StickySrMode(t *testing.T) {
	testUserID := "999000111222333444"

	makePayload := func(optionsJSON string) string {
		return fmt.Sprintf(`{
			"id": "123456789012345678",
			"application_id": "123456789012345678",
			"type": 2,
			"token": "test-token",
			"version": 1,
			"channel": {"id": "123456789012345678", "type": 0},
			"guild_id": "123456789012345678",
			"member": {
				"user": {"id": "%s", "username": "testuser", "discriminator": "0"},
				"roles": [],
				"joined_at": "2026-01-01T00:00:00Z"
			},
			"data": {
				"id": "1",
				"name": "cs-estimate",
				"type": 1,
				"options": %s
			}
		}`, testUserID, optionsJSON)
	}

	// 1. Initial state: neither flag set in farmerstate, neither passed in options
	defaultEvent, err := dc.NewCommandEventFromPayload([]byte(makePayload(`[]`)))
	if err != nil {
		t.Fatalf("failed to create default event: %v", err)
	}
	p := parseCsEstimateParams(defaultEvent)
	if p.srMode {
		t.Errorf("expected srMode default to be false, got true")
	}

	// 2. Pass sr-mode = true
	setTrueEvent, err := dc.NewCommandEventFromPayload([]byte(makePayload(`[{"name":"sr-mode","type":5,"value":true}]`)))
	if err != nil {
		t.Fatalf("failed to create setTrue event: %v", err)
	}
	p = parseCsEstimateParams(setTrueEvent)
	if !p.srMode {
		t.Errorf("expected srMode to be true after setting it true")
	}
	if !farmerstate.GetMiscSettingFlag(testUserID, "sr-mode") {
		t.Errorf("expected farmerstate sr-mode flag to be true")
	}

	// 3. Omit sr-mode option; should remain sticky true
	omitEvent, err := dc.NewCommandEventFromPayload([]byte(makePayload(`[]`)))
	if err != nil {
		t.Fatalf("failed to create omit event: %v", err)
	}
	p = parseCsEstimateParams(omitEvent)
	if !p.srMode {
		t.Errorf("expected srMode to be sticky true when omitted")
	}

	// 4. Pass sr-mode = false
	setFalseEvent, err := dc.NewCommandEventFromPayload([]byte(makePayload(`[{"name":"sr-mode","type":5,"value":false}]`)))
	if err != nil {
		t.Fatalf("failed to create setFalse event: %v", err)
	}
	p = parseCsEstimateParams(setFalseEvent)
	if p.srMode {
		t.Errorf("expected srMode to be false after setting it false")
	}
	if farmerstate.GetMiscSettingFlag(testUserID, "sr-mode") {
		t.Errorf("expected farmerstate sr-mode flag to be false")
	}

	// 5. Omit sr-mode option again; should remain sticky false
	omitEvent2, err := dc.NewCommandEventFromPayload([]byte(makePayload(`[]`)))
	if err != nil {
		t.Fatalf("failed to create omit event 2: %v", err)
	}
	p = parseCsEstimateParams(omitEvent2)
	if p.srMode {
		t.Errorf("expected srMode to be sticky false when omitted")
	}
}

func TestGetCompletionPingMessage(t *testing.T) {
	c := &Contract{
		ContractHash: "test-cs-estimate-hash",
		Name:         "Costume Party",
		CoopID:       "party-coop",
		Location: []*LocationData{
			{
				ChannelID:   "chan-1",
				GuildID:     "guild-1",
				RoleMention: "@PartyRole",
			},
		},
		Boosters: map[string]*Booster{
			"userA": {
				UserID:  "userA",
				Nick:    "PartyLeader",
				Mention: "<@userA>",
			},
		},
	}

	// 1. Future estimated completion
	c.EstimatedEndTime = time.Now().Add(3 * time.Hour)
	futureMsg := getCompletionPingMessage(c, "userA")

	if !strings.HasPrefix(futureMsg, "The contract **Costume Party** `party-coop` will complete on") {
		t.Errorf("expected future message to start with contract completion text, got: %s", futureMsg)
	}
	expectedFooter := "-# @PartyRole Ping requested by <@userA>"
	if !strings.HasSuffix(futureMsg, expectedFooter) {
		t.Errorf("expected message to end with %q, got: %s", expectedFooter, futureMsg)
	}
	if strings.HasPrefix(futureMsg, "@PartyRole") {
		t.Errorf("expected message NOT to start with role mention, got: %s", futureMsg)
	}

	// 2. Already ended contract
	c.EstimatedEndTime = time.Now().Add(-1 * time.Hour)
	endedMsg := getCompletionPingMessage(c, "userA")

	if !strings.HasPrefix(endedMsg, "The contract **Costume Party** `party-coop` has ended! Please check-in to finalize scores.") {
		t.Errorf("expected ended message to start with contract ended text, got: %s", endedMsg)
	}
	if !strings.HasSuffix(endedMsg, expectedFooter) {
		t.Errorf("expected ended message to end with %q, got: %s", expectedFooter, endedMsg)
	}
	if strings.HasPrefix(endedMsg, "@PartyRole") {
		t.Errorf("expected ended message NOT to start with role mention, got: %s", endedMsg)
	}
}

func TestShouldShowContractSiloWatch(t *testing.T) {
	origResearches := ei.EggIncResearchesMap
	ei.EggIncResearchesMap = map[string]ei.EggResearches{
		"silo_capacity": {
			ID:             "silo_capacity",
			EffectType:     "additive",
			LevelsCompound: "additive",
			PerLevel:       6,
		},
	}
	defer func() { ei.EggIncResearchesMap = origResearches }()

	u32 := func(v uint32) *uint32 { return &v }
	f64 := func(v float64) *float64 { return &v }
	bptr := func(v bool) *bool { return &v }
	sptr := func(v string) *string { return &v }

	maxSiloCap := []*ei.Backup_ResearchItem{{Id: sptr("silo_capacity"), Level: u32(20)}}

	makeStatus := func(contributors []*ei.ContractCoopStatusResponse_ContributionInfo, secRem float64, allGoals bool) *ei.ContractCoopStatusResponse {
		return &ei.ContractCoopStatusResponse{
			Contributors:     contributors,
			SecondsRemaining: f64(secRem),
			AllGoalsAchieved: bptr(allGoals),
		}
	}

	pro10 := &ei.ContractCoopStatusResponse_ContributionInfo{
		UserName: sptr("ProFarmer"),
		FarmInfo: &ei.PlayerFarmInfo{
			PermitLevel:  u32(ei.ProPermitLevel),
			SilosOwned:   u32(10),
			EpicResearch: maxSiloCap, // 30h
		},
	}
	std2 := &ei.ContractCoopStatusResponse_ContributionInfo{
		UserName: sptr("StdFarmer"),
		FarmInfo: &ei.PlayerFarmInfo{
			PermitLevel:  u32(ei.StandardPermitLevel),
			SilosOwned:   u32(2),
			EpicResearch: maxSiloCap, // 6h
		},
	}
	pro2 := &ei.ContractCoopStatusResponse_ContributionInfo{
		UserName: sptr("ProLowSilos"),
		FarmInfo: &ei.PlayerFarmInfo{
			PermitLevel:  u32(ei.ProPermitLevel),
			SilosOwned:   u32(2),
			EpicResearch: maxSiloCap, // 6h
		},
	}

	// 1. Standard permit farmer in short contract -> true
	if !shouldShowContractSiloWatch(makeStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{pro10, std2}, 3600, false), 4*3600, 86400) {
		t.Errorf("expected true when a Standard Permit farmer is in the contract")
	}

	// 2. All Pro permit with 30h silos in 12h contract -> false
	if shouldShowContractSiloWatch(makeStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{pro10}, 3600, false), 12*3600, 86400) {
		t.Errorf("expected false when all Pro permit silos exceed contract duration")
	}

	// 3. All Pro permit, but contract duration (36h) exceeds 30h silos -> true
	if !shouldShowContractSiloWatch(makeStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{pro10}, 3600, false), 36*3600, 86400) {
		t.Errorf("expected true when contract duration exceeds player silo away time")
	}

	// 4. Pro permit player who only purchased 2 silos (6h) in 12h contract -> true
	if !shouldShowContractSiloWatch(makeStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{pro10, pro2}, 3600, false), 12*3600, 86400) {
		t.Errorf("expected true when contract duration exceeds a pro player's purchased silo time")
	}

	// 5. Completed contract -> false even with Standard Permit farmer
	if shouldShowContractSiloWatch(makeStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{std2}, 3600, true), 12*3600, 86400) {
		t.Errorf("expected false for completed contract")
	}
}

func TestBuildCsEstimateActionRow(t *testing.T) {
	row, ok := buildCsEstimateActionRow("hash1", "c-id", "coop1", true, true)
	if !ok {
		t.Fatalf("expected action row")
	}
	ar := row.(dc.ActionRow)
	if len(ar.Components) != 4 {
		t.Fatalf("expected 4 buttons, got %d", len(ar.Components))
	}
	siloBtn := ar.Components[1].(dc.Button)
	if siloBtn.Label != "Silo Watch" || siloBtn.CustomID != "watch-csilos-toggle#c-id#coop1" {
		t.Errorf("unexpected silo watch button: %+v", siloBtn)
	}
	compBtn := ar.Components[2].(dc.Button)
	if compBtn.Label != "Completion Watch" || compBtn.CustomID != "watch-ccomp-toggle#c-id#coop1" {
		t.Errorf("unexpected completion watch button: %+v", compBtn)
	}

	rowNoHash, ok := buildCsEstimateActionRow("", "c-id", "coop1", true, true)
	if !ok {
		t.Fatalf("expected action row with Silo Watch and Completion Watch even without contract hash")
	}
	if len(rowNoHash.(dc.ActionRow).Components) != 2 {
		t.Fatalf("expected 2 buttons without hash, got %d", len(rowNoHash.(dc.ActionRow).Components))
	}

	if _, ok := buildCsEstimateActionRow("", "c-id", "coop1", false, false); ok {
		t.Errorf("expected no action row when no hash and both watches are false")
	}
}

func TestApplyEstimatedContractDuration(t *testing.T) {
	start := time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)

	t.Run("mid-contract uses total elapsed plus remaining duration", func(t *testing.T) {
		now := start.Add(24*time.Hour + 38*time.Minute)
		remSec := (24*time.Hour + 8*time.Minute).Seconds()
		end := now.Add(time.Duration(remSec) * time.Second)
		expectedDur := 48 * time.Hour

		c := &Contract{}
		applyEstimatedContractDuration(c, start, now, end, remSec, 1e12, expectedDur)

		if !c.EstimatedDurationValid {
			t.Fatalf("expected EstimatedDurationValid=true")
		}
		if !c.EstimatedEndTime.Equal(end) {
			t.Errorf("EstimatedEndTime = %v, want %v", c.EstimatedEndTime, end)
		}
		if wantDur := end.Sub(start); c.EstimatedDuration != wantDur {
			t.Errorf("EstimatedDuration = %v, want %v", c.EstimatedDuration, wantDur)
		}
	})

	t.Run("early contract before boost falls back to expectedDuration when still in future", func(t *testing.T) {
		now := start.Add(30 * time.Minute)
		remSec := (500 * time.Hour).Seconds()
		end := now.Add(time.Duration(remSec) * time.Second)
		expectedDur := 24 * time.Hour

		c := &Contract{}
		applyEstimatedContractDuration(c, start, now, end, remSec, 1e9, expectedDur)

		if c.EstimatedDuration != expectedDur {
			t.Errorf("EstimatedDuration = %v, want %v", c.EstimatedDuration, expectedDur)
		}
		if wantEnd := start.Add(expectedDur); !c.EstimatedEndTime.Equal(wantEnd) {
			t.Errorf("EstimatedEndTime = %v, want %v", c.EstimatedEndTime, wantEnd)
		}
	})

	t.Run("slow contract past expectedDuration does not clamp EstimatedEndTime into the past", func(t *testing.T) {
		now := start.Add(30 * time.Hour)
		remSec := (20 * time.Hour).Seconds()
		end := now.Add(time.Duration(remSec) * time.Second)
		expectedDur := 24 * time.Hour

		c := &Contract{}
		applyEstimatedContractDuration(c, start, now, end, remSec, 1e12, expectedDur)

		if !c.EstimatedEndTime.Equal(end) {
			t.Errorf("EstimatedEndTime = %v, want %v (must not clamp into past)", c.EstimatedEndTime, end)
		}
		if wantDur := 50 * time.Hour; c.EstimatedDuration != wantDur {
			t.Errorf("EstimatedDuration = %v, want %v", c.EstimatedDuration, wantDur)
		}
	})
}

func TestFormatEstimatedCompletionTime(t *testing.T) {
	ptLoc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("failed to load America/Los_Angeles: %v", err)
	}

	t.Run("same day offset formats as T+H:MM:SS", func(t *testing.T) {
		end := time.Date(2026, 11, 2, 15, 30, 45, 0, ptLoc)
		got := formatEstimatedCompletionTime(end)
		if got != "T+6:30:45" {
			t.Errorf("got %q, want %q", got, "T+6:30:45")
		}
	})

	t.Run("before 9am PT wraps under 24 hours", func(t *testing.T) {
		end := time.Date(2026, 11, 3, 8, 30, 15, 0, ptLoc)
		got := formatEstimatedCompletionTime(end)
		if got != "T+23:30:15" {
			t.Errorf("got %q, want %q", got, "T+23:30:15")
		}
	})

	t.Run("multi-day contract wraps hours under 24", func(t *testing.T) {
		drop := time.Date(2026, 11, 2, 9, 0, 0, 0, ptLoc)
		end := drop.Add(30*time.Hour + 4*time.Minute + 5*time.Second)
		got := formatEstimatedCompletionTime(end)
		if got != "T+6:04:05" {
			t.Errorf("got %q, want %q", got, "T+6:04:05")
		}
	})

	t.Run("fall back DST transition keeps 9am PT at T+0:00:00", func(t *testing.T) {
		end := time.Date(2026, 11, 1, 9, 0, 0, 0, ptLoc)
		got := formatEstimatedCompletionTime(end)
		if got != "T+0:00:00" {
			t.Errorf("got %q, want %q", got, "T+0:00:00")
		}
	})

	t.Run("spring forward DST transition keeps 9am PT at T+0:00:00", func(t *testing.T) {
		end := time.Date(2026, 3, 8, 9, 0, 0, 0, ptLoc)
		got := formatEstimatedCompletionTime(end)
		if got != "T+0:00:00" {
			t.Errorf("got %q, want %q", got, "T+0:00:00")
		}
	})

	t.Run("fall back DST morning before 9am stays under 24 hours", func(t *testing.T) {
		end := time.Date(2026, 11, 1, 8, 30, 0, 0, ptLoc)
		got := formatEstimatedCompletionTime(end)
		if got != "T+23:30:00" {
			t.Errorf("got %q, want %q", got, "T+23:30:00")
		}
	})
}

func TestGenerateThreadName_EstimatedCompletionReplacesStartOffset(t *testing.T) {
	nyTime, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("failed to load America/New_York: %v", err)
	}
	ptLoc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("failed to load America/Los_Angeles: %v", err)
	}
	validFrom := time.Date(2026, 11, 1, 9, 0, 0, 0, ptLoc)
	plannedStart := time.Date(2026, 11, 1, 9, 0, 0, 0, nyTime)
	estEnd := validFrom.Add(30*time.Hour + 5*time.Minute + 12*time.Second)

	c := &Contract{
		ContractID:             "test-contract",
		CoopID:                 "test-coop",
		CoopSize:               2,
		State:                  ContractStateSignup,
		ValidFrom:              validFrom,
		PlannedStartTime:       plannedStart,
		EstimatedDurationValid: true,
		EstimatedEndTime:       estEnd,
		Location:               []*LocationData{{GuildID: "guild1", ChannelID: "thread1"}},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1"},
			"u2": {UserID: "u2"},
		},
	}

	got := generateThreadName(c)
	want := "test-coop T+6:05:12"
	if got != want {
		t.Errorf("generateThreadName() = %q, want %q", got, want)
	}
	if strings.Contains(got, "(FULL)") {
		t.Errorf("expected (FULL) to be dropped when estimate is present, got %q", got)
	}
	if strings.Contains(got, plannedStart.In(nyTime).Format("3:04pm MST")) {
		t.Errorf("expected planned start time to be replaced, got %q", got)
	}
}

func TestGenerateThreadName_EstimatedCompletionWhenStarted(t *testing.T) {
	ptLoc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("failed to load America/Los_Angeles: %v", err)
	}
	validFrom := time.Date(2026, 11, 2, 9, 0, 0, 0, ptLoc)
	estEnd := validFrom.Add(4*time.Hour + 15*time.Minute + 30*time.Second)

	c := &Contract{
		ContractID:             "test-contract",
		CoopID:                 "test-coop",
		CoopSize:               2,
		State:                  ContractStateFastrun,
		ValidFrom:              validFrom,
		EstimatedDurationValid: true,
		EstimatedEndTime:       estEnd,
		Location:               []*LocationData{{GuildID: "guild1", ChannelID: "thread1"}},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1"},
			"u2": {UserID: "u2"},
		},
	}

	got := generateThreadName(c)
	want := "test-coop T+4:15:30"
	if got != want {
		t.Errorf("generateThreadName() = %q, want %q", got, want)
	}
	if strings.Contains(got, "(FULL)") {
		t.Errorf("expected (FULL) to be dropped when estimate is present, got %q", got)
	}
}

func TestGenerateThreadName_ContractReportCompleted(t *testing.T) {
	c := &Contract{
		ContractID:              "test-contract",
		CoopID:                  "test-coop",
		CoopSize:                2,
		State:                   ContractStateCompleted,
		ContractReportCompleted: true,
		EstimatedDurationValid:  false,
		EstimatedEndTime:        time.Time{},
		Location:                []*LocationData{{GuildID: "guild1", ChannelID: "thread1"}},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1"},
			"u2": {UserID: "u2"},
		},
	}

	got := generateThreadName(c)
	want := "test-coop 🏁"
	if got != want {
		t.Errorf("generateThreadName() = %q, want %q", got, want)
	}
}
