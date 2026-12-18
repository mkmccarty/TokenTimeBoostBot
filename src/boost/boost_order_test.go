package boost

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

func TestBoostOrderUnselected(t *testing.T) {
	original := []string{"u1", "u2", "u3", "u4"}
	selected := []string{"u2", "u4"}
	got := boostOrderUnselected(original, selected)
	want := []string{"u1", "u3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected unselected list: got=%v want=%v", got, want)
	}
}

func TestBoostOrderVisiblePage(t *testing.T) {
	values := make([]string, 0, boostOrderPageSize+4)
	for i := 1; i <= boostOrderPageSize+4; i++ {
		values = append(values, "u"+strconv.Itoa(i))
	}

	page0 := boostOrderVisiblePage(values, 0)
	if len(page0) != boostOrderPageSize {
		t.Fatalf("expected first page to have %d items, got %d", boostOrderPageSize, len(page0))
	}
	page1 := boostOrderVisiblePage(values, 1)
	if len(page1) != 4 {
		t.Fatalf("expected second page to have 4 items, got %d", len(page1))
	}
}

func TestApplyBoostOrderSelectionActiveContractSetsNextBooster(t *testing.T) {
	contract := &Contract{
		State:                ContractStateFastrun,
		Order:                []string{"u1", "u2", "u3"},
		CurrentBoosterUserID: "u3",
		BoostPosition:        2,
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateBoosted},
			"u2": {BoostState: BoostStateUnboosted},
			"u3": {BoostState: BoostStateBoosted},
		},
	}

	applyBoostOrderSelection(contract, []string{"u3", "u1", "u2"}, true)

	if !reflect.DeepEqual(contract.Order, []string{"u3", "u1", "u2"}) {
		t.Fatalf("unexpected order: %v", contract.Order)
	}
	if contract.CurrentBoosterUserID != "u2" {
		t.Fatalf("expected current booster u2, got %q", contract.CurrentBoosterUserID)
	}
	if contract.OrderRevision != 1 {
		t.Fatalf("expected order revision 1, got %d", contract.OrderRevision)
	}
}

func TestApplyBoostOrderSelectionSignupDoesNotChangeCurrent(t *testing.T) {
	contract := &Contract{
		State:                ContractStateSignup,
		Order:                []string{"u1", "u2"},
		CurrentBoosterUserID: "u2",
		BoostPosition:        1,
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateUnboosted},
			"u2": {BoostState: BoostStateUnboosted},
		},
	}

	applyBoostOrderSelection(contract, []string{"u2", "u1"}, true)

	if contract.CurrentBoosterUserID != "u2" {
		t.Fatalf("expected current booster to remain unchanged in signup, got %q", contract.CurrentBoosterUserID)
	}
}

func TestBoostOrderButtonLabelIncludesTE(t *testing.T) {
	contract := &Contract{
		State:      ContractStateFastrun,
		BoostOrder: ContractOrderSignup,
		Boosters: map[string]*Booster{
			"u1": {Nick: "VeryLongNickNameForTesting", TECount: 123},
		},
	}

	label := boostOrderButtonLabel(contract, "u1")
	if !strings.Contains(label, "(TE:123)") {
		t.Fatalf("expected TE suffix in label, got %q", label)
	}
}

func TestBoostOrderButtonLabelHidesZeroTE(t *testing.T) {
	contract := &Contract{
		State:      ContractStateFastrun,
		BoostOrder: ContractOrderSignup,
		Boosters: map[string]*Booster{
			"u1": {Nick: "Alpha", TECount: 0},
		},
	}

	label := boostOrderButtonLabel(contract, "u1")
	if strings.Contains(label, "(TE:0)") {
		t.Fatalf("did not expect zero TE suffix in label, got %q", label)
	}
}

func TestBoostOrderButtonLabelHidesUnknownTE(t *testing.T) {
	contract := &Contract{
		State:      ContractStateFastrun,
		BoostOrder: ContractOrderSignup,
		Boosters: map[string]*Booster{
			"u1": {Nick: "Alpha", TECount: -1},
		},
	}

	label := boostOrderButtonLabel(contract, "u1")
	if strings.Contains(label, "(TE:") {
		t.Fatalf("did not expect unknown TE suffix in label, got %q", label)
	}
}

func TestBoostOrderButtonLabelIncludesELR(t *testing.T) {
	contract := &Contract{
		State:      ContractStateFastrun,
		BoostOrder: ContractOrderELR,
		Boosters: map[string]*Booster{
			"u1": {Nick: "Alpha", ArtifactSet: ArtifactSet{LayRate: 1.2345}},
		},
	}

	label := boostOrderButtonLabel(contract, "u1")
	if !strings.Contains(label, "(ELR:1.23)") {
		t.Fatalf("expected ELR suffix in label, got %q", label)
	}
}

