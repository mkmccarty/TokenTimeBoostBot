package leaderboard

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
)

func TestBuildChannelIndexComponents(t *testing.T) {
	guildID := "test_guild_idx_build"
	chID := "test_chan_idx_1"
	otherChID := "test_chan_idx_2"
	postedAt := time.Unix(1795273413, 0)

	configs := []LBConfig{
		{
			LBType:     "group_cs_stats",
			GuildID:    guildID,
			ChannelID:  chID,
			MessageIDs: []string{"msg_cs_1", ""}, // Second member has no message ID and should be skipped
		},
		{
			LBType:     LBDrones,
			GuildID:    guildID,
			ChannelID:  chID,
			MessageIDs: []string{"msg_drones_1"},
		},
		{
			LBType:     LBPrestiges,
			GuildID:    guildID,
			ChannelID:  otherChID,
			MessageIDs: []string{"msg_other_chan"},
		},
	}

	components := buildChannelIndexComponents(guildID, chID, configs, postedAt)
	if len(components) != 1 {
		t.Fatalf("expected 1 TextDisplay component, got %d", len(components))
	}

	td, ok := components[0].(dc.TextDisplay)
	if !ok {
		t.Fatalf("expected dc.TextDisplay component, got %T", components[0])
	}

	expectedTimestamp := bottools.WrapTimestamp(postedAt.Unix(), bottools.TimestampShortDateTime)
	if !strings.Contains(td.Content, expectedTimestamp) {
		t.Fatalf("expected index title to include timestamp %q, got:\n%s", expectedTimestamp, td.Content)
	}
	if !strings.Contains(td.Content, fmt.Sprintf("[Contract Score](https://discord.com/channels/%s/%s/msg_cs_1)", guildID, chID)) {
		t.Fatalf("expected Contract Score link in index, got:\n%s", td.Content)
	}
	if strings.Contains(td.Content, "Weekly CS") {
		t.Fatalf("did not expect Weekly CS with empty message ID in index, got:\n%s", td.Content)
	}
	if !strings.Contains(td.Content, fmt.Sprintf("[Drones](https://discord.com/channels/%s/%s/msg_drones_1)", guildID, chID)) {
		t.Fatalf("expected Drones link in index, got:\n%s", td.Content)
	}
	if strings.Contains(td.Content, "msg_other_chan") {
		t.Fatalf("did not expect message from another channel in index, got:\n%s", td.Content)
	}

	empty := buildChannelIndexComponents(guildID, "empty_chan", configs, postedAt)
	if empty != nil {
		t.Fatalf("expected nil components for channel with no configs, got %v", empty)
	}
}

func TestBuildChannelIndexComponents_SplitsLongIndex(t *testing.T) {
	guildID := "test_guild_idx_long"
	chID := "test_chan_idx_long"
	postedAt := time.Unix(1795273413, 0)

	var configs []LBConfig
	for i, def := range AllLeaderboards {
		configs = append(configs, LBConfig{
			LBType:     def.Key,
			GuildID:    guildID,
			ChannelID:  chID,
			MessageIDs: []string{fmt.Sprintf("10000000000000000%02d", i)},
		})
	}

	components := buildChannelIndexComponents(guildID, chID, configs, postedAt)
	if len(components) < 2 {
		t.Fatalf("expected long index to split across multiple TextDisplay components, got %d", len(components))
	}
	for i, comp := range components {
		td, ok := comp.(dc.TextDisplay)
		if !ok {
			t.Fatalf("component %d: expected dc.TextDisplay, got %T", i, comp)
		}
		if len(td.Content) > discordMessageCharLimit {
			t.Fatalf("component %d length %d exceeds discordMessageCharLimit %d", i, len(td.Content), discordMessageCharLimit)
		}
	}
}

