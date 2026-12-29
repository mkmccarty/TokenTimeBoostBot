package boost

import (
	"fmt"
	"log"
	"math/rand"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"time"
	"uuid"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"

	"github.com/mattn/go-runewidth"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
)

// HandleContractReactions handles all the button reactions for a contract.
//
// It still takes a raw session because the boost order helpers and the boost
// list redraw are not on the facade yet.
func HandleContractReactions(client dc.Client, e *dc.ComponentEvent) {
	setActiveBoostClient(client)
	_ = e.DeferUpdate()
	callerID := e.UserID()

	// rc_Name # rc_ID # HASH
	reaction := strings.Split(e.CustomID(), "#")
	cmd := strings.ToLower(reaction[1])
	contractHash := dc.SplitContractHash(e.CustomID())

	if cmd == "dismiss" {
		_ = client.DeleteMessage(e.ChannelID(), e.MessageID())
		return
	}

	if cmd == "keep" {
		_ = e.EditResponse(dc.Message{Components: e.MessageComponentsWithoutActionRows()})
		return
	}

	contract := FindContractByHash(contractHash)
	if contract == nil {
		_ = e.Followup(dc.Message{
			Content:   "Unable to find this contract.",
			Ephemeral: true,
		})
		return
	}

	if cmd == "refresh" {
		refreshCustomBoosters(client, contract)
		msg, err := BuildBoostOrderPreviewMessage(contract)
		if err != nil {
			log.Printf("boost: failed to build boost order preview message: %v", err)
			return
		}
		if err := e.EditResponse(msg); err != nil {
			log.Printf("boost: failed to update boost order preview message: %v", err)
		}
		return
	}

	if cmd == "help" {
		_ = e.Followup(dc.Message{})
		buttonReactionHelp(client, e, contract)
		return
	}

	userID := resolveContractUserID(client, contract, callerID)

	// Restrict commands to those within the contract.
	// Only boost, swap, and crping allow contract creators/coordinators who aren't in the contract.
	if !UserInContract(contract, userID) {
		if (cmd != "boost" && cmd != "swap" && cmd != "crping") || (!creatorOfContract(client, contract, userID) && !creatorOfContract(client, contract, callerID)) {
			_ = e.Followup(dc.Message{
				Content:   "User isn't in this contract.",
				Ephemeral: true,
			})
			return
		}
	}
	// Ack the message for every other command
	if cmd != "cr" && cmd != "fire" && cmd != "boost" {
		_ = e.Followup(dc.Message{})
	}

	redraw := false

	// Check if this interaction came from an old/stale boost list message.
	// Only boost list buttons can come from a boost list message; non-list interactions
	// (such as Chicken Run messages or availability menus) must never be treated as stale boost lists.
	isStale := false
	if isBoostListButtonCommand(cmd) {
		isStale = isOldBoostListMessage(contract, e.ChannelID(), e.MessageID())
		if isStale {
			cleanupOldBoostListMessage(client, contract, e.ChannelID(), e.MessageID())
			redraw = true
		}
	}

	switch cmd {
	case "boost":
		var boostedBooster *Booster
		activeBoosterID := contract.currentBoosterID()
		effectiveUserID := resolveBoostClickUserID(contract, userID, activeBoosterID)
		isActiveBooster := activeBoosterID != "" && effectiveUserID == activeBoosterID && isAutoBoostScheduleEligible(contract)
		if isStale {
			redraw = true
		} else {
			loc := contract.findLocation(e.ChannelID())
			if loc != nil && e.MessageID() == loc.ListMsgID {
				if isActiveBooster {
					boostedBooster = contract.Boosters[activeBoosterID]
					contract.deferFirstBoostCoopStatus = true
				}
				redraw = buttonReactionBoost(client, e.GuildID(), e.ChannelID(), contract, userID)
				contract.deferFirstBoostCoopStatus = false
			}
		}
		if redraw && boostedBooster != nil && boostedBooster.BoostState == BoostStateBoosted {
			schedDisabled := farmerstate.GetMiscSettingFlag(boostedBooster.UserID, "DisableBoostSchedule")
			boostedBooster.DisableBoostSchedule = schedDisabled
			if !schedDisabled {
				sendBoostScheduleEphemeral(client, e, contract, boostedBooster)
			} else {
				_ = e.Followup(dc.Message{})
			}
			scheduleBoostVerification(contract)
		} else {
			_ = e.Followup(dc.Message{})
		}
	case "fire":
		if currentBooster := contract.currentBooster(); currentBooster != nil {
			sched := calculateBoostSchedule(contract, currentBooster, time.Now())
			scheduleMsg := formatBoostSchedule(contract, currentBooster, sched)
			_ = e.Followup(dc.Message{
				Content:   scheduleMsg,
				Ephemeral: true,
			})
		} else {
			_ = e.Followup(dc.Message{})
		}
	case "bag":
		var r bool
		_, r = buttonReactionBag(client, e.GuildID(), e.ChannelID(), contract, userID)
		if r || isStale {
			redraw = true
		}
	case "token":
		var r bool
		_, r = buttonReactionToken(client, e.GuildID(), e.ChannelID(), contract, userID, 1, "")
		if r || isStale {
			redraw = true
		}
		sendOrUpdateUserReactionSummary(e, contract, userID)
	case "2token":
		var r bool
		_, r = buttonReactionToken(client, e.GuildID(), e.ChannelID(), contract, userID, 2, "")
		if r || isStale {
			redraw = true
		}
		sendOrUpdateUserReactionSummary(e, contract, userID)
	case "swap":
		if !isStale {
			redraw = buttonReactionSwap(client, e.GuildID(), e.ChannelID(), contract, userID)
		}
	case "last":
		if !isStale {
			_, redraw = buttonReactionLast(client, e.GuildID(), e.ChannelID(), contract, userID)
		}
	case "cr":
		targetUserID := ""
		if len(reaction) >= 4 {
			targetUserID = reaction[2]
		}
		var str string
		var r bool
		var components []dc.LayoutComponent
		r, str, components = buttonReactionRunChickensForTarget(client, contract, userID, targetUserID)
		if r || isStale {
			redraw = true
		}
		if targetUserID != "" && len(components) == 0 {
			if r {
				_ = e.DeleteResponse()
			} else {
				_ = e.EditResponse(dc.Message{
					Content:    str,
					Components: []dc.LayoutComponent{},
				})
			}
		} else {
			_ = e.Followup(dc.Message{
				Content:    str,
				Components: components,
				Ephemeral:  true,
			})
		}
	case "ranchicken":
		targetUserID := ""
		if len(reaction) >= 4 {
			targetUserID = reaction[2]
		}
		action := ""
		if len(reaction) >= 5 {
			action = reaction[3]
		}
		buttonReactionRanChicken(client, e, contract, userID, targetUserID, action)
	case "rancoop":
		buttonReactionRanCoop(client, e, contract, userID)
	case "crping":
		buttonReactionCRPing(client, e, contract, userID)
	case "complain":
		buttonReactionComplain(client, contract, userID)
	case "notoken":
		buttonReactionNonToken(e, contract, userID)
	case "predmenu":
		values := e.Values()
		if b := contract.Boosters[userID]; b != nil {
			_, groupIDs := contractLinkedGroup(contract, userID)
			for _, id := range groupIDs {
				if member := contract.Boosters[id]; member != nil {
					member.Availability.Contract = values
				}
			}
			saveData(contract.ContractHash)
			_ = e.EditResponse(dc.Message{
				Components: GetAvailabilityComponents(client, contract, userID),
			})
			redraw = true
		}
	case "predtime":
		values := e.Values()
		if b := contract.Boosters[userID]; b != nil {
			values = NormalizeTimeslotValues(values, b.Availability.Timeslots)
			_, groupIDs := contractLinkedGroup(contract, userID)
			for _, id := range groupIDs {
				if member := contract.Boosters[id]; member != nil {
					member.Availability.Timeslots = values
				}
			}
			saveData(contract.ContractHash)
			_ = e.EditResponse(dc.Message{
				Components: GetAvailabilityComponents(client, contract, userID),
			})
			redraw = true

		}
	}

	if redraw {
		refreshBoostListMessage(client, contract, false)
	}
}

// isBoostListButtonCommand returns true if the button command originates from the boost list message.
func isBoostListButtonCommand(cmd string) bool {
	switch cmd {
	case "boost", "token", "2token", "bag", "truck", "tango", "leg", "swap", "last", "cr", "check", "complain", "notoken":
		return true
	default:
		return false
	}
}

func buttonReactionBoost(client dc.Client, GuildID string, ChannelID string, contract *Contract, cUserID string) bool {
	// If Rocket reaction on Boost List, only that boosting user can apply a reaction
	redraw := false
	votingElection := false
	currentBoosterID := contract.currentBoosterID()
	if currentBoosterID == "" {
		return redraw
	}
	if contract.State != ContractStateFastrun {
		panic("The boost option is only available during fastrun contracts")
	}

	userID := resolveBoostClickUserID(contract, cUserID, currentBoosterID)

	if userID != currentBoosterID {
		b := contract.Boosters[currentBoosterID]
		if b == nil {
			return redraw
		}
		// TODO: This is currently not a unique list of userID's, maybe needs to be a unqiue insert,
		// but it's not a big deal in practice.
		b.VotingList = append(b.VotingList, userID)
		votesNeeded := 2
		if len(b.VotingList) >= votesNeeded {
			votingElection = true
		} else {
			redraw = true
		}
		log.Printf("Vote for %s to boost from %s - vote count %d or %d\n", b.UserID, userID, len(b.VotingList), votesNeeded)
	}

	if userID == currentBoosterID || votingElection || creatorOfContract(client, contract, cUserID) {
		_ = Boosting(client, GuildID, ChannelID)
		//scheduleCoopStatusPoll(contract)
		return true
	}
	return redraw
}