func TestClearBoostOrderSessionsForUserContract(t *testing.T) {
	boostOrderSessions = map[string]*boostOrderSession{
		"keep-other-contract": {
			uuidStr:      "keep-other-contract",
			userID:       "u1",
			contractHash: "c2",
			expiresAt:    time.Now().Add(time.Minute),
		},
		"remove-this": {
			uuidStr:      "remove-this",
			userID:       "u1",
			contractHash: "c1",
			expiresAt:    time.Now().Add(time.Minute),
		},
		"keep-other-user": {
			uuidStr:      "keep-other-user",
			userID:       "u2",
			contractHash: "c1",
			expiresAt:    time.Now().Add(time.Minute),
		},
	}

	clearBoostOrderSessionsForUserContract("u1", "c1")

	if _, ok := boostOrderSessions["remove-this"]; ok {
		t.Fatalf("expected matching session to be removed")
	}
	if _, ok := boostOrderSessions["keep-other-contract"]; !ok {
		t.Fatalf("expected different-contract session to be kept")
	}
	if _, ok := boostOrderSessions["keep-other-user"]; !ok {
		t.Fatalf("expected different-user session to be kept")
	}
}

func TestBoostOrderSeededSelectionStartedContract(t *testing.T) {
	contract := &Contract{
		State: ContractStateFastrun,
		Order: []string{"u1", "u2", "u3", "u4"},
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateBoosted},
			"u2": {BoostState: BoostStateUnboosted},
			"u3": {BoostState: BoostStateBoosted},
			"u4": {BoostState: BoostStateTokenTime},
		},
	}

	got := boostOrderSeededSelection(contract)
	want := []string{"u1", "u3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected seeded selection: got=%v want=%v", got, want)
	}
}

func TestBoostOrderSeededSelectionSignupContract(t *testing.T) {
	contract := &Contract{
		State: ContractStateSignup,
		Order: []string{"u1", "u2"},
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateBoosted},
			"u2": {BoostState: BoostStateBoosted},
		},
	}

	got := boostOrderSeededSelection(contract)
	if len(got) != 0 {
		t.Fatalf("expected no seeded users in signup state, got=%v", got)
	}
}

func TestBoostOrderExclude(t *testing.T) {
	values := []string{"u1", "u2", "u3", "u4"}
	excludes := []string{"u1", "u3"}

	got := boostOrderExclude(values, excludes)
	want := []string{"u2", "u4"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected filtered values: got=%v want=%v", got, want)
	}
}

func TestBoostOrderHasReorderTargetsFalseWhenAllBoosted(t *testing.T) {
	contract := &Contract{
		State: ContractStateFastrun,
		Order: []string{"u1", "u2"},
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateBoosted},
			"u2": {BoostState: BoostStateBoosted},
		},
	}

	if boostOrderHasReorderTargets(contract) {
		t.Fatalf("expected no reorder targets when everyone is boosted")
	}
}

func TestBoostOrderHasReorderTargetsTrueWhenAnyUnboosted(t *testing.T) {
	contract := &Contract{
		State: ContractStateFastrun,
		Order: []string{"u1", "u2"},
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateBoosted},
			"u2": {BoostState: BoostStateUnboosted},
		},
	}

	if !boostOrderHasReorderTargets(contract) {
		t.Fatalf("expected reorder targets when at least one player is unboosted")
	}
}

func TestBoostOrderUndoRemovesPreviousFillStep(t *testing.T) {
	session := &boostOrderSession{
		selected:  []string{"u1", "u4", "u2", "u3", "u5"},
		undoSteps: []int{1, 3},
	}

	removedIDs, removed := boostOrderUndoLastStep(session)
	if removed != 3 {
		t.Fatalf("expected undo to remove fill step of 3, got %d", removed)
	}
	wantSelected := []string{"u1", "u4"}
	if !reflect.DeepEqual(session.selected, wantSelected) {
		t.Fatalf("unexpected selected after undo: got=%v want=%v", session.selected, wantSelected)
	}
	wantRemovedIDs := []string{"u2", "u3", "u5"}
	if !reflect.DeepEqual(removedIDs, wantRemovedIDs) {
		t.Fatalf("unexpected removed IDs: got=%v want=%v", removedIDs, wantRemovedIDs)
	}
	wantSteps := []int{1}
	if !reflect.DeepEqual(session.undoSteps, wantSteps) {
		t.Fatalf("unexpected undo steps after undo: got=%v want=%v", session.undoSteps, wantSteps)
	}
}

