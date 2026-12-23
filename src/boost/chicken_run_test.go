package boost

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

func TestRanCoopAndBuildChickenRunLists(t *testing.T) {
	c := &Contract{
		ContractHash: "test-hash",
		Order:        []string{"user1", "user2", "user3", "alt1"},
		Boosters: map[string]*Booster{
			"user1": {
				UserID:  "user1",
				Nick:    "Player1",
				Mention: "<@user1>",
				Alts:    []string{"alt1"},
			},
			"alt1": {
				UserID:        "alt1",
				Nick:          "Player1Alt",
				Mention:       "<@alt1>",
				AltController: "user1",
			},
			"user2": {
				UserID:  "user2",
				Nick:    "Player2",
				Mention: "<@user2>",
			},
			"user3": {
				UserID:  "user3",
				Nick:    "Player3",
				Mention: "<@user3>",
			},
		},
	}

	// Before user1 runs coop, check chicken run list for user2
	ar, missing, _ := buildChickenRunLists(c, "user2")
	if len(ar) != 0 {
		t.Errorf("expected 0 already run, got %d", len(ar))
	}
	if len(missing) != 3 { // user1, user3, alt1
		t.Errorf("expected 3 missing, got %d", len(missing))
	}

	// Simulate user1 pressing "Ran Coop"
	reactingUserIDs := append([]string{"user1"}, c.Boosters["user1"].Alts...)
	for _, id := range reactingUserIDs {
		targetBooster := c.Boosters[id]
		if targetBooster == nil {
			continue
		}
		for _, coopMemberID := range c.Order {
			if slices.Contains(reactingUserIDs, coopMemberID) {
				continue
			}
			if !slices.Contains(targetBooster.RanChickensOn, coopMemberID) {
				targetBooster.RanChickensOn = append(targetBooster.RanChickensOn, coopMemberID)
			}
		}
	}

	// Simulate user1 pressing "Ran Coop" again (multiple times)
	for repeat := 0; repeat < 2; repeat++ {
		for _, id := range reactingUserIDs {
			targetBooster := c.Boosters[id]
			if targetBooster == nil {
				continue
			}
			for _, coopMemberID := range c.Order {
				if slices.Contains(reactingUserIDs, coopMemberID) {
					continue
				}
				if !slices.Contains(targetBooster.RanChickensOn, coopMemberID) {
					targetBooster.RanChickensOn = append(targetBooster.RanChickensOn, coopMemberID)
				}
			}
		}
	}

	// Verify lengths to ensure no duplicates after repeated button presses
	if len(c.Boosters["user1"].RanChickensOn) != 2 {
		t.Errorf("expected user1 RanChickensOn length to be 2 with no duplicates, got %d (%v)", len(c.Boosters["user1"].RanChickensOn), c.Boosters["user1"].RanChickensOn)
	}
	if len(c.Boosters["alt1"].RanChickensOn) != 2 {
		t.Errorf("expected alt1 RanChickensOn length to be 2 with no duplicates, got %d (%v)", len(c.Boosters["alt1"].RanChickensOn), c.Boosters["alt1"].RanChickensOn)
	}

	// Verify user1 and alt1 both have user2 and user3 in RanChickensOn
	if !slices.Contains(c.Boosters["user1"].RanChickensOn, "user2") || !slices.Contains(c.Boosters["user1"].RanChickensOn, "user3") {
		t.Errorf("expected user1 to have ran chickens on user2 and user3, got %v", c.Boosters["user1"].RanChickensOn)
	}
	if !slices.Contains(c.Boosters["alt1"].RanChickensOn, "user2") || !slices.Contains(c.Boosters["alt1"].RanChickensOn, "user3") {
		t.Errorf("expected alt1 to have ran chickens on user2 and user3, got %v", c.Boosters["alt1"].RanChickensOn)
	}
	// Verify neither ran on themselves or each other
	if slices.Contains(c.Boosters["user1"].RanChickensOn, "user1") || slices.Contains(c.Boosters["user1"].RanChickensOn, "alt1") {
		t.Errorf("user1 ran chickens list contains self or alt: %v", c.Boosters["user1"].RanChickensOn)
	}

	// Now user2 makes a chicken run request later
	c.Boosters["user2"].RunChickensTime = time.Now()
	ar2, missing2, _ := buildChickenRunLists(c, "user2")

	// user1 and alt1 should now be in alreadyRun!
	if len(ar2) != 2 {
		t.Errorf("expected 2 in alreadyRun (user1 and alt1), got %d: %v", len(ar2), ar2)
	}
	if len(missing2) != 1 { // only user3 is missing
		t.Errorf("expected 1 in missing (user3), got %d: %v", len(missing2), missing2)
	}
}

func TestBuildCRMessageComponentsTipAndButtons(t *testing.T) {
	c := &Contract{
		ContractHash:  "test-hash-2",
		CRNoticeCount: 0,
		Order:         []string{"user1", "user2"},
		Boosters: map[string]*Booster{
			"user1": {
				UserID:          "user1",
				Nick:            "Player1",
				RunChickensTime: time.Now(),
			},
			"user2": {
				UserID: "user2",
				Nick:   "Player2",
			},
		},
	}

	// First display (CRNoticeCount = 0): should contain helper tip
	msg, _ := buildCRMessage(c, "@CoopRole")
	if msg.Content == "" {
		t.Fatalf("expected message Content, got none")
	}
	if !strings.HasPrefix(msg.Content, "**Player1** is requesting chicken runs @CoopRole!") {
		t.Errorf("expected header to start with '**Player1** is requesting chicken runs @CoopRole!', got: %s", msg.Content)
	}
	if !slices.Contains([]rune(msg.Content), rune('-')) || !strings.Contains(msg.Content, "💡 Use the Boost Menu to indicate you aren't holding runs.") {
		t.Errorf("expected header to contain helper tip when CRNoticeCount < 2, got: %s", msg.Content)
	}
	if !msg.ComponentsV1 {
		t.Errorf("expected ComponentsV1 to be true")
	}
	if len(msg.Embeds) != 1 {
		t.Fatalf("expected 1 embed, got %d", len(msg.Embeds))
	}
	if msg.Embeds[0].Title != "Active Chicken Run Requests" {
		t.Errorf("expected embed title 'Active Chicken Run Requests', got %s", msg.Embeds[0].Title)
	}

	// Without role mention: mention should be omitted cleanly
	msgNoRole, _ := buildCRMessage(c, "")
	if !strings.HasPrefix(msgNoRole.Content, "**Player1** is requesting chicken runs!\n") {
		t.Errorf("expected header without role to start with '**Player1** is requesting chicken runs!\\n', got: %s", msgNoRole.Content)
	}

	// After 2 displays (CRNoticeCount = 2): should NOT contain helper tip
	c.CRNoticeCount = 2
	msg2, _ := buildCRMessage(c, "@CoopRole")
	if strings.Contains(msg2.Content, "Use the Boost Menu to indicate you aren't holding runs.") {
		t.Errorf("expected header NOT to contain helper tip when CRNoticeCount >= 2, got: %s", msg2.Content)
	}
}

func TestBuildCRMessageComponentsCompleted(t *testing.T) {
	c := &Contract{
		ContractHash: "test-hash-completed",
		Order:        []string{"user1", "user2"},
		Boosters: map[string]*Booster{
			"user1": {
				UserID:          "user1",
				Nick:            "Player1",
				RunChickensTime: time.Now(),
			},
			"user2": {
				UserID:        "user2",
				Nick:          "Player2",
				RanChickensOn: []string{"user1"},
			},
		},
	}

	msg, allowedMentions := buildCRMessage(c, "")
	if len(allowedMentions) != 0 {
		t.Errorf("expected no allowed mentions when all complete, got %v", allowedMentions)
	}
	if !msg.ComponentsV1 {
		t.Errorf("expected ComponentsV1 to be true")
	}
	if !msg.ClearComponents {
		t.Errorf("expected ClearComponents to be true")
	}
	if len(msg.Embeds) != 1 {
		t.Fatalf("expected 1 embed when complete, got %d", len(msg.Embeds))
	}
	if msg.Embeds[0].Description == "" || !strings.Contains(msg.Embeds[0].Description, "Player1") {
		t.Errorf("expected completion message with Player1, got %q", msg.Embeds[0].Description)
	}
}

