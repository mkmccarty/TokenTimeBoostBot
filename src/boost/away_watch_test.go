package boost

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

func hasSelectOptionValue(components []dc.LayoutComponent, customIDPrefix, targetValue string) bool {
	for _, row := range components {
		ar, ok := row.(dc.ActionRow)
		if !ok {
			continue
		}
		for _, comp := range ar.Components {
			sm, ok := comp.(dc.SelectMenu)
			if !ok || !strings.HasPrefix(sm.CustomID, customIDPrefix) {
				continue
			}
			for _, opt := range sm.Options {
				if opt.Value == targetValue {
					return true
				}
			}
		}
	}
	return false
}

func isAwayWatchActive(contractHash string) bool {
	awayWatchMu.Lock()
	defer awayWatchMu.Unlock()
	state, ok := awayWatches[contractHash]
	return ok && state != nil && state.armed && state.timer != nil
}

func makeAwayCoopStatus(contribs []*ei.ContractCoopStatusResponse_ContributionInfo, allGoals bool) *ei.ContractCoopStatusResponse {
	status := ei.ContractCoopStatusResponse_NO_ERROR
	secRem := 3600.0
	return &ei.ContractCoopStatusResponse{
		ResponseStatus:   &status,
		Contributors:     contribs,
		SecondsRemaining: &secRem,
		AllGoalsAchieved: &allGoals,
	}
}

func makeAwayContrib(uuid, name string, ts float64) *ei.ContractCoopStatusResponse_ContributionInfo {
	return &ei.ContractCoopStatusResponse_ContributionInfo{
		Uuid:     &uuid,
		UserName: &name,
		FarmInfo: &ei.PlayerFarmInfo{
			Timestamp: &ts,
		},
	}
}