func TestBoostOrderUndoReverseMode(t *testing.T) {
	session := &boostOrderSession{
		selected:    []string{"u1", "u2", "u3", "u4"},
		undoSteps:   []int{1, -2},
		bottomCount: 2,
	}

	removedIDs, removed := boostOrderUndoLastStep(session)
	if removed != 2 {
		t.Fatalf("expected undo to remove 2 items, got %d", removed)
	}
	if session.bottomCount != 0 {
		t.Fatalf("expected bottomCount to be 0, got %d", session.bottomCount)
	}
	wantSelected := []string{"u1", "u2"}
	if !reflect.DeepEqual(session.selected, wantSelected) {
		t.Fatalf("unexpected selected after undo: got=%v want=%v", session.selected, wantSelected)
	}
	wantRemovedIDs := []string{"u3", "u4"}
	if !reflect.DeepEqual(removedIDs, wantRemovedIDs) {
		t.Fatalf("unexpected removed IDs: got=%v want=%v", removedIDs, wantRemovedIDs)
	}
	wantSteps := []int{1}
	if !reflect.DeepEqual(session.undoSteps, wantSteps) {
		t.Fatalf("unexpected undo steps after undo: got=%v want=%v", session.undoSteps, wantSteps)
	}
}

func TestBoostOrderCommandPath(t *testing.T) {
	if got := boostOrderCommandPath(""); got != "/boost-order" {
		t.Fatalf("expected default command path '/boost-order', got %q", got)
	}
	if got := boostOrderCommandPath("catalyst"); got != "/catalyst" {
		t.Fatalf("expected alias command path '/catalyst', got %q", got)
	}
}

func TestApplyBoostOrderSelectionKeepCurrentBooster(t *testing.T) {
	// Test that when changeCurrentBooster is false, the current booster is kept in new position
	contract := &Contract{
		State:                ContractStateFastrun,
		Order:                []string{"u1", "u2", "u3"},
		CurrentBoosterUserID: "u2",
		BoostPosition:        1,
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateBoosted},
			"u2": {BoostState: BoostStateUnboosted},
			"u3": {BoostState: BoostStateUnboosted},
		},
	}

	applyBoostOrderSelection(contract, []string{"u3", "u2", "u1"}, false)

	if contract.CurrentBoosterUserID != "u2" {
		t.Fatalf("expected current booster to remain u2 when changeCurrentBooster=false, got %q", contract.CurrentBoosterUserID)
	}
	if !reflect.DeepEqual(contract.Order, []string{"u3", "u2", "u1"}) {
		t.Fatalf("expected order [u3 u2 u1], got %v", contract.Order)
	}
}

func TestApplyBoostOrderSelectionKeepCurrentBoosterRemovedFallbackToFirstUnboosted(t *testing.T) {
	// Test that when current booster is removed and changeCurrentBooster=false, fallback to first unboosted
	contract := &Contract{
		State:                ContractStateFastrun,
		Order:                []string{"u1", "u2", "u3"},
		CurrentBoosterUserID: "u2",
		BoostPosition:        1,
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateBoosted},
			"u2": {BoostState: BoostStateUnboosted},
			"u3": {BoostState: BoostStateUnboosted},
		},
	}

	// Removed u2 from boosters but it's in the new order for test setup; we'll use u1, u3
	applyBoostOrderSelection(contract, []string{"u1", "u3"}, false)

	// u2 was removed (not in new order), so should fallback to first unboosted which is u3
	if contract.CurrentBoosterUserID != "u3" {
		t.Fatalf("expected current booster to fallback to u3 after u2 removed, got %q", contract.CurrentBoosterUserID)
	}
}

func TestApplyBoostOrderSelectionKeepCurrentBoosterRemovedAllBoosted(t *testing.T) {
	// Test that when current booster is removed and all others are boosted, currentBooster clears
	contract := &Contract{
		State:                ContractStateFastrun,
		Order:                []string{"u1", "u2", "u3"},
		CurrentBoosterUserID: "u2",
		BoostPosition:        1,
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateBoosted},
			"u2": {BoostState: BoostStateUnboosted},
			"u3": {BoostState: BoostStateBoosted},
		},
	}

	applyBoostOrderSelection(contract, []string{"u1", "u3"}, false)

	// u2 removed, both u1 and u3 are boosted, so should clear current booster
	if contract.CurrentBoosterUserID != "" {
		t.Fatalf("expected current booster to clear when all remaining are boosted, got %q", contract.CurrentBoosterUserID)
	}
}

func TestApplyBoostOrderSelectionUpdatesStartTimeWhenCurrentChanges(t *testing.T) {
	oldStart := time.Now().Add(-10 * time.Minute)
	contract := &Contract{
		State:                ContractStateFastrun,
		Order:                []string{"u1", "u2"},
		CurrentBoosterUserID: "u1",
		BoostPosition:        0,
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateTokenTime, StartTime: oldStart},
			"u2": {BoostState: BoostStateUnboosted, StartTime: oldStart},
		},
	}

	applyBoostOrderSelection(contract, []string{"u2", "u1"}, true)

	if contract.CurrentBoosterUserID != "u2" {
		t.Fatalf("expected current booster to be u2, got %q", contract.CurrentBoosterUserID)
	}
	if !contract.Boosters["u2"].StartTime.After(oldStart) {
		t.Fatalf("expected u2 StartTime to be updated when selected as new current booster")
	}
}

