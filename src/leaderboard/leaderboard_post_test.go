package leaderboard

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
)

func TestRenderTable_AllLeaderboards(t *testing.T) {
	prevMap := map[string]float64{
		"p1": 100,
	}

	virtueEggKeys := map[string]bool{
		LBEggsCuriosity:  true,
		LBEggsIntegrity:  true,
		LBEggsHumility:   true,
		LBEggsResilience: true,
		LBEggsKindness:   true,
	}

	withTEColumn := map[string]bool{
		LBEggsCuriosity:  true,
		LBEggsIntegrity:  true,
		LBEggsHumility:   true,
		LBEggsResilience: true,
		LBEggsKindness:   true,
		LBVirtueEggsSum:  true,
	}

	withCTEComparisonColumns := map[string]bool{
		LBCTETotal: true,
	}

	shortVirtueHeaders := map[string]string{
		LBEggsCuriosity:  "Curiosity",
		LBEggsIntegrity:  "Integrity",
		LBEggsHumility:   "Humility",
		LBEggsResilience: "Resilience",
		LBEggsKindness:   "Kindness",
	}

	for _, def := range AllLeaderboards {
		def := def
		t.Run(def.Key, func(t *testing.T) {
			row := LBEntry{
				LBType:   def.Key,
				Player:   "p1",
				GameName: "FarmerNameThatIsWayOverFifteenChars",
				Value:    12345,
			}

			switch {
			case def.Key == LBEarningsBonus || def.Key == LBFutureEarningsBonus:
				row.Details = "dressed:23456"
			case def.Key == LBCXPWeeklyDelta:
				row.Details = "na"
			case def.Key == LBEggsCuriosity:
				row.Details = "te:77"
			case def.Key == LBVirtueStats:
				row.Details = "cte:150 pending:3 eggs:1.5e+18 lr:1.25e+15"
			case def.Key == LBVirtueEggsSum:
				row.Details = "te:321"
			case def.Key == LBCTETotal:
				row.Details = "actual:12000"
			case virtueEggKeys[def.Key]:
				row.Details = "77 TE"
			default:
				row.Details = "sample detail"
			}

			colHeader, rowLines, footer := renderTable(def, []LBEntry{row}, prevMap, 0)

			if !strings.HasPrefix(colHeader, "```\n") {
				t.Fatalf("expected column header to start code block, got %q", colHeader)
			}
			if !strings.Contains(colHeader, "Rank") || !strings.Contains(colHeader, "Name") {
				t.Fatalf("expected rank/name columns in header for %s, got %q", def.Key, colHeader)
			}
			if len(rowLines) != 1 {
				t.Fatalf("expected 1 row line for %s, got %d", def.Key, len(rowLines))
			}

			line := rowLines[0]
			if !strings.Contains(line, "#1") {
				t.Fatalf("expected rank prefix in row line for %s, got %q", def.Key, line)
			}

			expectedDelta := FormatLBDelta(def.ValueFmt, row.Value-prevMap[row.Player])
			if def.Key == LBCXPWeeklyDelta {
				if !strings.Contains(line, "-") {
					t.Fatalf("expected fallback '-' display for %s when lookback is unavailable, got %q", def.Key, line)
				}
			} else if expectedDelta != "" && strings.Contains(line, expectedDelta) {
				t.Fatalf("did not expect delta %q in row line for %s, got %q", expectedDelta, def.Key, line)
			}

			if !strings.HasPrefix(footer, "-# Updated:") {
				t.Fatalf("expected footer timestamp prefix for %s, got %q", def.Key, footer)
			}

			if def.HeaderName != "" && def.Key != LBSoulMirrors && !strings.Contains(colHeader, def.HeaderName) {
				t.Fatalf("expected header override %q for %s, got %q", def.HeaderName, def.Key, colHeader)
			}

			if withTEColumn[def.Key] {
				if !strings.Contains(colHeader, "TE") {
					t.Fatalf("expected TE column in header for %s, got %q", def.Key, colHeader)
				}
				if def.Key == LBEggsCuriosity && !strings.Contains(line, "| 77 ") {
					t.Fatalf("expected Curiosity TE column value for %s, got %q", def.Key, line)
				}
				if (def.Key == LBEggsIntegrity || def.Key == LBEggsHumility || def.Key == LBEggsResilience || def.Key == LBEggsKindness) && !strings.Contains(line, "| 77 ") {
					t.Fatalf("expected virtue TE column value for %s, got %q", def.Key, line)
				}
				if def.Key == LBVirtueEggsSum && !strings.Contains(line, "| 321 ") {
					t.Fatalf("expected Virtue Sum TE column value for %s, got %q", def.Key, line)
				}
				if strings.Contains(line, "(77 TE)") || strings.Contains(line, "(321 TE)") {
					t.Fatalf("did not expect TE details in parentheses when TE column is present for %s, got %q", def.Key, line)
				}
			}

			if withCTEComparisonColumns[def.Key] {
				if !strings.Contains(colHeader, "Pending") || !strings.Contains(colHeader, "CTE") {
					t.Fatalf("expected CTE comparison columns for %s, got %q", def.Key, colHeader)
				}
				if !strings.Contains(line, "12,345") || !strings.Contains(line, "12,000") {
					t.Fatalf("expected pending and actual CTE values in row for %s, got %q", def.Key, line)
				}
			}

			if def.Key == LBEarningsBonus || def.Key == LBFutureEarningsBonus {
				if !strings.Contains(colHeader, "Nekkid") || !strings.Contains(colHeader, "Dressed") {
					t.Fatalf("expected EB columns for %s, got %q", def.Key, colHeader)
				}
				if strings.Contains(line, "(dressed:") {
					t.Fatalf("expected dressed details not rendered as parentheses for %s, got %q", def.Key, line)
				}
			} else {
				if strings.Contains(colHeader, "Dressed") {
					t.Fatalf("did not expect dressed column for %s, got %q", def.Key, colHeader)
				}
			}

			if virtueEggKeys[def.Key] {
				expectedHeader := shortVirtueHeaders[def.Key]
				if !strings.Contains(colHeader, expectedHeader) {
					t.Fatalf("expected shortened virtue header %q for %s, got %q", expectedHeader, def.Key, colHeader)
				}
				if strings.Contains(colHeader, "Eggs Delivered") {
					t.Fatalf("did not expect long virtue header text for %s, got %q", def.Key, colHeader)
				}
				if !withTEColumn[def.Key] && !strings.Contains(line, "(77 TE)") {
					t.Fatalf("expected TE detail in row for %s, got %q", def.Key, line)
				}
			}

			//t.Logf("rendered table for %s:\n%s%s%s", def.Key, colHeader, line, footer)
		})
	}
}