func TestAwayWatchContractSettingsGatingAndToggle(t *testing.T) {
	client := newTestClient()
	hashLB := "away-settings-lb"
	hashChill := "away-settings-chill"

	lbContract := &Contract{
		ContractHash: hashLB,
		ContractID:   "test-contract",
		CoopID:       "coop-lb",
		PlayStyle:    ContractPlaystyleLeaderboard,
		Style:        ContractFlagFastrun,
		State:        ContractStateFastrun,
		Order:        []string{"userA"},
		Boosters: map[string]*Booster{
			"userA": {UserID: "userA", Name: "PlayerA", Mention: "<@userA>", BoostState: BoostStateTokenTime},
		},
		Location: []*LocationData{{GuildID: "guild-1", ChannelID: "chan-1"}},
	}
	chillContract := &Contract{
		ContractHash: hashChill,
		ContractID:   "test-contract",
		CoopID:       "coop-chill",
		PlayStyle:    ContractPlaystyleChill,
		Style:        ContractFlagFastrun,
		State:        ContractStateSignup,
		Location:     []*LocationData{{GuildID: "guild-1", ChannelID: "chan-2"}},
	}

	ContractsMutex.Lock()
	Contracts[hashLB] = lbContract
	Contracts[hashChill] = chillContract
	ContractsMutex.Unlock()
	defer func() {
		stopAwayWatch(hashLB)
		stopAwayWatch(hashChill)
		ContractsMutex.Lock()
		delete(Contracts, hashLB)
		delete(Contracts, hashChill)
		ContractsMutex.Unlock()
	}()

	// Disabled by default, shown only on Leaderboard contracts.
	if lbContract.Style&ContractFlagAwayWatch != 0 {
		t.Fatalf("expected ContractFlagAwayWatch to be disabled by default")
	}
	_, lbComps := getSignupContractSettings("chan-1", hashLB, true)
	if !hasSelectOptionValue(lbComps, "cs_#features#", "awaywatch") {
		t.Fatalf("expected awaywatch option in Leaderboard contract settings")
	}
	_, chillComps := getSignupContractSettings("chan-2", hashChill, true)
	if hasSelectOptionValue(chillComps, "cs_#features#", "awaywatch") {
		t.Fatalf("did not expect awaywatch option in non-Leaderboard contract settings")
	}

	// Selecting awaywatch on non-Leaderboard should NOT set the flag.
	HandleContractSettingsReactions(client, dctest.ComponentSelectEvent("cs_#features#"+hashChill, "awaywatch"))
	if chillContract.Style&ContractFlagAwayWatch != 0 {
		t.Fatalf("expected ContractFlagAwayWatch to remain unset on non-Leaderboard contract")
	}

	// Enable on Leaderboard contract -> sets flag and sends ephemeral description followup.
	enableEv := dctest.ComponentSelectEvent("cs_#features#"+hashLB, "awaywatch")
	HandleContractSettingsReactions(client, enableEv)
	if lbContract.Style&ContractFlagAwayWatch == 0 {
		t.Fatalf("expected ContractFlagAwayWatch to be set on Leaderboard contract")
	}
	foundDesc := false
	for _, f := range enableEv.Followups {
		if f.Ephemeral && strings.Contains(f.Content, "Away Watch (5m) enabled") {
			foundDesc = true
			break
		}
	}
	if !foundDesc {
		t.Fatalf("expected ephemeral Away Watch description followup, got %+v", enableEv.Followups)
	}

	// Selecting another feature while awaywatch is already enabled should not resend the description.
	alreadyEnabledEv := dctest.ComponentSelectEvent("cs_#features#"+hashLB, "boost6", "awaywatch")
	HandleContractSettingsReactions(client, alreadyEnabledEv)
	for _, f := range alreadyEnabledEv.Followups {
		if strings.Contains(f.Content, "Away Watch (5m) enabled") {
			t.Fatalf("expected no duplicate Away Watch description followup, got %+v", alreadyEnabledEv.Followups)
		}
	}

	// Simulate first coop_status response arming the watch.
	handleAwayWatchFromCoopStatus(lbContract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -60),
	}, false))
	if !isAwayWatchActive(hashLB) {
		t.Fatalf("expected away watch to be active after first coop_status")
	}

	// Mid-contract toggle OFF should immediately stop the timer.
	HandleContractSettingsReactions(client, dctest.ComponentSelectEvent("cs_#features#"+hashLB))
	if lbContract.Style&ContractFlagAwayWatch != 0 {
		t.Fatalf("expected ContractFlagAwayWatch to be cleared when deselected")
	}
	if isAwayWatchActive(hashLB) {
		t.Fatalf("expected away watch timer to stop when toggled off mid-contract")
	}

	// Mid-contract toggle back ON should immediately re-arm because coop_status was already seen.
	HandleContractSettingsReactions(client, dctest.ComponentSelectEvent("cs_#features#"+hashLB, "awaywatch"))
	if !isAwayWatchActive(hashLB) {
		t.Fatalf("expected away watch timer to re-arm when toggled back on mid-contract")
	}

	// Switching playstyle away from Leaderboard should clear the flag and stop the watch.
	HandleContractSettingsReactions(client, dctest.ComponentSelectEvent("cs_#play#"+hashLB, "fastrun"))
	if lbContract.Style&ContractFlagAwayWatch != 0 {
		t.Fatalf("expected ContractFlagAwayWatch to be cleared when switching off Leaderboard")
	}
	if isAwayWatchActive(hashLB) {
		t.Fatalf("expected away watch to stop when switching off Leaderboard")
	}
}

func assertHasWatchDismissButton(t *testing.T, msg dc.Message) {
	t.Helper()
	if !msg.ComponentsV1 {
		t.Errorf("expected ComponentsV1=true on away watch DM")
	}
	if len(msg.Components) != 1 {
		t.Fatalf("expected 1 action row on away watch DM, got %d", len(msg.Components))
	}
	row, ok := msg.Components[0].(dc.ActionRow)
	if !ok || len(row.Components) != 1 {
		t.Fatalf("expected ActionRow with 1 button, got %#v", msg.Components[0])
	}
	btn, ok := row.Components[0].(dc.Button)
	if !ok {
		t.Fatalf("expected dc.Button, got %T", row.Components[0])
	}
	if btn.CustomID != "watch-dismiss" || btn.Label != "Dismiss" || btn.Style != dc.ButtonDanger {
		t.Errorf("unexpected dismiss button: %+v", btn)
	}
}