func TestPostChannelIndex_Actions(t *testing.T) {
	origDelay := rateLimitDelay
	rateLimitDelay = 0
	t.Cleanup(func() { rateLimitDelay = origDelay })

	guildID := "test_guild_idx_actions"
	chID := "test_chan_idx_actions"

	t.Cleanup(func() {
		_ = DeleteGuildLBConfig(guildID, LBDrones)
		_ = guildstate.DeleteGuildState(guildID)
	})
	_ = guildstate.DeleteGuildState(guildID)

	if err := UpsertGuildLBConfig(LBConfig{
		LBType:     LBDrones,
		GuildID:    guildID,
		ChannelID:  chID,
		MessageIDs: []string{"lb_msg_1"},
	}); err != nil {
		t.Fatalf("UpsertGuildLBConfig: %v", err)
	}

	postedAt := time.Unix(1795273413, 0)
	client := dctest.New()
	client.NextMessageID = "idx"

	// 1. Initial update with no prior index message: sends a new index message.
	postChannelIndex(client, guildID, chID, "update", postedAt)
	if len(client.SentMessages) != 1 {
		t.Fatalf("expected 1 sent message on initial update, got %d", len(client.SentMessages))
	}
	storedID := guildstate.GetGuildSettingString(guildID, channelIndexSettingKey(chID))
	if storedID != "idx-1" {
		t.Fatalf("expected stored index ID %q, got %q", "idx-1", storedID)
	}

	// 2. Subsequent update: edits the existing index message in place.
	postChannelIndex(client, guildID, chID, "update", postedAt.Add(time.Minute))
	if len(client.SentMessages) != 1 {
		t.Fatalf("expected no new sent messages on update, got %d", len(client.SentMessages))
	}
	if len(client.EditedMessages) != 1 {
		t.Fatalf("expected 1 edited message on update, got %d", len(client.EditedMessages))
	}
	if got := client.CallsTo("EditMessage")[0].Args[1]; got != "idx-1" {
		t.Fatalf("expected EditMessage on %q, got %v", "idx-1", got)
	}

	// 3. Update when the existing index message was deleted: reposts a new index message.
	client.EditErr = dctest.APIError(404, dc.ErrCodeUnknownMessage, "Unknown Message")
	postChannelIndex(client, guildID, chID, "update", postedAt.Add(2*time.Minute))
	client.EditErr = nil
	if len(client.SentMessages) != 2 {
		t.Fatalf("expected reposted message on Unknown Message edit failure, got %d sent", len(client.SentMessages))
	}
	repostedID := guildstate.GetGuildSettingString(guildID, channelIndexSettingKey(chID))
	if repostedID == "" || repostedID == storedID {
		t.Fatalf("expected new stored index ID after repost, got %q (was %q)", repostedID, storedID)
	}

	// 4. Bump: sends a new index message and deletes the old one.
	postChannelIndex(client, guildID, chID, "bump", postedAt.Add(3*time.Minute))
	if len(client.SentMessages) != 3 {
		t.Fatalf("expected new sent message on bump, got %d sent", len(client.SentMessages))
	}
	bumpedID := guildstate.GetGuildSettingString(guildID, channelIndexSettingKey(chID))
	if bumpedID == "" || bumpedID == repostedID {
		t.Fatalf("expected new stored index ID after bump, got %q (was %q)", bumpedID, repostedID)
	}
	deletes := client.CallsTo("DeleteMessage")
	if len(deletes) != 1 || deletes[0].Args[1] != repostedID {
		t.Fatalf("expected DeleteMessage for old index %q on bump, got %+v", repostedID, deletes)
	}

	// 5. New: sends a new index message and preserves the old one.
	postChannelIndex(client, guildID, chID, "new", postedAt.Add(4*time.Minute))
	if len(client.SentMessages) != 4 {
		t.Fatalf("expected new sent message on new action, got %d sent", len(client.SentMessages))
	}
	newID := guildstate.GetGuildSettingString(guildID, channelIndexSettingKey(chID))
	if newID == "" || newID == bumpedID {
		t.Fatalf("expected new stored index ID after new, got %q (was %q)", newID, bumpedID)
	}
	if len(client.CallsTo("DeleteMessage")) != 1 {
		t.Fatalf("expected no additional DeleteMessage on new action, got %d", len(client.CallsTo("DeleteMessage")))
	}
}

func TestBuildMessageBlocks_IncludesIndexLinkBeforeUpdated(t *testing.T) {
	def, ok := LBDefByKey(LBDrones)
	if !ok {
		t.Fatalf("expected leaderboard definition for %s", LBDrones)
	}
	rows := []LBEntry{
		{LBType: LBDrones, Player: "test_user_1", GameName: "TestFarmer", Value: 42},
	}
	indexURL := "https://discord.com/channels/test_guild/test_chan/test_idx_msg"
	blocks := buildMessageBlocks(def, rows, "2026-11-21", map[string]float64{}, 0, indexURL)
	if len(blocks) != 1 {
		t.Fatalf("expected 1 block, got %d", len(blocks))
	}

	expectedPrefix := fmt.Sprintf("-# [Index](%s) • Updated:", indexURL)
	if !strings.Contains(blocks[0], expectedPrefix) {
		t.Fatalf("expected block to contain %q, got:\n%s", expectedPrefix, blocks[0])
	}
}