func TestBuildCRMessageMultipleRequestersCarriedAlongUntilAllComplete(t *testing.T) {
	c := &Contract{
		ContractHash: "test-hash-multi-requester",
		Order:        []string{"400000000000000001", "400000000000000002", "400000000000000003"},
		PlayStyle:    ContractPlaystyleLeaderboard,
		Boosters: map[string]*Booster{
			"400000000000000001": {
				UserID:          "400000000000000001",
				Nick:            "Player1",
				UserName:        "player1",
				Mention:         "<@400000000000000001>",
				RunChickensTime: time.Now().Add(-2 * time.Minute),
			},
			"400000000000000002": {
				UserID:          "400000000000000002",
				Nick:            "Player2",
				UserName:        "player2",
				Mention:         "<@400000000000000002>",
				RunChickensTime: time.Now().Add(-1 * time.Minute),
			},
			"400000000000000003": {
				UserID:        "400000000000000003",
				Nick:          "Player3",
				UserName:      "player3",
				Mention:       "<@400000000000000003>",
				RanChickensOn: []string{"400000000000000001"},
			},
		},
	}
	// user2 also ran on user1
	c.Boosters["400000000000000002"].RanChickensOn = []string{"400000000000000001"}

	// State: user1 has runs from user2 and user3 -> user1 has 0 missing (complete!).
	// user2 has runs from neither user1 nor user3 -> user2 has 2 missing (incomplete).
	msg, allowedMentions := buildCRMessage(c, "@role")

	// 1. Check that the dialog is NOT collapsed to completion because user2 is still waiting
	if msg.ClearComponents {
		t.Errorf("expected ClearComponents to be false while user2 is still waiting")
	}
	if len(msg.Embeds) != 1 {
		t.Fatalf("expected 1 embed, got %d", len(msg.Embeds))
	}

	// 2. Both Player1 and Player2 must be listed in the embed description
	desc := msg.Embeds[0].Description
	if !strings.Contains(desc, "Player1") {
		t.Errorf("expected completed Player1 to be carried along in embed, got: %s", desc)
	}
	if !strings.Contains(desc, "Player2") {
		t.Errorf("expected incomplete Player2 to be listed in embed, got: %s", desc)
	}
	if !strings.Contains(desc, "0️⃣ **Player1 (2/2)**") {
		t.Errorf("expected Player1 to be listed with 0 missing, got: %s", desc)
	}

	// 3. Only Player2 should have a button, Player1 should not have a button
	if len(msg.Components) == 0 {
		t.Fatalf("expected components for incomplete requester")
	}
	row, ok := msg.Components[0].(dc.ActionRow)
	if !ok {
		t.Fatalf("expected ActionRow, got %T", msg.Components[0])
	}
	if len(row.Components) != 1 {
		t.Fatalf("expected exactly 1 button for Player2, got %d", len(row.Components))
	}
	btn, ok := row.Components[0].(dc.Button)
	if !ok || !strings.Contains(btn.CustomID, "400000000000000002") {
		t.Errorf("expected button for user2, got button customID=%s", btn.CustomID)
	}

	// 4. Header should indicate Player2 is requesting (since user2 is incomplete)
	if !strings.Contains(msg.Content, "Player2") {
		t.Errorf("expected ping header to name Player2 who still needs runs, got: %s", msg.Content)
	}
	if len(allowedMentions) == 0 {
		t.Errorf("expected allowed mentions for user2's missing runners")
	}

	// 5. Now user1 and user3 run on user2, completing all runs for everyone
	c.Boosters["400000000000000001"].RanChickensOn = append(c.Boosters["400000000000000001"].RanChickensOn, "400000000000000002")
	c.Boosters["400000000000000003"].RanChickensOn = append(c.Boosters["400000000000000003"].RanChickensOn, "400000000000000002")

	msgCompleted, mentionsCompleted := buildCRMessage(c, "@role")
	if len(mentionsCompleted) != 0 {
		t.Errorf("expected no allowed mentions when all completed, got %v", mentionsCompleted)
	}
	if !msgCompleted.ClearComponents {
		t.Errorf("expected ClearComponents to be true when all completed")
	}
	if len(msgCompleted.Embeds) != 1 {
		t.Fatalf("expected 1 embed when complete, got %d", len(msgCompleted.Embeds))
	}
	compDesc := msgCompleted.Embeds[0].Description
	if !strings.Contains(compDesc, "Player1") || !strings.Contains(compDesc, "Player2") {
		t.Errorf("expected completion message to include both Player1 and Player2, got: %s", compDesc)
	}
	if !strings.Contains(compDesc, "requests are complete") {
		t.Errorf("expected plural 'requests are complete', got: %s", compDesc)
	}
	if !strings.HasSuffix(compDesc, "@role") {
		t.Errorf("expected role mention to be at the end of completion message, got: %s", compDesc)
	}
	if strings.HasPrefix(compDesc, "-# @role") {
		t.Errorf("role mention should not be at the start of completion message, got: %s", compDesc)
	}
}

