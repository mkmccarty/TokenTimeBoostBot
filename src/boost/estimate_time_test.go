package boost

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

// Helper function for floating-point comparisons
func almostEqual(a, b float64) bool {
	return math.Abs(a-b) <= 0.05
}

func TestCalculateBoostTime(t *testing.T) {
	tokenRate := 13.0
	sixTokBoostTime := 20.0

	tests := []struct {
		name     string
		te       int
		tokens   int
		expected float64
	}{
		// User's initial test cases
		{"TE 0, 6tok", 0, 6, 97.61},
		{"TE 490, 0tok", 490, 0, 12.21},

		// Additional specific column checks
		{"TE 1, 8tok", 1, 8, 111.92},
		{"TE 10, 3tok", 10, 3, 317.55},
		{"TE 199, 2tok", 199, 2, 104.89},

		// Crossover point: TE 108 (5tok and 4tok are tied)
		{"TE 108, 5tok", 108, 5, 78.26},
		{"TE 108, 4tok", 108, 4, 78.26},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateBoostTime(tc.te, tc.tokens, tokenRate, sixTokBoostTime)
			if !almostEqual(got, tc.expected) {
				t.Errorf("CalculateBoostTime(%d, %d, %.1f, %.1f) = %.2f; want %.2f",
					tc.te, tc.tokens, tokenRate, sixTokBoostTime, got, tc.expected)
			}
		})
	}
}

func TestFindFastestBoost(t *testing.T) {
	tokenRate := 13.0
	sixTokBoostTime := 20.0

	tests := []struct {
		name             string
		te               int
		expectedStrategy string
		expectedTime     float64
	}{
		// User's initial test case
		{"TE 40 (Optimal Strategy Shift to 5tok)", 40, "5tok", 91.08},

		// Range 1: 6tok (TE 0 to 39)
		{"TE 0 (Lower bound 6tok)", 0, "6tok", 97.61},
		{"TE 39 (Upper bound 6tok)", 39, "6tok", 91.30},

		// Range 2: 5tok (TE 40 to 108)
		{"TE 108 (Upper bound 5tok)", 108, "5tok", 78.26},

		// Range 3: 4tok (TE 109 to 289)
		{"TE 109 (Lower bound 4tok)", 109, "4tok", 78.00},
		{"TE 199 (Mid 4tok)", 199, "4tok", 62.62},

		// Range End: 0tok (TE 386 to 490)
		{"TE 490 (Upper bound 0tok)", 490, "0tok", 12.21},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FindFastestBoost(tc.te, tokenRate, sixTokBoostTime)

			if got.Strategy != tc.expectedStrategy {
				t.Errorf("FindFastestBoost(%d, ...).Strategy = %s; want %s",
					tc.te, got.Strategy, tc.expectedStrategy)
			}

			var expectedTokInt int
			_, _ = fmt.Sscanf(tc.expectedStrategy, "%dtok", &expectedTokInt)
			if got.Tokens != expectedTokInt {
				t.Errorf("FindFastestBoost(%d, ...).Tokens = %d; want %d",
					tc.te, got.Tokens, expectedTokInt)
			}

			expectedMult := calcBoostMulti(float64(expectedTokInt))
			if got.Multiplier != expectedMult {
				t.Errorf("FindFastestBoost(%d, ...).Multiplier = %.1f; want %.1f",
					tc.te, got.Multiplier, expectedMult)
			}

			if !almostEqual(got.TotalTime, tc.expectedTime) {
				t.Errorf("FindFastestBoost(%d, ...).TotalTime = %.2f; want %.2f",
					tc.te, got.TotalTime, tc.expectedTime)
			}
		})
	}

	// Tests with full artifact multipliers derived from log data
	// Log 1: TE=149, Collegg=1.05, Chalice=1.40, Monocle=1.30, Stones=1.4802 => artifactMult = 1.05 * 1.40 * 1.30 * 1.4802 = 2.82866
	// Log 2: TE=101, Collegg=1.05, Chalice=1.40, Monocle=1.30, Stones=9 (1.4233) => artifactMult = 1.05 * 1.40 * 1.30 * 1.4233 = 2.71992
	artifactTests := []struct {
		name             string
		te               int
		artifactMult     float64
		expectedTokens   int
		expectedStrategy string
	}{
		{
			name:             "TE 149 with artifacts (Collegg 1.05, T4L Chalice 1.4, T4L Monocle 1.3, 10 Stones 1.4802)",
			te:               149,
			artifactMult:     1.05 * 1.40 * 1.30 * 1.4802, // 2.82866
			expectedTokens:   4,
			expectedStrategy: "4tok",
		},
		{
			name:             "TE 101 with artifacts (Collegg 1.05, T4L Chalice 1.4, T4L Monocle 1.3, 9 Stones 1.4233)",
			te:               101,
			artifactMult:     1.05 * 1.40 * 1.30 * 1.4233, // 2.71992
			expectedTokens:   4,
			expectedStrategy: "4tok",
		},
	}

	for _, tc := range artifactTests {
		t.Run(tc.name, func(t *testing.T) {
			got := FindFastestBoost(tc.te, tokenRate, sixTokBoostTime, tc.artifactMult)
			if got.Tokens != tc.expectedTokens {
				t.Errorf("FindFastestBoost(%d, ..., %.4f).Tokens = %d (%s); want %d (%s)",
					tc.te, tc.artifactMult, got.Tokens, got.Strategy, tc.expectedTokens, tc.expectedStrategy)
			}
		})
	}
}

