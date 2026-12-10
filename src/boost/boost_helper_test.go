package boost

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

func extractActionRowButtons(components []dc.LayoutComponent) []dc.Button {
	var buttons []dc.Button
	for _, comp := range components {
		row, ok := comp.(dc.ActionRow)
		if !ok {
			continue
		}
		for _, ic := range row.Components {
			if btn, ok := ic.(dc.Button); ok {
				buttons = append(buttons, btn)
			}
		}
	}
	return buttons
}

func extractSelectMenus(components []dc.LayoutComponent) []dc.SelectMenu {
	var menus []dc.SelectMenu
	for _, comp := range components {
		row, ok := comp.(dc.ActionRow)
		if !ok {
			continue
		}
		for _, ic := range row.Components {
			if sm, ok := ic.(dc.SelectMenu); ok {
				menus = append(menus, sm)
			}
		}
	}
	return menus
}

func TestGetSlashBoostHelperCommand_UserAndGuildShape(t *testing.T) {
	cmd := GetSlashBoostHelperCommand("boost-helper")
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	if cmd.Name != "boost-helper" {
		t.Errorf("expected name 'boost-helper', got %q", cmd.Name)
	}
	if !slices.Contains(cmd.Contexts, dc.ContextGuild) ||
		!slices.Contains(cmd.Contexts, dc.ContextBotDM) ||
		!slices.Contains(cmd.Contexts, dc.ContextPrivateChannel) {
		t.Errorf("expected guild, bot DM, and private channel contexts, got %+v", cmd.Contexts)
	}
	if !slices.Contains(cmd.IntegrationTypes, dc.IntegrationGuildInstall) ||
		!slices.Contains(cmd.IntegrationTypes, dc.IntegrationUserInstall) {
		t.Errorf("expected both guild and user install integration types, got %+v", cmd.IntegrationTypes)
	}

	if len(cmd.Options) != 2 {
		t.Fatalf("expected 2 options (contract-id and coop-id), got %d", len(cmd.Options))
	}
	contractOpt, ok := cmd.Options[0].(dc.StringOption)
	if !ok || contractOpt.Name != "contract-id" || !contractOpt.Required || !contractOpt.Autocomplete {
		t.Errorf("expected required autocomplete string option 'contract-id', got %+v", cmd.Options[0])
	}
	coopOpt, ok := cmd.Options[1].(dc.StringOption)
	if !ok || coopOpt.Name != "coop-id" || !coopOpt.Required {
		t.Errorf("expected required string option 'coop-id', got %+v", cmd.Options[1])
	}
}

