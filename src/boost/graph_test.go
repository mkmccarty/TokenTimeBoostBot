package boost

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	_ "modernc.org/sqlite"
)

func guildCommandEvent(guildID, name string, optName, optVal string) *dc.CommandEvent {
	valJSON, _ := json.Marshal(optVal)
	payload := fmt.Sprintf(`{
		"id": "1",
		"application_id": "2",
		"type": 2,
		"token": "test-token",
		"version": 1,
		"guild_id": %q,
		"channel": {"id": "3", "type": 0},
		"user": {"id": "4", "username": "tester", "discriminator": "0"},
		"data": {"id": "5", "name": %q, "type": 1, "options": [{"name": %q, "type": 3, "value": %s}]}
	}`, guildID, name, optName, string(valJSON))
	ev, err := dc.NewCommandEventFromPayload([]byte(payload))
	if err != nil {
		panic(err)
	}
	return ev
}

func guildAutocompleteEvent(guildID, cmdName, optName, optVal string) *dc.AutocompleteEvent {
	payload := fmt.Sprintf(`{
		"id": "1",
		"application_id": "2",
		"type": 4,
		"token": "test-token",
		"version": 1,
		"guild_id": %q,
		"channel": {"id": "3", "type": 0},
		"user": {"id": "4", "username": "tester", "discriminator": "0"},
		"data": {"id": "5", "name": %q, "type": 1, "options": [{"name": %q, "type": 3, "value": %q, "focused": true}]}
	}`, guildID, cmdName, optName, optVal)
	ev, err := dc.NewAutocompleteEventFromPayload([]byte(payload))
	if err != nil {
		panic(err)
	}
	return ev
}

