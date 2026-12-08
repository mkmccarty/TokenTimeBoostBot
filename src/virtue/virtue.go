package virtue

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/boost"
	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Virtue processes the virtue command with an encrypted or raw Egg Inc ID.
func Virtue(e dc.InteractionEvent, options dc.OptionValues, eiID string, okayToSave bool) {
	eggIncID := eiID
	if len(eggIncID) != 18 || eggIncID[:2] != "EI" {
		eggIncID = decryptEggIncID(eiID)
	}
	if eggIncID == "" || len(eggIncID) != 18 || eggIncID[:2] != "EI" {
		if cmd, ok := e.(*dc.CommandEvent); ok {
			boost.RequestEggIncIDModal(cmd, "virtue", options)
		}
		return
	}
	ExecuteVirtue(e, options, eggIncID, okayToSave)
}

// ExecuteVirtueTarget executes the /virtue display logic for a specific target user ID with optional notice.
func ExecuteVirtueTarget(e dc.InteractionEvent, options dc.OptionValues, eggIncID string, okayToSave bool, targetUserID string, notice string, actAsNotice ...string) {
	simulatedEgg := ei.Egg(-1)
	var components []dc.LayoutComponent

	var targetTE uint64 = 0
	if opt, ok := options.Int("simulate-shift"); ok {
		simulatedEgg = ei.Egg(opt)
		if opt2, ok2 := options.Uint("simulate-shift-target-te"); ok2 {
			targetTE = opt2
		}
	}
	compact := false
	if opt, ok := options.Bool("compact"); ok {
		compact = opt
		farmerstate.SetMiscSettingString(e.UserID(), "virtueCompactMode", fmt.Sprintf("%t", compact))
	} else {
		savedCompact := farmerstate.GetMiscSettingString(e.UserID(), "virtueCompactMode")
		if savedCompact != "" {
			compact, _ = strconv.ParseBool(savedCompact)
		}
	}
	exactEggs, _ := options.Bool("exact-eggs")

	// Quick reply to buy us some time
	ephemeral := e.ChannelID() == "571836573243539476" // ACO- #bot-commands

	_ = e.Defer(ephemeral)

	backup, _ := ei.GetFirstContactFromAPINoCache(eggIncID, targetUserID, okayToSave)
	if backup == nil {
		_ = e.Followup(dc.Message{
			Content:   "Unable to retrieve game data for this Egg Inc ID. Please verify your ID and try again.",
			Ephemeral: true,
		})
		return
	}

	farmerstate.SetFarmerBackupDetails(targetUserID, backup)

	avatarURL := ""
	if targetUserID != e.UserID() {
		altDiscordID := farmerstate.FindAltDiscordID(targetUserID, e.UserID())
		if altDiscordID != "" {
			avatarURL = bottools.GetDiscordAvatarURL(e.Client(), e.GuildID(), altDiscordID)
		}
	} else {
		avatarURL = e.AvatarURL()
		if avatarURL == "" && e.Client() != nil && e.GuildID() != "" {
			avatarURL = bottools.GetDiscordAvatarURL(e.Client(), e.GuildID(), targetUserID)
		}
	}

	actAsText := ""
	if len(actAsNotice) > 0 {
		actAsText = actAsNotice[0]
	}
	if len(backup.GetFarms()) > 0 {
		farm := backup.GetFarms()[0]
		if farm != nil {
			farmType := farm.GetFarmType()
			if farmType == ei.FarmType_HOME {
				components = printVirtue(targetUserID, backup, simulatedEgg, targetTE, compact, avatarURL, actAsText)
			}
		}
	}
	if len(components) == 0 {
		components = append(components, dc.TextDisplay{
			Content: "Your home farm isn't currently producing Eggs of Virtue. Switch to an Egg of Virtue on your home farm to see this information.",
		})
		if actAsText != "" {
			components = append(components, dc.TextDisplay{
				Content: "-# " + actAsText,
			})
		}
	}

	if notice != "" {
		components = append([]dc.LayoutComponent{
			dc.TextDisplay{Content: notice},
		}, components...)
	}

	msgRef, err := e.FollowupMessage(dc.Message{
		Ephemeral:  ephemeral,
		Components: components,
	})
	if !ephemeral && err == nil && msgRef != nil && msgRef.ID != "" {
		scheduleVirtueButtonCleanup(virtueTimerRecord{
			ChannelID:    msgRef.ChannelID,
			MessageID:    msgRef.ID,
			TargetUserID: targetUserID,
			EggIncID:     eggIncID,
			SimulatedEgg: int(simulatedEgg),
			TargetTE:     targetTE,
			Compact:      compact,
			AvatarURL:    avatarURL,
			ActAsText:    actAsText,
			ExpiresAt:    time.Now().Add(10 * time.Minute).Unix(),
		})
	}

	if exactEggs {
		if exactComponents := buildExactVirtueEggsComponents(backup); len(exactComponents) > 0 {
			_ = e.Followup(dc.Message{
				Ephemeral:  true,
				Components: exactComponents,
			})
		}
	}
}

func formatExactEggCount(val float64) string {
	if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
		return "0"
	}
	raw := strconv.FormatFloat(math.Floor(val), 'f', 0, 64)
	n := len(raw)
	if n <= 3 {
		return raw
	}
	var b strings.Builder
	b.Grow(n + (n-1)/3)
	firstGroup := n % 3
	if firstGroup == 0 {
		firstGroup = 3
	}
	b.WriteString(raw[:firstGroup])
	for idx := firstGroup; idx < n; idx += 3 {
		b.WriteByte(',')
		b.WriteString(raw[idx : idx+3])
	}
	return b.String()
}