func TestGetPlayerBoostConfig(t *testing.T) {
	tests := []struct {
		name               string
		te                 float64
		expectedTokens     float64
		expectedMultiplier float64
	}{
		{"Low TE (1.01^0 = 1 <= 2) -> 6 tokens", 0.0, 6.0, 4080.0},
		{"Mid TE (1.01^70 = 2.006 > 2) -> 5 tokens", 70.0, 5.0, 2060.0},
		{"High TE (1.01^140 = 4.028 > 4) -> 4 tokens", 140.0, 4.0, 1040.0},
		{"Very High TE (TE 490 -> 0tok)", 490.0, 0.0, 50.0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tokens, mult := GetPlayerBoostConfig(tc.te)
			if tokens != tc.expectedTokens {
				t.Errorf("GetPlayerBoostConfig(%.1f) tokens = %.1f; want %.1f", tc.te, tokens, tc.expectedTokens)
			}
			if mult != tc.expectedMultiplier {
				t.Errorf("GetPlayerBoostConfig(%.1f) multiplier = %.1f; want %.1f", tc.te, mult, tc.expectedMultiplier)
			}
		})
	}
}

func TestGetBoostMultiplierForTokens(t *testing.T) {
	tests := []struct {
		tokens   float64
		expected float64
	}{
		{1.0, 80.0},
		{2.0, 140.0},
		{3.0, 260.0},
		{4.0, 1040.0},
		{5.0, 2060.0},
		{6.0, 4080.0},
		{8.0, 10300.0},
	}

	for _, tc := range tests {
		got := GetBoostMultiplierForTokens(tc.tokens)
		if got != tc.expected {
			t.Errorf("GetBoostMultiplierForTokens(%.1f) = %.1f; want %.1f", tc.tokens, got, tc.expected)
		}
	}
}