func TestUpdatePostedMetricsIndexLink(t *testing.T) {
	origDelay := rateLimitDelay
	rateLimitDelay = 0
	t.Cleanup(func() { rateLimitDelay = origDelay })

	guildID := "test_guild_idx_backfill"
	chID := "test_chan_idx_backfill"
	userID := "test_user_idx_backfill"
	snapDate := "2026-11-21"

	t.Cleanup(func() {
		_ = farmerstate.DeleteLeaderboardStatsForPlayer(userID, LBDrones)
		_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, userID)
	})

	AddPlayerOptInTypes(guildID, userID, []string{LBDrones})
	SaveLBEntry(LBEntry{
		LBType:   LBDrones,
		Player:   userID,
		GameName: "TestFarmer",
		SnapDate: snapDate,
		Value:    100,
	})

	client := dctest.New()
	updatePostedMetricsIndexLink(client, guildID, chID, snapDate, "idx_msg_99", []postedMetricInfo{
		{LBType: LBDrones, MessageID: "lb_msg_1"},
	})

	if len(client.EditedMessages) != 1 {
		t.Fatalf("expected 1 edited message, got %d", len(client.EditedMessages))
	}
	td, ok := client.EditedMessages[0].Components[0].(dc.TextDisplay)
	if !ok {
		t.Fatalf("expected dc.TextDisplay in edited message, got %T", client.EditedMessages[0].Components[0])
	}
	expectedPrefix := fmt.Sprintf("-# [Index](https://discord.com/channels/%s/%s/idx_msg_99) • Updated:", guildID, chID)
	if !strings.Contains(td.Content, expectedPrefix) {
		t.Fatalf("expected edited message to contain %q, got:\n%s", expectedPrefix, td.Content)
	}
}

func TestBuildMetricComponentBlocks_PaginatedPreservesIndexFooter(t *testing.T) {
	def, ok := LBDefByKey(LBPrestiges)
	if !ok {
		t.Fatalf("expected leaderboard definition for %s", LBPrestiges)
	}

	var rows []LBEntry
	for i := 0; i < 30; i++ {
		rows = append(rows, LBEntry{
			LBType:   LBPrestiges,
			Player:   fmt.Sprintf("test_user_%02d", i),
			GameName: fmt.Sprintf("LongPlayerName%02d", i),
			Value:    float64(1000000 - i),
		})
	}

	indexURL := "https://discord.com/channels/100000000000000001/200000000000000002/300000000000000003"
	componentBlocks := buildMetricComponentBlocks(def, LBPrestiges, "2026-11-21", rows, map[string]float64{}, indexURL)
	if len(componentBlocks) != 1 {
		t.Fatalf("expected 1 paginated component block, got %d", len(componentBlocks))
	}

	td, ok := componentBlocks[0][0].(dc.TextDisplay)
	if !ok {
		t.Fatalf("expected dc.TextDisplay, got %T", componentBlocks[0][0])
	}
	if len(td.Content) > discordMessageCharLimit {
		t.Fatalf("expected paginated content <= %d chars, got %d", discordMessageCharLimit, len(td.Content))
	}
	expectedPrefix := fmt.Sprintf("-# [Index](%s) • Updated:", indexURL)
	if !strings.Contains(td.Content, expectedPrefix) {
		t.Fatalf("expected paginated block to preserve footer %q, got:\n%s", expectedPrefix, td.Content)
	}
}

