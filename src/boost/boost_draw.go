package boost

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

// Return the number of tokens received by the user from the token log
// This includes farmed tokens
func getTokensReceivedFromLog(contract *Contract, userID string) int {
	var tokensReceived = 0
	for _, logEntry := range contract.TokenLog {
		if logEntry.ToUserID == userID {
			tokensReceived += logEntry.Quantity
			if logEntry.FromUserID == logEntry.ToUserID && logEntry.Boost {
				// Banker boosted tokens are not counted as received
				tokensReceived -= logEntry.Quantity
			}
		}
	}
	return tokensReceived
}

func getTokensSentFromLog(contract *Contract, userID string) int {
	var tokensSent = 0
	for _, logEntry := range contract.TokenLog {
		if logEntry.FromUserID == userID && logEntry.FromUserID != logEntry.ToUserID {
			tokensSent += logEntry.Quantity
		}
	}
	return tokensSent
}

func buildTokenTotalsFromLog(contract *Contract) (map[string]int, map[string]int, map[string]float64, int) {
	receivedByUser := make(map[string]int, len(contract.Boosters))
	sentByUser := make(map[string]int, len(contract.Boosters))
	tvalByUser := make(map[string]float64, len(contract.Boosters))
	singleTokenEntries := 0

	for _, logEntry := range contract.TokenLog {
		if logEntry.Quantity == 1 || logEntry.Quantity == 2 {
			singleTokenEntries += logEntry.Quantity
		}

		receivedByUser[logEntry.ToUserID] += logEntry.Quantity
		if logEntry.FromUserID == logEntry.ToUserID && logEntry.Boost {
			// Banker boosted tokens are not counted as received.
			receivedByUser[logEntry.ToUserID] -= logEntry.Quantity
		}

		if logEntry.FromUserID != logEntry.ToUserID {
			sentByUser[logEntry.FromUserID] += logEntry.Quantity
			tval := bottools.GetTokenValue(logEntry.Time.Sub(contract.StartTime).Seconds(), contract.EstimatedDuration.Seconds()) * float64(logEntry.Quantity)
			tvalByUser[logEntry.FromUserID] += tval
			tvalByUser[logEntry.ToUserID] -= tval
		}
	}

	return receivedByUser, sentByUser, tvalByUser, singleTokenEntries
}

func getSinkIcon(contract *Contract, b *Booster, sinkTokenBalance int) string {
	if contract.Banker.CurrentBanker != b.UserID {
		return ""
	}

	if b.BoostState == BoostStateBoosted {
		sinkTokenBalance -= b.TokensWanted
	}

	return fmt.Sprintf("%s[%d] %s", contract.TokenStr, sinkTokenBalance, ei.GetBotEmojiMarkdown("tvalrip"))
}