func TestButtonReactionRunChickensSendFailureRollback(t *testing.T) {
	c := &Contract{
		ContractHash: "test-hash-rollback",
		Order:        []string{"user1", "user2"},
		Location: []*LocationData{
			{
				GuildID:   "guild1",
				ChannelID: "channel1",
			},
		},
		CRMessageIDs: make(map[string]string),
		Boosters: map[string]*Booster{
			"user1": {
				UserID:     "user1",
				Nick:       "Player1",
				BoostState: BoostStateBoosted,
			},
			"user2": {
				UserID:     "user2",
				Nick:       "Player2",
				BoostState: BoostStateBoosted,
			},
		},
	}

	client := dctest.New()
	client.SendErr = errors.New("failed to send CR message")

	// Trigger buttonReactionRunChickens
	ok, _ := buttonReactionRunChickens(client, c, "user1")
	if !ok {
		t.Fatalf("expected buttonReactionRunChickens to return true")
	}

	// Wait for goroutine to finish rolling back
	var runTime time.Time
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.mutex.Lock()
		runTime = c.Boosters["user1"].RunChickensTime
		c.mutex.Unlock()
		if runTime.IsZero() {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	if !runTime.IsZero() {
		t.Errorf("expected RunChickensTime to be rolled back to zero on send error, got %v", runTime)
	}
}

func TestChickenRunUserInContractRestriction(t *testing.T) {
	c := &Contract{
		ContractHash: "test-hash-restriction",
		Order:        []string{"1001", "1002"},
		Location: []*LocationData{
			{
				GuildID:   "101",
				ChannelID: "102",
			},
		},
		CreatorID:    []string{"1000"},
		CRMessageIDs: make(map[string]string),
		Boosters: map[string]*Booster{
			"1001": {
				UserID:          "1001",
				Nick:            "Player1",
				UserName:        "player1",
				Mention:         "<@1001>",
				BoostState:      BoostStateBoosted,
				RunChickensTime: time.Now(),
			},
			"1002": {
				UserID:     "1002",
				Nick:       "Player2",
				UserName:   "player2",
				Mention:    "<@1002>",
				BoostState: BoostStateBoosted,
			},
		},
	}

	Contracts[c.ContractHash] = c
	defer delete(Contracts, c.ContractHash)

	client := dctest.New()

	// 1. Outsider (not in contract) clicking RanChicken button
	outsiderButtonEvent := dctest.ComponentButtonEventWithUser("rc_#RanChicken#1001#"+c.ContractHash, "1099")
	HandleContractReactions(client, outsiderButtonEvent)

	// Verify outsider was not able to run chickens on 1001
	if slices.Contains(c.Boosters["1001"].RanChickensOn, "1099") {
		t.Errorf("outsider should not have run chickens")
	}

	// 2. Creator (not in contract) clicking RanChicken button
	creatorButtonEvent := dctest.ComponentButtonEventWithUser("rc_#RanChicken#1001#"+c.ContractHash, "1000")
	HandleContractReactions(client, creatorButtonEvent)
	if slices.Contains(c.Boosters["1001"].RanChickensOn, "1000") {
		t.Errorf("creator not in contract should not have run chickens")
	}

	// 3. Outsider (not in contract) selecting CRPing
	outsiderSelectEvent := dctest.ComponentSelectEventWithUser("rc_#CRPing#"+c.ContractHash, "1099", "1001")
	HandleContractReactions(client, outsiderSelectEvent)
	// Verify client did NOT send any message to channel
	if len(client.SentMessages) != 0 {
		t.Errorf("outsider should not have triggered a CRPing message, got %d messages", len(client.SentMessages))
	}

	// 4. Creator (not in contract) selecting CRPing -> allowed because admin/coordinator can send pings
	creatorSelectEvent := dctest.ComponentSelectEventWithUser("rc_#CRPing#"+c.ContractHash, "1000", "1001")
	HandleContractReactions(client, creatorSelectEvent)
	if len(client.SentMessages) != 1 {
		t.Errorf("creator should have been allowed to trigger CRPing message, got %d messages", len(client.SentMessages))
	}

	// 5. In-contract user 1002 clicking RanChicken button
	user2ButtonEvent := dctest.ComponentButtonEventWithUser("rc_#RanChicken#1001#"+c.ContractHash, "1002")
	HandleContractReactions(client, user2ButtonEvent)
	if !slices.Contains(c.Boosters["1002"].RanChickensOn, "1001") {
		t.Errorf("user2 in contract should have run chickens on 1001")
	}

	// 6. Direct buttonReactionCRPing test with outsider
	client.SentMessages = nil
	buttonReactionCRPing(client, outsiderSelectEvent, c, "1099")
	if len(client.SentMessages) != 0 {
		t.Errorf("direct buttonReactionCRPing should not send message for outsider")
	}

	// 7. Direct buttonReactionCRPing test with creator (reset RanChickensOn so player is remaining)
	c.Boosters["1002"].RanChickensOn = nil
	buttonReactionCRPing(client, creatorSelectEvent, c, "1000")
	if len(client.SentMessages) != 1 {
		t.Errorf("direct buttonReactionCRPing should send message for creator")
	}

	// 8. Direct buttonReactionRanChicken test with outsider
	buttonReactionRanChicken(client, outsiderButtonEvent, c, "1099", "1001", "")
	if slices.Contains(c.Boosters["1001"].RanChickensOn, "1099") {
		t.Errorf("direct buttonReactionRanChicken should not add outsider to RanChickensOn")
	}

	// 9. Direct buttonReactionRanChicken test with creator not in contract
	buttonReactionRanChicken(client, creatorButtonEvent, c, "1000", "1001", "")
	if slices.Contains(c.Boosters["1001"].RanChickensOn, "1000") {
		t.Errorf("direct buttonReactionRanChicken should not add creator to RanChickensOn")
	}
}

func TestBumpCRMessagesAndSetChickenRunMessageIDDeadlock(t *testing.T) {
	client := dctest.New()
	c := &Contract{
		ContractHash: "test-cr-bump-hash",
		Location: []*LocationData{
			{
				ChannelID:   "chan-1",
				GuildID:     "guild-1",
				RoleMention: "@role",
			},
		},
		Order: []string{"userA", "userB"},
		Boosters: map[string]*Booster{
			"userA": {
				UserID:          "userA",
				Nick:            "PlayerA",
				Mention:         "<@userA>",
				RunChickensTime: time.Now(),
			},
			"userB": {
				UserID:  "userB",
				Nick:    "PlayerB",
				Mention: "<@userB>",
			},
		},
		CRMessageIDs: make(map[string]string),
	}

	ContractsMutex.Lock()
	Contracts[c.ContractHash] = c
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, c.ContractHash)
		ContractsMutex.Unlock()
	}()

	done := make(chan struct{})
	go func() {
		bumpCRMessages(client, c)
		close(done)
	}()

	select {
	case <-done:
		// success, no deadlock
	case <-time.After(3 * time.Second):
		t.Fatal("bumpCRMessages deadlocked")
	}

	if c.CRMessageIDs["chan-1"] == "" {
		t.Errorf("expected CRMessageIDs for chan-1 to be set, got empty")
	}
}

func TestChickenRunMigrationCleansUpOldMessage(t *testing.T) {
	client := dctest.New()
	c := &Contract{
		ContractHash: "test-cr-migration-hash",
		Location: []*LocationData{
			{
				ChannelID:   "chan-1",
				GuildID:     "guild-1",
				RoleMention: "@role",
			},
		},
		Order: []string{"userA", "userB"},
		Boosters: map[string]*Booster{
			"userA": {
				UserID:     "userA",
				Nick:       "PlayerA",
				Mention:    "<@userA>",
				BoostState: BoostStateBoosted,
			},
			"userB": {
				UserID:     "userB",
				Nick:       "PlayerB",
				Mention:    "<@userB>",
				BoostState: BoostStateBoosted,
			},
		},
		CRMessageIDs: make(map[string]string),
	}

	ContractsMutex.Lock()
	Contracts[c.ContractHash] = c
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, c.ContractHash)
		ContractsMutex.Unlock()
	}()

	// 1. User A requests chicken runs
	ok, _ := buttonReactionRunChickens(client, c, "userA")
	if !ok {
		t.Fatalf("expected buttonReactionRunChickens for userA to succeed")
	}

	// Wait for goroutine to finish posting message 1
	var firstMsgID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.mutex.Lock()
		firstMsgID = c.CRMessageIDs["chan-1"]
		c.mutex.Unlock()
		if firstMsgID != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if firstMsgID == "" {
		t.Fatalf("expected CR message ID to be set for userA request")
	}

	// 2. User B requests chicken runs (new requestor)
	ok, _ = buttonReactionRunChickens(client, c, "userB")
	if !ok {
		t.Fatalf("expected buttonReactionRunChickens for userB to succeed")
	}

	// Wait for goroutine to update CRMessageIDs to second message
	var secondMsgID string
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.mutex.Lock()
		secondMsgID = c.CRMessageIDs["chan-1"]
		c.mutex.Unlock()
		if secondMsgID != "" && secondMsgID != firstMsgID {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if secondMsgID == "" || secondMsgID == firstMsgID {
		t.Fatalf("expected CR message ID to change to second message, got %s", secondMsgID)
	}

	// 3. Verify EditMessage was called on firstMsgID to migrate and clean it up
	var editedMsg *dc.Message
	for _, m := range client.EditedMessages {
		if strings.Contains(m.Content, "Chicken Run request moved") && strings.Contains(m.Content, secondMsgID) {
			editedMsg = &m
			break
		}
	}
	if editedMsg == nil {
		t.Fatalf("expected an edit call redirecting to %s, got edits: %+v", secondMsgID, client.EditedMessages)
	}
	if !editedMsg.ClearComponents {
		t.Errorf("expected ClearComponents: true on migrated message")
	}
	if !editedMsg.ClearEmbeds {
		t.Errorf("expected ClearEmbeds: true on migrated message")
	}
}