func buttonReactionToken(client dc.Client, GuildID string, ChannelID string, contract *Contract, fromUserID string, count int, alternateBooster string) (bool, bool) {
	if !UserInContract(contract, fromUserID) {
		return false, false
	}

	// See if we have a banker for this token
	bankerID := contract.Banker.CurrentBanker

	// Identify the recipient of this token
	var b *Booster
	if bankerID != "" {
		b = contract.Boosters[bankerID]
	} else if currentBoosterID := contract.currentBoosterID(); currentBoosterID != "" {
		b = contract.Boosters[currentBoosterID]
		// When not using a banker, adjust the boost countdown variable
	}
	if alternateBooster != "" {
		b = contract.Boosters[alternateBooster]
	}

	if b != nil {
		if fromUserID != b.UserID {
			// Record the Tokens as received
			tokenSerial := uuid.NewV7().String()
			now := time.Now()

			contract.mutex.Lock()
			b.TokensReceived += count
			contract.TokenLog = append(contract.TokenLog, ei.TokenUnitLog{Time: now, Quantity: count, FromUserID: fromUserID, FromNick: contract.Boosters[fromUserID].Nick, ToUserID: b.UserID, ToNick: b.Nick, Serial: tokenSerial, Boost: false})
			contract.mutex.Unlock()
			tval := bottools.GetTokenValue(time.Since(contract.StartTime).Seconds(), contract.EstimatedDuration.Seconds())
			contract.mutex.Lock()
			contract.Boosters[fromUserID].TokenValue += tval * float64(count)
			contract.Boosters[b.UserID].TokenValue -= tval * float64(count)
			contract.mutex.Unlock()
			if contract.BoostOrder == ContractOrderTVal {
				reorderBoosters(contract)
			}
			/*
				if contract.Style&ContractFlagDynamicTokens != 0 {
					// Determine the dynamic tokens
					determineDynamicTokens(contract)
				}
			*/
		} else {
			contract.mutex.Lock()
			b.TokensReceived += count
			contract.TokenLog = append(contract.TokenLog, ei.TokenUnitLog{Time: time.Now(), Quantity: count, FromUserID: fromUserID, FromNick: contract.Boosters[fromUserID].Nick, ToUserID: fromUserID, ToNick: contract.Boosters[fromUserID].Nick, Serial: uuid.NewV7().String(), Boost: false})
			contract.mutex.Unlock()
			if contract.BoostOrder == ContractOrderTVal {
				reorderBoosters(contract)
			}
		}
		if b.TokensReceived == b.TokensWanted {
			b.BoostingTokenTimestamp = time.Now()
		}

		// Only auto boost Fastrun guest farmers
		if contract.State == ContractStateFastrun &&
			b.Name == b.UserID &&
			b.TokensReceived >= b.TokensWanted &&
			b.AltController == "" {
			// Guest farmer auto boosts
			_ = Boosting(client, GuildID, ChannelID)
			return true, false
		}
		if bankerID != "" && fromUserID == bankerID {
			scheduleCoopStatusPoll(contract)
		}
		return false, true

	}
	return false, false
}

func buttonReactionLast(client dc.Client, GuildID string, ChannelID string, contract *Contract, cUserID string) (bool, bool) {
	var uid = cUserID
	// make sure uid is in the contract
	if !UserInContract(contract, uid) {
		return false, false
	}

	switch contract.Boosters[uid].BoostState {
	case BoostStateTokenTime:
		currentBoosterPosition := findNextBooster(contract)
		err := MoveBooster(client, GuildID, ChannelID, contract.CreatorID[0], uid, len(contract.Order), currentBoosterPosition == -1)
		if err == nil && currentBoosterPosition != -1 {
			_ = ChangeCurrentBooster(client, GuildID, ChannelID, contract.CreatorID[0], contract.Order[currentBoosterPosition], true)
			return true, false
		}
	case BoostStateUnboosted:
		_ = MoveBooster(client, GuildID, ChannelID, contract.CreatorID[0], uid, len(contract.Order), true)
	}

	return false, false
}

func buttonReactionSwap(client dc.Client, GuildID string, ChannelID string, contract *Contract, cUserID string) bool {
	// Reaction for current booster to change places
	currentID := contract.currentBoosterID()
	currentIdx := contract.currentBoosterOrderIndex()
	if currentID == "" || currentIdx < 0 {
		return false
	}
	_, linkedMembers := contractLinkedGroup(contract, cUserID)
	if cUserID == currentID || slices.Contains(linkedMembers, currentID) || creatorOfContract(client, contract, cUserID) {
		if (currentIdx + 1) < len(contract.Order) {
			_ = SkipBooster(client, GuildID, ChannelID, "")
			return true
		}
	}
	return false
}

func buttonReactionRunChickens(client dc.Client, contract *Contract, cUserID string) (bool, string) {
	ok, str, _ := buttonReactionRunChickensForTarget(client, contract, cUserID, "")
	return ok, str
}

func formatBoosterStatusForCR(b *Booster) string {
	var status string
	switch b.BoostState {
	case BoostStateBoosted:
		status = "🚀 Boosted"
	case BoostStateTokenTime:
		status = ei.GetBotEmojiMarkdown("token") + " Receiving Tokens"
	default:
		status = "Unboosted"
	}
	if !b.RunChickensTime.IsZero() {
		status += " " + ei.GetBotEmojiMarkdown("icon_chicken_run")
	}
	return status
}

func buildCRAltSelectionPrompt(contract *Contract, groupIDs []string, unrunIDs []string) (string, []dc.LayoutComponent) {
	var sb strings.Builder
	sb.WriteString("Select which account you are requesting chicken runs for:\n")
	for _, id := range groupIDs {
		b := contract.Boosters[id]
		if b == nil {
			continue
		}
		name := b.Nick
		if name == "" {
			name = b.Name
		}
		fmt.Fprintf(&sb, "- **%s**: %s\n", name, formatBoosterStatusForCR(b))
	}

	components := []dc.LayoutComponent{
		dc.TextDisplay{Content: sb.String()},
	}
	var currentRow []dc.InteractiveComponent
	for _, id := range unrunIDs {
		b := contract.Boosters[id]
		if b == nil {
			continue
		}
		name := b.Nick
		if name == "" {
			name = b.Name
		}
		style := dc.ButtonSecondary
		if b.BoostState == BoostStateBoosted {
			style = dc.ButtonPrimary
		}
		currentRow = append(currentRow, dc.Button{
			Label:    runewidth.Truncate(name, 80, ""),
			Style:    style,
			CustomID: fmt.Sprintf("rc_#cr#%s#%s", id, contract.ContractHash),
		})
		if len(currentRow) == 5 {
			components = append(components, dc.ActionRow{Components: currentRow})
			currentRow = nil
		}
	}
	if len(currentRow) > 0 {
		components = append(components, dc.ActionRow{Components: currentRow})
	}
	return sb.String(), components
}