func TestApplyBoostOrderSelectionDoesNotUpdateStartTimeWhenCurrentUnchanged(t *testing.T) {
	oldStart := time.Now().Add(-10 * time.Minute)
	contract := &Contract{
		State:                ContractStateFastrun,
		Order:                []string{"u1", "u2"},
		CurrentBoosterUserID: "u1",
		BoostPosition:        0,
		Boosters: map[string]*Booster{
			"u1": {BoostState: BoostStateTokenTime, StartTime: oldStart},
			"u2": {BoostState: BoostStateUnboosted, StartTime: oldStart},
		},
	}

	applyBoostOrderSelection(contract, []string{"u1", "u2"}, false)

	if contract.CurrentBoosterUserID != "u1" {
		t.Fatalf("expected current booster to remain u1, got %q", contract.CurrentBoosterUserID)
	}
	if !contract.Boosters["u1"].StartTime.Equal(oldStart) {
		t.Fatalf("expected u1 StartTime to remain unchanged when current booster does not change")
	}
}

func TestBoostOrderButtonLabelIncludesIHR(t *testing.T) {
	contract := &Contract{
		State:      ContractStateFastrun,
		BoostOrder: ContractOrderIHR,
		Boosters: map[string]*Booster{
			"u1": {Nick: "Alpha", IHRRate: 256789.12},
		},
	}

	label := boostOrderButtonLabel(contract, "u1")
	if !strings.Contains(label, "(IHR:256.78K)") {
		t.Fatalf("expected IHR suffix in label, got %q", label)
	}
}

func TestReorderBoostersIHR(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderIHR,
		Order:      []string{"u1", "u2", "u3"},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1", IHRRate: 10000.0},
			"u2": {UserID: "u2", IHRRate: 50000.0},
			"u3": {UserID: "u3", IHRRate: 25000.0},
		},
	}

	reorderBoosters(contract)

	expectedOrder := []string{"u2", "u3", "u1"}
	for i, name := range contract.Order {
		if name != expectedOrder[i] {
			t.Fatalf("expected order %v, got %v", expectedOrder, contract.Order)
		}
	}
}

func TestBoostOrderButtonLabelIncludesIHRFuzzy(t *testing.T) {
	contract := &Contract{
		State:      ContractStateFastrun,
		BoostOrder: ContractOrderIHRFuzzy,
		Boosters: map[string]*Booster{
			"u1": {Nick: "Alpha", IHRRate: 256789.12},
		},
	}

	label := boostOrderButtonLabel(contract, "u1")
	if !strings.Contains(label, "(IHR:256.78K)") {
		t.Fatalf("expected IHR suffix in label, got %q", label)
	}
}

func TestReorderBoostersIHRFuzzy(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderIHRFuzzy,
		Order:      []string{"u1", "u2", "u3"},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1", IHRRate: 10000.0},
			"u2": {UserID: "u2", IHRRate: 50000.0},
			"u3": {UserID: "u3", IHRRate: 25000.0},
		},
	}

	reorderBoosters(contract)

	// Since there is a random offset, we won't assert the exact order, but we can verify it doesn't crash
	// and is populated.
	if len(contract.Order) != 3 {
		t.Fatalf("expected order to have 3 elements, got %d", len(contract.Order))
	}
}

func TestOriginalOrderPreservedOnStart(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderIHR,
		Order:      []string{"u1", "u2"},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1", IHRRate: 1000.0},
			"u2": {UserID: "u2", IHRRate: 5000.0},
		},
	}

	reorderBoosters(contract)
	contract.OriginalOrder = append([]string(nil), contract.Order...)

	if len(contract.OriginalOrder) != 2 || contract.OriginalOrder[0] != "u2" || contract.OriginalOrder[1] != "u1" {
		t.Fatalf("expected OriginalOrder [u2 u1], got %v", contract.OriginalOrder)
	}
}

func TestCalculateIHRRateFromDBDeflectorWithLife(t *testing.T) {
	userID := "test_deflector_wlife_user"
	farmerstate.SetMiscSettingString(userID, "TE", "100")
	farmerstate.SetMiscSettingString(userID, "chalice", "T4L") // 3 slots

	// Standard T4L deflector without _L suffix -> stone slots excluded
	farmerstate.SetMiscSettingString(userID, "defl-ihr", "T4L")
	rateWithoutLife, _ := CalculateIHRRateFromDB(userID)

	// Deflector T4L w/Life -> 3 stone slots included
	farmerstate.SetMiscSettingString(userID, "defl-ihr", "T4L_L")
	rateWithLife, _ := CalculateIHRRateFromDB(userID)

	if rateWithLife <= rateWithoutLife {
		t.Fatalf("expected IHR rate with life deflector (%.2f) to be higher than without (%.2f)", rateWithLife, rateWithoutLife)
	}
}