func TestRenderTable_CompetitionRankingOnTies(t *testing.T) {
	def := LBDef{Key: LBDrones, DisplayName: "Drones", ValueFmt: "int", HigherIsBetter: true}

	rows := []LBEntry{
		{LBType: LBDrones, Player: "p1", GameName: "Alpha", Value: 101},
		{LBType: LBDrones, Player: "p2", GameName: "Bravo", Value: 101},
		{LBType: LBDrones, Player: "p3", GameName: "Charlie", Value: 90},
	}

	_, rowLines, _ := renderTable(def, rows, map[string]float64{}, 0)
	if len(rowLines) != 3 {
		t.Fatalf("expected 3 row lines, got %d", len(rowLines))
	}

	if !strings.Contains(rowLines[0], "#1") {
		t.Fatalf("expected first row rank #1, got %q", rowLines[0])
	}
	if strings.Contains(rowLines[1], "#") {
		t.Fatalf("expected second row rank to be blank due to tie, got %q", rowLines[1])
	}
	if !strings.Contains(rowLines[2], "#3") {
		t.Fatalf("expected third row rank #3 after tie, got %q", rowLines[2])
	}
}

func TestRenderTable_SoulMirrorsDynamicSpacing(t *testing.T) {
	def, ok := LBDefByKey(LBSoulMirrors)
	if !ok {
		t.Fatalf("expected leaderboard definition for %s", LBSoulMirrors)
	}

	rows := []LBEntry{
		{LBType: LBSoulMirrors, Player: "p1", GameName: "Alpha", Value: 123, Details: "(1, 22, 333)"},
		{LBType: LBSoulMirrors, Player: "p2", GameName: "Bravo", Value: 456, Details: "(4444, 5, 66)"},
	}

	colHeader, rowLines, _ := renderTable(def, rows, map[string]float64{}, 0)

	if len(rowLines) != 2 {
		t.Fatalf("expected 2 row lines, got %d", len(rowLines))
	}

	// Dynamic widths should be driven by max observed digits per tier: C=4, E=2, L=3.
	if !strings.Contains(colHeader, "|    C |  E |   L ") {
		t.Fatalf("expected dynamic Soul Mirrors header spacing, got %q", colHeader)
	}
	if strings.Contains(colHeader, "|     C |") || strings.Contains(colHeader, "|     E |") || strings.Contains(colHeader, "|     L |") {
		t.Fatalf("did not expect fixed 5-character Soul Mirrors header spacing, got %q", colHeader)
	}

	if !strings.Contains(rowLines[0], "|    1 | 22 | 333 ") {
		t.Fatalf("expected dynamic C/E/L spacing for first Soul Mirrors row, got %q", rowLines[0])
	}
	if !strings.Contains(rowLines[1], "| 4444 |  5 |  66 ") {
		t.Fatalf("expected dynamic C/E/L spacing for second Soul Mirrors row, got %q", rowLines[1])
	}
	if strings.Contains(rowLines[0], "|     1 |") || strings.Contains(rowLines[1], "|    66 |") {
		t.Fatalf("did not expect fixed 5-character Soul Mirrors row spacing, got %q / %q", rowLines[0], rowLines[1])
	}
}

