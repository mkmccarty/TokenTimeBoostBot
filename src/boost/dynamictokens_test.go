package boost

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

// Make sure to use the testing package
func TestDetermineDynamicTokens(t *testing.T) {

	// Create a contract with 10 farmers
	c := new(Contract)
	c.Style = ContractFlagDynamicTokens
	c.Boosters = make(map[string]*Booster)
	c.StartTime = time.Now()
	c.CoopSize = 10
	c.BoostPosition = 2

	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("Farmer%d", i)

		b := new(Booster)
		b.Name = name
		b.UserID = name
		c.Boosters[name] = b
		// Add this user to the boost order
		c.Order = append(c.Order, name)
	}

	// Mark first booster as boosted
	c.Boosters[c.Order[0]].BoostState = BoostStateBoosted
	c.Boosters[c.Order[0]].StartTime = c.StartTime.Add(time.Minute * 10)
	c.Boosters[c.Order[0]].EndTime = c.Boosters[c.Order[0]].StartTime.Add(time.Minute * 10)

	c.Boosters[c.Order[1]].BoostState = BoostStateBoosted
	c.Boosters[c.Order[1]].StartTime = c.Boosters[c.Order[0]].EndTime // After previous booster finishes
	c.Boosters[c.Order[1]].EndTime = c.Boosters[c.Order[1]].StartTime.Add(time.Minute * 10)

	// Create a dummy token log to fake how many tokens we've received
	for i := 0; i < 20; i++ {
		c.TokenLog = append(c.TokenLog, ei.TokenUnitLog{})
	}

	determineDynamicTokens(c)
}

func TestDynamicTokens(t *testing.T) {

	dt := createDynamicTokenData(50)

	boostDur, crDur := getBoostTimeSeconds(dt, 6)
	if boostDur <= 0 || crDur <= 0 {
		t.Errorf("getBoostTimeSeconds() = (%v, %v), want > 0", boostDur, crDur)
	}

	// Initially assign 6 token boosts to everyone,
	// In reverse order start calculating using 8 token boosts
	// stop when the 120 minute delivered eggs amount is less than the previous amount
	result := calculateDynamicTokens(dt, 4, 0.39, 0)

	// result should be 4 integers with the the last one being an 8
	if len(result) != 4 {
		t.Errorf("calculateDynamicTokens() = %v, want %v", len(result), 4)
	}

	if result[0] != 6 {
		t.Errorf("calculateDynamicTokens() = %v, want %v", result[0], 6)
	}

	if result[1] != 6 {
		t.Errorf("calculateDynamicTokens() = %v, want %v", result[1], 6)
	}

	if result[2] != 6 {

		t.Errorf("calculateDynamicTokens() = %v, want %v", result[2], 6)
	}

	if result[3] != 8 {

		t.Errorf("calculateDynamicTokens() = %v, want %v", result[3], 8)
	}

}

func TestGetExpectedBoostIcons(t *testing.T) {
	tests := []struct {
		tokens       int
		wantContains []string
	}{
		{0, []string{"b_tach10x4h", "(4h)"}},
		{1, []string{"b_boost2x30m", "(30m)", "b_tach10x4h", "(4h)"}},
		{2, []string{"b_tach100x10m", "(10m)", "b_tach10x4h", "(4h)"}},
		{3, []string{"b_tach100x10m", "(10m)", "b_boost2x30m", "(30m)", "b_tach10x4h", "(4h)"}},
		{4, []string{"b_tach1000x10m", "(10m)", "b_tach10x4h", "(4h)"}},
		{5, []string{"b_tach1000x10m", "(10m)", "b_boost2x30m", "(30m)", "b_tach10x4h", "(4h)"}},
		{6, []string{"b_tach1000x10m", "(10m)", "b_boost2x30m", "(30m)", "b_tach10x4h", "(4h)"}},
		{7, []string{"b_tach1000x10m", "(10m)", "b_boost2x30m", "(30m)", "b_tach10x4h", "(4h)"}},
		{8, []string{"b_tach1000x10m", "(10m)", "b_boost10x10m", "(10m)", "b_tach10x4h", "(4h)"}},
		{9, []string{"b_tach1000x10m", "(10m)", "b_boost10x10m", "b_boost2x30m", "(30m)", "b_tach10x4h", "(4h)"}},
		{10, []string{"b_tach1000x10m", "(10m)", "b_boost10x10m", "b_boost2x30m", "(30m)", "b_tach10x4h", "(4h)"}},
		{11, []string{"b_tach1000x10m", "(10m)", "b_boost10x10m", "b_boost2x30m", "(30m)"}},
		{12, []string{"b_tach1000x10m", "(10m)", "b_boost50x10m", "(10m)", "b_tach10x4h", "(4h)"}},
	}

	for _, tc := range tests {
		got := getExpectedBoostIcons(tc.tokens)
		for _, sub := range tc.wantContains {
			if !strings.Contains(got, sub) {
				t.Errorf("getExpectedBoostIcons(%d) = %q, missing %q", tc.tokens, got, sub)
			}
		}
		if tc.tokens >= 4 {
			gotLong := getExpectedBoostIcons(tc.tokens, 11*time.Minute)
			if !strings.Contains(gotLong, "b_tach1000x1h") || !strings.Contains(gotLong, "(1h)") {
				t.Errorf("getExpectedBoostIcons(%d, 11m) = %q, expected b_tach1000x1h (1h)", tc.tokens, gotLong)
			}
			if strings.Contains(gotLong, "b_tach1000x10m") {
				t.Errorf("getExpectedBoostIcons(%d, 11m) = %q, should not contain b_tach1000x10m", tc.tokens, gotLong)
			}
		}
	}
}

func TestCalculateBoostSchedule_TruckChecksAndOfflineMinimum(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)

	contract := &Contract{
		ContractID: "test-sched-contract",
		CoopSize:   4,
		PlayStyle:  ContractPlaystyleFastrun,
	}

	// 4-token boost takes > 3m40s to reach CR population, triggering truck checks
	booster4 := &Booster{
		UserID:       "100000000000000001",
		TokensWanted: 4,
		TECount:      20,
	}
	sched4 := calculateBoostSchedule(contract, booster4, now)

	if sched4.CRDuration != sched4.PureCRDuration {
		t.Errorf("expected CRDuration=%v (pure offline boost time), got %v", sched4.PureCRDuration, sched4.CRDuration)
	}
	if sched4.PostCROfflineDuration < time.Minute {
		t.Errorf("expected PostCROfflineDuration >= 1m, got %v", sched4.PostCROfflineDuration)
	}
	if sched4.TotalBoostDuration != sched4.CRDuration+sched4.PostCROfflineDuration {
		t.Errorf("expected TotalBoostDuration=%v, got %v", sched4.CRDuration+sched4.PostCROfflineDuration, sched4.TotalBoostDuration)
	}
	if sched4.TotalBoostDuration > 10*time.Minute && !strings.Contains(sched4.BoostIcons, "b_tach1000x1h") {
		t.Errorf("expected >10m 4-token boost (%v) to select b_tach1000x1h, got %q", sched4.TotalBoostDuration, sched4.BoostIcons)
	}

	// High-token boost in a large coop where CRs + 1m offline exceed 30% of maxPop:
	// PostCROfflineDuration must still be at least 1 minute and CRRequestPopulation adjusted down
	largeCoop := &Contract{
		ContractID: "test-sched-large",
		CoopSize:   10,
		PlayStyle:  ContractPlaystyleLeaderboard,
	}
	booster8 := &Booster{
		UserID:       "100000000000000002",
		TokensWanted: 8,
		TECount:      50,
	}
	sched8 := calculateBoostSchedule(largeCoop, booster8, now)
	if sched8.PostCROfflineDuration < time.Minute {
		t.Errorf("expected PostCROfflineDuration >= 1m in large coop, got %v", sched8.PostCROfflineDuration)
	}
	// Verify that CRRequestPopulation accounts for the 1 minute of offline chickens gained after requesting CR
	populationForCR := sched8.MaxShippingPopulation * (DefaultLeggyChickenRunPercent / 100.0)
	crFromCoop := populationForCR * 0.05 * 9.0
	oneMinOfflineChickens := sched8.OfflineIHRPerMin * 1.0
	wantCRPop := sched8.MaxShippingPopulation - crFromCoop - oneMinOfflineChickens
	if sched8.CRRequestPopulation > populationForCR {
		t.Errorf("expected CRRequestPopulation <= %v, got %v", populationForCR, sched8.CRRequestPopulation)
	}
	if diff := sched8.CRRequestPopulation - wantCRPop; diff < -1.0 || diff > 1.0 {
		t.Errorf("expected CRRequestPopulation=%v (accounting for 1m offline chickens), got %v", wantCRPop, sched8.CRRequestPopulation)
	}

	formatted := formatBoostSchedule(largeCoop, booster8, sched8)
	for _, expected := range []string{
		"Boost Schedule",
		"Total Boost Time:",
		"Request Chicken Runs",
		"Boosts:",
		"Post-Boost Delivery Set:",
		"Projected Rates:",
		"Delivery:",
		"LR:",
		"SR:",
		"b_tach1000x10m",
		"b_boost10x10m",
		"Reach CR Population",
		"Offline to Max Shipping",
	} {
		if !strings.Contains(formatted, expected) {
			t.Errorf("formatBoostSchedule output missing %q:\n%s", expected, formatted)
		}
	}
	if sched8.TachyonStones+sched8.QuantumStones != 10 {
		t.Errorf("expected 10 total delivery stones for default leggy set, got %d T + %d Q", sched8.TachyonStones, sched8.QuantumStones)
	}
	if sched8.DeliveryRate <= 0 || sched8.LayRate <= 0 || sched8.ShipRate <= 0 {
		t.Errorf("expected positive projected rates, got Delivery=%v, LR=%v, SR=%v", sched8.DeliveryRate, sched8.LayRate, sched8.ShipRate)
	}
}

