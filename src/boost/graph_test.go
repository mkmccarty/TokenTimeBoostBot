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
	"sync"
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

	monStart := time.Date(2026, 10, 5, 9, 30, 0, 0, loc)
	wedStart := time.Date(2026, 10, 7, 9, 0, 0, 0, loc)
	wedEnd := wedStart.Add(2 * time.Hour)
	friStart := time.Date(2026, 10, 9, 9, 15, 0, 0, loc)
	friBoosterEnd := friStart.Add(30 * time.Minute)
	sunStart := time.Date(2026, 10, 11, 23, 30, 0, 0, loc)

	records := []contractRunRecord{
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
		{
			ContractHash: "c2-coop2",
			ContractID:   "c2",
			CoopID:       "coop2",
			State:        ContractStateCompleted,
			PlayStyle:    ContractPlaystyleACOCooperative,
			StartTime:    wedStart,
			EndTime:      wedEnd,
		},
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
		{
			ContractHash: "c4-coop4",
			ContractID:   "c4",
			CoopID:       "coop4",
			State:        ContractStateFastrun,
			PlayStyle:    ContractPlaystyleLeaderboard,
			StartTime:    sunStart,
		},
		{
			ContractHash: "c5-signup",
			ContractID:   "c5",
			CoopID:       "coop5",
			State:        ContractStateSignup,
			PlayStyle:    ContractPlaystyleChill,
			StartTime:    monStart,
		},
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
		Location:      []*LocationData{{GuildID: "1001", GuildName: "Test Guild One", ChannelID: "chan-1"}},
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
	if len(records[0].Location) != 1 || records[0].Location[0].GuildID != "1001" {
		t.Errorf("Location = %+v, want 1001", records[0].Location)
	}
}

func TestDedupeKey_ReusedDockerHashAcrossChannelsDoesNotCollide(t *testing.T) {
	// Regression test: CreateContract generates ContractHash from a finite random
	// name pool checked only against active in-memory contracts, so archived runs
	// from different months/threads frequently share the same ContractHash.
	mayRun := contractRunRecord{
		ChannelID:     "thread-may-1",
		ContractHash:  "happy-hopper",
		ContractID:    "summer-contract",
		CoopID:        "coop1",
		State:         ContractStateArchive,
		PlayStyle:     ContractPlaystyleACOCooperative,
		StartTime:     time.Date(2026, 5, 11, 16, 0, 0, 0, time.UTC),
		OriginalOrder: []string{"userA"},
	}
	novRun := contractRunRecord{
		ChannelID:     "thread-nov-2",
		ContractHash:  "happy-hopper", // Same recycled random Docker name!
		ContractID:    "fall-contract",
		CoopID:        "coop2",
		State:         ContractStateArchive,
		PlayStyle:     ContractPlaystyleACOCooperative,
		StartTime:     time.Date(2026, 11, 9, 17, 0, 0, 0, time.UTC),
		OriginalOrder: []string{"userB"},
	}
	inMemoryOverlay := contractRunRecord{
		ChannelID:     "thread-nov-2", // Same thread updated in RAM -> SHOULD overlay novRun
		ContractHash:  "happy-hopper",
		ContractID:    "fall-contract",
		CoopID:        "coop2",
		State:         ContractStateCompleted,
		PlayStyle:     ContractPlaystyleACOCooperative,
		StartTime:     time.Date(2026, 11, 9, 17, 0, 0, 0, time.UTC),
		EndTime:       time.Date(2026, 11, 9, 17, 30, 0, 0, time.UTC),
		OriginalOrder: []string{"userB"},
	}

	if mayRun.dedupeKey() == novRun.dedupeKey() {
		t.Fatalf("mayRun and novRun collided on dedupeKey %q despite distinct ChannelIDs", mayRun.dedupeKey())
	}
	if novRun.dedupeKey() != inMemoryOverlay.dedupeKey() {
		t.Fatalf("in-memory overlay for same ChannelID got different key: %q vs %q", novRun.dedupeKey(), inMemoryOverlay.dedupeKey())
	}
}

