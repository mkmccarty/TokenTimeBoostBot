package boost

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"google.golang.org/protobuf/proto"
)

func TestRenderCoopStatusStones_DepartedNoMissingColleggtibles(t *testing.T) {
	// Setup CustomEggMap so that maximum colleggtibles are > 1.0
	ei.CustomEggMap = make(map[string]*ei.EggIncCustomEgg)
	ei.CustomEggMap["test-hab"] = &ei.EggIncCustomEgg{
		Dimension:      ei.GameModifier_HAB_CAPACITY,
		DimensionValue: []float64{1.05},
	}
	ei.CustomEggMap["test-elr"] = &ei.EggIncCustomEgg{
		Dimension:      ei.GameModifier_EGG_LAYING_RATE,
		DimensionValue: []float64{1.05},
	}
	ei.CustomEggMap["test-sr"] = &ei.EggIncCustomEgg{
		Dimension:      ei.GameModifier_SHIPPING_CAPACITY,
		DimensionValue: []float64{1.05},
	}
	ei.SetColleggtibleValues()

	contractID := "test-stones-contract"

	// Register test contract
	grades := make([]ei.ContractGrade, 6)
	grades[int(ei.Contract_GRADE_AAA)] = ei.ContractGrade{
		ModifierELR:     1.0,
		ModifierSR:      1.0,
		ModifierHabCap:  1.0,
		TargetAmount:    []float64{1e15},
		LengthInSeconds: 86400,
	}

	if ei.EggIncContractsAll == nil {
		ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	}
	ei.EggIncContractsAll[contractID] = ei.EggIncContract{
		ID:              contractID,
		MinutesPerToken: 60,
		ModifierELR:     1.0,
		ModifierSR:      1.0,
		ModifierHabCap:  1.0,
		Grade:           grades,
	}

	// Build a mock ContractCoopStatusResponse with an active player and a departed player.
	coopStatus := &ei.ContractCoopStatusResponse{
		ContractIdentifier: proto.String(contractID),
		CoopIdentifier:     proto.String("test-coop"),
		ResponseStatus:     ei.ContractCoopStatusResponse_NO_ERROR.Enum(),
		Grade:              ei.Contract_GRADE_AAA.Enum(),
		Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserId:             proto.String("EI1111111111111111"),
				UserName:           proto.String("ActivePlayer"),
				ContributionAmount: proto.Float64(1e12),
				ColleggtibleInfo:   &ei.PlayerColleggtibleInfo{},
				FarmInfo:           &ei.PlayerFarmInfo{},
				ProductionParams:   &ei.FarmProductionParams{},
			},
			{
				UserId:             proto.String("EI2222222222222222"),
				UserName:           proto.String("[departed]"),
				ContributionAmount: proto.Float64(5e11),
				FarmInfo:           &ei.PlayerFarmInfo{},
				ProductionParams:   &ei.FarmProductionParams{},
			},
		},
	}

	for _, details := range []bool{false, true} {
		result, _, _ := renderCoopStatusStones("chan-1", contractID, coopStatus, details, "", false, "")

		lines := strings.Split(result, "\n")
		var activeLine, departedLine string
		for _, line := range lines {
			if strings.HasPrefix(line, "`") && !strings.HasPrefix(line, "```") {
				if strings.Contains(line, "ActivePlayer") {
					activeLine = line
				}
				if strings.Contains(line, "[departed]") {
					departedLine = line
				}
			}
		}

		if activeLine == "" {
			t.Fatalf("details=%v: expected ActivePlayer row in output, got:\n%s", details, result)
		}
		if departedLine == "" {
			t.Fatalf("details=%v: expected [departed] row in output, got:\n%s", details, result)
		}

		// Active player with no colleggtibles should show all missing colleggtible icons
		colleggtibleIcons := []string{"🛖", "📦", "🚚"}
		for _, icon := range colleggtibleIcons {
			if !strings.Contains(activeLine, icon) {
				t.Errorf("details=%v: expected active player row to show missing colleggtible icon %q, got: %s", details, icon, activeLine)
			}
		}

		// Departed player must NOT show any missing colleggtible icons on their row
		for _, icon := range colleggtibleIcons {
			if strings.Contains(departedLine, icon) {
				t.Errorf("details=%v: departed player row must not contain missing colleggtible icon %q, got: %s", details, icon, departedLine)
			}
		}
	}
}

func TestRenderCoopStatusStones_StoneSwapLegend(t *testing.T) {
	contractID := "test-stones-swap-contract"

	grades := make([]ei.ContractGrade, 6)
	grades[int(ei.Contract_GRADE_AAA)] = ei.ContractGrade{
		ModifierELR:     1.0,
		ModifierSR:      1.0,
		ModifierHabCap:  1.0,
		TargetAmount:    []float64{1e15},
		LengthInSeconds: 86400,
	}

	if ei.EggIncContractsAll == nil {
		ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	}
	ei.EggIncContractsAll[contractID] = ei.EggIncContract{
		ID:              contractID,
		MinutesPerToken: 60,
		ModifierELR:     1.0,
		ModifierSR:      1.0,
		ModifierHabCap:  1.0,
		Grade:           grades,
	}

	// Player with a T4 metronome with 1 tachyon stone, where stone balance differs
	coopStatus := &ei.ContractCoopStatusResponse{
		ContractIdentifier: proto.String(contractID),
		CoopIdentifier:     proto.String("swap-coop"),
		ResponseStatus:     ei.ContractCoopStatusResponse_NO_ERROR.Enum(),
		Grade:              ei.Contract_GRADE_AAA.Enum(),
		Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserId:             proto.String("EI1234567890123456"),
				UserName:           proto.String("PlayerSwap"),
				ContributionAmount: proto.Float64(1e12),
				ColleggtibleInfo:   &ei.PlayerColleggtibleInfo{},
				FarmInfo: &ei.PlayerFarmInfo{
					EquippedArtifacts: []*ei.CompleteArtifact{
						{
							Spec: &ei.ArtifactSpec{
								Name:   ei.ArtifactSpec_QUANTUM_METRONOME.Enum(),
								Level:  ei.ArtifactSpec_GREATER.Enum(),
								Rarity: ei.ArtifactSpec_EPIC.Enum(),
							},
							Stones: []*ei.ArtifactSpec{
								{
									Name:  ei.ArtifactSpec_TACHYON_STONE.Enum(),
									Level: ei.ArtifactSpec_NORMAL.Enum(),
								},
								{
									Name:  ei.ArtifactSpec_TACHYON_STONE.Enum(),
									Level: ei.ArtifactSpec_NORMAL.Enum(),
								},
							},
						},
					},
					CommonResearch: []*ei.Backup_ResearchItem{
						{
							Id:    proto.String("leafsprings"),
							Level: proto.Uint32(30),
						},
					},
					HabPopulation: []uint64{1000000, 1000000, 1000000, 1000000},
					HabCapacity:   []uint64{1000000, 1000000, 1000000, 1000000},
				},
				ProductionParams: &ei.FarmProductionParams{
					FarmPopulation: proto.Float64(4000000),
					FarmCapacity:   proto.Float64(4000000),
					Elr:            proto.Float64(10.0),
					Sr:             proto.Float64(100.0),
				},
			},
		},
	}

	result, _, _ := renderCoopStatusStones("chan-test", contractID, coopStatus, false, "", false, "")
	expectedLegendPart := "🧩T/Q Swap"
	if !strings.Contains(result, expectedLegendPart) {
		t.Fatalf("expected result to contain %q, but got:\n%s", expectedLegendPart, result)
	}
}