func TestBoostOrderSortRemainingFuzzyIHRCalcLog(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderSignup,
		Order:      []string{"u1", "u2"},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1", IHRRate: 1000.0, IHRCalcLog: "Base=1000.00"},
			"u2": {UserID: "u2", IHRRate: 5000.0},
		},
	}

	boostOrderSortRemaining(contract, []string{"u1", "u2"}, "fuzzyihr")

	if !strings.Contains(contract.Boosters["u1"].IHRCalcLog, "Fuzzy (Max=") {
		t.Fatalf("expected u1 IHRCalcLog to contain Fuzzy details, got %q", contract.Boosters["u1"].IHRCalcLog)
	}
	if !strings.Contains(contract.Boosters["u2"].IHRCalcLog, "Fuzzy (Max=") {
		t.Fatalf("expected u2 IHRCalcLog to contain Fuzzy details, got %q", contract.Boosters["u2"].IHRCalcLog)
	}

	// Verify repeat sort doesn't duplicate Fuzzy string recursively
	boostOrderSortRemaining(contract, []string{"u1", "u2"}, "fuzzyihr")
	if strings.Count(contract.Boosters["u1"].IHRCalcLog, "Fuzzy (") != 1 {
		t.Fatalf("expected single Fuzzy entry in u1 IHRCalcLog, got %q", contract.Boosters["u1"].IHRCalcLog)
	}
}

func TestContractHelpersDesignationAndDefaulting(t *testing.T) {
	contract := &Contract{
		State:            ContractStateSignup,
		BoostOrder:       ContractOrderCustom,
		CustomOrderLines: []string{"<ROLE", "<IHR"},
		Order:            []string{"u1", "u2", "guest1"},
		Boosters: map[string]*Booster{
			"u1": {
				UserID:  "u1",
				Nick:    "MainPlayer",
				IHRRate: 1000,
			},
			"u2": {
				UserID:  "u2",
				Nick:    "SecondPlayer",
				IHRRate: 2000,
			},
			"guest1": {
				UserID:  "guest1",
				Name:    "GuestAlt",
				IHRRate: 3000,
			},
		},
	}

	// 1. Check parsing of farmer list by mention, ID, nickname/name, and boost list numbers
	matched, notFound := parseContractFarmerList(contract, "<@u1>, GuestAlt, unknownGuy, 2, 99")
	if len(notFound) != 2 || !slices.Contains(notFound, "unknownGuy") || !slices.Contains(notFound, "99") {
		t.Fatalf("expected notFound to have unknownGuy and 99, got %v", notFound)
	}
	// order is [u1, u2, guest1] -> position 2 corresponds to u2
	if len(matched) != 3 || !slices.Contains(matched, "u1") || !slices.Contains(matched, "u2") || !slices.Contains(matched, "guest1") {
		t.Fatalf("expected matched [u1, u2, guest1], got %v", matched)
	}

	// Test name priority if farmer is named a number
	contract.Boosters["guest1"].Nick = "2"
	matchedName, notFoundName := parseContractFarmerList(contract, "2")
	if len(notFoundName) != 0 || len(matchedName) != 1 || matchedName[0] != "guest1" {
		t.Fatalf("expected '2' to match farmer with nick '2' first (guest1), got %v", matchedName)
	}
	contract.Boosters["guest1"].Nick = ""

	// 2. Mark guest1 and u2 as helpers
	contract.Boosters["guest1"].IsAlt = true
	contract.Boosters["u2"].IsAlt = true

	// Custom Order with <ROLE should place u1 (non-helper main) first, despite u2 and guest1 having higher IHR
	sorted := sortCustomRemaining(contract, contract.Order, contract.CustomOrderLines, false)
	if sorted[0] != "u1" {
		t.Fatalf("expected non-helper u1 to be first, got %s", sorted[0])
	}
	if !contract.Boosters["guest1"].IsAlt || !contract.Boosters["u2"].IsAlt {
		t.Fatalf("expected guest1 and u2 to be marked as helper")
	}

	// 3. Clear helper status
	contract.Boosters["guest1"].IsAlt = false
	contract.Boosters["u2"].IsAlt = false

	sortedAfterClear := sortCustomRemaining(contract, contract.Order, contract.CustomOrderLines, false)
	// Now with all non-helpers, higher IHR (guest1: 3000, u2: 2000) should be ahead of u1: 1000
	if sortedAfterClear[len(sortedAfterClear)-1] != "u1" {
		t.Fatalf("expected lowest IHR u1 to be last among equal non-helpers, got %v", sortedAfterClear)
	}
}

func TestBoostOrderNameButtonsNoESCOptions(t *testing.T) {
	contract := &Contract{
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1", Nick: "UserOne"},
			"u2": {UserID: "u2", Nick: "UserTwo"},
		},
	}

	for _, mode := range []int{0, 1, 2, 3} {
		session := &boostOrderSession{
			uuidStr:       "test-uuid",
			selectionMode: mode,
		}
		components := boostOrderNameButtons(contract, session, []string{"u1", "u2"})
		for _, comp := range components {
			if row, ok := comp.(dc.ActionRow); ok {
				for _, item := range row.Components {
					if btn, isBtn := item.(dc.Button); isBtn {
						if strings.Contains(btn.Label, "ESC") || strings.Contains(strings.ToLower(btn.CustomID), "esc") {
							t.Fatalf("mode %d should not have ESC button, found label=%q customID=%q", mode, btn.Label, btn.CustomID)
						}
					}
				}
			}
		}
	}
}