func TestTruncateString_EmojisAndWidth(t *testing.T) {
	tests := []struct {
		input    string
		max      int
		expected string
	}{
		{"ShortName", 15, "ShortName"},
		{"Exactly14Chars", 15, "Exactly14Chars"},
		{"WayTooLongNameHere", 15, "WayTooLongName…"},
		{"Emoji🚀Name", 15, "Emoji🚀Name"},
		{"🚀🚀🚀🚀🚀🚀🚀", 15, "🚀🚀🚀🚀🚀🚀🚀"},        // 7 * 2 = 14 width
		{"🚀🚀🚀🚀🚀🚀🚀🚀", 15, "🚀🚀🚀🚀🚀🚀🚀…"},      // 8 * 2 = 16 width, so truncate. "…" is width 1, 7 * 2 = 14, total 15 width <= 15.
		{"🚀🚀🚀🚀🚀🚀🚀A", 15, "🚀🚀🚀🚀🚀🚀🚀A"},      // 7*2 + 1 = 15 width.
		{"Emoji🚀🚀🚀🚀🚀🚀", 15, "Emoji🚀🚀🚀🚀…"}, // 5 + 6*2 = 17 width. "Emoji" (5) + 4*2 (8) + "…" (1) = 14 <= 15.
	}

	for _, tt := range tests {
		result := truncateString(tt.input, tt.max)
		if result != tt.expected {
			t.Errorf("truncateString(%q, %d) = %q; want %q", tt.input, tt.max, result, tt.expected)
		}
	}
}