func TestCalculateBoostSchedule_UsesKnownArtifacts(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	contract := &Contract{
		ContractID: "test-sched-artifacts",
		CoopSize:   4,
		PlayStyle:  ContractPlaystyleFastrun,
	}

	boosterLeggy := &Booster{
		UserID:       "100000000000000003",
		TokensWanted: 6,
		ArtifactSet: ArtifactSet{
			Artifacts: []ei.Artifact{
				{Type: "Deflector", Quality: "T4L", DeflBuff: 1.20, Stones: 2},
				{Type: "Metronome", Quality: "T4L", LayBuff: 1.35, Stones: 3},
				{Type: "Compass", Quality: "T4L", ShipBuff: 1.50, Stones: 2},
				{Type: "Gusset", Quality: "T4L", LayBuff: 1.25, Stones: 3},
				{Type: "Chalice", Quality: "T4L", Stones: 3},
				{Type: "Monocle", Quality: "T4L", Stones: 3},
				{Type: "SIAB", Quality: "T4L", Stones: 2},
			},
		},
	}

	boosterLower := &Booster{
		UserID:       "100000000000000004",
		TokensWanted: 6,
		ArtifactSet: ArtifactSet{
			Artifacts: []ei.Artifact{
				{Type: "Deflector", Quality: "T3C", DeflBuff: 1.12, Stones: 0},
				{Type: "Metronome", Quality: "T3C", LayBuff: 1.10, Stones: 0},
				{Type: "Compass", Quality: "T3C", ShipBuff: 1.20, Stones: 0},
				{Type: "Gusset", Quality: "T2E", LayBuff: 1.12, Stones: 0},
				{Type: "Chalice", Quality: "T2C", Stones: 0},
				{Type: "Monocle", Quality: "T2C", Stones: 0},
			},
		},
	}

	schedLeggy := calculateBoostSchedule(contract, boosterLeggy, now)
	schedLower := calculateBoostSchedule(contract, boosterLower, now)

	if schedLeggy.OfflineIHRPerMin <= schedLower.OfflineIHRPerMin {
		t.Errorf("expected leggy IHR (%v) > lower artifact IHR (%v)", schedLeggy.OfflineIHRPerMin, schedLower.OfflineIHRPerMin)
	}
	if schedLower.TotalBoostDuration <= schedLeggy.TotalBoostDuration {
		t.Errorf("expected lower artifacts to take longer (%v) than leggy artifacts (%v)", schedLower.TotalBoostDuration, schedLeggy.TotalBoostDuration)
	}
	if schedLeggy.DeflectorIsActual {
		t.Errorf("expected DeflectorIsActual=false when other farmers' deflectors are unknown")
	}
	if schedLeggy.DeflectorPercent != 60 {
		t.Errorf("expected estimated DeflectorPercent=60 for 4-player coop, got %v", schedLeggy.DeflectorPercent)
	}
	estFormatted := formatBoostSchedule(contract, boosterLeggy, schedLeggy)
	if !strings.Contains(estFormatted, "`60%` (estimated)") {
		t.Errorf("expected `60%%` (estimated) in formatted output, got:\n%s", estFormatted)
	}

	// Now populate known deflectors for all 3 other farmers in a 4-player coop (20% + 19% + 15% = 54%)
	contractWithDefl := &Contract{
		ContractID: "test-sched-actual-defl",
		CoopSize:   4,
		PlayStyle:  ContractPlaystyleFastrun,
		Boosters: map[string]*Booster{
			boosterLeggy.UserID: boosterLeggy,
			"100000000000000005": {
				UserID: "100000000000000005",
				ArtifactSet: ArtifactSet{
					Artifacts: []ei.Artifact{{Type: "Deflector", Quality: "T4L", DeflBuff: 1.20}},
				},
			},
			"100000000000000006": {
				UserID: "100000000000000006",
				ArtifactSet: ArtifactSet{
					Artifacts: []ei.Artifact{{Type: "Deflector", Quality: "T4E", DeflBuff: 1.19}},
				},
			},
			"100000000000000007": {
				UserID: "100000000000000007",
				ArtifactSet: ArtifactSet{
					Artifacts: []ei.Artifact{{Type: "Deflector", Quality: "T4C", DeflBuff: 1.15}},
				},
			},
		},
	}
	schedActual := calculateBoostSchedule(contractWithDefl, boosterLeggy, now)
	if !schedActual.DeflectorIsActual {
		t.Errorf("expected DeflectorIsActual=true when all other farmers have known deflectors")
	}
	if schedActual.DeflectorPercent != 54 {
		t.Errorf("expected actual DeflectorPercent=54 (20+19+15), got %v", schedActual.DeflectorPercent)
	}
	actFormatted := formatBoostSchedule(contractWithDefl, boosterLeggy, schedActual)
	if !strings.Contains(actFormatted, "`54%` (actual)") {
		t.Errorf("expected `54%%` (actual) in formatted output, got:\n%s", actFormatted)
	}
	if strings.Contains(actFormatted, "Post-Boost Delivery SIAB Set:") {
		t.Errorf("did not expect SIAB set when CxpMaxSiab is not greater than CxpMax, got:\n%s", actFormatted)
	}

	// Contract where Leaderboard max score with SIAB is greater than without SIAB
	if ei.EggIncContractsAll == nil {
		ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	}
	siabContractID := "test-sched-siab-lb"
	ei.EggIncContractsAll[siabContractID] = ei.EggIncContract{
		ID:         siabContractID,
		CxpMax:     100000,
		CxpMaxSiab: 105000,
	}
	defer delete(ei.EggIncContractsAll, siabContractID)

	contractWithSIAB := &Contract{
		ContractID: siabContractID,
		CoopSize:   4,
		PlayStyle:  ContractPlaystyleLeaderboard,
		Boosters:   contractWithDefl.Boosters,
	}
	schedSIAB := calculateBoostSchedule(contractWithSIAB, boosterLeggy, now)
	if !schedSIAB.ShowSIABSet {
		t.Fatalf("expected ShowSIABSet=true when CxpMaxSiab > CxpMax")
	}
	if !strings.Contains(schedSIAB.SIABDeliveryArtifacts, "SIAB_T4L") || strings.Contains(schedSIAB.SIABDeliveryArtifacts, "GUSSET_") {
		t.Errorf("expected SIABDeliveryArtifacts to use SIAB_T4L instead of Gusset, got %q", schedSIAB.SIABDeliveryArtifacts)
	}
	if schedSIAB.SIABTachyonStones+schedSIAB.SIABQuantumStones != 9 {
		t.Errorf("expected 9 total SIAB delivery stones (2+3+2+2) for boosterLeggy, got %d T + %d Q",
			schedSIAB.SIABTachyonStones, schedSIAB.SIABQuantumStones)
	}
	siabFormatted := formatBoostSchedule(contractWithSIAB, boosterLeggy, schedSIAB)
	for _, want := range []string{
		"Post-Boost Delivery SIAB Set:",
		"Projected SIAB Rates:",
		"SIAB_T4L",
	} {
		if !strings.Contains(siabFormatted, want) {
			t.Errorf("expected %q in SIAB formatted output, got:\n%s", want, siabFormatted)
		}
	}
}