func TestReorderBoosters_IHR_HelperSortsAfterMains(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderIHR,
		Order:      []string{"h1", "m1", "h2", "m2"},
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", Nick: "Main1", IHRRate: 10000.0, IsAlt: false},
			"m2": {UserID: "m2", Nick: "Main2", IHRRate: 50000.0, IsAlt: false},
			"h1": {UserID: "h1", Nick: "Helper1", IHRRate: 100000.0, IsAlt: true}, // Highest IHR, but helper
			"h2": {UserID: "h2", Nick: "Helper2", IHRRate: 20000.0, IsAlt: true},
		},
	}

	reorderBoosters(contract)

	// Mains sort first by IHR: m2 (50k) > m1 (10k)
	// Helpers sort after mains by IHR: h1 (100k) > h2 (20k)
	expected := []string{"m2", "m1", "h1", "h2"}
	if !slices.Equal(contract.Order, expected) {
		t.Fatalf("reorderBoosters(ContractOrderIHR) = %v, want %v", contract.Order, expected)
	}
}

func TestReorderBoosters_FuzzyIHR_HelperSortsAfterMains(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderIHRFuzzy,
		Order:      []string{"h1", "m1", "h2", "m2"},
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", Nick: "Main1", IHRRate: 10000.0, IsAlt: false},
			"m2": {UserID: "m2", Nick: "Main2", IHRRate: 50000.0, IsAlt: false},
			"h1": {UserID: "h1", Nick: "Helper1", IHRRate: 100000.0, IsAlt: true}, // Highest IHR, but helper
			"h2": {UserID: "h2", Nick: "Helper2", IHRRate: 20000.0, IsAlt: true},
		},
	}

	reorderBoosters(contract)

	// In 6% fuzzy offset:
	// m2 (50k +- 3k) is always > m1 (10k +- 600)
	// h1 (100k +- 6k) is always > h2 (20k +- 1.2k)
	// Helpers must sort after Mains despite h1 having higher IHR than m1 and m2
	expected := []string{"m2", "m1", "h1", "h2"}
	if !slices.Equal(contract.Order, expected) {
		t.Fatalf("reorderBoosters(ContractOrderIHRFuzzy) = %v, want %v", contract.Order, expected)
	}
}

func TestReorderBoosters_TE_HelperSortsAfterMains(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderTE,
		Order:      []string{"h1", "m1", "h2", "m2"},
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", TECount: 10, IsAlt: false},
			"m2": {UserID: "m2", TECount: 50, IsAlt: false},
			"h1": {UserID: "h1", TECount: 100, IsAlt: true},
			"h2": {UserID: "h2", TECount: 20, IsAlt: true},
		},
	}

	reorderBoosters(contract)

	expected := []string{"m2", "m1", "h1", "h2"}
	if !slices.Equal(contract.Order, expected) {
		t.Fatalf("reorderBoosters(ContractOrderTE) = %v, want %v", contract.Order, expected)
	}
}

func TestReorderBoosters_TEFuzzy_HelperSortsAfterMains(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderTEFuzzy,
		Order:      []string{"h1", "m1", "h2", "m2"},
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", TECount: 10, IsAlt: false},
			"m2": {UserID: "m2", TECount: 150, IsAlt: false},
			"h1": {UserID: "h1", TECount: 500, IsAlt: true},
			"h2": {UserID: "h2", TECount: 30, IsAlt: true},
		},
	}

	reorderBoosters(contract)

	expected := []string{"m2", "m1", "h1", "h2"}
	if !slices.Equal(contract.Order, expected) {
		t.Fatalf("reorderBoosters(ContractOrderTEFuzzy) = %v, want %v", contract.Order, expected)
	}
}

func TestReorderBoosters_ELR_HelperSortsAfterMains(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderELR,
		Order:      []string{"h1", "m1", "m2"},
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", ArtifactSet: ArtifactSet{LayRate: 10.0}, IsAlt: false},
			"m2": {UserID: "m2", ArtifactSet: ArtifactSet{LayRate: 20.0}, IsAlt: false},
			"h1": {UserID: "h1", ArtifactSet: ArtifactSet{LayRate: 50.0}, IsAlt: true},
		},
	}

	reorderBoosters(contract)

	expected := []string{"m2", "m1", "h1"}
	if !slices.Equal(contract.Order, expected) {
		t.Fatalf("reorderBoosters(ContractOrderELR) = %v, want %v", contract.Order, expected)
	}
}

