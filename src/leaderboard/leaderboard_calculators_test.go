package leaderboard

import (
	"strings"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

func TestRunCalculators_EarningsBonusPendingVsPrestiged(t *testing.T) {
	maker := ei.NewBackupMaker("EI1234567890123456", "TestFarmer")
	backup := maker.GetBackup()

	// 1. With pending TE (eggs delivered passed tiers, but EoV earned = 0)
	backup.Virtue = &ei.Backup_Virtue{
		EovEarned:     []uint32{0},
		EggsDelivered: []float64{1e18},
	}

	entries := RunCalculators(
		"user-test-1",
		backup,
		nil,
		[]string{LBEarningsBonus, LBFutureEarningsBonus},
		"2026-10-12",
		0,
	)

	var entryEB, entryFutureEB *LBEntry
	for i := range entries {
		if entries[i].LBType == LBEarningsBonus {
			entryEB = &entries[i]
		}
		if entries[i].LBType == LBFutureEarningsBonus {
			entryFutureEB = &entries[i]
		}
	}

	if entryEB == nil {
		t.Fatalf("expected %s entry to be emitted", LBEarningsBonus)
	}
	if entryFutureEB == nil {
		t.Fatalf("expected %s entry to be emitted", LBFutureEarningsBonus)
	}

	if entryFutureEB.Value <= entryEB.Value {
		t.Errorf("expected Future Earnings Bonus (%f) to be strictly greater than Earnings Bonus (%f) when pending TE > 0",
			entryFutureEB.Value, entryEB.Value)
	}

	// 2. Without pending TE (earned TE matches tiers passed)
	tiers := ei.CountTruthEggTiersPassed(1e18)
	backup.Virtue = &ei.Backup_Virtue{
		EovEarned:     []uint32{tiers},
		EggsDelivered: []float64{1e18},
	}

	entriesNoPending := RunCalculators(
		"user-test-1",
		backup,
		nil,
		[]string{LBEarningsBonus, LBFutureEarningsBonus},
		"2026-10-12",
		0,
	)

	var entryEB2, entryFutureEB2 *LBEntry
	for i := range entriesNoPending {
		if entriesNoPending[i].LBType == LBEarningsBonus {
			entryEB2 = &entriesNoPending[i]
		}
		if entriesNoPending[i].LBType == LBFutureEarningsBonus {
			entryFutureEB2 = &entriesNoPending[i]
		}
	}

	if entryEB2 == nil || entryFutureEB2 == nil {
		t.Fatalf("expected both entries to be emitted when no pending TE")
	}

	if entryEB2.Value != entryFutureEB2.Value {
		t.Errorf("expected Earnings Bonus (%f) to equal Future Earnings Bonus (%f) when pending TE == 0",
			entryEB2.Value, entryFutureEB2.Value)
	}
}

func TestEarningsBonusRegistryDefinitions(t *testing.T) {
	defEB, okEB := LBDefByKey(LBEarningsBonus)
	if !okEB {
		t.Fatalf("expected definition for %s", LBEarningsBonus)
	}
	if defEB.DisplayName != "Earnings Bonus" {
		t.Errorf("expected %s display name to be 'Earnings Bonus', got %q", LBEarningsBonus, defEB.DisplayName)
	}
	if !strings.Contains(defEB.Description, "excludes pending TE") {
		t.Errorf("expected %s description to mention excluding pending TE, got %q", LBEarningsBonus, defEB.Description)
	}

	defFutureEB, okFutureEB := LBDefByKey(LBFutureEarningsBonus)
	if !okFutureEB {
		t.Fatalf("expected definition for %s", LBFutureEarningsBonus)
	}
	if defFutureEB.DisplayName != "Future Earnings Bonus" {
		t.Errorf("expected %s display name to be 'Future Earnings Bonus', got %q", LBFutureEarningsBonus, defFutureEB.DisplayName)
	}
	if !strings.Contains(defFutureEB.Description, "includes pending TE") {
		t.Errorf("expected %s description to mention including pending TE, got %q", LBFutureEarningsBonus, defFutureEB.Description)
	}

	// Verify aliases
	if resolveAlias("prestiged_eb") != LBEarningsBonus {
		t.Errorf("expected alias prestiged_eb to resolve to %s, got %s", LBEarningsBonus, resolveAlias("prestiged_eb"))
	}
	if resolveAlias("eb_prestiged") != LBEarningsBonus {
		t.Errorf("expected alias eb_prestiged to resolve to %s, got %s", LBEarningsBonus, resolveAlias("eb_prestiged"))
	}
	if resolveAlias("pending_eb") != LBFutureEarningsBonus {
		t.Errorf("expected alias pending_eb to resolve to %s, got %s", LBFutureEarningsBonus, resolveAlias("pending_eb"))
	}
	if resolveAlias("eb_pending") != LBFutureEarningsBonus {
		t.Errorf("expected alias eb_pending to resolve to %s, got %s", LBFutureEarningsBonus, resolveAlias("eb_pending"))
	}
	if resolveAlias("eb_future") != LBFutureEarningsBonus {
		t.Errorf("expected alias eb_future to resolve to %s, got %s", LBFutureEarningsBonus, resolveAlias("eb_future"))
	}

	// Verify group_core contains both
	groupCoreMembers := ExpandConfigKey("group_core")
	foundEB, foundFutureEB := false, false
	for _, m := range groupCoreMembers {
		if m == LBEarningsBonus {
			foundEB = true
		}
		if m == LBFutureEarningsBonus {
			foundFutureEB = true
		}
	}
	if !foundEB {
		t.Errorf("expected %s in group_core members", LBEarningsBonus)
	}
	if !foundFutureEB {
		t.Errorf("expected %s in group_core members", LBFutureEarningsBonus)
	}
}

func TestRunCalculators_VirtueLeaderboardsRequireAtLeastOneShift(t *testing.T) {
	allVirtueKeys := []string{
		LBVirtueStats,
		LBTETotal,
		LBCTETotal,
		LBVirtueShifts,
		LBTEPerShift,
		LBVirtueEggsSum,
		LBEggsCuriosity,
		LBEggsIntegrity,
		LBEggsHumility,
		LBEggsResilience,
		LBEggsKindness,
	}

	t.Run("zero shifts emits no virtue leaderboard entries", func(t *testing.T) {
		maker := ei.NewBackupMaker("EI1234567890123456", "ZeroShiftFarmer")
		backup := maker.GetBackup()
		shifts := uint32(0)
		tiers := ei.CountTruthEggTiersPassed(1e12)
		backup.Virtue = &ei.Backup_Virtue{
			ShiftCount:    &shifts,
			EovEarned:     []uint32{tiers, 0, 0, 0, 0},
			EggsDelivered: []float64{1e12, 0, 0, 0, 0},
		}

		entries := RunCalculators("test-user-zero-shifts", backup, nil, allVirtueKeys, "2026-11-27", 0)
		if len(entries) != 0 {
			t.Fatalf("expected 0 virtue entries for player with 0 shifts, got %d: %+v", len(entries), entries)
		}
	})

	t.Run("at least one shift emits all virtue leaderboards even with zero TE", func(t *testing.T) {
		maker := ei.NewBackupMaker("EI1234567890123456", "OneShiftFarmer")
		backup := maker.GetBackup()
		shifts := uint32(1)
		backup.Virtue = &ei.Backup_Virtue{
			ShiftCount:    &shifts,
			EovEarned:     []uint32{0, 0, 0, 0, 0},
			EggsDelivered: []float64{1000, 0, 0, 0, 0},
		}

		entries := RunCalculators("test-user-one-shift", backup, nil, allVirtueKeys, "2026-11-27", 0)
		got := make(map[string]LBEntry, len(entries))
		for _, e := range entries {
			got[e.LBType] = e
		}

		for _, key := range allVirtueKeys {
			if _, ok := got[key]; !ok {
				t.Errorf("expected %s to be emitted when shift count >= 1", key)
			}
		}
	})
}

func TestRunCalculators_VirtueStats(t *testing.T) {
	t.Run("on virtue farm includes lay rate in virtue_stats and omits from virtue_eggs_sum", func(t *testing.T) {
		maker := ei.NewBackupMaker("EI1234567890123456", "OnVirtueFarmer")
		backup := maker.GetBackup()
		// NewBackupMaker initializes home farm to Egg_CURIOSITY; populate habs and vehicles.
		backup.Farms[0].Habs = []uint32{18, 18, 18, 18}
		backup.Farms[0].HabPopulation = []uint64{1000000, 1000000, 1000000, 1000000}
		backup.Farms[0].Vehicles = []uint32{11, 11, 11, 11}
		backup.Farms[0].TrainLength = []uint32{5, 5, 5, 5}
		shifts := uint32(5)
		backup.Virtue = &ei.Backup_Virtue{
			ShiftCount:    &shifts,
			EovEarned:     []uint32{1, 0, 0, 0, 0},
			EggsDelivered: []float64{1e12, 0, 0, 0, 0},
		}

		entries := RunCalculators("test-user-on-virtue", backup, nil, []string{LBVirtueStats, LBVirtueEggsSum}, "2026-11-28", 0)
		byType := make(map[string]LBEntry, len(entries))
		for _, e := range entries {
			byType[e.LBType] = e
		}

		vs, ok := byType[LBVirtueStats]
		if !ok {
			t.Fatalf("expected %s entry to be emitted", LBVirtueStats)
		}
		lr, hasLR := parseLayRateFromDetails(vs.Details)
		if !hasLR || lr <= 0 {
			t.Fatalf("expected positive lay rate in %s details, got %q", LBVirtueStats, vs.Details)
		}
		if !strings.Contains(vs.Details, "cte:") || !strings.Contains(vs.Details, "pending:") || !strings.Contains(vs.Details, "eggs:") {
			t.Errorf("expected cte/pending/eggs fields in %s details, got %q", LBVirtueStats, vs.Details)
		}

		sumEntry, ok := byType[LBVirtueEggsSum]
		if !ok {
			t.Fatalf("expected %s entry to be emitted", LBVirtueEggsSum)
		}
		if _, hasSumLR := parseLayRateFromDetails(sumEntry.Details); hasSumLR {
			t.Errorf("did not expect lay rate in %s details, got %q", LBVirtueEggsSum, sumEntry.Details)
		}
	})

	t.Run("off virtue farm omits lay rate from virtue_stats", func(t *testing.T) {
		maker := ei.NewBackupMaker("EI1234567890123456", "OffVirtueFarmer")
		backup := maker.GetBackup()
		backup.Farms[0].EggType = ei.Egg_UNIVERSE.Enum()
		shifts := uint32(5)
		backup.Virtue = &ei.Backup_Virtue{
			ShiftCount:    &shifts,
			EovEarned:     []uint32{1, 0, 0, 0, 0},
			EggsDelivered: []float64{1e12, 0, 0, 0, 0},
		}

		entries := RunCalculators("test-user-off-virtue", backup, nil, []string{LBVirtueStats}, "2026-11-28", 0)
		if len(entries) != 1 {
			t.Fatalf("expected 1 entry, got %d", len(entries))
		}
		if _, ok := parseLayRateFromDetails(entries[0].Details); ok {
			t.Fatalf("did not expect lay rate in details when off virtue farm, got %q", entries[0].Details)
		}
	})

	t.Run("on virtue farm ignores fuel tank filling when calculating lay rate", func(t *testing.T) {
		maker := ei.NewBackupMaker("EI1234567890123456", "FuelingVirtueFarmer")
		backup := maker.GetBackup()
		backup.Farms[0].Habs = []uint32{18, 18, 18, 18}
		backup.Farms[0].HabPopulation = []uint64{1000000, 1000000, 1000000, 1000000}
		backup.Farms[0].Vehicles = []uint32{11, 11, 11, 11}
		backup.Farms[0].TrainLength = []uint32{5, 5, 5, 5}
		shifts := uint32(5)
		tankFilling := true
		flowPct := 1.0
		backup.Virtue = &ei.Backup_Virtue{
			ShiftCount:    &shifts,
			EovEarned:     []uint32{1, 0, 0, 0, 0},
			EggsDelivered: []float64{1e12, 0, 0, 0, 0},
			Afx: &ei.Backup_Artifacts{
				TankFillingEnabled:      &tankFilling,
				FlowPercentageArtifacts: &flowPct,
			},
		}

		lrWithFueling, onVirtue := calculateVirtueLayRate(backup)
		if !onVirtue || lrWithFueling <= 0 {
			t.Fatalf("expected positive lay rate while fueling at 100%%, got lr=%g onVirtue=%v", lrWithFueling, onVirtue)
		}

		backup.Virtue.Afx.TankFillingEnabled = nil
		lrWithoutFueling, _ := calculateVirtueLayRate(backup)
		if lrWithFueling != lrWithoutFueling {
			t.Errorf("expected lay rate to ignore fueling: withFueling=%g, withoutFueling=%g", lrWithFueling, lrWithoutFueling)
		}
	})

	t.Run("virtue_stats is a member of group_virtue_eggs", func(t *testing.T) {
		members := ExpandConfigKey("group_virtue_eggs")
		found := false
		for _, m := range members {
			if m == LBVirtueStats {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected %s in group_virtue_eggs members, got %v", LBVirtueStats, members)
		}
	})
}