func TestBoostSchedule_SIABVsGussetSwap(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	testUID := "100000000000000099"

	// Booster has SIAB equipped (from boosting/IHR) and a T4E Gusset saved in farmerstate
	farmerstate.SetMiscSettingString(testUID, "guss", "T4E")
	farmerstate.SetMiscSettingString(testUID, "siab", "T4L")

	boosterWithSIAB := &Booster{
		UserID:       testUID,
		TokensWanted: 6,
		ArtifactSet: ArtifactSet{
			Artifacts: []ei.Artifact{
				{Type: "Deflector", Quality: "T4L", DeflBuff: 1.20, Stones: 2},
				{Type: "Metronome", Quality: "T4L", LayBuff: 1.35, Stones: 3},
				{Type: "Compass", Quality: "T4L", ShipBuff: 1.50, Stones: 2},
				{Type: "SIAB", Quality: "T4L", Stones: 2},
			},
		},
	}

	// 1. Non-SIAB run contract: estimate should assume SIAB is swapped with Gusset
	nonSIABContractID := "test-sched-nonsiab"
	ei.EggIncContractsAll[nonSIABContractID] = ei.EggIncContract{
		ID:         nonSIABContractID,
		CxpMax:     100000,
		CxpMaxSiab: 95000, // CxpMaxSiab < CxpMax -> Not a SIAB run
	}
	defer delete(ei.EggIncContractsAll, nonSIABContractID)

	contractNonSIAB := &Contract{
		ContractID: nonSIABContractID,
		CoopSize:   4,
		PlayStyle:  ContractPlaystyleLeaderboard,
		Boosters: map[string]*Booster{
			testUID: boosterWithSIAB,
		},
	}

	schedNonSIAB := calculateBoostSchedule(contractNonSIAB, boosterWithSIAB, now)
	if schedNonSIAB.IsSIABRun {
		t.Errorf("expected IsSIABRun=false on non-SIAB contract")
	}
	// Delivery set should use the swapped Gusset (T4E Gusset from farmerstate, 2 stones)
	if !strings.Contains(schedNonSIAB.DeliveryArtifacts, "GUSSET_T4E") {
		t.Errorf("expected delivery artifacts to swap SIAB for GUSSET_T4E, got %q", schedNonSIAB.DeliveryArtifacts)
	}
	if strings.Contains(schedNonSIAB.DeliveryArtifacts, "SIAB_") {
		t.Errorf("expected delivery artifacts NOT to contain SIAB on non-SIAB run, got %q", schedNonSIAB.DeliveryArtifacts)
	}
	// Total stones: 2 (defl) + 3 (metr) + 2 (comp) + 2 (guss T4E) = 9 stones
	if schedNonSIAB.TachyonStones+schedNonSIAB.QuantumStones != 9 {
		t.Errorf("expected 9 total stones with swapped Gusset, got %d T + %d Q", schedNonSIAB.TachyonStones, schedNonSIAB.QuantumStones)
	}
	nonSIABMsg := formatBoostSchedule(contractNonSIAB, boosterWithSIAB, schedNonSIAB)
	if !strings.Contains(nonSIABMsg, "Post-Boost Delivery Set:") || strings.Contains(nonSIABMsg, "Post-Boost Delivery SIAB Set:") {
		t.Errorf("expected standard Post-Boost Delivery Set label on non-SIAB run, got:\n%s", nonSIABMsg)
	}

	// 2. SIAB run contract: estimate should assume SIAB remains in place (no gusset)
	siabContractID := "test-sched-is-siab"
	ei.EggIncContractsAll[siabContractID] = ei.EggIncContract{
		ID:         siabContractID,
		CxpMax:     100000,
		CxpMaxSiab: 108000, // CxpMaxSiab > CxpMax -> SIAB run!
	}
	defer delete(ei.EggIncContractsAll, siabContractID)

	contractSIAB := &Contract{
		ContractID: siabContractID,
		CoopSize:   4,
		PlayStyle:  ContractPlaystyleLeaderboard,
		Boosters: map[string]*Booster{
			testUID: boosterWithSIAB,
		},
	}

	schedSIAB := calculateBoostSchedule(contractSIAB, boosterWithSIAB, now)
	if schedSIAB.MaxShippingPopulation >= schedNonSIAB.MaxShippingPopulation {
		t.Errorf("expected SIAB run to have lower max shipping population (%v) than Gusset run (%v)",
			schedSIAB.MaxShippingPopulation, schedNonSIAB.MaxShippingPopulation)
	}
	if !schedSIAB.IsSIABRun {
		t.Errorf("expected IsSIABRun=true on SIAB contract")
	}
	// Delivery set should keep SIAB in place (SIAB_T4L, 2 stones)
	if !strings.Contains(schedSIAB.DeliveryArtifacts, "SIAB_T4L") {
		t.Errorf("expected delivery artifacts to keep SIAB_T4L in place, got %q", schedSIAB.DeliveryArtifacts)
	}
	if strings.Contains(schedSIAB.DeliveryArtifacts, "GUSSET_") {
		t.Errorf("expected delivery artifacts NOT to contain Gusset on SIAB run, got %q", schedSIAB.DeliveryArtifacts)
	}
	// Max shipping population should reflect base hab capacity without gusset
	if schedSIAB.MaxShippingPopulation > 14.2e9 {
		t.Errorf("expected MaxShippingPopulation to be base habs without gusset (~14.175B), got %v", schedSIAB.MaxShippingPopulation)
	}
	siabMsg := formatBoostSchedule(contractSIAB, boosterWithSIAB, schedSIAB)
	if !strings.Contains(siabMsg, "Post-Boost Delivery SIAB Set:") {
		t.Errorf("expected Post-Boost Delivery SIAB Set label on SIAB run, got:\n%s", siabMsg)
	}

	// 3. Helper on SIAB run contract: Helper will likely never be using a SIAB in their delivery artifact set
	helperUID := "100000000000000097"
	farmerstate.SetMiscSettingString(helperUID, "guss", "T4E")
	farmerstate.SetMiscSettingString(helperUID, "siab", "T4L")
	helperBooster := &Booster{
		UserID:       helperUID,
		IsHelper:     true,
		TokensWanted: 6,
		ArtifactSet: ArtifactSet{
			Artifacts: []ei.Artifact{
				{Type: "Deflector", Quality: "T4L", DeflBuff: 1.20, Stones: 2},
				{Type: "Metronome", Quality: "T4L", LayBuff: 1.35, Stones: 3},
				{Type: "Compass", Quality: "T4L", ShipBuff: 1.50, Stones: 2},
				{Type: "SIAB", Quality: "T4L", Stones: 2},
			},
		},
	}
	contractSIAB.Boosters[helperUID] = helperBooster

	schedHelper := calculateBoostSchedule(contractSIAB, helperBooster, now)
	if schedHelper.IsSIABRun {
		t.Errorf("expected IsSIABRun=false for Helper on SIAB contract")
	}
	if !schedHelper.ShowSIABSet {
		t.Errorf("expected ShowSIABSet=true on SIAB contract even for Helper")
	}
	if !strings.Contains(schedHelper.DeliveryArtifacts, "GUSSET_T4E") {
		t.Errorf("expected Helper delivery artifacts to swap SIAB for GUSSET_T4E, got %q", schedHelper.DeliveryArtifacts)
	}
	if strings.Contains(schedHelper.DeliveryArtifacts, "SIAB_") {
		t.Errorf("expected Helper delivery artifacts NOT to contain SIAB, got %q", schedHelper.DeliveryArtifacts)
	}
	helperMsg := formatBoostSchedule(contractSIAB, helperBooster, schedHelper)
	if !strings.Contains(helperMsg, "Post-Boost Delivery Set:") || strings.Contains(helperMsg, "Post-Boost Delivery SIAB Set:") {
		t.Errorf("expected standard Post-Boost Delivery Set label for Helper, got:\n%s", helperMsg)
	}
}