func TestAggregateContractActivity_DurationAndFiltering(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("failed to load America/Los_Angeles: %v", err)
	}

	// Monday 2026-10-05 09:30 PDT
	monStart := time.Date(2026, 10, 5, 9, 30, 0, 0, loc)
	// Wednesday 2026-10-07 09:00 PDT, known 2h boost phase -> 09:00-11:00
	wedStart := time.Date(2026, 10, 7, 9, 0, 0, 0, loc)
	wedEnd := wedStart.Add(2 * time.Hour)
	// Friday 2026-10-09 09:15 PDT, Contract.EndTime zero, all boosters boosted by 09:45 (30m)
	friStart := time.Date(2026, 10, 9, 9, 15, 0, 0, loc)
	friBoosterEnd := friStart.Add(30 * time.Minute)
	// Sunday 2026-10-11 23:30 PDT, unknown end -> assumes 1h -> 0.5h Sun 23 + 0.5h Mon 00
	sunStart := time.Date(2026, 10, 11, 23, 30, 0, 0, loc)

	records := []contractRunRecord{
		// 1. Chill run with unknown EndTime -> assumes 1 hour (09:30 to 10:30 Mon)
		{
			ContractHash: "c1-coop1",
			ContractID:   "c1",
			CoopID:       "coop1",
			State:        ContractStateArchive,
			PlayStyle:    ContractPlaystyleChill,
			StartTime:    monStart,
			Boosters: map[string]contractBoosterSummary{
				"userA": {BoostState: BoostStateTokenTime, StartTime: monStart},
			},
		},
		// 2. ACO run with known Contract.EndTime (2h: Wed 09:00 to 11:00)
		{
			ContractHash: "c2-coop2",
			ContractID:   "c2",
			CoopID:       "coop2",
			State:        ContractStateCompleted,
			PlayStyle:    ContractPlaystyleACOCooperative,
			StartTime:    wedStart,
			EndTime:      wedEnd,
		},
		// 3. Fastrun where Contract.EndTime is zero, but all boosters in Order completed boosting (30m)
		{
			ContractHash: "c3-coop3",
			ContractID:   "c3",
			CoopID:       "coop3",
			State:        ContractStateArchive,
			PlayStyle:    ContractPlaystyleFastrun,
			StartTime:    friStart,
			Order:        []string{"userA", "userB"},
			Boosters: map[string]contractBoosterSummary{
				"userA": {BoostState: BoostStateBoosted, StartTime: friStart, EndTime: friStart.Add(15 * time.Minute)},
				"userB": {BoostState: BoostStateBoosted, StartTime: friStart.Add(15 * time.Minute), EndTime: friBoosterEnd},
			},
		},
		// 4. Leaderboard overnight run (Sun 23:30 -> Mon 00:30 assumed 1h)
		{
			ContractHash: "c4-coop4",
			ContractID:   "c4",
			CoopID:       "coop4",
			State:        ContractStateFastrun,
			PlayStyle:    ContractPlaystyleLeaderboard,
			StartTime:    sunStart,
		},
		// 5. Unstarted signup -> should be ignored
		{
			ContractHash: "c5-signup",
			ContractID:   "c5",
			CoopID:       "coop5",
			State:        ContractStateSignup,
			PlayStyle:    ContractPlaystyleChill,
			StartTime:    monStart,
		},
		// 6. Recycled signup in Archive with zero started boosters -> should be ignored
		{
			ContractHash: "c6-recycled",
			ContractID:   "c6",
			CoopID:       "coop6",
			State:        ContractStateArchive,
			PlayStyle:    ContractPlaystyleChill,
			StartTime:    monStart,
			Boosters: map[string]contractBoosterSummary{
				"userA": {BoostState: BoostStateUnboosted},
			},
		},
		// 7. TBD coop -> should be ignored
		{
			ContractHash:  "c7-tbd",
			ContractID:    "c7",
			CoopID:        "tbd",
			State:         ContractStateArchive,
			PlayStyle:     ContractPlaystyleLeaderboard,
			StartTime:     monStart,
			OriginalOrder: []string{"userA"},
		},
	}

	ds := AggregateContractActivity(records, loc)

	if ds.Combined.TotalRuns != 4 {
		t.Fatalf("Combined.TotalRuns = %d, want 4", ds.Combined.TotalRuns)
	}
	if ds.Combined.KnownEndRuns != 2 {
		t.Errorf("Combined.KnownEndRuns = %d, want 2", ds.Combined.KnownEndRuns)
	}
	if math.Abs(ds.Combined.TotalActiveHours-4.5) > 1e-6 {
		t.Errorf("Combined.TotalActiveHours = %v, want 4.5", ds.Combined.TotalActiveHours)
	}

	chill := ds.StatsForPlaystyle(ContractPlaystyleChill)
	if chill.TotalRuns != 1 {
		t.Errorf("Chill.TotalRuns = %d, want 1", chill.TotalRuns)
	}
	if math.Abs(chill.ActiveHours[0][9]-0.5) > 1e-6 || math.Abs(chill.ActiveHours[0][10]-0.5) > 1e-6 {
		t.Errorf("Chill Mon 09/10 = (%v, %v), want (0.5, 0.5)", chill.ActiveHours[0][9], chill.ActiveHours[0][10])
	}

	aco := ds.StatsForPlaystyle(ContractPlaystyleACOCooperative)
	if math.Abs(aco.ActiveHours[2][9]-1.0) > 1e-6 || math.Abs(aco.ActiveHours[2][10]-1.0) > 1e-6 {
		t.Errorf("ACO Wed 09/10 = (%v, %v), want (1.0, 1.0)", aco.ActiveHours[2][9], aco.ActiveHours[2][10])
	}

	fr := ds.StatsForPlaystyle(ContractPlaystyleFastrun)
	if math.Abs(fr.ActiveHours[4][9]-0.5) > 1e-6 {
		t.Errorf("Fastrun Fri 09 = %v, want 0.5", fr.ActiveHours[4][9])
	}

	lb := ds.StatsForPlaystyle(ContractPlaystyleLeaderboard)
	if math.Abs(lb.ActiveHours[6][23]-0.5) > 1e-6 || math.Abs(lb.ActiveHours[0][0]-0.5) > 1e-6 {
		t.Errorf("LB Sun 23 / Mon 00 = (%v, %v), want (0.5, 0.5)", lb.ActiveHours[6][23], lb.ActiveHours[0][0])
	}
}

