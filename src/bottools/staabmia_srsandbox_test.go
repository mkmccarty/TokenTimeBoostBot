package bottools

import (
	"bytes"
	"image/png"
	"math"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

func setupTestColleggtibles(t *testing.T) {
	t.Helper()
	origMap := ei.CustomEggMap
	t.Cleanup(func() {
		ei.CustomEggMap = origMap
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
}

func TestRunSRSandboxSimulationBasicCoop(t *testing.T) {
	setupTestColleggtibles(t)
	cfg := SRSandboxConfig{
		ContractName:      "Test Speedrun",
		CRTRun:            true,
		TokenToggle:       true,
		GG:                false,
		EarlySwap:         false,
		CxpToggle:         true,
		JoinDelaySeconds:  20,
		MinPerTokenGift:   13,
		DurationSeconds:   7 * 86400,
		TargetEggAmount:   500e15,
		TokenTimerMinutes: 60,
		ModifierType:      SRSandboxModHabSpace,
		ModifierMult:      1.0,
		BTVTarget:         1.875,
		Players: []SRSandboxPlayerInput{
			{Name: "Player 0", Tokens: 5, TE: 50, Colleggtible: true, Creator: true},
			{Name: "Player 1", Tokens: 5, TE: 50, Colleggtible: true},
			{Name: "Player 2", Tokens: 5, TE: 50, Colleggtible: true},
			{Name: "Player 3", Tokens: 5, TE: 50, Colleggtible: true, Sink: true},
		},
	}

	res, tableData, imgBytes, err := GenerateSRSandboxResultsImage(cfg)
	if err != nil {
		t.Fatalf("GenerateSRSandboxResultsImage failed: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected contract to succeed, got Success=false")
	}
	if res.CompletionTime <= 0 || res.CompletionTime >= cfg.DurationSeconds {
		t.Fatalf("unexpected completion time: %v", res.CompletionTime)
	}
	if res.TotalDeflector != 80 {
		t.Fatalf("expected total deflector 80%%, got %.1f%%", res.TotalDeflector)
	}
	// Exact parity assertions against https://srsandbox-staabmia.netlify.app/scripts.js (v=2026-11-30j)
	if got := srFormatRateQHr(res.CoopRate); got != "60.190185" {
		t.Errorf("CoopRate = %s, want 60.190185", got)
	}
	if got := FormatSRSandboxDuration(res.CompletionTime); got != "9hrs, 7min, 53s" {
		t.Errorf("CompletionTime = %q, want %q", got, "9hrs, 7min, 53s")
	}
	if res.MaxCS != 91135 {
		t.Errorf("MaxCS = %.0f, want 91135", res.MaxCS)
	}
	if got := srFormatRounded(res.MeanCS, 2); got != "90865.67" {
		t.Errorf("MeanCS = %s, want 90865.67", got)
	}
	if res.UnusedDeflector != 0 {
		t.Errorf("UnusedDeflector = %.0f, want 0", res.UnusedDeflector)
	}
	if len(res.Players) != 4 {
		t.Fatalf("expected 4 player results, got %d", len(res.Players))
	}
	wantCS := []float64{91135, 90867, 90595, 90372}
	wantTTB := []string{"13min, 0s", "29min, 15s", "45min, 30s", "1hr, 0s"}
	wantBT := []string{"18min, 41s", "18min, 18s", "17min, 55s", "16min, 7s"}
	wantTW := []string{"0.663603", "0.66646", "0.669316", "0.671604"}
	for i, p := range res.Players {
		if p.CS != wantCS[i] {
			t.Errorf("player %d CS = %.0f, want %.0f", i, p.CS, wantCS[i])
		}
		if got := FormatSRSandboxDuration(p.TimeToBoost); got != wantTTB[i] {
			t.Errorf("player %d TimeToBoost = %q, want %q", i, got, wantTTB[i])
		}
		if got := FormatSRSandboxDuration(p.BoostingTime); got != wantBT[i] {
			t.Errorf("player %d BoostingTime = %q, want %q", i, got, wantBT[i])
		}
		if got := srFormatRounded(p.Teamwork, 6); got != wantTW[i] {
			t.Errorf("player %d Teamwork = %s, want %s", i, got, wantTW[i])
		}
		if got := srFormatRateQHr(p.LayRate); got != "15.047546" {
			t.Errorf("player %d LayRate = %s, want 15.047546", i, got)
		}
		if got := srFormatRateQHr(p.ShipRate); got != "15.087062" {
			t.Errorf("player %d ShipRate = %s, want 15.087062", i, got)
		}
		if p.NumTach != 5 || p.NumQuant != 5 {
			t.Errorf("player %d stones = %dT/%dQ, want 5T/5Q", i, p.NumTach, p.NumQuant)
		}
	}
	if len(tableData.CoopRows) != 1 || len(tableData.PlayerRows) != 4 {
		t.Fatalf("unexpected table row counts: coop=%d players=%d", len(tableData.CoopRows), len(tableData.PlayerRows))
	}
	if tableData.FooterNote == "" {
		t.Errorf("expected FooterNote citing staabmia site")
	}

	img, err := png.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		t.Fatalf("failed to decode rendered PNG: %v", err)
	}
	if img.Bounds().Dx() < 400 || img.Bounds().Dy() < 150 {
		t.Fatalf("unexpected PNG dimensions: %dx%d", img.Bounds().Dx(), img.Bounds().Dy())
	}
}

func TestRunSRSandboxSimulationWithSIAB(t *testing.T) {
	setupTestColleggtibles(t)
	// Player 0 equips T4L SIAB in Metro slot (index 11) and swaps mid-contract.
	cfg := SRSandboxConfig{
		ContractName:      "SIAB Test",
		CRTRun:            true,
		TokenToggle:       true,
		CxpToggle:         true,
		JoinDelaySeconds:  20,
		MinPerTokenGift:   13,
		DurationSeconds:   7 * 86400,
		TargetEggAmount:   1.5e18,
		TokenTimerMinutes: 60,
		ModifierType:      SRSandboxModHabSpace,
		ModifierMult:      1.0,
		BTVTarget:         1.875,
		Players: []SRSandboxPlayerInput{
			{Name: "Player 0", Tokens: 6, TE: 50, Colleggtible: true, Creator: true, MetroIdx: 11},
			{Name: "Player 1", Tokens: 6, TE: 50, Colleggtible: true},
			{Name: "Player 2", Tokens: 6, TE: 50, Colleggtible: true},
			{Name: "Player 3", Tokens: 6, TE: 50, Colleggtible: true},
		},
	}

	res, tableData, imgBytes, err := GenerateSRSandboxResultsImage(cfg)
	if err != nil {
		t.Fatalf("GenerateSRSandboxResultsImage failed: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected SIAB contract to succeed")
	}
	if !res.SIABActive {
		t.Fatalf("expected SIABActive=true")
	}
	if got := srFormatRateQHr(res.CoopRate); got != "57.554802" {
		t.Errorf("SIAB CoopRate = %s, want 57.554802", got)
	}
	if got := FormatSRSandboxDuration(res.CompletionTime); got != "1day, 2hrs, 52min, 55s" {
		t.Errorf("SIAB CompletionTime = %q, want %q", got, "1day, 2hrs, 52min, 55s")
	}
	if res.MaxCS != 70101 {
		t.Errorf("SIAB MaxCS = %.0f, want 70101", res.MaxCS)
	}
	if got := srFormatRounded(res.MeanCS, 2); got != "69980.5" {
		t.Errorf("SIAB MeanCS = %s, want 69980.5", got)
	}
	wantCS := []float64{69808, 70101, 70021, 69992}
	for i, p := range res.Players {
		if p.CS != wantCS[i] {
			t.Errorf("SIAB player %d CS = %.0f, want %.0f", i, p.CS, wantCS[i])
		}
	}
	if tableData.SIABNote == "" {
		t.Fatalf("expected non-empty SIABNote")
	}
	if _, err := png.Decode(bytes.NewReader(imgBytes)); err != nil {
		t.Fatalf("failed to decode SIAB PNG: %v", err)
	}
}

func TestRunSRSandboxSimulationFailure(t *testing.T) {
	cfg := SRSandboxConfig{
		ContractName:      "Impossible",
		CRTRun:            true,
		TokenToggle:       true,
		CxpToggle:         true,
		JoinDelaySeconds:  20,
		MinPerTokenGift:   13,
		DurationSeconds:   3600, // 1 hour
		TargetEggAmount:   1e20, // way too high
		TokenTimerMinutes: 60,
		ModifierType:      SRSandboxModHabSpace,
		ModifierMult:      1.0,
		BTVTarget:         1.875,
		Players: []SRSandboxPlayerInput{
			{Name: "Player 0", Tokens: 5, TE: 50, Colleggtible: true, Creator: true},
		},
	}

	res, tableData, imgBytes, err := GenerateSRSandboxResultsImage(cfg)
	if err != nil {
		t.Fatalf("GenerateSRSandboxResultsImage failed: %v", err)
	}
	if res.Success {
		t.Fatalf("expected contract to fail")
	}
	if tableData.Success {
		t.Fatalf("expected tableData.Success=false")
	}
	if _, err := png.Decode(bytes.NewReader(imgBytes)); err != nil {
		t.Fatalf("failed to decode failure PNG: %v", err)
	}
}

func TestRunSRSandboxSimulationLegacySinkMirrorCreator(t *testing.T) {
	setupTestColleggtibles(t)
	cfg := SRSandboxConfig{
		ContractName:      "Legacy Staged Test",
		CRTRun:            true,
		TokenToggle:       true,
		GG:                true,
		EarlySwap:         true,
		CxpToggle:         false,
		JoinDelaySeconds:  60,
		MinPerTokenGift:   13,
		DurationSeconds:   7 * 86400,
		TargetEggAmount:   600e15,
		TokenTimerMinutes: 60,
		ModifierType:      SRSandboxModHabSpace,
		ModifierMult:      1.0,
		BTVTarget:         2.0,
		Players: []SRSandboxPlayerInput{
			{Name: "Player 0", Tokens: 8, TE: 100, Colleggtible: true, Mirror: true},
			{Name: "Player 1", Tokens: 6, TE: 80, Colleggtible: true},
			{Name: "Player 2", Tokens: 4, TE: 50, Colleggtible: true, Creator: true},
			{Name: "Player 3", Tokens: 12, TE: 200, Colleggtible: true, Sink: true},
		},
	}

	res := RunSRSandboxSimulation(cfg)
	if !res.Success {
		t.Fatalf("expected contract to succeed")
	}
	if got := FormatSRSandboxDuration(res.CompletionTime); got != "10hrs, 30min, 56s" {
		t.Errorf("CompletionTime = %q, want %q", got, "10hrs, 30min, 56s")
	}
	if res.MaxCS != 93201 {
		t.Errorf("MaxCS = %.0f, want 93201", res.MaxCS)
	}
	if got := srFormatRounded(res.MeanCS, 2); got != "92999.33" {
		t.Errorf("MeanCS = %s, want 92999.33", got)
	}
	wantCS := []float64{93201, 93052, 92745, 86902}
	wantTTB := []string{"9min, 45s", "19min, 30s", "29min, 15s", "35min, 45s"}
	wantBT := []string{"5min, 40s", "8min, 43s", "33min, 6s", "6min, 4s"}
	wantTW := []string{"1.240727", "1.244729", "1.256346", "0.827935"}
	for i, p := range res.Players {
		if p.CS != wantCS[i] {
			t.Errorf("player %d CS = %.0f, want %.0f", i, p.CS, wantCS[i])
		}
		if got := FormatSRSandboxDuration(p.TimeToBoost); got != wantTTB[i] {
			t.Errorf("player %d TimeToBoost = %q, want %q", i, got, wantTTB[i])
		}
		if got := FormatSRSandboxDuration(p.BoostingTime); got != wantBT[i] {
			t.Errorf("player %d BoostingTime = %q, want %q", i, got, wantBT[i])
		}
		if got := srFormatRounded(p.Teamwork, 6); got != wantTW[i] {
			t.Errorf("player %d Teamwork = %s, want %s", i, got, wantTW[i])
		}
	}
}

func TestFormatSRSandboxHelpers(t *testing.T) {
	if got := FormatSRSandboxDuration(59.6); got != "1min, 0s" {
		t.Errorf("FormatSRSandboxDuration(59.6) = %q, want %q", got, "1min, 0s")
	}
	if got := FormatSRSandboxDuration(90061); got != "1day, 1hr, 1min, 1s" {
		t.Errorf("FormatSRSandboxDuration(90061) = %q, want %q", got, "1day, 1hr, 1min, 1s")
	}
	if got := FormatSRSandboxDuration(180122); got != "2days, 2hrs, 2min, 2s" {
		t.Errorf("FormatSRSandboxDuration(180122) = %q, want %q", got, "2days, 2hrs, 2min, 2s")
	}
	if got := FormatSRSandboxComma(14883750000); got != "14,883,750,000" {
		t.Errorf("FormatSRSandboxComma(14883750000) = %q, want %q", got, "14,883,750,000")
	}
	if got := FormatSRSandboxComma(9999); got != "9999" {
		t.Errorf("FormatSRSandboxComma(9999) = %q, want %q", got, "9999")
	}
	if got := srCalcSinkCR(4, 7); got != 21 {
		t.Errorf("srCalcSinkCR(4, 7) = %d, want 21", got)
	}
	if got := math.Round(srGetTeamwork(1.875, 4, 7, 20, 10, true)*1e6) / 1e6; got != 0.756579 {
		t.Errorf("srGetTeamwork new2p0 = %v, want 0.756579", got)
	}
	if got := UnescapeDiscordMarkdown(`Is\_a\_plant\*`); got != `Is_a_plant*` {
		t.Errorf("UnescapeDiscordMarkdown = %q, want %q", got, `Is_a_plant*`)
	}
}

func TestRunSRSandboxDynamicColleggtibles(t *testing.T) {
	origMap := ei.CustomEggMap
	t.Cleanup(func() {
		ei.CustomEggMap = origMap
		ei.SetColleggtibleValues()
	})

	cfg := SRSandboxConfig{
		ContractName:      "Dynamic Colleggtibles Test",
		CRTRun:            true,
		TokenToggle:       true,
		CxpToggle:         true,
		JoinDelaySeconds:  20,
		MinPerTokenGift:   13,
		DurationSeconds:   7 * 86400,
		TargetEggAmount:   500e15,
		TokenTimerMinutes: 60,
		ModifierType:      SRSandboxModHabSpace,
		ModifierMult:      1.0,
		BTVTarget:         1.875,
		Players: []SRSandboxPlayerInput{
			{Name: "Player 0", Tokens: 5, TE: 50, Colleggtible: true, Creator: true},
			{Name: "Player 1", Tokens: 5, TE: 50, Colleggtible: true},
			{Name: "Player 2", Tokens: 5, TE: 50, Colleggtible: true},
			{Name: "Player 3", Tokens: 5, TE: 50, Colleggtible: true, Sink: true},
		},
	}

	// Baseline with default identity colleggtibles (1.0)
	ei.CustomEggMap = map[string]*ei.EggIncCustomEgg{}
	ei.SetColleggtibleValues()
	baseRes := RunSRSandboxSimulation(cfg)

	// Add higher dynamic colleggtibles (e.g. a future 1.20x ELR, 1.20x SR, 1.15x Hab, 1.15x IHR)
	ei.CustomEggMap = map[string]*ei.EggIncCustomEgg{
		"test-elr": {ID: "test-elr", Dimension: ei.GameModifier_EGG_LAYING_RATE, DimensionValue: []float64{1.20}},
		"test-sr":  {ID: "test-sr", Dimension: ei.GameModifier_SHIPPING_CAPACITY, DimensionValue: []float64{1.20}},
		"test-hab": {ID: "test-hab", Dimension: ei.GameModifier_HAB_CAPACITY, DimensionValue: []float64{1.15}},
		"test-ihr": {ID: "test-ihr", Dimension: ei.GameModifier_INTERNAL_HATCHERY_RATE, DimensionValue: []float64{1.15}},
	}
	ei.SetColleggtibleValues()
	boostedRes := RunSRSandboxSimulation(cfg)

	if boostedRes.CoopRate <= baseRes.CoopRate {
		t.Errorf("expected higher CoopRate with larger dynamic colleggtibles: boosted=%.3e <= base=%.3e", boostedRes.CoopRate, baseRes.CoopRate)
	}
	if boostedRes.CompletionTime >= baseRes.CompletionTime {
		t.Errorf("expected faster CompletionTime with larger dynamic colleggtibles: boosted=%.1fs >= base=%.1fs", boostedRes.CompletionTime, baseRes.CompletionTime)
	}
	habMult := 1.15
	wantMaxChickens := math.Floor(srBaseChickens * 1.25 * habMult)
	if boostedRes.Players[0].MaxChickens != wantMaxChickens {
		t.Errorf("MaxChickens = %.0f, want %.0f", boostedRes.Players[0].MaxChickens, wantMaxChickens)
	}
}