func TestBoostSchedule_PartiallySlottedArtifacts(t *testing.T) {
	now := time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)
	testUID := "100000000000000098"

	// Contributor equipped with:
	// - T4R Deflector (1 stone)
	// - T4L Metronome (3 stones)
	// - T4L Compass with only 2 stones slotted (out of 3 possible)
	// - T4L Gusset (3 stones)
	// Total stone slots available to use: 1 + 3 + 2 + 3 = 9 stones!
	contrib := &ei.ContractCoopStatusResponse_ContributionInfo{
		UserName: proto.String("DummyUser"),
		FarmInfo: &ei.PlayerFarmInfo{
			EquippedArtifacts: []*ei.CompleteArtifact{
				{
					Spec: &ei.ArtifactSpec{
						Name:   ei.ArtifactSpec_TACHYON_DEFLECTOR.Enum(),
						Level:  ei.ArtifactSpec_GREATER.Enum(),
						Rarity: ei.ArtifactSpec_RARE.Enum(),
					},
					Stones: []*ei.ArtifactSpec{
						{Name: ei.ArtifactSpec_QUANTUM_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
					},
				},
				{
					Spec: &ei.ArtifactSpec{
						Name:   ei.ArtifactSpec_QUANTUM_METRONOME.Enum(),
						Level:  ei.ArtifactSpec_GREATER.Enum(),
						Rarity: ei.ArtifactSpec_LEGENDARY.Enum(),
					},
					Stones: []*ei.ArtifactSpec{
						{Name: ei.ArtifactSpec_TACHYON_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
						{Name: ei.ArtifactSpec_TACHYON_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
						{Name: ei.ArtifactSpec_TACHYON_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
					},
				},
				{
					Spec: &ei.ArtifactSpec{
						Name:   ei.ArtifactSpec_INTERSTELLAR_COMPASS.Enum(),
						Level:  ei.ArtifactSpec_GREATER.Enum(),
						Rarity: ei.ArtifactSpec_LEGENDARY.Enum(),
					},
					Stones: []*ei.ArtifactSpec{
						{Name: ei.ArtifactSpec_TACHYON_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
						{Name: ei.ArtifactSpec_TACHYON_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
					},
				},
				{
					Spec: &ei.ArtifactSpec{
						Name:   ei.ArtifactSpec_ORNATE_GUSSET.Enum(),
						Level:  ei.ArtifactSpec_GREATER.Enum(),
						Rarity: ei.ArtifactSpec_LEGENDARY.Enum(),
					},
					Stones: []*ei.ArtifactSpec{
						{Name: ei.ArtifactSpec_QUANTUM_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
						{Name: ei.ArtifactSpec_QUANTUM_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
						{Name: ei.ArtifactSpec_QUANTUM_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
					},
				},
			},
		},
	}

	extracted := extractContributorArtifacts(contrib)
	var compArt *ei.Artifact
	for i := range extracted {
		if extracted[i].Type == "Compass" {
			compArt = &extracted[i]
			break
		}
	}
	if compArt == nil {
		t.Fatalf("expected Compass artifact extracted")
	}
	if compArt.Stones != 2 {
		t.Errorf("expected Compass to have 2 slotted stones, got %d", compArt.Stones)
	}

	booster := &Booster{
		UserID:       testUID,
		TokensWanted: 5,
		ArtifactSet: ArtifactSet{
			Artifacts: extracted,
		},
	}

	contractID := "test-sched-partial-slots"
	ei.EggIncContractsAll[contractID] = ei.EggIncContract{
		ID:          contractID,
		CxpMax:      100000,
		CxpMaxSiab:  90000,
		MaxCoopSize: 5,
	}
	defer delete(ei.EggIncContractsAll, contractID)

	contract := &Contract{
		ContractID: contractID,
		CoopSize:   5,
		PlayStyle:  ContractPlaystyleFastrun,
		Boosters: map[string]*Booster{
			testUID: booster,
		},
	}

	sched := calculateBoostSchedule(contract, booster, now)
	totalStones := sched.TachyonStones + sched.QuantumStones
	if totalStones != 9 {
		t.Errorf("expected schedule to pick exactly 9 stone slots to use, got %d (%d T + %d Q)",
			totalStones, sched.TachyonStones, sched.QuantumStones)
	}

	msg := formatBoostSchedule(contract, booster, sched)
	if !strings.Contains(strings.ToLower(msg), "defl_t4r") || !strings.Contains(strings.ToLower(msg), "comp_t4l") {
		t.Errorf("expected delivery artifacts icon sequence, got:\n%s", msg)
	}
}

func TestUpdateCoopDeflectorsFromStatus(t *testing.T) {
	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	hash := "test-coop-status-deflectors"
	chanID := "200000000000000022"
	listMsgID := "300000000000000022"
	contract := setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleFastrun)
	contract.CoopSize = 3
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, hash)
		ContractsMutex.Unlock()
	}()

	origFetch := fetchCoopStatusForDeflectors
	defer func() {
		fetchCoopStatusForDeflectors = origFetch
	}()

	deflName := ei.ArtifactSpec_TACHYON_DEFLECTOR
	lvlT4 := ei.ArtifactSpec_GREATER
	rarLeg := ei.ArtifactSpec_LEGENDARY
	rarEpic := ei.ArtifactSpec_EPIC
	buffT4C := 1.15

	pA := "PlayerA"
	pB := "PlayerB"
	pC := "PlayerC"

	fetchCoopStatusForDeflectors = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, error) {
		return &ei.ContractCoopStatusResponse{
			Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
				{
					UserName: &pA,
					FarmInfo: &ei.PlayerFarmInfo{
						EquippedArtifacts: []*ei.CompleteArtifact{
							{
								Spec: &ei.ArtifactSpec{
									Name:   &deflName,
									Level:  &lvlT4,
									Rarity: &rarLeg,
								},
							},
						},
					},
				},
				{
					UserName: &pB,
					FarmInfo: &ei.PlayerFarmInfo{
						EquippedArtifacts: []*ei.CompleteArtifact{
							{
								Spec: &ei.ArtifactSpec{
									Name:   &deflName,
									Level:  &lvlT4,
									Rarity: &rarEpic,
								},
							},
						},
					},
				},
				{
					UserName: &pC,
					BuffHistory: []*ei.CoopBuffState{
						{
							EggLayingRate: &buffT4C,
						},
					},
				},
			},
		}, nil
	}

	updateCoopDeflectorsFromStatus(contract)

	// PlayerB (2nd booster) should see PlayerA (20%) + PlayerC (15%) = 35% actual deflector bonus
	userB := "400000000000000012"
	schedB := calculateBoostSchedule(contract, contract.Boosters[userB], now)
	if !schedB.DeflectorIsActual {
		t.Errorf("expected DeflectorIsActual=true after coop_status update")
	}
	if schedB.DeflectorPercent != 35 {
		t.Errorf("expected DeflectorPercent=35 (20%% + 15%%), got %v", schedB.DeflectorPercent)
	}

	// Development scenario: coop does not exist in-game (COOP_NOT_FOUND) -> fall back to guessing
	devHash := "test-dev-no-coop"
	devContract := setupBoostReactionTestContract(devHash, chanID, listMsgID, ContractPlaystyleFastrun)
	devContract.CoopSize = 4
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, devHash)
		ContractsMutex.Unlock()
	}()

	noCoopStatus := ei.ContractCoopStatusResponse_COOP_NOT_FOUND
	fetchCoopStatusForDeflectors = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, error) {
		return &ei.ContractCoopStatusResponse{
			ResponseStatus: &noCoopStatus,
		}, nil
	}

	updateCoopDeflectorsFromStatus(devContract)

	schedDev := calculateBoostSchedule(devContract, devContract.Boosters[userB], now)
	if schedDev.DeflectorIsActual {
		t.Errorf("expected DeflectorIsActual=false when coop_status returns COOP_NOT_FOUND")
	}
	if schedDev.DeflectorPercent != 60 {
		t.Errorf("expected estimated DeflectorPercent=60 (3 * 20%%) when no in-game coop exists, got %v", schedDev.DeflectorPercent)
	}
}

func setupBoostReactionTestContract(hash, chanID, listMsgID string, playStyle int) *Contract {
	userA := "400000000000000011"
	userB := "400000000000000012"
	userC := "400000000000000013"
	coordID := "400000000000000099"

	c := &Contract{
		ContractHash: hash,
		ContractID:   "test-boost-sched",
		CoopID:       "test-coop",
		CoopSize:     4,
		State:        ContractStateFastrun,
		PlayStyle:    playStyle,
		CreatorID:    []string{coordID},
		Location: []*LocationData{
			{
				GuildID:    "100000000000000001",
				ChannelID:  chanID,
				ListMsgID:  listMsgID,
				MessageIDs: []string{listMsgID},
			},
		},
		Boosters: map[string]*Booster{
			userA: {
				UserID:       userA,
				Name:         "PlayerA",
				Nick:         "PlayerA",
				Mention:      "<@" + userA + ">",
				BoostState:   BoostStateTokenTime,
				TokensWanted: 6,
				TECount:      40,
				StartTime:    time.Now().Add(-2 * time.Minute),
			},
			userB: {
				UserID:       userB,
				Name:         "PlayerB",
				Nick:         "PlayerB",
				Mention:      "<@" + userB + ">",
				BoostState:   BoostStateUnboosted,
				TokensWanted: 8,
				TECount:      50,
			},
			userC: {
				UserID:       userC,
				Name:         "PlayerC",
				Nick:         "PlayerC",
				Mention:      "<@" + userC + ">",
				BoostState:   BoostStateUnboosted,
				TokensWanted: 6,
				TECount:      30,
			},
		},
		Order:                []string{userA, userB, userC},
		BoostPosition:        0,
		CurrentBoosterUserID: userA,
	}

	ContractsMutex.Lock()
	Contracts[hash] = c
	ContractsMutex.Unlock()
	return c
}

