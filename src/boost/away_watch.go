package boost

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

const (
	defaultAwayWatchThreshold    = 5 * time.Minute
	defaultAwayWatchPollInterval = 2*time.Minute + 30*time.Second
	defaultAwayWatchErrorBackoff = 5 * time.Minute

	awayWatchEnabledDescription = "💤 **Away Watch (5m) enabled**\n" +
		"- Starts automatically once the first coop status API response is received after boosting begins.\n" +
		"- Monitors for runners away for more than **5 minutes** and sends them a watch DM with a **Dismiss** button (once per away episode, resetting when they check back in).\n" +
		"- Polls every **2m30s** only when no other coop status call (such as chicken run or boost verification checks) has refreshed the data.\n" +
		"- Stops automatically when the last player indicates they are boosting, or anytime you disable it in `/contract-settings`."
)

type awayWatchState struct {
	timer      *time.Timer
	armed      bool
	pingedAway map[string]bool
}

var (
	awayWatchMu            sync.Mutex
	awayWatches            = make(map[string]*awayWatchState)
	awayWatchSeenCoop      = make(map[string]bool)
	awayWatchThreshold     = defaultAwayWatchThreshold
	awayWatchPollInterval  = defaultAwayWatchPollInterval
	awayWatchErrorBackoff  = defaultAwayWatchErrorBackoff
	awayWatchNow           = time.Now
	fetchCoopStatusForAway = func(contractID, coopID, eeidOverride string) (*ei.ContractCoopStatusResponse, error) {
		coopStatus, _, _, err := ei.GetCoopStatusUncached(contractID, coopID, eeidOverride)
		return coopStatus, err
	}
)

// isAwayWatchBoostingState reports whether the contract is currently in an active boosting state.
func isAwayWatchBoostingState(state int) bool {
	return state == ContractStateFastrun || state == ContractStateBanker
}

// allContractBoostersBoosted reports whether all boosters in contract.Order have already boosted.
func allContractBoostersBoostedLocked(contract *Contract) bool {
	if contract == nil || len(contract.Order) == 0 {
		return false
	}
	for _, id := range contract.Order {
		b := contract.Boosters[id]
		if b == nil || b.BoostState != BoostStateBoosted {
			return false
		}
	}
	return true
}

// isAwayWatchEligible reports whether away watching should be active for contract.
func isAwayWatchEligible(contract *Contract) bool {
	if contract == nil {
		return false
	}
	contract.mutex.Lock()
	defer contract.mutex.Unlock()
	if contract.PlayStyle != ContractPlaystyleLeaderboard {
		return false
	}
	if contract.Style&ContractFlagAwayWatch == 0 {
		return false
	}
	if !isAwayWatchBoostingState(contract.State) {
		return false
	}
	if allContractBoostersBoostedLocked(contract) {
		return false
	}
	return true
}

// LoadAwayWatches restores away-watch timers for eligible active contracts on bot startup.
func LoadAwayWatches(client dc.Client) {
	setActiveBoostClient(client)

	var eligible []*Contract
	ContractsMutex.RLock()
	for _, c := range Contracts {
		if c != nil && isAwayWatchEligible(c) {
			eligible = append(eligible, c)
		}
	}
	ContractsMutex.RUnlock()

	for _, c := range eligible {
		scheduleAwayWatchTimer(c.ContractHash, awayWatchPollInterval)
	}
}

// stopAwayWatch cancels any active away-watch timer and clears all away-watch state for a contract.
func stopAwayWatch(contractHash string) {
	if contractHash == "" {
		return
	}
	awayWatchMu.Lock()
	if state, ok := awayWatches[contractHash]; ok {
		if state.timer != nil {
			state.timer.Stop()
		}
		delete(awayWatches, contractHash)
	}
	delete(awayWatchSeenCoop, contractHash)
	awayWatchMu.Unlock()
}

// disableAwayWatch cancels any active away-watch timer when the feature is toggled off mid-contract,
// while preserving whether a coop_status response has already been seen in case it is re-enabled.
func disableAwayWatch(contractHash string) {
	if contractHash == "" {
		return
	}
	awayWatchMu.Lock()
	if state, ok := awayWatches[contractHash]; ok {
		if state.timer != nil {
			state.timer.Stop()
		}
		delete(awayWatches, contractHash)
	}
	awayWatchMu.Unlock()
}