func TestGetGuildRows_VirtueLeaderboardsFilterZeroShifts(t *testing.T) {
	guildID := "test_guild_virtue_shift_filter"
	snapDate := "2026-11-27"
	zeroShiftUser := "test_user_virtue_zero_shift"
	shiftedUser := "test_user_virtue_shifted"

	virtueTypes := []string{
		LBVirtueStats,
		LBTETotal,
		LBCTETotal,
		LBVirtueShifts,
		LBTEPerShift,
		LBVirtueEggsSum,
		LBEggsCuriosity,
		LBEggsIntegrity,
	}

	t.Cleanup(func() {
		for _, lbType := range virtueTypes {
			_ = farmerstate.DeleteLeaderboardStatsForPlayer(zeroShiftUser, lbType)
			_ = farmerstate.DeleteLeaderboardStatsForPlayer(shiftedUser, lbType)
		}
		_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, zeroShiftUser)
		_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, shiftedUser)
	})

	AddPlayerOptInTypes(guildID, zeroShiftUser, virtueTypes)
	AddPlayerOptInTypes(guildID, shiftedUser, virtueTypes)

	// Zero-shift player has legacy/stale rows across virtue leaderboards.
	SaveLBEntry(LBEntry{LBType: LBVirtueStats, Player: zeroShiftUser, GameName: "ZeroShift", SnapDate: snapDate, Value: 5, Details: "cte:25 pending:0 eggs:1e+12"})
	SaveLBEntry(LBEntry{LBType: LBVirtueShifts, Player: zeroShiftUser, GameName: "ZeroShift", SnapDate: snapDate, Value: 0})
	SaveLBEntry(LBEntry{LBType: LBTETotal, Player: zeroShiftUser, GameName: "ZeroShift", SnapDate: snapDate, Value: 5})
	SaveLBEntry(LBEntry{LBType: LBCTETotal, Player: zeroShiftUser, GameName: "ZeroShift", SnapDate: snapDate, Value: 25, Details: "actual:25"})
	SaveLBEntry(LBEntry{LBType: LBTEPerShift, Player: zeroShiftUser, GameName: "ZeroShift", SnapDate: snapDate, Value: 0, Details: "te:5 shifts:0"})
	SaveLBEntry(LBEntry{LBType: LBVirtueEggsSum, Player: zeroShiftUser, GameName: "ZeroShift", SnapDate: snapDate, Value: 1e12, Details: "te:5"})
	SaveLBEntry(LBEntry{LBType: LBEggsCuriosity, Player: zeroShiftUser, GameName: "ZeroShift", SnapDate: snapDate, Value: 1e12, Details: "5 TE"})
	SaveLBEntry(LBEntry{LBType: LBEggsIntegrity, Player: zeroShiftUser, GameName: "ZeroShift", SnapDate: snapDate, Value: 0, Details: "0 TE"})

	// Shifted player has 1 shift (even with 0 TE).
	SaveLBEntry(LBEntry{LBType: LBVirtueStats, Player: shiftedUser, GameName: "Shifted", SnapDate: snapDate, Value: 0, Details: "cte:12 pending:0 eggs:1000"})
	SaveLBEntry(LBEntry{LBType: LBVirtueShifts, Player: shiftedUser, GameName: "Shifted", SnapDate: snapDate, Value: 1})
	SaveLBEntry(LBEntry{LBType: LBTETotal, Player: shiftedUser, GameName: "Shifted", SnapDate: snapDate, Value: 0})
	SaveLBEntry(LBEntry{LBType: LBCTETotal, Player: shiftedUser, GameName: "Shifted", SnapDate: snapDate, Value: 12, Details: "actual:12"})
	SaveLBEntry(LBEntry{LBType: LBTEPerShift, Player: shiftedUser, GameName: "Shifted", SnapDate: snapDate, Value: 0, Details: "te:0 shifts:1"})
	SaveLBEntry(LBEntry{LBType: LBVirtueEggsSum, Player: shiftedUser, GameName: "Shifted", SnapDate: snapDate, Value: 1000, Details: "te:0"})
	SaveLBEntry(LBEntry{LBType: LBEggsCuriosity, Player: shiftedUser, GameName: "Shifted", SnapDate: snapDate, Value: 1000, Details: "0 TE"})
	SaveLBEntry(LBEntry{LBType: LBEggsIntegrity, Player: shiftedUser, GameName: "Shifted", SnapDate: snapDate, Value: 0, Details: "0 TE"})

	for _, lbType := range virtueTypes {
		rows, _ := getGuildRows(lbType, snapDate, guildID)
		if len(rows) != 1 || rows[0].Player != shiftedUser {
			t.Errorf("%s: expected only [%s], got %+v", lbType, shiftedUser, rows)
		}
	}
}