func TestBoostSchedule_RocketAndFireReactions(t *testing.T) {
	guildID := "100000000000000001"
	chanID := "200000000000000011"
	listMsgID := "300000000000000011"
	userA := "400000000000000011"
	userB := "400000000000000012"
	coordID := "400000000000000099"

	t.Run("fire emoji reaction sends boost schedule DM for current active booster", func(t *testing.T) {
		hash := "test-fire-emoji-reaction"
		contract := setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleFastrun)
		defer func() {
			ContractsMutex.Lock()
			delete(Contracts, hash)
			ContractsMutex.Unlock()
		}()

		client := dctest.New()
		rxEvent := dctest.ReactionEvent(guildID, chanID, listMsgID, coordID, "🔥")
		ReactionAdd(client, rxEvent)

		dmCalls := client.CallsTo("CreateUserChannel")
		if len(dmCalls) == 0 || dmCalls[0].Args[0] != coordID {
			t.Fatalf("expected CreateUserChannel for %s, got %v", coordID, dmCalls)
		}
		if len(client.SentMessages) == 0 {
			t.Fatalf("expected SendMessage to be called for 🔥 DM")
		}
		lastMsg := client.SentMessages[len(client.SentMessages)-1]
		if !strings.Contains(lastMsg.Content, "Boost Schedule for <@"+userA+">") {
			t.Errorf("expected schedule for active booster %s, got:\n%s", userA, lastMsg.Content)
		}
		// Active booster must not be advanced by 🔥
		if contract.Boosters[userA].BoostState != BoostStateTokenTime {
			t.Errorf("expected userA to remain in BoostStateTokenTime after 🔥 reaction")
		}
	})

	t.Run("fastrun active booster rocket button sends ephemeral schedule and updates on coop_status response", func(t *testing.T) {
		hash := "test-fastrun-rocket-update"
		contract := setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleFastrun)
		defer func() {
			ContractsMutex.Lock()
			delete(Contracts, hash)
			ContractsMutex.Unlock()
		}()

		origFetch := fetchCoopStatusForDeflectors
		defer func() {
			fetchCoopStatusForDeflectors = origFetch
		}()
		// Disable automatic fetch during initial click so we can verify initial estimated followup then coop_status update
		fetchCoopStatusForDeflectors = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, error) {
			return nil, nil
		}

		client := dctest.New()
		ev := dctest.ComponentButtonEventFull(guildID, chanID, listMsgID, userA, "rc_#boost#"+hash)
		HandleContractReactions(client, ev)

		if ev.LastFollowup == nil || !ev.LastFollowup.Ephemeral {
			t.Fatalf("expected ephemeral followup for active booster in fastrun contract, got %+v", ev.LastFollowup)
		}
		if !strings.Contains(ev.LastFollowup.Content, "Boost Schedule for <@"+userA+">") {
			t.Errorf("expected Boost Schedule for %s, got:\n%s", userA, ev.LastFollowup.Content)
		}
		if !strings.Contains(ev.LastFollowup.Content, "**Boosts:**") || !strings.Contains(ev.LastFollowup.Content, "Checking coop API in 1m") {
			t.Errorf("expected initial boost prompt with boosts to use and 1m check notice, got:\n%s", ev.LastFollowup.Content)
		}

		// Now simulate a coop_status API response arriving while userA is within their boost time
		okStatus := ei.ContractCoopStatusResponse_NO_ERROR
		deflName := ei.ArtifactSpec_TACHYON_DEFLECTOR
		lvlT4 := ei.ArtifactSpec_GREATER
		rarLeg := ei.ArtifactSpec_LEGENDARY
		rarEpic := ei.ArtifactSpec_EPIC
		pA := "PlayerA"
		pB := "PlayerB"
		pC := "PlayerC"
		pD := "PlayerD"
		boostTachOrange := "tachyon_prism_orange"
		boostBeaconBlue := "boost_beacon_blue"
		boostTachPurple := "tachyon_prism_purple"
		remSec := 540.0
		popA := 2_000_000_000.0
		contract.Boosters["400000000000000014"] = &Booster{
			UserID: "400000000000000014",
			Name:   pD,
			Nick:   pD,
		}
		contract.Order = append(contract.Order, "400000000000000014")

		coopStatus := &ei.ContractCoopStatusResponse{
			ResponseStatus: &okStatus,
			Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
				{
					UserName: &pA,
					ProductionParams: &ei.FarmProductionParams{
						FarmPopulation: &popA,
					},
					FarmInfo: &ei.PlayerFarmInfo{
						ActiveBoosts: []*ei.Backup_ActiveBoost{
							{BoostId: &boostTachOrange, TimeRemaining: &remSec},
							{BoostId: &boostBeaconBlue, TimeRemaining: &remSec},
							{BoostId: &boostBeaconBlue, TimeRemaining: &remSec},
							{BoostId: &boostTachPurple, TimeRemaining: &remSec},
							{BoostId: &boostTachPurple, TimeRemaining: &remSec},
						},
					},
				},
				{
					UserName: &pB,
					FarmInfo: &ei.PlayerFarmInfo{
						EquippedArtifacts: []*ei.CompleteArtifact{
							{Spec: &ei.ArtifactSpec{Name: &deflName, Level: &lvlT4, Rarity: &rarLeg}},
						},
					},
				},
				{
					UserName: &pC,
					FarmInfo: &ei.PlayerFarmInfo{
						EquippedArtifacts: []*ei.CompleteArtifact{
							{Spec: &ei.ArtifactSpec{Name: &deflName, Level: &lvlT4, Rarity: &rarEpic}},
						},
					},
				},
				{
					UserName: &pD,
					FarmInfo: &ei.PlayerFarmInfo{
						EquippedArtifacts: []*ei.CompleteArtifact{
							{Spec: &ei.ArtifactSpec{Name: &deflName, Level: &lvlT4, Rarity: &rarEpic}},
						},
					},
				},
			},
		}

		if ei.OnCoopStatusCallback == nil {
			t.Fatalf("expected ei.OnCoopStatusCallback to be registered")
		}
		contract.LastAPIDuration = 345 * time.Millisecond
		ei.OnCoopStatusCallback(contract.ContractID, contract.CoopID, coopStatus)

		edits := client.CallsTo("EditFollowupMessage")
		if len(edits) == 0 {
			t.Fatalf("expected EditFollowupMessage to be called when coop_status arrives during boost time")
		}
		editedText := edits[len(edits)-1].Args[3]
		if !strings.Contains(editedText, "`58%` (actual)") {
			t.Errorf("expected edited ephemeral message to show 58%% (actual) deflector bonus, got:\n%s", editedText)
		}
		if !strings.Contains(editedText, "**Current Population:** `2B` (verified)") {
			t.Errorf("expected edited ephemeral message to show verified 2B current population, got:\n%s", editedText)
		}
		if !strings.Contains(editedText, "(verified)") || !strings.Contains(editedText, "b_tach1000x10m") {
			t.Errorf("expected edited ephemeral message to show verified active boosts, got:\n%s", editedText)
		}
		if !strings.Contains(editedText, "-# API request took 345ms") {
			t.Errorf("expected edited ephemeral message to include API request latency footnote, got:\n%s", editedText)
		}
	})

	t.Run("coordinator or voter pressing rocket does not receive schedule ephemeral", func(t *testing.T) {
		hash := "test-coord-and-vote-silent"
		_ = setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleLeaderboard)
		defer func() {
			ContractsMutex.Lock()
			delete(Contracts, hash)
			ContractsMutex.Unlock()
		}()

		client := dctest.New()
		// Voter userB clicks rocket
		evVote := dctest.ComponentButtonEventFull(guildID, chanID, listMsgID, userB, "rc_#boost#"+hash)
		HandleContractReactions(client, evVote)
		if evVote.LastFollowup != nil && evVote.LastFollowup.Content != "" {
			t.Errorf("expected voter rocket click not to send schedule content, got %q", evVote.LastFollowup.Content)
		}

		// Coordinator clicks rocket to advance active booster
		evCoord := dctest.ComponentButtonEventFull(guildID, chanID, listMsgID, coordID, "rc_#boost#"+hash)
		HandleContractReactions(client, evCoord)
		if evCoord.LastFollowup != nil && evCoord.LastFollowup.Content != "" {
			t.Errorf("expected coordinator rocket click not to send schedule content, got %q", evCoord.LastFollowup.Content)
		}
	})

	t.Run("active booster with DisableBoostSchedule toggled on does not receive schedule ephemeral", func(t *testing.T) {
		hash := "test-disable-boost-sched"
		contract := setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleFastrun)
		farmerstate.SetMiscSettingFlag(userA, "DisableBoostSchedule", true)
		defer farmerstate.SetMiscSettingFlag(userA, "DisableBoostSchedule", false)
		contract.Boosters[userA].DisableBoostSchedule = true
		defer func() {
			ContractsMutex.Lock()
			delete(Contracts, hash)
			ContractsMutex.Unlock()
		}()

		client := dctest.New()
		evBoost := dctest.ComponentButtonEventFull(guildID, chanID, listMsgID, userA, "rc_#boost#"+hash)
		HandleContractReactions(client, evBoost)
		if evBoost.LastFollowup != nil && evBoost.LastFollowup.Content != "" {
			t.Errorf("expected disabled boost schedule not to send schedule content, got %q", evBoost.LastFollowup.Content)
		}
	})

	t.Run("banker style contract suppresses ephemeral schedule response", func(t *testing.T) {
		hash := "test-banker-style-suppresses-sched"
		contract := setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleLeaderboard)
		contract.Style = ContractFlagBanker
		contract.Banker.BoostingSinkUserID = userA
		defer func() {
			ContractsMutex.Lock()
			delete(Contracts, hash)
			ContractsMutex.Unlock()
		}()

		client := dctest.New()
		ev := dctest.ComponentButtonEventFull(guildID, chanID, listMsgID, userA, "rc_#boost#"+hash)
		HandleContractReactions(client, ev)
		if ev.LastFollowup != nil && ev.LastFollowup.Content != "" {
			t.Errorf("expected banker style contract to suppress ephemeral schedule response, got %q", ev.LastFollowup.Content)
		}

		contract.State = ContractStateBanker
		evBag := dctest.ComponentButtonEventFull(guildID, chanID, listMsgID, userA, "rc_#bag#"+hash)
		HandleContractReactions(client, evBag)
		if evBag.LastFollowup != nil && evBag.LastFollowup.Content != "" {
			t.Errorf("expected banker bag click to suppress ephemeral schedule response, got %q", evBag.LastFollowup.Content)
		}
	})

	t.Run("aco cooperative active booster rocket button sends ephemeral schedule", func(t *testing.T) {
		hash := "test-aco-rocket-sched"
		_ = setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleACOCooperative)
		defer func() {
			ContractsMutex.Lock()
			delete(Contracts, hash)
			ContractsMutex.Unlock()
		}()

		client := dctest.New()
		evBoost := dctest.ComponentButtonEventFull(guildID, chanID, listMsgID, userA, "rc_#boost#"+hash)
		HandleContractReactions(client, evBoost)

		if evBoost.LastFollowup == nil || !strings.Contains(evBoost.LastFollowup.Content, "Boost Schedule for <@"+userA+">") {
			t.Fatalf("expected ephemeral schedule response on ACO contract rocket click, got %+v", evBoost.LastFollowup)
		}
	})
}