func TestGetContractEstimateString(t *testing.T) {
	if ei.EggIncContractsAll == nil {
		ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	}

	// 1. Non-existent contract
	res := GetContractEstimateString("non-existent-contract-id", false, false)
	if res != "No contract found in this channel, use the command parameters to pick one." {
		t.Errorf("expected missing contract error message, got: %q", res)
	}

	// 2. Predicted contract or contract without TargetAmount
	ei.EggIncContractsAll["predicted-placeholder"] = ei.EggIncContract{
		ID:          "predicted-placeholder",
		Name:        "Predicted Contract",
		Predicted:   true,
		MaxCoopSize: 10,
	}

	res = GetContractEstimateString("predicted-placeholder", false, false)
	if res != "Contract estimates are not available for predicted or incomplete contracts." {
		t.Errorf("expected predicted contract error message, got: %q", res)
	}

	resWithOverride := GetContractEstimateString("predicted-placeholder", false, false, 150.0)
	if resWithOverride != "Contract estimates are not available for predicted or incomplete contracts." {
		t.Errorf("expected predicted contract error message with override, got: %q", resWithOverride)
	}

	// 3. Valid contract with showGG tests
	ei.EggIncContractsAll["test-contract"] = ei.EggIncContract{
		ID:              "test-contract",
		Name:            "Test Contract",
		EggName:         "medical",
		MaxCoopSize:     5,
		LengthInSeconds: 86400,
		MinutesPerToken: 30,
		TargetAmount:    []float64{1e15},
		ContractVersion: 2,
		Grade: func() []ei.ContractGrade {
			g := make([]ei.ContractGrade, 6)
			g[ei.Contract_GRADE_AAA] = ei.ContractGrade{
				TargetAmount:    []float64{1e15},
				LengthInSeconds: 86400,
			}
			return g
		}(),
		EstimatedDuration:      10 * time.Hour,
		EstimatedDurationLower: 8 * time.Hour,
		EstimatedDurationMax:   5 * time.Hour,
		EstimatedDurationMaxGG: 4 * time.Hour,
		Cxp:                    100000,
		CxpMax:                 120000,
		CxpMaxGG:               130000,
	}

	// Normal run without leggy set and without GG
	resDefault := GetContractEstimateString("test-contract", false, false)
	if strings.Contains(resDefault, "Leggy Set:") {
		t.Errorf("expected no leggy set in default output, got: %s", resDefault)
	}
	if strings.Contains(resDefault, "CS:**130000**") {
		t.Errorf("expected no GG scoring in default output, got: %s", resDefault)
	}

	// Leggy set without showGG
	resLeggyOnly := GetContractEstimateString("test-contract", true, false)
	if !strings.Contains(resLeggyOnly, "Leggy Set:") {
		t.Errorf("expected leggy set in output, got: %s", resLeggyOnly)
	}
	if !strings.Contains(resLeggyOnly, "CS:**120000**") {
		t.Errorf("expected normal scoring CS:120000, got: %s", resLeggyOnly)
	}
	if strings.Contains(resLeggyOnly, "CS:**130000**") {
		t.Errorf("expected no GG scoring without showGG, got: %s", resLeggyOnly)
	}

	// showGG = true without includeLeggySet
	resGGOnly := GetContractEstimateString("test-contract", false, true)
	if !strings.Contains(resGGOnly, "Leggy Set:") {
		t.Errorf("expected leggy set when showGG is true, got: %s", resGGOnly)
	}
	if !strings.Contains(resGGOnly, "CS:**120000**") {
		t.Errorf("expected normal scoring CS:120000 when showGG is true, got: %s", resGGOnly)
	}
	if !strings.Contains(resGGOnly, "CS:**130000**") {
		t.Errorf("expected GG scoring CS:130000 when showGG is true, got: %s", resGGOnly)
	}

	// showGG = true with includeLeggySet = true
	resBoth := GetContractEstimateString("test-contract", true, true)
	if !strings.Contains(resBoth, "Leggy Set:") {
		t.Errorf("expected leggy set when both are true, got: %s", resBoth)
	}
	if !strings.Contains(resBoth, "CS:**120000**") {
		t.Errorf("expected normal scoring CS:120000 when both are true, got: %s", resBoth)
	}
	if !strings.Contains(resBoth, "CS:**130000**") {
		t.Errorf("expected GG scoring CS:130000 when both are true, got: %s", resBoth)
	}

	// Contract modifier separator check (fallback emojis when custom emojis are absent)
	modContract := ei.EggIncContractsAll["test-contract"]
	modContract.ModifierSR = 1.25
	modContract.ModifierELR = 0.8
	modContract.ModifierResearchCost = 0.5
	modContract.ModifierHabCost = 2.0
	ei.EggIncContractsAll["test-contract-mod"] = modContract
	resMod := GetContractEstimateString("test-contract-mod", false, false)
	if !strings.Contains(resMod, " - 🛻 1.25x - 🥚 0.8x") {
		t.Errorf("expected '-' separator before contract modifiers, got: %s", resMod)
	}

	// Contract modifier check with green (easier) and amber (harder) custom emojis
	mockEmotes := map[string]ei.Emotes{
		"mod_sr_green":            {Name: "mod_sr_green", ID: "9001"},
		"mod_elr_amber":           {Name: "mod_elr_amber", ID: "9002"},
		"mod_research_cost_green": {Name: "mod_research_cost_green", ID: "9003"},
		"mod_hab_cost_amber":      {Name: "mod_hab_cost_amber", ID: "9004"},
	}
	origEmotes := make(map[string]ei.Emotes, len(mockEmotes))
	hadEmotes := make(map[string]bool, len(mockEmotes))
	for k, v := range mockEmotes {
		origEmotes[k], hadEmotes[k] = ei.EmoteMap[k]
		ei.EmoteMap[k] = v
	}
	t.Cleanup(func() {
		for k := range mockEmotes {
			if hadEmotes[k] {
				ei.EmoteMap[k] = origEmotes[k]
			} else {
				delete(ei.EmoteMap, k)
			}
		}
	})
	resModCustom := GetContractEstimateString("test-contract-mod", false, false)
	for _, want := range []string{
		"<:mod_sr_green:9001> 1.25x",
		"<:mod_elr_amber:9002> 0.8x",
		"<:mod_research_cost_green:9003> 0.5x",
		"<:mod_hab_cost_amber:9004> 2x",
	} {
		if !strings.Contains(resModCustom, want) {
			t.Errorf("expected %q in custom modifier output, got: %s", want, resModCustom)
		}
	}
}