func TestChickenRunMigrationListsDroppedCompletedRequester(t *testing.T) {
	client := dctest.New()
	c := &Contract{
		ContractHash: "test-cr-dropped-completed-hash",
		Location: []*LocationData{
			{
				ChannelID:   "chan-1",
				GuildID:     "guild-1",
				RoleMention: "@role",
			},
		},
		Order: []string{"userA", "userB"},
		Boosters: map[string]*Booster{
			"userA": {
				UserID:          "userA",
				Nick:            "PlayerA",
				Mention:         "<@userA>",
				BoostState:      BoostStateBoosted,
				RunChickensTime: time.Now().Add(-11 * time.Minute), // older than 10m
			},
			"userB": {
				UserID:        "userB",
				Nick:          "PlayerB",
				Mention:       "<@userB>",
				BoostState:    BoostStateBoosted,
				RanChickensOn: []string{"userA"}, // userA is complete!
			},
		},
		CRMessageIDs: map[string]string{
			"chan-1": "msg-old-1",
		},
		CRActiveRequesters: []string{"userA"},
	}

	ContractsMutex.Lock()
	Contracts[c.ContractHash] = c
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, c.ContractHash)
		ContractsMutex.Unlock()
	}()

	// User B requests chicken runs (new requestor while userA aged out)
	ok, _ := buttonReactionRunChickens(client, c, "userB")
	if !ok {
		t.Fatalf("expected buttonReactionRunChickens for userB to succeed")
	}

	// Wait for goroutine to update CRMessageIDs to second message
	var secondMsgID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.mutex.Lock()
		secondMsgID = c.CRMessageIDs["chan-1"]
		c.mutex.Unlock()
		if secondMsgID != "" && secondMsgID != "msg-old-1" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if secondMsgID == "" || secondMsgID == "msg-old-1" {
		t.Fatalf("expected CR message ID to change to second message, got %s", secondMsgID)
	}

	// Verify EditMessage was called on msg-old-1 listing PlayerA as complete in a green embed
	var editedMsg *dc.Message
	for _, m := range client.EditedMessages {
		if len(m.Embeds) > 0 && strings.Contains(m.Embeds[0].Description, secondMsgID) {
			editedMsg = &m
			break
		}
	}
	if editedMsg == nil {
		t.Fatalf("expected an edit call with embed redirecting to %s, got edits: %+v", secondMsgID, client.EditedMessages)
	}
	if len(editedMsg.Embeds) != 1 {
		t.Fatalf("expected 1 embed on moved completed message, got %d", len(editedMsg.Embeds))
	}
	if editedMsg.Embeds[0].Color != 0x00ff00 {
		t.Errorf("expected green embed color 0x00ff00, got %#x", editedMsg.Embeds[0].Color)
	}
	if !strings.Contains(editedMsg.Embeds[0].Description, "**PlayerA**'s chicken run request is complete!") {
		t.Errorf("expected moved message embed to include completion notice for PlayerA, got: %s", editedMsg.Embeds[0].Description)
	}
	if !strings.Contains(editedMsg.Embeds[0].Description, "Chicken Run request moved: [View updated message]") {
		t.Errorf("expected moved message embed to include redirect link, got: %s", editedMsg.Embeds[0].Description)
	}
	if !editedMsg.ClearComponents {
		t.Errorf("expected ClearComponents: true on migrated message")
	}
	if editedMsg.ClearEmbeds {
		t.Errorf("expected ClearEmbeds: false on migrated message with completion embed")
	}
}

func TestContractBoostingCompleteMentionSuffix(t *testing.T) {
	client := dctest.New()
	startTime := time.Now().Add(-51*time.Minute - 57*time.Second)
	endTime := time.Now()
	c := &Contract{
		ContractHash: "test-boosting-complete-hash",
		State:        ContractStateCompleted,
		StartTime:    startTime,
		EndTime:      endTime,
		CreatorID:    []string{"creator1"},
		Location: []*LocationData{
			{
				ChannelID:   "chan-1",
				GuildID:     "guild-1",
				RoleMention: "@CoopRole",
			},
		},
		Order: []string{"userA"},
		Boosters: map[string]*Booster{
			"userA": {
				UserID:     "userA",
				Nick:       "PlayerA",
				Mention:    "<@userA>",
				BoostState: BoostStateBoosted,
			},
		},
	}

	ContractsMutex.Lock()
	Contracts[c.ContractHash] = c
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, c.ContractHash)
		ContractsMutex.Unlock()
	}()

	sendNextNotification(client, c, false)

	// Verify that a message was sent stating boosting is complete with role mention at the end
	var completeMsg string
	for _, m := range client.SentMessages {
		if strings.Contains(m.Content, "contract boosting complete") || strings.Contains(m.Content, "Contract boosting complete") {
			completeMsg = m.Content
			break
		}
	}
	if completeMsg == "" {
		t.Fatalf("expected a message with contract boosting complete, got: %+v", client.SentMessages)
	}
	if !strings.HasPrefix(completeMsg, "Contract boosting complete in 51m57s") {
		t.Errorf("expected message to start with 'Contract boosting complete in 51m57s', got: %s", completeMsg)
	}
	if !strings.HasSuffix(completeMsg, "@CoopRole") {
		t.Errorf("expected message to end with '@CoopRole', got: %s", completeMsg)
	}
}