func TestRenderCoopStatusStones_PartialAndFullHabsWithColleggtibles(t *testing.T) {
	// Ensure research definitions exist for hab capacity / lay rate / shipping rate calculations.
	origResearches := ei.EggIncResearchesMap
	ei.EggIncResearchesMap = map[string]ei.EggResearches{
		"comfy_nests":        {ID: "comfy_nests", Levels: 50, PerLevel: 0.10},
		"epic_egg_laying":    {ID: "epic_egg_laying", Levels: 20, PerLevel: 0.05},
		"leafsprings":        {ID: "leafsprings", Levels: 30, PerLevel: 0.05},
		"hab_capacity1":      {ID: "hab_capacity1", Levels: 8, PerLevel: 0.05},
		"wormhole_dampening": {ID: "wormhole_dampening", Levels: 25, PerLevel: 0.02},
	}
	defer func() { ei.EggIncResearchesMap = origResearches }()

	contractID := "test-stones-partial-hab-contract"
	grades := make([]ei.ContractGrade, 6)
	grades[int(ei.Contract_GRADE_AAA)] = ei.ContractGrade{
		ModifierELR:     1.0,
		ModifierSR:      1.0,
		ModifierHabCap:  1.0,
		TargetAmount:    []float64{1e15},
		LengthInSeconds: 86400,
	}
	if ei.EggIncContractsAll == nil {
		ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	}
	ei.EggIncContractsAll[contractID] = ei.EggIncContract{
		ID:              contractID,
		MinutesPerToken: 60,
		ModifierELR:     1.0,
		ModifierSR:      1.0,
		ModifierHabCap:  1.0,
		Grade:           grades,
	}

	// Calculate exact expected LR and SR using the same research/vehicle helpers,
	// and set ModifierELR / ModifierSR so PartialFarm's true LR (~4.082q) is just
	// below SR (~4.217q), while inflating LR by colleggBuffs.Hab (1.05x) would
	// push it above SR (~4.287q) and falsely report SR as the delivery rate.
	vehicles := make([]uint32, 17)
	trainLen := make([]uint32, 17)
	for i := range vehicles {
		vehicles[i] = 11
		trainLen[i] = 10
	}
	commonRes := []*ei.Backup_ResearchItem{
		{Id: proto.String("comfy_nests"), Level: proto.Uint32(50)},
		{Id: proto.String("leafsprings"), Level: proto.Uint32(30)},
		{Id: proto.String("hab_capacity1"), Level: proto.Uint32(8)},
		{Id: proto.String("wormhole_dampening"), Level: proto.Uint32(25)},
	}
	epicRes := []*ei.Backup_ResearchItem{
		{Id: proto.String("epic_egg_laying"), Level: proto.Uint32(20)},
	}

	userLayRate := (1.0 / 30.0) * ei.GetCommonResearchLayRate(commonRes) * ei.GetEpicResearchLayRate(epicRes)
	// Choose ModifierELR so PartialFarm (pop = 2e9) has exact LR = 4.0824q/hr
	// with T4L Metronome (+35%) and ELR Colleggtible (1.05).
	partialPop := 2e9
	fullPop := 6.615e9
	modELR := 4.0824 / (userLayRate * partialPop * 3600.0 / 1e15 * 1.35 * 1.05)

	univShip := ei.GetCommonResearchShippingRate(commonRes) * ei.GetEpicResearchShippingRate(epicRes)
	hoverShip := ei.GetCommonResearchHoverOnlyMultiplier(commonRes)
	hyperShip := ei.GetCommonResearchHyperloopOnlyMultiplier(commonRes)
	baseShipCap, _ := ei.GetVehiclesShippingCapacity(vehicles, trainLen, univShip, hoverShip, hyperShip)
	// Choose ModifierSR so SR = 4.2170q/hr with T4L Compass (+50%) and SR Colleggtible (1.05).
	modSR := 4.2170 / (baseShipCap * 60.0 / 1e15 * 1.50 * 1.05)

	grades[int(ei.Contract_GRADE_AAA)].ModifierELR = modELR
	grades[int(ei.Contract_GRADE_AAA)].ModifierSR = modSR
	ei.EggIncContractsAll[contractID] = ei.EggIncContract{
		ID:              contractID,
		MinutesPerToken: 60,
		ModifierELR:     modELR,
		ModifierSR:      modSR,
		ModifierHabCap:  1.0,
		Grade:           grades,
	}

	makeArtifacts := func() []*ei.CompleteArtifact {
		return []*ei.CompleteArtifact{
			{
				Spec: &ei.ArtifactSpec{
					Name:   ei.ArtifactSpec_QUANTUM_METRONOME.Enum(),
					Level:  ei.ArtifactSpec_GREATER.Enum(),
					Rarity: ei.ArtifactSpec_LEGENDARY.Enum(),
				},
			},
			{
				Spec: &ei.ArtifactSpec{
					Name:   ei.ArtifactSpec_INTERSTELLAR_COMPASS.Enum(),
					Level:  ei.ArtifactSpec_GREATER.Enum(),
					Rarity: ei.ArtifactSpec_LEGENDARY.Enum(),
				},
			},
			{
				Spec: &ei.ArtifactSpec{
					Name:   ei.ArtifactSpec_ORNATE_GUSSET.Enum(),
					Level:  ei.ArtifactSpec_GREATER.Enum(),
					Rarity: ei.ArtifactSpec_LEGENDARY.Enum(),
				},
			},
		}
	}

	makeCollegg := func() *ei.PlayerColleggtibleInfo {
		return &ei.PlayerColleggtibleInfo{
			Buffs: []*ei.GameModifier{
				{Dimension: ei.GameModifier_HAB_CAPACITY.Enum(), Value: proto.Float64(1.05)},
				{Dimension: ei.GameModifier_EGG_LAYING_RATE.Enum(), Value: proto.Float64(1.05)},
				{Dimension: ei.GameModifier_SHIPPING_CAPACITY.Enum(), Value: proto.Float64(1.05)},
			},
		}
	}

	coopStatus := &ei.ContractCoopStatusResponse{
		ContractIdentifier: proto.String(contractID),
		CoopIdentifier:     proto.String("partial-hab-coop"),
		ResponseStatus:     ei.ContractCoopStatusResponse_NO_ERROR.Enum(),
		Grade:              ei.Contract_GRADE_AAA.Enum(),
		Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserId:             proto.String("EI1000000000000001"),
				UserName:           proto.String("PartialFarm"),
				ContributionAmount: proto.Float64(2e12),
				ColleggtibleInfo:   makeCollegg(),
				FarmInfo: &ei.PlayerFarmInfo{
					Habs:              []uint32{18, 18, 18, 18},
					Vehicles:          vehicles,
					TrainLength:       trainLen,
					CommonResearch:    commonRes,
					EpicResearch:      epicRes,
					EquippedArtifacts: makeArtifacts(),
				},
				ProductionParams: &ei.FarmProductionParams{
					FarmPopulation: proto.Float64(partialPop),
					FarmCapacity:   proto.Float64(fullPop),
					Elr:            proto.Float64(4.0824e15 / (partialPop * 3600.0)),
					Sr:             proto.Float64(4.2170e15 / 3600.0),
				},
			},
			{
				UserId:             proto.String("EI1000000000000002"),
				UserName:           proto.String("FullFarm"),
				ContributionAmount: proto.Float64(3e12),
				ColleggtibleInfo:   makeCollegg(),
				FarmInfo: &ei.PlayerFarmInfo{
					Habs:              []uint32{18, 18, 18, 18},
					Vehicles:          vehicles,
					TrainLength:       trainLen,
					CommonResearch:    commonRes,
					EpicResearch:      epicRes,
					EquippedArtifacts: makeArtifacts(),
				},
				ProductionParams: &ei.FarmProductionParams{
					FarmPopulation: proto.Float64(fullPop),
					FarmCapacity:   proto.Float64(fullPop),
					Elr:            proto.Float64(4.0824e15 / (partialPop * 3600.0)),
					Sr:             proto.Float64(4.2170e15 / 3600.0),
				},
			},
			{
				UserId:             proto.String("EI1000000000000003"),
				UserName:           proto.String("PrivateFarm"),
				ContributionAmount: proto.Float64(1e12),
				ColleggtibleInfo:   makeCollegg(),
				FarmInfo:           &ei.PlayerFarmInfo{},
				ProductionParams: &ei.FarmProductionParams{
					FarmPopulation: proto.Float64(4180839017),
					FarmCapacity:   proto.Float64(14883750000),
					Elr:            proto.Float64(4.906e15 / (4180839017.0 * 3600.0)),
					Sr:             proto.Float64(5.055e15 / 3600.0),
				},
			},
		},
	}

	findTableRow := func(out, name string) string {
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, "`") && !strings.HasPrefix(line, "```") && strings.Contains(line, name) {
				return line
			}
		}
		return ""
	}

	// Non-detailed view: ELR column should show true delivery rate min(LR, SR).
	summaryOut, _, _ := renderCoopStatusStones("chan-test", contractID, coopStatus, false, "", false, "")
	if row := findTableRow(summaryOut, "PartialFarm"); !strings.Contains(row, "4.082") {
		t.Errorf("PartialFarm expected delivery rate 4.082 (not inflated by hab colleggtible to SR 4.217), got: %s", row)
	}
	if row := findTableRow(summaryOut, "FullFarm"); !strings.Contains(row, "4.217") {
		t.Errorf("FullFarm expected delivery rate 4.217 (SR-capped), got: %s", row)
	}
	if row := findTableRow(summaryOut, "PrivateFarm"); !strings.Contains(row, "4.906") {
		t.Errorf("PrivateFarm expected delivery rate 4.906 (not double-counted by colleggtibles), got: %s", row)
	}

	// Detailed view: LR column should show exact LR for partial, full, and private farms.
	detailsOut, _, _ := renderCoopStatusStones("chan-test", contractID, coopStatus, true, "", false, "")
	if row := findTableRow(detailsOut, "PartialFarm"); !strings.Contains(row, "4.082") || !strings.Contains(row, "4.217") {
		t.Errorf("PartialFarm details expected LR 4.082 and SR 4.217, got: %s", row)
	}
	if row := findTableRow(detailsOut, "FullFarm"); !strings.Contains(row, "13.503") || !strings.Contains(row, "4.217") {
		t.Errorf("FullFarm details expected LR 13.503 and SR 4.217, got: %s", row)
	}
	if row := findTableRow(detailsOut, "PrivateFarm"); !strings.Contains(row, "4.906") || !strings.Contains(row, "5.055") {
		t.Errorf("PrivateFarm details expected LR 4.906 and SR 5.055, got: %s", row)
	}
}