func TestShortContractSRSandboxParity(t *testing.T) {
	origEggMap := ei.CustomEggMap
	t.Cleanup(func() {
		ei.CustomEggMap = origEggMap
		ei.SetColleggtibleValues()
	})
	ei.CustomEggMap = map[string]*ei.EggIncCustomEgg{
		"test-elr-1": {ID: "test-elr-1", Dimension: ei.GameModifier_EGG_LAYING_RATE, DimensionValue: []float64{1.05}},
		"test-elr-2": {ID: "test-elr-2", Dimension: ei.GameModifier_EGG_LAYING_RATE, DimensionValue: []float64{1.05}},
		"test-sr-1":  {ID: "test-sr-1", Dimension: ei.GameModifier_SHIPPING_CAPACITY, DimensionValue: []float64{1.05}},
		"test-sr-2":  {ID: "test-sr-2", Dimension: ei.GameModifier_SHIPPING_CAPACITY, DimensionValue: []float64{1.05}},
		"test-hab-1": {ID: "test-hab-1", Dimension: ei.GameModifier_HAB_CAPACITY, DimensionValue: []float64{1.05}},
		"test-ihr-1": {ID: "test-ihr-1", Dimension: ei.GameModifier_INTERNAL_HATCHERY_RATE, DimensionValue: []float64{1.05}},
	}
	ei.SetColleggtibleValues()

	if ei.EggIncContractsAll == nil {
		ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	}

	qb := ei.EggIncContract{
		ID:              "quant-blitz",
		Name:            "Quantum Blitz",
		EggName:         "quantum",
		MaxCoopSize:     3,
		LengthInSeconds: 1800,
		MinutesPerToken: 3,
		ChickenRuns:     2,
		TargetAmount:    []float64{1.4e9, 1.5e13, 1.3e14},
		ModifierSR:      1.0,
		ModifierELR:     1.0,
		ModifierHabCap:  1.0,
		ModifierIHR:     1.0,
		ContractVersion: 2,
		SeasonalScoring: ei.SeasonalScoringNerfed,
		Grade: func() []ei.ContractGrade {
			g := make([]ei.ContractGrade, 6)
			g[ei.Contract_GRADE_AAA] = ei.ContractGrade{
				TargetAmount:    []float64{1.4e9, 1.5e13, 1.3e14},
				LengthInSeconds: 1800,
			}
			return g
		}(),
	}

	est := getContractDurationEstimate(qb, qb.TargetAmount[len(qb.TargetAmount)-1], float64(qb.MaxCoopSize), qb.LengthInSeconds,
		qb.ModifierSR, qb.ModifierELR, qb.ModifierHabCap, false, DefaultLeggyTE)

	// Verify ordering: MaxGG < Max <= Lower < Upper < 30m
	if est.Lower >= est.Upper {
		t.Errorf("expected lower (%v) < upper (%v)", est.Lower, est.Upper)
	}
	if est.Max >= est.Lower {
		t.Errorf("expected max (%v) < lower (%v)", est.Max, est.Lower)
	}
	if est.MaxGG >= est.Max {
		t.Errorf("expected maxGG (%v) < max (%v)", est.MaxGG, est.Max)
	}
	if est.SIAB != est.Max {
		t.Errorf("expected SIAB (%v) == Max (%v) on quant-blitz since coop finishes before max habs", est.SIAB, est.Max)
	}

	// Verify exact parity with direct RunSRSandboxSimulation for Leggy TE=100 (5 tokens)
	leggyTokens, _ := calcLeggyBoost(DefaultLeggyTE)
	players := make([]bottools.SRSandboxPlayerInput, qb.MaxCoopSize)
	for i := 0; i < qb.MaxCoopSize; i++ {
		players[i] = bottools.SRSandboxPlayerInput{
			Name:         fmt.Sprintf("Player %d", i),
			Tokens:       int(leggyTokens),
			TE:           int(DefaultLeggyTE),
			Colleggtible: true,
			Sink:         i == qb.MaxCoopSize-1,
			Creator:      i == 0,
		}
	}
	simRes := bottools.RunSRSandboxSimulation(bottools.SRSandboxConfig{
		ContractName:      qb.Name,
		CRTRun:            true,
		TokenToggle:       true,
		GG:                false,
		CxpToggle:         true,
		JoinDelaySeconds:  20,
		MinPerTokenGift:   13,
		DurationSeconds:   float64(qb.LengthInSeconds),
		TargetEggAmount:   qb.TargetAmount[len(qb.TargetAmount)-1],
		TokenTimerMinutes: float64(qb.MinutesPerToken),
		ModifierType:      bottools.SRSandboxModHabSpace,
		ModifierMult:      1.0,
		BTVTarget:         1.875,
		Players:           players,
	})
	wantMax := time.Duration(simRes.CompletionTime / 3600.0 * float64(time.Hour))
	if math.Abs(est.Max.Seconds()-wantMax.Seconds()) > 0.01 {
		t.Errorf("leggy Max duration = %v, want SR Sandbox %v", est.Max, wantMax)
	}

	// Verify GetContractEstimateString output for TE=100 and TE=232
	qb.EstimatedDuration = est.Upper
	qb.EstimatedDurationLower = est.Lower
	qb.EstimatedDurationMax = est.Max
	qb.EstimatedDurationSIAB = est.SIAB
	qb.EstimatedDurationMaxGG = est.MaxGG
	qb.EstimatedDurationSIABGG = est.SIABGG
	ei.EggIncContractsAll["quant-blitz"] = qb

	estStr := GetContractEstimateString("quant-blitz", true, true)
	if !strings.Contains(estStr, "3.85 fair share") {
		t.Errorf("expected 3.85 fair share in output, got:\n%s", estStr)
	}
	if !strings.Contains(estStr, "Leggy Set: **9m**") {
		t.Errorf("expected Leggy Set: **9m** in output, got:\n%s", estStr)
	}
	if !strings.Contains(estStr, "(6") {
		t.Errorf("expected 6-token GG label in output, got:\n%s", estStr)
	}
	if !strings.Contains(estStr, "5<::> boost (6<::> for GG)") && !strings.Contains(estStr, "5🪙 boost (6🪙 for GG)") {
		t.Errorf("expected 5-token boost (6 for GG) in footer, got:\n%s", estStr)
	}

	estStr232 := GetContractEstimateString("quant-blitz", true, false, 232.0)
	if !strings.Contains(estStr232, "3.85 fair share") {
		t.Errorf("expected 3.85 fair share in TE=232 output, got:\n%s", estStr232)
	}
	if !strings.Contains(estStr232, "Leggy Set: **7m**") {
		t.Errorf("expected Leggy Set: **7m** in TE=232 output, got:\n%s", estStr232)
	}
	if !strings.Contains(estStr232, "4<::> boost.") && !strings.Contains(estStr232, "4🪙 boost.") {
		t.Errorf("expected 4-token boost in TE=232 footer, got:\n%s", estStr232)
	}
}