func buttonReactionRunChickensForTarget(client dc.Client, contract *Contract, cUserID string, targetUserID string) (bool, string, []dc.LayoutComponent) {
	defer func() {
		if r := recover(); r != nil {
			contractHash := ""
			if contract != nil {
				contractHash = contract.ContractHash
			}
			log.Printf("panic recovered in buttonReactionRunChickens: panic=%v contractHash=%s userID=%s\n%s",
				r, contractHash, cUserID, string(debug.Stack()),
			)
		}
	}()

	if client == nil || contract == nil {
		log.Printf("buttonReactionRunChickens invalid input: clientNil=%t contractNil=%t userID=%s",
			client == nil, contract == nil, cUserID,
		)
		return false, "Unable to process chicken run request right now.", nil
	}

	userID := cUserID
	var str string

	if !UserInContract(contract, cUserID) {
		return false, "You are not in this contract.", nil
	}

	if contract.Boosters[cUserID] == nil {
		log.Printf("buttonReactionRunChickens missing booster entry for user: contractHash=%s userID=%s",
			contract.ContractHash, cUserID,
		)
		return false, "Unable to process chicken run request right now.", nil
	}

	// Indicate that a farmer is ready for chicken runs (works whether main or alt clicks)
	_, ids := contractLinkedGroup(contract, cUserID)
	if targetUserID != "" {
		if targetUserID != cUserID && !slices.Contains(ids, targetUserID) {
			return false, "Unable to process chicken run request right now.", nil
		}
		userID = targetUserID
	} else if len(ids) > 1 {
		var groupIDs []string
		var unrunIDs []string
		for _, id := range contract.Order {
			if slices.Contains(ids, id) {
				alt := contract.Boosters[id]
				if alt == nil {
					log.Printf("buttonReactionRunChickens missing alt/main booster during selection: contractHash=%s requestUserID=%s targetID=%s",
						contract.ContractHash, cUserID, id,
					)
					continue
				}
				groupIDs = append(groupIDs, id)
				if alt.RunChickensTime.IsZero() {
					unrunIDs = append(unrunIDs, id)
				}
			}
		}
		if len(unrunIDs) == 1 {
			userID = unrunIDs[0]
		} else if len(unrunIDs) > 1 {
			prompt, components := buildCRAltSelectionPrompt(contract, groupIDs, unrunIDs)
			return false, prompt, components
		}
	}

	if contract.Boosters[userID] == nil {
		log.Printf("buttonReactionRunChickens missing selected booster entry: contractHash=%s requestUserID=%s selectedUserID=%s",
			contract.ContractHash, cUserID, userID,
		)
		return false, "Unable to process chicken run request right now.", nil
	}

	if !contract.Boosters[userID].RunChickensTime.IsZero() {
		// Already asked for chicken runs
		return false, "You've already asked for Chicken Runs, if you have an alternate use `/link-alternate` to link them to your main account and then ask for chicken runs.", nil
	}

	canRequest := false
	if contract.Boosters[userID].BoostState == BoostStateBoosted || targetUserID != "" {
		canRequest = true
	} else {
		now := time.Now()
		if !contract.Boosters[userID].LastCRAttempt.IsZero() && now.Sub(contract.Boosters[userID].LastCRAttempt) < 5*time.Second {
			canRequest = true
		} else {
			contract.Boosters[userID].LastCRAttempt = now
			return false, fmt.Sprintf("You cannot request chicken runs as **%s** hasn't boosted yet. (Click the button again within 5 seconds to request anyway)", contract.Boosters[userID].Nick), nil
		}
	}

	if canRequest {
		contract.mutex.Lock()
		prevRequesters := append([]string(nil), contract.CRActiveRequesters...)
		if len(prevRequesters) == 0 {
			for _, id := range contract.Order {
				if id == userID {
					continue
				}
				if b := contract.Boosters[id]; b != nil && !b.RunChickensTime.IsZero() {
					prevRequesters = append(prevRequesters, id)
				}
			}
		}
		contract.Boosters[userID].RunChickensTime = time.Now()
		contract.mutex.Unlock()

		go func() {
			client := client
			sendSuccess := false
			completedShown := false
			var lastNewRequesters []string
			for _, location := range contract.Location {
				contract.mutex.Lock()
				pingMsg := buildCRPingHeaderMessage(contract, location.RoleMention)
				msg, _ := buildCRMessage(contract, location.RoleMention)
				existingMsgID := contract.CRMessageIDs[location.ChannelID]
				newRequesters := getActiveCRRequesters(contract)
				contract.mutex.Unlock()

				if len(msg.Components) == 0 && msg.Content == "" && len(msg.Embeds) == 0 {
					continue
				}

				// Send initial V1 header message so mobile/wearable push notifications display text.
				if pingMsg.Content != "" && !isCRCompletionMessage(msg) {
					pingMsg.AllowedMentions = &dc.AllowedMentions{
						Parse: []dc.MentionType{dc.MentionRoles, dc.MentionUsers},
					}
					if _, err := client.SendMessage(location.ChannelID, pingMsg); err != nil {
						log.Printf("Error sending CR ping header message: contractHash=%s channelID=%s userID=%s error=%v",
							contract.ContractHash, location.ChannelID, userID, err)
						continue
					}
				}

				// Immediately follow up with the V2 dialog message (only this message ID is tracked).
				msg.AllowedMentions = &dc.AllowedMentions{
					Parse: []dc.MentionType{dc.MentionRoles, dc.MentionUsers},
				}
				newMsg, err := client.SendMessage(location.ChannelID, msg)
				if err != nil {
					log.Printf("Error sending CR message: contractHash=%s channelID=%s userID=%s error=%v",
						contract.ContractHash, location.ChannelID, userID, err)
					continue
				}

				sendSuccess = true
				lastNewRequesters = newRequesters
				if isCRCompletionMessage(msg) {
					completedShown = true
				}
				setChickenRunMessageID(contract, location.ChannelID, newMsg.ID)
				contract.mutex.Lock()
				contract.CRNoticeCount++
				contract.CRActiveRequesters = newRequesters
				contract.mutex.Unlock()

				if existingMsgID != "" {
					var droppedCompleted []string
					for _, reqID := range prevRequesters {
						if !slices.Contains(newRequesters, reqID) {
							_, missing, _ := buildChickenRunLists(contract, reqID)
							if len(missing) == 0 {
								droppedCompleted = append(droppedCompleted, reqID)
							}
						}
					}

					// Replace old message with a redirect to the new V2 message
					newMsgLink := fmt.Sprintf("https://discord.com/channels/%s/%s/%s", location.GuildID, location.ChannelID, newMsg.ID)
					moveText := fmt.Sprintf("-# Chicken Run request moved: [View updated message](%s)", newMsgLink)
					var redirectMsg dc.Message
					if compText := formatCompletedCRRequestersText(contract, droppedCompleted); compText != "" {
						redirectMsg = dc.Message{
							Components: []dc.LayoutComponent{
								dc.Container{
									AccentColor: 0x00ff00,
									Components: []dc.ContainerSubComponent{
										dc.TextDisplay{Content: fmt.Sprintf("%s\n%s", compText, moveText)},
									},
								},
							},
							ClearEmbeds:     true,
							AllowedMentions: &dc.AllowedMentions{},
						}
					} else {
						redirectMsg = dc.Message{
							Components: []dc.LayoutComponent{
								dc.TextDisplay{Content: moveText},
							},
							ClearEmbeds:     true,
							AllowedMentions: &dc.AllowedMentions{},
						}
					}
					if _, err := client.EditMessage(location.ChannelID, existingMsgID, redirectMsg); err != nil {
						// Fallback in case old message was Components V1
						fallbackText := moveText
						var embeds []dc.Embed
						clearEmbeds := true
						if compText := formatCompletedCRRequestersText(contract, droppedCompleted); compText != "" {
							embeds = []dc.Embed{
								{
									Description: fmt.Sprintf("%s\n%s", compText, moveText),
									Color:       0x00ff00,
								},
							}
							clearEmbeds = false
							fallbackText = ""
						}
						if _, err2 := client.EditMessage(location.ChannelID, existingMsgID, dc.Message{
							Content:         fallbackText,
							Embeds:          embeds,
							ComponentsV1:    true,
							ClearComponents: true,
							ClearEmbeds:     clearEmbeds,
							AllowedMentions: &dc.AllowedMentions{},
						}); err2 != nil {
							log.Printf("Error editing old CR message: contractHash=%s channelID=%s messageID=%s error=%v",
								contract.ContractHash, location.ChannelID, existingMsgID, err2)
						}
					}
				}
			}

			if !sendSuccess {
				// Rollback RunChickensTime so the user isn't permanently locked out of retrying
				contract.mutex.Lock()
				if booster := contract.Boosters[userID]; booster != nil {
					booster.RunChickensTime = time.Time{}
					booster.CRCompletedShown = false
				}
				contract.CRActiveRequesters = prevRequesters
				contract.mutex.Unlock()
			} else {
				if completedShown {
					contract.mutex.Lock()
					markCRCompletedShown(contract, lastNewRequesters)
					contract.mutex.Unlock()
				}
				saveData(contract.ContractHash)
			}
		}()
		str = "You've asked for Chicken Runs, now what...\n...\nMaybe.. check on your habs and gusset?\nI'm sure you've already forced a game sync so no need to remind about that."
		return true, str, nil
	}
	return false, fmt.Sprintf("You cannot request chicken runs as **%s** hasn't boosted yet.", contract.Boosters[userID].Nick), nil
}

// buildChickenRunLists returns who has/hasn't run chickens for requesterUserID.
// Also returns the list of allowed mentions for message highlighting (only those who haven't run yet).
// Iterate Order (not Boosters) to keep button and mention order consistent across all requesters.
func buildChickenRunLists(contract *Contract, requesterUserID string) (alreadyRun, missing, allowedMentions []string) {
	alreadyRun = make([]string, 0, len(contract.Boosters))
	missing = make([]string, 0, len(contract.Boosters))
	allowedMentions = make([]string, 0, len(contract.Boosters))
	for _, id := range contract.Order {
		booster := contract.Boosters[id]
		if booster == nil || booster.UserID == requesterUserID {
			continue
		}

		if slices.Contains(booster.RanChickensOn, requesterUserID) {
			alreadyRun = append(alreadyRun, booster.Mention)
			continue
		}
		missing = append(missing, booster.Mention)
		// Only players who still need to run are added to AllowedMentions so their highlight is active
		notifyID := booster.UserID
		if booster.AltController != "" {
			notifyID = booster.AltController
		}
		if !slices.Contains(allowedMentions, notifyID) {
			if nb := contract.Boosters[notifyID]; nb != nil && nb.UserName != "" {
				allowedMentions = append(allowedMentions, notifyID)
			}
		}
	}
	return
}

// crMissingPct returns the percentage of boosters who haven't yet run for requesterUserID.
func crMissingPct(contract *Contract, requesterUserID string) float64 {
	ar, m, _ := buildChickenRunLists(contract, requesterUserID)
	total := len(ar) + len(m)
	if total == 0 {
		return 0
	}
	return float64(len(m)) / float64(total) * 100
}

// crColorFromPct converts a missing percentage to an accent color.
// green (0x00ff00) = no runs missing, yellow (0xffff00) = missing <= 33%, red (0xff0000) = missing > 33%
func crColorFromPct(pct float64) int {
	if pct > 33.5 {
		return 0xff0000
	}
	if pct > 0 {
		return 0xffff00
	}
	return 0x00ff00
}

// getChickenRunAccentColor returns the worst-case color across all active chicken run requesters.
func getChickenRunAccentColor(contract *Contract) int {
	worstPct := 0.0
	for _, b := range contract.Boosters {
		if b == nil || b.RunChickensTime.IsZero() {
			continue
		}
		if pct := crMissingPct(contract, b.UserID); pct > worstPct {
			worstPct = pct
		}
	}
	return crColorFromPct(worstPct)
}

// getActiveCRRequesters returns the active chicken run requesters sorted by RunChickensTime (oldest first).
func getActiveCRRequesters(contract *Contract) []string {
	if contract == nil {
		return nil
	}
	requesters := make([]string, 0, len(contract.Boosters))
	for id, b := range contract.Boosters {
		if b == nil || b.RunChickensTime.IsZero() || b.CRCompletedShown {
			continue
		}
		if time.Since(b.RunChickensTime) > 10*time.Minute {
			continue
		}
		requesters = append(requesters, id)
	}
	slices.SortFunc(requesters, func(a, b string) int {
		return contract.Boosters[a].RunChickensTime.Compare(contract.Boosters[b].RunChickensTime)
	})
	return requesters
}

// isCRCompletionMessage reports whether msg is the collapsed green-bar completion dialog.
func isCRCompletionMessage(msg dc.Message) bool {
	if msg.ClearComponents && len(msg.Embeds) == 1 && msg.Embeds[0].Color == 0x00ff00 {
		return true
	}
	if !msg.ComponentsV1 && len(msg.Components) == 1 {
		if c, ok := msg.Components[0].(dc.Container); ok && c.AccentColor == 0x00ff00 {
			if len(c.Components) == 1 {
				if td, ok := c.Components[0].(dc.TextDisplay); ok && strings.Contains(td.Content, "complete!") {
					return true
				}
			}
		}
	}
	return false
}

// markCRCompletedShown records that the given requesters were shown in a green-bar completion message
// so they stay in that message instead of migrating to newer CR dialogs within the 10-minute window.
func markCRCompletedShown(contract *Contract, requesterIDs []string) {
	if contract == nil {
		return
	}
	for _, reqID := range requesterIDs {
		if b := contract.Boosters[reqID]; b != nil {
			b.CRCompletedShown = true
		}
	}
}