// hasRenderableBannerURL reports whether a banner URL is one Discord will
// accept inside a media gallery. When the BannerURL config field is unset,
// UpdateBannerURL still builds a bare filename, and Discord rejects the whole
// message with URL_TYPE_INVALID_URL rather than dropping just the image, which
// leaves the boost list unposted.
func hasRenderableBannerURL(bannerURL string) bool {
	parsed, err := url.Parse(bannerURL)
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// DrawBoostList will draw the boost list for the contract
func DrawBoostList(contract *Contract) []dc.LayoutComponent {
	return DrawBoostListCustom(contract, true)
}

// DrawBoostListUncompacted will draw the full boost list message without early and late compaction
func DrawBoostListUncompacted(contract *Contract) []dc.LayoutComponent {
	return DrawBoostListCustom(contract, false)
}

// DrawPureBoostList will draw only the pure boost list without headers, banners, compaction, or guidance
func DrawPureBoostList(contract *Contract) []dc.LayoutComponent {
	var components []dc.LayoutComponent
	var builder strings.Builder
	now := time.Now()
	receivedByUser, sentByUser, tvalByUser, _ := buildTokenTotalsFromLog(contract)

	if contract.State == ContractStateWaiting {
		for _, element := range contract.Order {
			if b, ok := contract.Boosters[element]; ok {
				if b.BoostState == BoostStateUnboosted || b.BoostState == BoostStateTokenTime {
					if contract.Style&ContractFlagBanker != 0 {
						changeContractState(contract, ContractStateBanker)
					} else if contract.Style&ContractFlagFastrun != 0 {
						changeContractState(contract, ContractStateFastrun)
					}
					break
				}
			}
		}
	}

	if contract.State == ContractStateSignup {
		builder.WriteString("## Sign-up List\n")
	} else {
		builder.WriteString("## Boost List\n")
	}

	renderBoosterLines(contract, contract.Order, 1, receivedByUser, sentByUser, tvalByUser, now, false, &builder, &components)

	if builder.Len() != 0 {
		components = append(components, dc.TextDisplay{
			Content: builder.String(),
		})
	}
	return components
}

// DrawBoostListCustom will draw the boost list for the contract, optionally compacting early and late boosters
func DrawBoostListCustom(contract *Contract, compact bool) []dc.LayoutComponent {
	var components []dc.LayoutComponent
	var header strings.Builder
	var currentTval float64
	//var outputStr string
	var afterListStr strings.Builder
	now := time.Now()
	receivedByUser, sentByUser, tvalByUser, singleTokenEntries := buildTokenTotalsFromLog(contract)
	tokenStr := contract.TokenStr
	divider := true
	spacing := dc.SeparatorSpacingSmall

	targetTval := GetTargetTval(contract.SeasonalScoring, contract.EstimatedDuration.Minutes(), float64(contract.MinutesPerToken))

	var bannerItem dc.MediaItem

	if contract.BannerURL == "" {
		UpdateBannerURL(contract)
	}

	if contract.Description == "" || contract.PredictionSignup {
		header.WriteString("# Contract Interest List\n")
	} else if hasRenderableBannerURL(contract.BannerURL) {
		bannerItem.URL = contract.BannerURL
		components = append(components, dc.MediaGallery{
			Items: []dc.MediaItem{
				bannerItem,
			},
		},
		)
	}

	contract.LastInteractionTime = now

	saveData(contract.ContractHash)
	if contract.EggEmoji == "" {
		contract.EggEmoji = FindEggEmoji(contract.EggName)
	}

	if contract.Description != "" && !contract.PredictionSignup {
		fmt.Fprintf(&header, "## CoopID: [%s](%s/%s/%s)\n", contract.CoopID, "https://eicoop-carpet.netlify.app", contract.ContractID, contract.CoopID)
	}
	if !contract.PredictionSignup {
		if len(contract.Boosters) != contract.CoopSize {
			fmt.Fprintf(&header, "## - %d/%d\n", len(contract.Boosters), contract.CoopSize)
		}
	} else {
		if len(contract.PredictionInfo) > 0 {
			for _, pi := range contract.PredictionInfo {
				count := 0
				anyCount := 0
				tsCounts := make(map[string]int)
				for _, b := range contract.Boosters {
					if slices.Contains(b.Availability.Contract, pi.ContractID) {
						count++
						if slices.Contains(b.Availability.Timeslots, "all") || len(b.Availability.Timeslots) == len(availabilityTimeLabels) {
							anyCount++
						} else {
							for _, ts := range b.Availability.Timeslots {
								tsCounts[ts]++
							}
						}
					}
				}
				fmt.Fprintf(&header, "%s **%s**: %d interested\n", ei.FindEggEmoji(pi.EggName), ei.NormalizePlayerNameForDisplay(pi.Name), count)

				var tsStrings []string
				if anyCount > 0 {
					tsStrings = append(tsStrings, fmt.Sprintf("Any: %d", anyCount))
				}
				for _, k := range availabilitySortedTimeKeys {
					if c := tsCounts[k]; c > 0 {
						tsStrings = append(tsStrings, fmt.Sprintf("%s: %d", availabilityTimeLabels[k], c))
					}
				}
				if len(tsStrings) > 0 {
					fmt.Fprintf(&header, "-# _  _ ↳ %s\n", strings.Join(tsStrings, ", "))
				}
			}
			fmt.Fprintf(&header, "-# Specify via %s\n", bottools.GetFormattedCommand("availability"))

		}
	}
	if contract.State == ContractStateSignup && contract.PlannedStartTime.After(now) && contract.PlannedStartTime.Before(now.Add(7*24*time.Hour)) {
		fmt.Fprintf(&header, "## Planned Start Time: <t:%d:f>\n", contract.PlannedStartTime.Unix())
	}

	if contract.Description != "" {
		if len(contract.Boosters) != contract.CoopSize || contract.State == ContractStateSignup {
			if contract.BoostOrder == ContractOrderCustom {
				fmt.Fprintf(&header, "### Custom Boost Ordering is %s\n", getBoostOrderString(contract))
			} else {
				fmt.Fprintf(&header, "### Boost ordering is %s\n", getBoostOrderString(contract))
			}
			if contract.Style&ContractFlag4Tokens != 0 {
				fmt.Fprintf(&header, ">  4️⃣%s boosting for everyone!\n", contract.TokenStr)
			} else if contract.Style&ContractFlag6Tokens != 0 {
				fmt.Fprintf(&header, ">  6️⃣%s boosting for everyone!\n", contract.TokenStr)
			} else if contract.Style&ContractFlag8Tokens != 0 {
				fmt.Fprintf(&header, ">  8️⃣%s boosting for everyone!\n", contract.TokenStr)
			} else if contract.Style&ContractFlagThresholdTokens != 0 {
				x := contract.ThresholdTokensX
				y := contract.ThresholdTokensY
				a := contract.ThresholdTokensA
				if x == 0 && y == 0 && a == 0 {
					x = 4
					y = 5
					a = 70
				}
				fmt.Fprintf(&header, ">  📊 %d %s for >= %d TE, %d %s < %d TE\n", x, contract.TokenStr, a, y, contract.TokenStr, a)
			}
		}
	}
	if len(contract.CreatorID) > 0 {
		fmt.Fprintf(&header, "> Coordinator: <@%s>\n", contract.CreatorID[0])
	}
	if contract.Location[0].GuildContractRole.ID != "" {
		fmt.Fprintf(&header, "> Team Role: %s\n", contract.Location[0].RoleMention)
	}
	if contract.State == ContractStateSignup {
		if isTBDCoopID(contract.CoopID) {
			cmdLink := bottools.GetFormattedCommand("change contract coop-id")
			if cmdLink == "" {
				cmdLink = "`/change contract coop-id`"
			}
			fmt.Fprintf(&header, "\n⚠️ **Coop ID is set to TBD. You must change the coop-id (%s) before starting the contract.**\n", cmdLink)
		}
		if contract.Style&ContractFlagBanker != 0 {
			if contract.Banker.BoostingSinkUserID != "" {
				sinkName := contract.Banker.BoostingSinkUserID
				if b := contract.Boosters[contract.Banker.BoostingSinkUserID]; b != nil {
					sinkName = b.Mention
				}
				fmt.Fprintf(&header, "> * During boosting send all tokens to **%s**\n", sinkName)
				switch contract.Banker.SinkBoostPosition {
				case SinkBoostFirst:
					fmt.Fprint(&header, ">  * Banker boosts **First**\n")
				case SinkBoostLast:
					fmt.Fprint(&header, ">  * Banker boosts **Last**\n")
				default:
					fmt.Fprint(&header, ">  * Banker follows normal boost order\n")
				}

			} else {
				fmt.Fprintf(&header, "> * **Contract cannot start**. Banker required for boosting phase.\n")
			}
		}
		if contract.Banker.PostSinkUserID != "" {
			sinkName := contract.Banker.PostSinkUserID
			if b := contract.Boosters[contract.Banker.PostSinkUserID]; b != nil {
				sinkName = b.Mention
			}
			fmt.Fprintf(&header, "> * After contract boosting send all tokens to **%s**\n", sinkName)
		}
	}
	if contract.Style&ContractStyleFastrun != 0 && contract.Banker.PostSinkUserID != "" {
		if contract.State != ContractStateSignup && contract.Boosters[contract.Banker.PostSinkUserID] != nil {
			fmt.Fprintf(&header, "> Post Contract Sink: **%s**\n", contract.Boosters[contract.Banker.PostSinkUserID].DisplayName())
		}
	}

	if contract.State != ContractStateSignup && contract.State != ContractStateCompleted {
		/*
			(0.101332 * GG + 1/TokenTimer) * AllPlayers
			TokenTimer: Token Timer in minutes
			GG: 2 for all Generous Gifts, 1 + (UltraPlayers/AllPlayers) for Ultra GG, 1 for normal day
			UltraPlayers: Number of players in coop with ultra
			AllPlayers: size of coop

			0.144803 is rate with epic rainstick and habs full
		*/
		gg, ugg, _ := ei.GetGenerousGiftEvent()
		ggicon := ""
		if gg > 1.0 {
			ggicon = " " + ei.GetBotEmojiMarkdown("std_gg")
		}
		if ugg > 1.0 && contract.UltraCount > 0 {
			// farmers with ultra
			//gg = ugg + (float64(contract.UltraCount) / float64(contract.CoopSize))
			ggicon = " " + ei.GetBotEmojiMarkdown("ultra_gg")
		}

		//timerTokensSinceStart := math.Floor(float64(time.Since(contract.StartTime).Minutes()) / float64(float64(contract.MinutesPerToken)))
		//estTPM := (float64(0.101332)*gg + timerTokensSinceStart/time.Since(contract.StartTime).Minutes()) * float64(contract.CoopSize)

		elapsedMinutes := max(1.0, now.Sub(contract.StartTime).Minutes())
		contract.TokensPerMinute = float64(singleTokenEntries) / elapsedMinutes / float64(max(1, len(contract.Boosters)))
		fmt.Fprintf(&header, "> %s/min/player: %2.3f %s\n", contract.TokenStr, contract.TokensPerMinute, ggicon)
	}

	// Current tval
	if contract.State != ContractStateSignup {
		if contract.EstimatedDuration == 0 {
			c := ei.EggIncContractsAll[contract.ContractID]
			if c.ID != "" {
				contract.EstimatedDuration = c.EstimatedDuration
			}
		}
		if targetTval != 0.0 {
			currentTval = bottools.GetTokenValue(now.Sub(contract.StartTime).Seconds(), contract.EstimatedDuration.Seconds())
			fmt.Fprintf(&header, "> TVal: 🎯%2.2f 📉%2.2f\n", targetTval, currentTval)
		}
	}

	if !contract.EstimateUpdateTime.IsZero() {
		fmt.Fprintf(&header, "> **Completion Time: <t:%d:f>**\n", contract.StartTime.Add(contract.EstimatedDuration).Unix())
		fmt.Fprintf(&header, "> Duration: %v\n", contract.EstimatedDuration)
	}

	components = append(components, dc.TextDisplay{
		Content: header.String(),
	})

	var builder strings.Builder

	switch contract.State {
	case ContractStateBanker:
		if contract.Banker.CurrentBanker == "" {
			if contract.Banker.PostSinkUserID != "" {
				contract.Banker.CurrentBanker = contract.Banker.PostSinkUserID
			}
		}
		if contract.Banker.CurrentBanker != "" {
			sinkName := contract.Banker.CurrentBanker
			if b := contract.Boosters[contract.Banker.CurrentBanker]; b != nil {
				sinkName = b.DisplayName()
			}
			fmt.Fprintf(&afterListStr, "\n## Send all tokens to %s\n", sinkName)
		}

	default:
	}

	// Add chicken run links if there are active CR messages. Color reflects worst missing percent
	// across all requesters: red >33.5%, yellow >0%, skipped if all runs complete.
	if len(contract.CRMessageIDs) > 0 {
		worstMissingPct := 0.0
		for _, id := range contract.Order {
			b := contract.Boosters[id]
			if b == nil || b.RunChickensTime.IsZero() {
				continue
			}
			if pct := crMissingPct(contract, id); pct > worstMissingPct {
				worstMissingPct = pct
			}
		}

		if worstMissingPct > 0 {
			var links []string
			for channelID, messageID := range contract.CRMessageIDs {
				guildID := ""
				for _, loc := range contract.Location {
					if loc.ChannelID == channelID {
						guildID = loc.GuildID
						break
					}
				}
				links = append(links, fmt.Sprintf("[**CR**](https://discord.com/channels/%s/%s/%s)", guildID, channelID, messageID))
			}
			emoji := "🟨"
			if worstMissingPct > 33.5 {
				emoji = "🟥"
			}
			fmt.Fprintf(&afterListStr, "\n%s Chicken Runs: %s %s\n", ei.GetBotEmojiMarkdown("icon_chicken_run"), emoji, strings.Join(links, ", "))
		}
	}

	var earlyList strings.Builder
	var lateList strings.Builder

	offset := 1

	// Some actions result in an unboosted farmer with the contract state still unset

	if contract.State == ContractStateWaiting {
		//set unboosted to true if any boosters are unboosted
		for _, element := range contract.Order {
			var b, ok = contract.Boosters[element]
			if ok {
				if b.BoostState == BoostStateUnboosted || b.BoostState == BoostStateTokenTime {
					if contract.Style&ContractFlagBanker != 0 {
						changeContractState(contract, ContractStateBanker)
					} else if contract.Style&ContractFlagFastrun != 0 {
						changeContractState(contract, ContractStateFastrun)
					} else {
						panic("Invalid contract style")
					}
					break
				}
			}
		}
	}

	showBoostedNums := 6 // Try to show at least 6 previously boosted
	windowSize := 10     // Number lines to show a single booster

	// If the contract has been completed for 15 minutes then just show the sink without the entire list
	if contract.State == ContractStateCompleted && now.Sub(contract.EndTime) > 15*time.Minute {
		//builder.WriteString("## Boost\n")
		if contract.Banker.CurrentBanker == "" {
			builder.WriteString("\nNo volunteer sink for this contract, hold your tokens.\n")
		} else {
			b := contract.Boosters[contract.Banker.CurrentBanker]
			name := boosterDisplayNameWithEIName(b, false)

			sinkIcon := getSinkIcon(contract, b, receivedByUser[b.UserID]-sentByUser[b.UserID])
			fmt.Fprintf(&builder, "\n%s  %s\n", name, sinkIcon)
		}
	} else {
		if contract.State == ContractStateSignup {
			builder.WriteString("## Sign-up List\n")
		} else {
			builder.WriteString("## Boost List\n")
		}

		orderSubset := contract.Order
		if compact && contract.State != ContractStateSignup && len(contract.Order) >= (windowSize+2) {
			currentIdx := contract.currentBoosterOrderIndex()
			if currentIdx < 0 {
				currentIdx = 0
			}
			// extract 10 elements around the current booster
			var start = currentIdx - showBoostedNums
			var end = currentIdx + (windowSize - showBoostedNums)

			if start < 0 {
				// add the absolute value of start to end
				end += -start
				start = 0
			}
			if end > len(contract.Order) {
				start -= end - len(contract.Order)
				end = len(contract.Order)
			}

			// If either edge would contain exactly one booster, keep it in the mid list.
			if start == 1 {
				start = 0
			}
			if len(contract.Order)-end == 1 {
				end = len(contract.Order)
			}

			earlyList.WriteString(buildCompactRange(contract, contract.Order[0:start], 1, start, true, true, true, receivedByUser, sentByUser, tvalByUser))
			lateList.WriteString(buildCompactRange(contract, contract.Order[end:len(contract.Order)], end+1, len(contract.Order), false, false, false, receivedByUser, sentByUser, tvalByUser))

			orderSubset = contract.Order[start:end]
			offset = start + 1
		}

		if earlyList.Len() > 0 {
			components = append(components, dc.TextDisplay{
				Content: earlyList.String(),
			})
		}

		renderBoosterLines(contract, orderSubset, offset, receivedByUser, sentByUser, tvalByUser, now, contract.State == ContractStateSignup, &builder, &components)

		if contract.State == ContractStateSignup && len(contract.WaitlistBoosters) > 0 {
			// Loop through the waitlist and list waitlist folks
			builder.WriteString("\n### Backups\n")
			for _, userID := range contract.WaitlistBoosters {
				if bottools.IsValidDiscordID(userID) {
					builder.WriteString("<@")
					builder.WriteString(userID)
					builder.WriteString("> ")
				} else {
					builder.WriteString(userID)
					builder.WriteString(" ")
				}
			}
			components = append(components, dc.TextDisplay{
				Content: builder.String(),
			})
			builder.Reset()

			components = append(components, dc.Separator{
				Divider: divider,
				Spacing: spacing,
			})

		}

		if builder.Len() != 0 {
			components = append(components, dc.TextDisplay{
				Content: builder.String(),
			})
			builder.Reset()
		}
		if lateList.Len() > 0 {
			components = append(components, dc.TextDisplay{
				Content: lateList.String(),
			})
		}
		components = append(components, dc.Separator{
			Divider: divider,
			Spacing: spacing,
		})

		if afterListStr.Len() != 0 {
			components = append(components, dc.TextDisplay{
				Content: afterListStr.String(),
			})
			components = append(components, dc.Separator{
				Divider: divider,
				Spacing: spacing,
			})
		}
	}

	var guidanceStr strings.Builder
	showTimedGuidance := now.Before(contract.HelpGuidanceUntil)
	// Add reaction guidance to the bottom of this list
	switch contract.State {
	case ContractStateFastrun:
		if showTimedGuidance {
			guidanceStr.WriteString("\n")
			guidanceStr.WriteString("> -# Active Booster: ")
			guidanceStr.WriteString(boostIcon)
			guidanceStr.WriteString(" when boosting. \n")
			guidanceStr.WriteString("> -# Anyone: ")
			guidanceStr.WriteString(tokenStr)
			guidanceStr.WriteString(" when sending tokens. ❓ Help under Boost Menu.\n")
			if contract.CoopSize != len(contract.Order) {
				guidanceStr.WriteString("-# > Use pinned message or add 🧑‍🌾 reaction to join this list and set boost ")
				guidanceStr.WriteString(tokenStr)
				guidanceStr.WriteString(" wanted.\n")
			}
			totalContentLength := guidanceStr.Len()
			for _, component := range components {
				if textDisplay, ok := component.(dc.TextDisplay); ok {
					totalContentLength += len(textDisplay.Content)
				}
			}
			if totalContentLength < 3000 {
				builder.WriteString(guidanceStr.String())
			}
		}

	case ContractStateBanker:
		if showTimedGuidance {
			if contract.PlayStyle != ContractPlaystyleLeaderboard {
				guidanceStr.WriteString("\n")
				guidanceStr.WriteString("> ")
				guidanceStr.WriteString(tokenStr)
				guidanceStr.WriteString(" when sending tokens to the Banker")
				runReady, _, _ := ei.GetBotEmoji("runready")

				guidanceStr.WriteString(".\n")
				guidanceStr.WriteString("-# > ")
				guidanceStr.WriteString(runReady)
				guidanceStr.WriteString(" when you're ready for others to run chickens on your farm.\n")
				guidanceStr.WriteString("-# > 💰 is used by the Banker to send the requested number of tokens to the booster.\n")
				guidanceStr.WriteString("-# > -When active Booster is sent tokens by the Banker they are marked as boosted.\n")
				guidanceStr.WriteString("-# > -Adjust the number of boost tokens you want by adding a 6️⃣ to 🔟 reaction to the boost list message.\n")
			}
			if contract.CoopSize != len(contract.Order) {
				guidanceStr.WriteString("-# > Use pinned message or add 🧑‍🌾 reaction to join this list and set boost ")
				guidanceStr.WriteString(tokenStr)
				guidanceStr.WriteString(" wanted.\n")
			}
			// Sum the Content lengths of the components for this length test
			// If the length of the builder is less than 1900 characters, add the guidanceStr
			// to the builder
			totalContentLength := guidanceStr.Len()
			for _, component := range components {
				if textDisplay, ok := component.(dc.TextDisplay); ok {
					totalContentLength += len(textDisplay.Content)
				}
			}
			if totalContentLength < 3000 {
				builder.WriteString(guidanceStr.String())
			}
		}

	case ContractStateWaiting:
		coopTvalStr := calculateTokenValueCoopLog(contract, contract.EstimatedDuration)
		components = append(components, dc.TextDisplay{
			Content: coopTvalStr,
		})
		components = append(components, dc.Separator{
			Divider: divider,
			Spacing: spacing,
		})
		guidanceStr.WriteString("-# > Waiting for other(s) to join...\n")
		guidanceStr.WriteString("-# > Use pinned message or add 🧑‍🌾 reaction to join this list and set boost ")
		guidanceStr.WriteString(tokenStr)
		guidanceStr.WriteString(" wanted.\n")
		totalContentLength := guidanceStr.Len()
		for _, component := range components {
			if textDisplay, ok := component.(dc.TextDisplay); ok {
				totalContentLength += len(textDisplay.Content)
			}
		}
		if totalContentLength < 3000 {
			builder.WriteString(guidanceStr.String())
		}

	case ContractStateCompleted:
		coopTvalStr := calculateTokenValueCoopLog(contract, contract.EstimatedDuration)
		components = append(components, dc.TextDisplay{
			Content: coopTvalStr,
		})
		components = append(components, dc.Separator{
			Divider: divider,
			Spacing: spacing,
		})
		t1 := contract.EndTime
		t2 := contract.StartTime
		duration := t1.Sub(t2)
		builder.WriteString("\n")
		fmt.Fprintf(&builder, "Contract boosting complete in %s with a rate of %2.3g %s/min\n", duration.Round(time.Second), contract.TokensPerMinute, contract.TokenStr)

		sinkID := contract.Banker.CurrentBanker
		if sinkID != "" {
			b := contract.Boosters[sinkID]
			sinkName := boosterDisplayNameWithEIName(b, false)
			builder.WriteString("##  Send every ")
			builder.WriteString(tokenStr)
			builder.WriteString(" to our sink ")
			builder.WriteString(sinkName)
			builder.WriteString("\n")
		}
	}

	if builder.Len() != 0 {
		components = append(components, dc.TextDisplay{
			Content: builder.String(),
		})
		builder.Reset()
	}

	return components
}

func customOrderHasTEAndIHR(contract *Contract) (hasTE bool, hasIHR bool) {
	if contract.BoostOrder != ContractOrderCustom {
		return false, false
	}
	var walk func(c customCriterion)
	walk = func(c customCriterion) {
		if c.isConditional {
			if c.thenCrit != nil {
				walk(*c.thenCrit)
			}
			if c.elseCrit != nil {
				walk(*c.elseCrit)
			}
			return
		}
		switch c.critType {
		case CritTE:
			hasTE = true
		case CritIHR:
			hasIHR = true
		}
	}
	for _, line := range contract.CustomOrderLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		walk(parseCustomCriterion(trimmed))
	}
	return hasTE, hasIHR
}