func TestRegularEstimateHabPopulationScaling(t *testing.T) {
	c := ei.EggIncContract{
		ID:              "test-regular-hab",
		Name:            "Regular Hab Test",
		MaxCoopSize:     10,
		LengthInSeconds: 7 * 86400,
		MinutesPerToken: 60,
		TargetAmount:    []float64{1e18},
		ModifierSR:      1.0,
		ModifierELR:     1.0,
		ModifierHabCap:  1.0,
	}

	// With 10 farmers and high deflectors, shipping is capped for both gusset=1.25 and gusset=1.0
	// if we compare same boundedELR (e.g. shipping-capped with 0.5x hab vs 1.0x hab at low ELR).
	// Specifically, on an ELR-capped contract (low hab modifier 0.5x), fewer chickens are needed to fill habs,
	// so boostTime should be smaller than if 14.175B were hardcoded.
	est := estimatePlayer{
		id:                "leggy_siab",
		deflectorBonus:    DefaultLeggyDeflectorBonus,
		boostTokens:       6.0,
		boostMultiplier:   calcBoostMulti(6.0),
		colELR:            1.0,
		colShip:           1.0,
		colHab:            1.0,
		colIHR:            1.0,
		calcMode:          modeStoneHuntMethod,
		metronome:         DefaultLeggyMetronome,
		compass:           DefaultLeggyCompass,
		gusset:            1.0,
		deliverySlots:     9.0,
		ihr:               DefaultLeggyIHR,
		te:                0,
		chalice:           DefaultLeggyChalice,
		monocle:           DefaultLeggyMonocle,
		ihrSlots:          DefaultLeggyIHRSlots,
		chickenRunPercent: DefaultLeggyChickenRunPercent,
		generousGifts:     1.0,
	}

	// On a 1-player contract with small egg target where ramp-up dominates,
	// gusset=1.0 (11.34B) should have shorter boostTime than gusset=1.25 (14.175B) when shipping-capped.
	estWithGusset := est
	estWithGusset.gusset = 1.25
	durNoGusset := calculateSingleEstimate(est, c, 1e15, 10, c.LengthInSeconds, 0.5, 1.0, 1.0, 9.0, false)
	durWithGusset := calculateSingleEstimate(estWithGusset, c, 1e15, 10, c.LengthInSeconds, 0.5, 1.0, 1.0, 9.0, false)
	if durNoGusset > durWithGusset+1e-9 {
		t.Errorf("shipping-capped boost duration with gusset=1.0 (%v h) should not exceed gusset=1.25 (%v h)", durNoGusset, durWithGusset)
	}
}