func buildExactVirtueEggsComponents(backup *ei.Backup) []dc.LayoutComponent {
	if backup == nil || backup.GetVirtue() == nil {
		return nil
	}
	virtue := backup.GetVirtue()
	deliveredSlice := virtue.GetEggsDelivered()
	earnedSlice := virtue.GetEovEarned()
	virtueEggs := []string{"CURIOSITY", "INTEGRITY", "HUMILITY", "RESILIENCE", "KINDNESS"}
	if len(deliveredSlice) < len(virtueEggs) || len(earnedSlice) < len(virtueEggs) {
		return nil
	}

	activeEggType := ei.Egg(-1)
	if len(backup.GetFarms()) > 0 && backup.GetFarms()[0] != nil && backup.GetFarms()[0].GetFarmType() == ei.FarmType_HOME {
		activeEggType = backup.GetFarms()[0].GetEggType()
	}

	exactStrs := make([]string, len(virtueEggs))
	maxExactLen := 1
	for i := range virtueEggs {
		exactStrs[i] = formatExactEggCount(deliveredSlice[i])
		if len(exactStrs[i]) > maxExactLen {
			maxExactLen = len(exactStrs[i])
		}
	}

	displayName := ei.NormalizePlayerNameForDisplay(backup.GetUserName())
	var sb strings.Builder
	if displayName != "" {
		fmt.Fprintf(&sb, "### Exact Delivered Eggs — %s\n", displayName)
	} else {
		sb.WriteString("### Exact Delivered Eggs\n")
	}

	truthEmote := ei.GetBotEmojiMarkdown("egg_truth")
	for i, egg := range virtueEggs {
		eov := earnedSlice[i]
		delivered := deliveredSlice[i]
		eovEarned := ei.CountTruthEggTiersPassed(delivered)
		eovPending := ei.PendingTruthEggs(delivered, eov)
		nextTier := ei.NextTruthEggThreshold(delivered, eov)

		eggEmote := ei.GetBotEmojiMarkdown("egg_" + strings.ToLower(egg))
		claimedDisplay := uint32(0)
		if eovEarned > eovPending {
			claimedDisplay = eovEarned - eovPending
		}

		nextSuffix := ""
		if math.IsInf(nextTier, 1) {
			nextSuffix = fmt.Sprintf("%sMax", truthEmote)
		} else {
			nextShort := ei.FormatEIValue(nextTier, map[string]any{"decimals": 4, "trim": true, "max_length": 5})
			rem := max(nextTier-delivered, 0)
			remShort := ei.FormatEIValue(rem, map[string]any{"decimals": 4, "trim": true})
			nextSuffix = fmt.Sprintf("%s%s (%s left)", truthEmote, nextShort, remShort)
		}

		line := fmt.Sprintf("%s`%3s %5s 🥚 %*s `%s",
			bottools.AlignString(eggEmote, 1, bottools.StringAlignCenter),
			bottools.AlignString(fmt.Sprintf("%d", claimedDisplay), 3, bottools.StringAlignRight),
			bottools.AlignString(fmt.Sprintf("(%d)", eovPending), 5, bottools.StringAlignLeft),
			maxExactLen,
			exactStrs[i],
			nextSuffix,
		)
		if activeEggType == ei.Egg(int(ei.Egg_CURIOSITY)+i) {
			fmt.Fprintf(&sb, "**%s**\n", line)
		} else {
			fmt.Fprintf(&sb, "%s\n", line)
		}
	}

	return []dc.LayoutComponent{
		dc.TextDisplay{Content: strings.TrimRight(sb.String(), "\n")},
	}
}

// ExecuteVirtue executes the /virtue display logic and responds to the interaction event.
func ExecuteVirtue(e dc.InteractionEvent, options dc.OptionValues, eggIncID string, okayToSave bool) {
	effectiveUserID := farmerstate.GetEffectiveUserID(e.UserID(), e.ChannelID())
	ExecuteVirtueTarget(e, options, eggIncID, okayToSave, effectiveUserID, "")
}

// defaultVirtueAvatarURL returns the dynamic avatar URL for virtue using the egg_truth emoji ID,
// falling back to a static URL if the emoji is not found.
func defaultVirtueAvatarURL() string {
	if u := ei.GetBotEmojiURL("egg_truth", 128); u != "" {
		return u
	}
	return "https://cdn.discordapp.com/emojis/1418022084205875210.webp?size=128"
}