// editCRMessage updates the active CR dialog message for channelID, or marks it expired
// when no active chicken run requests remain within the active window.
func editCRMessage(client dc.Client, contract *Contract, channelID, targetMsgID string) {
	if client == nil || contract == nil || channelID == "" || targetMsgID == "" {
		return
	}

	var roleMention string
	for _, loc := range contract.Location {
		if loc.ChannelID == channelID {
			roleMention = loc.RoleMention
			break
		}
	}

	msg, allowedMentions := buildCRMessage(contract, roleMention)
	if len(msg.Components) == 0 && msg.Content == "" && len(msg.Embeds) == 0 {
		msg = dc.Message{
			Components: []dc.LayoutComponent{
				dc.TextDisplay{Content: "-# Chicken Run request expired."},
			},
			ClearEmbeds:     true,
			AllowedMentions: &dc.AllowedMentions{},
		}
	} else {
		msg.AllowedMentions = &dc.AllowedMentions{Users: allowedMentions}
	}

	_, editErr := client.EditMessage(channelID, targetMsgID, msg)
	if editErr != nil {
		log.Printf("EditMessage error: contractHash=%s messageID=%s error=%v",
			contract.ContractHash, targetMsgID, editErr)
	}
	updateCRStateAfterEdit(contract, msg, editErr == nil)
}

// updateCRStateAfterEdit updates CRActiveRequesters and marks completed requesters if the green-bar dialog was shown.
func updateCRStateAfterEdit(contract *Contract, msg dc.Message, editSucceeded bool) {
	contract.mutex.Lock()
	active := getActiveCRRequesters(contract)
	contract.CRActiveRequesters = active
	if editSucceeded && isCRCompletionMessage(msg) {
		markCRCompletedShown(contract, active)
	}
	contract.mutex.Unlock()
}

// resolveCRDisplayName returns the normalized display name for a chicken run requester,
// preferring their Egg Inc IGN when available and falling back to their contract Nick.
func resolveCRDisplayName(b *Booster) string {
	if b == nil {
		return ""
	}
	name := b.Nick
	if ign := strings.TrimSpace(farmerstate.GetMiscSettingString(b.UserID, "ei_ign")); ign != "" {
		name = ign
	}
	return ei.NormalizePlayerNameForDisplay(name)
}

// formatCompletedCRRequestersText formats a completion message line for dropped completed requesters.
func formatCompletedCRRequestersText(contract *Contract, requesterIDs []string) string {
	if len(requesterIDs) == 0 || contract == nil {
		return ""
	}
	names := make([]string, 0, len(requesterIDs))
	for _, reqID := range requesterIDs {
		b := contract.Boosters[reqID]
		if b == nil {
			continue
		}
		names = append(names, fmt.Sprintf("**%s**", resolveCRDisplayName(b)))
	}
	if len(names) == 0 {
		return ""
	}
	switch len(names) {
	case 1:
		return fmt.Sprintf("-# %s's chicken run request is complete!", names[0])
	case 2:
		return fmt.Sprintf("-# %s and %s's chicken run requests are complete!", names[0], names[1])
	default:
		return fmt.Sprintf("-# %s, and %s's chicken run requests are complete!", strings.Join(names[:len(names)-1], ", "), names[len(names)-1])
	}
}

// getLatestCRRequester returns the most recent incomplete requester by RunChickensTime,
// or the most recent requester overall if all active requesters are complete.
func getLatestCRRequester(contract *Contract, requesters []string) *Booster {
	var latestRequester *Booster
	for _, id := range requesters {
		b := contract.Boosters[id]
		if b == nil {
			continue
		}
		_, missing, _ := buildChickenRunLists(contract, id)
		if len(missing) > 0 {
			if latestRequester == nil || b.RunChickensTime.After(latestRequester.RunChickensTime) {
				latestRequester = b
			}
		}
	}
	if latestRequester == nil {
		for _, id := range requesters {
			b := contract.Boosters[id]
			if b != nil && (latestRequester == nil || b.RunChickensTime.After(latestRequester.RunChickensTime)) {
				latestRequester = b
			}
		}
	}
	return latestRequester
}

// buildCRPingHeaderMessage builds the V1 ping header message for mobile/wearable notifications.
// This message is sent before the V2 dialog and is not tracked in CRMessageIDs.
func buildCRPingHeaderMessage(contract *Contract, roleMention string) dc.Message {
	requesters := getActiveCRRequesters(contract)
	if len(requesters) == 0 {
		return dc.Message{}
	}
	latestName := resolveCRDisplayName(getLatestCRRequester(contract, requesters))

	var tipText string
	if contract.CRNoticeCount < 2 {
		tipText = "\n-# 💡 Use the Boost Menu to indicate you aren't holding runs."
	}

	mentionSuffix := ""
	if roleMention != "" {
		mentionSuffix = " " + roleMention
	}

	pingHeader := fmt.Sprintf(
		"**%s** is requesting chicken runs%s!\n-# Check for trucks and incoming tokens before visiting.%s",
		latestName, mentionSuffix, tipText,
	)

	return dc.Message{
		Content:      pingHeader,
		ComponentsV1: true,
	}
}

// buildCRMessage builds the V2 message (Container + ActionRows) for the chicken run tracking dialog.
// Also returns the combined set of user IDs that should receive mention highlights (players still missing runs).
func buildCRMessage(contract *Contract, roleMention string) (dc.Message, []string) {
	requesters := getActiveCRRequesters(contract)
	if len(requesters) == 0 {
		return dc.Message{}, nil
	}

	worstPct := 0.0
	var requesterLines []string
	var buttons []dc.InteractiveComponent
	var selectOptions []dc.SelectOption
	var allAllowedMentions []string

	buttonLabelCount := make(map[string]int)

	hasIncomplete := false

	// Build a line and button for each requester, up to 10 buttons total.
	for _, reqID := range requesters {
		booster := contract.Boosters[reqID]
		if booster == nil {
			continue
		}
		name := resolveCRDisplayName(booster)

		alreadyRun, missing, mentionIDs := buildChickenRunLists(contract, reqID)
		for _, id := range mentionIDs {
			if !slices.Contains(allAllowedMentions, id) {
				allAllowedMentions = append(allAllowedMentions, id)
			}
		}
		total := len(alreadyRun) + len(missing)
		pct := 0.0
		if total > 0 {
			pct = float64(len(missing)) / float64(total) * 100
		}
		if pct > worstPct {
			worstPct = pct
		}

		if len(missing) > 0 {
			hasIncomplete = true
		}

		var sb strings.Builder
		fmt.Fprintf(&sb, "%s **%s (%d/%d)**", bottools.NumberToEmoji(len(missing)), name, len(alreadyRun), total)
		switch contract.PlayStyle {
		case ContractPlaystyleLeaderboard, ContractPlaystyleFastrun:
			if len(missing) > 0 && len(missing) < 11 {
				fmt.Fprintf(&sb, "\n-# _  _↳ Waiting: %s", strings.Join(missing, " "))
			}
		case ContractPlaystyleChill, ContractPlaystyleACOCooperative:
			if len(alreadyRun) >= 11 {
				fmt.Fprintf(&sb, "\n-# _  _↳ Ran: %s", bottools.NumberToEmoji(len(alreadyRun)))
			} else {
				fmt.Fprintf(&sb, "\n-# _  _↳ Ran: %s", strings.Join(alreadyRun, " "))
			}
		}
		requesterLines = append(requesterLines, sb.String())

		// One button per incomplete requester, max 10 total (up to 2 rows of 5)
		if len(missing) > 0 && len(buttons) < 10 {
			label := runewidth.Truncate(name, 16, "")
			buttonLabelCount[label]++
			// Truncating to 16 chars can produce duplicate labels, append a number to keep them distinct
			if buttonLabelCount[label] > 1 {
				label = fmt.Sprintf("%s%d", label, buttonLabelCount[label])
			}
			buttons = append(buttons, dc.Button{
				Emoji:    ei.GetBotComponentEmoji("icon_chicken_run"),
				Label:    label,
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("rc_#RanChicken#%s#%s", reqID, contract.ContractHash),
			})
		}

		if len(missing) > 0 {
			selectOptions = append(selectOptions, dc.SelectOption{
				Label: name + " Runners",
				Value: reqID,
			})
		}
	}

	accentColor := crColorFromPct(worstPct)

	// All requesters done, collapse into a single container with completion notice
	if !hasIncomplete {
		suffix := ""
		if roleMention != "" {
			suffix = " " + roleMention
		}
		names := make([]string, 0, len(requesters))
		for _, reqID := range requesters {
			b := contract.Boosters[reqID]
			if b == nil {
				continue
			}
			names = append(names, fmt.Sprintf("**%s**", resolveCRDisplayName(b)))
		}

		var completionMsg string
		switch len(names) {
		case 0:
			completionMsg = fmt.Sprintf("-# Contract's chicken run request is complete!%s", suffix)
		case 1:
			completionMsg = fmt.Sprintf("-# %s's chicken run request is complete!%s", names[0], suffix)
		case 2:
			completionMsg = fmt.Sprintf("-# %s and %s's chicken run requests are complete!%s", names[0], names[1], suffix)
		default:
			completionMsg = fmt.Sprintf("-# %s, and %s's chicken run requests are complete!%s", strings.Join(names[:len(names)-1], ", "), names[len(names)-1], suffix)
		}

		return dc.Message{
			Components: []dc.LayoutComponent{
				dc.Container{
					AccentColor: accentColor,
					Components: []dc.ContainerSubComponent{
						dc.TextDisplay{Content: completionMsg},
					},
				},
			},
			ClearEmbeds: true,
		}, nil
	}

	containerComps := make([]dc.ContainerSubComponent, 0, len(requesterLines)+1)
	containerComps = append(containerComps, dc.TextDisplay{Content: "### Active Chicken Run Requests"})
	for _, line := range requesterLines {
		containerComps = append(containerComps, dc.TextDisplay{Content: line})
	}

	components := []dc.LayoutComponent{
		dc.Container{
			AccentColor: accentColor,
			Components:  containerComps,
		},
	}

	// Up to 2 rows of 5 buttons
	for i := 0; i < len(buttons); i += 5 {
		end := min(i+5, len(buttons))
		components = append(components, dc.ActionRow{
			Components: buttons[i:end],
		})
	}

	// Select menu to ping remaining players for a specific requester
	if len(selectOptions) > 0 {
		components = append(components, dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.SelectMenu{
					CustomID:    fmt.Sprintf("rc_#CRPing#%s", contract.ContractHash),
					Placeholder: "Ping remaining for...",
					Options:     selectOptions,
				},
			},
		})
	}

	return dc.Message{
		Components:  components,
		ClearEmbeds: true,
	}, allAllowedMentions
}