func TestMonthlyAnalytics_SpeedExcludesChillAndACO(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("failed to load America/Los_Angeles: %v", err)
	}

	oct := time.Date(2026, 10, 5, 9, 0, 0, 0, loc)
	nov := time.Date(2026, 11, 2, 9, 0, 0, 0, loc)

	records := []contractRunRecord{
		// Chill run (slow 180m + 50 tokens): MUST NOT be counted in Speed & Token Velocity!
		{
			ContractHash:       "chill-oct",
			ContractID:         "c-oct",
			CoopID:             "coop1",
			CreatorID:          []string{"coordA"},
			State:              ContractStateCompleted,
			Style:              ContractFlagFastrun | ContractFlag6Tokens,
			PlayStyle:          ContractPlaystyleChill,
			BoostOrder:         ContractOrderSignup,
			OriginalBoostOrder: ContractOrderRandom, // Should classify as OrderCatOther (Random), not Signup!
			CoopSize:           4,
			StartTime:          oct,
			EndTime:            oct.Add(180 * time.Minute),
			TokenLog: []contractTokenSummary{
				{Quantity: 50, Boost: false},
			},
			Boosters: map[string]contractBoosterSummary{
				"userA": {BoostState: BoostStateBoosted, TokensWanted: 6},
				"userB": {BoostState: BoostStateBoosted, IsAlt: true, TokensWanted: 6},
			},
		},
		// Fastrun in Oct (30m, 24 non-boost tokens + 8 banker-boost marker ignored)
		{
			ContractHash:    "fr-oct",
			ContractID:      "c-oct",
			CoopID:          "coop2",
			CreatorID:       []string{"coordA"},
			State:           ContractStateCompleted,
			Style:           ContractFlagBanker | ContractFlagDynamicTokens,
			PlayStyle:       ContractPlaystyleFastrun,
			BoostOrder:      ContractOrderTEFuzzy,
			CoopSize:        4,
			TokensPerMinute: 0.22,
			StartTime:       oct.Add(time.Hour),
			EndTime:         oct.Add(90 * time.Minute), // 30m
			TokenLog: []contractTokenSummary{
				{Quantity: 24, Boost: false},
				{Quantity: 8, Boost: true}, // boost marker excluded
			},
			Boosters: map[string]contractBoosterSummary{
				"userA": {BoostState: BoostStateBoosted, TokensWanted: 6},
				"userC": {BoostState: BoostStateBoosted, IsHelper: true, TokensWanted: 4},
				"userD": {BoostState: BoostStateBoosted, TokensWanted: 6},
				"userE": {BoostState: BoostStateBoosted, TokensWanted: 6},
			},
		},
		// Leaderboard in Nov (20m, 32 tokens)
		{
			ContractHash:    "lb-nov",
			ContractID:      "c-nov",
			CoopID:          "coop3",
			CreatorID:       []string{"coordB"},
			State:           ContractStateCompleted,
			Style:           ContractFlagBanker | ContractFlagThresholdTokens,
			PlayStyle:       ContractPlaystyleLeaderboard,
			BoostOrder:      ContractOrderCustom,
			CoopSize:        2,
			TokensPerMinute: 0.28,
			StartTime:       nov,
			EndTime:         nov.Add(20 * time.Minute),
			TokenLog: []contractTokenSummary{
				{Quantity: 32, Boost: false},
			},
			Boosters: map[string]contractBoosterSummary{
				"userA": {BoostState: BoostStateBoosted, TokensWanted: 5},
				"userF": {BoostState: BoostStateBoosted, TokensWanted: 5},
			},
		},
	}

	ds := AggregateMonthlyAnalytics(records, loc)

	if len(ds.Months) != 2 {
		t.Fatalf("len(ds.Months) = %d, want 2", len(ds.Months))
	}
	if ds.TotalRuns != 3 {
		t.Errorf("TotalRuns = %d, want 3", ds.TotalRuns)
	}
	// Speed metrics must include ONLY Fastrun (30m, 24 tok) and Leaderboard (20m, 32 tok), NOT Chill (180m, 50 tok)
	if ds.TotalFastrunRuns != 1 || ds.TotalLBRuns != 1 {
		t.Errorf("FR/LB runs = %d/%d, want 1/1", ds.TotalFastrunRuns, ds.TotalLBRuns)
	}
	if math.Abs(ds.AllFastrunQuant.MedianMin-30.0) > 1e-6 {
		t.Errorf("AllFastrunQuant.MedianMin = %v, want 30", ds.AllFastrunQuant.MedianMin)
	}
	if math.Abs(ds.AllLBQuant.MedianMin-20.0) > 1e-6 {
		t.Errorf("AllLBQuant.MedianMin = %v, want 20", ds.AllLBQuant.MedianMin)
	}
	if ds.TotalSpeedTokens != 56 {
		t.Errorf("TotalSpeedTokens = %d, want 56 (24 + 32)", ds.TotalSpeedTokens)
	}
	// OriginalBoostOrder preserved Random -> OrderCatOther
	if ds.TotalOrderCounts[OrderCatOther] != 1 || ds.TotalOrderCounts[OrderCatTE] != 1 || ds.TotalOrderCounts[OrderCatCustom] != 1 {
		t.Errorf("unexpected TotalOrderCounts: %+v", ds.TotalOrderCounts)
	}
	// Oct unique farmers: userA, userB, userC, userD, userE = 5; coords: coordA = 1
	if ds.Months[0].UniqueFarmers != 5 || ds.Months[0].UniqueCoordinators != 1 {
		t.Errorf("Oct farmers/coords = %d/%d, want 5/1", ds.Months[0].UniqueFarmers, ds.Months[0].UniqueCoordinators)
	}
	// Seat roles across all runs: Main=6, Alt=1, Helper=1
	if ds.TotalMainSeats != 6 || ds.TotalAltSeats != 1 || ds.TotalHelperSeats != 1 {
		t.Errorf("seats Main/Alt/Helper = %d/%d/%d, want 6/1/1", ds.TotalMainSeats, ds.TotalAltSeats, ds.TotalHelperSeats)
	}
}