func printVirtue(userID string, backup *ei.Backup, simulatedEgg ei.Egg, targetTE uint64, compact bool, avatarURL string, actAsNotice ...string) []dc.LayoutComponent {
	actAsText := ""
	if len(actAsNotice) > 0 {
		actAsText = actAsNotice[0]
	}
	var components []dc.LayoutComponent
	divider := true
	spacing := dc.SeparatorSpacingSmall
	virtueEggs := []string{"CURIOSITY", "INTEGRITY", "HUMILITY", "RESILIENCE", "KINDNESS"}

	farm := backup.GetFarms()[0]
	eggType := farm.GetEggType()
	virtue := backup.GetVirtue()
	//pe := backup.GetGame().GetEggsOfProphecy()
	se := backup.GetGame().GetSoulEggsD()
	if virtue == nil {
		components = append(components, dc.TextDisplay{
			Content: "No virtue backup data found in Egg Inc API response",
		})
		return components
	}
	header := strings.Builder{}
	eggs := strings.Builder{}
	stats := strings.Builder{}
	notes := strings.Builder{}
	rockets := strings.Builder{}
	footer := strings.Builder{}

	var onVirtueFarm = false
	if eggType >= ei.Egg(int(ei.Egg_CURIOSITY)) && eggType <= ei.Egg(int(ei.Egg_KINDNESS)) {
		onVirtueFarm = true
	}

	shiftCost := getShiftCost(virtue.GetShiftCount(), se)
	displayName := ei.NormalizePlayerNameForDisplay(backup.GetUserName())

	fmt.Fprint(&header, "# Eggs of Virtue Helper\n")
	if onVirtueFarm {
		fmt.Fprintf(&header, "**__%s the Ascender__**\n", displayName)
	} else {
		fmt.Fprintf(&header, "**__%s, the Prestiged One__**\n", displayName)
	}
	fmt.Fprintf(&header, "**Resets**: %d  **Shifts**: %d  %s%s\n",
		virtue.GetResets(),
		virtue.GetShiftCount(),
		ei.GetBotEmojiMarkdown("egg_soul"),
		ei.FormatEIValue(shiftCost, map[string]any{"decimals": 3, "trim": true}))
	// Ship icon uses last fueled ship art
	lastFueled := virtue.GetAfx().GetLastFueledShip()
	craftArt := ei.GetBotEmojiMarkdown(ei.MissionArt.Ships[lastFueled].Art)

	// print the fleet size and train length
	habArt, habArray := getHabIconStrings(farm.GetHabs(), ei.GetBotEmojiMarkdown)
	VehicleArt, VehicleArray := getVehicleIconStrings(farm.GetVehicles(), farm.GetTrainLength(), ei.GetBotEmojiMarkdown)

	DepotArt := ei.GetBotEmojiMarkdown("depot")
	//fmt.Fprintf(&builder, "Inventory Score %.0f\n", virtue.GetAfx().GetInventoryScore())
	eggEffects := []string{"🔬", habArt, craftArt, ei.GetBotEmojiMarkdown("silo"), VehicleArt}
	// Use highest Hab for Hab emoji

	var allEov uint32 = 0
	var futureEov uint32 = 0

	selectedTarget := 0.0
	selectedDelivered := 0.0
	selectedEggIndex := -1
	selectedEggEmote := ""

	// Names could use a rework but current egg means the current EoV egg on the farm
	currentEggTarget := 0.0
	currentDelivered := 0.0
	currentEggIndex := -1
	currentEggEmote := ""
	selectedEggEarned := uint32(0)

	for i, egg := range virtueEggs {
		eov := virtue.GetEovEarned()[i] // Assuming Eggs is the correct field for accessing egg virtues
		delivered := virtue.GetEggsDelivered()[i]

		eovEarned := ei.CountTruthEggTiersPassed(delivered)
		// pendingTruthEggs calculates the number of pending Truth Eggs based on delivered and earnedTE.
		eovPending := ei.PendingTruthEggs(delivered, eov)
		nextTier := ei.NextTruthEggThreshold(delivered, eov)
		selected := ""
		isSelected := false
		if simulatedEgg != -1 {
			if simulatedEgg == ei.Egg(int(ei.Egg_CURIOSITY)+i) {
				selected = " 🤖"
				selectedEggIndex = i
				selectedTarget = nextTier
				selectedDelivered = delivered
				selectedEggEmote = ei.GetBotEmojiMarkdown("egg_" + strings.ToLower(egg))
				selectedEggEarned = eovEarned
				isSelected = true
			}
			if targetTE != 0 && eggType == ei.Egg(int(ei.Egg_CURIOSITY)+i) {
				currentEggIndex = i
				currentDelivered = delivered
				currentEggEmote = ei.GetBotEmojiMarkdown("egg_" + strings.ToLower(egg))
				delivered = ei.TruthEggThresholdByIndex(uint32(targetTE))
				eovEarned = ei.CountTruthEggTiersPassed(delivered)
				eovPending = ei.PendingTruthEggs(delivered, eov)
				nextTier = ei.NextTruthEggThreshold(delivered, eov)
				selected = " 🤖"
			}
		} else {
			if eggType == ei.Egg(int(ei.Egg_CURIOSITY)+i) {
				selected = ""
				selectedEggIndex = i
				selectedTarget = nextTier
				selectedDelivered = delivered
				selectedEggEmote = ei.GetBotEmojiMarkdown("egg_" + strings.ToLower(egg))
				selectedEggEarned = eovEarned
				isSelected = true
			}
		}

		allEov += max(eovEarned-eovPending, 0)
		futureEov += eovPending

		lineStr := fmt.Sprintf("%s%s`%3s %5s %9s `%s%s",
			bottools.AlignString(ei.GetBotEmojiMarkdown("egg_"+strings.ToLower(egg)), 1, bottools.StringAlignCenter),
			bottools.AlignString(eggEffects[i], 1, bottools.StringAlignCenter),
			bottools.AlignString(fmt.Sprintf("%d", eovEarned-eovPending), 3, bottools.StringAlignRight),
			bottools.AlignString(fmt.Sprintf("(%d)", eovPending), 5, bottools.StringAlignLeft),
			bottools.AlignString(fmt.Sprintf("🥚 %s", ei.FormatEIValue(delivered, map[string]any{"decimals": 4, "trim": true, "max_length": 5})), 9, bottools.StringAlignLeft),
			bottools.AlignString(fmt.Sprintf("%s%s", ei.GetBotEmojiMarkdown("egg_truth"), ei.FormatEIValue(nextTier, map[string]any{"decimals": 4, "trim": true, "max_length": 5})), 1, bottools.StringAlignLeft),
			bottools.AlignString(selected, 1, bottools.StringAlignLeft),
		)
		if isSelected {
			fmt.Fprintf(&eggs, "**%s**\n", lineStr)
		} else {
			fmt.Fprintf(&eggs, "%s\n", lineStr)
		}
	}

	eb := ei.GetEarningsBonus(backup, float64(allEov))
	ebFuture := ei.GetEarningsBonus(backup, float64(allEov+futureEov))
	fmt.Fprintf(&header, "**PE**: %d  **SE**: %s  **TE**: %d  (+%d)\n",
		backup.GetGame().GetEggsOfProphecy(),
		ei.FormatEIValue(backup.GetGame().GetSoulEggsD(), map[string]any{"decimals": 3, "trim": true}),
		allEov,
		futureEov)

	fmt.Fprintf(&header, "**EB**: %s%%  (+%s%%) ->  **%s%%**\n",
		ei.FormatEIValue(eb, map[string]any{"decimals": 3, "trim": true}),
		ei.FormatEIValue(ebFuture-eb, map[string]any{"decimals": 2, "trim": true}),
		ei.FormatEIValue(ebFuture, map[string]any{"decimals": 3, "trim": true}),
	)

	// What are my artifacts.
	virtueArtifactDB := backup.ArtifactsDb.GetVirtueAfxDb()
	virtueArtifacts := virtueArtifactDB.GetInventoryItems()
	activeAfx := virtueArtifactDB.GetActiveArtifacts()
	virtueSlots := activeAfx.GetSlots()
	inUseArtifacts := []uint64{}
	for _, slot := range virtueSlots {
		if slot.GetOccupied() {
			artifactID := slot.GetItemId()
			inUseArtifacts = append(inUseArtifacts, artifactID)
		}
	}
	artifactSetInUse := []*ei.CompleteArtifact{}

	artifactDB := backup.GetArtifactsDb()

	cte := ei.CalculateClothedTE(backup)
	maxCTEResult := ei.CalculateMaxClothedTEWithSlotHint(backup, len(inUseArtifacts))
	maxCTE := maxCTEResult.ClothedTE

	fmt.Fprintf(&header, "**CTE**: %.0f  **Max CTE**: %.0f **Pending:** %.0f\n", cte, maxCTE, maxCTE+float64(futureEov))
	artifactIcons := ""

	for _, artifact := range virtueArtifacts {
		artifactID := artifact.GetItemId()
		_ = artifactID
		if len(artifactSetInUse) == 0 && len(inUseArtifacts) > 0 {
			itemsByID := make(map[uint64]*ei.CompleteArtifact, len(virtueArtifacts))
			for _, it := range virtueArtifacts {
				itemsByID[it.GetItemId()] = it.GetArtifact()
			}
			for _, id := range inUseArtifacts {
				if a := itemsByID[id]; a != nil {
					artifactSetInUse = append(artifactSetInUse, a)
					spec := a.GetSpec()
					strType := ei.ArtifactLevels[spec.GetLevel()] + ei.ArtifactRarity[spec.GetRarity()]
					artifactIcons += ei.GetBotEmojiMarkdown(fmt.Sprintf("%s%s", ei.ShortArtifactName[int32(spec.GetName())], strType))
				}
			}
		}
	}

	artifactBuffs := ei.GetArtifactBuffs(artifactSetInUse)

	// Get Colleggtible Buffs
	contracts := backup.GetContracts()
	colBuffs := ei.GetColleggtibleBuffs(contracts)

	shippingRate := ei.GetShippingRateFromBackup(farm, backup.GetGame())
	eggLayingRate, habPop, habCap := ei.GetEggLayingRateFromBackup(farm, backup.GetGame(), colBuffs.Hab)
	currentHabPop := habPop
	elrPerChicken := 0.0
	if currentHabPop > 0 {
		elrPerChicken = eggLayingRate / currentHabPop
	} else {
		userLayRate := (1.0 / 30.0) * ei.GetCommonResearchLayRate(farm.GetCommonResearch()) * ei.GetEpicResearchLayRate(backup.GetGame().GetEpicResearch()) * 3600.0
		elrPerChicken = userLayRate
	}

	if simulatedEgg != -1 && targetTE == 0 {
		habPop = math.Min(1, habCap)
		eggLayingRate = elrPerChicken * habPop
	}
	eggLayingRate *= artifactBuffs.ELR * colBuffs.ELR
	elrPerChicken *= artifactBuffs.ELR * colBuffs.ELR
	shippingRate *= artifactBuffs.SR * colBuffs.SR
	habCap *= artifactBuffs.Hab

	gemsOnHand := backup.GetFarms()[0].GetCashEarned() - backup.GetFarms()[0].GetCashSpent()
	_, onlineRate, _, offlineRate := ei.GetInternalHatcheryFromBackup(farm.GetCommonResearch(), backup.GetGame(), artifactBuffs.IHR*colBuffs.IHR, allEov)
	silosOwned := ei.GetEffectiveSilos(backup, farm.GetSilosOwned())
	siloMinutes := ei.GetSiloMinutes(silosOwned, backup.GetGame().GetEpicResearch())

	fuelingEnabled := virtue.GetAfx().GetTankFillingEnabled()
	if simulatedEgg != -1 && targetTE == 0 {
		// When simulating an immediate shift, turn off fueling
		fuelingEnabled = false
	}
	fuelRate := 0.0
	fuelPercentage := virtue.GetAfx().GetFlowPercentageArtifacts()
	recommendedFuelRate := 0.0
	if fuelingEnabled {
		fuelRate = eggLayingRate * fuelPercentage
	}
	fuelingTiers := []float64{0.1, 0.5, 0.9}
	// Check if IHR is high enough over Shipping Rate to enable fueling
	for _, tier := range fuelingTiers {
		if eggLayingRate*(1.0-tier) > shippingRate {
			recommendedFuelRate = tier
		}
	}

	// Handle tank limits if on virtue farm and fueling
	if selectedEggIndex != -1 {
		fuelLimits := virtue.GetAfx().GetTankLimits()
		tankLimit := ei.GetPlayerFuelTankCapacity(backup)

		// Only use the last 5 elements of fuelLimits and tankLevels
		if len(fuelLimits) > 5 {
			fuelLimits = fuelLimits[len(fuelLimits)-5:]
		}
		fuels := virtue.GetAfx().GetTankFuels()
		if len(fuels) > 5 {
			fuels = fuels[len(fuels)-5:]
		}
		totalFuel := 0.0
		for _, fuel := range fuels {
			totalFuel += fuel
		}
		maxFill := tankLimit * fuelLimits[selectedEggIndex]

		if selectedEggIndex >= 0 && selectedEggIndex < len(fuels) {
			fuelQuantity := fuels[selectedEggIndex]
			if fuelQuantity >= maxFill || totalFuel >= tankLimit {
				fuelingEnabled = false
				recommendedFuelRate = 0.0
				fuelRate = 0.0
			}
		}

	}

	// Now with our rates we can figure out earnings numbers
	_, offlineRateHr := ei.GetFarmEarningRates(backup, math.Min(shippingRate, eggLayingRate-fuelRate), artifactBuffs, colBuffs, allEov)

	habPercent := 0.0
	if habCap > 0 {
		habPercent = (habPop / habCap) * 100
	}
	onlineFillTime := ei.TimeForLinearGrowth(habPop, habCap, onlineRate/60)
	offlineFillTime := ei.TimeForLinearGrowth(habPop, habCap, offlineRate/60)
	activeDuration := time.Duration(farm.GetTotalStepTime()) * time.Second
	syncTime := time.Unix(int64(farm.GetLastStepTime()), 0)
	elapsed := time.Since(syncTime).Seconds()
	offlineEggs := min(eggLayingRate-fuelRate, shippingRate) * (elapsed / 3600)
	if simulatedEgg != -1 {
		offlineEggs = 0
	}

	if onVirtueFarm {
		fmt.Fprintf(&stats, "%s %s\n", VehicleArray, strings.Join(habArray, ""))

		shipFmt := ei.FormatEIValue(shippingRate, map[string]any{"decimals": 2, "trim": true})
		elrFmt := ei.FormatEIValue(eggLayingRate-fuelRate, map[string]any{"decimals": 2, "trim": true})

		// Want time from now when those minutes elapse
		if shippingRate > eggLayingRate {
			fmt.Fprintf(&stats, "%s %s/hr  %s **%s/hr**",
				VehicleArt,
				shipFmt,
				selectedEggEmote,
				elrFmt)
		} else {
			fmt.Fprintf(&stats, "%s **%s/hr**  %s %s/hr",
				VehicleArt,
				shipFmt,
				selectedEggEmote,
				elrFmt)
		}

		if fuelingEnabled {
			fuelLamp := ""
			if fuelPercentage == 1.0 {
				fuelLamp = "🚨"
			}
			if recommendedFuelRate > fuelPercentage {
				fuelLamp = "🎚️"
			}
			if shippingRate > eggLayingRate {
				fmt.Fprintf(&stats, " %s%s **%s/hr**\n",
					DepotArt,
					fuelLamp,
					ei.FormatEIValue(fuelRate, map[string]any{"decimals": 2, "trim": true}))
			} else {
				fmt.Fprintf(&stats, " %s%s %s/hr\n",
					DepotArt,
					fuelLamp,
					ei.FormatEIValue(fuelRate, map[string]any{"decimals": 2, "trim": true}))
			}
		} else if recommendedFuelRate > 0.0 {
			fmt.Fprintf(&stats, " %s🎚️ %.0f%%\n", DepotArt, recommendedFuelRate*100)
		} else {
			fmt.Fprint(&stats, "\n")
		}
		// Calculate offline hab time until SR capacity
		if habPop < habCap && habPercent < 99.9 && shippingRate > eggLayingRate {
			limitPop := habPop * (shippingRate / eggLayingRate)

			if habCap > limitPop {
				offlineCapTime := ei.TimeForLinearGrowth(habPop, limitPop, offlineRate/60)
				fmt.Fprintf(&stats, "**SR cap:** %s %s 💤<t:%d:R>\n",
					habArt,
					ei.FormatEIValue(limitPop, map[string]any{"decimals": 2, "trim": true}),
					time.Now().Add(time.Duration(int64(offlineCapTime))*time.Second).Unix(),
				)
			}
		}

		fmt.Fprintf(&stats, "**IHR** %s/min  💤 %s/min  %s %s\n",
			ei.FormatEIValue(onlineRate, map[string]any{"decimals": 2, "trim": true}),
			ei.FormatEIValue(offlineRate, map[string]any{"decimals": 2, "trim": true}),
			ei.GetBotEmojiMarkdown("silo"),
			bottools.FmtDuration(time.Duration(siloMinutes)*time.Minute),
		)

		if habPop >= habCap || habPercent >= 99.9 {
			fmt.Fprintf(&stats, "%s %d%% %s ⚠️🔒\n",
				habArt,
				int(habPercent),
				ei.FormatEIValue(habPop, map[string]any{"decimals": 2, "trim": true}))
		} else {
			fmt.Fprintf(&stats, "%s %s %d%% 🔒<t:%d:R> or 💤<t:%d:R>\n",
				habArt,
				ei.FormatEIValue(habPop, map[string]any{"decimals": 2, "trim": true}),
				int(habPercent),
				time.Now().Add(time.Duration(int64(onlineFillTime))*time.Second).Unix(),
				time.Now().Add(time.Duration(int64(offlineFillTime))*time.Second).Unix())
		}

		//  If targetTE is set, calculate offset for current egg to reach that TE
		offsetRemainingTime := -1.0
		if currentEggIndex != -1 && targetTE != 0 {

			currentEggTarget = ei.TruthEggThresholdByIndex(uint32(targetTE))

			remainingTime := ei.TimeToDeliverEggs(habPop, habCap, offlineRate, eggLayingRate-fuelRate, shippingRate, currentEggTarget-currentDelivered)
			adjustedRemainingTime := remainingTime - elapsed
			if adjustedRemainingTime < 0 {
				adjustedRemainingTime = 0
			}

			if remainingTime != -1.0 {
				offsetRemainingTime = adjustedRemainingTime
			}

			// if we have a target TE and an offsetted remaining time, show that in the header
			if offsetRemainingTime == -1.0 {
				fmt.Fprintf(&header,
					"## Skipping simulation for %[1]d%[2]s\n**Too far away or already delivered.**\n",
					targetTE,
					currentEggEmote,
				)
			} else {
				fmt.Fprintf(&header,
					"## Simulating shift after TE %[1]d%[2]s\n**%[1]d%[2]s %[3]s <t:%[4]d:f>**\n",
					targetTE,
					currentEggEmote,
					ei.FormatEIValue(currentEggTarget, map[string]any{"decimals": 4, "trim": true, "max_length": 5}),
					time.Now().Add(time.Duration(int64(offsetRemainingTime))*time.Second).Unix(),
				)
			}
			// Empty the habs after the shift to simulate
			habPop = 1
			eggLayingRate = elrPerChicken * habPop
			fuelRate = 0
		} else if simulatedEgg != -1 && targetTE == 0 {
			c := cases.Title(language.Und)
			fmt.Fprintf(&header, "## Simulating a shift to %s\n", c.String(strings.ToLower(virtueEggs[simulatedEgg-50])))
		}

		// Loop to show time to next several Truth Egg thresholds
		remainingTime := ei.TimeToDeliverEggs(habPop, habCap, offlineRate, eggLayingRate-fuelRate, shippingRate, selectedTarget-selectedDelivered)
		adjustedRemainingTime := remainingTime
		if simulatedEgg == -1 {
			adjustedRemainingTime = remainingTime - elapsed
		}

		loopCount := 0
		currentSelectedTarget := selectedTarget
		bold := "**"
		prefix := ""
		for {
			header.WriteString(bold)
			header.WriteString(prefix)
			targetTEValue := selectedEggEarned + uint32(loopCount) + 1
			if remainingTime == -1.0 {
				if selectedTarget-selectedDelivered-offlineEggs <= 0.0 {
					fmt.Fprintf(&header, "Offline deliveries complete %d%s %s",
						targetTEValue,
						selectedEggEmote,
						ei.FormatEIValue(currentSelectedTarget, map[string]any{"decimals": 4, "trim": true, "max_length": 5}))
				} else {
					fmt.Fprintf(&header, "%d%s %s in more than a year",
						targetTEValue,
						selectedEggEmote,
						ei.FormatEIValue(currentSelectedTarget, map[string]any{"decimals": 4, "trim": true, "max_length": 5}))
				}
			} else if adjustedRemainingTime < 43200.0 && targetTE == 0 && simulatedEgg == -1 { // 12 hours
				fmt.Fprintf(&header, "%d%s %s <t:%d:t>",
					targetTEValue,
					selectedEggEmote,
					ei.FormatEIValue(currentSelectedTarget, map[string]any{"decimals": 4, "trim": true, "max_length": 5}),
					time.Now().Add(time.Duration(int64(adjustedRemainingTime))*time.Second).Unix())
			} else if targetTE != 0 && offsetRemainingTime != -1.0 { // Show the estimated time/duration with offset from TE target on the current egg
				if !compact {
					fmt.Fprintf(&header, "%d%s %s <t:%d:f> %s",
						targetTEValue,
						selectedEggEmote,
						ei.FormatEIValue(currentSelectedTarget, map[string]any{"decimals": 4, "trim": true, "max_length": 5}),
						time.Now().Add(time.Duration(int64(adjustedRemainingTime+offsetRemainingTime))*time.Second).Unix(),
						bottools.FmtDuration(time.Duration(int64(adjustedRemainingTime+offsetRemainingTime))*time.Second))
				} else { // Remove duration in compact mode
					fmt.Fprintf(&header, "%d%s %s <t:%d:f>",
						targetTEValue,
						selectedEggEmote,
						ei.FormatEIValue(currentSelectedTarget, map[string]any{"decimals": 4, "trim": true, "max_length": 5}),
						time.Now().Add(time.Duration(int64(adjustedRemainingTime+offsetRemainingTime))*time.Second).Unix())
				}
			} else {
				fmt.Fprintf(&header, "%d%s %s <t:%d:f>",
					targetTEValue,
					selectedEggEmote,
					ei.FormatEIValue(currentSelectedTarget, map[string]any{"decimals": 4, "trim": true, "max_length": 5}),
					time.Now().Add(time.Duration(int64(adjustedRemainingTime))*time.Second).Unix())
			}
			header.WriteString(bold)

			// Prepare for next threshold
			currentSelectedTarget = ei.NextTruthEggThreshold(currentSelectedTarget, 0)
			if currentSelectedTarget == math.Inf(1) {
				break
			}
			remainingTime = ei.TimeToDeliverEggs(habPop, habCap, offlineRate, eggLayingRate-fuelRate, shippingRate, currentSelectedTarget-selectedDelivered)
			if simulatedEgg == -1 {
				adjustedRemainingTime = remainingTime - elapsed
			} else {
				adjustedRemainingTime = remainingTime
			}

			loopCount++
			// Stop if remainingTime is -1 or adjustedRemainingTime is more than 2 weeks (1209600 seconds), or after 5 iterations to avoid infinite loop
			if remainingTime == -1.0 || (adjustedRemainingTime > 1209600 && loopCount > 1) || loopCount >= 9 {
				break
			}
			header.WriteString("\n")
			bold = ""
			prefix = "-# "
		}

		if offlineEggs > 0 {
			fmt.Fprintf(&header, "\n-# includes %s offline eggs", ei.FormatEIValue(offlineEggs, map[string]any{"decimals": 3, "trim": true}))
		}
	} else {
		fmt.Fprint(&header, "**Ascend to visit your Eggs of Virtue farm.**")
	}

	// Try and have an accurate gem total including offline earnings
	offlineGems := 0.0
	if elapsed > 60.0 {
		offlineGems = (offlineRateHr / 3600) * math.Floor(elapsed-60)
	}

	if onVirtueFarm {
		fmt.Fprintf(&stats, "%s %s est. **%sOffline** %s/hr  %s/s\n",
			ei.GetBotEmojiMarkdown("gem"),
			ei.FormatEIValue(gemsOnHand+offlineGems, map[string]any{"decimals": 3, "trim": true}),
			ei.GetBotEmojiMarkdown("gem"),
			ei.FormatEIValue(offlineRateHr, map[string]any{"decimals": 3, "trim": true}),
			ei.FormatEIValue(offlineRateHr/3600, map[string]any{"decimals": 3, "trim": true}),
		)
	}

	// Display Artifact buffs if any
	hasArtifactBuffs := artifactBuffs.SR != 1 || artifactBuffs.ELR != 1 || artifactBuffs.IHR != 1 || artifactBuffs.Hab != 1 || artifactBuffs.Earnings != 1 || artifactBuffs.AwayEarnings != 1
	if hasArtifactBuffs {
		fmt.Fprintf(&stats, "%s", artifactIcons)

		if artifactBuffs.SR != 1 {
			fmt.Fprintf(&stats, " SR:%s", ei.FormatModifierValue(artifactBuffs.SR))
		}
		if artifactBuffs.ELR != 1 {
			fmt.Fprintf(&stats, " ELR:%s", ei.FormatModifierValue(artifactBuffs.ELR))
		}
		if artifactBuffs.IHR != 1 {
			fmt.Fprintf(&stats, " IHR:%s", ei.FormatModifierValue(artifactBuffs.IHR))
		}
		if artifactBuffs.Hab != 1 {
			fmt.Fprintf(&stats, " H:%s", ei.FormatModifierValue(artifactBuffs.Hab))
		}
		if artifactBuffs.Earnings != 1 || artifactBuffs.AwayEarnings != 1 {
			fmt.Fprintf(&stats, " %s", ei.GetBotEmojiMarkdown("gem"))
			if artifactBuffs.Earnings != 1 {
				fmt.Fprintf(&stats, "%s", ei.FormatModifierValue(artifactBuffs.Earnings))
			}
			if artifactBuffs.AwayEarnings != 1 {
				fmt.Fprintf(&stats, " 💤%s", ei.FormatModifierValue(artifactBuffs.AwayEarnings))
			}
		}

		fmt.Fprint(&stats, "\n")
	}

	fmt.Fprintf(&stats, "%s", ei.GetBotEmojiMarkdown("collegg"))
	if colBuffs.SR != 1 {
		fmt.Fprintf(&stats, " SR:%s", ei.FormatModifierValue(colBuffs.SR))
	}
	if colBuffs.ELR != 1 {
		fmt.Fprintf(&stats, " ELR:%s", ei.FormatModifierValue(colBuffs.ELR))
	}
	if colBuffs.IHR != 1 {
		fmt.Fprintf(&stats, " IHR:%s", ei.FormatModifierValue(colBuffs.IHR))
	}
	if colBuffs.Hab != 1 {
		fmt.Fprintf(&stats, " H:%s", ei.FormatModifierValue(colBuffs.Hab))
	}
	if colBuffs.Earnings != 1 || colBuffs.AwayEarnings != 1 {
		fmt.Fprintf(&stats, " %s", ei.GetBotEmojiMarkdown("gem"))
		if colBuffs.Earnings != 1 {
			fmt.Fprintf(&stats, "%s", ei.FormatModifierValue(colBuffs.Earnings))
		}
		if colBuffs.AwayEarnings != 1 {
			fmt.Fprintf(&stats, " 💤%s", ei.FormatModifierValue(colBuffs.AwayEarnings))
		}
	}
	fmt.Fprint(&stats, "\n")

	now := time.Now()
	syncStale := false
	if onVirtueFarm {
		syncStr := fmt.Sprintf("Sync:%s", bottools.WrapTimestamp(syncTime.Unix(), bottools.TimestampShortTime))
		if now.Sub(syncTime) > 15*time.Minute {
			syncStale = true
			syncStr = fmt.Sprintf("⚠️ %s ⚠️", syncStr)
		}
		fmt.Fprintf(&footer, "-# Report:%s  %s  🗓️%s:%s\n",
			bottools.WrapTimestamp(now.Unix(), bottools.TimestampShortTime),
			syncStr,
			ei.GetBotEmojiMarkdown("silo"),
			bottools.FmtDuration(activeDuration.Round(time.Hour)))
	} else {
		syncTime := time.Unix(int64(backup.GetApproxTime()), 0)
		syncStr := fmt.Sprintf("Backup Sync:%s", bottools.WrapTimestamp(syncTime.Unix(), bottools.TimestampShortTime))
		if now.Sub(syncTime) > 15*time.Minute {
			syncStale = true
			syncStr = fmt.Sprintf("⚠️ %s ⚠️", syncStr)
		}
		fmt.Fprintf(&footer, "-# Report:%s  %s\n",
			bottools.WrapTimestamp(now.Unix(), bottools.TimestampShortTime),
			syncStr)
	}
	if actAsText != "" {
		fmt.Fprintf(&footer, "-# %s\n", actAsText)
	}

	// Line for fuel
	fuels := virtue.GetAfx().GetTankFuels()
	fuels = fuels[len(fuels)-5:]
	fmt.Fprintf(&rockets, "\n%s", DepotArt)
	for i, fuel := range fuels {
		fmt.Fprintf(&rockets, " %s:%s",
			ei.GetBotEmojiMarkdown("egg_"+strings.ToLower(virtueEggs[i])),
			ei.FormatEIValue(fuel, map[string]any{"decimals": 1, "trim": true}))
	}
	rockets.WriteString("\n")
	missions := artifactDB.GetMissionInfos()
	for _, mission := range missions {
		missionType := mission.GetType()
		if missionType == ei.MissionInfo_VIRTUE {
			shipType := mission.GetShip()
			craft := ei.MissionArt.Ships[shipType]
			art := ei.GetBotEmojiMarkdown(craft.Art)
			missionEnd := uint32(mission.GetStartTimeDerived()) + uint32(mission.GetDurationSeconds())
			fmt.Fprintf(&rockets, "%s<t:%d:R> ", art, missionEnd)
		}
	}

	// Notes section
	// Add notes only if not compact, default is false
	if !compact {
		// Determine the costs of the next research items
		// Only for Curiosity egg
		prefixLinefeed := ""
		if selectedEggIndex == 0 {
			researchStr := ei.GatherCommonResearchCosts(gemsOnHand, offlineRateHr, backup.GetGame().GetEpicResearch(), backup.GetFarms()[0].GetCommonResearch(), colBuffs.ResearchDiscount, artifactBuffs.ResearchDiscount)
			if researchStr != "" {
				fmt.Fprint(&notes, researchStr)
				prefixLinefeed = "\n"

			}
		}
		// Available Vehicles and Trains from research
		availableFleetSize := ei.GetFleetSize(farm.GetCommonResearch())
		availableTrainLength := ei.GetTrainLength(farm.GetCommonResearch())
		vehicleCount := uint32(len(farm.GetVehicles()))
		trainLengths := farm.GetTrainLength()
		maxTrainLength := uint32(5)
		for _, length := range trainLengths {
			if length > maxTrainLength {
				maxTrainLength = length
			}
		}

		// Add max available vehicles and train length info
		switch selectedEggIndex {
		case 0: // Curiosity
			if availableFleetSize < 17 {
				fmt.Fprintf(&notes, "%s-# Max Available Vehicles: %d/17 %s\n", prefixLinefeed, availableFleetSize, VehicleArt)
			} else if availableFleetSize == 17 && maxTrainLength < 10 {
				fmt.Fprintf(&notes, "%s-# All 17 vehicles available %s\n-# Max Available Train Length: %d/10 %s\n", prefixLinefeed, VehicleArt, availableTrainLength, ei.GetBotEmojiMarkdown("tl"))
			}
		case 2: // Humility
			// Calculate the launched ships
			fmt.Fprintf(&notes, "%s", getVirtueLaunchedShips(backup))

		default: //  On other eggs show only if < currently available
			if vehicleCount < availableFleetSize {
				fmt.Fprintf(&notes, "%s-# Available Fleet Size: %d/17 %s\n", prefixLinefeed, availableFleetSize, VehicleArt)
			} else if availableFleetSize == 17 && maxTrainLength < availableTrainLength {
				fmt.Fprintf(&notes, "%s-# All 17 vehicles available %s\n-# Available Train Length: %d/10 %s\n", prefixLinefeed, VehicleArt, availableTrainLength, ei.GetBotEmojiMarkdown("tl"))
			}
		}
	}

	avatar := avatarURL
	if avatar == "" {
		avatar = defaultVirtueAvatarURL()
	}
	components = append(components, dc.Section{
		Components: []dc.TextDisplay{
			{Content: header.String()},
		},
		Accessory: dc.Thumbnail{
			URL: avatar,
		},
	})
	components = append(components, dc.Separator{
		Divider: divider,
		Spacing: spacing,
	})
	components = append(components, dc.TextDisplay{
		Content: eggs.String(),
	})

	components = append(components, dc.TextDisplay{
		Content: stats.String(),
	})
	components = append(components, dc.Separator{
		Divider: divider,
		Spacing: spacing,
	})
	if notes.Len() > 0 {
		components = append(components, dc.TextDisplay{
			Content: notes.String(),
		})
		components = append(components, dc.Separator{
			Divider: divider,
			Spacing: spacing,
		})
	}
	components = append(components, dc.TextDisplay{
		Content: rockets.String(),
	})
	if eggType >= ei.Egg_CURIOSITY && eggType <= ei.Egg_KINDNESS {
		var rowButtons []dc.InteractiveComponent
		if syncStale {
			rowButtons = append(rowButtons, dc.Button{
				Label:    "⚠️ Resync",
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("virtue_refresh#%s#%d#%d", userID, int(simulatedEgg), targetTE),
			})
		}
		rowButtons = append(rowButtons,
			dc.Button{
				Label:    "Show All TE",
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("virtue_all#%s#%d#%d#0", userID, int(simulatedEgg), targetTE),
			},
			dc.Button{
				Label:    "Silo Watch",
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("watch-vsilos-toggle#%s", userID),
			},
			dc.Button{
				Label:    "Dismiss",
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("virtue_dismiss#%s", userID),
			},
		)
		components = append(components, dc.ActionRow{
			Components: rowButtons,
		})
	}
	components = append(components, dc.TextDisplay{
		Content: footer.String(),
	})

	return components
}