func TestChickenRunInteractionOnStaleMessageRedirects(t *testing.T) {
	client := dctest.New()
	c := &Contract{
		ContractHash: "test-stale-cr-interaction-hash",
		CreatorID:    []string{"1001"},
		Location: []*LocationData{
			{
				ChannelID:   "101",
				GuildID:     "100",
				RoleMention: "@CoopRole",
				ListMsgID:   "301",
			},
		},
		Order: []string{"1001", "1002", "1003"},
		Boosters: map[string]*Booster{
			"1001": {
				UserID:          "1001",
				UserName:        "player1",
				Nick:            "PlayerA",
				Mention:         "<@1001>",
				BoostState:      BoostStateBoosted,
				RunChickensTime: time.Now(),
			},
			"1002": {
				UserID:     "1002",
				UserName:   "player2",
				Nick:       "PlayerB",
				Mention:    "<@1002>",
				BoostState: BoostStateBoosted,
			},
			"1003": {
				UserID:     "1003",
				UserName:   "player3",
				Nick:       "PlayerC",
				Mention:    "<@1003>",
				BoostState: BoostStateBoosted,
			},
		},
		CRMessageIDs: map[string]string{
			"101": "202",
		},
		CRActiveRequesters: []string{"1001"},
	}

	ContractsMutex.Lock()
	Contracts[c.ContractHash] = c
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, c.ContractHash)
		ContractsMutex.Unlock()
	}()

	// 1. User 1002 clicks RanChicken button on an OLD stale message ("201")
	staleEvent := dctest.ComponentButtonEventFull("100", "101", "201", "1002", "rc_#RanChicken#1001#"+c.ContractHash)
	buttonReactionRanChicken(client, staleEvent, c, "1002", "1001", "")

	// Verify User 1002 ran chickens on User 1001
	if !slices.Contains(c.Boosters["1002"].RanChickensOn, "1001") {
		t.Fatalf("expected user 1002 to have run chickens on user 1001")
	}

	// Verify EditMessage calls:
	// - 202 should receive the updated CR message
	// - 201 should receive the redirect message with ClearComponents
	var editedActive *dc.Message
	var editedStale *dc.Message
	for _, call := range client.Calls {
		if call.Method == "EditMessage" && len(call.Args) >= 2 {
			msgID := call.Args[1]
			if msgID == "202" {
				for _, m := range client.EditedMessages {
					if len(m.Embeds) > 0 && (strings.Contains(m.Embeds[0].Title, "Active Chicken Run Requests") || strings.Contains(m.Embeds[0].Description, "complete")) {
						editedActive = &m
					}
				}
			}
			if msgID == "201" {
				for _, m := range client.EditedMessages {
					if strings.Contains(m.Content, "Chicken Run request moved: [View updated message]") {
						editedStale = &m
					}
				}
			}
		}
	}

	if editedActive == nil {
		t.Errorf("expected active message 202 to be updated with CR message, calls: %+v", client.Calls)
	}
	if editedStale == nil {
		t.Fatalf("expected stale message 201 to be edited with redirect, calls: %+v, edited: %+v", client.Calls, client.EditedMessages)
	}
	if !editedStale.ClearComponents {
		t.Errorf("expected ClearComponents on stale message redirect")
	}
	if !strings.Contains(editedStale.Content, "202") {
		t.Errorf("expected stale message redirect to link to 202, got: %s", editedStale.Content)
	}

	// 2. User 1002 clicks again on the stale message (already ran) -> should still redirect stale message
	client.Calls = nil
	client.EditedMessages = nil
	buttonReactionRanChicken(client, staleEvent, c, "1002", "1001", "")

	hasStaleRedirect := false
	for _, m := range client.EditedMessages {
		if strings.Contains(m.Content, "Chicken Run request moved: [View updated message]") && m.ClearComponents {
			hasStaleRedirect = true
			break
		}
	}
	if !hasStaleRedirect {
		t.Errorf("expected second click on stale message to redirect and clear components, got: %+v", client.EditedMessages)
	}

	// 3. User 1003 clicks RanCoop on stale message ("201")
	client.Calls = nil
	client.EditedMessages = nil
	staleCoopEvent := dctest.ComponentButtonEventFull("100", "101", "201", "1003", "rc_#RanCoop#"+c.ContractHash)
	buttonReactionRanCoop(client, staleCoopEvent, c, "1003")

	if !slices.Contains(c.Boosters["1003"].RanChickensOn, "1001") {
		t.Fatalf("expected user 1003 to have run chickens on user 1001 via RanCoop")
	}

	editedActive = nil
	editedStale = nil
	for _, call := range client.Calls {
		if call.Method == "EditMessage" && len(call.Args) >= 2 {
			msgID := call.Args[1]
			if msgID == "202" {
				for _, m := range client.EditedMessages {
					if len(m.Embeds) > 0 && (strings.Contains(m.Embeds[0].Title, "Active Chicken Run Requests") || strings.Contains(m.Embeds[0].Description, "complete")) {
						editedActive = &m
					}
				}
			}
			if msgID == "201" {
				for _, m := range client.EditedMessages {
					if strings.Contains(m.Content, "Chicken Run request moved: [View updated message]") {
						editedStale = &m
					}
				}
			}
		}
	}
	if editedActive == nil {
		t.Errorf("expected active message 202 to be updated by RanCoop, calls: %+v", client.Calls)
	}
	if editedStale == nil {
		t.Errorf("expected stale message 201 to be edited with redirect by RanCoop, calls: %+v", client.Calls)
	}

	// 4. User 1002 triggers CRPing on stale message ("201")
	client.Calls = nil
	client.EditedMessages = nil
	client.SentMessages = nil
	// Reset run so user 1003 is still remaining for ping
	c.Boosters["1003"].RanChickensOn = nil
	// Build stale ping event on message 201
	stalePingEventPayload := fmt.Sprintf(`{
		"id": "1",
		"application_id": "2",
		"type": 3,
		"token": "test-token",
		"guild_id": "100",
		"channel": {"id": "101", "type": 0},
		"user": {"id": "1002", "username": "tester", "discriminator": "0"},
		"message": {"id": "201", "channel_id": "101", "content": "", "timestamp": "2026-01-01T00:00:00Z"},
		"data": {"custom_id": "rc_#CRPing#%s", "component_type": 3, "values": ["1001"]}
	}`, c.ContractHash)
	stalePingEv, err := dc.NewComponentEventFromPayload([]byte(stalePingEventPayload))
	if err != nil {
		t.Fatalf("failed to create ping event: %v", err)
	}
	buttonReactionCRPing(client, stalePingEv, c, "1002")

	if len(client.SentMessages) != 1 {
		t.Fatalf("expected 1 ping message sent, got %d", len(client.SentMessages))
	}
	if !strings.Contains(client.SentMessages[0].Content, "202") {
		t.Errorf("expected ping message link to point to active message 202, got: %s", client.SentMessages[0].Content)
	}
	if strings.Contains(client.SentMessages[0].Content, "201") {
		t.Errorf("ping message link should not point to stale message 201, got: %s", client.SentMessages[0].Content)
	}
}

func TestChickenRunCompletedGreenBarDoesNotMigrateWithin10Minutes(t *testing.T) {
	client := dctest.New()
	c := &Contract{
		ContractHash: "test-cr-green-no-migrate",
		Location: []*LocationData{
			{
				ChannelID:   "101",
				GuildID:     "100",
				RoleMention: "@role",
			},
		},
		Order: []string{"1001", "1002", "1003"},
		Boosters: map[string]*Booster{
			"1001": {
				UserID:          "1001",
				Nick:            "Player1",
				UserName:        "player1",
				Mention:         "<@1001>",
				BoostState:      BoostStateBoosted,
				RunChickensTime: time.Now().Add(-2 * time.Minute), // within 10m
			},
			"1002": {
				UserID:        "1002",
				Nick:          "Player2",
				UserName:      "player2",
				Mention:       "<@1002>",
				BoostState:    BoostStateBoosted,
				RanChickensOn: []string{"1001"},
			},
			"1003": {
				UserID:     "1003",
				Nick:       "Player3",
				UserName:   "player3",
				Mention:    "<@1003>",
				BoostState: BoostStateBoosted,
			},
		},
		CRMessageIDs: map[string]string{
			"101": "201",
		},
		CRActiveRequesters: []string{"1001"},
	}

	ContractsMutex.Lock()
	Contracts[c.ContractHash] = c
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, c.ContractHash)
		ContractsMutex.Unlock()
	}()

	// 1. User 1003 completes the final run for 1001 -> 201 turns into green-bar completion notice
	ev := dctest.ComponentButtonEventFull("100", "101", "201", "1003", fmt.Sprintf("rc_#RanChicken#1001#%s", c.ContractHash))
	buttonReactionRanChicken(client, ev, c, "1003", "1001", "")

	if !c.Boosters["1001"].CRCompletedShown {
		t.Fatalf("expected CRCompletedShown to be true after green-bar completion message was shown")
	}

	// 2. User 1002 requests chicken runs while 1001 is still within 10 minutes
	client.SentMessages = nil
	client.EditedMessages = nil
	ok, _ := buttonReactionRunChickens(client, c, "1002")
	if !ok {
		t.Fatalf("expected buttonReactionRunChickens for 1002 to succeed")
	}

	var secondMsgID string
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		c.mutex.Lock()
		secondMsgID = c.CRMessageIDs["101"]
		c.mutex.Unlock()
		if secondMsgID != "" && secondMsgID != "201" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if secondMsgID == "" || secondMsgID == "201" {
		t.Fatalf("expected CR message ID to update from 201, got %q", secondMsgID)
	}

	if len(client.SentMessages) != 1 {
		t.Fatalf("expected 1 new CR message sent, got %d", len(client.SentMessages))
	}
	newMsg := client.SentMessages[0]
	if len(newMsg.Embeds) != 1 {
		t.Fatalf("expected 1 embed on new CR message, got %d", len(newMsg.Embeds))
	}
	if strings.Contains(newMsg.Embeds[0].Description, "Player1") {
		t.Errorf("expected Player1 NOT to migrate into new CR message after green-bar completion, got: %s", newMsg.Embeds[0].Description)
	}
	if !strings.Contains(newMsg.Embeds[0].Description, "Player2") {
		t.Errorf("expected Player2 in new CR message, got: %s", newMsg.Embeds[0].Description)
	}

	// Old message msg-1 should still show Player1's green completion bar + redirect
	var editedOld *dc.Message
	for _, m := range client.EditedMessages {
		if len(m.Embeds) > 0 && strings.Contains(m.Embeds[0].Description, secondMsgID) {
			editedOld = &m
			break
		}
	}
	if editedOld == nil {
		t.Fatalf("expected msg-1 to be edited with green completion embed + redirect, got edits: %+v", client.EditedMessages)
	}
	if editedOld.Embeds[0].Color != 0x00ff00 {
		t.Errorf("expected green embed color 0x00ff00 on msg-1, got %#x", editedOld.Embeds[0].Color)
	}
	if !strings.Contains(editedOld.Embeds[0].Description, "**Player1**'s chicken run request is complete!") {
		t.Errorf("expected msg-1 to keep Player1 completion text, got: %s", editedOld.Embeds[0].Description)
	}

	c.mutex.Lock()
	activeRequesters := append([]string(nil), c.CRActiveRequesters...)
	c.mutex.Unlock()
	if !slices.Equal(activeRequesters, []string{"1002"}) {
		t.Errorf("expected CRActiveRequesters to be [1002], got %v", activeRequesters)
	}
}