func TestHandleBoostHelperAutoComplete_ActiveContractsOnly(t *testing.T) {
	ei.EggIncContractsMutex.Lock()
	origActive := ei.EggIncContracts
	origAll := ei.EggIncContractsAll

	activeC := ei.EggIncContract{
		ID:        "active-egg-run",
		Name:      "Active Egg Run",
		ValidFrom: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
	predictedC := ei.EggIncContract{
		ID:        "predicted-egg-run",
		Name:      "Predicted Egg Run",
		Predicted: true,
		ValidFrom: time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC),
	}
	pastC := ei.EggIncContract{
		ID:        "past-egg-run",
		Name:      "Past Egg Run",
		ValidFrom: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	ei.EggIncContracts = []ei.EggIncContract{activeC, predictedC}
	ei.EggIncContractsAll = map[string]ei.EggIncContract{
		activeC.ID: activeC,
		pastC.ID:   pastC,
	}
	ei.EggIncContractsMutex.Unlock()
	defer func() {
		ei.EggIncContractsMutex.Lock()
		ei.EggIncContracts = origActive
		ei.EggIncContractsAll = origAll
		ei.EggIncContractsMutex.Unlock()
	}()

	ev := dctest.AutocompleteEvent("boost-helper", "contract-id", "egg")
	HandleBoostHelperAutoComplete(ev)

	if len(ev.LastChoices) != 1 || ev.LastChoices[0].Value != "active-egg-run" {
		t.Fatalf("expected only active non-predicted contract 'active-egg-run', got %+v", ev.LastChoices)
	}
}

func TestHandleBoostHelperCommand_VerifiedActiveBoostAndRefresh(t *testing.T) {
	callerID := "4" // matches default dctest.CommandEvent user ID
	farmerstate.SetMiscSettingString(callerID, "ei_ign", "AlphaFarmer")
	defer farmerstate.SetMiscSettingString(callerID, "ei_ign", "")

	ei.EggIncContractsMutex.Lock()
	origAll := ei.EggIncContractsAll
	ei.EggIncContractsAll = map[string]ei.EggIncContract{
		"One-Wheel-EggR": {
			ID:          "One-Wheel-EggR",
			Name:        "One Wheel",
			MaxCoopSize: 4,
			ModifierELR: 1.0,
			ModifierSR:  1.0,
		},
	}
	ei.EggIncContractsMutex.Unlock()
	defer func() {
		ei.EggIncContractsMutex.Lock()
		ei.EggIncContractsAll = origAll
		ei.EggIncContractsMutex.Unlock()
	}()

	origFetch := getBoostHelperCoopStatus
	defer func() {
		getBoostHelperCoopStatus = origFetch
	}()

	var bypassCalls []bool
	var seenContractID string
	currentPop := 2_000_000_000.0

	getBoostHelperCoopStatus = func(contractID, coopID, eeidOverride string, bypassCache bool) (*ei.ContractCoopStatusResponse, error) {
		bypassCalls = append(bypassCalls, bypassCache)
		seenContractID = contractID

		okStatus := ei.ContractCoopStatusResponse_NO_ERROR
		deflName := ei.ArtifactSpec_TACHYON_DEFLECTOR
		lvlT4 := ei.ArtifactSpec_GREATER
		rarLeg := ei.ArtifactSpec_LEGENDARY
		rarEpic := ei.ArtifactSpec_EPIC
		remSec := 540.0
		rawTs := -15.0
		eot := uint32(50)
		pA := "AlphaFarmer"
		pB := "BravoFarmer"
		pC := "CharlieFarmer"
		pop := currentPop

		return &ei.ContractCoopStatusResponse{
			ResponseStatus: &okStatus,
			CoopIdentifier: new("coop-alpha"),
			Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
				{
					UserName: &pA,
					Eot:      &eot,
					ProductionParams: &ei.FarmProductionParams{
						FarmPopulation: &pop,
					},
					FarmInfo: &ei.PlayerFarmInfo{
						Timestamp: &rawTs,
						ActiveBoosts: []*ei.Backup_ActiveBoost{
							{BoostId: new("tachyon_prism_orange"), TimeRemaining: &remSec},
							{BoostId: new("boost_beacon_blue"), TimeRemaining: &remSec},
							{BoostId: new("boost_beacon_blue"), TimeRemaining: &remSec},
							{BoostId: new("tachyon_prism_blue_big"), TimeRemaining: &remSec},
							{BoostId: new("tachyon_prism_blue_big"), TimeRemaining: &remSec},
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
			},
		}, nil
	}

	// Pass lowercase contract-id to verify canonical casing preservation
	cmdEv := dctest.CommandEvent("boost-helper",
		dctest.StringOption{Name: "contract-id", Value: "one-wheel-eggr"},
		dctest.StringOption{Name: "coop-id", Value: "COOP-ALPHA"},
	)
	HandleBoostHelperCommand(cmdEv)

	if seenContractID != "One-Wheel-EggR" {
		t.Errorf("expected canonical contract-id 'One-Wheel-EggR', got %q", seenContractID)
	}
	if len(bypassCalls) != 1 || bypassCalls[0] != false {
		t.Fatalf("expected initial call with bypassCache=false, got %+v", bypassCalls)
	}
	if cmdEv.LastFollowup == nil || !cmdEv.LastFollowup.Ephemeral {
		t.Fatalf("expected ephemeral followup response, got %+v", cmdEv.LastFollowup)
	}

	txt := cmdEv.LastFollowup.Text()
	firstLine := strings.SplitN(txt, "\n", 2)[0]
	wantCarpetURL := "https://eicoop-carpet.netlify.app/One-Wheel-EggR/coop-alpha"
	if !strings.Contains(firstLine, wantCarpetURL) {
		t.Errorf("expected top line of output to contain wasmegg carpet link %q, got %q", wantCarpetURL, firstLine)
	}
	for _, want := range []string{
		"## 🚀 Boost Schedule for <@" + callerID + "> (6 ",
		"(verified)",
		"`39%` (actual)",
		"**Post-Boost Delivery Set:**",
		"**Schedule:**",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("expected schedule output to contain %q, got:\n%s", want, txt)
		}
	}

	buttons := extractActionRowButtons(cmdEv.LastFollowup.Components)
	if len(buttons) != 4 {
		t.Fatalf("expected 4 buttons (Refresh, CS Estimate, Contract Watch, Close), got %d", len(buttons))
	}
	refreshBtn := buttons[0]
	if refreshBtn.Label != "Refresh" {
		t.Errorf("expected first button to be Refresh, got %q", refreshBtn.Label)
	}
	for _, b := range buttons {
		if b.Label == "-1 Token" || b.Label == "+1 Token" {
			t.Errorf("did not expect token button %q when paid boosts are verified", b.Label)
		}
	}

	// Advance population to exceed CR threshold and press Refresh
	currentPop = 11_000_000_000.0
	refreshEv := dctest.ComponentButtonEventWithUser(refreshBtn.CustomID, callerID)
	HandleBoostHelperButtons(refreshEv)

	if len(bypassCalls) != 2 || bypassCalls[1] != true {
		t.Fatalf("expected Refresh button to fetch with bypassCache=true, got %+v", bypassCalls)
	}
	if refreshEv.LastResponse == nil {
		t.Fatal("expected Refresh interaction to update message")
	}
	refreshedTxt := refreshEv.LastResponse.Text()
	if !strings.Contains(refreshedTxt, "Ready now! — Request CR") {
		t.Errorf("expected refreshed message to reflect updated population at CR threshold, got:\n%s", refreshedTxt)
	}

	// Evict in-memory sessions to verify stateless fallback recovery on Refresh after bot restart
	boostHelperSessionsMu.Lock()
	boostHelperSessions = make(map[string]*boostHelperSession)
	boostHelperSessionsMu.Unlock()

	restartRefreshEv := dctest.ComponentButtonEventWithUser(refreshBtn.CustomID, callerID)
	HandleBoostHelperButtons(restartRefreshEv)
	if restartRefreshEv.LastResponse == nil || !strings.Contains(restartRefreshEv.LastResponse.Text(), "Boost Schedule") {
		t.Fatalf("expected Refresh to recover cleanly even if session map was cleared, got %+v", restartRefreshEv.LastResponse)
	}
}

func TestHandleBoostHelperCommand_PreBoostTokenAdjustmentAndNoFalseOfflineBoost(t *testing.T) {
	callerID := "4"
	farmerstate.SetMiscSettingString(callerID, "ei_ign", "PreBoostFarmer")
	defer farmerstate.SetMiscSettingString(callerID, "ei_ign", "")

	origFetch := getBoostHelperCoopStatus
	defer func() {
		getBoostHelperCoopStatus = origFetch
	}()

	getBoostHelperCoopStatus = func(contractID, coopID, eeidOverride string, bypassCache bool) (*ei.ContractCoopStatusResponse, error) {
		okStatus := ei.ContractCoopStatusResponse_NO_ERROR
		pA := "PreBoostFarmer"
		pop := 50_000_000.0
		rawTs := -1800.0 // synced 30m ago BEFORE popping boosts
		rem4h := 12000.0
		eot := uint32(30)

		return &ei.ContractCoopStatusResponse{
			ResponseStatus: &okStatus,
			CoopIdentifier: new("coop-pre"),
			Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
				{
					UserName: &pA,
					Eot:      &eot,
					ProductionParams: &ei.FarmProductionParams{
						FarmPopulation: &pop,
					},
					FarmInfo: &ei.PlayerFarmInfo{
						Timestamp: &rawTs,
						ActiveBoosts: []*ei.Backup_ActiveBoost{
							{BoostId: new("tachyon_prism_blue_big"), TimeRemaining: &rem4h},
						},
					},
				},
			},
		}, nil
	}

	cmdEv := dctest.CommandEvent("boost-helper",
		dctest.StringOption{Name: "contract-id", Value: "test-preboost"},
		dctest.StringOption{Name: "coop-id", Value: "coop-pre"},
	)
	HandleBoostHelperCommand(cmdEv)

	if cmdEv.LastFollowup == nil {
		t.Fatal("expected followup")
	}
	txt := cmdEv.LastFollowup.Text()
	if !strings.Contains(txt, "(6 ") {
		t.Errorf("expected default 6-token boost schedule, got:\n%s", txt)
	}
	if !strings.Contains(txt, "**Current Population:** `50M`") {
		t.Errorf("expected pre-boost population to remain at 50M without false full-boost offline growth, got:\n%s", txt)
	}
	if strings.Contains(txt, "Ready now!") {
		t.Errorf("unboosted 50M farm should not report CR Ready now, got:\n%s", txt)
	}

	buttons := extractActionRowButtons(cmdEv.LastFollowup.Components)
	if len(buttons) != 6 {
		t.Fatalf("expected 6 buttons, got %d", len(buttons))
	}
	subBtn := buttons[1]
	addBtn := buttons[2]
	if subBtn.Disabled || addBtn.Disabled {
		t.Fatalf("expected -1/+1 Token buttons to be enabled before paid boosts are active")
	}

	// Click +1 Token twice (6 -> 7 -> 8)
	ev7 := dctest.ComponentButtonEventWithUser(addBtn.CustomID, callerID)
	HandleBoostHelperButtons(ev7)
	if ev7.LastResponse == nil || !strings.Contains(ev7.LastResponse.Text(), "(7 ") {
		t.Fatalf("expected 7-token schedule after +1 Token, got:\n%v", ev7.LastResponse)
	}

	ev8 := dctest.ComponentButtonEventWithUser(addBtn.CustomID, callerID)
	HandleBoostHelperButtons(ev8)
	if ev8.LastResponse == nil || !strings.Contains(ev8.LastResponse.Text(), "(8 ") {
		t.Fatalf("expected 8-token schedule after second +1 Token, got:\n%v", ev8.LastResponse)
	}

	// Unauthorized user clicking button should be rejected
	otherEv := dctest.ComponentButtonEventWithUser(subBtn.CustomID, "999")
	HandleBoostHelperButtons(otherEv)
	if otherEv.LastResponse == nil || !strings.Contains(otherEv.LastResponse.Content, "Only the original caller") {
		t.Errorf("expected unauthorized caller rejection, got %+v", otherEv.LastResponse)
	}

	// Close button strips interactive rows cleanly
	closeBtn := buttons[3]
	closeEv := dctest.ComponentButtonEventWithUser(closeBtn.CustomID, callerID)
	HandleBoostHelperButtons(closeEv)
	if closeEv.LastResponse == nil {
		t.Fatal("expected Close button to update message")
	}
}

func TestHandleBoostHelperCommand_UnmatchedUserSelectsFarmerFromDropdown(t *testing.T) {
	callerID := "4"
	farmerstate.SetMiscSettingString(callerID, "ei_ign", "")

	origFetch := getBoostHelperCoopStatus
	defer func() {
		getBoostHelperCoopStatus = origFetch
	}()

	getBoostHelperCoopStatus = func(contractID, coopID, eeidOverride string, bypassCache bool) (*ei.ContractCoopStatusResponse, error) {
		okStatus := ei.ContractCoopStatusResponse_NO_ERROR
		p1 := "GuestOne"
		p2 := "GuestTwo"
		pop2 := 1_200_000_000.0
		return &ei.ContractCoopStatusResponse{
			ResponseStatus: &okStatus,
			CoopIdentifier: new("coop-guests"),
			Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
				{UserName: &p1},
				{
					UserName: &p2,
					ProductionParams: &ei.FarmProductionParams{
						FarmPopulation: &pop2,
					},
				},
			},
		}, nil
	}

	cmdEv := dctest.CommandEvent("boost-helper",
		dctest.StringOption{Name: "contract-id", Value: "test-unmatched"},
		dctest.StringOption{Name: "coop-id", Value: "coop-guests"},
	)
	HandleBoostHelperCommand(cmdEv)

	if cmdEv.LastFollowup == nil {
		t.Fatal("expected followup")
	}
	if !strings.Contains(cmdEv.LastFollowup.Text(), "Select your Egg, Inc. farmer below") {
		t.Fatalf("expected farmer selection prompt for unmatched user, got:\n%s", cmdEv.LastFollowup.Text())
	}

	menus := extractSelectMenus(cmdEv.LastFollowup.Components)
	if len(menus) != 1 || len(menus[0].Options) != 2 {
		t.Fatalf("expected 1 select menu with 2 farmer options, got %+v", menus)
	}

	// Select GuestTwo from dropdown
	selEv := dctest.ComponentSelectEventWithUser(menus[0].CustomID, callerID, "GuestTwo")
	HandleBoostHelperButtons(selEv)

	if selEv.LastResponse == nil {
		t.Fatal("expected updated message after selecting farmer")
	}
	selTxt := selEv.LastResponse.Text()
	if !strings.Contains(selTxt, "## 🚀 Boost Schedule for GuestTwo") {
		t.Errorf("expected Boost Schedule for GuestTwo, got:\n%s", selTxt)
	}
	if !strings.Contains(selTxt, "`1.2B`") {
		t.Errorf("expected GuestTwo's 1.2B population in schedule, got:\n%s", selTxt)
	}
}