func buttonReactionCRPing(client dc.Client, e *dc.ComponentEvent, contract *Contract, cUserID string) {
	if contract == nil || e == nil || e.MessageID() == "" {
		return
	}

	if !UserInContract(contract, cUserID) && !creatorOfContract(client, contract, cUserID) {
		_ = e.Followup(dc.Message{
			Content:   "User isn't in this contract.",
			Ephemeral: true,
		})
		return
	}

	values := e.Values()
	if len(values) == 0 {
		return
	}
	requesterUserID := values[0]

	contract.mutex.Lock()
	if contract.Boosters[requesterUserID] == nil {
		contract.mutex.Unlock()
		return
	}

	_, _, pingIDs := buildChickenRunLists(contract, requesterUserID)
	if len(pingIDs) == 0 {
		contract.mutex.Unlock()
		_ = e.Followup(dc.Message{
			Content:   "No players remaining.",
			Ephemeral: true,
		})
		return
	}

	mentions := make([]string, 0, len(pingIDs))
	for _, id := range pingIDs {
		if nb := contract.Boosters[id]; nb != nil {
			mentions = append(mentions, nb.Mention)
		}
	}

	// Resolve requester name
	requesterName := resolveCRDisplayName(contract.Boosters[requesterUserID])

	// Resolve presser (alt → controller)
	presserID := cUserID
	if pb := contract.Boosters[cUserID]; pb != nil && pb.AltController != "" {
		presserID = pb.AltController
	}
	presserMention := fmt.Sprintf("<@%s>", presserID)
	if mb := contract.Boosters[presserID]; mb != nil && mb.Mention != "" {
		presserMention = mb.Mention
	}
	targetMsgID := ""
	if contract.CRMessageIDs != nil {
		targetMsgID = contract.CRMessageIDs[e.ChannelID()]
	}
	contract.mutex.Unlock()

	if targetMsgID == "" {
		targetMsgID = e.MessageID()
	}

	msgLink := fmt.Sprintf("https://discord.com/channels/%s/%s/%s", e.GuildID(), e.ChannelID(), targetMsgID)
	content := fmt.Sprintf(
		"Hey %s! **%s** is waiting on you to run chickens. Those chickens aren't going to run themselves! %s\n Link: %s\n-# Ping requested by %s ",
		strings.Join(mentions, " "), requesterName, ei.GetBotEmojiMarkdown("icon_chicken_run"), msgLink, presserMention)
	if _, err := client.SendMessage(e.ChannelID(), dc.Message{
		Content:         content,
		AllowedMentions: &dc.AllowedMentions{Parse: []dc.MentionType{dc.MentionUsers}},
	}); err != nil {
		log.Printf("buttonReactionCRPing send error: contractHash=%s channelID=%s requesterUserID=%s pingIDs=%v error=%v",
			contract.ContractHash, e.ChannelID(), requesterUserID, pingIDs, err)
	}

	if e.MessageID() != "" && targetMsgID != "" && e.MessageID() != targetMsgID {
		redirectOldCRMessage(client, e.GuildID(), e.ChannelID(), e.MessageID(), targetMsgID)
	}
}

// redirectOldCRMessage clears components on an obsolete CR message and updates it with a redirect link.
func redirectOldCRMessage(client dc.Client, guildID, channelID, oldMsgID, targetMsgID string) {
	if client == nil || channelID == "" || oldMsgID == "" || targetMsgID == "" || oldMsgID == targetMsgID {
		return
	}
	newMsgLink := fmt.Sprintf("https://discord.com/channels/%s/%s/%s", guildID, channelID, targetMsgID)
	moveText := fmt.Sprintf("-# Chicken Run request moved: [View updated message](%s)", newMsgLink)
	if _, err := client.EditMessage(channelID, oldMsgID, dc.Message{
		Content:         moveText,
		ComponentsV1:    true,
		ClearComponents: true,
		ClearEmbeds:     true,
		AllowedMentions: &dc.AllowedMentions{},
	}); err != nil {
		movedComponents := []dc.LayoutComponent{
			dc.TextDisplay{Content: moveText},
		}
		_, _ = client.EditMessage(channelID, oldMsgID, dc.Message{
			Components:      movedComponents,
			AllowedMentions: &dc.AllowedMentions{},
		})
	}
}

func buildRanChickenAltSelectionPrompt(contract *Contract, requesterUserID string, unrunIDs []string) (string, []dc.LayoutComponent) {
	reqName := requesterUserID
	if req := contract.Boosters[requesterUserID]; req != nil {
		if req.Nick != "" {
			reqName = req.Nick
		} else if req.Name != "" {
			reqName = req.Name
		}
	}

	prompt := fmt.Sprintf("Select which account ran chickens for **%s**:", reqName)
	components := []dc.LayoutComponent{
		dc.TextDisplay{Content: prompt},
	}

	var currentRow []dc.InteractiveComponent
	for _, id := range unrunIDs {
		b := contract.Boosters[id]
		if b == nil {
			continue
		}
		name := b.Nick
		if name == "" {
			name = b.Name
		}
		style := dc.ButtonSecondary
		if !b.IsAlt {
			style = dc.ButtonPrimary
		}
		currentRow = append(currentRow, dc.Button{
			Label:    runewidth.Truncate(name, 80, ""),
			Style:    style,
			CustomID: fmt.Sprintf("rc_#RanChicken#%s#%s#%s", requesterUserID, id, contract.ContractHash),
		})
		if len(currentRow) == 5 {
			components = append(components, dc.ActionRow{Components: currentRow})
			currentRow = nil
		}
	}
	if len(currentRow) > 0 {
		components = append(components, dc.ActionRow{Components: currentRow})
	}

	components = append(components, dc.ActionRow{
		Components: []dc.InteractiveComponent{
			dc.Button{
				Label:    "Run for All",
				Style:    dc.ButtonPrimary,
				CustomID: fmt.Sprintf("rc_#RanChicken#%s#all#%s", requesterUserID, contract.ContractHash),
			},
			dc.Button{
				Label:    "Run All Sticky",
				Style:    dc.ButtonSuccess,
				CustomID: fmt.Sprintf("rc_#RanChicken#%s#sticky#%s", requesterUserID, contract.ContractHash),
			},
		},
	})

	return prompt, components
}

func buttonReactionRanChicken(client dc.Client, e *dc.ComponentEvent, contract *Contract, cUserID, requesterUserID, action string) {
	defer func() {
		if r := recover(); r != nil {
			msgID := ""
			channelID := ""
			if e != nil {
				channelID = e.ChannelID()
				if e.MessageID() != "" {
					msgID = e.MessageID()
				}
			}
			contractHash := ""
			if contract != nil {
				contractHash = contract.ContractHash
			}
			log.Printf("panic recovered in buttonReactionRanChicken: panic=%v contractHash=%s channelID=%s messageID=%s userID=%s\n%s",
				r, contractHash, channelID, msgID, cUserID, string(debug.Stack()),
			)
		}
	}()

	if contract == nil || e == nil || e.MessageID() == "" {
		log.Printf("buttonReactionRanChicken invalid input: contractNil=%t interactionNil=%t messageNil=%t userID=%s",
			contract == nil, e == nil, e == nil || e.MessageID() == "", cUserID,
		)
		return
	}

	if requesterUserID == "" {
		log.Printf("buttonReactionRanChicken empty requesterUserID: contractHash=%s messageID=%s userID=%s",
			contract.ContractHash, e.MessageID(), cUserID)
		return
	}

	if !UserInContract(contract, cUserID) {
		_ = e.Followup(dc.Message{
			Content:   "User isn't in this contract.",
			Ephemeral: true,
		})
		return
	}

	contract.mutex.Lock()
	userBooster := contract.Boosters[cUserID]
	if userBooster == nil {
		contract.mutex.Unlock()
		log.Printf("buttonReactionRanChicken missing booster entry for reacting user: contractHash=%s requesterUserID=%s reactingUserID=%s",
			contract.ContractHash, requesterUserID, cUserID)
		return
	}

	if contract.Boosters[requesterUserID] == nil {
		contract.mutex.Unlock()
		log.Printf("buttonReactionRanChicken missing booster entry for requester: contractHash=%s requesterUserID=%s reactingUserID=%s",
			contract.ContractHash, requesterUserID, cUserID)
		return
	}

	targetMsgID := ""
	if contract.CRMessageIDs != nil {
		targetMsgID = contract.CRMessageIDs[e.ChannelID()]
	}

	_, reactingUserIDs := contractLinkedGroup(contract, cUserID)

	// If the user has alts and hasn't enabled sticky Run All, prompt them to choose which account(s) ran
	if action == "" && len(reactingUserIDs) > 1 && !userBooster.RanChickensAllSticky {
		var unrunIDs []string
		for _, id := range contract.Order {
			if id == requesterUserID || !slices.Contains(reactingUserIDs, id) {
				continue
			}
			if tb := contract.Boosters[id]; tb != nil && !slices.Contains(tb.RanChickensOn, requesterUserID) {
				unrunIDs = append(unrunIDs, id)
			}
		}
		if len(unrunIDs) > 1 {
			prompt, components := buildRanChickenAltSelectionPrompt(contract, requesterUserID, unrunIDs)
			contract.mutex.Unlock()
			_ = e.Followup(dc.Message{
				Content:    prompt,
				Components: components,
				Ephemeral:  true,
			})
			return
		}
	}

	var targetIDs []string
	switch action {
	case "", "all":
		targetIDs = reactingUserIDs
	case "sticky":
		for _, id := range reactingUserIDs {
			if tb := contract.Boosters[id]; tb != nil {
				tb.RanChickensAllSticky = true
			}
		}
		targetIDs = reactingUserIDs
	default:
		if !slices.Contains(reactingUserIDs, action) || action == requesterUserID {
			contract.mutex.Unlock()
			_ = e.DeleteResponse()
			return
		}
		targetIDs = []string{action}
	}

	// Already ran for this requester across the target account(s)?
	allGroupAlreadyRan := true
	for _, id := range targetIDs {
		if id == requesterUserID {
			continue
		}
		if tb := contract.Boosters[id]; tb != nil && !slices.Contains(tb.RanChickensOn, requesterUserID) {
			allGroupAlreadyRan = false
			break
		}
	}
	if allGroupAlreadyRan {
		expired := len(getActiveCRRequesters(contract)) == 0
		contract.mutex.Unlock()
		if action != "" {
			_ = e.DeleteResponse()
		}
		if targetMsgID != "" && e.MessageID() != targetMsgID {
			redirectOldCRMessage(client, e.GuildID(), e.ChannelID(), e.MessageID(), targetMsgID)
		} else if expired && targetMsgID != "" {
			if targetMsgID == "" {
				targetMsgID = e.MessageID()
			}

			editCRMessage(client, contract, e.ChannelID(), targetMsgID)
		}
		return
	}

	oldColor := getChickenRunAccentColor(contract)

	// Mark the run for the selected account(s)
	for _, id := range targetIDs {
		if id == requesterUserID {
			continue
		}
		targetBooster := contract.Boosters[id]
		if targetBooster == nil {
			log.Printf("buttonReactionRanChicken missing alt/main booster during update: contractHash=%s requesterUserID=%s reactingUserID=%s targetID=%s",
				contract.ContractHash, requesterUserID, cUserID, id)
			continue
		}
		if !slices.Contains(targetBooster.RanChickensOn, requesterUserID) {
			targetBooster.RanChickensOn = append(targetBooster.RanChickensOn, requesterUserID)
		}
	}

	newColor := getChickenRunAccentColor(contract)
	contract.mutex.Unlock()

	if action != "" {
		_ = e.DeleteResponse()
	}

	if targetMsgID == "" {
		targetMsgID = e.MessageID()
	}

	editCRMessage(client, contract, e.ChannelID(), targetMsgID)

	if e.MessageID() != "" && targetMsgID != "" && e.MessageID() != targetMsgID {
		redirectOldCRMessage(client, e.GuildID(), e.ChannelID(), e.MessageID(), targetMsgID)
	}

	if newColor != oldColor {
		saveData(contract.ContractHash)
		refreshBoostListMessage(client, contract, false)
	}
}

