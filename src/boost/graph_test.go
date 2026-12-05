package boost

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	_ "modernc.org/sqlite"
)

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
	// Total active hours: 1.0 (Chill) + 2.0 (ACO) + 0.5 (Fastrun) + 1.0 (LB) = 4.5
	if math.Abs(ds.Combined.TotalActiveHours-4.5) > 1e-6 {
		t.Errorf("Combined.TotalActiveHours = %v, want 4.5", ds.Combined.TotalActiveHours)
	}

	// Check Chill Monday 09 and 10
	chill := ds.StatsForPlaystyle(ContractPlaystyleChill)
	if chill.TotalRuns != 1 {
		t.Errorf("Chill.TotalRuns = %d, want 1", chill.TotalRuns)
	}
	if math.Abs(chill.ActiveHours[0][9]-0.5) > 1e-6 || math.Abs(chill.ActiveHours[0][10]-0.5) > 1e-6 {
		t.Errorf("Chill Mon 09/10 = (%v, %v), want (0.5, 0.5)", chill.ActiveHours[0][9], chill.ActiveHours[0][10])
	}

	// Check ACO Wednesday (dayIdx=2) 09 and 10
	aco := ds.StatsForPlaystyle(ContractPlaystyleACOCooperative)
	if math.Abs(aco.ActiveHours[2][9]-1.0) > 1e-6 || math.Abs(aco.ActiveHours[2][10]-1.0) > 1e-6 {
		t.Errorf("ACO Wed 09/10 = (%v, %v), want (1.0, 1.0)", aco.ActiveHours[2][9], aco.ActiveHours[2][10])
	}

	// Check Fastrun Friday (dayIdx=4) 09 -> 0.5h
	fr := ds.StatsForPlaystyle(ContractPlaystyleFastrun)
	if math.Abs(fr.ActiveHours[4][9]-0.5) > 1e-6 {
		t.Errorf("Fastrun Fri 09 = %v, want 0.5", fr.ActiveHours[4][9])
	}

	// Check Leaderboard overnight Sunday 23 (dayIdx=6) -> Monday 00 (dayIdx=0)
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

	// 2026-11-01 01:30 PDT (UTC-7) -> 2 hours across the 2:00 AM -> 1:00 AM PST fall-back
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
}

func TestGraphAutocompleteCommandAndComponents(t *testing.T) {
	loc := KevinLoc
	baseMon := time.Date(2026, 10, 5, 9, 0, 0, 0, loc)

	origLoader := graphContractRecordsLoader
	t.Cleanup(func() {
		graphContractRecordsLoader = origLoader
	})

	var mockRecords []contractRunRecord
	specs := []struct {
		ps       int
		dayShift int
		hr       int
		durMin   int
		count    int
	}{
		{ContractPlaystyleChill, 0, 9, 0, 14},
		{ContractPlaystyleChill, 0, 10, 75, 8},
		{ContractPlaystyleChill, 2, 9, 0, 11},
		{ContractPlaystyleChill, 4, 9, 90, 12},
		{ContractPlaystyleChill, 5, 14, 0, 4},
		{ContractPlaystyleACOCooperative, 0, 9, 55, 9},
		{ContractPlaystyleACOCooperative, 2, 9, 65, 7},
		{ContractPlaystyleACOCooperative, 4, 10, 50, 8},
		{ContractPlaystyleACOCooperative, 1, 18, 0, 3},
		{ContractPlaystyleFastrun, 0, 9, 28, 10},
		{ContractPlaystyleFastrun, 2, 9, 32, 8},
		{ContractPlaystyleFastrun, 4, 9, 25, 9},
		{ContractPlaystyleFastrun, 4, 17, 35, 4},
		{ContractPlaystyleLeaderboard, 0, 9, 22, 6},
		{ContractPlaystyleLeaderboard, 2, 9, 24, 5},
		{ContractPlaystyleLeaderboard, 4, 9, 20, 7},
		{ContractPlaystyleLeaderboard, 3, 19, 26, 3},
	}
	seq := 0
	for _, sp := range specs {
		for i := range sp.count {
			seq++
			st := baseMon.AddDate(0, 0, sp.dayShift).Add(time.Duration(sp.hr-9)*time.Hour + time.Duration((i*7)%45)*time.Minute)
			var et time.Time
			if sp.durMin > 0 {
				et = st.Add(time.Duration(sp.durMin) * time.Minute)
			}
			mockRecords = append(mockRecords, contractRunRecord{
				ContractHash:  "mock-" + string(rune('A'+seq%26)) + "-" + time.Duration(seq).String(),
				ContractID:    "test-c",
				CoopID:        "coop",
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

	// 1. Autocomplete with empty input returns all registered graphs
	acAll := dctest.AutocompleteEvent("graph", "name", "")
	HandleGraphAutoComplete(acAll)
	if len(acAll.LastChoices) != len(getGraphRegistry()) {
		t.Fatalf("empty autocomplete returned %d choices, want %d", len(acAll.LastChoices), len(getGraphRegistry()))
	}

	// 2. Autocomplete with search filters to Leaderboard
	acLB := dctest.AutocompleteEvent("graph", "name", "leaderboard")
	HandleGraphAutoComplete(acLB)
	if len(acLB.LastChoices) != 1 || acLB.LastChoices[0].Value != graphIDActivityLeaderboard {
		t.Fatalf("leaderboard autocomplete choices = %+v", acLB.LastChoices)
	}

	// 3. Render and decode every graph spec in the registry (and optionally write preview PNGs)
	previewDir := os.Getenv("GRAPH_PREVIEW_DIR")
	for _, spec := range getGraphRegistry() {
		components, files, err := buildGraphMessagePayload(spec)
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

	// 4. Exercise /graph command handler and component handlers
	cmdEv := dctest.CommandEvent("graph", dctest.StringOption{Name: "name", Value: graphIDActivityAll})
	HandleGraphCommand(cmdEv)
	if cmdEv.LastFollowup == nil || len(cmdEv.LastFollowup.Files) != 1 {
		t.Fatalf("expected /graph followup with 1 PNG file, got %+v", cmdEv.LastFollowup)
	}

	selEv := dctest.ComponentSelectEvent("graph_view#select", graphIDActivityChill)
	HandleGraphComponent(selEv)
	if selEv.LastResponse == nil || len(selEv.LastResponse.Files) != 1 || selEv.LastResponse.Files[0].Name != "graph_activity-chill.png" {
		t.Fatalf("expected select edit with graph_activity-chill.png, got %+v", selEv.LastResponse)
	}

	refEv := dctest.ComponentButtonEvent("graph_view#refresh#activity-fastrun")
	HandleGraphComponent(refEv)
	if refEv.LastResponse == nil || len(refEv.LastResponse.Files) != 1 || refEv.LastResponse.Files[0].Name != "graph_activity-fastrun.png" {
		t.Fatalf("expected refresh edit with graph_activity-fastrun.png, got %+v", refEv.LastResponse)
	}

	closeEv := dctest.ComponentButtonEvent("graph_view#close")
	HandleGraphComponent(closeEv)
	if closeEv.LastResponse == nil {
		t.Fatal("expected close edit response")
	}

	// Verify command definition shape
	slashCmd := GetSlashGraphCommand("graph")
	if slashCmd.Name != "graph" || len(slashCmd.Options) != 1 {
		t.Fatalf("unexpected /graph command definition: %+v", slashCmd)
	}
	opt, ok := slashCmd.Options[0].(dc.StringOption)
	if !ok || !opt.Autocomplete || !opt.Required {
		t.Fatalf("expected required autocomplete StringOption, got %+v", slashCmd.Options[0])
	}
}