func TestHandleStonesPage_CloseClearsComponentsAndCache(t *testing.T) {
	uuidStr := "test-stones-close-uuid"
	stonesCacheMutex.Lock()
	stonesCacheMap[uuidStr] = stonesCache{uuidStr: uuidStr}
	stonesCacheMutex.Unlock()

	event := dctest.ComponentButtonEvent("fd_stones#" + uuidStr + "#close")
	HandleStonesPage(nil, event)

	stonesCacheMutex.Lock()
	_, stillExists := stonesCacheMap[uuidStr]
	stonesCacheMutex.Unlock()
	if stillExists {
		t.Errorf("expected stones cache entry %q to be deleted on close", uuidStr)
	}

	if event.LastResponse == nil {
		t.Fatalf("expected Close button to send a message update response, got nil")
	}
	if !event.LastResponse.ClearComponents {
		t.Errorf("expected Close response to set ClearComponents=true")
	}
	if !event.LastResponse.ComponentsV1 {
		t.Errorf("expected Close response to set ComponentsV1=true")
	}
}

func TestHandleStonesPage_ClosePreservesV2Content(t *testing.T) {
	uuidStr := "test-stones-close-v2-uuid"
	content := []dc.LayoutComponent{
		dc.TextDisplay{Content: "Header"},
		dc.MediaGallery{Items: []dc.MediaItem{{URL: "attachment://stones_report.png"}}},
		dc.TextDisplay{Content: "Footer"},
	}
	stonesCacheMutex.Lock()
	stonesCacheMap[uuidStr] = stonesCache{
		uuidStr:        uuidStr,
		sentV2:         true,
		lastComponents: content,
	}
	stonesCacheMutex.Unlock()

	event := dctest.ComponentButtonEvent("fd_stones#" + uuidStr + "#close")
	HandleStonesPage(nil, event)

	if event.LastResponse == nil {
		t.Fatal("expected Close button to send a message update response, got nil")
	}
	if event.LastResponse.ComponentsV1 {
		t.Error("expected V2 Close response to keep ComponentsV1=false")
	}
	if len(event.LastResponse.Components) != len(content) {
		t.Fatalf("expected %d preserved content components, got %d", len(content), len(event.LastResponse.Components))
	}
}

func TestGetSlashStones_HasAsImageOption(t *testing.T) {
	cmd := GetSlashStones("stones")
	found := false
	for _, opt := range cmd.Options {
		if b, ok := opt.(dc.BoolOption); ok && b.Name == "as-image" {
			found = true
			if !strings.Contains(strings.ToLower(b.Description), "sticky") {
				t.Errorf("expected as-image description to mention sticky, got %q", b.Description)
			}
			break
		}
	}
	if !found {
		t.Fatal("expected /stones command to expose as-image BoolOption")
	}
}