func TestGraphRegistryAutocompleteServerIsolationAndAllRenders(t *testing.T) {
	loc := KevinLoc
	fixedNow := time.Date(2026, 12, 5, 18, 0, 0, 0, loc)

	origLoader := graphContractRecordsLoader
	origNow := graphNowFunc
	t.Cleanup(func() {
		graphContractRecordsLoader = origLoader
		graphNowFunc = origNow
	})
	graphNowFunc = func() time.Time { return fixedNow }

	const (
		testGuildAlpha = "1001"
		testGuildBeta  = "1002"
	)

	fakeClient := dctest.New().
		WithGuild(testGuildAlpha, "🥚 Alpha Egg Co-op 🚀").
		WithGuild(testGuildBeta, "Beta Farmers")

	// Build rich 6-month synthetic dataset (Jul '26 .. Dec '26) across two servers
	var mockRecords []contractRunRecord
	orders := []int{ContractOrderSignup, ContractOrderTVal, ContractOrderELR, ContractOrderTEFuzzy, ContractOrderIHR, ContractOrderCustom}
	tokenFlags := []int64{0, ContractFlag4Tokens, ContractFlag6Tokens, ContractFlag8Tokens, ContractFlagDynamicTokens, ContractFlagThresholdTokens}

	seq := 0
	alphaAllTime := 0
	alpha30d := 0
	for mIdx := 0; mIdx < 6; mIdx++ {
		monthBase := time.Date(2026, time.Month(7+mIdx), 4, 9, 0, 0, 0, loc)
		// Align to Monday 9 AM PT
		for monthBase.Weekday() != time.Monday {
			monthBase = monthBase.AddDate(0, 0, 1)
		}

		monthSpecs := []struct {
			guildID string
			gName   string
			ps      int
			dayOff  int
			hr      int
			durMin  int
			cnt     int
		}{
			{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleChill, 0, 9, 0, 5 + mIdx},
			{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleACOCooperative, 2, 9, 58 - mIdx*2, 4 + mIdx%3},
			{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleFastrun, 4, 9, 34 - mIdx*2, 4 + mIdx},
			{testGuildAlpha, "Alpha Egg Co-op", ContractPlaystyleLeaderboard, 0, 9, 25 - mIdx, 3 + mIdx/2},
			{testGuildBeta, "Beta Farmers", ContractPlaystyleChill, 4, 10, 80, 4},
			{testGuildBeta, "Beta Farmers", ContractPlaystyleFastrun, 2, 17, 30, 3},
			{testGuildBeta, "Beta Farmers", ContractPlaystyleLeaderboard, 3, 19, 22, 2},
		}

		for _, sp := range monthSpecs {
			for i := range sp.cnt {
				seq++
				st := monthBase.AddDate(0, 0, sp.dayOff+7*(i%3)).Add(time.Duration(sp.hr-9)*time.Hour + time.Duration((i*9)%45)*time.Minute)
				if st.After(fixedNow) {
					st = st.AddDate(0, 0, -14)
				}
				var et time.Time
				if sp.durMin > 0 {
					jitter := (i%5 - 2) * 3
					et = st.Add(time.Duration(max(10, sp.durMin+jitter)) * time.Minute)
				}
				styleFlag := ContractFlagFastrun | tokenFlags[(mIdx+i)%len(tokenFlags)]
				if (seq+mIdx)%3 == 0 {
					styleFlag = ContractFlagBanker | tokenFlags[(mIdx+i)%len(tokenFlags)]
				}
				ord := orders[(mIdx+i)%len(orders)]

				boosters := make(map[string]contractBoosterSummary, 6)
				numFarmers := 4 + (seq % 5)
				for fIdx := range numFarmers {
					fKey := fmt.Sprintf("farmer-%s-%02d", sp.guildID, (seq+fIdx*3)%28)
					boosters[fKey] = contractBoosterSummary{
						BoostState:   BoostStateBoosted,
						StartTime:    st,
						EndTime:      et,
						IsAlt:        fIdx == numFarmers-1 && seq%2 == 0,
						IsHelper:     fIdx == numFarmers-2 && seq%3 == 0,
						TokensWanted: 4 + (fIdx % 5),
					}
				}

				rec := contractRunRecord{
					ContractHash:    fmt.Sprintf("mock-%d", seq),
					ContractID:      "test-c",
					CoopID:          "coop",
					Location:        []contractLocationSummary{{GuildID: sp.guildID, GuildName: sp.gName}},
					CreatorID:       []string{fmt.Sprintf("coord-%s-%d", sp.guildID, seq%6)},
					State:           ContractStateCompleted,
					Style:           styleFlag,
					PlayStyle:       sp.ps,
					BoostOrder:      ord,
					CoopSize:        8,
					TokensPerMinute: 0.14 + 0.015*float64(mIdx) + 0.02*float64(sp.ps%2),
					StartTime:       st,
					EndTime:         et,
					OriginalOrder:   []string{"userA"},
					TokenLog: []contractTokenSummary{
						{Quantity: 28 + mIdx*4 + (i % 10), Boost: false},
					},
					Boosters: boosters,
				}
				mockRecords = append(mockRecords, rec)
				if sp.guildID == testGuildAlpha {
					alphaAllTime++
					if !st.Before(fixedNow.AddDate(0, 0, -rolling30DayWindowDays)) {
						alpha30d++
					}
				}
			}
		}
	}

	graphContractRecordsLoader = func() ([]contractRunRecord, error) {
		return mockRecords, nil
	}

	// 1. Validate registry integrity & Discord option/select limits across all 32 specs
	registry := getGraphRegistry()
	if len(registry) != 32 {
		t.Fatalf("len(registry) = %d, want 32 (16 global + 16 server)", len(registry))
	}
	byID := make(map[string]graphSpec, len(registry))
	for _, g := range registry {
		byID[g.ID] = g
		if len(g.Name) > 100 || len(g.SelectLabel) > 100 || len(g.Description) > 100 {
			t.Errorf("spec %s exceeds Discord 100-char limit: Name=%d SelectLabel=%d Desc=%d",
				g.ID, len(g.Name), len(g.SelectLabel), len(g.Description))
		}
	}
	for _, g := range registry {
		cp, ok := byID[g.CounterpartID]
		if !ok || cp.CounterpartID != g.ID || cp.ServerOnly == g.ServerOnly {
			t.Errorf("spec %s has asymmetric counterpart %q", g.ID, g.CounterpartID)
		}
	}

	// 2. Verify Rolling 30-Day window filtering
	ds30Alpha, err := loadAndAggregateRolling30DayActivity(testGuildAlpha, "Alpha Egg Co-op")
	if err != nil {
		t.Fatalf("loadAndAggregateRolling30DayActivity: %v", err)
	}
	if ds30Alpha.Combined.TotalRuns != alpha30d || alpha30d >= alphaAllTime || alpha30d == 0 {
		t.Fatalf("30d alpha runs = %d (all-time %d), expected 0 < 30d < all-time", ds30Alpha.Combined.TotalRuns, alphaAllTime)
	}

	// 3. Multi-word autocomplete & 25-choice cap
	acEmptyGuild := guildAutocompleteEvent(testGuildAlpha, "graph", "name", "")
	HandleGraphAutoComplete(acEmptyGuild)
	if len(acEmptyGuild.LastChoices) != maxAutocompleteChoices {
		t.Fatalf("empty guild autocomplete = %d, want %d", len(acEmptyGuild.LastChoices), maxAutocompleteChoices)
	}

	acServerSpeed := guildAutocompleteEvent(testGuildAlpha, "graph", "name", "server speed")
	HandleGraphAutoComplete(acServerSpeed)
	if len(acServerSpeed.LastChoices) == 0 || acServerSpeed.LastChoices[0].Value != graphIDServerMonthlySpeed {
		t.Fatalf("'server speed' autocomplete = %+v, want first choice %s", acServerSpeed.LastChoices, graphIDServerMonthlySpeed)
	}

	acDM := dctest.AutocompleteEvent("graph", "name", "")
	HandleGraphAutoComplete(acDM)
	if len(acDM.LastChoices) != 16 {
		t.Fatalf("DM autocomplete = %d, want 16 global views", len(acDM.LastChoices))
	}

	// 4. Render & decode specs in parallel (representative subset in -short mode; all 32 otherwise)
	previewDir := os.Getenv("GRAPH_PREVIEW_DIR")
	specsToRender := registry
	if testing.Short() && previewDir == "" {
		specsToRender = []graphSpec{byID[graphIDMonthlySpeed], byID[graphIDServerMonthlySpeed]}
	}
	if previewDir != "" {
		if err := os.MkdirAll(previewDir, 0755); err != nil {
			t.Fatalf("mkdir previewDir: %v", err)
		}
	}
	renderErrs := make([]error, len(specsToRender))
	var wg sync.WaitGroup
	for i, spec := range specsToRender {
		wg.Add(1)
		go func(idx int, spec graphSpec) {
			defer wg.Done()
			gID := ""
			gName := ""
			if spec.ServerOnly {
				gID = testGuildAlpha
				gName = "🥚 Alpha Egg Co-op 🚀"
			}
			components, files, err := buildGraphMessagePayload(spec, gID, gName)
			if err != nil {
				renderErrs[idx] = fmt.Errorf("buildGraphMessagePayload(%s): %w", spec.ID, err)
				return
			}
			if len(components) != 3 {
				renderErrs[idx] = fmt.Errorf("spec %s: len(components) = %d, want 3", spec.ID, len(components))
				return
			}
			// Verify SelectMenu never exceeds 25 options (should be exactly 16)
			if row, ok := components[1].(dc.ActionRow); ok && len(row.Components) == 1 {
				if menu, ok := row.Components[0].(dc.SelectMenu); ok {
					if len(menu.Options) != 16 {
						renderErrs[idx] = fmt.Errorf("spec %s: len(menu.Options) = %d, want 16", spec.ID, len(menu.Options))
						return
					}
				}
			}
			if len(files) != 1 {
				renderErrs[idx] = fmt.Errorf("spec %s: len(files) = %d, want 1", spec.ID, len(files))
				return
			}
			buf := new(bytes.Buffer)
			if _, err := buf.ReadFrom(files[0].Reader); err != nil {
				renderErrs[idx] = fmt.Errorf("spec %s: reading file bytes: %w", spec.ID, err)
				return
			}
			decoded, err := png.Decode(bytes.NewReader(buf.Bytes()))
			if err != nil {
				renderErrs[idx] = fmt.Errorf("spec %s: invalid PNG: %w", spec.ID, err)
				return
			}
			if decoded.Bounds().Dx() < 800 || decoded.Bounds().Dy() < 500 {
				renderErrs[idx] = fmt.Errorf("spec %s: unexpected PNG dimensions %v", spec.ID, decoded.Bounds())
				return
			}
			if previewDir != "" {
				outFile := filepath.Join(previewDir, files[0].Name)
				if err := os.WriteFile(outFile, buf.Bytes(), 0644); err != nil {
					renderErrs[idx] = fmt.Errorf("write preview %s: %w", outFile, err)
					return
				}
			}
		}(i, spec)
	}
	wg.Wait()
	for _, err := range renderErrs {
		if err != nil {
			t.Fatal(err)
		}
	}

	// 5. Exercise command + scope flip on monthly graph
	cmdEv := guildCommandEvent(testGuildAlpha, "graph", "name", graphIDMonthlySpeed)
	HandleGraphCommand(fakeClient, cmdEv)
	if cmdEv.LastFollowup == nil || len(cmdEv.LastFollowup.Files) != 1 || cmdEv.LastFollowup.Files[0].Name != "graph_monthly-speed.png" {
		t.Fatalf("expected graph_monthly-speed.png followup, got %+v", cmdEv.LastFollowup)
	}

	scopeBtn := dctest.ComponentButtonEventFull(testGuildAlpha, "3", "700", "4", "graph_view#scope#"+graphIDServerMonthlySpeed)
	HandleGraphComponent(fakeClient, scopeBtn)
	if scopeBtn.LastResponse == nil || len(scopeBtn.LastResponse.Files) != 1 || scopeBtn.LastResponse.Files[0].Name != "graph_server-monthly-speed.png" {
		t.Fatalf("expected scope toggle to graph_server-monthly-speed.png, got %+v", scopeBtn.LastResponse)
	}

	_, summary, err := byID[graphIDServerMonthlySpeed].Render(testGuildAlpha, "Alpha Egg Co-op")
	if err != nil {
		t.Fatalf("render server monthly speed: %v", err)
	}
	if !strings.Contains(summary, "Alpha Egg Co-op") || strings.Contains(summary, testGuildAlpha) {
		t.Errorf("unexpected summary: %q", summary)
	}
}