func TestPostLeaderboards_NewActionPostsSeparator(t *testing.T) {
	origDelay := rateLimitDelay
	rateLimitDelay = 0
	t.Cleanup(func() { rateLimitDelay = origDelay })

	guildID := "test_guild_new_sep"
	chID := "test_chan_new_sep"
	userID := "test_user_new_sep"
	snapDate := "2026-11-21"

	t.Cleanup(func() {
		_ = DeleteGuildLBConfig(guildID, LBDrones)
		_ = guildstate.DeleteGuildState(guildID)
		_ = farmerstate.DeleteLeaderboardStatsForPlayer(userID, LBDrones)
		_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, userID)
	})

	_ = guildstate.DeleteGuildState(guildID)
	AddPlayerOptInTypes(guildID, userID, []string{LBDrones})
	SaveLBEntry(LBEntry{
		LBType:   LBDrones,
		Player:   userID,
		GameName: "TestFarmer",
		SnapDate: snapDate,
		Value:    100,
	})
	if err := UpsertGuildLBConfig(LBConfig{
		LBType:    LBDrones,
		GuildID:   guildID,
		ChannelID: chID,
	}); err != nil {
		t.Fatalf("UpsertGuildLBConfig: %v", err)
	}

	client := dctest.New().WithGuild(guildID, "Test Guild")
	PostLeaderboards(client, snapDate, guildID, "", "new", nil)

	if len(client.SentMessages) == 0 {
		t.Fatalf("expected messages to be sent")
	}
	if client.SentMessages[0].Content != "———— LB Update ————" {
		t.Fatalf("expected first sent message to be separator %q, got %q", "———— LB Update ————", client.SentMessages[0].Content)
	}

	// Verify update action does not post the separator.
	updateClient := dctest.New().WithGuild(guildID, "Test Guild")
	PostLeaderboards(updateClient, snapDate, guildID, "", "update", nil)
	for _, msg := range updateClient.SentMessages {
		if msg.Content == "———— LB Update ————" {
			t.Fatalf("did not expect separator message on update action")
		}
	}
}