func buttonReactionRanCoop(client dc.Client, e *dc.ComponentEvent, contract *Contract, cUserID string) bool {
	defer func() {
		if r := recover(); r != nil {
			msgID := ""
			channelID := ""
			if e != nil {
				channelID = e.ChannelID()
				if e.MessageID() != "" {
					msgID = e.MessageID()
				}
			}
			contractHash := ""
			if contract != nil {
				contractHash = contract.ContractHash
			}
			log.Printf("panic recovered in buttonReactionRanCoop: panic=%v contractHash=%s channelID=%s messageID=%s userID=%s\n%s",
				r, contractHash, channelID, msgID, cUserID, string(debug.Stack()),
			)
		}
	}()

	if contract == nil || e == nil || e.MessageID() == "" {
		log.Printf("buttonReactionRanCoop invalid input: contractNil=%t interactionNil=%t messageNil=%t userID=%s",
			contract == nil, e == nil, e == nil || e.MessageID() == "", cUserID,
		)
		return false
	}

	if !UserInContract(contract, cUserID) {
		_ = e.Followup(dc.Message{
			Content:   "User isn't in this contract.",
			Ephemeral: true,
		})
		return false
	}

	contract.mutex.Lock()
	userBooster := contract.Boosters[cUserID]
	if userBooster == nil {
		contract.mutex.Unlock()
		log.Printf("buttonReactionRanCoop missing booster entry for reacting user: contractHash=%s reactingUserID=%s",
			contract.ContractHash, cUserID)
		return false
	}

	oldColor := getChickenRunAccentColor(contract)

	// User IDs for reacting user and all linked accounts (main + alts)
	_, reactingUserIDs := contractLinkedGroup(contract, cUserID)

	// Check if all other boosters in the coop are already marked as having chickens run on them
	allMarked := true
	hasOtherCoopMembers := false
	for _, id := range reactingUserIDs {
		targetBooster := contract.Boosters[id]
		if targetBooster == nil {
			continue
		}
		for _, coopMemberID := range contract.Order {
			if slices.Contains(reactingUserIDs, coopMemberID) {
				continue
			}
			hasOtherCoopMembers = true
			if !slices.Contains(targetBooster.RanChickensOn, coopMemberID) {
				allMarked = false
				break
			}
		}
		if !allMarked {
			break
		}
	}

	cleared := hasOtherCoopMembers && allMarked
	if cleared {
		// Second press: clear run status for this player and their alts
		for _, id := range reactingUserIDs {
			targetBooster := contract.Boosters[id]
			if targetBooster != nil {
				targetBooster.RanChickensOn = nil
			}
		}
	} else {
		// First press: mark all other boosters in the coop as having chickens run on them
		for _, id := range reactingUserIDs {
			targetBooster := contract.Boosters[id]
			if targetBooster == nil {
				continue
			}
			for _, coopMemberID := range contract.Order {
				if slices.Contains(reactingUserIDs, coopMemberID) {
					continue
				}
				if !slices.Contains(targetBooster.RanChickensOn, coopMemberID) {
					targetBooster.RanChickensOn = append(targetBooster.RanChickensOn, coopMemberID)
				}
			}
		}
	}

	newColor := getChickenRunAccentColor(contract)
	targetMsgID := ""
	if contract.CRMessageIDs != nil {
		targetMsgID = contract.CRMessageIDs[e.ChannelID()]
	}
	contract.mutex.Unlock()

	if targetMsgID == "" {
		targetMsgID = e.MessageID()
	}

	if targetMsgID == "" {
		targetMsgID = e.MessageID()
	}

	editCRMessage(client, contract, e.ChannelID(), targetMsgID)

	if e.MessageID() != "" && targetMsgID != "" && e.MessageID() != targetMsgID {
		redirectOldCRMessage(client, e.GuildID(), e.ChannelID(), e.MessageID(), targetMsgID)
	}

	saveData(contract.ContractHash)
	if newColor != oldColor {
		refreshBoostListMessage(client, contract, false)
	}
	return cleared
}

func buttonReactionHelp(client dc.Client, e dc.InteractionEvent, contract *Contract) {
	contract.HelpGuidanceUntil = time.Now().Add(10 * time.Minute)
	saveData(contract.ContractHash)
	refreshBoostListMessage(client, contract, false)

	chickMention, _, _ := ei.GetBotEmoji("runready")
	var outputStr strings.Builder
	// Each of the contract play styles has a link that descibes them, Lets print that
	//	if i.GuildID == "485162044652388384" {
	switch contract.PlayStyle {
	case ContractPlaystyleChill:
		outputStr.WriteString("## [Chill Playstyle](https://discord.com/channels/485162044652388384/1386391295869849681/1386598237380804661)\n")
	case ContractPlaystyleACOCooperative:
		outputStr.WriteString("## [ACO Cooperative Playstyle](https://discord.com/channels/485162044652388384/1386391295869849681/1386598298907050067)\n")
	case ContractPlaystyleFastrun:
		outputStr.WriteString("## [Fastrun Playstyle](https://discord.com/channels/485162044652388384/1386391295869849681/1386598380855365784)\n")
	case ContractPlaystyleLeaderboard:
		outputStr.WriteString("## [Leaderboard Playstyle](https://discord.com/channels/485162044652388384/1386391295869849681/1386598461184544818)\n")
	case ContractPlaystyleUnset:
		// No playstyle set, so no link
	}
	//	}
	outputStr.WriteString("## Boost Bot Icon Meanings\n\n")
	outputStr.WriteString("See 📌 message to join the contract.\nSet your number of boost tokens there or ")
	outputStr.WriteString("add a 4️⃣ to 🔟 reaction to the boost list message.\n")
	outputStr.WriteString("Active booster reaction of ")
	outputStr.WriteString(boostIcon)
	outputStr.WriteString(" to when spending tokens to boost. Multiple ")
	outputStr.WriteString(boostIcon)
	outputStr.WriteString(" votes by others in the contract will also indicate a boost.\n")
	outputStr.WriteString("Use ")
	outputStr.WriteString(contract.TokenStr)
	outputStr.WriteString(" when sending tokens. ")
	outputStr.WriteString("During GG use ")
	outputStr.WriteString(ei.GetBotEmojiMarkdown("std_gg"))
	outputStr.WriteString("/")
	outputStr.WriteString(ei.GetBotEmojiMarkdown("ultra_gg"))
	outputStr.WriteString(" to send 2 tokens.\n")
	fmt.Fprintf(&outputStr, "Farmer status line, %s:Requested Run, %s:10B Est, %s: Full Hab Est.\n", ei.GetBotEmojiMarkdown("icon_chicken_run"), ei.GetBotEmojiMarkdown("trophy_diamond"), ei.GetBotEmojiMarkdown("hab_full"))
	//outputStr.WriteString("Active Booster can react with ➕ or ➖ to adjust number of tokens needed.\n")
	outputStr.WriteString("Active booster reaction of 🔃 to exchange position with the next booster.\n")
	outputStr.WriteString("Reaction of ⤵️ to move yourself to last in the current boost order.\n")
	outputStr.WriteString("Reaction of ")
	outputStr.WriteString(chickMention)
	outputStr.WriteString(" when you're ready for others to run chickens on your farm.\n")
	outputStr.WriteString("Anyone can add a 🚽 reaction to express your urgency to boost next.\n")
	outputStr.WriteString("Additional help through the **/help** command.\n")

	err := e.Followup(dc.Message{
		Content:   outputStr.String(),
		Ephemeral: true,
	})
	if err != nil {
		log.Print(err)
	}
}