func getVirtueLaunchedShips(backup *ei.Backup) string {
	var output strings.Builder

	afx := backup.GetArtifactsDb()
	missionInfo := afx.GetMissionInfos()      // in progress missions
	missionArchive := afx.GetMissionArchive() // completed missions

	virtue := backup.GetVirtue()

	fuelLimits := virtue.GetAfx().GetTankLimits()
	tankLimit := ei.GetPlayerFuelTankCapacity(backup)

	// Only use the last 5 elements of fuelLimits and tankLevels
	if len(fuelLimits) > 5 {
		fuelLimits = fuelLimits[len(fuelLimits)-5:]
	}
	fuels := virtue.GetAfx().GetTankFuels()
	if len(fuels) > 5 {
		fuels = fuels[len(fuels)-5:]
	}
	totalFuel := 0.0
	for _, fuel := range fuels {
		totalFuel += fuel
	}

	maxFill := make([]float64, len(fuels))
	for i := range fuels {
		maxFill[i] = tankLimit * fuelLimits[i]
	}

	// Create ordered list of missions by start time descending
	mymissions := append(missionInfo, missionArchive...)
	slices.SortFunc(mymissions, func(a, b *ei.MissionInfo) int {
		sa := a.GetStartTimeDerived()
		sb := b.GetStartTimeDerived()
		if sa > sb {
			return -1 // a before b (descending)
		}
		if sa < sb {
			return 1 // a after b
		}
		return 0
	})

	// Track fuel fills to determine if tank limit reached
	// If so, we stop processing further missions
	tankLimitReached := false
	shipCounts := make(map[string]int32)

	var firstMissionStart, lastMissionStart float64 = -1, -1

	for _, mi := range mymissions {
		if mi.GetType() != ei.MissionInfo_VIRTUE {
			continue
		}

		missionStart := mi.GetStartTimeDerived()
		// Only want missions in the last month
		if uint32(missionStart) < uint32(time.Now().AddDate(0, -1, 0).Unix()) {
			continue
		}

		// Track first and last missionStart times
		if firstMissionStart == -1 || float64(missionStart) < firstMissionStart {
			firstMissionStart = missionStart
		}
		if lastMissionStart == -1 || missionStart > lastMissionStart {
			lastMissionStart = missionStart
		}

		for _, f := range mi.GetFuel() {
			fuelEgg := f.GetEgg() - ei.Egg_CURIOSITY
			if fuelEgg == 2 {
				continue // Skip Humility fuel as it isn't previously banked
			}
			fuelAmount := f.GetAmount()
			// Add this amount to the fuels and if over maxFill, mark as tankLimitReached
			if int(fuelEgg) >= 0 && int(fuelEgg) < len(fuels) {
				fuels[fuelEgg] += fuelAmount
				if fuels[fuelEgg] >= maxFill[fuelEgg] {
					tankLimitReached = true
				}
			}
		}

		ship := mi.GetShip()
		durationType := mi.GetDurationType()
		key := fmt.Sprintf("%d/%d", ship, durationType)
		shipCounts[key]++

		if tankLimitReached {
			// We've reached tank limit, stop processing further missions
			break
		}
	}

	if len(shipCounts) == 0 {
		return ""
	}

	// Print the mission start time range
	if firstMissionStart != -1 && lastMissionStart != -1 {
		fmt.Fprintf(&output, "Missions launched between %s - %s\n", bottools.WrapTimestamp(int64(firstMissionStart), bottools.TimestampRelativeTime), bottools.WrapTimestamp(int64(lastMissionStart), bottools.TimestampRelativeTime))
	}

	// Want to sort keys for consistent output, shipID & durationTypes
	var keys []string
	for k := range shipCounts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	// Group by ship ID
	shipGroups := make(map[int][]string)
	for _, key := range keys {
		parts := strings.Split(key, "/")
		if len(parts) != 2 {
			continue
		}
		shipID, err1 := strconv.Atoi(parts[0])
		durationType, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil {
			continue
		}
		count := shipCounts[key]
		if durationType < 0 || durationType > math.MaxInt32 {
			continue
		}
		durationStr := ei.DurationTypeNameAbbr[int32(durationType)]
		shipGroups[shipID] = append(shipGroups[shipID], fmt.Sprintf("%sx%d", durationStr, count))
	}

	// Sort ship IDs and output
	var shipIDs []int
	for shipID := range shipGroups {
		shipIDs = append(shipIDs, shipID)
	}
	slices.Sort(shipIDs)

	for _, shipID := range shipIDs {
		craft := ei.MissionArt.Ships[shipID]
		art := ei.GetBotEmojiMarkdown(craft.Art)
		durations := strings.Join(shipGroups[shipID], " / ")
		fmt.Fprintf(&output, "%s%s\n", art, durations)
	}

	return output.String()
}