func TestRenderCoopStatusStonesWithTable_ProducesPNG(t *testing.T) {
	contractID := "test-stones-image-contract"
	origContracts := ei.EggIncContractsAll
	ei.EggIncContractsAll = map[string]ei.EggIncContract{
		contractID: {
			ID:             contractID,
			ModifierSR:     1.0,
			ModifierELR:    1.0,
			ModifierHabCap: 1.0,
			Grade:          make([]ei.ContractGrade, 6),
		},
	}
	ei.EggIncContractsAll[contractID].Grade[ei.Contract_GRADE_AAA] = ei.ContractGrade{
		LengthInSeconds: 86400,
		TargetAmount:    []float64{1e12},
	}
	t.Cleanup(func() { ei.EggIncContractsAll = origContracts })

	grade := ei.Contract_GRADE_AAA
	name := "TestPlayer"
	userID := "EI1234567890123456"
	coopID := "test-coop"
	coopStatus := &ei.ContractCoopStatusResponse{
		ContractIdentifier: &contractID,
		CoopIdentifier:     &coopID,
		Grade:              &grade,
		Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserName: &name,
				UserId:   &userID,
				ProductionParams: &ei.FarmProductionParams{
					FarmPopulation: proto.Float64(1e10),
					FarmCapacity:   proto.Float64(1e10),
					Elr:            proto.Float64(1e5),
					Ihr:            proto.Float64(1e3),
					Sr:             proto.Float64(1e12),
				},
			},
		},
	}

	_, _, _, tableData := renderCoopStatusStonesWithTable("chan-test", contractID, coopStatus, false, "", false, "")
	if len(tableData.cols) == 0 || len(tableData.rows) != 1 {
		t.Fatalf("unexpected tableData: cols=%d rows=%d", len(tableData.cols), len(tableData.rows))
	}
	imgBytes, err := RenderTableImage(tableData.cols, tableData.rows)
	if err != nil {
		t.Fatalf("RenderTableImage failed: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(imgBytes)); err != nil {
		t.Fatalf("failed to decode rendered stones PNG: %v", err)
	}
}

func TestFitStonesEmbed(t *testing.T) {
	// Small input stays untouched.
	header := "Stones Report for AAA test/[**coop**](https://example.com) | [**SR Sandbox**](https://example.com/s)\nStart: now\n"
	footer := "Legend line\n"
	desc, fitFooter := fitStonesEmbed("Stones Report", header, footer, nil)
	if desc != header || fitFooter != footer {
		t.Fatalf("expected small embed to be untouched")
	}

	// Oversized SR Sandbox link gets dropped cleanly without breaking the rest of the header.
	bigURL := strings.Repeat("A", 5000)
	bigHeader := "Stones Report for AAA test/[**coop**](https://example.com) | [**SR Sandbox**](https://example.com/" + bigURL + ")\nStart: now\n"
	desc, fitFooter = fitStonesEmbed("Stones Report", bigHeader, footer, nil)
	if strings.Contains(desc, "SR Sandbox") {
		t.Fatalf("expected SR Sandbox link to be dropped when oversized")
	}
	if !strings.Contains(desc, "Start: now") {
		t.Fatalf("expected rest of header to be preserved, got %q", desc)
	}
	if len("Stones Report")+len(desc)+len(fitFooter) > 5800 {
		t.Fatalf("expected total embed size <= 5800, got %d", len("Stones Report")+len(desc)+len(fitFooter))
	}

	// Oversized footer gets truncated cleanly at line boundary.
	var fb strings.Builder
	for range 200 {
		fb.WriteString("**Player** Notes: something here\n")
	}
	_, fitFooter = fitStonesEmbed("Stones Report", "short header\n", fb.String(), nil)
	if len(fitFooter) > 2048 {
		t.Fatalf("expected footer <= 2048, got %d", len(fitFooter))
	}
	if !strings.HasSuffix(fitFooter, "\n...") {
		t.Fatalf("expected truncated footer to end with ellipsis")
	}

	// Large embed fields reduce remaining budget for description/footer.
	bigFields := []dc.EmbedField{{Name: "Player", Value: strings.Repeat("X", 5000)}}
	desc, fitFooter = fitStonesEmbed("Stones Report", strings.Repeat("H", 900), strings.Repeat("F", 900), bigFields)
	total := len("Stones Report") + len(desc) + len(fitFooter) + len(bigFields[0].Name) + len(bigFields[0].Value)
	if total > 5800 {
		t.Fatalf("expected total embed size including fields <= 5800, got %d", total)
	}
}