func getSortRate(contract *Contract, b *Booster, includeTokenAsk bool, tvalByUser map[string]float64) string {
	var parts []string
	if contract.State == ContractStateSignup {
		if contract.BoostOrder == ContractOrderELR {
			parts = append(parts, fmt.Sprintf("**ELR:%2.3f**", b.ArtifactSet.LayRate))
		}
		if contract.BoostOrder == ContractOrderOptimized {
			rate := optimizedBoosterDeliveryRate(b)
			tok := b.TokensWanted
			if len(contract.Order) > 0 && contract.Order[len(contract.Order)-1] == b.UserID {
				parts = append(parts, fmt.Sprintf("**%d+t %2.2f/t**", tok, smithRatio(rate, tok)))
			} else {
				parts = append(parts, fmt.Sprintf("**%dt %2.2f/t**", tok, smithRatio(rate, tok)))
			}
		}
		if includeTokenAsk && contract.BoostOrder == ContractOrderTokenAsk {
			parts = append(parts, fmt.Sprintf("**Ask:%d**", b.TokensWanted))
		}

		showTE := contract.BoostOrder == ContractOrderTE || contract.BoostOrder == ContractOrderTEFuzzy
		showIHR := contract.BoostOrder == ContractOrderIHR || contract.BoostOrder == ContractOrderIHRFuzzy
		if contract.BoostOrder == ContractOrderCustom {
			hasTE, hasIHR := customOrderHasTEAndIHR(contract)
			showTE = hasTE
			showIHR = hasIHR
		}

		if showTE {
			if b.TECount == -1 {
				if bottools.IsValidDiscordID(b.UserID) {
					parts = append(parts, "**TE:🛜**")
				} else {
					parts = append(parts, "**TE:0**")
				}
			} else {
				parts = append(parts, fmt.Sprintf("**TE:%d**", b.TECount))
			}
		}
		if showIHR {
			prefix := "IHR:"
			precision := 2
			if len(contract.Order) > 40 || len(contract.Boosters) > 40 {
				prefix = ""
				precision = 1
			}
			if b.IHRRate == 0 {
				if bottools.IsValidDiscordID(b.UserID) {
					parts = append(parts, fmt.Sprintf("**%s🛜**", prefix))
				} else {
					parts = append(parts, fmt.Sprintf("**%s0**", prefix))
				}
			} else {
				mult := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.*f", precision, b.IHRRate/DefaultLeggyIHR), "0"), ".")
				parts = append(parts, fmt.Sprintf("**%s%sx**", prefix, mult))
			}
		}
	}
	if (contract.State == ContractStateBanker || contract.State == ContractStateFastrun) && contract.PlayStyle != ContractPlaystyleChill {
		parts = append(parts, fmt.Sprintf("*∆:%2.2f*", tvalByUser[b.UserID]))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ") + " "
}

func formatCompactBooster(contract *Contract, b *Booster, includeTokenAsk bool, receivedByUser, sentByUser map[string]int, tvalByUser map[string]float64) string {
	sortRate := getSortRate(contract, b, includeTokenAsk, tvalByUser)
	sinkIcon := getSinkIcon(contract, b, receivedByUser[b.UserID]-sentByUser[b.UserID])
	name := b.DisplayName()
	if b.BoostState == BoostStateBoosted {
		return fmt.Sprintf("~~%s~~%s%s", name, sortRate, sinkIcon)
	}
	return fmt.Sprintf("%s(%d)%s%s", name, b.TokensWanted, sortRate, sinkIcon)
}

func buildCompactRange(contract *Contract, order []string, startNum int, endNum int, includeTokenAsk bool, keepLast bool, trailingNewline bool, receivedByUser, sentByUser map[string]int, tvalByUser map[string]float64) string {
	if len(order) == 0 {
		return ""
	}

	parts := make([]string, 0, len(order))
	for _, element := range order {
		b, ok := contract.Boosters[element]
		if !ok {
			continue
		}
		parts = append(parts, formatCompactBooster(contract, b, includeTokenAsk, receivedByUser, sentByUser, tvalByUser))
	}
	if len(parts) == 0 {
		return ""
	}

	rangeLabel := fmt.Sprintf("%d", startNum)
	if startNum != endNum {
		rangeLabel = fmt.Sprintf("%d-%d", startNum, endNum)
	}

	var listStr string
	if len(parts) > 10 {
		if keepLast {
			// Keep the last 3 elements (e.g. for Early List)
			lastThree := parts[len(parts)-3:]
			middleCount := len(parts) - 3
			listStr = fmt.Sprintf("... (%d more) ..., %s", middleCount, strings.Join(lastThree, ", "))
		} else {
			// Keep the first 3 elements (e.g. for Late List)
			firstThree := parts[:3]
			middleCount := len(parts) - 3
			listStr = fmt.Sprintf("%s, ... (%d more) ...", strings.Join(firstThree, ", "), middleCount)
		}
	} else {
		listStr = strings.Join(parts, ", ")
	}

	output := fmt.Sprintf("%s: %s", rangeLabel, listStr)
	if trailingNewline {
		output += "\n"
	}
	return output
}

// boosterDisplayNameWithEIName returns the booster's display name (or mention when
// useMentions is true) with "/<EggIncName>" appended when an in-game name is set
// and differs from the booster's display name.
func boosterDisplayNameWithEIName(b *Booster, useMentions bool) string {
	if b == nil {
		return ""
	}
	displayName := b.DisplayName()
	name := displayName
	if useMentions && b.Mention != "" {
		name = b.Mention
	}
	einame := farmerstate.GetEggIncName(b.UserID)
	if einame != "" && !strings.EqualFold(strings.TrimSpace(bottools.UnescapeDiscordMarkdown(displayName)), strings.TrimSpace(einame)) {
		name += "/" + einame
	}
	return name
}

func renderBoosterLines(contract *Contract, orderSubset []string, offset int, receivedByUser, sentByUser map[string]int, tvalByUser map[string]float64, now time.Time, useMentions bool, builder *strings.Builder, components *[]dc.LayoutComponent) {
	activeBoosterID := contract.currentBoosterID()
	diamond, _, _ := ei.GetBotEmoji("trophy_diamond")
	habFull, _, _ := ei.GetBotEmoji("hab_full")
	tokenStr := contract.TokenStr

	for i, element := range orderSubset {
		var prefix = " - "
		if contract.State != ContractStateSignup || contract.BoostOrder == ContractManualOrder {
			prefix = fmt.Sprintf("%2d - ", i+offset)
		}
		var b, ok = contract.Boosters[element]
		if ok {
			name := boosterDisplayNameWithEIName(b, useMentions)
			var server = ""
			var currentStartTime = fmt.Sprintf(" <t:%d:R> ", b.StartTime.Unix())
			if len(contract.Location) > 1 {
				server = fmt.Sprintf(" (%s) ", b.GuildName)
			}
			var chickenStr = ""
			if !b.RunChickensTime.IsZero() {
				chickenStr = fmt.Sprintf(" - <t:%d:R>%s", b.RunChickensTime.Unix(), ei.GetBotEmojiMarkdown("icon_chicken_run"))
			}

			b.TokensReceived = receivedByUser[b.UserID]

			countStr, signupCountStr := getTokenCountString(tokenStr, b.TokensWanted, b.TokensReceived)
			if b.UserID == contract.Banker.CurrentBanker {
				b.TokensReceived = receivedByUser[b.UserID] - sentByUser[b.UserID]
				if b.BoostState != BoostStateBoosted {
					countStr, signupCountStr = getTokenCountString(tokenStr, b.TokensWanted, 0)
				}
			}

			sortRate := getSortRate(contract, b, false, tvalByUser)
			sinkIcon := getSinkIcon(contract, b, receivedByUser[b.UserID]-sentByUser[b.UserID])
			isActiveTokenBooster := b.BoostState == BoostStateTokenTime && b.UserID == activeBoosterID

			deflStr := ""
			if contract.State == ContractStateSignup &&
				(contract.PlayStyle == ContractPlaystyleFastrun || contract.PlayStyle == ContractPlaystyleLeaderboard) {
				for _, a := range b.ArtifactSet.Artifacts {
					if a.Type == "Deflector" && a.Quality != "" && a.Quality != "NONE" {
						deflStr = ei.GetBotEmojiMarkdown("defl_" + a.Quality)
						break
					}
				}
			}

			if contract.State == ContractStateBanker {
				switch b.BoostState {
				case BoostStateUnboosted:
					fmt.Fprintf(builder, "%s %s%s%s%s%s%s\n", prefix, name, deflStr, signupCountStr, sortRate, sinkIcon, server)
				case BoostStateTokenTime:
					if isActiveTokenBooster {
						fmt.Fprintf(builder, "%s ➡️ **%s**%s %s%s%s%s%s\n", prefix, name, deflStr, signupCountStr, sortRate, currentStartTime, sinkIcon, server)
					} else {
						fmt.Fprintf(builder, "%s **%s**%s %s%s%s%s%s\n", prefix, name, deflStr, signupCountStr, sortRate, currentStartTime, sinkIcon, server)
					}
				case BoostStateBoosted:
					boostingString := formatBoostingStatus(b, now, diamond, habFull)
					fmt.Fprintf(builder, "%s ~~%s~~%s%s  %s %s%s%s%s\n", prefix, name, deflStr, sortRate, contract.Boosters[element].Duration.Round(time.Second), sinkIcon, boostingString, chickenStr, server)
				}
			} else {
				switch b.BoostState {
				case BoostStateUnboosted:
					fmt.Fprintf(builder, "%s %s%s%s%s%s\n", prefix, name, deflStr, signupCountStr, sortRate, server)
				case BoostStateTokenTime:
					if isActiveTokenBooster && b.UserID == b.Name && b.AltController == "" && contract.State != ContractStateBanker {
						// Add a rocket for auto boosting
						fmt.Fprintf(builder, "%s ➡️ **%s**%s 🚀%s%s%s%s\n", prefix, name, deflStr, countStr, sortRate, currentStartTime, server)
					} else {
						if !b.BoostingTokenTimestamp.IsZero() {
							currentStartTime = fmt.Sprintf(" <t:%d:R> since ️T-0️⃣ / votes:%d", b.BoostingTokenTimestamp.Unix(), len(b.VotingList))
						}
						if isActiveTokenBooster {
							fmt.Fprintf(builder, "%s ➡️ **%s**%s %s%s%s%s\n", prefix, name, deflStr, countStr, sortRate, currentStartTime, server)
						} else {
							fmt.Fprintf(builder, "%s **%s**%s %s%s%s%s\n", prefix, name, deflStr, countStr, sortRate, currentStartTime, server)
						}
					}
				case BoostStateBoosted:
					boostingString := formatBoostingStatus(b, now, diamond, habFull)
					fmt.Fprintf(builder, "%s ~~%s~~%s%s  %s %s%s%s%s\n", prefix, name, deflStr, sortRate, contract.Boosters[element].Duration.Round(time.Second), sinkIcon, boostingString, chickenStr, server)
				}
			}
		}
		if builder.Len() > 3000 {
			*components = append(*components, dc.TextDisplay{
				Content: builder.String(),
			})
			builder.Reset()
		}
	}
}

func formatBoostingStatus(b *Booster, now time.Time, diamond, habFull string) string {
	if b == nil || !now.Before(b.EstEndOfBoost) {
		return ""
	}
	if b.RunChickensTime.IsZero() && now.Before(b.EstRequestChickenRuns) {
		return fmt.Sprintf(" %s<t:%d:R> / ", diamond, b.EstRequestChickenRuns.Unix())
	}
	return fmt.Sprintf(" %s<t:%d:R>", habFull, b.EstEndOfBoost.Unix())
}