func TestBoostSchedule_PingPongForceSync(t *testing.T) {
	guildID := "100000000000000001"
	chanID := "200000000000000012"
	listMsgID := "300000000000000012"
	userA := "400000000000000011"

	t.Run("ping pong reaction triggers force sync only after updated schedule was sent", func(t *testing.T) {
		hash := "test-pingpong-force-sync"
		contract := setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleFastrun)
		defer func() {
			ContractsMutex.Lock()
			delete(Contracts, hash)
			ContractsMutex.Unlock()
		}()

		origFetch := fetchCoopStatusForDeflectors
		defer func() {
			fetchCoopStatusForDeflectors = origFetch
		}()

		fetchCh := make(chan struct{}, 4)
		fetchCoopStatusForDeflectors = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, error) {
			fetchCh <- struct{}{}
			okStatus := ei.ContractCoopStatusResponse_NO_ERROR
			pA := "PlayerA"
			popA := 1_500_000_000.0
			return &ei.ContractCoopStatusResponse{
				ResponseStatus: &okStatus,
				Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
					{
						UserName: &pA,
						ProductionParams: &ei.FarmProductionParams{
							FarmPopulation: &popA,
						},
					},
				},
			}, nil
		}

		client := dctest.New()
		ev := dctest.ComponentButtonEventFull(guildID, chanID, listMsgID, userA, "rc_#boost#"+hash)
		HandleContractReactions(client, ev)

		// Drain any initial fetch if triggered, though initial verification is delayed 1m
		select {
		case <-fetchCh:
			t.Fatalf("unexpected coop_status fetch right after initial rocket click")
		default:
		}

		// Reacting with 🏓 before receiving the updated boost schedule message should NOT trigger a force sync
		rxBefore := dctest.ReactionEvent(guildID, chanID, listMsgID, userA, "🏓")
		ReactionAdd(client, rxBefore)

		select {
		case <-fetchCh:
			t.Fatalf("expected 🏓 before updated boost schedule not to trigger force sync")
		case <-time.After(50 * time.Millisecond):
		}

		// Deliver the updated boost schedule message
		updateActiveBoostScheduleMessages(client, contract)
		if !contract.Boosters[userA].BoostScheduleUpdated {
			t.Fatalf("expected BoostScheduleUpdated to be true after updateActiveBoostScheduleMessages")
		}

		editCountBefore := len(client.CallsTo("EditFollowupMessage"))

		// Now reacting with 🏓 on the boost list should trigger a force sync and update the schedule message
		rxAfter := dctest.ReactionEvent(guildID, chanID, listMsgID, userA, "🏓")
		ReactionAdd(client, rxAfter)

		select {
		case <-fetchCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("expected 🏓 after updated boost schedule to trigger coop_status fetch")
		}

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if len(client.CallsTo("EditFollowupMessage")) > editCountBefore {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if len(client.CallsTo("EditFollowupMessage")) <= editCountBefore {
			t.Errorf("expected EditFollowupMessage to be called after 🏓 force sync")
		}
	})

	t.Run("ping pong reaction also works when contract is in completed state", func(t *testing.T) {
		hash := "test-pingpong-completed-state"
		contract := setupBoostReactionTestContract(hash, chanID, listMsgID, ContractPlaystyleFastrun)
		defer func() {
			ContractsMutex.Lock()
			delete(Contracts, hash)
			ContractsMutex.Unlock()
		}()

		origFetch := fetchCoopStatusForDeflectors
		defer func() {
			fetchCoopStatusForDeflectors = origFetch
		}()

		fetchCh := make(chan struct{}, 2)
		fetchCoopStatusForDeflectors = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, error) {
			fetchCh <- struct{}{}
			okStatus := ei.ContractCoopStatusResponse_NO_ERROR
			pA := "PlayerA"
			popA := 1_500_000_000.0
			return &ei.ContractCoopStatusResponse{
				ResponseStatus: &okStatus,
				Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
					{
						UserName: &pA,
						ProductionParams: &ei.FarmProductionParams{
							FarmPopulation: &popA,
						},
					},
				},
			}, nil
		}

		client := dctest.New()
		contract.State = ContractStateCompleted
		b := contract.Boosters[userA]
		b.BoostState = BoostStateBoosted
		b.EndTime = time.Now()
		b.EstEndOfBoost = time.Now().Add(10 * time.Minute)
		b.BoostScheduleAppID = "app-1"
		b.BoostScheduleToken = "tok-1"
		b.BoostScheduleMsgID = "@original"
		b.BoostScheduleUpdated = true

		rx := dctest.ReactionEvent(guildID, chanID, listMsgID, userA, "🏓")
		ReactionAdd(client, rx)

		select {
		case <-fetchCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("expected 🏓 in ContractStateCompleted to trigger coop_status fetch")
		}

		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if len(client.CallsTo("EditInteractionResponse")) > 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if len(client.CallsTo("EditInteractionResponse")) == 0 {
			t.Errorf("expected EditInteractionResponse to be called after 🏓 force sync in completed state")
		}
	})
}