func TestAwayWatchPingOncePerEpisodeAndAltMention(t *testing.T) {
	client := newTestClient()
	setActiveBoostClient(client)
	defer setActiveBoostClient(nil)

	hash := "away-episode-test"
	contract := &Contract{
		ContractHash: hash,
		ContractID:   "test-contract",
		CoopID:       "coop-away",
		PlayStyle:    ContractPlaystyleLeaderboard,
		Style:        ContractFlagFastrun | ContractFlagAwayWatch,
		State:        ContractStateFastrun,
		Order:        []string{"userA", "altB", "userC"},
		Boosters: map[string]*Booster{
			"userA": {UserID: "userA", Name: "PlayerA", Mention: "<@userA>", BoostState: BoostStateBoosted},
			"altB":  {UserID: "altB", Name: "AltFarm", Nick: "AltFarm", AltController: "userB", BoostState: BoostStateTokenTime},
			"userC": {UserID: "userC", Name: "PlayerC", Mention: "<@userC>", BoostState: BoostStateUnboosted},
		},
		Location: []*LocationData{{GuildID: "guild-1", ChannelID: "chan-away"}},
	}

	ContractsMutex.Lock()
	Contracts[hash] = contract
	ContractsMutex.Unlock()
	defer func() {
		stopAwayWatch(hash)
		ContractsMutex.Lock()
		delete(Contracts, hash)
		ContractsMutex.Unlock()
	}()

	// 1. Everyone under 5m -> no DM.
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -299),
		makeAwayContrib("u2", "AltFarm", -120),
	}, false))
	if got := len(client.SentMessages); got != 0 {
		t.Fatalf("expected 0 DMs when no player >5m away, got %d", got)
	}

	// 2. PlayerA (6m) and AltFarm (11m) cross 5m -> 2 DMs (to userA and alt controller userB), each with Dismiss button.
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -360),
		makeAwayContrib("u2", "AltFarm", -660),
	}, false))
	msgs := client.SentMessages
	if len(msgs) != 2 {
		t.Fatalf("expected 2 away DMs (userA and alt controller userB), got %d", len(msgs))
	}
	assertHasWatchDismissButton(t, msgs[0])
	assertHasWatchDismissButton(t, msgs[1])
	if !strings.Contains(msgs[0].Content, "away for **6m**") || !strings.Contains(msgs[0].Content, "https://discord.com/channels/guild-1/chan-away") {
		t.Errorf("unexpected PlayerA away DM content: %s", msgs[0].Content)
	}
	if !strings.Contains(msgs[1].Content, "Your alt **AltFarm**") || !strings.Contains(msgs[1].Content, "away for **11m**") || !strings.Contains(msgs[1].Content, "https://discord.com/channels/guild-1/chan-away") {
		t.Errorf("unexpected AltFarm away DM content: %s", msgs[1].Content)
	}

	// 3. Still away on next poll -> no repeat DM.
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -500),
		makeAwayContrib("u2", "AltFarm", -800),
	}, false))
	if got := len(client.SentMessages); got != 2 {
		t.Fatalf("expected no repeat DM during same away episode, got %d messages", got)
	}

	// 4. PlayerA checks in (<=5m), AltFarm still away -> no DM, but PlayerA's episode resets.
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -30),
		makeAwayContrib("u2", "AltFarm", -900),
	}, false))
	if got := len(client.SentMessages); got != 2 {
		t.Fatalf("expected no DM when PlayerA checks in, got %d messages", got)
	}

	// 5. PlayerA goes away >5m again -> DM'd once for the new episode; AltFarm still suppressed.
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -330),
		makeAwayContrib("u2", "AltFarm", -1050),
	}, false))
	msgs = client.SentMessages
	if len(msgs) != 3 {
		t.Fatalf("expected 3rd DM for PlayerA's new away episode, got %d messages", len(msgs))
	}
	assertHasWatchDismissButton(t, msgs[2])
	if !strings.Contains(msgs[2].Content, "You have been away for **5m**") {
		t.Errorf("expected PlayerA new episode DM, got: %s", msgs[2].Content)
	}

	// 6. Last player boosts -> contract transitions to ContractStateCompleted -> watch stops.
	changeContractState(contract, ContractStateCompleted)
	if isAwayWatchActive(hash) {
		t.Fatalf("expected away watch to stop when contract leaves boosting state")
	}
}