func TestAggregateContractActivity_DSTFallBackSafety(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("failed to load America/Los_Angeles: %v", err)
	}

	dstStart := time.Date(2026, 11, 1, 8, 30, 0, 0, time.UTC).In(loc)
	dstEnd := dstStart.Add(2 * time.Hour)

	ds := AggregateContractActivity([]contractRunRecord{
		{
			ContractHash: "dst-coop",
			ContractID:   "dst",
			CoopID:       "coop",
			State:        ContractStateCompleted,
			PlayStyle:    ContractPlaystyleChill,
			StartTime:    dstStart,
			EndTime:      dstEnd,
		},
	}, loc)

	if math.Abs(ds.Combined.TotalActiveHours-2.0) > 1e-6 {
		t.Fatalf("DST run TotalActiveHours = %v, want 2.0", ds.Combined.TotalActiveHours)
	}
}

func TestLoadContractRunRecordsFromSQLite(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("exec ddl: %v", err)
	}

	sample := Contract{
		ContractHash:  "test-contract-coopA",
		ContractID:    "test-contract",
		CoopID:        "coopA",
		Location:      []*LocationData{{GuildID: "guild-test-1", GuildName: "Test Guild One", ChannelID: "chan-1"}},
		State:         ContractStateArchive,
		PlayStyle:     ContractPlaystyleFastrun,
		StartTime:     time.Date(2026, 9, 14, 16, 0, 0, 0, time.UTC),
		EndTime:       time.Date(2026, 9, 14, 16, 42, 0, 0, time.UTC),
		OriginalOrder: []string{"userA"},
	}
	raw, err := json.Marshal(&sample)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if _, err := db.Exec("INSERT INTO contract_data (channelID, contractID, coopID, value) VALUES (?, ?, ?, ?)",
		"chan-1", sample.ContractID, sample.CoopID, string(raw)); err != nil {
		t.Fatalf("insert: %v", err)
	}

	records, err := loadContractRunRecordsFromSQLite(db)
	if err != nil {
		t.Fatalf("loadContractRunRecordsFromSQLite: %v", err)
	}
	if len(records) != 1 {
		t.Fatalf("len(records) = %d, want 1", len(records))
	}
	if records[0].PlayStyle != ContractPlaystyleFastrun {
		t.Errorf("PlayStyle = %d, want %d", records[0].PlayStyle, ContractPlaystyleFastrun)
	}
	if len(records[0].Location) != 1 || records[0].Location[0].GuildID != "guild-test-1" {
		t.Errorf("Location = %+v, want guild-test-1", records[0].Location)
	}
}