func TestCalculateBoostSchedule_PopulationBasisAndOfflineProjection(t *testing.T) {
	contract := &Contract{
		ContractID: "test-pop-basis",
		CoopSize:   4,
		PlayStyle:  ContractPlaystyleFastrun,
	}

	now := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)

	// Case 1: Initial state before any sync (verified pop = 0)
	boosterInitial := &Booster{
		UserID:       "100000000000000001",
		TokensWanted: 6,
		TECount:      40,
	}
	schedInitial := calculateBoostSchedule(contract, boosterInitial, now)
	if schedInitial.CurrentPopulation != 0 {
		t.Errorf("expected initial population 0, got %v", schedInitial.CurrentPopulation)
	}
	if !strings.Contains(schedInitial.PopulationBasis, "Estimated starting from 0") {
		t.Errorf("expected population basis 'Estimated starting from 0', got %q", schedInitial.PopulationBasis)
	}
	initMsg := formatInitialBoostSchedule(contract, boosterInitial, schedInitial)
	if !strings.Contains(initMsg, "Population Basis:** Estimated starting from `0` chickens") {
		t.Errorf("formatInitialBoostSchedule missing expected population basis:\n%s", initMsg)
	}

	// Case 2: Pre-boost baseline sync (habs full from farming, e.g. 2B chickens, no active boosts yet)
	// Boost was started 1 minute ago.
	boosterPreBoost := &Booster{
		UserID:             "100000000000000002",
		TokensWanted:       6,
		TECount:            40,
		EndTime:            now.Add(-1 * time.Minute),
		VerifiedPopulation: 2_000_000_000,
		VerifiedAt:         now.Add(-2 * time.Minute), // sync was taken during token farming
	}
	schedPreBoost := calculateBoostSchedule(contract, boosterPreBoost, now)
	if schedPreBoost.CurrentPopulation <= 2_000_000_000 {
		t.Errorf("expected population > 2B after 1m of offline boost, got %v", schedPreBoost.CurrentPopulation)
	}
	if !strings.Contains(schedPreBoost.PopulationBasis, "Pre-boost habs 2B") || !strings.Contains(schedPreBoost.PopulationBasis, "offline") || !strings.Contains(schedPreBoost.PopulationBasis, "from <t:") {
		t.Errorf("expected pre-boost habs basis with offline growth and timestamp, got %q", schedPreBoost.PopulationBasis)
	}
	formattedPre := formatBoostSchedule(contract, boosterPreBoost, schedPreBoost)
	if !strings.Contains(formattedPre, "**Current Population:**") || !strings.Contains(formattedPre, "Pre-boost habs 2B") {
		t.Errorf("formatBoostSchedule missing expected pre-boost basis:\n%s", formattedPre)
	}

	// Case 3: Active boost snapshot taken 45 seconds ago
	boosterActiveBoost := &Booster{
		UserID:             "100000000000000003",
		TokensWanted:       6,
		TECount:            40,
		VerifiedBoostMulti: 4080.0,
		VerifiedBoostIcons: "b_tach1000x10m (10m)",
		VerifiedPopulation: 2_500_000_000,
		VerifiedAt:         now.Add(-45 * time.Second), // player closed game 45s ago
	}
	schedActive := calculateBoostSchedule(contract, boosterActiveBoost, now)
	if schedActive.CurrentPopulation <= 2_500_000_000 {
		t.Errorf("expected population > 2.5B after 45s offline, got %v", schedActive.CurrentPopulation)
	}
	if !strings.Contains(schedActive.PopulationBasis, "Snapshot 2.5B") || !strings.Contains(schedActive.PopulationBasis, "offline") || !strings.Contains(schedActive.PopulationBasis, "from <t:") {
		t.Errorf("expected snapshot basis with offline growth and timestamp, got %q", schedActive.PopulationBasis)
	}
	formattedActive := formatBoostSchedule(contract, boosterActiveBoost, schedActive)
	if !strings.Contains(formattedActive, "**Current Population:**") || !strings.Contains(formattedActive, "(verified)") || !strings.Contains(formattedActive, "Snapshot 2.5B") {
		t.Errorf("formatBoostSchedule missing expected active boost verified basis:\n%s", formattedActive)
	}

	// Case 5: Active boost snapshot already above MaxShippingPopulation
	boosterAboveMax := &Booster{
		UserID:             "100000000000000005",
		TokensWanted:       6,
		TECount:            40,
		VerifiedBoostMulti: 4080.0,
		VerifiedBoostIcons: "b_tach1000x10m (10m)",
		VerifiedPopulation: 14_880_000_000,
		VerifiedAt:         now.Add(-45 * time.Second),
	}
	schedAboveMax := calculateBoostSchedule(contract, boosterAboveMax, now)
	if schedAboveMax.CurrentPopulation != 14_880_000_000 {
		t.Errorf("expected population to stay at snapshot 14.88B when above maxPop, got %v", schedAboveMax.CurrentPopulation)
	}
	if !strings.Contains(schedAboveMax.PopulationBasis, "Active boost snapshot 14.88B") {
		t.Errorf("expected active boost snapshot basis without contradictory offline gain, got %q", schedAboveMax.PopulationBasis)
	}

	// Case 4: Population already reached CR population
	boosterCRReady := &Booster{
		UserID:             "100000000000000004",
		TokensWanted:       6,
		TECount:            40,
		VerifiedBoostMulti: 4080.0,
		VerifiedPopulation: schedActive.CRRequestPopulation + 100_000_000,
		VerifiedAt:         now,
	}
	schedCRReady := calculateBoostSchedule(contract, boosterCRReady, now)
	if schedCRReady.CRDuration != 0 {
		t.Errorf("expected CRDuration 0 when already at CR pop, got %v", schedCRReady.CRDuration)
	}
	formattedReady := formatBoostSchedule(contract, boosterCRReady, schedCRReady)
	if !strings.Contains(formattedReady, "Ready now! — Request CR") {
		t.Errorf("expected 'Ready now! — Request CR' when CR pop reached, got:\n%s", formattedReady)
	}

	// Case 5: 4-token boost where sync only picked up 50x pre-boost / free farming boosts (user report)
	boosterSyncLag := &Booster{
		UserID:             "100000000000000005",
		TokensWanted:       4,
		TECount:            40,
		EndTime:            now.Add(-37 * time.Second),
		VerifiedBoostMulti: 50.0, // only picked up free 10x 4h, 1000x not synced yet
		VerifiedBoostIcons: "b_tach10x4h (4h)",
		VerifiedPopulation: 881_310_000,
		VerifiedAt:         now.Add(-37 * time.Second),
	}
	schedLag := calculateBoostSchedule(contract, boosterSyncLag, now)
	if schedLag.BoostsVerified {
		t.Errorf("expected BoostsVerified false when sync only has 50x for a 4-token boost (1040x expected)")
	}
	if schedLag.TotalBoostDuration > 40*time.Minute {
		t.Errorf("expected TotalBoostDuration ~30m without deflectors for assumed 4-token boost (not 7 hours), got %v", schedLag.TotalBoostDuration)
	}
	if schedLag.CRDuration > 30*time.Minute {
		t.Errorf("expected CRDuration ~24m without deflectors for assumed 4-token boost (not 5 hours), got %v", schedLag.CRDuration)
	}
	if !strings.Contains(schedLag.BoostIcons, "b_tach1000") {
		t.Errorf("expected assumed boost icons to include 1000x tachyon, got %q", schedLag.BoostIcons)
	}
	formattedLag := formatBoostSchedule(contract, boosterSyncLag, schedLag)
	if !strings.Contains(formattedLag, "(assumed — sync pending)") {
		t.Errorf("expected boosts line to contain '(assumed — sync pending)', got:\n%s", formattedLag)
	}
}

func TestExtractContributorActiveBoosts(t *testing.T) {
	timeRem := 14000.0
	active := []*ei.Backup_ActiveBoost{
		{BoostId: new("tachyon_prism_blue_big"), TimeRemaining: &timeRem},
		{BoostId: new("tachyon_prism_blue_big"), TimeRemaining: &timeRem},
		{BoostId: new("tachyon_prism_blue_big"), TimeRemaining: &timeRem},
		{BoostId: new("tachyon_prism_blue_big"), TimeRemaining: &timeRem},
		{BoostId: new("tachyon_prism_orange_big"), TimeRemaining: &timeRem},
	}
	multi, icons := extractContributorActiveBoosts(active)
	if multi != 1040 {
		t.Errorf("expected multiplier 1040 (4*10 + 1000), got %v", multi)
	}
	if !strings.Contains(icons, "b_tach10x4h") || !strings.Contains(icons, "(4h)") {
		t.Errorf("expected icons to contain b_tach10x4h (4h), got %q", icons)
	}
	if !strings.Contains(icons, "b_tach1000x1h") || !strings.Contains(icons, "(<t:") || !strings.Contains(icons, ":R>)") {
		t.Errorf("expected icons to contain b_tach1000x1h (<t:...:R>), got %q", icons)
	}
	if strings.Contains(icons, "b_tach100x20m") {
		t.Errorf("icons should not contain b_tach100x20m, got %q", icons)
	}
}

func TestApplyContributorBoostAndPop_TimestampOrdering(t *testing.T) {
	b := &Booster{
		UserID: "100000000000000005",
	}

	// First query with newer timestamp (10 seconds ago)
	rawTimeNewer := -10.0
	contribNewer := &ei.ContractCoopStatusResponse_ContributionInfo{
		FarmInfo: &ei.PlayerFarmInfo{
			HabPopulation: []uint64{500_000_000, 500_000_000, 500_000_000, 500_000_000},
			Timestamp:     &rawTimeNewer,
		},
	}
	applyContributorBoostAndPop(b, contribNewer)
	if b.VerifiedPopulation != 2_000_000_000 {
		t.Errorf("expected VerifiedPopulation 2B, got %v", b.VerifiedPopulation)
	}
	recordedTime := b.VerifiedAt

	// Second query with older timestamp (300 seconds ago, e.g. stale cache)
	rawTimeOlder := -300.0
	contribOlder := &ei.ContractCoopStatusResponse_ContributionInfo{
		FarmInfo: &ei.PlayerFarmInfo{
			HabPopulation: []uint64{250_000_000, 250_000_000, 250_000_000, 250_000_000},
			Timestamp:     &rawTimeOlder,
		},
	}
	applyContributorBoostAndPop(b, contribOlder)
	if b.VerifiedPopulation != 2_000_000_000 {
		t.Errorf("expected older query not to overwrite newer VerifiedPopulation 2B, got %v", b.VerifiedPopulation)
	}
	if !b.VerifiedAt.Equal(recordedTime) {
		t.Errorf("expected VerifiedAt to remain %v, got %v", recordedTime, b.VerifiedAt)
	}
}

func TestApplyCoopStatusDeflectors_MatchByActiveBoostTime(t *testing.T) {
	now := time.Now()
	testUID := "100000000000000006"
	farmerstate.SetMiscSettingString(testUID, "ei_ign", "")

	c := &Contract{
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		State:        ContractStateFastrun,
		Boosters:     make(map[string]*Booster),
		Order:        []string{testUID},
		LastSaveTime: now,
	}

	// Booster in BoostBot with Discord name, unknown in Egg Inc, boosted 60s ago with 4 tokens
	c.Boosters[testUID] = &Booster{
		UserID:       testUID,
		Name:         "DiscordUnknownName",
		Nick:         "DiscordUnknownNick",
		UserName:     "discordunknownuser",
		BoostState:   BoostStateBoosted,
		TokensWanted: 4,
		EndTime:      now.Add(-60 * time.Second),
		TECount:      40,
	}

	// Contributor in coop status with completely different, unknown in-game name
	ign := "MysteryFarmer_999"
	timeRem1h := 3540.0 // 3600 - 60s
	timeRem4h := 14340.0
	tokensSpent := uint32(4)
	zeroTime := 0.0

	coopStatus := &ei.ContractCoopStatusResponse{
		ResponseStatus: new(ei.ContractCoopStatusResponse_ResponseStatus),
		Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserName:         &ign,
				BoostTokensSpent: &tokensSpent,
				FarmInfo: &ei.PlayerFarmInfo{
					Timestamp: &zeroTime,
					ActiveBoosts: []*ei.Backup_ActiveBoost{
						{BoostId: new("tachyon_prism_orange_big"), TimeRemaining: &timeRem1h},
						{BoostId: new("tachyon_prism_blue_big"), TimeRemaining: &timeRem4h},
					},
					HabPopulation: []uint64{1_000_000_000, 1_000_000_000, 1_000_000_000, 1_000_000_000},
				},
			},
		},
	}
	*coopStatus.ResponseStatus = ei.ContractCoopStatusResponse_NO_ERROR

	applyCoopStatusDeflectors(c, coopStatus)

	booster := c.Boosters[testUID]
	if booster.VerifiedPopulation != 4_000_000_000 {
		t.Errorf("expected booster to be matched by active boost times and have VerifiedPopulation 4B, got %v", booster.VerifiedPopulation)
	}
	if booster.VerifiedBoostMulti < 1000 {
		t.Errorf("expected VerifiedBoostMulti >= 1000, got %v", booster.VerifiedBoostMulti)
	}
	if !strings.Contains(booster.VerifiedBoostIcons, "b_tach1000x1h") {
		t.Errorf("expected VerifiedBoostIcons to include b_tach1000x1h, got %q", booster.VerifiedBoostIcons)
	}
	if farmerstate.GetMiscSettingString(testUID, "ei_ign") != "MysteryFarmer_999" {
		t.Errorf("expected matched ei_ign to be remembered as 'MysteryFarmer_999', got %q", farmerstate.GetMiscSettingString(testUID, "ei_ign"))
	}
}