func extractAllTextDisplays(components []dc.LayoutComponent) string {
	var parts []string
	for _, comp := range components {
		if td, ok := comp.(dc.TextDisplay); ok {
			parts = append(parts, td.Content)
		}
	}
	return strings.Join(parts, "\n---\n")
}

func TestHandleBoostHelperCommand_FullyBoostedShowsCsEstimate(t *testing.T) {
	callerID := "4"
	farmerstate.SetMiscSettingString(callerID, "ei_ign", "AlphaFull")
	farmerstate.SetMiscSettingFlag(callerID, "sr-mode", false)
	defer func() {
		farmerstate.SetMiscSettingString(callerID, "ei_ign", "")
		farmerstate.SetMiscSettingFlag(callerID, "sr-mode", false)
	}()

	contractID := "test-cs-boosted"
	gradeAAA := int(ei.Contract_GRADE_AAA)
	grades := make([]ei.ContractGrade, gradeAAA+1)
	grades[gradeAAA] = ei.ContractGrade{
		LengthInSeconds: 3 * 86400,
		TargetAmount:    []float64{500e15},
	}

	ei.EggIncContractsMutex.Lock()
	origAll := ei.EggIncContractsAll
	ei.EggIncContractsAll = map[string]ei.EggIncContract{
		contractID: {
			ID:              contractID,
			Name:            "Test CS Boosted",
			MaxCoopSize:     2,
			ChickenRuns:     2,
			SeasonalScoring: ei.SeasonalScoringNerfed,
			LengthInSeconds: 3 * 86400,
			Grade:           grades,
		},
	}
	ei.EggIncContractsMutex.Unlock()
	defer func() {
		ei.EggIncContractsMutex.Lock()
		ei.EggIncContractsAll = origAll
		ei.EggIncContractsMutex.Unlock()
	}()

	origFetch := getBoostHelperCoopStatus
	origArchives := getBoostHelperArchives
	defer func() {
		getBoostHelperCoopStatus = origFetch
		getBoostHelperArchives = origArchives
	}()
	getBoostHelperArchives = func(names []string, cxpVersion string, forceRefresh bool, okayToSave bool) ([][]*ei.LocalContract, []bool, []string, error) {
		return make([][]*ei.LocalContract, len(names)), make([]bool, len(names)), nil, nil
	}

	fullCap := 14_883_750_000.0
	secondPlayerPop := 200_000_000.0 // initially unboosted

	getBoostHelperCoopStatus = func(cID, coopID, eeidOverride string, bypassCache bool) (*ei.ContractCoopStatusResponse, error) {
		okStatus := ei.ContractCoopStatusResponse_NO_ERROR
		grade := ei.Contract_GRADE_AAA
		secRem := float64(3*86400 - 3600)
		rate := 5.0e15 / 3600.0
		contribAmt := 5.0e15
		rawTs := -30.0
		buffTs := secRem - 1800
		buffElr := 1.20
		buffEarn := 1.0

		pop2 := secondPlayerPop
		return &ei.ContractCoopStatusResponse{
			ResponseStatus:     &okStatus,
			Grade:              &grade,
			ContractIdentifier: &cID,
			CoopIdentifier:     new("coop-cs"),
			SecondsRemaining:   &secRem,
			Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
				{
					UserName:           new("AlphaFull"),
					ContributionAmount: &contribAmt,
					ContributionRate:   &rate,
					FarmInfo:           &ei.PlayerFarmInfo{Timestamp: &rawTs},
					ProductionParams: &ei.FarmProductionParams{
						FarmPopulation: &fullCap,
						FarmCapacity:   &fullCap,
						Elr:            new(rate / fullCap),
						Sr:             &rate,
					},
					BuffHistory: []*ei.CoopBuffState{
						{EggLayingRate: &buffElr, Earnings: &buffEarn, ServerTimestamp: &buffTs},
					},
				},
				{
					UserName:           new("BravoFarm"),
					ContributionAmount: &contribAmt,
					ContributionRate:   &rate,
					FarmInfo:           &ei.PlayerFarmInfo{Timestamp: &rawTs},
					ProductionParams: &ei.FarmProductionParams{
						FarmPopulation: &pop2,
						FarmCapacity:   &fullCap,
						Elr:            new(rate / fullCap),
						Sr:             &rate,
					},
					BuffHistory: []*ei.CoopBuffState{
						{EggLayingRate: &buffElr, Earnings: &buffEarn, ServerTimestamp: &buffTs},
					},
				},
			},
		}, nil
	}

	// 1. While BravoFarm is still at 200M (not boosted), CS estimate should NOT appear;
	// instead, Remaining Coop Boost Estimates should be shown for BravoFarm.
	cmdEv := dctest.CommandEvent("boost-helper",
		dctest.StringOption{Name: "contract-id", Value: contractID},
		dctest.StringOption{Name: "coop-id", Value: "coop-cs"},
	)
	HandleBoostHelperCommand(cmdEv)
	if cmdEv.LastFollowup == nil {
		t.Fatal("expected followup")
	}
	initialAll := extractAllTextDisplays(cmdEv.LastFollowup.Components)
	if strings.Contains(initialAll, "## Projected Scores") {
		t.Fatalf("did not expect Projected Scores while second farmer is unboosted, got:\n%s", initialAll)
	}
	if !strings.Contains(initialAll, "## 🚀 Boost Schedule") || !strings.Contains(initialAll, "**Deflector Bonus") {
		t.Errorf("expected Boost Schedule details when caller population is full, got:\n%s", initialAll)
	}
	if strings.Contains(initialAll, "**Schedule:**") || strings.Contains(initialAll, "Reach CR Population") {
		t.Errorf("did not expect Schedule: section when caller population is full, got:\n%s", initialAll)
	}
	for _, want := range []string{
		"https://eicoop-carpet.netlify.app/test-cs-boosted/coop-cs",
		"### ⏳ Remaining Coop Boost Estimates (1/2 boosted)",
		"**BravoFarm:**",
		"**Est. All Boosted:**",
	} {
		if !strings.Contains(initialAll, want) {
			t.Errorf("expected remaining boost estimates to contain %q while not fully boosted, got:\n%s", want, initialAll)
		}
	}

	// 2. Second farmer finishes boosting to full habs; pressing Refresh should now display Projected Scores
	// and hide both Boost Schedule and Remaining Coop Boost Estimates.
	secondPlayerPop = fullCap
	buttons := extractActionRowButtons(cmdEv.LastFollowup.Components)
	refreshEv := dctest.ComponentButtonEventWithUser(buttons[0].CustomID, callerID)
	HandleBoostHelperButtons(refreshEv)

	if refreshEv.LastResponse == nil {
		t.Fatal("expected refresh response")
	}
	boostedAll := extractAllTextDisplays(refreshEv.LastResponse.Components)
	if strings.Contains(boostedAll, "Remaining Coop Boost Estimates") {
		t.Errorf("did not expect Remaining Coop Boost Estimates once coop is fully boosted, got:\n%s", boostedAll)
	}
	if strings.Contains(boostedAll, "**Schedule:**") {
		t.Errorf("did not expect Schedule: section when caller population is full, got:\n%s", boostedAll)
	}
	for _, want := range []string{
		"https://eicoop-carpet.netlify.app/test-cs-boosted/coop-cs",
		"## Projected SR Scores",
		"On target to complete",
	} {
		if !strings.Contains(boostedAll, want) {
			t.Errorf("expected fully boosted response to contain %q, got:\n%s", want, boostedAll)
		}
	}

	// Token adjustment buttons should be disabled once coop is fully boosted
	refreshedButtons := extractActionRowButtons(refreshEv.LastResponse.Components)
	for _, b := range refreshedButtons {
		if b.Label == "-1 Token" || b.Label == "+1 Token" {
			t.Errorf("did not expect token button %q when coop is fully boosted", b.Label)
		}
	}

	// 3. Respects sticky sr-mode flag ("## Projected SR Scores" with Contr/TmWk/BTV columns)
	farmerstate.SetMiscSettingFlag(callerID, "sr-mode", true)
	srRefreshEv := dctest.ComponentButtonEventWithUser(buttons[0].CustomID, callerID)
	HandleBoostHelperButtons(srRefreshEv)
	srAll := extractAllTextDisplays(srRefreshEv.LastResponse.Components)
	if !strings.Contains(srAll, "## Projected SR Scores") {
		t.Errorf("expected sr-mode CS table to contain %q, got:\n%s", "## Projected SR Scores", srAll)
	}
	if len(srRefreshEv.LastResponse.Files) == 0 || srRefreshEv.LastResponse.Files[0].Name != "boost_helper_scores.png" {
		t.Errorf("expected boost_helper_scores.png image attachment, got %+v", srRefreshEv.LastResponse.Files)
	}
}