func getShiftCost(shiftCount uint32, soulEggs float64) float64 {
	X := float64(soulEggs) * (0.02*math.Pow(float64(shiftCount)/120, 3) + 0.0001)
	C := math.Pow(10, 11) + 0.6*X + math.Pow(0.4*X, 0.9)

	return C
}

// Return highest hab icon and array of hab icons
func getHabIconStrings(habs []uint32, getBotEmojiMarkdown func(string) string) (string, []string) {
	highestHab := 1
	var habArray []string
	for _, h := range habs {
		id := h // h is already a uint32 representing the habitat ID
		if int(id) > highestHab && int(id) < 19 {
			highestHab = int(id + 1)
		}
		if int(id) < 19 {
			habArray = append(habArray, getBotEmojiMarkdown(fmt.Sprintf("hab%d", id+1)))
		}
	}
	habArt := getBotEmojiMarkdown(fmt.Sprintf("hab%d", highestHab))
	return habArt, habArray
}

// Return highest vehicle icon and array of vehicle icons
func getVehicleIconStrings(
	vehicles []uint32,
	trainLength []uint32,
	getBotEmojiMarkdown func(string) string) (
	string, string) {

	highestVehicle := 0
	for _, v := range vehicles {
		id := v // v is already a uint32 representing the vehicle ID
		if int(id) > highestVehicle {
			highestVehicle = int(id)
		}
	}
	VehicleArt := getBotEmojiMarkdown(fmt.Sprintf("veh%d", highestVehicle))
	vehicleCounts := make(map[int]int)
	for i, v := range vehicles {
		id := int(v) // v is already a uint32 representing the vehicle ID
		if id == 11 {
			// need to check the train cars
			trainCarCount := int(trainLength[i])
			vehicleCounts[id*100+trainCarCount]++
		} else {
			vehicleCounts[id*100]++
		}
	}
	// Sort vehicle IDs
	var vehicleIDs []int
	for id := range vehicleCounts {
		vehicleIDs = append(vehicleIDs, id)
	}
	slices.Sort(vehicleIDs)
	var vehicleArtParts []string
	trainCar := getBotEmojiMarkdown("tl")
	for _, id := range vehicleIDs {
		count := vehicleCounts[id]
		trainCount := id % 100
		part := getBotEmojiMarkdown(fmt.Sprintf("veh%d", id/100))
		if count > 1 {
			if id/100 == 11 && trainCount > 1 {
				part += fmt.Sprintf("%sx%d", strings.Repeat(trainCar, trainCount), count)
			} else {
				part += fmt.Sprintf("x%d", count)
			}
		} else if trainCount > 1 {
			part += strings.Repeat(trainCar, trainCount)
		}
		vehicleArtParts = append(vehicleArtParts, part)
	}
	VehicleArray := strings.Join(vehicleArtParts, "")

	return VehicleArt, VehicleArray
}