func buttonReactionComplain(client dc.Client, contract *Contract, cUserID string) {
	if !UserInContract(contract, cUserID) {
		return
	}

	// Backfill thematic complaints from cache if empty
	if len(contract.ThematicComplaints) == 0 {
		if complaints, err := LoadThematicComplaints(); err == nil {
			if themed, ok := complaints[contract.ContractID]; ok && len(themed) > 0 {
				contract.ThematicComplaints = append([]string(nil), themed...)
				r := rand.New(rand.NewSource(time.Now().UnixNano()))
				r.Shuffle(len(contract.ThematicComplaints), func(i, j int) {
					contract.ThematicComplaints[i], contract.ThematicComplaints[j] = contract.ThematicComplaints[j], contract.ThematicComplaints[i]
				})
				saveData(contract.ContractHash)
			}
		}
	}

	var complaint string
	var err error

	if len(contract.ThematicComplaints) > 0 && rand.Float64() < 0.60 {
		template := contract.ThematicComplaints[0]
		contract.ThematicComplaints = append(contract.ThematicComplaints[1:], template)
		complaint = fmt.Sprintf(":loudspeaker: %s", strings.ReplaceAll(template, "[player]", contract.Boosters[cUserID].Mention))
		saveData(contract.ContractHash)
	} else {
		complaint, err = ei.GetTokenComplaint(contract.Boosters[cUserID].Mention)
		if err != nil {
			log.Print(err)
			return
		}
	}

	_, err = client.SendMessage(contract.Location[0].ChannelID, dc.Message{
		Content: complaint,
		AllowedMentions: &dc.AllowedMentions{
			Parse: []dc.MentionType{dc.MentionUsers},
		},
	})
	if err != nil {
		log.Print(err)
	}
}

func getContractReactionsComponents(contract *Contract) []dc.LayoutComponent {
	compVals := contract.buttonComponents
	if compVals == nil {
		compVals = make(map[string]CompMap, 14)
		compVals[boostIconReaction] = CompMap{Emoji: boostIconReaction, Style: dc.ButtonSecondary, CustomID: "rc_#Boost#"}
		compVals[contract.TokenStr] = CompMap{ComponentEmoji: ei.GetBotComponentEmoji("token"), Style: dc.ButtonSecondary, CustomID: "rc_#token#"}
		compVals["GG"] = CompMap{ComponentEmoji: ei.GetBotComponentEmoji("std_gg"), Style: dc.ButtonSecondary, CustomID: "rc_#2token#gg#"}
		compVals["UG"] = CompMap{ComponentEmoji: ei.GetBotComponentEmoji("ultra_gg"), Style: dc.ButtonSecondary, CustomID: "rc_#2token#ug#"}
		compVals["💰"] = CompMap{Emoji: "💰", Style: dc.ButtonSecondary, CustomID: "rc_#bag#"}
		compVals["🚚"] = CompMap{Emoji: "🚚", Style: dc.ButtonSecondary, CustomID: "rc_#truck#"}
		compVals["💃"] = CompMap{Emoji: "💃", Style: dc.ButtonSecondary, CustomID: "rc_#tango#"}
		compVals["🦵"] = CompMap{Emoji: "🦵", Style: dc.ButtonSecondary, CustomID: "rc_#leg#"}
		compVals["🔃"] = CompMap{Emoji: "🔃", Style: dc.ButtonSecondary, CustomID: "rc_#swap#"}
		compVals["⤵️"] = CompMap{Emoji: "⤵️", Style: dc.ButtonSecondary, CustomID: "rc_#last#"}
		compVals["🐓"] = CompMap{ComponentEmoji: ei.GetBotComponentEmoji("runready"), Style: dc.ButtonSecondary, CustomID: "rc_#cr#"}
		compVals["✅"] = CompMap{Emoji: "✅", Style: dc.ButtonSecondary, CustomID: "rc_#check#"}
		compVals["❓"] = CompMap{Emoji: "❓", Style: dc.ButtonSecondary, CustomID: "rc_#help#"}
		compVals["📢"] = CompMap{Emoji: "📢", Style: dc.ButtonSecondary, CustomID: "rc_#complain#"}
		compVals["🚫"] = CompMap{ComponentEmoji: ei.GetBotComponentEmoji("notoken"), Style: dc.ButtonSecondary, CustomID: "rc_#notoken#"}
		contract.buttonComponents = compVals
	}

	iconsRow := make([][]string, 5)
	iconsRow[0], iconsRow[1] = addContractReactionsGather(contract, contract.TokenStr)
	if len(iconsRow[0]) > 5 {
		iconsRow[1] = append([]string{iconsRow[0][len(iconsRow[0])-1]}, iconsRow[1]...)
		iconsRow[0] = iconsRow[0][:len(iconsRow[0])-1]
	}
	if len(iconsRow[1]) > 5 {
		iconsRow[2] = iconsRow[1][5:] // Grab overflow icons to new row
		iconsRow[1] = iconsRow[1][:5] // Limit this row to 5 icons
		if len(iconsRow[2]) > 5 {
			iconsRow[3] = iconsRow[2][5:] // Grab overflow icons to new row
			iconsRow[2] = iconsRow[2][:5] // Limit the number of icons to 5
			if len(iconsRow[3]) > 5 {
				iconsRow[4] = iconsRow[3][5:] // Grab overflow icons to new row
				iconsRow[3] = iconsRow[3][:5] // Limit the number of icons to 5
				iconsRow[4] = iconsRow[4][:5] // Limit the number of icons to 5
			}
		}
	}

	out := []dc.LayoutComponent{}

	if contract.State != ContractStateSignup {

		menuOptions := []dc.SelectOption{}
		/*
			menuOptions = append(menuOptions, dc.SelectOption{
				Label:       "Send 2 Tokens",
				Description: "Sent 2 tokens to the current booster.",
				Value:       "send2",
				Emoji:       ei.GetBotComponentEmoji("token"),
			})*/
		if contract.State == ContractStateCompleted {
			menuOptions = append(menuOptions, dc.SelectOption{
				Label:       "Sync w/EI",
				Description: "Add completion timestamp.",
				Value:       "time",
				Emoji:       &dc.Emoji{Name: "⏱️"},
			})
		}

		if contract.State != ContractStateSignup {
			requestors := make([]string, 0, len(contract.Boosters))
			for _, booster := range contract.Boosters {
				if booster.TokenRequestFlag {
					requestors = append(requestors, booster.Nick)
					menuOptions = append(menuOptions, dc.SelectOption{
						Label: fmt.Sprintf("Send %s a token", booster.Nick),
						Value: fmt.Sprintf("send:%s", booster.UserID),
						Emoji: ei.GetBotComponentEmoji("token"),
					})
				}
			}

			if len(requestors) == 0 {
				menuOptions = append(menuOptions, dc.SelectOption{
					Label: "Request a token",
					Value: "want:",
					Emoji: ei.GetBotComponentEmoji("token"),
				})

			} else {
				menuOptions = append(menuOptions, dc.SelectOption{
					Label:       "Request a token",
					Description: fmt.Sprintf("%s can use to cancel request.", strings.Join(requestors, ", ")),
					Value:       "want:",
					Emoji:       ei.GetBotComponentEmoji("token"),
				})

			}

			currentIdx := contract.currentBoosterOrderIndex()
			if contract.State == ContractStateFastrun && currentIdx >= 0 && currentIdx < len(contract.Order)-1 {
				b := contract.currentBooster()
				nextBooster := contract.Boosters[contract.Order[currentIdx+1]]
				if b != nil && nextBooster != nil && b.TokensWanted <= b.TokensReceived {
					nextBoosterNick := nextBooster.Nick
					menuOptions = append(menuOptions, dc.SelectOption{
						Label:       fmt.Sprintf("Send %s a token", nextBoosterNick),
						Description: fmt.Sprintf("Waiting on %s 🚀.", b.Nick),
						Value:       fmt.Sprintf("next:%s", contract.Order[currentIdx+1]),
						Emoji:       ei.GetBotComponentEmoji("token"),
					})

					gg, ugg, _ := ei.GetGenerousGiftEvent()
					if gg > 1.0 || ugg > 1.0 {
						ggEmojiName := "std_gg"
						if ugg > 1.0 && gg <= 1.0 {
							ggEmojiName = "ultra_gg"
						}
						menuOptions = append(menuOptions, dc.SelectOption{
							Label:       fmt.Sprintf("Send %s 2 tokens", nextBoosterNick),
							Description: fmt.Sprintf("Waiting on %s 🚀.", b.Nick),
							Value:       fmt.Sprintf("next2:%s", contract.Order[currentIdx+1]),
							Emoji:       ei.GetBotComponentEmoji(ggEmojiName),
						})
					}
				}
			}

		}

		if contract.State == ContractStateFastrun {
			menuOptions = append(menuOptions, dc.SelectOption{
				Label: "Move to Last",
				Value: "last",
				Emoji: &dc.Emoji{Name: "⤵️"},
			})
			menuOptions = append(menuOptions, dc.SelectOption{
				Label: "Swap with Next",
				Value: "swap",
				Emoji: &dc.Emoji{Name: "🔃"},
			})
		}
		if contract.Style&ContractFlagBanker != 0 || contract.State == ContractStateBanker {
			menuOptions = append(menuOptions, dc.SelectOption{
				Label:       "Get Boost Schedule",
				Description: "View your boost schedule and post-boost stone set",
				Value:       "boostsched",
				Emoji:       &dc.Emoji{Name: "🚀"},
			})
		}
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: "Help",
			Value: "help",
			Emoji: &dc.Emoji{Name: "❓"},
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: "Token Log",
			Value: "tlog",
			Emoji: ei.GetBotComponentEmoji("token"),
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: "My Chicken Runs",
			Value: "mychickens",
			Emoji: ei.GetBotComponentEmoji("icon_chicken_run"),
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: "Ran chickens early on all farms",
			Value: "rancoop",
			Emoji: ei.GetBotComponentEmoji("icon_chicken_run"),
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label:       "Toggle Reaction Log",
			Description: "Toggle token log details on or off",
			Value:       "togglerxlog",
			Emoji:       &dc.Emoji{Name: "📊"},
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label:       "Toggle Boost Schedule",
			Description: "Toggle 🚀 boost schedule response on or off",
			Value:       "toggleboostsched",
			Emoji:       &dc.Emoji{Name: "🚀"},
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: "Coop Tools",
			Value: "tools",
			Emoji: &dc.Emoji{Name: "🧰"},
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: "SR Sandbox Link",
			Value: "sandbox",
			Emoji: &dc.Emoji{Name: "🌌"},
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: "X-Post Template",
			Value: "xpost",
			Emoji: &dc.Emoji{Name: "🖇️"},
		})
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: fmt.Sprintf("%s Grange", contract.Location[0].GuildContractRole.Name),
			Value: "grange",
			Emoji: &dc.Emoji{Name: "🧑‍🧑‍🧒‍🧒"},
		})
		if contract.BoostOrder == ContractOrderIHR || contract.BoostOrder == ContractOrderIHRFuzzy {
			menuOptions = append(menuOptions, dc.SelectOption{
				Label:       "IHR Calculation Details",
				Description: "View IHR calculations for contract boosters",
				Value:       "ihrlog",
				Emoji:       ei.GetBotComponentEmoji("chalice_T4L"),
			})
		}
		menuOptions = append(menuOptions, dc.SelectOption{
			Label: "Admin Logs",
			Value: "adminlogs",
			Emoji: &dc.Emoji{Name: "📜"},
		})

		// An explicit 0 is what lets the menu be deselected.
		minValues := 0
		out = append(out, dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.SelectMenu{
					CustomID:    "menu#" + contract.ContractHash,
					Placeholder: "Boost Menu",
					MinValues:   &minValues,
					MaxValues:   1,
					Options:     menuOptions,
				},
			},
		})
	}

	for _, row := range iconsRow {
		var mComp []dc.InteractiveComponent
		for _, el := range row {
			// if compVals[el] is not found, it will panic
			if _, ok := compVals[el]; !ok {
				log.Printf("Warning: Missing component for %s in contract %s", el, contract.ContractHash)
				continue
			}
			if compVals[el].Emoji == "" {
				mComp = append(mComp, dc.Button{
					//Label: "Send a Token",
					Emoji:    compVals[el].ComponentEmoji,
					Style:    compVals[el].Style,
					CustomID: compVals[el].CustomID + contract.ContractHash,
				})

			} else {
				mComp = append(mComp, dc.Button{
					Label: compVals[el].Name,
					Emoji: &dc.Emoji{
						Name: compVals[el].Emoji,
						ID:   compVals[el].ID,
					},
					Style:    compVals[el].Style,
					CustomID: compVals[el].CustomID + contract.ContractHash,
				})
			}
		}

		if len(mComp) > 0 {
			out = append(out, dc.ActionRow{Components: mComp})
		}
	}

	return out
}