func TestChickenRunExpiredMessageEdit(t *testing.T) {
	client := dctest.New()
	expiredTime := time.Now().Add(-15 * time.Minute)
	c := &Contract{
		ContractHash: "cr-expired-test",
		PlayStyle:    ContractPlaystyleACOCooperative,
		Location: []*LocationData{
			{GuildID: "100", ChannelID: "101", RoleMention: "@role"},
		},
		Order:        []string{"1001", "1002", "1003"},
		CRMessageIDs: map[string]string{"101": "201"},
		Boosters: map[string]*Booster{
			"1001": {UserID: "1001", Name: "Player1", Nick: "Player1", Mention: "<@1001>", RunChickensTime: expiredTime},
			"1002": {UserID: "1002", Name: "Player2", Nick: "Player2", Mention: "<@1002>"},
			"1003": {UserID: "1003", Name: "Player3", Nick: "Player3", Mention: "<@1003>"},
		},
	}

	// 1. User 1002 clicks RanChicken on expired message 201 -> run is recorded and message is marked expired
	ev := dctest.ComponentButtonEventFull("100", "101", "201", "1002", "rc_#RanChicken#1001#"+c.ContractHash)
	buttonReactionRanChicken(client, ev, c, "1002", "1001", "")

	if !slices.Contains(c.Boosters["1002"].RanChickensOn, "1001") {
		t.Fatalf("expected user 1002 to record run on 1001 even after CR window expired")
	}
	if len(client.EditedMessages) != 1 {
		t.Fatalf("expected 1 edited message, got %d", len(client.EditedMessages))
	}
	edited := client.EditedMessages[0]
	if !strings.Contains(edited.Content, "expired") || !edited.ClearComponents || !edited.ClearEmbeds {
		t.Errorf("expected expired message edit with cleared components and embeds, got: %+v", edited)
	}

	// 2. User 1002 clicks RanChicken again (already ran) on expired message 201 -> message is still marked expired
	client.EditedMessages = nil
	buttonReactionRanChicken(client, ev, c, "1002", "1001", "")
	if len(client.EditedMessages) != 1 {
		t.Fatalf("expected 1 edited message on repeat click of expired dialog, got %d", len(client.EditedMessages))
	}
	if !strings.Contains(client.EditedMessages[0].Content, "expired") || !client.EditedMessages[0].ClearComponents {
		t.Errorf("expected expired message edit on repeat click, got: %+v", client.EditedMessages[0])
	}

	// 3. User 1003 clicks RanCoop on expired message 201 -> run is recorded and message is marked expired
	client.EditedMessages = nil
	coopEv := dctest.ComponentButtonEventFull("100", "101", "201", "1003", "rc_#RanCoop#"+c.ContractHash)
	buttonReactionRanCoop(client, coopEv, c, "1003")

	if !slices.Contains(c.Boosters["1003"].RanChickensOn, "1001") {
		t.Fatalf("expected user 1003 to record run on 1001 via RanCoop after CR window expired")
	}
	if len(client.EditedMessages) != 1 {
		t.Fatalf("expected 1 edited message from RanCoop on expired dialog, got %d", len(client.EditedMessages))
	}
	if !strings.Contains(client.EditedMessages[0].Content, "expired") || !client.EditedMessages[0].ClearComponents || !client.EditedMessages[0].ClearEmbeds {
		t.Errorf("expected expired message edit from RanCoop, got: %+v", client.EditedMessages[0])
	}
}

func TestChickenRunAltSelection(t *testing.T) {
	client := dctest.New()
	c := &Contract{
		ContractHash: "test-cr-alt-select",
		Location: []*LocationData{
			{GuildID: "100", ChannelID: "101"},
		},
		Order: []string{"user1", "alt1", "alt2"},
		Boosters: map[string]*Booster{
			"user1": {
				UserID:     "user1",
				Nick:       "Player1",
				BoostState: BoostStateBoosted,
				Alts:       []string{"alt1", "alt2"},
			},
			"alt1": {
				UserID:        "alt1",
				Nick:          "Player1Alt1",
				BoostState:    BoostStateTokenTime,
				AltController: "user1",
			},
			"alt2": {
				UserID:        "alt2",
				Nick:          "Player1Alt2",
				BoostState:    BoostStateUnboosted,
				AltController: "user1",
			},
		},
		CRMessageIDs: make(map[string]string),
	}

	// 1. Multiple unrun accounts -> returns ephemeral prompt with status of all accounts and buttons for unrun accounts
	ok, msg, components := buttonReactionRunChickensForTarget(client, c, "user1", "")
	if ok {
		t.Fatalf("expected ok=false when prompting for alt selection")
	}
	if len(components) != 2 {
		t.Fatalf("expected 2 components (TextDisplay + ActionRow), got %d", len(components))
	}
	if _, isText := components[0].(dc.TextDisplay); !isText {
		t.Fatalf("expected dc.TextDisplay as first component, got %T", components[0])
	}
	row, isRow := components[1].(dc.ActionRow)
	if !isRow {
		t.Fatalf("expected dc.ActionRow, got %T", components[1])
	}
	if len(row.Components) != 3 {
		t.Fatalf("expected 3 buttons (main + 2 alts), got %d", len(row.Components))
	}
	for _, want := range []string{
		"**Player1**: 🚀 Boosted",
		"**Player1Alt1**:",
		"Receiving Tokens",
		"**Player1Alt2**: Unboosted",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("expected prompt to contain %q, got:\n%s", want, msg)
		}
	}

	// 2. Selecting a specific target (user1) requests chicken runs for user1
	ok, _, selComponents := buttonReactionRunChickensForTarget(client, c, "user1", "user1")
	if !ok {
		t.Fatalf("expected ok=true when selecting boosted user1")
	}
	if len(selComponents) != 0 {
		t.Fatalf("expected no components after selecting target, got %d", len(selComponents))
	}
	c.mutex.Lock()
	user1Zero := c.Boosters["user1"].RunChickensTime.IsZero()
	alt1Zero := c.Boosters["alt1"].RunChickensTime.IsZero()
	alt2Zero := c.Boosters["alt2"].RunChickensTime.IsZero()
	c.mutex.Unlock()
	if user1Zero {
		t.Fatalf("expected user1 RunChickensTime to be set")
	}
	if !alt1Zero || !alt2Zero {
		t.Fatalf("expected alt1 and alt2 RunChickensTime to remain zero")
	}

	// 3. Mark alt2 as already requested too -> only alt1 is unrun -> no prompt, picks alt1 directly
	c.mutex.Lock()
	c.Boosters["alt2"].RunChickensTime = time.Now()
	c.Boosters["alt1"].BoostState = BoostStateBoosted
	c.mutex.Unlock()
	ok, _, singleComponents := buttonReactionRunChickensForTarget(client, c, "user1", "")
	if !ok {
		t.Fatalf("expected ok=true when only a single unrun alt remains")
	}
	if len(singleComponents) != 0 {
		t.Fatalf("expected no components when only a single unrun alt remains, got %d", len(singleComponents))
	}
	c.mutex.Lock()
	alt1StillZero := c.Boosters["alt1"].RunChickensTime.IsZero()
	c.mutex.Unlock()
	if alt1StillZero {
		t.Fatalf("expected alt1 RunChickensTime to be set")
	}

	// 4. All accounts already requested -> returns already asked message
	ok, alreadyMsg, noneComponents := buttonReactionRunChickensForTarget(client, c, "user1", "")
	if ok || len(noneComponents) != 0 {
		t.Fatalf("expected ok=false and no components when all accounts already requested")
	}
	if !strings.Contains(alreadyMsg, "already asked for Chicken Runs") {
		t.Errorf("expected already asked message, got %q", alreadyMsg)
	}
}