func TestTestContractTimeComparison(t *testing.T) {
	cmd := GetSlashTestContractTime("test-contract-time")
	if cmd.Name != "test-contract-time" {
		t.Errorf("expected command name test-contract-time, got %q", cmd.Name)
	}
	if cmd.GuildID == "" {
		t.Errorf("expected home-server GuildID to be set on test-contract-time command")
	}
	if cmd.DefaultMemberPermissions != nil {
		t.Errorf("expected DefaultMemberPermissions to be nil so anyone on the home guild can use it, got %v", *cmd.DefaultMemberPermissions)
	}

	origEggMap := ei.CustomEggMap
	t.Cleanup(func() {
		ei.CustomEggMap = origEggMap
		ei.SetColleggtibleValues()
	})
	ei.CustomEggMap = map[string]*ei.EggIncCustomEgg{
		"test-elr-1": {ID: "test-elr-1", Dimension: ei.GameModifier_EGG_LAYING_RATE, DimensionValue: []float64{1.05}},
		"test-elr-2": {ID: "test-elr-2", Dimension: ei.GameModifier_EGG_LAYING_RATE, DimensionValue: []float64{1.05}},
		"test-sr-1":  {ID: "test-sr-1", Dimension: ei.GameModifier_SHIPPING_CAPACITY, DimensionValue: []float64{1.05}},
		"test-sr-2":  {ID: "test-sr-2", Dimension: ei.GameModifier_SHIPPING_CAPACITY, DimensionValue: []float64{1.05}},
		"test-hab-1": {ID: "test-hab-1", Dimension: ei.GameModifier_HAB_CAPACITY, DimensionValue: []float64{1.05}},
		"test-ihr-1": {ID: "test-ihr-1", Dimension: ei.GameModifier_INTERNAL_HATCHERY_RATE, DimensionValue: []float64{1.05}},
	}
	ei.SetColleggtibleValues()

	if ei.EggIncContractsAll == nil {
		ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	}
	c := ei.EggIncContract{
		ID:              "test-compare-long",
		Name:            "Long Compare Test",
		EggName:         "medical",
		MaxCoopSize:     5,
		LengthInSeconds: 7 * 86400,
		MinutesPerToken: 60,
		ChickenRuns:     4,
		TargetAmount:    []float64{500e15},
		ModifierSR:      1.0,
		ModifierELR:     1.0,
		ModifierHabCap:  1.0,
		ModifierIHR:     1.0,
		ContractVersion: 2,
		SeasonalScoring: ei.SeasonalScoringNerfed,
		Grade: func() []ei.ContractGrade {
			g := make([]ei.ContractGrade, 6)
			g[ei.Contract_GRADE_AAA] = ei.ContractGrade{
				TargetAmount:    []float64{500e15},
				LengthInSeconds: 7 * 86400,
			}
			return g
		}(),
	}
	est := getContractDurationEstimate(c, c.TargetAmount[0], float64(c.MaxCoopSize), c.LengthInSeconds,
		c.ModifierSR, c.ModifierELR, c.ModifierHabCap, false, DefaultLeggyTE)
	c.EstimatedDuration = est.Upper
	c.EstimatedDurationLower = est.Lower
	c.EstimatedDurationMax = est.Max
	c.EstimatedDurationSIAB = est.SIAB
	c.EstimatedDurationMaxGG = est.MaxGG
	c.EstimatedDurationSIABGG = est.SIABGG
	ei.EggIncContractsAll[c.ID] = c

	out := GetTestContractEstimateComparison(c.ID, true, true)
	for _, want := range []string{
		"Long Compare Test",
		"SR Sandbox On-Demand Comparison",
		"Upper (basic)",
		"Lower (solid)",
		"Leggy SIAB",
		"Leggy GG",
		"Leggy SR Sandbox:",
		"P0 (Creator):",
		"Sink:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected comparison output to contain %q, got:\n%s", want, out)
		}
	}
}