type syncSendClient struct {
	*dctest.FakeClient
	sentCh chan dc.Message
}

func (s *syncSendClient) SendMessage(channelID string, msg dc.Message) (*dc.MessageRef, error) {
	ref, err := s.FakeClient.SendMessage(channelID, msg)
	select {
	case s.sentCh <- msg:
	default:
	}
	return ref, err
}

func TestAwayWatchPollingAndPushOut(t *testing.T) {
	client := &syncSendClient{
		FakeClient: newTestClient(),
		sentCh:     make(chan dc.Message, 4),
	}
	setActiveBoostClient(client)
	defer setActiveBoostClient(nil)

	origInterval := awayWatchPollInterval
	origFetch := fetchCoopStatusForAway
	awayWatchPollInterval = 40 * time.Millisecond
	var pollCount atomic.Int32
	fetchCoopStatusForAway = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, error) {
		pollCount.Add(1)
		return makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
			makeAwayContrib("u1", "PlayerA", -420),
		}, false), nil
	}
	defer func() {
		awayWatchPollInterval = origInterval
		fetchCoopStatusForAway = origFetch
	}()

	hash := "away-poll-test"
	contract := &Contract{
		ContractHash: hash,
		ContractID:   "test-contract",
		CoopID:       "coop-poll",
		PlayStyle:    ContractPlaystyleLeaderboard,
		Style:        ContractFlagFastrun | ContractFlagAwayWatch,
		State:        ContractStateFastrun,
		Order:        []string{"userA"},
		Boosters: map[string]*Booster{
			"userA": {UserID: "userA", Name: "PlayerA", Mention: "<@userA>", BoostState: BoostStateTokenTime},
		},
		Location: []*LocationData{{GuildID: "guild-1", ChannelID: "chan-poll"}},
	}

	ContractsMutex.Lock()
	Contracts[hash] = contract
	ContractsMutex.Unlock()
	defer func() {
		stopAwayWatch(hash)
		ContractsMutex.Lock()
		delete(Contracts, hash)
		ContractsMutex.Unlock()
	}()

	// Arm via initial coop_status response.
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -60),
	}, false))

	// Push out the timer by sending another coop_status before the 40ms interval expires.
	time.Sleep(20 * time.Millisecond)
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -60),
	}, false))
	if pollCount.Load() != 0 {
		t.Fatalf("expected 0 fallback polls before pushed-out deadline, got %d", pollCount.Load())
	}

	// Wait for the fallback poll to fire and DM PlayerA.
	select {
	case msg := <-client.sentCh:
		assertHasWatchDismissButton(t, msg)
		if !strings.Contains(msg.Content, "You have been away for **7m**") {
			t.Fatalf("expected away DM for PlayerA, got: %s", msg.Content)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("timed out waiting for fallback poll away DM")
	}
	stopAwayWatch(hash)
	if pollCount.Load() == 0 {
		t.Fatalf("expected fallback poll to fire after interval")
	}

	// Re-arm and verify stopping when coop reports all_goals_achieved.
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -60),
	}, false))
	if !isAwayWatchActive(hash) {
		t.Fatalf("expected away watch to be active")
	}
	handleAwayWatchFromCoopStatus(contract, makeAwayCoopStatus([]*ei.ContractCoopStatusResponse_ContributionInfo{
		makeAwayContrib("u1", "PlayerA", -600),
	}, true))
	if isAwayWatchActive(hash) {
		t.Fatalf("expected away watch to stop when coop is completed")
	}
}