func TestFormatAPIDuration(t *testing.T) {
	tests := []struct {
		d        time.Duration
		expected string
	}{
		{d: 0, expected: "<1ms"},
		{d: 500 * time.Microsecond, expected: "<1ms"},
		{d: 1 * time.Millisecond, expected: "1ms"},
		{d: 345 * time.Millisecond, expected: "345ms"},
		{d: 999 * time.Millisecond, expected: "999ms"},
		{d: 1000 * time.Millisecond, expected: "1.00s"},
		{d: 1250 * time.Millisecond, expected: "1.25s"},
		{d: 2500 * time.Millisecond, expected: "2.50s"},
	}

	for _, tc := range tests {
		actual := formatAPIDuration(tc.d)
		if actual != tc.expected {
			t.Errorf("formatAPIDuration(%v) = %q; expected %q", tc.d, actual, tc.expected)
		}
	}
}

func TestBoostSchedule_UsesVerifiedTokensSpent(t *testing.T) {
	now := time.Now()
	b := &Booster{
		UserID:       "userA",
		BoostState:   BoostStateBoosted,
		TokensWanted: 6,
		StartTime:    now.Add(-2 * time.Minute),
	}

	// Zero tokens spent in API response -> game hasn't updated yet, keep TokensWanted
	var zeroSpent uint32 = 0
	applyContributorBoostAndPop(b, &ei.ContractCoopStatusResponse_ContributionInfo{
		BoostTokensSpent: &zeroSpent,
	})
	if b.VerifiedTokensSpent != 0 {
		t.Fatalf("expected VerifiedTokensSpent to remain 0, got %d", b.VerifiedTokensSpent)
	}
	sched := calculateBoostSchedule(nil, b, now)
	if sched.Tokens != 6 {
		t.Errorf("expected schedule tokens to fall back to TokensWanted (6), got %d", sched.Tokens)
	}

	// Non-zero tokens spent in API response -> use actual tokens spent
	var actualSpent uint32 = 8
	applyContributorBoostAndPop(b, &ei.ContractCoopStatusResponse_ContributionInfo{
		BoostTokensSpent: &actualSpent,
	})
	if b.VerifiedTokensSpent != 8 {
		t.Fatalf("expected VerifiedTokensSpent to be 8, got %d", b.VerifiedTokensSpent)
	}
	sched = calculateBoostSchedule(nil, b, now)
	if sched.Tokens != 8 {
		t.Errorf("expected schedule tokens to use VerifiedTokensSpent (8), got %d", sched.Tokens)
	}
}

func TestClearBoosterScheduleData_OnUnboostAndChangeCoopID(t *testing.T) {
	now := time.Now()
	client := dctest.New()
	channelID := "channel-clear-sched"
	guildID := "guild-clear-sched"
	userA := "userA"

	contract := &Contract{
		ContractHash:    "hash-clear-sched",
		ContractID:      "test-contract",
		CoopID:          "old-coop",
		State:           ContractStateFastrun,
		Style:           ContractFlagFastrun,
		CoopSize:        4,
		CreatorID:       []string{userA},
		Order:           []string{userA},
		BoostedOrder:    []string{userA},
		LastAPIDuration: 250 * time.Millisecond,
		Location: []*LocationData{
			{GuildID: guildID, ChannelID: channelID},
		},
		Boosters: map[string]*Booster{
			userA: {
				UserID:                userA,
				Name:                  "User A",
				BoostState:            BoostStateBoosted,
				StartTime:             now.Add(-5 * time.Minute),
				EndTime:               now.Add(-1 * time.Minute),
				Duration:              4 * time.Minute,
				EstDurationOfBoost:    2 * time.Minute,
				EstEndOfBoost:         now.Add(1 * time.Minute),
				EstRequestChickenRuns: now,
				BoostScheduleMsgID:    "msg-1",
				BoostScheduleToken:    "tok-1",
				BoostScheduleAppID:    "app-1",
				BoostScheduleUpdated:  true,
				BoostVerifyRetries:    2,
				VerifiedBoostMulti:    4080.0,
				VerifiedBoostIcons:    "b_tach1000x1h (1h)",
				VerifiedBoostOverride: true,
				VerifiedTokensSpent:   6,
				VerifiedPopulation:    8_910_000_000,
				VerifiedAt:            now.Add(-4 * time.Minute),
				LastAPIDuration:       250 * time.Millisecond,
			},
		},
	}

	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	// 1. Unboost clears all boost schedule & verification fields
	if err := Unboost(client, guildID, channelID, userA); err != nil {
		t.Fatalf("Unboost failed: %v", err)
	}
	b := contract.Boosters[userA]
	if b.VerifiedPopulation != 0 || !b.VerifiedAt.IsZero() || b.VerifiedBoostMulti != 0 ||
		b.VerifiedBoostIcons != "" || b.VerifiedTokensSpent != 0 || b.VerifiedBoostOverride ||
		!b.EstEndOfBoost.IsZero() || b.BoostScheduleMsgID != "" || b.BoostScheduleUpdated ||
		b.BoostVerifyRetries != 0 || b.LastAPIDuration != 0 {
		t.Fatalf("expected Unboost to clear boost schedule data, got %+v", b)
	}

	// 2. Repopulate stale data, then change coop ID -> clears all boosters' schedule data
	b.VerifiedPopulation = 5_000_000_000
	b.VerifiedAt = now.Add(-10 * time.Minute)
	b.VerifiedBoostMulti = 4080.0
	b.VerifiedTokensSpent = 4
	b.EstEndOfBoost = now.Add(2 * time.Minute)
	b.BoostScheduleMsgID = "msg-2"
	contract.LastAPIDuration = 150 * time.Millisecond

	if _, err := ChangeContractIDs(client, guildID, channelID, userA, "", "new-coop", ""); err != nil {
		t.Fatalf("ChangeContractIDs failed: %v", err)
	}
	if contract.CoopID != "new-coop" {
		t.Fatalf("expected CoopID to be 'new-coop', got %q", contract.CoopID)
	}
	if contract.LastAPIDuration != 0 {
		t.Errorf("expected contract LastAPIDuration to be cleared, got %v", contract.LastAPIDuration)
	}
	if b.VerifiedPopulation != 0 || !b.VerifiedAt.IsZero() || b.VerifiedBoostMulti != 0 ||
		b.VerifiedTokensSpent != 0 || !b.EstEndOfBoost.IsZero() || b.BoostScheduleMsgID != "" {
		t.Fatalf("expected ChangeContractIDs to clear booster schedule data, got %+v", b)
	}
}

func TestUpdateActiveBoostScheduleMessages_UpdatesPendingAfterEstEndOfBoost(t *testing.T) {
	now := time.Now()
	client := dctest.New()
	userA := "userA"

	contract := &Contract{
		ContractHash: "hash-pending-past-end",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		State:        ContractStateFastrun,
		CoopSize:     4,
		Order:        []string{userA},
		Boosters: map[string]*Booster{
			userA: {
				UserID:               userA,
				Mention:              "<@" + userA + ">",
				BoostState:           BoostStateBoosted,
				TokensWanted:         4,
				EndTime:              now.Add(-2 * time.Hour),
				EstDurationOfBoost:   1 * time.Minute,
				EstEndOfBoost:        now.Add(-5 * time.Second), // Boost window elapsed before initial schedule update ran
				BoostScheduleAppID:   "app-1",
				BoostScheduleToken:   "tok-1",
				BoostScheduleMsgID:   "msg-1",
				BoostScheduleUpdated: false,
			},
		},
	}

	updateActiveBoostScheduleMessages(client, contract)

	b := contract.Boosters[userA]
	if !b.BoostScheduleUpdated {
		t.Fatalf("expected pending initial BoostSchedule message to be updated even after EstEndOfBoost")
	}
	if len(client.CallsTo("EditFollowupMessage")) != 1 {
		t.Fatalf("expected 1 followup edit, got %d", len(client.CallsTo("EditFollowupMessage")))
	}

	// Subsequent calls once BoostScheduleUpdated is true and past EstEndOfBoost should not re-edit.
	updateActiveBoostScheduleMessages(client, contract)
	if len(client.CallsTo("EditFollowupMessage")) != 1 {
		t.Fatalf("expected no additional followup edits after BoostScheduleUpdated is true, got %d", len(client.CallsTo("EditFollowupMessage")))
	}
}