func TestReorderBoosters_TokenAsk_HelperSortsAfterMains(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderTokenAsk,
		Order:      []string{"h1", "m1", "m2"},
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", TokensWanted: 8, IsAlt: false},
			"m2": {UserID: "m2", TokensWanted: 4, IsAlt: false},
			"h1": {UserID: "h1", TokensWanted: 2, IsAlt: true},
		},
	}

	reorderBoosters(contract)

	// Lowest tokens wanted among mains first, helper last despite wanting 2 tokens
	expected := []string{"m2", "m1", "h1"}
	if !slices.Equal(contract.Order, expected) {
		t.Fatalf("reorderBoosters(ContractOrderTokenAsk) = %v, want %v", contract.Order, expected)
	}
}

func TestReorderBoosters_SignupAndReverse_Helpers(t *testing.T) {
	// Signup order
	contractSignup := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderSignup,
		Order:      []string{"m1", "h1", "m2", "h2"},
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", IsAlt: false},
			"m2": {UserID: "m2", IsAlt: false},
			"h1": {UserID: "h1", IsAlt: true},
			"h2": {UserID: "h2", IsAlt: true},
		},
	}
	reorderBoosters(contractSignup)
	expectedSignup := []string{"m1", "m2", "h1", "h2"}
	if !slices.Equal(contractSignup.Order, expectedSignup) {
		t.Fatalf("reorderBoosters(Signup) = %v, want %v", contractSignup.Order, expectedSignup)
	}

	// Reverse order
	contractReverse := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderReverse,
		Order:      []string{"m1", "h1", "m2", "h2"},
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", IsAlt: false},
			"m2": {UserID: "m2", IsAlt: false},
			"h1": {UserID: "h1", IsAlt: true},
			"h2": {UserID: "h2", IsAlt: true},
		},
	}
	reorderBoosters(contractReverse)
	expectedReverse := []string{"m2", "m1", "h2", "h1"}
	if !slices.Equal(contractReverse.Order, expectedReverse) {
		t.Fatalf("reorderBoosters(Reverse) = %v, want %v", contractReverse.Order, expectedReverse)
	}
}

func TestReorderBoosters_LinkedAltIsNotHelper(t *testing.T) {
	// A contract with a coordinator and an alt added as progenitor in 2nd place.
	// When another user joins, the linked alt must NOT be treated as a helper
	// and must retain its 2nd position in ContractOrderSignup.
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderSignup,
		Order:      []string{"user-main", "alt-progenitor", "user-joiner"},
		Boosters: map[string]*Booster{
			"user-main": {
				UserID: "user-main",
				Alts:   []string{"alt-progenitor"},
			},
			"alt-progenitor": {
				UserID:        "alt-progenitor",
				AltController: "user-main",
				IsAlt:         false,
				IsHelper:      false,
			},
			"user-joiner": {
				UserID: "user-joiner",
			},
		},
	}
	reorderBoosters(contract)
	expected := []string{"user-main", "alt-progenitor", "user-joiner"}
	if !slices.Equal(contract.Order, expected) {
		t.Fatalf("reorderBoosters(Signup with linked alt) = %v, want %v", contract.Order, expected)
	}
}

func TestBoostOrderSortRemaining_HelperSortsAfterMains(t *testing.T) {
	contract := &Contract{
		Boosters: map[string]*Booster{
			"m1": {UserID: "m1", IHRRate: 1000.0, TECount: 10, ArtifactSet: ArtifactSet{LayRate: 10.0}, IsAlt: false},
			"m2": {UserID: "m2", IHRRate: 5000.0, TECount: 50, ArtifactSet: ArtifactSet{LayRate: 50.0}, IsAlt: false},
			"h1": {UserID: "h1", IHRRate: 9000.0, TECount: 90, ArtifactSet: ArtifactSet{LayRate: 90.0}, IsAlt: true},
			"h2": {UserID: "h2", IHRRate: 2000.0, TECount: 20, ArtifactSet: ArtifactSet{LayRate: 20.0}, IsAlt: true},
		},
	}

	unselected := []string{"h1", "m1", "h2", "m2"}

	sortedIHR := boostOrderSortRemaining(contract, unselected, "ihr")
	expected := []string{"m2", "m1", "h1", "h2"}
	if !slices.Equal(sortedIHR, expected) {
		t.Errorf("boostOrderSortRemaining(ihr) = %v, want %v", sortedIHR, expected)
	}

	sortedFuzzyIHR := boostOrderSortRemaining(contract, unselected, "fuzzyihr")
	if !slices.Equal(sortedFuzzyIHR, expected) {
		t.Errorf("boostOrderSortRemaining(fuzzyihr) = %v, want %v", sortedFuzzyIHR, expected)
	}

	sortedTE := boostOrderSortRemaining(contract, unselected, "te")
	if !slices.Equal(sortedTE, expected) {
		t.Errorf("boostOrderSortRemaining(te) = %v, want %v", sortedTE, expected)
	}

	sortedELR := boostOrderSortRemaining(contract, unselected, "elr")
	if !slices.Equal(sortedELR, expected) {
		t.Errorf("boostOrderSortRemaining(elr) = %v, want %v", sortedELR, expected)
	}
}