/*
func TestQuantBlitzEstimate(t *testing.T) {
	LoadContractData("../../ttbb-data/ei-contracts.json")
	c, ok := ei.EggIncContractsAll["quant-blitz"]
	if !ok {
		t.Fatalf("quant-blitz not found")
	}

	if c.EstimatedDurationLower >= c.EstimatedDuration {
		t.Errorf("expected lower duration (%v) < upper duration (%v)", c.EstimatedDurationLower, c.EstimatedDuration)
	}
	if c.EstimatedDurationMax >= c.EstimatedDurationLower {
		t.Errorf("expected max duration (%v) < lower duration (%v)", c.EstimatedDurationMax, c.EstimatedDurationLower)
	}
	if c.EstimatedDurationMax > 20*time.Minute {
		t.Errorf("expected max duration (%v) to be under 20m", c.EstimatedDurationMax)
	}

	estStr := GetContractEstimateString("quant-blitz", true, false)
	t.Logf("estStr:\n%s", estStr)
	if !strings.Contains(estStr, "3.85 fair share") {
		t.Errorf("expected GetContractEstimateString output to contain '3.85 fair share', got:\n%s", estStr)
	}
	if !strings.Contains(estStr, "Leggy Set: **10m**") {
		t.Errorf("expected GetContractEstimateString output to contain 'Leggy Set: **10m**', got:\n%s", estStr)
	}
	if !strings.Contains(estStr, "8🪙 boost") && !strings.Contains(estStr, "8<::> boost") {
		t.Errorf("expected GetContractEstimateString output to contain '8 token boost', got:\n%s", estStr)
	}

	estStrOverride := GetContractEstimateString("quant-blitz", true, false, 232.0)
	if !strings.Contains(estStrOverride, "3.85 fair share") {
		t.Errorf("expected GetContractEstimateString (TE=232) output to contain '3.85 fair share', got:\n%s", estStrOverride)
	}
	if !strings.Contains(estStrOverride, "Leggy Set: **8m**") {
		t.Errorf("expected GetContractEstimateString (TE=232) output to contain 'Leggy Set: **8m**', got:\n%s", estStrOverride)
	}
}

func TestInspectQuantBlitzAcl(t *testing.T) {
	fname := "../../ttbb-data/pb-completed/quant-blitz-acl.pb"
	protoDataBytes, err := os.ReadFile(fname)
	if err != nil {
		t.Fatalf("failed to read file: %v", err)
	}
	gzReader, err := gzip.NewReader(bytes.NewReader(protoDataBytes))
	if err != nil {
		t.Fatalf("failed to gzip reader: %v", err)
	}
	decompressedBytes, err := io.ReadAll(gzReader)
	_ = gzReader.Close()
	if err != nil {
		t.Fatalf("failed to read decompressed: %v", err)
	}

	enc := base64.StdEncoding
	decodedAuthBuf := &ei.AuthenticatedMessage{}
	rawDecodedText, err := enc.DecodeString(string(decompressedBytes))
	if err != nil {
		t.Fatalf("failed to b64 decode: %v", err)
	}
	err = proto.Unmarshal(rawDecodedText, decodedAuthBuf)
	if err != nil {
		t.Fatalf("failed to unmarshal auth: %v", err)
	}

	if decodedAuthBuf.GetCompressed() {
		gr, zerr := zlib.NewReader(bytes.NewReader(decodedAuthBuf.Message))
		if zerr != nil {
			t.Fatalf("failed zlib: %v", zerr)
		}
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, gr)
		_ = gr.Close()
		decodedAuthBuf.Message = buf.Bytes()
	}

	status := &ei.ContractCoopStatusResponse{}
	err = proto.Unmarshal(decodedAuthBuf.Message, status)
	if err != nil {
		t.Fatalf("failed to unmarshal coop status: %v", err)
	}

	if status.GetContractIdentifier() != "quant-blitz" {
		t.Errorf("expected contract quant-blitz, got %s", status.GetContractIdentifier())
	}
	if status.GetTotalAmount() < 1.3e14 {
		t.Errorf("expected total amount >= 1.3e14, got %f", status.GetTotalAmount())
	}

	contributors := status.GetContributors()
	if len(contributors) != 3 {
		t.Fatalf("expected 3 contributors, got %d", len(contributors))
	}

	c0 := contributors[0]
	farm := c0.GetFarmInfo()
	var totalPop uint64
	for _, p := range farm.GetHabPopulation() {
		totalPop += p
	}
	var boosts []string
	for _, b := range farm.GetActiveBoosts() {
		boosts = append(boosts, fmt.Sprintf("%s(timeRemaining=%.1f)", b.GetBoostId(), b.GetTimeRemaining()))
	}
	t.Logf("Contributor 0: totalPop=%d, contribRate=%.3e (%.2f q/hr), activeBoosts=%v",
		totalPop, c0.GetContributionRate(), c0.GetContributionRate()*3600/1e15, boosts)

	for i, c := range contributors {

		t.Logf("--- Contributor %d (%s) ---", i, c.GetUserName())
		farm := c.GetFarmInfo()
		var artStr []string
		if farm != nil {
			for _, a := range farm.GetEquippedArtifacts() {
				var stones []string
				for _, s := range a.GetStones() {
					stones = append(stones, fmt.Sprintf("%s(L%d)", s.GetName(), s.GetLevel()))
				}
				artStr = append(artStr, fmt.Sprintf("%s(R%d,stones=%v)", a.GetSpec().GetName(), a.GetSpec().GetRarity(), stones))
			}
			t.Logf("  Artifacts: %v", artStr)
		}

		for _, b := range c.GetBuffHistory() {
			t.Logf("  Buff: time=%.1f, defl=%.2f, siab=%.2f",
				b.GetServerTimestamp(), b.GetEggLayingRate(), b.GetEarnings())
		}

	}

	fraction := c0.GetContributionAmount() / status.GetTotalAmount()
	if fraction < 0.95 {
		t.Errorf("expected contributor 0 fraction >= 0.95, got %f", fraction)
	}

	// When goals are achieved, SecondsRemaining_now = SecondsRemaining_completion - SecondsSinceAllGoalsAchieved
	// So SecondsRemaining_completion = SecondsSinceAchieved + SecondsRemaining
	// completionSec = 1800 - (SecondsSinceAchieved + SecondsRemaining)
	completionSec := 1800.0 - (status.GetSecondsSinceAllGoalsAchieved() + status.GetSecondsRemaining())
	t.Logf("Computed completion duration: %.1fs (%.1fm)", completionSec, completionSec/60.0)
	if completionSec < 630 || completionSec > 640 {
		t.Errorf("expected completion around 635s (10.5m), got %f", completionSec)
	}
}

func TestQuantBlitzAclScore(t *testing.T) {
	LoadContractData("../../ttbb-data/ei-contracts.json")
	c := ei.EggIncContractsAll["quant-blitz"]
	_ = getContractDurationEstimate(c, c.TargetAmount[len(c.TargetAmount)-1], float64(c.MaxCoopSize), c.LengthInSeconds,
		c.ModifierSR, c.ModifierELR, c.ModifierHabCap, true, 100)

	estScore := getContractScoreEstimateWithDuration(c, ei.Contract_GRADE_AAA,
		635*time.Second,
		3.85,
		100, 10,
		32, 0,
		2,
		100, 5)

	if estScore < 14000 {
		t.Errorf("expected high score estimate for 10.5m run with fairShare 3.85, got %d", estScore)
	}
}
*/