// syncAwayWatchSetting reconciles the away watch with the contract's current settings (e.g. mid-contract toggle).
func syncAwayWatchSetting(client dc.Client, contract *Contract) {
	if client != nil {
		setActiveBoostClient(client)
	}
	if contract == nil {
		return
	}
	if !isAwayWatchEligible(contract) {
		disableAwayWatch(contract.ContractHash)
		return
	}

	awayWatchMu.Lock()
	seen := awayWatchSeenCoop[contract.ContractHash]
	_, alreadyRunning := awayWatches[contract.ContractHash]
	awayWatchMu.Unlock()

	if seen && !alreadyRunning {
		scheduleAwayWatchTimer(contract.ContractHash, awayWatchPollInterval)
	}
}

func scheduleAwayWatchTimer(contractHash string, delay time.Duration) {
	if contractHash == "" {
		return
	}
	if delay <= 0 {
		delay = time.Second
	}
	awayWatchMu.Lock()
	state, ok := awayWatches[contractHash]
	if !ok {
		state = &awayWatchState{
			pingedAway: make(map[string]bool),
		}
		awayWatches[contractHash] = state
	}
	state.armed = true
	if state.timer != nil {
		state.timer.Stop()
	}
	state.timer = time.AfterFunc(delay, func() {
		pollAwayWatch(contractHash)
	})
	awayWatchMu.Unlock()
}

func isAwayWatchCoopCompleted(coopStatus *ei.ContractCoopStatusResponse) bool {
	if coopStatus == nil {
		return false
	}
	return coopStatus.GetAllGoalsAchieved() ||
		coopStatus.GetSecondsSinceAllGoalsAchieved() > 0 ||
		coopStatus.GetSecondsRemaining() <= 0
}

func awayWatchOfflineSeconds(fi *ei.PlayerFarmInfo, now time.Time) (float64, bool) {
	if fi == nil || fi.Timestamp == nil {
		return 0, false
	}
	ts := fi.GetTimestamp()
	if ts < 0 {
		return -ts, true
	}
	if ts > 1_000_000_000 {
		return max(0, now.Sub(time.Unix(int64(ts), 0)).Seconds()), true
	}
	return 0, true
}

func awayWatchContributorKey(contrib *ei.ContractCoopStatusResponse_ContributionInfo) string {
	if uuid := strings.ToLower(strings.TrimSpace(contrib.GetUuid())); uuid != "" {
		return "uuid:" + uuid
	}
	if uid := strings.ToLower(strings.TrimSpace(contrib.GetUserId())); uid != "" {
		return "uid:" + uid
	}
	return "name:" + strings.ToLower(strings.TrimSpace(contrib.GetUserName()))
}

func formatAwayDuration(offlineSec float64) string {
	totalMin := int(offlineSec / 60)
	if totalMin < 60 {
		return fmt.Sprintf("%dm", totalMin)
	}
	hours := totalMin / 60
	mins := totalMin % 60
	if mins == 0 {
		return fmt.Sprintf("%dh", hours)
	}
	return fmt.Sprintf("%dh %dm", hours, mins)
}

type awayPlayerAlert struct {
	notifyUserID string
	altName      string
	duration     string
}

func awayWatchDismissComponents() []dc.LayoutComponent {
	return []dc.LayoutComponent{
		dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.Button{
					Label:    "Dismiss",
					Style:    dc.ButtonDanger,
					CustomID: "watch-dismiss",
				},
			},
		},
	}
}

func sendAwayWatchNotificationDM(client dc.Client, notifyUserID, fallbackChannelID, msgContent string) error {
	components := awayWatchDismissComponents()
	if ch, err := client.CreateUserChannel(notifyUserID); err == nil && ch != nil {
		if _, err := client.SendMessage(ch.ID, dc.Message{
			Content:      msgContent,
			ComponentsV1: true,
			Components:   components,
		}); err == nil {
			return nil
		}
	}
	if fallbackChannelID != "" {
		if _, err := client.SendMessage(fallbackChannelID, dc.Message{
			Content:      fmt.Sprintf("<@%s> %s", notifyUserID, msgContent),
			ComponentsV1: true,
			Components:   components,
		}); err != nil {
			return err
		}
	}
	return nil
}