func TestRenderTable_VirtueStatsColumns(t *testing.T) {
	def, ok := LBDefByKey(LBVirtueStats)
	if !ok {
		t.Fatalf("expected leaderboard definition for %s", LBVirtueStats)
	}

	rows := []LBEntry{
		{LBType: LBVirtueStats, Player: "p1", GameName: "OnVirtue", Value: 120, Details: "cte:145 pending:5 eggs:2e+18 lr:1.25e+15"},
		{LBType: LBVirtueStats, Player: "p2", GameName: "OffVirtue", Value: 100, Details: "cte:110 pending:0 eggs:1e+18"},
	}

	colHeader, rowLines, _ := renderTable(def, rows, map[string]float64{}, 0)

	for _, col := range []string{"|  TE |", "| CTE |", "| Pend |", "| Dlvrd |", "|  Layrate "} {
		if !strings.Contains(colHeader, col) {
			t.Fatalf("expected %q column in header, got %q", col, colHeader)
		}
	}
	if len(rowLines) != 2 {
		t.Fatalf("expected 2 row lines, got %d", len(rowLines))
	}
	if !strings.Contains(rowLines[0], "120") || !strings.Contains(rowLines[0], "145") || !strings.Contains(rowLines[0], "|    5 |") || !strings.Contains(rowLines[0], "2Q") || !strings.Contains(rowLines[0], "1.25q/hr") {
		t.Fatalf("unexpected row for player on virtue: %q", rowLines[0])
	}
	if !strings.Contains(rowLines[1], "|     home ") {
		t.Fatalf("expected 'home' for player off virtue, got %q", rowLines[1])
	}

	// Ensure Virtue Eggs Delivered no longer renders a lay rate column.
	sumDef, ok := LBDefByKey(LBVirtueEggsSum)
	if !ok {
		t.Fatalf("expected leaderboard definition for %s", LBVirtueEggsSum)
	}
	sumHeader, _, _ := renderTable(sumDef, []LBEntry{{LBType: LBVirtueEggsSum, Player: "p1", GameName: "OnVirtue", Value: 2e18, Details: "te:321"}}, map[string]float64{}, 0)
	if strings.Contains(sumHeader, "Lay") {
		t.Fatalf("did not expect lay rate column on %s, got %q", LBVirtueEggsSum, sumHeader)
	}
}

func TestHandleLBPageButton_VirtueStatsPaginationUnder25Rows(t *testing.T) {
	guildID := "100000000000000099"
	channelID := "200000000000000099"
	snapDate := "2026-11-28"
	indexMsgID := "300000000000000099"
	guildstate.SetGuildSettingString(guildID, channelIndexSettingKey(channelID), indexMsgID)
	t.Cleanup(func() {
		_ = guildstate.DeleteGuildState(guildID)
	})
	indexURL := channelIndexURL(guildID, channelID, indexMsgID)

	// 23 rows with multi-byte UTF-8 names exceed discordMessageCharLimit even though 23 < 25.
	const numPlayers = 23
	for i := 0; i < numPlayers; i++ {
		uid := fmt.Sprintf("test_virtue_page_user_%02d", i)
		t.Cleanup(func() {
			_ = farmerstate.DeleteLeaderboardStatsForPlayer(uid, LBVirtueStats)
			_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, uid)
		})
		AddPlayerOptInTypes(guildID, uid, []string{LBVirtueStats})
		SaveLBEntry(LBEntry{
			LBType:   LBVirtueStats,
			Player:   uid,
			GameName: fmt.Sprintf("P%02d👽👽👽👽👽👽", i),
			SnapDate: snapDate,
			Value:    float64(200 - i),
			Details:  fmt.Sprintf("cte:%f pending:%d eggs:%g lr:%g", 320.5-float64(i), 10+i, 2.385e19-float64(i)*1e17, 5.765e15-float64(i)*1e14),
		})
	}

	def, ok := LBDefByKey(LBVirtueStats)
	if !ok {
		t.Fatalf("expected leaderboard definition for %s", LBVirtueStats)
	}
	guildRows, prevMap := getGuildRows(LBVirtueStats, snapDate, guildID)
	if len(guildRows) != numPlayers {
		t.Fatalf("expected %d guild rows, got %d", numPlayers, len(guildRows))
	}

	pages := buildPaginatedPages(def, guildRows, snapDate, prevMap, indexURL)
	if len(pages) < 2 {
		t.Fatalf("expected wide 23-row virtue_stats table to span >= 2 pages, got %d", len(pages))
	}
	// Verify every player appears on some page (no rows dropped between page 0 and page 1).
	joined := strings.Join(pages, "\n")
	for i := 0; i < numPlayers; i++ {
		name := fmt.Sprintf("P%02d", i)
		if !strings.Contains(joined, name) {
			t.Errorf("expected %q to appear in paginated pages", name)
		}
	}

	// Clicking Next (page 1) must not panic with slice bounds [25:23] and must show the last player.
	ev := dctest.ComponentButtonEventFull(guildID, channelID, "400000000000000099", "500000000000000099", fmt.Sprintf("lb_p#%s#%s#1", LBVirtueStats, snapDate))
	HandleLBPageButton(ev)
	if ev.LastResponse == nil || len(ev.LastResponse.Components) < 2 {
		t.Fatalf("expected HandleLBPageButton to update message with text and action row, got %+v", ev.LastResponse)
	}
	td, ok := ev.LastResponse.Components[0].(dc.TextDisplay)
	if !ok {
		t.Fatalf("expected first component to be dc.TextDisplay, got %T", ev.LastResponse.Components[0])
	}
	if !strings.Contains(td.Content, "P22") {
		t.Errorf("expected page 1 to include last player P22, got:\n%s", td.Content)
	}

	// Out-of-range page number should clamp safely to the last page without panicking.
	evOOB := dctest.ComponentButtonEventFull(guildID, channelID, "400000000000000099", "500000000000000099", fmt.Sprintf("lb_p#%s#%s#99", LBVirtueStats, snapDate))
	HandleLBPageButton(evOOB)
	if evOOB.LastResponse == nil {
		t.Fatalf("expected HandleLBPageButton with out-of-range page to clamp and update")
	}
}