func TestRanChickenAltSelectionAndSticky(t *testing.T) {
	client := dctest.New()
	c := &Contract{
		ContractHash: "test-ranchicken-alt-sel",
		Location: []*LocationData{
			{GuildID: "100", ChannelID: "101"},
		},
		CRMessageIDs: map[string]string{"101": "201"},
		Order:        []string{"user1", "alt1", "requester1", "requester2"},
		Boosters: map[string]*Booster{
			"user1": {
				UserID:  "user1",
				Nick:    "Player1",
				Mention: "<@user1>",
				Alts:    []string{"alt1"},
			},
			"alt1": {
				UserID:        "alt1",
				Nick:          "Player1Alt",
				Mention:       "<@alt1>",
				AltController: "user1",
				IsAlt:         true,
			},
			"requester1": {
				UserID:          "requester1",
				Nick:            "Requester1",
				Mention:         "<@requester1>",
				RunChickensTime: time.Now(),
			},
			"requester2": {
				UserID:          "requester2",
				Nick:            "Requester2",
				Mention:         "<@requester2>",
				RunChickensTime: time.Now(),
			},
		},
	}

	// 1. Clicking RanChicken with an alt sends an ephemeral prompt with account buttons + Run for All + Run All Sticky
	ev := dctest.ComponentButtonEventFull("100", "101", "201", "1001", "rc_#RanChicken#requester1#"+c.ContractHash)
	buttonReactionRanChicken(client, ev, c, "user1", "requester1", "")

	if slices.Contains(c.Boosters["user1"].RanChickensOn, "requester1") || slices.Contains(c.Boosters["alt1"].RanChickensOn, "requester1") {
		t.Fatalf("expected neither user1 nor alt1 to be marked yet when ephemeral prompt is shown")
	}

	// Verify prompt builder directly as well
	prompt, components := buildRanChickenAltSelectionPrompt(c, "requester1", []string{"user1", "alt1"})
	if !strings.Contains(prompt, "Requester1") {
		t.Errorf("expected prompt to mention Requester1, got %q", prompt)
	}
	if len(components) != 3 {
		t.Fatalf("expected 3 layout components (text + account row + all/sticky row), got %d", len(components))
	}
	acctRow, ok := components[1].(dc.ActionRow)
	if !ok || len(acctRow.Components) != 2 {
		t.Fatalf("expected 2 account buttons, got %#v", components[1])
	}
	actionRow, ok := components[2].(dc.ActionRow)
	if !ok || len(actionRow.Components) != 2 {
		t.Fatalf("expected 2 action buttons (Run for All, Run All Sticky), got %#v", components[2])
	}
	if btn, ok := actionRow.Components[0].(dc.Button); !ok || btn.Label != "Run for All" {
		t.Errorf("expected first action button to be 'Run for All', got %#v", actionRow.Components[0])
	}
	if btn, ok := actionRow.Components[1].(dc.Button); !ok || btn.Label != "Run All Sticky" {
		t.Errorf("expected second action button to be 'Run All Sticky', got %#v", actionRow.Components[1])
	}

	// 2. Selecting a specific account (alt1) marks only alt1
	evAlt := dctest.ComponentButtonEventFull("100", "101", "201", "1001", "rc_#RanChicken#requester1#alt1#"+c.ContractHash)
	buttonReactionRanChicken(client, evAlt, c, "user1", "requester1", "alt1")
	if !slices.Contains(c.Boosters["alt1"].RanChickensOn, "requester1") {
		t.Fatalf("expected alt1 to have requester1 in RanChickensOn")
	}
	if slices.Contains(c.Boosters["user1"].RanChickensOn, "requester1") {
		t.Fatalf("expected user1 NOT to have requester1 in RanChickensOn after selecting alt1")
	}

	// 3. Clicking RanChicken again when only user1 is left marks user1 directly without prompt
	buttonReactionRanChicken(client, ev, c, "user1", "requester1", "")
	if !slices.Contains(c.Boosters["user1"].RanChickensOn, "requester1") {
		t.Fatalf("expected user1 to be marked directly when only 1 unrun account remains")
	}

	// 4. Selecting "Run All Sticky" on requester2 marks both and sets RanChickensAllSticky
	evSticky := dctest.ComponentButtonEventFull("100", "101", "201", "1001", "rc_#RanChicken#requester2#sticky#"+c.ContractHash)
	buttonReactionRanChicken(client, evSticky, c, "user1", "requester2", "sticky")
	if !slices.Contains(c.Boosters["user1"].RanChickensOn, "requester2") || !slices.Contains(c.Boosters["alt1"].RanChickensOn, "requester2") {
		t.Fatalf("expected both user1 and alt1 to be marked for requester2")
	}
	if !c.Boosters["user1"].RanChickensAllSticky || !c.Boosters["alt1"].RanChickensAllSticky {
		t.Fatalf("expected RanChickensAllSticky to be true for both user1 and alt1")
	}

	// 5. Subsequent RanChicken click with sticky enabled skips ephemeral and marks both
	c.Boosters["requester3"] = &Booster{
		UserID:          "requester3",
		Nick:            "Requester3",
		Mention:         "<@requester3>",
		RunChickensTime: time.Now(),
	}
	c.Order = append(c.Order, "requester3")
	ev3 := dctest.ComponentButtonEventFull("100", "101", "201", "1001", "rc_#RanChicken#requester3#"+c.ContractHash)
	buttonReactionRanChicken(client, ev3, c, "user1", "requester3", "")
	if !slices.Contains(c.Boosters["user1"].RanChickensOn, "requester3") || !slices.Contains(c.Boosters["alt1"].RanChickensOn, "requester3") {
		t.Fatalf("expected sticky mode to mark both user1 and alt1 for requester3 without prompt")
	}
}