func TestBuildArtifactImageCells_FavorsSIABForCompassOrGusset(t *testing.T) {
	tests := []struct {
		name string
		as   artifactSet
		want [4]TableImageCell
	}{
		{
			name: "SIAB fills missing gusset even when higher-slot extra exists",
			as: artifactSet{
				deflector:       artifact{abbrev: "T4E"},
				metronome:       artifact{abbrev: "T4L"},
				compass:         artifact{abbrev: "T4L"},
				siab:            artifact{abbrev: "T4C"},
				siabSlots:       0,
				extraSlotCounts: []int{3},
			},
			want: [4]TableImageCell{
				{Text: "T4E", IconName: "defl_T4E"},
				{Text: "T4L", IconName: "metr_T4L"},
				{Text: "T4L", IconName: "comp_T4L"},
				{Text: "T4C", IconName: "SIAB_T4C"},
			},
		},
		{
			name: "SIAB fills missing compass",
			as: artifactSet{
				deflector: artifact{abbrev: "T4L"},
				metronome: artifact{abbrev: "T4L"},
				gusset:    artifact{abbrev: "T4L"},
				siab:      artifact{abbrev: "T4E"},
				siabSlots: 2,
			},
			want: [4]TableImageCell{
				{Text: "T4L", IconName: "defl_T4L"},
				{Text: "T4L", IconName: "metr_T4L"},
				{Text: "T4E", IconName: "SIAB_T4E"},
				{Text: "T4L", IconName: "gusset_T4L"},
			},
		},
		{
			name: "SIAB fills first missing of compass or gusset and extra fills the other",
			as: artifactSet{
				deflector:       artifact{abbrev: "T4L"},
				metronome:       artifact{abbrev: "T4L"},
				siab:            artifact{abbrev: "T4R"},
				siabSlots:       1,
				extraSlotCounts: []int{3},
			},
			want: [4]TableImageCell{
				{Text: "T4L", IconName: "defl_T4L"},
				{Text: "T4L", IconName: "metr_T4L"},
				{Text: "T4R", IconName: "SIAB_T4R"},
				{Text: "L", IconName: "legendary"},
			},
		},
		{
			name: "SIAB falls back to generic slot icon when compass and gusset are equipped",
			as: artifactSet{
				metronome: artifact{abbrev: "T4L"},
				compass:   artifact{abbrev: "T4L"},
				gusset:    artifact{abbrev: "T4L"},
				siab:      artifact{abbrev: "T4L"},
				siabSlots: 3,
			},
			want: [4]TableImageCell{
				{Text: "L", IconName: "legendary"},
				{Text: "T4L", IconName: "metr_T4L"},
				{Text: "T4L", IconName: "comp_T4L"},
				{Text: "T4L", IconName: "gusset_T4L"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildArtifactImageCells(tt.as)
			if got != tt.want {
				t.Fatalf("buildArtifactImageCells() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestGetStonesComponents_DetailsButtonAndRowLimit(t *testing.T) {
	// Single-page image mode: Details button present (Secondary when false, Primary when true) in 1 row of 5 buttons.
	rowsOff := getStonesComponents("u1", 0, 1, "image", true, false)
	if len(rowsOff) != 1 {
		t.Fatalf("expected 1 action row for single-page image mode, got %d", len(rowsOff))
	}
	var found *dc.Button
	for _, comp := range rowsOff[0].(dc.ActionRow).Components {
		if btn, ok := comp.(dc.Button); ok && btn.CustomID == "fd_stones#u1#details" {
			b := btn
			found = &b
		}
	}
	if found == nil {
		t.Fatal("expected Details button in image mode")
	}
	if found.Style != dc.ButtonSecondary {
		t.Errorf("expected Details button style Secondary when details=false, got %v", found.Style)
	}

	rowsOn := getStonesComponents("u1", 0, 1, "table", true, true)
	found = nil
	for _, comp := range rowsOn[0].(dc.ActionRow).Components {
		if btn, ok := comp.(dc.Button); ok && btn.CustomID == "fd_stones#u1#details" {
			b := btn
			found = &b
		}
	}
	if found == nil {
		t.Fatal("expected Details button in table mode")
	}
	if found.Style != dc.ButtonPrimary {
		t.Errorf("expected Details button style Primary when details=true, got %v", found.Style)
	}

	// Multi-page table mode: splits into 2 rows so no row exceeds Discord's 5-button limit.
	multiRows := getStonesComponents("u1", 0, 2, "table", true, false)
	if len(multiRows) != 2 {
		t.Fatalf("expected 2 action rows when button count > 5, got %d", len(multiRows))
	}
	for i, r := range multiRows {
		if n := len(r.(dc.ActionRow).Components); n > 5 {
			t.Errorf("row %d has %d buttons, exceeds Discord limit of 5", i, n)
		}
	}

	// Tile mode: Details button is omitted.
	tileRows := getStonesComponents("u1", 0, 1, "tile", true, false)
	for _, comp := range tileRows[0].(dc.ActionRow).Components {
		if btn, ok := comp.(dc.Button); ok && btn.CustomID == "fd_stones#u1#details" {
			t.Error("did not expect Details button in tile mode")
		}
	}
}

func TestFormatNonT4StoneNote(t *testing.T) {
	tests := []struct {
		name  string
		tach  []int
		quant []int
		want  string
	}{
		{
			name:  "all T4 stones",
			tach:  []int{0, 0, 4},
			quant: []int{0, 0, 6},
			want:  "",
		},
		{
			name:  "no stones",
			tach:  []int{0, 0, 0},
			quant: []int{0, 0, 0},
			want:  "",
		},
		{
			name:  "T3 tachyon and quantum mix",
			tach:  []int{0, 2, 2},
			quant: []int{0, 1, 2},
			want:  "Non-T4: 2x T3T, 1x T3Q",
		},
		{
			name:  "T2 and T3 mix",
			tach:  []int{1, 2, 1},
			quant: []int{2, 0, 3},
			want:  "Non-T4: 1x T2T, 2x T2Q, 2x T3T",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatNonT4StoneNote(tt.tach, tt.quant); got != tt.want {
				t.Errorf("formatNonT4StoneNote(%v, %v) = %q, want %q", tt.tach, tt.quant, got, tt.want)
			}
		})
	}
}

func TestRenderCoopStatusStones_NonT4StonesIdentifiedAndDetailed(t *testing.T) {
	contractID := "test-stones-nont4-contract"
	grades := make([]ei.ContractGrade, 6)
	grades[int(ei.Contract_GRADE_AAA)] = ei.ContractGrade{
		ModifierELR:     1.0,
		ModifierSR:      1.0,
		ModifierHabCap:  1.0,
		TargetAmount:    []float64{1e15},
		LengthInSeconds: 86400,
	}
	if ei.EggIncContractsAll == nil {
		ei.EggIncContractsAll = make(map[string]ei.EggIncContract)
	}
	ei.EggIncContractsAll[contractID] = ei.EggIncContract{
		ID:              contractID,
		MinutesPerToken: 60,
		ModifierELR:     1.0,
		ModifierSR:      1.0,
		ModifierHabCap:  1.0,
		Grade:           grades,
	}

	stone := func(name ei.ArtifactSpec_Name, level ei.ArtifactSpec_Level) *ei.ArtifactSpec {
		return &ei.ArtifactSpec{
			Name:  name.Enum(),
			Level: level.Enum(),
		}
	}

	coopStatus := &ei.ContractCoopStatusResponse{
		ContractIdentifier: proto.String(contractID),
		CoopIdentifier:     proto.String("nont4-coop"),
		ResponseStatus:     ei.ContractCoopStatusResponse_NO_ERROR.Enum(),
		Grade:              ei.Contract_GRADE_AAA.Enum(),
		Contributors: []*ei.ContractCoopStatusResponse_ContributionInfo{
			{
				UserId:             proto.String("EI1000000000000010"),
				UserName:           proto.String("PlayerMixed"),
				ContributionAmount: proto.Float64(2e12),
				ColleggtibleInfo:   &ei.PlayerColleggtibleInfo{},
				FarmInfo: &ei.PlayerFarmInfo{
					EquippedArtifacts: []*ei.CompleteArtifact{
						{
							Spec: &ei.ArtifactSpec{
								Name:   ei.ArtifactSpec_TACHYON_DEFLECTOR.Enum(),
								Level:  ei.ArtifactSpec_LESSER.Enum(),
								Rarity: ei.ArtifactSpec_RARE.Enum(),
							},
							Stones: []*ei.ArtifactSpec{
								stone(ei.ArtifactSpec_TACHYON_STONE, ei.ArtifactSpec_LESSER),
							},
						},
						{
							Spec: &ei.ArtifactSpec{
								Name:   ei.ArtifactSpec_QUANTUM_METRONOME.Enum(),
								Level:  ei.ArtifactSpec_LESSER.Enum(),
								Rarity: ei.ArtifactSpec_EPIC.Enum(),
							},
							Stones: []*ei.ArtifactSpec{
								stone(ei.ArtifactSpec_TACHYON_STONE, ei.ArtifactSpec_NORMAL),
								stone(ei.ArtifactSpec_TACHYON_STONE, ei.ArtifactSpec_NORMAL),
							},
						},
						{
							Spec: &ei.ArtifactSpec{
								Name:   ei.ArtifactSpec_ORNATE_GUSSET.Enum(),
								Level:  ei.ArtifactSpec_NORMAL.Enum(),
								Rarity: ei.ArtifactSpec_EPIC.Enum(),
							},
							Stones: []*ei.ArtifactSpec{
								stone(ei.ArtifactSpec_QUANTUM_STONE, ei.ArtifactSpec_LESSER),
								stone(ei.ArtifactSpec_TACHYON_STONE, ei.ArtifactSpec_LESSER),
							},
						},
						{
							Spec: &ei.ArtifactSpec{
								Name:   ei.ArtifactSpec_INTERSTELLAR_COMPASS.Enum(),
								Level:  ei.ArtifactSpec_NORMAL.Enum(),
								Rarity: ei.ArtifactSpec_LEGENDARY.Enum(),
							},
							Stones: []*ei.ArtifactSpec{
								stone(ei.ArtifactSpec_QUANTUM_STONE, ei.ArtifactSpec_NORMAL),
								stone(ei.ArtifactSpec_QUANTUM_STONE, ei.ArtifactSpec_NORMAL),
							},
						},
					},
					HabPopulation: []uint64{1000000, 1000000, 1000000, 1000000},
					HabCapacity:   []uint64{1000000, 1000000, 1000000, 1000000},
				},
				ProductionParams: &ei.FarmProductionParams{
					FarmPopulation: proto.Float64(4000000),
					FarmCapacity:   proto.Float64(4000000),
					Elr:            proto.Float64(10.0),
					Sr:             proto.Float64(100.0),
				},
			},
			{
				UserId:             proto.String("EI1000000000000020"),
				UserName:           proto.String("PlayerAllT4"),
				ContributionAmount: proto.Float64(1e12),
				ColleggtibleInfo:   &ei.PlayerColleggtibleInfo{},
				FarmInfo: &ei.PlayerFarmInfo{
					EquippedArtifacts: []*ei.CompleteArtifact{
						{
							Spec: &ei.ArtifactSpec{
								Name:   ei.ArtifactSpec_QUANTUM_METRONOME.Enum(),
								Level:  ei.ArtifactSpec_GREATER.Enum(),
								Rarity: ei.ArtifactSpec_EPIC.Enum(),
							},
							Stones: []*ei.ArtifactSpec{
								stone(ei.ArtifactSpec_TACHYON_STONE, ei.ArtifactSpec_NORMAL),
								stone(ei.ArtifactSpec_QUANTUM_STONE, ei.ArtifactSpec_NORMAL),
							},
						},
					},
					HabPopulation: []uint64{1000000, 1000000, 1000000, 1000000},
					HabCapacity:   []uint64{1000000, 1000000, 1000000, 1000000},
				},
				ProductionParams: &ei.FarmProductionParams{
					FarmPopulation: proto.Float64(4000000),
					FarmCapacity:   proto.Float64(4000000),
					Elr:            proto.Float64(10.0),
					Sr:             proto.Float64(100.0),
				},
			},
		},
	}

	result, _, tiles := renderCoopStatusStones("chan-test", contractID, coopStatus, false, "", false, "")

	var mixedRow, allT4Row string
	for _, line := range strings.Split(result, "\n") {
		if strings.HasPrefix(line, "`") && !strings.HasPrefix(line, "```") {
			if strings.Contains(line, "PlayerMixed") {
				mixedRow = line
			}
			if strings.Contains(line, "PlayerAllT4") {
				allT4Row = line
			}
		}
	}
	if !strings.Contains(mixedRow, "🔹") {
		t.Errorf("expected PlayerMixed row to contain 🔹, got: %s", mixedRow)
	}
	if strings.Contains(allT4Row, "🔹") {
		t.Errorf("expected PlayerAllT4 row NOT to contain 🔹, got: %s", allT4Row)
	}
	if !strings.Contains(result, "🔹Non-T4") {
		t.Errorf("expected legend to contain 🔹Non-T4, got:\n%s", result)
	}
	if !strings.Contains(result, "Non-T4: 2x T3T, 1x T3Q") {
		t.Errorf("expected PlayerMixed non-T4 note in output, got:\n%s", result)
	}
	for _, line := range strings.Split(result, "\n") {
		if strings.Contains(line, "**PlayerMixed** Notes:") && !strings.Contains(line, "Non-T4: 2x T3T, 1x T3Q") {
			t.Errorf("expected PlayerMixed notes line to contain non-T4 detail, got: %s", line)
		}
		if strings.Contains(line, "**PlayerAllT4** Notes:") && strings.Contains(line, "Non-T4:") {
			t.Errorf("expected PlayerAllT4 notes line not to contain non-T4 detail, got: %s", line)
		}
	}

	foundMixedTile := false
	for _, f := range tiles {
		if f.Name == "PlayerMixed" {
			foundMixedTile = true
			if !strings.Contains(f.Value, "Non-T4: 2x T3T, 1x T3Q") {
				t.Errorf("expected PlayerMixed tile to include non-T4 detail, got: %s", f.Value)
			}
		}
		if f.Name == "PlayerAllT4" && strings.Contains(f.Value, "Non-T4:") {
			t.Errorf("expected PlayerAllT4 tile not to include non-T4 detail, got: %s", f.Value)
		}
	}
	if !foundMixedTile {
		t.Fatal("expected PlayerMixed tile to be present")
	}
}

func TestApplyIdealStoneMix_MissingStonesWithLesserUsesPower(t *testing.T) {
	as := artifactSet{
		stones:             4,
		tachStones:         []int{0, 1, 0},
		tachStonesPercent:  1.04,
		tachStoneSlotted:   1,
		quantStones:        []int{0, 0, 1},
		quantStonesPercent: 1.05,
		quantStoneSlotted:  1,
		colleggBuffs:       ei.DimensionBuffs{ELR: 1.0, SR: 1.0, Hab: 1.0},
	}
	apl := []float64{1.02, 1.04, 1.05}
	got := applyIdealStoneMix(&as, 10.0, 10.0, 0.0, false, apl)

	// Correct geometric mean of (1.04 * 1.05 * 1.04^2)^(1/4) ≈ 1.042491,
	// NOT (1.04 * 1.05 * 2 * 1.04)^(1/4) ≈ 1.240.
	if got < 1.04 || got > 1.05 {
		t.Fatalf("expected geometric mean stoneBonusIncrease in [1.04, 1.05], got %f", got)
	}
	if len(as.note) != 1 || !strings.Contains(as.note[0], "2 missing stones valued at 1.04") {
		t.Fatalf("expected missing stones note, got %v", as.note)
	}
}

func TestFormatStoneMix(t *testing.T) {
	if got := formatStoneMix([]int{0, 3, 1}, "Q"); got != "1x T4Q, 3x T3Q" {
		t.Errorf("got %q, want %q", got, "1x T4Q, 3x T3Q")
	}
	if got := formatStoneMix([]int{0, 0, 3}, "T"); got != "3x T4T" {
		t.Errorf("got %q, want %q", got, "3x T4T")
	}
	if got := formatStoneMix([]int{0, 0, 0}, "T"); got != "0 T" {
		t.Errorf("got %q, want %q", got, "0 T")
	}

	origEmotes := ei.EmoteMap
	ei.EmoteMap = map[string]ei.Emotes{
		"st_t4": {Name: "st_t4", ID: "1004"},
		"st_q4": {Name: "st_q4", ID: "2004"},
		"st_q3": {Name: "st_q3", ID: "2003"},
		"st_t3": {Name: "st_t3", ID: "1003"},
	}
	t.Cleanup(func() { ei.EmoteMap = origEmotes })

	if got := formatStoneMix([]int{0, 0, 3}, "T"); got != "3x <:st_t4:1004>" {
		t.Errorf("emoji T4T mix = %q, want %q", got, "3x <:st_t4:1004>")
	}
	if got := formatStoneMix([]int{1, 3, 1}, "Q"); got != "1x <:st_q4:2004>, 3x <:st_q3:2003>, 1x T2Q" {
		t.Errorf("emoji Q mix with fallback = %q, want %q", got, "1x <:st_q4:2004>, 3x <:st_q3:2003>, 1x T2Q")
	}
	if got := formatNonT4StoneNote([]int{0, 2, 2}, []int{0, 1, 2}); got != "Non-T4: 2x <:st_t3:1003>, 1x <:st_q3:2003>" {
		t.Errorf("emoji non-T4 note = %q, want %q", got, "Non-T4: 2x <:st_t3:1003>, 1x <:st_q3:2003>")
	}
}

func TestApplyIdealStoneMix_NonT4ExactMixAndMatch(t *testing.T) {
	apl := []float64{1.02, 1.04, 1.05}

	// Pool: 3x T3, 4x T4 (7 stones). With baseLR=12.146471, baseSR=11.821108:
	// - Unconstrained optimum is 3x T4T / 1x T4Q, 3x T3Q (ELR=13.962).
	// - Keeping equipped T4 split (2x T4T / 2x T4Q) gives 2x T4T, 1x T3T / 2x T4Q, 2x T3Q (ELR=13.927),
	//   which is >=99% of unconstrained optimum and requires no T4 swaps.
	t.Run("prefers keeping equipped T4 split when non-T4 swap is within 1%", func(t *testing.T) {
		as := artifactSet{
			stones:             7,
			tachStones:         []int{0, 2, 2},
			tachStonesPercent:  1.04 * 1.04 * 1.05 * 1.05,
			tachStoneSlotted:   4,
			quantStones:        []int{0, 1, 2},
			quantStonesPercent: 1.04 * 1.05 * 1.05,
			quantStoneSlotted:  3,
			colleggBuffs:       ei.DimensionBuffs{ELR: 1.0, SR: 1.0, Hab: 1.0},
		}
		applyIdealStoneMix(&as, 12.146471, 11.821108, 0.0, false, apl)

		if as.exactMixMatch {
			t.Fatalf("expected exactMixMatch=false for suboptimal mixed stones")
		}
		if got := formatStoneMix(as.tachWantMix, "T"); got != "2x T4T, 1x T3T" {
			t.Errorf("tachWantMix = %q, want %q", got, "2x T4T, 1x T3T")
		}
		if got := formatStoneMix(as.quantWantMix, "Q"); got != "2x T4Q, 2x T3Q" {
			t.Errorf("quantWantMix = %q, want %q", got, "2x T4Q, 2x T3Q")
		}
		if as.tachWant != 3 || as.quantWant != 4 {
			t.Errorf("tachWant/quantWant = %d/%d, want 3/4", as.tachWant, as.quantWant)
		}
	})

	t.Run("already optimal for equipped T4 split is marked checked", func(t *testing.T) {
		as := artifactSet{
			stones:             7,
			tachStones:         []int{0, 1, 2},
			tachStonesPercent:  1.04 * 1.05 * 1.05,
			tachStoneSlotted:   3,
			quantStones:        []int{0, 2, 2},
			quantStonesPercent: 1.04 * 1.04 * 1.05 * 1.05,
			quantStoneSlotted:  4,
			colleggBuffs:       ei.DimensionBuffs{ELR: 1.0, SR: 1.0, Hab: 1.0},
		}
		applyIdealStoneMix(&as, 12.146471, 11.821108, 0.0, false, apl)

		if !as.exactMixMatch {
			t.Fatalf("expected exactMixMatch=true when equipped stones are optimal without swapping T4s")
		}
		if as.tachWant != 3 || as.quantWant != 4 {
			t.Errorf("tachWant/quantWant = %d/%d, want 3/4", as.tachWant, as.quantWant)
		}
	})

	t.Run("recommends T4 swap when keeping T4 split loses more than 1%", func(t *testing.T) {
		as := artifactSet{
			stones:             7,
			tachStones:         []int{0, 0, 4},
			tachStonesPercent:  1.05 * 1.05 * 1.05 * 1.05,
			tachStoneSlotted:   4,
			quantStones:        []int{0, 3, 0},
			quantStonesPercent: 1.04 * 1.04 * 1.04,
			quantStoneSlotted:  3,
			colleggBuffs:       ei.DimensionBuffs{ELR: 1.0, SR: 1.0, Hab: 1.0},
		}
		applyIdealStoneMix(&as, 12.146471, 11.821108, 0.0, false, apl)

		if as.exactMixMatch {
			t.Fatalf("expected exactMixMatch=false when T4 split is far from optimal")
		}
		if got := formatStoneMix(as.tachWantMix, "T"); got != "3x T4T" {
			t.Errorf("tachWantMix = %q, want %q", got, "3x T4T")
		}
		if got := formatStoneMix(as.quantWantMix, "Q"); got != "1x T4Q, 3x T3Q" {
			t.Errorf("quantWantMix = %q, want %q", got, "1x T4Q, 3x T3Q")
		}
	})
}

func TestCountOwnedTachyonQuantumStones(t *testing.T) {
	backup := &ei.Backup{
		ArtifactsDb: &ei.ArtifactsDB{
			InventoryItems: []*ei.ArtifactInventoryItem{
				{
					Quantity: proto.Float64(3),
					Artifact: &ei.CompleteArtifact{
						Spec: &ei.ArtifactSpec{
							Name:  ei.ArtifactSpec_TACHYON_STONE.Enum(),
							Level: ei.ArtifactSpec_LESSER.Enum(),
						},
					},
				},
				{
					Quantity: proto.Float64(1),
					Artifact: &ei.CompleteArtifact{
						Spec: &ei.ArtifactSpec{
							Name:  ei.ArtifactSpec_TACHYON_STONE.Enum(),
							Level: ei.ArtifactSpec_NORMAL.Enum(),
						},
					},
				},
				{
					Quantity: proto.Float64(1),
					Artifact: &ei.CompleteArtifact{
						Spec: &ei.ArtifactSpec{
							Name:   ei.ArtifactSpec_QUANTUM_METRONOME.Enum(),
							Level:  ei.ArtifactSpec_GREATER.Enum(),
							Rarity: ei.ArtifactSpec_EPIC.Enum(),
						},
						// Slotted T4 stones in inventory artifacts must be ignored.
						// Slotted T2/T3 stones are still counted.
						Stones: []*ei.ArtifactSpec{
							{Name: ei.ArtifactSpec_TACHYON_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
							{Name: ei.ArtifactSpec_QUANTUM_STONE.Enum(), Level: ei.ArtifactSpec_NORMAL.Enum()},
							{Name: ei.ArtifactSpec_QUANTUM_STONE.Enum(), Level: ei.ArtifactSpec_LESSER.Enum()},
						},
					},
				},
				{
					Quantity: proto.Float64(2),
					Artifact: &ei.CompleteArtifact{
						Spec: &ei.ArtifactSpec{
							Name:  ei.ArtifactSpec_QUANTUM_STONE.Enum(),
							Level: ei.ArtifactSpec_LESSER.Enum(),
						},
					},
				},
			},
		},
	}

	tach, quant := countOwnedTachyonQuantumStones(backup)
	if len(tach) != 3 || tach[0] != 0 || tach[1] != 3 || tach[2] != 1 {
		t.Errorf("tach = %v, want [0 3 1]", tach)
	}
	if len(quant) != 3 || quant[0] != 0 || quant[1] != 3 || quant[2] != 0 {
		t.Errorf("quant = %v, want [0 3 0]", quant)
	}
}

func TestApplyIdealStoneMix_WithInventoryCounts(t *testing.T) {
	apl := []float64{1.02, 1.04, 1.05}

	t.Run("respects lack of spare T4 tachyon stone", func(t *testing.T) {
		as := artifactSet{
			stones:             7,
			tachStones:         []int{0, 2, 2},
			tachStonesPercent:  1.04 * 1.04 * 1.05 * 1.05,
			tachStoneSlotted:   4,
			quantStones:        []int{0, 1, 2},
			quantStonesPercent: 1.04 * 1.05 * 1.05,
			quantStoneSlotted:  3,
			ownedTachStones:    []int{0, 2, 2}, // No extra T4T available
			ownedQuantStones:   []int{0, 2, 2}, // Has 1 extra T3Q
			colleggBuffs:       ei.DimensionBuffs{ELR: 1.0, SR: 1.0, Hab: 1.0},
		}
		applyIdealStoneMix(&as, 12.146471, 11.821108, 0.0, false, apl)

		if as.exactMixMatch {
			t.Fatalf("expected exactMixMatch=false")
		}
		if got := formatStoneMix(as.tachWantMix, "T"); got != "2x T4T, 1x T3T" {
			t.Errorf("tachWantMix = %q, want %q", got, "2x T4T, 1x T3T")
		}
		if got := formatStoneMix(as.quantWantMix, "Q"); got != "2x T4Q, 2x T3Q" {
			t.Errorf("quantWantMix = %q, want %q", got, "2x T4Q, 2x T3Q")
		}
	})

	t.Run("uses spare T4 tachyon stone when owned", func(t *testing.T) {
		as := artifactSet{
			stones:             7,
			tachStones:         []int{0, 2, 2},
			tachStonesPercent:  1.04 * 1.04 * 1.05 * 1.05,
			tachStoneSlotted:   4,
			quantStones:        []int{0, 1, 2},
			quantStonesPercent: 1.04 * 1.05 * 1.05,
			quantStoneSlotted:  3,
			ownedTachStones:    []int{0, 2, 3}, // Has 1 extra T4T
			ownedQuantStones:   []int{0, 3, 2}, // Has extra T3Q
			colleggBuffs:       ei.DimensionBuffs{ELR: 1.0, SR: 1.0, Hab: 1.0},
		}
		applyIdealStoneMix(&as, 12.146471, 11.821108, 0.0, false, apl)

		if as.exactMixMatch {
			t.Fatalf("expected exactMixMatch=false")
		}
		if got := formatStoneMix(as.tachWantMix, "T"); got != "3x T4T" {
			t.Errorf("tachWantMix = %q, want %q", got, "3x T4T")
		}
		if got := formatStoneMix(as.quantWantMix, "Q"); got != "2x T4Q, 2x T3Q" {
			t.Errorf("quantWantMix = %q, want %q", got, "2x T4Q, 2x T3Q")
		}
	})
}

func TestHandleStonesPage_RepopulatesAfterRestart(t *testing.T) {
	uuidStr := "test-restart-uuid"
	channelID := "200"
	contractID := "test-restart-contract"
	coopID := "test-coop"

	origDownload := downloadStonesForRepopulate
	t.Cleanup(func() {
		downloadStonesForRepopulate = origDownload
		stonesCacheMutex.Lock()
		delete(stonesCacheMap, uuidStr)
		stonesCacheMutex.Unlock()
		delete(Contracts, channelID)
	})

	calls := 0
	var gotDetails bool
	downloadStonesForRepopulate = func(chID, cID, coID string, details bool, soloName string, useBuffHistory bool, eeidOverride string) (string, string, []dc.EmbedField, stonesTableData) {
		calls++
		gotDetails = details
		s := "Stones Report header\n```NAME T Q ELR\nPlayerA 3√ 4√ 10.000\n```Footer\n"
		tiles := []dc.EmbedField{{Name: "PlayerA", Value: "T 3 / Q 4"}}
		return s, "", tiles, stonesTableData{}
	}

	// Register a running contract in the channel (cache map is empty, simulating restart).
	Contracts[channelID] = &Contract{
		ContractID: contractID,
		CoopID:     coopID,
		Location: []*LocationData{
			{ChannelID: channelID},
		},
	}

	event := dctest.ComponentButtonEventFull("100", channelID, "300", "400", "fd_stones#"+uuidStr+"#details")
	HandleStonesPage(nil, event)

	if calls != 1 {
		t.Fatalf("expected exactly 1 repopulate call, got %d", calls)
	}
	if !gotDetails {
		t.Errorf("expected details flag to be toggled on during repopulate")
	}
	stonesCacheMutex.Lock()
	_, cached := stonesCacheMap[uuidStr]
	stonesCacheMutex.Unlock()
	if !cached {
		t.Errorf("expected repopulated cache entry %q to be saved", uuidStr)
	}
	if event.LastResponse == nil {
		t.Fatal("expected edit response after repopulating")
	}
	if strings.Contains(event.LastResponse.Content, "expired") {
		t.Errorf("expected report instead of expired message, got: %q", event.LastResponse.Content)
	}

	// Without a contract in the channel, a missing UUID still returns expired message using Components V2.
	missingEvent := dctest.ComponentButtonEventFull("100", "999", "301", "400", "fd_stones#missing-uuid#refresh")
	HandleStonesPage(nil, missingEvent)
	if missingEvent.LastResponse == nil {
		t.Fatal("expected edit response when no contract exists")
	}
	if missingEvent.LastResponse.ComponentsV1 {
		t.Errorf("expected expired response to use Components V2 (ComponentsV1=false)")
	}
	if len(missingEvent.LastResponse.Components) != 1 {
		t.Fatalf("expected 1 TextDisplay component in expired response, got %d", len(missingEvent.LastResponse.Components))
	}
	td, ok := missingEvent.LastResponse.Components[0].(dc.TextDisplay)
	if !ok || !strings.Contains(td.Content, "expired") {
		t.Fatalf("expected expired TextDisplay component, got: %+v", missingEvent.LastResponse.Components[0])
	}

	// Without a contract in the channel, a Components V2 TextDisplay link still repopulates.
	v2Payload := []byte(`{
		"id": "1",
		"application_id": "2",
		"type": 3,
		"token": "test-token",
		"version": 1,
		"guild_id": "100",
		"channel": {"id": "888", "type": 0},
		"user": {"id": "400", "username": "tester", "discriminator": "0"},
		"message": {
			"id": "302",
			"channel_id": "888",
			"content": "",
			"flags": 32768,
			"timestamp": "2026-01-01T00:00:00Z",
			"author": {"id": "1", "username": "bot", "discriminator": "0"},
			"components": [
				{"type": 10, "content": "Stones Report for AAA test-v2-contract/[**my-coop**](https://eicoop-carpet.netlify.app/test-v2-contract/my-coop) | [**SR Sandbox**](https://example.com)"}
			]
		},
		"data": {"custom_id": "fd_stones#test-v2-uuid#details", "component_type": 2}
	}`)
	v2Event, err := dc.NewComponentEventFromPayload(v2Payload)
	if err != nil {
		t.Fatalf("NewComponentEventFromPayload failed: %v", err)
	}
	var gotContract, gotCoop string
	downloadStonesForRepopulate = func(chID, cID, coID string, details bool, soloName string, useBuffHistory bool, eeidOverride string) (string, string, []dc.EmbedField, stonesTableData) {
		gotContract = cID
		gotCoop = coID
		return "Stones Report header\n```NAME T Q ELR\nPlayerA 3√ 4√ 10.000\n```Footer\n", "", []dc.EmbedField{{Name: "PlayerA", Value: "T 3 / Q 4"}}, stonesTableData{}
	}
	t.Cleanup(func() {
		stonesCacheMutex.Lock()
		delete(stonesCacheMap, "test-v2-uuid")
		stonesCacheMutex.Unlock()
	})
	HandleStonesPage(nil, v2Event)
	if gotContract != "test-v2-contract" || gotCoop != "my-coop" {
		t.Fatalf("extracted contract/coop = %q/%q, want %q/%q", gotContract, gotCoop, "test-v2-contract", "my-coop")
	}
}