func TestGraphAutocompleteCommandServerIsolationAndComponents(t *testing.T) {
	loc := KevinLoc
	baseMon := time.Date(2026, 10, 5, 9, 0, 0, 0, loc)

	origLoader := graphContractRecordsLoader
	t.Cleanup(func() {
		graphContractRecordsLoader = origLoader
	})

	const (
		testGuildAlpha = "1001"
		testGuildBeta  = "1002"
	)

	fakeClient := dctest.New().
		WithGuild(testGuildAlpha, "🥚 Alpha Egg Co-op 🚀").
		WithGuild(testGuildBeta, "Beta Farmers")

	var mockRecords []contractRunRecord
	specs := []struct {
		guildID   string
		guildName string
		ps        int
		dayShift  int
		hr        int
		durMin    int
		count     int
	}{
		{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleChill, 0, 9, 0, 14},
		{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleChill, 2, 9, 75, 8},
		{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleACOCooperative, 0, 9, 55, 9},
		{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleFastrun, 4, 9, 28, 10},
		{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleLeaderboard, 0, 9, 22, 6},

		{testGuildBeta, "Beta Farmers", ContractPlaystyleChill, 4, 9, 90, 12},
		{testGuildBeta, "Beta Farmers", ContractPlaystyleACOCooperative, 1, 18, 50, 5},
		{testGuildBeta, "Beta Farmers", ContractPlaystyleFastrun, 2, 17, 35, 7},
		{testGuildBeta, "Beta Farmers", ContractPlaystyleLeaderboard, 3, 19, 26, 4},
	}

	alphaExpected := 0
	betaExpected := 0
	seq := 0
	for _, sp := range specs {
		if sp.guildID == testGuildAlpha {
			alphaExpected += sp.count
		} else {
			betaExpected += sp.count
		}
		for i := range sp.count {
			seq++
			st := baseMon.AddDate(0, 0, sp.dayShift).Add(time.Duration(sp.hr-9)*time.Hour + time.Duration((i*7)%45)*time.Minute)
			var et time.Time
			if sp.durMin > 0 {
				et = st.Add(time.Duration(sp.durMin) * time.Minute)
			}
			mockRecords = append(mockRecords, contractRunRecord{
				ContractHash:  fmt.Sprintf("mock-%d", seq),
				ContractID:    "test-c",
				CoopID:        "coop",
				Location:      []contractLocationSummary{{GuildID: sp.guildID, GuildName: sp.guildName}},
				State:         ContractStateCompleted,
				PlayStyle:     sp.ps,
				StartTime:     st,
				EndTime:       et,
				OriginalOrder: []string{"userA"},
			})
		}
	}

	graphContractRecordsLoader = func() ([]contractRunRecord, error) {
		return mockRecords, nil
	}

	// 1. Verify server filtering isolates guild-alpha vs guild-beta vs global
	dsGlobal, err := loadAndAggregateActivity("", "")
	if err != nil {
		t.Fatalf("loadAndAggregateActivity global: %v", err)
	}
	if dsGlobal.Combined.TotalRuns != alphaExpected+betaExpected {
		t.Fatalf("global TotalRuns = %d, want %d", dsGlobal.Combined.TotalRuns, alphaExpected+betaExpected)
	}

	dsAlpha, err := loadAndAggregateActivity(testGuildAlpha, "🥚 Alpha Egg Co-op 🚀")
	if err != nil {
		t.Fatalf("loadAndAggregateActivity alpha: %v", err)
	}
	if !dsAlpha.ServerScoped || dsAlpha.Combined.TotalRuns != alphaExpected {
		t.Fatalf("alpha ServerScoped=%v TotalRuns=%d, want true/%d", dsAlpha.ServerScoped, dsAlpha.Combined.TotalRuns, alphaExpected)
	}
	if clean := sanitizeGoFontLabel(dsAlpha.ScopeLabel, "This Server", 28); clean != "Alpha Egg Co-op" {
		t.Errorf("sanitizeGoFontLabel(%q) = %q, want %q", dsAlpha.ScopeLabel, clean, "Alpha Egg Co-op")
	}

	dsBeta, err := loadAndAggregateActivity(testGuildBeta, "")
	if err != nil {
		t.Fatalf("loadAndAggregateActivity beta: %v", err)
	}
	if dsBeta.Combined.TotalRuns != betaExpected || dsBeta.ScopeLabel != "Beta Farmers" {
		t.Fatalf("beta TotalRuns=%d ScopeLabel=%q, want %d/%q", dsBeta.Combined.TotalRuns, dsBeta.ScopeLabel, betaExpected, "Beta Farmers")
	}

	// 2. Autocomplete in Guild returns all 12 views; in DM returns only the 6 global views
	acGuild := guildAutocompleteEvent(testGuildAlpha, "graph", "name", "")
	HandleGraphAutoComplete(acGuild)
	if len(acGuild.LastChoices) != 12 {
		t.Fatalf("guild autocomplete returned %d choices, want 12", len(acGuild.LastChoices))
	}

	acGuildServerFilter := guildAutocompleteEvent(testGuildAlpha, "graph", "name", "this server")
	HandleGraphAutoComplete(acGuildServerFilter)
	if len(acGuildServerFilter.LastChoices) != 6 {
		t.Fatalf("'this server' autocomplete returned %d choices, want 6", len(acGuildServerFilter.LastChoices))
	}

	acDM := dctest.AutocompleteEvent("graph", "name", "")
	HandleGraphAutoComplete(acDM)
	if len(acDM.LastChoices) != 6 {
		t.Fatalf("DM autocomplete returned %d choices, want 6", len(acDM.LastChoices))
	}

	// 3. Server-only graph in DM is rejected ephemerally
	dmServerCmd := dctest.CommandEvent("graph", dctest.StringOption{Name: "name", Value: graphIDServerActivityAll})
	HandleGraphCommand(fakeClient, dmServerCmd)
	if dmServerCmd.LastResponse == nil || !dmServerCmd.LastResponse.Ephemeral {
		t.Fatalf("expected ephemeral error when running server graph in DM, got %+v", dmServerCmd.LastResponse)
	}

	// 4. Render and decode all 12 graph specs (and optionally write preview PNGs)
	previewDir := os.Getenv("GRAPH_PREVIEW_DIR")
	for _, spec := range getGraphRegistry() {
		gID := ""
		gName := ""
		if spec.ServerOnly {
			gID = testGuildAlpha
			gName = "🥚 Alpha Egg Co-op 🚀"
		}
		components, files, err := buildGraphMessagePayload(spec, gID, gName)
		if err != nil {
			t.Fatalf("buildGraphMessagePayload(%s): %v", spec.ID, err)
		}
		if len(components) != 3 {
			t.Errorf("spec %s: len(components) = %d, want 3", spec.ID, len(components))
		}
		if len(files) != 1 {
			t.Fatalf("spec %s: len(files) = %d, want 1", spec.ID, len(files))
		}
		buf := new(bytes.Buffer)
		if _, err := buf.ReadFrom(files[0].Reader); err != nil {
			t.Fatalf("spec %s: reading file bytes: %v", spec.ID, err)
		}
		decoded, err := png.Decode(bytes.NewReader(buf.Bytes()))
		if err != nil {
			t.Fatalf("spec %s: invalid PNG: %v", spec.ID, err)
		}
		if decoded.Bounds().Dx() < 800 || decoded.Bounds().Dy() < 500 {
			t.Errorf("spec %s: unexpected PNG dimensions %v", spec.ID, decoded.Bounds())
		}
		if previewDir != "" {
			if err := os.MkdirAll(previewDir, 0755); err != nil {
				t.Fatalf("mkdir previewDir: %v", err)
			}
			outFile := filepath.Join(previewDir, files[0].Name)
			if err := os.WriteFile(outFile, buf.Bytes(), 0644); err != nil {
				t.Fatalf("write preview %s: %v", outFile, err)
			}
		}
	}

	// 5. Guild command + Scope toggle button flips All Servers <-> This Server
	guildCmd := guildCommandEvent(testGuildAlpha, "graph", "name", graphIDServerActivityChill)
	HandleGraphCommand(fakeClient, guildCmd)
	if guildCmd.LastFollowup == nil || len(guildCmd.LastFollowup.Files) != 1 || guildCmd.LastFollowup.Files[0].Name != "graph_server-activity-chill.png" {
		t.Fatalf("expected server chill followup, got %+v", guildCmd.LastFollowup)
	}

	scopeBtn := dctest.ComponentButtonEventFull(testGuildAlpha, "3", "700", "4", "graph_view#scope#"+graphIDServerActivityACO)
	HandleGraphComponent(fakeClient, scopeBtn)
	if scopeBtn.LastResponse == nil || len(scopeBtn.LastResponse.Files) != 1 || scopeBtn.LastResponse.Files[0].Name != "graph_server-activity-aco.png" {
		t.Fatalf("expected scope toggle to server-activity-aco, got %+v", scopeBtn.LastResponse)
	}

	// Verify summary line carries resolved server name, never raw guild ID
	_, summaryLine, err := getGraphRegistry()[6].Render(testGuildAlpha, "Alpha Egg Co-op")
	if err != nil {
		t.Fatalf("server render error: %v", err)
	}
	if !strings.Contains(summaryLine, "Alpha Egg Co-op") || strings.Contains(summaryLine, testGuildAlpha) {
		t.Errorf("unexpected summaryLine: %q", summaryLine)
	}
}