func TestReorderBoosters_FuzzyIHR_SetAndClearHelper(t *testing.T) {
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderIHR, // Deterministic for exact testing
		Order:      []string{"u1", "u2", "u3"},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1", Nick: "Player1", IHRRate: 1000.0, IsAlt: false},
			"u2": {UserID: "u2", Nick: "Player2", IHRRate: 2000.0, IsAlt: false},
			"u3": {UserID: "u3", Nick: "Player3", IHRRate: 3000.0, IsAlt: false},
		},
	}

	// 1. Initial sort without helpers: 3000 > 2000 > 1000 -> [u3, u2, u1]
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u3", "u2", "u1"}) {
		t.Fatalf("expected [u3, u2, u1], got %v", contract.Order)
	}

	// 2. Mark u3 and u2 as helpers. Now u1 is the only main.
	// u1 should sort first despite having the lowest IHR (1000).
	// Helpers u3 and u2 sort after u1, with u3 (3000) > u2 (2000).
	contract.Boosters["u3"].IsAlt = true
	contract.Boosters["u2"].IsAlt = true
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u1", "u3", "u2"}) {
		t.Fatalf("expected [u1, u3, u2], got %v", contract.Order)
	}

	// 3. Clear helper status for all.
	contract.Boosters["u3"].IsAlt = false
	contract.Boosters["u2"].IsAlt = false
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u3", "u2", "u1"}) {
		t.Fatalf("expected [u3, u2, u1] after clearing helpers, got %v", contract.Order)
	}
}

func TestReorderBoosters_SignupOrderPreservedByTimestamp(t *testing.T) {
	base := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	contract := &Contract{
		State:      ContractStateSignup,
		BoostOrder: ContractOrderSignup,
		Order:      []string{"u1", "u2", "u3", "u4"},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1", Nick: "First", Register: base, IHRRate: 1000},
			"u2": {UserID: "u2", Nick: "Second", Register: base.Add(1 * time.Minute), IHRRate: 4000},
			"u3": {UserID: "u3", Nick: "Third", Register: base.Add(2 * time.Minute), IHRRate: 2000},
			"u4": {UserID: "u4", Nick: "Fourth", Register: base.Add(3 * time.Minute), IHRRate: 3000},
		},
	}

	// 1. Promote u3 to SIAB and demote u1 to Helper -> [u3, u2, u4, u1]
	applyBoosterRole(contract.Boosters["u3"], BoostRoleSIAB, true)
	applyBoosterRole(contract.Boosters["u1"], BoostRoleHelper, true)
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u3", "u2", "u4", "u1"}) {
		t.Fatalf("after role change got %v, want [u3 u2 u4 u1]", contract.Order)
	}

	// 2. Reset u3 and u1 back to Main -> original join order [u1, u2, u3, u4] must be restored
	applyBoosterRole(contract.Boosters["u3"], BoostRoleMain, true)
	applyBoosterRole(contract.Boosters["u1"], BoostRoleMain, true)
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u1", "u2", "u3", "u4"}) {
		t.Fatalf("after clearing roles got %v, want [u1 u2 u3 u4]", contract.Order)
	}

	// 3. Re-sort by IHR ([u2, u4, u3, u1]), then switch back to Signup -> [u1, u2, u3, u4]
	contract.BoostOrder = ContractOrderIHR
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u2", "u4", "u3", "u1"}) {
		t.Fatalf("IHR order got %v, want [u2 u4 u3 u1]", contract.Order)
	}

	contract.BoostOrder = ContractOrderSignup
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u1", "u2", "u3", "u4"}) {
		t.Fatalf("restored Signup order got %v, want [u1 u2 u3 u4]", contract.Order)
	}

	// 4. Reverse order based on join timestamp -> [u4, u3, u2, u1], and re-running Reverse stays [u4, u3, u2, u1]
	contract.BoostOrder = ContractOrderReverse
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u4", "u3", "u2", "u1"}) {
		t.Fatalf("Reverse order got %v, want [u4 u3 u2 u1]", contract.Order)
	}
	reorderBoosters(contract)
	if !slices.Equal(contract.Order, []string{"u4", "u3", "u2", "u1"}) {
		t.Fatalf("repeated Reverse order got %v, want [u4 u3 u2 u1]", contract.Order)
	}

	// 5. Custom order SIGNUP and REVERSE respect Register timestamp even when contract.Order is reversed
	customSignup := sortCustomRemaining(contract, contract.Order, []string{"<ROLE", "SIGNUP"}, false)
	if !slices.Equal(customSignup, []string{"u1", "u2", "u3", "u4"}) {
		t.Fatalf("custom SIGNUP got %v, want [u1 u2 u3 u4]", customSignup)
	}
	customReverse := sortCustomRemaining(contract, contract.Order, []string{"<ROLE", "REVERSE"}, false)
	if !slices.Equal(customReverse, []string{"u4", "u3", "u2", "u1"}) {
		t.Fatalf("custom REVERSE got %v, want [u4 u3 u2 u1]", customReverse)
	}
}