// handleAwayWatchFromCoopStatus processes any incoming coop_status response for a contract.
// It arms the away watch on the first response, checks for players away >5m, pings newly
// away players once per away episode, and pushes out the fallback poll timer by 2m30s.
func handleAwayWatchFromCoopStatus(contract *Contract, coopStatus *ei.ContractCoopStatusResponse) {
	if contract == nil || coopStatus == nil || coopStatus.GetResponseStatus() != ei.ContractCoopStatusResponse_NO_ERROR {
		return
	}

	contract.mutex.Lock()
	inBoostingState := isAwayWatchBoostingState(contract.State) && !allContractBoostersBoostedLocked(contract)
	contractHash := contract.ContractHash
	contract.mutex.Unlock()

	if inBoostingState && contractHash != "" {
		awayWatchMu.Lock()
		awayWatchSeenCoop[contractHash] = true
		awayWatchMu.Unlock()
	}

	if !isAwayWatchEligible(contract) {
		if !inBoostingState {
			stopAwayWatch(contractHash)
		} else {
			disableAwayWatch(contractHash)
		}
		return
	}

	if isAwayWatchCoopCompleted(coopStatus) {
		stopAwayWatch(contractHash)
		return
	}

	now := awayWatchNow()
	thresholdSec := awayWatchThreshold.Seconds()

	type contributorEval struct {
		key        string
		rawName    string
		normName   string
		offlineSec float64
	}

	var evals []contributorEval
	for _, contrib := range coopStatus.GetContributors() {
		if contrib == nil || contrib.GetUserName() == "[departed]" || contrib.GetFinalized() {
			continue
		}
		offlineSec, ok := awayWatchOfflineSeconds(contrib.GetFarmInfo(), now)
		if !ok {
			continue
		}
		rawName := strings.TrimSpace(contrib.GetUserName())
		normName := strings.TrimSpace(ei.NormalizePlayerNameForDisplay(rawName))
		evals = append(evals, contributorEval{
			key:        awayWatchContributorKey(contrib),
			rawName:    rawName,
			normName:   normName,
			offlineSec: offlineSec,
		})
	}

	// Update per-episode ping state and collect newly away contributors.
	var newlyAway []contributorEval
	awayWatchMu.Lock()
	state, ok := awayWatches[contractHash]
	if !ok {
		state = &awayWatchState{
			pingedAway: make(map[string]bool),
		}
		awayWatches[contractHash] = state
	}
	state.armed = true
	for _, ev := range evals {
		if ev.offlineSec > thresholdSec {
			if !state.pingedAway[ev.key] {
				state.pingedAway[ev.key] = true
				newlyAway = append(newlyAway, ev)
			}
		} else {
			delete(state.pingedAway, ev.key)
		}
	}
	awayWatchMu.Unlock()

	// Push out the fallback poll timer since we just got a fresh coop_status response.
	scheduleAwayWatchTimer(contractHash, awayWatchPollInterval)

	if len(newlyAway) == 0 {
		return
	}

	// Resolve Discord recipients for newly away contributors.
	var alerts []awayPlayerAlert
	var guildID, channelID, contractID, coopID string
	contract.mutex.Lock()
	contractID = contract.ContractID
	coopID = contract.CoopID
	if len(contract.Location) > 0 && contract.Location[0] != nil {
		guildID = contract.Location[0].GuildID
		channelID = contract.Location[0].ChannelID
	}
	matchedBoosters := make(map[string]bool, len(contract.Boosters))
	for _, ev := range newlyAway {
		matchedUID := matchContributorToBoosterLocked(contract, ev.rawName, ev.normName, matchedBoosters)
		if matchedUID == "" {
			continue
		}
		matchedBoosters[matchedUID] = true
		b := contract.Boosters[matchedUID]
		if b == nil {
			continue
		}
		notifyUserID := b.UserID
		altName := ""
		if b.AltController != "" {
			notifyUserID = b.AltController
			altName = b.DisplayName()
			if altName == "" {
				altName = ev.normName
			}
		}
		if notifyUserID == "" {
			continue
		}
		alerts = append(alerts, awayPlayerAlert{
			notifyUserID: notifyUserID,
			altName:      altName,
			duration:     formatAwayDuration(ev.offlineSec),
		})
	}
	contract.mutex.Unlock()

	if len(alerts) == 0 {
		return
	}

	client := getActiveBoostClient()
	if client == nil {
		return
	}

	channelRef := ""
	if guildID != "" && channelID != "" {
		channelRef = fmt.Sprintf(" in https://discord.com/channels/%s/%s", guildID, channelID)
	} else if channelID != "" {
		channelRef = fmt.Sprintf(" in <#%s>", channelID)
	}

	for _, a := range alerts {
		var msg string
		if a.altName != "" {
			msg = fmt.Sprintf("💤 Your alt **%s** has been away for **%s** in contract **%s/%s**%s.",
				a.altName, a.duration, contractID, coopID, channelRef)
		} else {
			msg = fmt.Sprintf("💤 You have been away for **%s** in contract **%s/%s**%s.",
				a.duration, contractID, coopID, channelRef)
		}
		if err := sendAwayWatchNotificationDM(client, a.notifyUserID, channelID, msg); err != nil {
			log.Printf("away watch: failed to send away DM for contract %s: %v", contractHash, err)
		}
	}
}