func TestGetLeaderboardRows_VirtueStatsSortedByDelivered(t *testing.T) {
	guildID := "test_guild_virtue_sort_dlvrd"
	snapDate := "2026-11-28"

	players := []struct {
		id      string
		name    string
		te      float64
		details string
	}{
		{"virtue_sort_u1", "HighTE_LowDlvrd", 197, "cte:325 pending:9 eggs:2.08e+19 lr:1e+15"},
		{"virtue_sort_u2", "MidTE_HighDlvrd", 196, "cte:324 pending:19 eggs:2.38e+19 lr:5e+15"},
		{"virtue_sort_u3", "LowTE_TopDlvrd", 190, "cte:310 pending:25 eggs:2.50e+19 lr:6e+15"},
	}

	for _, p := range players {
		uid := p.id
		t.Cleanup(func() {
			_ = farmerstate.DeleteLeaderboardStatsForPlayer(uid, LBVirtueStats)
			_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, uid)
		})
		AddPlayerOptInTypes(guildID, uid, []string{LBVirtueStats})
		SaveLBEntry(LBEntry{
			LBType:   LBVirtueStats,
			Player:   uid,
			GameName: p.name,
			SnapDate: snapDate,
			Value:    p.te,
			Details:  p.details,
		})
	}

	rows := GetLeaderboardRows(LBVirtueStats, snapDate, guildID)
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	wantOrder := []string{"LowTE_TopDlvrd", "MidTE_HighDlvrd", "HighTE_LowDlvrd"}
	for i, want := range wantOrder {
		if rows[i].GameName != want {
			t.Errorf("row[%d] = %q, want %q (sorted by Dlvrd DESC)", i, rows[i].GameName, want)
		}
	}

	// Verify ties in renderTable are based on Dlvrd, not TE.
	def, _ := LBDefByKey(LBVirtueStats)
	_, rowLines, _ := renderTable(def, []LBEntry{
		{LBType: LBVirtueStats, Player: "a", GameName: "SameTE_MoreDlvrd", Value: 197, Details: "cte:325 pending:19 eggs:2.46e+19 lr:5e+15"},
		{LBType: LBVirtueStats, Player: "b", GameName: "SameTE_LessDlvrd", Value: 197, Details: "cte:325 pending:9 eggs:2.08e+19 lr:1e+15"},
	}, map[string]float64{}, 0)
	if !strings.Contains(rowLines[0], "#1") || !strings.Contains(rowLines[1], "#2") {
		t.Errorf("expected distinct ranks #1 and #2 when TE matches but Dlvrd differs, got:\n%s%s", rowLines[0], rowLines[1])
	}
}