func TestPostLeaderboards_UpdateUsesMessagePoolAndKeepsIndexLast(t *testing.T) {
	origDelay := rateLimitDelay
	rateLimitDelay = 0
	t.Cleanup(func() { rateLimitDelay = origDelay })

	guildID := "test_guild_pool_update"
	chID := "test_chan_pool_update"
	userID := "test_user_pool_update"
	snapDate := "2026-11-28"

	t.Cleanup(func() {
		_ = DeleteGuildLBConfig(guildID, LBDrones)
		_ = DeleteGuildLBConfig(guildID, LBEliteDrones)
		_ = DeleteGuildLBConfig(guildID, LBPrestiges)
		_ = guildstate.DeleteGuildState(guildID)
		_ = farmerstate.DeleteLeaderboardStatsForPlayer(userID, LBDrones)
		_ = farmerstate.DeleteLeaderboardStatsForPlayer(userID, LBEliteDrones)
		_ = farmerstate.DeleteLeaderboardStatsForPlayer(userID, LBPrestiges)
		_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, userID)
	})

	_ = guildstate.DeleteGuildState(guildID)
	AddPlayerOptInTypes(guildID, userID, []string{LBDrones, LBEliteDrones, LBPrestiges})
	SaveLBEntry(LBEntry{LBType: LBDrones, Player: userID, GameName: "TestFarmer", SnapDate: snapDate, Value: 100})
	SaveLBEntry(LBEntry{LBType: LBEliteDrones, Player: userID, GameName: "TestFarmer", SnapDate: snapDate, Value: 50})
	SaveLBEntry(LBEntry{LBType: LBPrestiges, Player: userID, GameName: "TestFarmer", SnapDate: snapDate, Value: 25})

	// Initial state: 2 LBs (1001, 1002) and Index (1003), plus a newly added 3rd LB with no message ID yet.
	if err := UpsertGuildLBConfig(LBConfig{LBType: LBDrones, GuildID: guildID, ChannelID: chID, MessageIDs: []string{"1001"}}); err != nil {
		t.Fatalf("UpsertGuildLBConfig drones: %v", err)
	}
	if err := UpsertGuildLBConfig(LBConfig{LBType: LBEliteDrones, GuildID: guildID, ChannelID: chID, MessageIDs: []string{"1002"}}); err != nil {
		t.Fatalf("UpsertGuildLBConfig elite_drones: %v", err)
	}
	if err := UpsertGuildLBConfig(LBConfig{LBType: LBPrestiges, GuildID: guildID, ChannelID: chID}); err != nil {
		t.Fatalf("UpsertGuildLBConfig prestiges: %v", err)
	}
	guildstate.SetGuildSettingString(guildID, channelIndexSettingKey(chID), "1003")

	client := dctest.New().WithGuild(guildID, "Test Guild").WithMember(guildID, userID, "TestFarmer", 0)
	client.NextMessageID = "1004"

	PostLeaderboards(client, snapDate, guildID, "", "update", nil)

	// Pool [1001, 1002, 1003] should be consumed in order by the 3 LBs,
	// and the index should be posted as the new message at the bottom ("1004-1").
	dronesCfg, _ := GetGuildLBConfig(guildID, LBDrones)
	eliteCfg, _ := GetGuildLBConfig(guildID, LBEliteDrones)
	prestigesCfg, _ := GetGuildLBConfig(guildID, LBPrestiges)
	gotIndexID := guildstate.GetGuildSettingString(guildID, channelIndexSettingKey(chID))

	assigned := []string{
		dronesCfg.MessageIDs[0],
		eliteCfg.MessageIDs[0],
		prestigesCfg.MessageIDs[0],
	}
	wantPool := map[string]bool{"1001": true, "1002": true, "1003": true}
	for _, id := range assigned {
		if !wantPool[id] {
			t.Fatalf("expected LB to reuse pooled message ID from {1001,1002,1003}, got %v", assigned)
		}
		delete(wantPool, id)
	}
	if len(wantPool) != 0 {
		t.Fatalf("expected all pooled IDs {1001,1002,1003} to be reused by LBs, unused: %v", wantPool)
	}
	if !strings.HasPrefix(gotIndexID, "1004-") {
		t.Fatalf("expected new index message at bottom with prefix %q, got %q", "1004-", gotIndexID)
	}
	if len(client.SentMessages) < 1 || len(client.SentMessages[0].Components) == 0 {
		t.Fatalf("expected index to be sent as new message at the bottom, got %+v", client.SentMessages)
	}
	if td, ok := client.SentMessages[0].Components[0].(dc.TextDisplay); !ok || !strings.Contains(td.Content, "Leaderboard Index") {
		t.Fatalf("expected first sent message to be the channel index, got %+v", client.SentMessages[0])
	}
	if len(client.CallsTo("DeleteMessage")) != 0 {
		t.Fatalf("expected no messages deleted when growing pool, got %d", len(client.CallsTo("DeleteMessage")))
	}

	// Now shrink: remove Prestiges config and update again.
	// Remaining pool: the 2 LB IDs + index ("1004-1" -> non-numeric, so insertion order: LB1, LB2, 1004-1).
	// Wait: let's set numeric snowflake IDs so we also verify snowflake ordering & orphan deletion!
	_ = DeleteGuildLBConfig(guildID, LBPrestiges)
	_ = UpsertGuildLBConfig(LBConfig{LBType: LBDrones, GuildID: guildID, ChannelID: chID, MessageIDs: []string{"2001"}})
	_ = UpsertGuildLBConfig(LBConfig{LBType: LBEliteDrones, GuildID: guildID, ChannelID: chID, MessageIDs: []string{"2003", "2004"}})
	guildstate.SetGuildSettingString(guildID, channelIndexSettingKey(chID), "2002")

	shrinkClient := dctest.New().WithGuild(guildID, "Test Guild").WithMember(guildID, userID, "TestFarmer", 0)
	PostLeaderboards(shrinkClient, snapDate, guildID, "", "update", nil)

	// Numeric pool sorted ascending: [2001, 2002, 2003, 2004].
	// 2 LBs take 2001 and 2002; Index takes 2003; leftover 2004 is deleted!
	dronesCfg, _ = GetGuildLBConfig(guildID, LBDrones)
	eliteCfg, _ = GetGuildLBConfig(guildID, LBEliteDrones)
	gotIndexID = guildstate.GetGuildSettingString(guildID, channelIndexSettingKey(chID))

	if gotIndexID != "2003" {
		t.Fatalf("expected index to reuse 3rd pooled message %q, got %q", "2003", gotIndexID)
	}
	usedByLBs := map[string]bool{dronesCfg.MessageIDs[0]: true, eliteCfg.MessageIDs[0]: true}
	if !usedByLBs["2001"] || !usedByLBs["2002"] {
		t.Fatalf("expected LBs to reuse 2001 and 2002 in order, got drones=%v elite=%v", dronesCfg.MessageIDs, eliteCfg.MessageIDs)
	}
	deletes := shrinkClient.CallsTo("DeleteMessage")
	if len(deletes) != 1 || deletes[0].Args[1] != "2004" {
		t.Fatalf("expected leftover pooled message 2004 to be deleted, got %+v", deletes)
	}
}