func matchContributorToBoosterLocked(contract *Contract, rawName, normName string, matchedBoosters map[string]bool) string {
	if rawName != "" {
		if discordID, err := farmerstate.GetDiscordUserIDFromEiIgn(rawName); err == nil && discordID != "" {
			if _, ok := contract.Boosters[discordID]; ok && !matchedBoosters[discordID] {
				return discordID
			}
		}
		if discordID, err := farmerstate.GetDiscordUserIDFromEggIncName(rawName); err == nil && discordID != "" {
			if _, ok := contract.Boosters[discordID]; ok && !matchedBoosters[discordID] {
				return discordID
			}
		}
	}
	for uid, b := range contract.Boosters {
		if b == nil || matchedBoosters[uid] {
			continue
		}
		ign := strings.TrimSpace(farmerstate.GetMiscSettingString(uid, "ei_ign"))
		if (ign != "" && (strings.EqualFold(ign, rawName) || strings.EqualFold(ign, normName))) ||
			strings.EqualFold(strings.TrimSpace(b.Name), rawName) ||
			strings.EqualFold(strings.TrimSpace(b.Nick), rawName) ||
			strings.EqualFold(strings.TrimSpace(b.UserName), rawName) ||
			strings.EqualFold(strings.TrimSpace(b.Name), normName) ||
			strings.EqualFold(strings.TrimSpace(b.Nick), normName) ||
			strings.EqualFold(uid, rawName) {
			return uid
		}
	}
	return ""
}

func pollAwayWatch(contractHash string) {
	contract := FindContractByHash(contractHash)
	if !isAwayWatchEligible(contract) {
		stopAwayWatch(contractHash)
		return
	}

	eeidOverride := ""
	contract.mutex.Lock()
	for uid := range contract.Boosters {
		if id := farmerstate.GetMiscSettingString(uid, "encrypted_ei_id"); id != "" {
			eeidOverride = id
			break
		}
	}
	if eeidOverride == "" {
		for _, cid := range contract.CreatorID {
			if id := farmerstate.GetMiscSettingString(cid, "encrypted_ei_id"); id != "" {
				eeidOverride = id
				break
			}
		}
	}
	contractID := contract.ContractID
	coopID := contract.CoopID
	contract.mutex.Unlock()

	if contractID == "" || coopID == "" {
		stopAwayWatch(contractHash)
		return
	}

	coopStatus, err := fetchCoopStatusForAway(contractID, coopID, eeidOverride)
	if err != nil || coopStatus == nil {
		if err != nil {
			log.Printf("away watch: coop_status poll error for contract %s: %v", contractHash, err)
		}
		if isAwayWatchEligible(contract) {
			scheduleAwayWatchTimer(contractHash, awayWatchErrorBackoff)
		}
		return
	}

	if coopStatus.GetResponseStatus() != ei.ContractCoopStatusResponse_NO_ERROR {
		switch coopStatus.GetResponseStatus() {
		case ei.ContractCoopStatusResponse_COOP_NOT_FOUND, ei.ContractCoopStatusResponse_CONTRACT_NOT_FOUND:
			stopAwayWatch(contractHash)
		default:
			if isAwayWatchEligible(contract) {
				scheduleAwayWatchTimer(contractHash, awayWatchErrorBackoff)
			}
		}
		return
	}

	// Process the response (idempotent if ei.OnCoopStatusCallback already fired).
	handleAwayWatchFromCoopStatus(contract, coopStatus)
}
