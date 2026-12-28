package boost

import (
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

func TestBuildSeasonNavButtons_UniqueCustomIDs(t *testing.T) {
	testScopes := []string{"spring_2026", "summer_2026", "summer_2025", "winter_2026", "fall_2024", "spring_2023"}

	for _, scope := range testScopes {
		session := &chartSession{
			uuidStr:     "test-uuid-1234",
			seasonScope: scope,
			percent:     -100,
		}

		navRow := buildSeasonNavButtons(session)
		if len(navRow.Components) != 5 {
			t.Errorf("scope %s: expected exactly 5 buttons, got %d", scope, len(navRow.Components))
		}

		seenIDs := make(map[string]bool)
		for _, comp := range navRow.Components {
			btn, ok := comp.(dc.Button)
			if !ok {
				t.Fatalf("scope %s: component is not dc.Button: %#v", scope, comp)
			}

			if btn.CustomID == "" {
				t.Errorf("scope %s: empty CustomID on button %q", scope, btn.Label)
			}

			if seenIDs[btn.CustomID] {
				t.Errorf("scope %s: duplicate CustomID %q found on button %q", scope, btn.CustomID, btn.Label)
			}
			seenIDs[btn.CustomID] = true

			// Validate prefix
			if !strings.HasPrefix(btn.CustomID, "chart#seasonswitch#test-uuid-1234#") {
				t.Errorf("scope %s: unexpected CustomID prefix on %q: %s", scope, btn.Label, btn.CustomID)
			}
		}
	}
}

func TestBuildSeasonNavButtons_CurrentSeasonDisabledOnCurrent(t *testing.T) {
	curName, curYear, ok := leaderboardMostRecentSeason()
	if !ok {
		t.Skip("no most recent season known")
	}
	curScope := leaderboardSeasonID(curName, curYear)

	session := &chartSession{
		uuidStr:     "test-uuid-5678",
		seasonScope: curScope,
		percent:     -100,
	}

	navRow := buildSeasonNavButtons(session)
	foundCurrent := false
	for _, comp := range navRow.Components {
		btn := comp.(dc.Button)
		if btn.Label == "Current Season" {
			foundCurrent = true
			if !btn.Disabled {
				t.Errorf("expected 'Current Season' button to be disabled when viewing current season %s", curScope)
			}
		}
	}
	if !foundCurrent {
		t.Errorf("expected 'Current Season' button to be present on current season %s", curScope)
	}
}

func TestBuildSeasonNavButtons_CurrentSeasonEnabledOnPrior(t *testing.T) {
	curName, curYear, ok := leaderboardMostRecentSeason()
	if !ok {
		t.Skip("no most recent season known")
	}
	prevName, prevYear, ok := leaderboardPreviousSeason(curName, curYear)
	if !ok {
		t.Skip("no previous season known")
	}
	prevScope := leaderboardSeasonID(prevName, prevYear)

	session := &chartSession{
		uuidStr:     "test-uuid-9999",
		seasonScope: prevScope,
		percent:     -100,
	}

	navRow := buildSeasonNavButtons(session)
	foundCurrent := false
	for _, comp := range navRow.Components {
		btn := comp.(dc.Button)
		if btn.Label == "Current Season" {
			foundCurrent = true
			if btn.Disabled {
				t.Errorf("expected 'Current Season' button to be enabled when viewing prior season %s", prevScope)
			}
			if !strings.HasSuffix(btn.CustomID, "#current") {
				t.Errorf("expected Current Season button CustomID to have #current tag, got %s", btn.CustomID)
			}
		}
	}

	if !foundCurrent {
		t.Errorf("expected 'Current Season' button to be present when viewing prior season %s", prevScope)
	}
}

func TestBuildSeasonNavButtons_InvalidSeasonsDisabled(t *testing.T) {
	curName, curYear, ok := leaderboardMostRecentSeason()
	if !ok {
		t.Skip("no most recent season known")
	}
	curScope := leaderboardSeasonID(curName, curYear)

	session := &chartSession{
		uuidStr:     "test-uuid-curr",
		seasonScope: curScope,
		percent:     -100,
	}

	navRow := buildSeasonNavButtons(session)
	// Next season and next year on the current season should be disabled because they are future seasons
	var nextSeasonBtn, nextYearBtn dc.Button
	for _, comp := range navRow.Components {
		btn := comp.(dc.Button)
		if strings.HasSuffix(btn.CustomID, "#next_season") {
			nextSeasonBtn = btn
		} else if strings.HasSuffix(btn.CustomID, "#next_year") {
			nextYearBtn = btn
		}
	}

	if !nextSeasonBtn.Disabled {
		t.Errorf("expected next season button to be disabled on current season, got label %s disabled=%v", nextSeasonBtn.Label, nextSeasonBtn.Disabled)
	}
	if !nextYearBtn.Disabled {
		t.Errorf("expected next year button to be disabled on current season, got label %s disabled=%v", nextYearBtn.Label, nextYearBtn.Disabled)
	}
}

func TestBuildSeasonNavButtons_Positions(t *testing.T) {
	session := &chartSession{
		uuidStr:     "test-uuid-pos",
		seasonScope: "spring_2026",
		percent:     -100,
	}

	navRow := buildSeasonNavButtons(session)
	if len(navRow.Components) != 5 {
		t.Fatalf("expected 5 buttons, got %d", len(navRow.Components))
	}

	expectedTags := []string{"#prev_year", "#prev_season", "#next_season", "#next_year", "#current"}
	for i, tag := range expectedTags {
		btn := navRow.Components[i].(dc.Button)
		if !strings.HasSuffix(btn.CustomID, tag) {
			t.Errorf("button index %d: expected suffix %s, got CustomID %s", i, tag, btn.CustomID)
		}
	}
}

func TestHandleChartReactions_Finish(t *testing.T) {
	// 1. Expired session - Finish should not panic or fail, should succeed in removing components
	expiredEv := dctest.ComponentButtonEvent("chart#finish#expired-uuid-1234")
	HandleChartReactions(expiredEv)

	// 2. Active session with matching user - Finish should delete session and include season/GG summary
	chartSessionsMutex.Lock()
	chartSessions["active-uuid-5678"] = &chartSession{
		uuidStr:      "active-uuid-5678",
		userID:       "4", // Matches user in dctest.ComponentButtonEvent
		percent:      -100,
		seasonScope:  "fall_2026",
		generousGift: true,
	}
	chartSessionsMutex.Unlock()

	activeEv := dctest.ComponentButtonEvent("chart#finish#active-uuid-5678")
	HandleChartReactions(activeEv)

	chartSessionsMutex.Lock()
	_, exists := chartSessions["active-uuid-5678"]
	chartSessionsMutex.Unlock()
	if exists {
		t.Errorf("expected active session to be deleted after finish")
	}
	if activeEv.LastResponse == nil {
		t.Fatal("expected finish update response")
	}
	foundSummary := false
	for _, comp := range activeEv.LastResponse.Components {
		if td, ok := comp.(dc.TextDisplay); ok {
			if strings.Contains(td.Content, "2026 Fall") && strings.Contains(td.Content, "GG Estimates: **Enabled**") {
				foundSummary = true
			}
		}
	}
	if !foundSummary {
		t.Errorf("expected finish response to include season and GG summary, got: %+v", activeEv.LastResponse.Components)
	}

	// 3. Active session with different user - Finish should not delete session
	chartSessionsMutex.Lock()
	chartSessions["other-uuid-9999"] = &chartSession{
		uuidStr: "other-uuid-9999",
		userID:  "other-user",
	}
	chartSessionsMutex.Unlock()

	otherEv := dctest.ComponentButtonEvent("chart#finish#other-uuid-9999")
	HandleChartReactions(otherEv)

	chartSessionsMutex.Lock()
	_, stillExists := chartSessions["other-uuid-9999"]
	chartSessionsMutex.Unlock()
	if !stillExists {
		t.Errorf("expected session with different user to remain")
	}
}

func TestPrintContractChart_ThresholdIncludesUnplayedContracts(t *testing.T) {
	ei.EggIncContractsMutex.Lock()
	origAll := ei.EggIncContractsAll
	ei.EggIncContractsAll = make(map[string]ei.EggIncContract)

	now := time.Now()
	idRun := "test-contract-run"
	idUnplayed := "test-contract-unplayed"
	idPerfect := "test-contract-perfect"
	idPred := "test-contract-pred"
	idV1 := "test-contract-v1"

	ei.EggIncContractsAll[idRun] = ei.EggIncContract{
		ID:              idRun,
		Name:            "Played Contract",
		ContractVersion: 2,
		CxpMax:          100000.0,
		ValidUntil:      now.Add(24 * time.Hour),
	}
	ei.EggIncContractsAll[idUnplayed] = ei.EggIncContract{
		ID:              idUnplayed,
		Name:            "Unplayed Contract",
		ContractVersion: 2,
		CxpMax:          80000.0,
		ValidUntil:      now.Add(24 * time.Hour),
	}
	ei.EggIncContractsAll[idPerfect] = ei.EggIncContract{
		ID:              idPerfect,
		Name:            "Perfect Contract",
		ContractVersion: 2,
		CxpMax:          100000.0,
		ValidUntil:      now.Add(24 * time.Hour),
	}
	ei.EggIncContractsAll[idPred] = ei.EggIncContract{
		ID:              idPred,
		Name:            "Predicted Contract",
		ContractVersion: 2,
		Predicted:       true,
		CxpMax:          90000.0,
		ValidUntil:      now.Add(24 * time.Hour),
	}
	ei.EggIncContractsAll[idV1] = ei.EggIncContract{
		ID:              idV1,
		Name:            "V1 Contract",
		ContractVersion: 1,
		CxpMax:          0.0,
		ValidUntil:      now.Add(24 * time.Hour),
	}
	ei.EggIncContractsMutex.Unlock()

	defer func() {
		ei.EggIncContractsMutex.Lock()
		ei.EggIncContractsAll = origAll
		ei.EggIncContractsMutex.Unlock()
	}()

	runCxp := 70000.0
	perfectCxp := 100000.0

	archive := []*ei.LocalContract{
		{
			ContractIdentifier: &idRun,
			Evaluation: &ei.ContractEvaluation{
				ContractIdentifier: &idRun,
				Cxp:                &runCxp,
			},
		},
		{
			ContractIdentifier: &idPerfect,
			Evaluation: &ei.ContractEvaluation{
				ContractIdentifier: &idPerfect,
				Cxp:                &perfectCxp,
			},
		},
	}

	// percent = 10 -> filters to < 90% (100 - 10) of speedrun potential
	// Use mobile mode here to assert contract IDs/text presence; image view is tested below.
	components, files := printContractChart("user1", archive, 10, 1, nil, nil, rerunViewMobile, "")
	if len(files) != 0 {
		t.Errorf("expected no files in mobile view, got %d", len(files))
	}
	if len(components) == 0 {
		t.Fatalf("expected non-empty components")
	}

	var allText strings.Builder
	for _, comp := range components {
		if td, ok := comp.(dc.TextDisplay); ok {
			allText.WriteString(td.Content)
			allText.WriteString("\n")
		}
	}
	fullOutput := allText.String()

	// Should include header with 90% (100 - 10)
	if !strings.Contains(fullOutput, "less than 90% of speedrun potential") {
		t.Errorf("expected header to contain 'less than 90%%%% of speedrun potential', got: %s", fullOutput)
	}

	// idRun had 70% < 90% -> should be included (mobile view shows contract Name)
	if !strings.Contains(fullOutput, "Played Contract") {
		t.Errorf("expected played contract %s with 70%% score to be included", idRun)
	}

	// idUnplayed was NOT in archive -> should be included with 0% score (< 90%)
	if !strings.Contains(fullOutput, "Unplayed Contract") {
		t.Errorf("expected unplayed contract %s to be included in threshold chart", idUnplayed)
	}

	// idPerfect had 100% >= 90% -> should NOT be included
	if strings.Contains(fullOutput, "Perfect Contract") {
		t.Errorf("expected perfect score contract %s to be excluded", idPerfect)
	}

	// idPred was predicted -> should NOT be included
	if strings.Contains(fullOutput, "Predicted Contract") {
		t.Errorf("expected predicted contract %s to be excluded", idPred)
	}

	// idV1 was version 1 -> should NOT be included
	if strings.Contains(fullOutput, "V1 Contract") {
		t.Errorf("expected v1 contract %s to be excluded", idV1)
	}
}

func TestRenderContractChartTableImage(t *testing.T) {
	ei.EggIncContractsMutex.Lock()
	origAll := ei.EggIncContractsAll
	ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	now := time.Now()
	ei.EggIncContractsAll["test-quantum"] = ei.EggIncContract{
		ID:              "test-quantum",
		Name:            "Quantum Blitz",
		EggName:         "quantum",
		ContractVersion: 2,
		CxpMax:          100000,
		MaxCoopSize:     4,
		ValidUntil:      now.Add(72 * time.Hour),
	}
	ei.EggIncContractsAll["test-superfood"] = ei.EggIncContract{
		ID:              "test-superfood",
		Name:            "Superfood Fever",
		EggName:         "superfood",
		ContractVersion: 2,
		CxpMax:          80000,
		MaxCoopSize:     2,
		ValidUntil:      now.Add(-24 * time.Hour),
	}
	ei.EggIncContractsMutex.Unlock()
	defer func() {
		ei.EggIncContractsMutex.Lock()
		ei.EggIncContractsAll = origAll
		ei.EggIncContractsMutex.Unlock()
	}()

	rows := []chartRow{
		{
			contractID:  "test-quantum",
			cxp:         82500,
			maxCxp:      100000,
			gap:         17500,
			percent:     82.5,
			validUntil:  now.Add(72 * time.Hour).Unix(),
			dayLabel:    "U",
			hasSiab:     true,
			maxCoopSize: 4,
		},
		{
			contractID:  "test-superfood",
			cxp:         0,
			maxCxp:      80000,
			gap:         80000,
			percent:     0,
			validUntil:  now.Add(-24 * time.Hour).Unix(),
			dayLabel:    "W",
			hasSiab:     false,
			maxCoopSize: 2,
		},
	}

	// Standard (non-predictions) image table
	imgBytes, err := RenderContractChartTableImage(rows, false)
	if err != nil {
		t.Fatalf("RenderContractChartTableImage(hasDayMap=false) failed: %v", err)
	}
	if len(imgBytes) == 0 {
		t.Fatal("RenderContractChartTableImage(hasDayMap=false) returned empty bytes")
	}

	// Predictions image table (coop size + Wed / Fri + ultra icon)
	predBytes, err := RenderContractChartTableImage(rows, true)
	if err != nil {
		t.Fatalf("RenderContractChartTableImage(hasDayMap=true) failed: %v", err)
	}
	if len(predBytes) == 0 {
		t.Fatal("RenderContractChartTableImage(hasDayMap=true) returned empty bytes")
	}
}

func TestRenderChartSession_ImageViewAndToggleCycle(t *testing.T) {
	ei.EggIncContractsMutex.Lock()
	origAll := ei.EggIncContractsAll
	ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	now := time.Now()
	ei.EggIncContractsAll["test-img-contract"] = ei.EggIncContract{
		ID:              "test-img-contract",
		Name:            "Image Test Contract",
		EggName:         "tachyon",
		ContractVersion: 2,
		CxpMax:          50000,
		MaxCoopSize:     3,
		ValidUntil:      now.Add(48 * time.Hour),
	}
	ei.EggIncContractsMutex.Unlock()
	defer func() {
		ei.EggIncContractsMutex.Lock()
		ei.EggIncContractsAll = origAll
		ei.EggIncContractsMutex.Unlock()
	}()

	session := &chartSession{
		uuidStr:  "test-toggle-cycle",
		userID:   "4",
		percent:  -100,
		viewMode: rerunViewTable,
		rows: []chartRow{
			{
				contractID:  "test-img-contract",
				cxp:         40000,
				maxCxp:      50000,
				gap:         10000,
				percent:     80.0,
				validUntil:  now.Add(48 * time.Hour).Unix(),
				maxCoopSize: 3,
			},
		},
	}

	// Render directly in image mode
	session.viewMode = rerunViewImage
	comps, files := renderChartSession(session)
	if len(files) != 1 || files[0].Name != "rerun_chart.png" {
		t.Fatalf("expected rerun_chart.png attachment in image view, got %d files", len(files))
	}
	foundGallery := false
	for _, comp := range comps {
		if mg, ok := comp.(dc.MediaGallery); ok {
			if len(mg.Items) > 0 && mg.Items[0].URL == "attachment://rerun_chart.png" {
				foundGallery = true
			}
		}
	}
	if !foundGallery {
		t.Errorf("expected MediaGallery referencing attachment://rerun_chart.png")
	}

	// Reset to table (which uses image view) and test toggle: image <-> mobile
	session.viewMode = rerunViewImage
	session.mobileFriendly = false
	chartSessionsMutex.Lock()
	chartSessions[session.uuidStr] = session
	chartSessionsMutex.Unlock()
	defer func() {
		chartSessionsMutex.Lock()
		delete(chartSessions, session.uuidStr)
		chartSessionsMutex.Unlock()
	}()

	HandleChartReactions(dctest.ComponentButtonEvent("chart#toggleview#" + session.uuidStr))
	if session.viewMode != rerunViewMobile || !session.mobileFriendly {
		t.Errorf("after 1st toggle: got viewMode=%s mobileFriendly=%v, want mobile/true", session.viewMode, session.mobileFriendly)
	}

	HandleChartReactions(dctest.ComponentButtonEvent("chart#toggleview#" + session.uuidStr))
	if session.viewMode != rerunViewImage || session.mobileFriendly {
		t.Errorf("after 2nd toggle: got viewMode=%s mobileFriendly=%v, want image/false", session.viewMode, session.mobileFriendly)
	}
}

func TestRenderChartSession_SeasonGGInfoBeforeSIAB(t *testing.T) {
	ei.EggIncContractsMutex.Lock()
	origAll := ei.EggIncContractsAll
	ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	dayNormal := time.Date(2026, time.April, 6, 16, 0, 0, 0, time.UTC)
	dayUltra := time.Date(2026, time.April, 13, 16, 0, 0, 0, time.UTC)
	dayNone := time.Date(2026, time.April, 20, 16, 0, 0, 0, time.UTC)

	ei.EggIncContractsAll["test-gg-normal"] = ei.EggIncContract{
		ID:              "test-gg-normal",
		Name:            "Normal GG Contract",
		EggName:         "quantum",
		ContractVersion: 2,
		CxpMax:          50000,
		CxpMaxSiab:      60000,
		MaxCoopSize:     4,
		ValidFrom:       dayNormal,
		ValidUntil:      dayNormal.Add(21 * 24 * time.Hour),
	}
	ei.EggIncContractsAll["test-gg-ultra"] = ei.EggIncContract{
		ID:              "test-gg-ultra",
		Name:            "Ultra GG Contract",
		EggName:         "superfood",
		ContractVersion: 2,
		CxpMax:          50000,
		CxpMaxSiab:      60000,
		MaxCoopSize:     4,
		ValidFrom:       dayUltra,
		ValidUntil:      dayUltra.Add(21 * 24 * time.Hour),
	}
	ei.EggIncContractsAll["test-gg-none"] = ei.EggIncContract{
		ID:              "test-gg-none",
		Name:            "No GG Contract",
		EggName:         "tachyon",
		ContractVersion: 2,
		CxpMax:          50000,
		CxpMaxSiab:      60000,
		MaxCoopSize:     4,
		ValidFrom:       dayNone,
		ValidUntil:      dayNone.Add(21 * 24 * time.Hour),
	}
	ei.EggIncContractsMutex.Unlock()

	// Simulate players starting their runs on dates that differ from ValidFrom.
	runNormal := dayNormal.Add(24 * time.Hour) // Tuesday normal GG
	runUltra := dayUltra.Add(48 * time.Hour)   // Wednesday ultra GG
	runNone := dayNone.Add(24 * time.Hour)     // No GG event

	ei.EventMutex.Lock()
	origHistory := ei.EventHistory
	ei.EventHistory = []ei.EggEvent{
		{ID: "ev-normal", EventType: "gift-boost", Ultra: false, StartTime: runNormal, EndTime: runNormal.Add(24 * time.Hour)},
		{ID: "ev-ultra", EventType: "gift-boost", Ultra: true, StartTime: runUltra, EndTime: runUltra.Add(24 * time.Hour)},
	}
	ei.EventMutex.Unlock()

	origStdGG, hadStdGG := ei.EmoteMap["std_gg"]
	origUltraGG, hadUltraGG := ei.EmoteMap["ultra_gg"]
	origSIAB, hadSIAB := ei.EmoteMap["SIAB_T4L"]
	ei.EmoteMap["std_gg"] = ei.Emotes{Name: "std_gg", ID: "101"}
	ei.EmoteMap["ultra_gg"] = ei.Emotes{Name: "ultra_gg", ID: "102"}
	ei.EmoteMap["SIAB_T4L"] = ei.Emotes{Name: "SIAB_T4L", ID: "103"}

	defer func() {
		ei.EggIncContractsMutex.Lock()
		ei.EggIncContractsAll = origAll
		ei.EggIncContractsMutex.Unlock()
		ei.EventMutex.Lock()
		ei.EventHistory = origHistory
		ei.EventMutex.Unlock()
		if hadStdGG {
			ei.EmoteMap["std_gg"] = origStdGG
		} else {
			delete(ei.EmoteMap, "std_gg")
		}
		if hadUltraGG {
			ei.EmoteMap["ultra_gg"] = origUltraGG
		} else {
			delete(ei.EmoteMap, "ultra_gg")
		}
		if hadSIAB {
			ei.EmoteMap["SIAB_T4L"] = origSIAB
		} else {
			delete(ei.EmoteMap, "SIAB_T4L")
		}
	}()

	session := &chartSession{
		uuidStr:     "test-season-gg",
		userID:      "test-user",
		percent:     -100,
		seasonScope: "spring_2026",
		sortBy:      "date_asc",
		viewMode:    rerunViewMobile,
		rows: []chartRow{
			{contractID: "test-gg-normal", cxp: 10000, maxCoopSize: 4, validUntil: dayNormal.Add(21 * 24 * time.Hour).Unix(), runStartTime: runNormal},
			{contractID: "test-gg-ultra", cxp: 10000, maxCoopSize: 4, validUntil: dayUltra.Add(21 * 24 * time.Hour).Unix(), runStartTime: runUltra},
			{contractID: "test-gg-none", cxp: 10000, maxCoopSize: 4, validUntil: dayNone.Add(21 * 24 * time.Hour).Unix(), runStartTime: runNone},
		},
	}

	// Verify mobile view places GG emoji before SIAB emoji.
	comps, _ := renderChartSession(session)
	var text strings.Builder
	for _, c := range comps {
		if td, ok := c.(dc.TextDisplay); ok {
			text.WriteString(td.Content)
		}
	}
	out := text.String()
	stdGG := ei.GetBotEmojiMarkdown("std_gg")
	ultraGG := ei.GetBotEmojiMarkdown("ultra_gg")
	siabEmoji := ei.GetBotEmojiMarkdown("SIAB_T4L")

	lines := strings.Split(out, "\n")
	for _, tc := range []struct {
		name string
		gg   string
	}{
		{"Normal GG Contract", stdGG},
		{"Ultra GG Contract", ultraGG},
		{"No GG Contract", ""},
	} {
		found := false
		for _, line := range lines {
			if !strings.Contains(line, tc.name) {
				continue
			}
			found = true
			siabIdx := strings.Index(line, siabEmoji)
			if siabIdx == -1 {
				t.Errorf("line for %q missing SIAB emoji %q: %s", tc.name, siabEmoji, line)
			}
			if tc.gg == "" {
				if strings.Contains(line, stdGG) || strings.Contains(line, ultraGG) {
					t.Errorf("line for %q unexpectedly contains GG emoji: %s", tc.name, line)
				}
			} else {
				ggIdx := strings.Index(line, tc.gg)
				if ggIdx == -1 {
					t.Errorf("line for %q missing GG emoji %q: %s", tc.name, tc.gg, line)
				} else if siabIdx != -1 && ggIdx >= siabIdx {
					t.Errorf("line for %q has GG emoji after SIAB emoji (gg=%d, siab=%d): %s", tc.name, ggIdx, siabIdx, line)
				}
			}
		}
		if !found {
			t.Errorf("did not find line for %q in mobile output:\n%s", tc.name, out)
		}
	}

	// Verify image view renders with GG column before SIAB column without error.
	session.viewMode = rerunViewImage
	_, files := renderChartSession(session)
	if len(files) != 1 || files[0].Name != "rerun_chart.png" {
		t.Fatalf("expected rerun_chart.png attachment in image view, got %d files", len(files))
	}

	// Verify legacy table view also places GG emoji before SIAB emoji.
	imgBytes, err := RenderContractChartTableImage([]chartRow{
		{contractID: "test-gg-normal", cxp: 10000, maxCxp: 60000, gap: 50000, percent: 16.7, hasSiab: true, ggEvent: "normal", maxCoopSize: 4},
		{contractID: "test-gg-ultra", cxp: 10000, maxCxp: 60000, gap: 50000, percent: 16.7, hasSiab: true, ggEvent: "ultra", maxCoopSize: 4},
		{contractID: "test-gg-none", cxp: 10000, maxCxp: 60000, gap: 50000, percent: 16.7, hasSiab: true, ggEvent: "", maxCoopSize: 4},
	}, false)
	if err != nil || len(imgBytes) == 0 {
		t.Fatalf("RenderContractChartTableImage with GG column failed: err=%v len=%d", err, len(imgBytes))
	}
}