func addContractReactionsGather(contract *Contract, tokenStr string) ([]string, []string) {

	iconsRowA := []string{}
	iconsRowB := []string{} //mainly for alt icons

	switch contract.State {
	case ContractStateBanker:
		iconsRowA = append(iconsRowA, []string{tokenStr, "🐓", "💰", "📢"}...)
	case ContractStateFastrun:
		iconsRowA = append(iconsRowA, []string{boostIconReaction, tokenStr, "🐓", "📢"}...)
	case ContractStateWaiting:
		sinkID := contract.Banker.CurrentBanker
		if sinkID != "" {
			iconsRowA = append(iconsRowA, tokenStr)
		}
		iconsRowA = append(iconsRowA, "🐓", "📢")

	case ContractStateCompleted:
		contract.Banker.CurrentBanker = contract.Banker.PostSinkUserID
		sinkID := contract.Banker.CurrentBanker
		if sinkID != "" {
			iconsRowA = append(iconsRowA, tokenStr)
		}
		iconsRowA = append(iconsRowA, "🐓", "📢")
	}

	gg, ugg, _ := ei.GetGenerousGiftEvent()
	if gg > 1.0 {
		if slices.Contains(iconsRowA, tokenStr) {
			idx := slices.Index(iconsRowA, tokenStr)
			iconsRowA = append(iconsRowA[:idx+1], append([]string{"GG"}, iconsRowA[idx+1:]...)...)
		}
	}
	if ugg > 1.0 && gg <= 1.0 {
		if slices.Contains(iconsRowA, tokenStr) {
			idx := slices.Index(iconsRowA, tokenStr)
			iconsRowA = append(iconsRowA[:idx+1], append([]string{"UG"}, iconsRowA[idx+1:]...)...)
		}
	}
	if contract.Style&ContractFlagAMQP != 0 && contract.State != ContractStateSignup {
		iconsRowA = append(iconsRowA, "🚫")
	}

	// Move any icons beyond 5 from iconsRowA to iconsRowB, if we have < 5 add help icon
	if len(iconsRowA) > 5 {
		iconsRowB = append(iconsRowA[5:], iconsRowB...)
		iconsRowA = iconsRowA[:5]
	} else if len(iconsRowA) < 5 {
		iconsRowA = append(iconsRowA, "❓")
	}
	return iconsRowA, iconsRowB
}

func pollCoopStatus(contract *Contract) {
	if contract.PlayStyle != ContractPlaystyleLeaderboard {
		return
	}
	if contract.State == ContractStateSignup || contract.State == ContractStateCompleted || contract.State == ContractStateArchive {
		return
	}
	log.Printf("pollCoopStatus: polling coop status for contract %s", contract.ContractHash)
	coopStatus, _, _, err := ei.GetCoopStatusUncached(contract.ContractID, contract.CoopID, "")
	if err != nil {
		log.Printf("pollCoopStatus error: %v", err)
		return
	}
	applyCoopStatusDeflectors(contract, coopStatus)
	log.Printf("pollCoopStatus: successfully retrieved status for %s, response: %s", contract.ContractHash, coopStatus.GetResponseStatus().String())
}

func scheduleCoopStatusPoll(contract *Contract) {
	if contract.PlayStyle != ContractPlaystyleLeaderboard {
		return
	}
	if contract.State == ContractStateSignup || contract.State == ContractStateCompleted || contract.State == ContractStateArchive {
		return
	}
	log.Printf("scheduleCoopStatusPoll: scheduled coop status poll in 1 minute for contract %s", contract.ContractHash)
	time.AfterFunc(1*time.Minute, func() {
		pollCoopStatus(contract)
	})
}

func sendOrUpdateUserReactionSummary(e *dc.ComponentEvent, contract *Contract, userID string) {
	if contract == nil {
		return
	}

	contract.mutex.Lock()
	booster := contract.Boosters[userID]
	if booster == nil || booster.DisableEphemeralLog {
		contract.mutex.Unlock()
		return
	}
	tokenEmoji := contract.TokenStr
	if tokenEmoji == "" {
		tokenEmoji = "🪙"
	}

	var logLines []string
	tokenCount := 0
	for _, entry := range contract.TokenLog {
		if entry.FromUserID == userID {
			tokenCount += entry.Quantity
			tokenIcons := strings.Repeat(tokenEmoji, entry.Quantity)
			logLines = append(logLines, fmt.Sprintf("-# <t:%d:T> %s to **%s**", entry.Time.Unix(), tokenIcons, entry.ToNick))
		}
	}

	isAMQP := (contract.Style & ContractFlagAMQP) != 0
	if isAMQP {
		for _, t := range booster.NonTokenReactionTimes {
			logLines = append(logLines, fmt.Sprintf("-# <t:%d:T> 🚫 Sent no-token reaction", t.Unix()))
		}
	}
	noTokenCount := len(booster.NonTokenReactionTimes)
	existingMsgID := booster.NonTokenMsgID
	contract.mutex.Unlock()

	// Sort logs chronologically
	sort.Slice(logLines, func(i, j int) bool {
		return logLines[i] < logLines[j]
	})

	// Limit to the last 10 log entries while keeping overall stats intact
	if len(logLines) > 10 {
		logLines = logLines[len(logLines)-10:]
	}

	var sb strings.Builder
	if len(logLines) > 0 {
		if isAMQP {
			fmt.Fprintf(&sb, "-# **Tokens:** %d | **Other:** %d\n", tokenCount, noTokenCount)
		} else {
			fmt.Fprintf(&sb, "-# **Tokens:** %d\n", tokenCount)
		}
		for _, line := range logLines {
			sb.WriteString(line)
			sb.WriteString("\n")
		}
	} else {
		if isAMQP {
			fmt.Fprintf(&sb, "-# **Tokens:** %d | **Other:** %d\n", tokenCount, noTokenCount)
		} else {
			fmt.Fprintf(&sb, "-# **Tokens:** %d\n", tokenCount)
		}
		sb.WriteString("-# *No recorded reactions yet.*")
	}

	content := sb.String()
	edited := false

	if existingMsgID != "" {
		if err := e.EditFollowup(existingMsgID, dc.Message{Content: content}); err == nil {
			edited = true
		} else {
			contract.mutex.Lock()
			if b := contract.Boosters[userID]; b != nil {
				b.NonTokenMsgID = ""
			}
			contract.mutex.Unlock()
		}
	}

	if !edited {
		msg, err := e.FollowupMessage(dc.Message{
			Content:   content,
			Ephemeral: true,
		})
		if err == nil && msg != nil {
			contract.mutex.Lock()
			if b := contract.Boosters[userID]; b != nil {
				b.NonTokenMsgID = msg.ID
			}
			contract.mutex.Unlock()
		}
	}
}

func buttonReactionNonToken(e *dc.ComponentEvent, contract *Contract, userID string) {
	if !UserInContract(contract, userID) {
		return
	}

	now := time.Now()
	contract.mutex.Lock()
	if booster, ok := contract.Boosters[userID]; ok {
		booster.NonTokenReactionTimes = append(booster.NonTokenReactionTimes, now)
	}
	contract.mutex.Unlock()

	guildID := e.GuildID()
	if guildID == "" && len(contract.Location) > 0 {
		guildID = contract.Location[0].GuildID
	}

	if guildID != "" {
		amqpURL := guildstate.GetGuildSettingString(guildID, "amqp_url")
		if amqpURL != "" {
			PublishAMQPNonToken(guildID, amqpURL, contract.ContractID, contract.CoopID, AMQPNonTokenMessage{
				Event:      "non_token",
				ContractID: contract.ContractID,
				CoopID:     contract.CoopID,
				UserID:     userID,
				Nick:       contract.Boosters[userID].Nick,
				Time:       now,
			})
		}
	}

	sendOrUpdateUserReactionSummary(e, contract, userID)
}