func TestHandleBoostHelperCommand_RemainingBoostEstimatesMixedStatesAndPublic(t *testing.T) {
	callerID := "4"
	farmerstate.SetMiscSettingString(callerID, "ei_ign", "DeltaWait")
	defer farmerstate.SetMiscSettingString(callerID, "ei_ign", "")

	origFetch := getBoostHelperCoopStatus
	defer func() {
		getBoostHelperCoopStatus = origFetch
	}()

	isPublic := false
	fullCap := 14_883_750_000.0
	midPop := 3_000_000_000.0
	remSec := 420.0

	getBoostHelperCoopStatus = func(cID, coopID, eeidOverride string, bypassCache bool) (*ei.ContractCoopStatusResponse, error) {
		okStatus := ei.ContractCoopStatusResponse_NO_ERROR
		pub := isPublic
		tok2 := uint32(2)
		tok5 := uint32(5)
		tok6 := uint32(6)
		tok0 := uint32(0)

		return &ei.ContractCoopStatusResponse{
			ResponseStatus: &okStatus,
			Public:         &pub,
			CoopIdentifier: new("coop-mixed"),
			Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
				{
					// Already boosted, holding 2 spare tokens
					UserName:    new("AlphaDone"),
					BoostTokens: &tok2,
					ProductionParams: &ei.FarmProductionParams{
						FarmPopulation: &fullCap,
						FarmCapacity:   &fullCap,
					},
				},
				{
					// Currently mid-boost with active 6-token boost
					UserName: new("BravoMid"),
					ProductionParams: &ei.FarmProductionParams{
						FarmPopulation: &midPop,
						FarmCapacity:   &fullCap,
					},
					FarmInfo: &ei.PlayerFarmInfo{
						ActiveBoosts: []*ei.Backup_ActiveBoost{
							{BoostId: new("tachyon_prism_orange"), TimeRemaining: &remSec},
							{BoostId: new("boost_beacon_blue"), TimeRemaining: &remSec},
							{BoostId: new("boost_beacon_blue"), TimeRemaining: &remSec},
						},
					},
				},
				{
					// Holding 6 tokens already -> ready to boost immediately
					UserName:    new("CharlieReady"),
					BoostTokens: &tok6,
				},
				{
					// Holding 5 tokens -> covered by AlphaDone's 2 spare tokens in pooled mode
					UserName:    new("EchoSpare"),
					BoostTokens: &tok5,
				},
				{
					// Caller holding 0 tokens -> needs remaining pooled farming
					UserName:    new("DeltaWait"),
					BoostTokens: &tok0,
				},
			},
		}, nil
	}

	// 1. Private pooled coop
	cmdEv := dctest.CommandEvent("boost-helper",
		dctest.StringOption{Name: "contract-id", Value: "test-mixed-rem"},
		dctest.StringOption{Name: "coop-id", Value: "coop-mixed"},
	)
	HandleBoostHelperCommand(cmdEv)
	if cmdEv.LastFollowup == nil {
		t.Fatal("expected followup")
	}

	pooledTxt := extractAllTextDisplays(cmdEv.LastFollowup.Components)
	if strings.Contains(pooledTxt, "**AlphaDone:**") {
		t.Errorf("already boosted farmer AlphaDone should not be listed in remaining estimates:\n%s", pooledTxt)
	}
	for _, want := range []string{
		"### ⏳ Remaining Coop Boost Estimates (1/5 boosted)",
		"**BravoMid:** Boosting now",
		"**CharlieReady:** `6/6`",
		"(ready to boost)",
		"**EchoSpare:** `5/6`",
		"(spare tokens available)",
		"**DeltaWait:** `0/6`",
		"est. boost in",
		"**Est. All Boosted:**",
		"Guess assumes pooled tokens",
	} {
		if !strings.Contains(pooledTxt, want) {
			t.Errorf("expected pooled remaining boost estimates to contain %q, got:\n%s", want, pooledTxt)
		}
	}

	// 2. Public coop uses solo token farming assumptions
	isPublic = true
	buttons := extractActionRowButtons(cmdEv.LastFollowup.Components)
	refreshEv := dctest.ComponentButtonEventWithUser(buttons[0].CustomID, callerID)
	HandleBoostHelperButtons(refreshEv)

	pubTxt := extractAllTextDisplays(refreshEv.LastResponse.Components)
	if !strings.Contains(pubTxt, "Guess assumes public solo farming") {
		t.Errorf("expected public coop to use solo farming assumption, got:\n%s", pubTxt)
	}
}