func TestBuildCRMessageNormalizesPUAEmoji(t *testing.T) {
	reqID := "test-cr-pua-user1"
	otherID := "test-cr-pua-user2"
	farmerstate.SetMiscSettingString(reqID, "ei_ign", "\ue10c")
	defer farmerstate.SetMiscSettingString(reqID, "ei_ign", "")

	c := &Contract{
		ContractHash: "cr-pua-test",
		PlayStyle:    ContractPlaystyleLeaderboard,
		Order:        []string{reqID, otherID},
		Boosters: map[string]*Booster{
			reqID: {
				UserID:          reqID,
				Nick:            "FallbackNick",
				Mention:         "<@test-cr-pua-user1>",
				RunChickensTime: time.Now(),
			},
			otherID: {
				UserID:   otherID,
				UserName: "other",
				Nick:     "OtherPlayer",
				Mention:  "<@test-cr-pua-user2>",
			},
		},
	}

	msg, _ := buildCRMessage(c, "")
	if !strings.Contains(msg.Content, "**👽**") {
		t.Errorf("expected normalized emoji in header, got: %s", msg.Content)
	}
	if len(msg.Embeds) != 1 || !strings.Contains(msg.Embeds[0].Description, "**👽 (0/1)**") {
		t.Errorf("expected normalized emoji in embed description, got: %+v", msg.Embeds)
	}
	if strings.Contains(msg.Content, "\ue10c") || strings.Contains(msg.Embeds[0].Description, "\ue10c") {
		t.Errorf("did not expect raw PUA rune in CR message")
	}

	if compText := formatCompletedCRRequestersText(c, []string{reqID}); !strings.Contains(compText, "**👽**") {
		t.Errorf("expected normalized emoji in completed text, got: %s", compText)
	}

	c.Boosters[otherID].RanChickensOn = []string{reqID}
	doneMsg, _ := buildCRMessage(c, "")
	if len(doneMsg.Embeds) != 1 || !strings.Contains(doneMsg.Embeds[0].Description, "**👽**") {
		t.Errorf("expected normalized emoji in collapsed completion embed, got: %+v", doneMsg.Embeds)
	}
}

func TestChickenRunV1PerPlayerMentionHighlights(t *testing.T) {
	client := dctest.New()
	c := &Contract{
		ContractHash:  "cr-v1-highlight-test",
		PlayStyle:     ContractPlaystyleFastrun,
		CRNoticeCount: 2,
		Location: []*LocationData{
			{GuildID: "100", ChannelID: "101", RoleMention: "<@&999>"},
		},
		CRMessageIDs: map[string]string{"101": "201"},
		Order:        []string{"1001", "1002", "alt1002", "1003"},
		Boosters: map[string]*Booster{
			"1001": {
				UserID:          "1001",
				UserName:        "player1",
				Nick:            "Player1",
				Mention:         "<@1001>",
				RunChickensTime: time.Now(),
			},
			"1002": {
				UserID:   "1002",
				UserName: "player2",
				Nick:     "Player2",
				Mention:  "<@1002>",
				Alts:     []string{"alt1002"},
			},
			"alt1002": {
				UserID:        "alt1002",
				Nick:          "Player2Alt",
				Mention:       "Player2Alt",
				AltController: "1002",
				IsAlt:         true,
			},
			"1003": {
				UserID:   "1003",
				UserName: "player3",
				Nick:     "Player3",
				Mention:  "<@1003>",
			},
		},
	}

	// 1. Initial V1 message includes Waiting mentions in Content for Fastrun/Leaderboard
	msg, allowed := buildCRMessage(c, "<@&999>")
	if !strings.Contains(msg.Content, "\n-# Waiting: <@1002> <@1003>\n") {
		t.Fatalf("expected Content to list waiting mentions <@1002> and <@1003>, got:\n%s", msg.Content)
	}
	if !slices.Equal(allowed, []string{"1002", "1003"}) {
		t.Fatalf("expected allowedMentions [1002 1003], got %v", allowed)
	}

	// 2. Player 1002 runs ONLY their main account (alt1002 still unrun) -> 1002 keeps highlight via alt controller
	evMainOnly := dctest.ComponentButtonEventFull("100", "101", "201", "1002", "rc_#RanChicken#1001#1002#"+c.ContractHash)
	buttonReactionRanChicken(client, evMainOnly, c, "1002", "1001", "1002")

	if len(client.EditedMessages) != 1 {
		t.Fatalf("expected 1 edited message, got %d", len(client.EditedMessages))
	}
	editAfterMain := client.EditedMessages[0]
	if !strings.Contains(editAfterMain.Content, "-# Waiting: <@1002> <@1003>") {
		t.Errorf("expected <@1002> to remain in Content while alt1002 still needs to run, got:\n%s", editAfterMain.Content)
	}
	if editAfterMain.AllowedMentions == nil || !slices.Equal(editAfterMain.AllowedMentions.Users, []string{"1002", "1003"}) {
		t.Errorf("expected AllowedMentions.Users [1002 1003], got %+v", editAfterMain.AllowedMentions)
	}
	if len(editAfterMain.AllowedMentions.Roles) != 0 || len(editAfterMain.AllowedMentions.Parse) != 0 {
		t.Errorf("expected role mentions and parse removed on edit, got %+v", editAfterMain.AllowedMentions)
	}

	// 3. Player 1002 now marks alt1002 -> <@1002> is removed from Content and AllowedMentions, <@1003> remains highlighted
	client.EditedMessages = nil
	evSecond := dctest.ComponentButtonEventFull("100", "101", "201", "1002", "rc_#RanChicken#1001#"+c.ContractHash)
	buttonReactionRanChicken(client, evSecond, c, "1002", "1001", "")

	if len(client.EditedMessages) != 1 {
		t.Fatalf("expected 1 edited message after alt run, got %d", len(client.EditedMessages))
	}
	editAfterAlt := client.EditedMessages[0]
	if strings.Contains(editAfterAlt.Content, "<@1002>") {
		t.Errorf("expected <@1002> to be removed from Content once all accounts ran, got:\n%s", editAfterAlt.Content)
	}
	if !strings.Contains(editAfterAlt.Content, "-# Waiting: <@1003>") {
		t.Errorf("expected <@1003> to remain in Content, got:\n%s", editAfterAlt.Content)
	}
	if editAfterAlt.AllowedMentions == nil || !slices.Equal(editAfterAlt.AllowedMentions.Users, []string{"1003"}) {
		t.Errorf("expected AllowedMentions.Users [1003], got %+v", editAfterAlt.AllowedMentions)
	}

	// 4. Chill / ACO playstyles must NOT list missing players in Content
	c.PlayStyle = ContractPlaystyleChill
	chillMsg, _ := buildCRMessage(c, "<@&999>")
	if strings.Contains(chillMsg.Content, "Waiting:") {
		t.Errorf("expected Chill playstyle Content NOT to include Waiting mentions, got:\n%s", chillMsg.Content)
	}
	c.PlayStyle = ContractPlaystyleACOCooperative
	acoMsg, _ := buildCRMessage(c, "<@&999>")
	if strings.Contains(acoMsg.Content, "Waiting:") {
		t.Errorf("expected ACO playstyle Content NOT to include Waiting mentions, got:\n%s", acoMsg.Content)
	}

	// 5. >= 11 remaining players in Leaderboard/Fastrun omits Waiting line from Content
	c.PlayStyle = ContractPlaystyleLeaderboard
	for idx := 4; idx <= 14; idx++ {
		uid := fmt.Sprintf("10%02d", idx)
		c.Order = append(c.Order, uid)
		c.Boosters[uid] = &Booster{
			UserID:   uid,
			UserName: fmt.Sprintf("player%d", idx),
			Nick:     fmt.Sprintf("Player%d", idx),
			Mention:  fmt.Sprintf("<@%s>", uid),
		}
	}
	largeMsg, largeAllowed := buildCRMessage(c, "<@&999>")
	if len(largeAllowed) < 11 {
		t.Fatalf("expected >= 11 allowed mentions in large coop test, got %d", len(largeAllowed))
	}
	if strings.Contains(largeMsg.Content, "Waiting:") {
		t.Errorf("expected >= 11 remaining runners to omit Waiting line from Content, got:\n%s", largeMsg.Content)
	}
}
