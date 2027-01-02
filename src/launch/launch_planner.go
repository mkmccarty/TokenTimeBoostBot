package launch

import (
	"encoding/base64"
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/boost"
	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

const (
	// Goal options
	GoalArtifactHunt   = "artifact_hunt"
	GoalFuelEfficiency = "fuel_efficiency"
	GoalAllStars       = "all_stars"
	GoalEnlightenment  = "enlightenment"
)

var (
	launchPlannerPruneTimeout = 10 * time.Minute
	launchPlannerPruneMu      sync.Mutex
	launchPlannerPruneTimers  = make(map[string]*launchPlannerPruneEntry)
)

type launchPlannerPruneEntry struct {
	timer *time.Timer
	seq   uint64
}

func launchPlannerPruneKey(channelID, messageID string) string {
	return channelID + ":" + messageID
}

// stripLaunchPlannerInteractiveComponents returns a copy of msg with interactive
// ActionRow components (and any immediately preceding Separator) removed from
// each Container.
func stripLaunchPlannerInteractiveComponents(msg dc.Message) dc.Message {
	if len(msg.Components) == 0 {
		return msg
	}
	out := make([]dc.LayoutComponent, 0, len(msg.Components))
	for _, comp := range msg.Components {
		container, ok := comp.(dc.Container)
		if !ok {
			if _, isRow := comp.(dc.ActionRow); isRow {
				continue
			}
			out = append(out, comp)
			continue
		}
		subs := make([]dc.ContainerSubComponent, 0, len(container.Components))
		for _, sub := range container.Components {
			if _, isRow := sub.(dc.ActionRow); isRow {
				continue
			}
			subs = append(subs, sub)
		}
		for len(subs) > 0 {
			if _, isSep := subs[len(subs)-1].(dc.Separator); isSep {
				subs = subs[:len(subs)-1]
				continue
			}
			break
		}
		container.Components = subs
		out = append(out, container)
	}
	msg.Components = out
	return msg
}

// scheduleLaunchPlannerPrune schedules (or resets) a timer to strip interactive
// components from the given /launch-planner message after launchPlannerPruneTimeout.
func scheduleLaunchPlannerPrune(client dc.Client, channelID, messageID string, msg dc.Message) {
	if client == nil || channelID == "" || messageID == "" {
		return
	}
	key := launchPlannerPruneKey(channelID, messageID)
	pruned := stripLaunchPlannerInteractiveComponents(msg)

	launchPlannerPruneMu.Lock()
	var seq uint64 = 1
	if existing, ok := launchPlannerPruneTimers[key]; ok {
		existing.timer.Stop()
		seq = existing.seq + 1
	}
	entry := &launchPlannerPruneEntry{seq: seq}
	entry.timer = time.AfterFunc(launchPlannerPruneTimeout, func() {
		launchPlannerPruneMu.Lock()
		cur, ok := launchPlannerPruneTimers[key]
		if !ok || cur.seq != seq {
			launchPlannerPruneMu.Unlock()
			return
		}
		delete(launchPlannerPruneTimers, key)
		launchPlannerPruneMu.Unlock()

		if _, err := client.EditMessage(channelID, messageID, pruned); err != nil {
			log.Printf("launch-planner: failed to prune components for %s/%s: %v", channelID, messageID, err)
		}
	})
	launchPlannerPruneTimers[key] = entry
	launchPlannerPruneMu.Unlock()
}

func init() {
	boost.RegisterEggIDModalAction("launch_planner", func(e *dc.ModalEvent, options dc.OptionValues, encryptedID string, okayToSave bool) {
		HandleLaunchPlannerModal(e, options, encryptedID, okayToSave)
	})
}

// GetSlashLaunchPlannerCommand returns the command definition for /launch-planner.
func GetSlashLaunchPlannerCommand(cmd string) *dc.Command {
	command := dc.Command{
		Name:        cmd,
		Description: "Interactive launch planner, ship quality tracker, and fuel advisor.",
		Contexts: []dc.InteractionContext{
			dc.ContextGuild,
			dc.ContextBotDM,
			dc.ContextPrivateChannel,
		},
		IntegrationTypes: []dc.IntegrationType{
			dc.IntegrationGuildInstall,
			dc.IntegrationUserInstall,
		},
		Options: []dc.Option{
			dc.StringOption{
				Name:         "alt",
				Description:  "Select an alternate registered account to inspect.",
				Required:     false,
				Autocomplete: true,
			},
		},
	}
	return &command
}

// HandleLaunchPlannerAutocomplete handles autocomplete events for the /launch-planner command.
func HandleLaunchPlannerAutocomplete(e *dc.AutocompleteEvent) {
	name, value := e.FocusedOption()
	if name != "alt" {
		return
	}

	alts := farmerstate.GetUserAltsWithSavedEID(farmerstate.GetEffectiveUserID(e.UserID(), e.ChannelID()))
	value = strings.ToLower(strings.TrimSpace(value))

	var choices []dc.Choice[string]
	for _, alt := range alts {
		if value != "" {
			matchID := strings.Contains(strings.ToLower(alt.ID), value)
			matchIGN := strings.Contains(strings.ToLower(alt.IGN), value)
			matchDisplay := strings.Contains(strings.ToLower(alt.DisplayName), value)
			if !matchID && !matchIGN && !matchDisplay {
				continue
			}
		}
		displayName := alt.DisplayName
		if len(displayName) > 100 {
			displayName = displayName[:100]
		}
		choices = append(choices, dc.Choice[string]{
			Name:  displayName,
			Value: alt.ID,
		})
		if len(choices) == 25 {
			break
		}
	}

	_ = e.RespondChoices(choices)
}

func decryptEggIncID(eiID string) string {
	if eiID == "" {
		return ""
	}
	encryptionKey, err := base64.StdEncoding.DecodeString(config.Key)
	if err != nil {
		return ""
	}
	decodedData, err := base64.StdEncoding.DecodeString(eiID)
	if err != nil {
		return ""
	}
	decryptedData, err := config.DecryptCombined(encryptionKey, decodedData)
	if err != nil {
		return ""
	}
	id := string(decryptedData)
	if len(id) == 18 && id[:2] == "EI" {
		return id
	}
	return ""
}

func getEggIncID(userID string) string {
	eiID := farmerstate.GetMiscSettingString(userID, "encrypted_ei_id")
	return decryptEggIncID(eiID)
}

// HandleLaunchPlannerCommand handles the /launch-planner command invocation.
func HandleLaunchPlannerCommand(e *dc.CommandEvent) {
	effectiveUserID, expiresAt, isActAs := farmerstate.GetEffectiveUserIDAndExpiry(e.UserID(), e.ChannelID())
	userID := effectiveUserID

	altParam, _ := e.OptString("alt")
	targetID, altEggIncID, notice := farmerstate.ResolveAltSelection(userID, altParam, "Launch Planner")

	if isActAs && altParam == "" {
		var actAsNotice string
		if farmerstate.IsActAsForever(expiresAt) {
			actAsNotice = "Operating as linked account."
		} else {
			remaining := time.Until(expiresAt).Round(time.Second)
			actAsNotice = fmt.Sprintf("Operating as linked account for %s.", remaining)
		}
		if notice == "" {
			notice = actAsNotice
		} else {
			notice = actAsNotice + " " + notice
		}
	}

	eggIncID := altEggIncID
	if eggIncID == "" {
		eggIncID = getEggIncID(targetID)
	}

	if eggIncID == "" {
		boost.RequestEggIncIDModal(e, "launch_planner", e.Options())
		return
	}

	_ = e.Defer(false)

	backup, _ := ei.GetFirstContactFromAPI(eggIncID, targetID, true)
	if backup == nil {
		_ = e.Followup(dc.Message{
			Content:   "Unable to retrieve game data for your Egg Inc ID. Please verify your ID and try again.",
			Ephemeral: true,
		})
		return
	}

	farmerstate.SetFarmerBackupDetails(targetID, backup)

	msg := buildPlannerDialog(targetID, backup, notice)
	if ref, err := e.FollowupMessage(msg); err == nil && ref != nil {
		scheduleLaunchPlannerPrune(e.Client(), ref.ChannelID, ref.ID, msg)
	}
}

// HandleLaunchPlannerModal handles the modal submission when user supplies their Egg Inc ID.
func HandleLaunchPlannerModal(e *dc.ModalEvent, options dc.OptionValues, encryptedID string, okayToSave bool) {
	effectiveUserID, expiresAt, isActAs := farmerstate.GetEffectiveUserIDAndExpiry(e.UserID(), e.ChannelID())
	userID := effectiveUserID

	altParam, _ := options.String("alt")
	targetID, altEggIncID, notice := farmerstate.ResolveAltSelection(userID, altParam, "Launch Planner")

	if isActAs && altParam == "" {
		var actAsNotice string
		if farmerstate.IsActAsForever(expiresAt) {
			actAsNotice = "Operating as linked account."
		} else {
			remaining := time.Until(expiresAt).Round(time.Second)
			actAsNotice = fmt.Sprintf("Operating as linked account for %s.", remaining)
		}
		if notice == "" {
			notice = actAsNotice
		} else {
			notice = actAsNotice + " " + notice
		}
	}

	eggIncID := altEggIncID
	if eggIncID == "" {
		eggIncID = decryptEggIncID(encryptedID)
	}

	if eggIncID == "" || len(eggIncID) != 18 || eggIncID[:2] != "EI" {
		_ = e.Respond(dc.Message{
			Content:   "Invalid Egg Inc ID provided. Please enter a valid ID in the format EI1234567890123456.",
			Ephemeral: true,
		})
		return
	}

	if okayToSave {
		farmerstate.SetMiscSettingString(targetID, "encrypted_ei_id", encryptedID)
	}

	_ = e.Defer(false)

	backup, _ := ei.GetFirstContactFromAPI(eggIncID, targetID, okayToSave)
	if backup == nil {
		_ = e.Followup(dc.Message{
			Content:   "Unable to retrieve game data for your Egg Inc ID. Please verify your ID and try again.",
			Ephemeral: true,
		})
		return
	}

	farmerstate.SetFarmerBackupDetails(targetID, backup)
	msg := buildPlannerDialog(targetID, backup, notice)
	if ref, err := e.FollowupMessage(msg); err == nil && ref != nil {
		scheduleLaunchPlannerPrune(e.Client(), ref.ChannelID, ref.ID, msg)
	}
}

// HandleLaunchPlannerComponent handles interactive select menu and button clicks.
func HandleLaunchPlannerComponent(e *dc.ComponentEvent) {
	customID := e.CustomID()
	parts := strings.Split(customID, "#")
	if len(parts) < 2 {
		return
	}

	action := parts[1]
	targetID := e.UserID()
	if len(parts) >= 3 && parts[2] != "" {
		targetID = parts[2]
	}

	if !isAuthorizedLaunchPlannerTarget(e.UserID(), e.ChannelID(), targetID) {
		_ = e.Respond(dc.Message{
			Content:   "You are not authorized to interact with this launch planner.",
			Ephemeral: true,
		})
		return
	}

	// Apply interactions
	switch action {
	case "goal":
		if len(e.Values()) > 0 {
			farmerstate.SetMiscSettingString(targetID, "launch_planner_goal", e.Values()[0])
		}
	case "virtue_ships":
		if len(e.Values()) > 0 {
			farmerstate.SetMiscSettingString(targetID, "launch_planner_virtue_ships", strings.Join(e.Values(), ","))
		}
	case "toggle_virtue_ships":
		curr := farmerstate.GetMiscSettingFlag(targetID, "launch_planner_show_virtue_ships")
		farmerstate.SetMiscSettingFlag(targetID, "launch_planner_show_virtue_ships", !curr)
	case "dubcap":
		if len(e.Values()) > 0 {
			val := e.Values()[0] == "true"
			farmerstate.SetMiscSettingFlag(targetID, "launch_planner_dubcap", val)
		} else {
			curr := farmerstate.GetMiscSettingFlag(targetID, "launch_planner_dubcap")
			farmerstate.SetMiscSettingFlag(targetID, "launch_planner_dubcap", !curr)
		}
	case "enlightenment_days":
		if len(e.Values()) > 0 {
			farmerstate.SetMiscSettingString(targetID, "launch_planner_enlightenment_days", e.Values()[0])
		}
	case "exact_fuel":
		curr := farmerstate.GetMiscSettingFlag(targetID, "launch_planner_exact_fuel")
		farmerstate.SetMiscSettingFlag(targetID, "launch_planner_exact_fuel", !curr)
	case "refresh":
		// Just re-queries and updates
	case "info":
		_ = e.Respond(dc.Message{
			Content:   launchPlannerText(),
			Ephemeral: true,
		})
		return
	}

	eggIncID := getEggIncID(targetID)
	if eggIncID == "" {
		_ = e.Respond(dc.Message{
			Content:   "Egg Inc ID not found. Please run `/launch-planner` to register your ID.",
			Ephemeral: true,
		})
		return
	}

	_ = e.DeferUpdate()

	backup, _ := ei.GetFirstContactFromAPI(eggIncID, targetID, true)
	if backup == nil {
		_ = e.Followup(dc.Message{
			Content:   "Unable to refresh game data. Please try again later.",
			Ephemeral: true,
		})
		return
	}

	farmerstate.SetFarmerBackupDetails(targetID, backup)

	msg := buildPlannerDialog(targetID, backup, "")
	if err := e.EditResponse(msg); err == nil {
		scheduleLaunchPlannerPrune(e.Client(), e.ChannelID(), e.MessageID(), msg)
	}
}

func launchPlannerText() string {
	var b strings.Builder
	b.WriteString("# 🚀 /launch-planner - Interactive Launch Planner\n\n")
	b.WriteString("The `/launch-planner` tool automatically inspects your farm data to plan rocket launches and fuel requirements:\n\n")
	b.WriteString("- **Home Farm vs Path of Virtue (PoV)**: Automatically detects whether your current home farm is producing regular eggs or Eggs of Virtue.\n")
	b.WriteString("- **Returning Rockets & Quality**: Shows active missions, exact return times `<t:time:R>`, ship stars, quality rating, and capacity.\n")
	b.WriteString("- **Fuel Advisor & Bottle-neck Warning**: Tracks fuel tank inventory against what you've been launching and warns you before tanks run dry so you know when to refill.\n")
	b.WriteString("- **Virtue Farm Mode**: Launches only occur on the **Egg of Humility**. If you are on another virtue egg, it calculates how much of the current egg is needed to hit your launch target, ignoring Humility egg fuel.\n")
	b.WriteString("- **Goals**:\n")
	b.WriteString("  - 🏆 **Artifact Hunting**: Focuses on maximum quality ships (Extended Henliner or Henerprise).\n")
	b.WriteString("  - 📦 **Most Artifacts / Used Fuel**: Focuses on Extended Henerprise (ExHen), saving ~2.35x fuel on Virtue farms to maximize total artifact drops per tank.\n")
	b.WriteString("  - ⭐ **All Stars Club**: Focuses on Short missions for ships needing stars to achieve ASC in the fastest time.\n")
	b.WriteString("  - 🧘 **Enlightenment Run**: Calculates optimal tank storage and launch capacity to sustain launches throughout an Enlightenment run without refueling.\n")
	b.WriteString("- **Sunday Double Capacity Event (48h)**: Toggle the `Dubcap` button to analyze next Sunday's event window (9 AM PT Sunday to Tuesday) and receive timing advice so you never miss a 2x capacity launch!\n")
	b.WriteString("- **Exact Fuel Display**: Toggle the `Exact Fuel` button to display all fuel digits with commas up to 2 decimal places (e.g. 225,100,000,000,000.12).\n")
	b.WriteString("- **Virtue Ship Pool**: Multi-select dropdown to customize which ships are available for your Virtue launch rotation and All Stars Club cycling.\n")
	return b.String()
}

func formatEggName(egg ei.Egg) string {
	name, ok := ei.Egg_name[int32(egg)]
	if !ok {
		return "Unknown"
	}
	parts := strings.Split(name, "_")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
		}
	}
	return strings.Join(parts, " ")
}

// isVirtueMission returns true if the mission was launched as a Virtue mission.
func isVirtueMission(m *ei.MissionInfo) bool {
	if m == nil {
		return false
	}
	if m.GetType() == ei.MissionInfo_VIRTUE {
		return true
	}
	for _, f := range m.GetFuel() {
		if f != nil {
			egg := f.GetEgg()
			if egg >= ei.Egg_CURIOSITY && egg <= ei.Egg_KINDNESS {
				return true
			}
		}
	}
	return false
}

// hasStandardEggFuel returns true if any fuel egg is a standard home farm egg (edible through enlightenment).
func hasStandardEggFuel(m *ei.MissionInfo) bool {
	if m == nil {
		return false
	}
	for _, f := range m.GetFuel() {
		if f != nil {
			egg := f.GetEgg()
			if egg >= ei.Egg_EDIBLE && egg <= ei.Egg_ENLIGHTENMENT {
				return true
			}
		}
	}
	return false
}

// getFuelingMission returns the fueled mission on the launch pad for the active farm type (Virtue or Home).
func getFuelingMission(backup *ei.Backup, isVirtueFarm bool) *ei.MissionInfo {
	if backup == nil || backup.GetArtifactsDb() == nil {
		return nil
	}
	afxDB := backup.GetArtifactsDb()
	if isVirtueFarm {
		if afxDB.GetVirtueAfxDb() != nil && afxDB.GetVirtueAfxDb().GetFuelingMission() != nil {
			vMission := afxDB.GetVirtueAfxDb().GetFuelingMission()
			if !hasStandardEggFuel(vMission) && (isVirtueMission(vMission) || len(vMission.GetFuel()) > 0) {
				return vMission
			}
		}
		mainMission := afxDB.GetFuelingMission()
		if mainMission != nil && isVirtueMission(mainMission) && !hasStandardEggFuel(mainMission) {
			return mainMission
		}
		return nil
	}

	mainMission := afxDB.GetFuelingMission()
	if mainMission != nil && !isVirtueMission(mainMission) {
		return mainMission
	}
	return nil
}

// isExactOrBorderlineFuel checks if stored fuel is exactly at or barely above the needed amount
// with no safe buffer against Egg, Inc.'s floating-point rounding bugs.
func isExactOrBorderlineFuel(stored, needed float64) bool {
	if needed <= 0 || stored < needed {
		return false
	}
	diff := stored - needed
	// If exactly equal, always true
	if diff == 0 || diff < 1.0 {
		return true
	}
	// Buffer threshold: up to 100B, but at most 0.2% of needed
	threshold := math.Min(100e9, needed*0.002)
	if threshold < 1.0 {
		threshold = 1.0
	}
	return diff <= threshold
}

// buildPlannerDialog builds the Discord message with rich layout components.
func buildPlannerDialog(targetID string, backup *ei.Backup, notice string) dc.Message {
	isVirtueFarm := false
	var farmEgg = ei.Egg_UNKNOWN
	var homeFarm *ei.Backup_Simulation
	for _, f := range backup.GetFarms() {
		if f != nil && f.GetFarmType() == ei.FarmType_HOME {
			homeFarm = f
			break
		}
	}
	if homeFarm == nil {
		if len(backup.GetFarms()) > 0 && backup.GetFarms()[0] != nil {
			homeFarm = backup.GetFarms()[0]
		} else if backup.GetSim() != nil {
			homeFarm = backup.GetSim()
		}
	}
	if homeFarm != nil {
		farmEgg = homeFarm.GetEggType()
		if farmEgg >= ei.Egg_CURIOSITY && farmEgg <= ei.Egg_KINDNESS {
			isVirtueFarm = true
		}
	}

	var unlockedShips []ei.MissionInfo_Spaceship
	var selectedVirtueShips []ei.MissionInfo_Spaceship
	if isVirtueFarm {
		unlockedShips = getUnlockedVirtueShips(backup)
		selectedVirtueShips = getSelectedVirtueShips(targetID, unlockedShips)
	}

	needsAllStars := false
	if isVirtueFarm {
		needsAllStars = needsAllStarsHunt(backup, selectedVirtueShips)
	} else {
		needsAllStars = needsAllStarsHunt(backup, nil)
	}

	// Read sticky settings
	goal := farmerstate.GetMiscSettingString(targetID, "launch_planner_goal")
	if goal == "" {
		if isVirtueFarm {
			goal = GoalFuelEfficiency
		} else {
			goal = GoalArtifactHunt
		}
	} else if isVirtueFarm && goal == GoalEnlightenment {
		goal = GoalFuelEfficiency
	}
	if goal == GoalAllStars && !needsAllStars {
		if isVirtueFarm {
			goal = GoalFuelEfficiency
		} else {
			goal = GoalArtifactHunt
		}
	}
	considerDubcap := farmerstate.GetMiscSettingFlag(targetID, "launch_planner_dubcap")
	exactFuel := farmerstate.GetMiscSettingFlag(targetID, "launch_planner_exact_fuel")
	showVirtueShips := farmerstate.GetMiscSettingFlag(targetID, "launch_planner_show_virtue_ships")

	enlightenmentDays := 60
	if daysStr := farmerstate.GetMiscSettingString(targetID, "launch_planner_enlightenment_days"); daysStr != "" {
		if d, err := strconv.Atoi(daysStr); err == nil && d > 0 {
			enlightenmentDays = d
		}
	}

	var components []dc.LayoutComponent
	if notice != "" {
		components = append(components, dc.TextDisplay{Content: notice})
	}

	var header strings.Builder
	displayName := ei.NormalizePlayerNameForDisplay(backup.GetUserName())
	farmName := formatEggName(farmEgg)
	farmEmoji, _ := ei.GetEggEmojiMarkdownIfExists(farmEgg)

	fmt.Fprintf(&header, "# 🚀 Launch Planner & Advisor\n**Farmer**: **%s**\n", displayName)
	if isVirtueFarm {
		fmt.Fprintf(&header, "**Farm**: %s Path of Virtue (%s)\n", farmEmoji, farmName)
	} else {
		fmt.Fprintf(&header, "**Farm**: %s %s Farm\n", farmEmoji, farmName)
	}

	// Epic Research multiplier for capacity and mission duration
	epicCapacityMult := 1.0
	ftlMult := 1.0
	if backup.GetGame() != nil {
		epicCapacityMult = ei.GetEpicResearchMissionCapacity(backup.GetGame().GetEpicResearch())
		ftlMult = ei.GetEpicResearchMissionTime(backup.GetGame().GetEpicResearch())
	}

	// 1. ACTIVE MISSIONS SECTION
	var activeSec strings.Builder
	if isVirtueFarm {
		activeSec.WriteString("### 🛸 Returning Virtue Rockets & Ship Quality\n")
	} else {
		activeSec.WriteString("### 🛸 Returning Rockets & Ship Quality\n")
	}

	afxDB := backup.GetArtifactsDb()
	var activeMissions []*ei.MissionInfo
	if afxDB != nil {
		for _, m := range afxDB.GetMissionInfos() {
			if m != nil && m.GetStatus() >= ei.MissionInfo_EXPLORING && m.GetStatus() <= ei.MissionInfo_ANALYZING {
				if isVirtueFarm != isVirtueMission(m) {
					continue
				}
				activeMissions = append(activeMissions, m)
			}
		}
	}

	if len(activeMissions) == 0 {
		if isVirtueFarm {
			activeSec.WriteString("No active Virtue rockets currently deployed. Ready to launch!\n")
		} else {
			activeSec.WriteString("No active rockets currently deployed. Ready to launch!\n")
		}
	} else {
		for _, m := range activeMissions {
			shipType := m.GetShip()
			durType := m.GetDurationType()
			shipName := ei.MissionInfo_Spaceship_name[int32(shipType)]
			if int(shipType) < len(ei.MissionArt.Ships) {
				shipName = ei.MissionArt.Ships[shipType].Name
			}
			shipArt := ""
			if int(shipType) < len(ei.MissionArt.Ships) {
				shipArt = ei.GetBotEmojiMarkdown(ei.MissionArt.Ships[shipType].Art) + " "
			}

			durName := "Short"
			switch durType {
			case ei.MissionInfo_LONG:
				durName = "Standard"
			case ei.MissionInfo_EPIC:
				durName = "Extended"
			case ei.MissionInfo_TUTORIAL:
				durName = "Tutorial"
			}

			level := m.GetLevel()
			starsStr := fmt.Sprintf("⭐%d", level)

			targetStr := ""
			if target, ok := getTargetArtifact(m); ok {
				if emoji := getTargetArtifactEmoji(target); emoji != "" {
					targetStr = fmt.Sprintf(" • 🎯 %s", emoji)
				} else {
					targetStr = fmt.Sprintf(" • 🎯 %s", getTargetArtifactName(target))
				}
			}

			// Quality & Capacity calculation
			durParam, _ := ei.GetShipMissionParams(shipType, durType)
			calcQuality := durParam.Quality + durParam.LevelQualityBump*float64(level)
			calcMaxQuality := durParam.MaxQuality + durParam.LevelQualityBump*float64(level)
			calcCapacity := uint32(math.Floor(float64(durParam.Capacity+durParam.LevelCapacityBump*level) * epicCapacityMult))
			if m.GetCapacity() > 0 {
				calcCapacity = m.GetCapacity()
			}

			returnSec := int64(m.GetStartTimeDerived() + m.GetDurationSeconds())
			if returnSec == 0 && m.GetSecondsRemaining() > 0 {
				returnSec = time.Now().Unix() + int64(m.GetSecondsRemaining())
			}

			timeStr := ""
			if returnSec > 0 {
				if time.Now().Unix() >= returnSec {
					timeStr = "🟢 **Ready to Collect!**"
				} else {
					timeStr = fmt.Sprintf("Returns <t:%d:R> (<t:%d:t>)", returnSec, returnSec)
				}
			} else {
				timeStr = "In Progress"
			}

			fmt.Fprintf(&activeSec, "> %s**%s** (%s, %s)%s\n", shipArt, shipName, durName, starsStr, targetStr)
			fmt.Fprintf(&activeSec, "> -# ⏱️ %s | ✨ Quality: **%.2f** (Max: %.2f) | 📦 Cap: **%d**\n",
				timeStr, calcQuality, calcMaxQuality, calcCapacity)
		}
	}

	fueledMission := getFuelingMission(backup, isVirtueFarm)
	if fueledMission != nil && len(fueledMission.GetFuel()) > 0 {
		fShipType := fueledMission.GetShip()
		fDurType := fueledMission.GetDurationType()
		fShipName := ei.MissionInfo_Spaceship_name[int32(fShipType)]
		if int(fShipType) < len(ei.MissionArt.Ships) {
			fShipName = ei.MissionArt.Ships[fShipType].Name
		}
		fShipArt := ""
		if int(fShipType) < len(ei.MissionArt.Ships) {
			fShipArt = ei.GetBotEmojiMarkdown(ei.MissionArt.Ships[fShipType].Art) + " "
		}
		fDurName := formatDurationTypeName(fDurType)
		fLevel := fueledMission.GetLevel()
		fStars := fmt.Sprintf("⭐%d", fLevel)
		fTargetStr := ""
		if target, ok := getTargetArtifact(fueledMission); ok {
			if emoji := getTargetArtifactEmoji(target); emoji != "" {
				fTargetStr = fmt.Sprintf(" • 🎯 %s", emoji)
			} else {
				fTargetStr = fmt.Sprintf(" • 🎯 %s", getTargetArtifactName(target))
			}
		}

		fDurSec := 0.0
		if durParam, ok := ei.GetShipMissionParams(fShipType, fDurType); ok && durParam.Seconds > 0 {
			fDurSec = durParam.Seconds * ftlMult
		}
		durStr := ""
		if fDurSec > 0 {
			durStr = fmt.Sprintf(" • ⏱️ %s", bottools.FmtDuration(time.Duration(fDurSec)*time.Second))
		}

		fmt.Fprintf(&activeSec, "\n🚀 **Fueled on Launch Pad**: %s**%s** (%s, %s)%s%s\n",
			fShipArt, fShipName, fDurName, fStars, fTargetStr, durStr)

		if !isVirtueFarm && len(activeMissions) > 0 && fDurSec > 0 {
			activeSec.WriteString("🔮 **Projected Next Launches** (using fueled rocket):\n")
			for i, m := range activeMissions {
				returnSec := int64(m.GetStartTimeDerived() + m.GetDurationSeconds())
				if returnSec == 0 && m.GetSecondsRemaining() > 0 {
					returnSec = time.Now().Unix() + int64(m.GetSecondsRemaining())
				}
				launchSec := returnSec
				if time.Now().Unix() > launchSec {
					launchSec = time.Now().Unix()
				}
				nextReturnSec := launchSec + int64(fDurSec)
				fmt.Fprintf(&activeSec, "> - **Slot %d**: Launches <t:%d:t> → Returns <t:%d:t> (<t:%d:R>)\n",
					i+1, launchSec, nextReturnSec, nextReturnSec)
			}
		}
	}

	// 2. FUEL & GOAL PLANNING SECTION
	var fuelSec strings.Builder

	if isVirtueFarm {
		renderVirtueFuelPlanning(&fuelSec, backup, farmEgg, goal, exactFuel, selectedVirtueShips)
	} else {
		renderNormalFuelPlanning(&fuelSec, backup, farmEgg, goal, exactFuel, enlightenmentDays)
	}

	// 3. SUNDAY DOUBLE CAPACITY SECTION
	var dubcapSec strings.Builder
	if considerDubcap {
		renderSundayDubcapAdvisor(&dubcapSec, activeMissions, backup, farmEgg, selectedVirtueShips)
	}

	// Assemble Container Components
	var containerSubs []dc.ContainerSubComponent

	containerSubs = append(containerSubs, dc.TextDisplay{Content: header.String()})
	containerSubs = append(containerSubs, dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall})

	containerSubs = append(containerSubs, dc.TextDisplay{Content: activeSec.String()})
	containerSubs = append(containerSubs, dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall})

	containerSubs = append(containerSubs, dc.TextDisplay{Content: fuelSec.String()})

	if considerDubcap && dubcapSec.Len() > 0 {
		containerSubs = append(containerSubs, dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall})
		containerSubs = append(containerSubs, dc.TextDisplay{Content: dubcapSec.String()})
	}

	// Dropdown 1: Goal SelectMenu
	var goalOptions []dc.SelectOption
	if isVirtueFarm {
		bestShip := selectedVirtueShips[len(selectedVirtueShips)-1]
		efficiencyShip := bestShip
		if len(selectedVirtueShips) >= 2 {
			poolMap := make(map[ei.MissionInfo_Spaceship]bool)
			for _, s := range selectedVirtueShips {
				poolMap[s] = true
			}
			if bestShip == ei.MissionInfo_ATREGGIES && poolMap[ei.MissionInfo_HENERPRISE] {
				efficiencyShip = ei.MissionInfo_HENERPRISE
			} else {
				efficiencyShip = selectedVirtueShips[len(selectedVirtueShips)-2]
			}
		}

		bestName := getShipDisplayName(bestShip)
		effName := getShipDisplayName(efficiencyShip)

		effLabel := fmt.Sprintf("Most Artifacts / Used Fuel (%s)", effName)
		if efficiencyShip == ei.MissionInfo_HENERPRISE {
			effLabel = "Most Artifacts / Used Fuel (Extended Henerprise)"
		}

		artLabel := fmt.Sprintf("Artifact Hunting (%s)", bestName)
		if bestShip == ei.MissionInfo_ATREGGIES {
			artLabel = "Artifact Hunting (Henliner)"
		}

		goalOptions = []dc.SelectOption{
			{
				Label:       effLabel,
				Value:       GoalFuelEfficiency,
				Description: fmt.Sprintf("Launch Extended %s to save fuel and maximize artifacts", effName),
				Default:     goal == GoalFuelEfficiency,
			},
			{
				Label:       artLabel,
				Value:       GoalArtifactHunt,
				Description: fmt.Sprintf("Launch Extended %s for highest-tier loot in pool", bestName),
				Default:     goal == GoalArtifactHunt,
			},
		}
		if needsAllStars {
			goalOptions = append(goalOptions, dc.SelectOption{
				Label:       "All Stars Club",
				Value:       GoalAllStars,
				Description: "Launch Short missions to max stars and launch points fastest",
				Default:     goal == GoalAllStars,
			})
		}
	} else {
		goalOptions = []dc.SelectOption{
			{
				Label:       "Artifact Hunting",
				Value:       GoalArtifactHunt,
				Description: "Launch highest-tier ships (Extended Henliner) for best loot",
				Default:     goal == GoalArtifactHunt,
			},
			{
				Label:       "Most Artifacts / Used Fuel",
				Value:       GoalFuelEfficiency,
				Description: "Launch Extended Henerprise to save fuel and maximize artifacts",
				Default:     goal == GoalFuelEfficiency,
			},
		}
		if needsAllStars {
			goalOptions = append(goalOptions, dc.SelectOption{
				Label:       "All Stars Club",
				Value:       GoalAllStars,
				Description: "Launch Short missions to max stars and launch points fastest",
				Default:     goal == GoalAllStars,
			})
		}
		goalOptions = append(goalOptions, dc.SelectOption{
			Label:       "Enlightenment Run",
			Value:       GoalEnlightenment,
			Description: "Plan tank fills to maximize launches without refueling",
			Default:     goal == GoalEnlightenment,
		})
	}

	goalMenu := dc.SelectMenu{
		CustomID:    fmt.Sprintf("launch_planner#goal#%s", targetID),
		Placeholder: "Select Planning Goal...",
		Options:     goalOptions,
	}

	// Dropdown: Enlightenment Duration Menu (when goal == GoalEnlightenment)
	var enlightenmentDaysMenu dc.SelectMenu
	if goal == GoalEnlightenment {
		dayOptions := []struct {
			days int
			desc string
		}{
			{15, "15 Days • Short / early trophy run"},
			{20, "20 Days • ~1B chickens (Platinum trophy)"},
			{30, "30 Days • ~2.5B chickens / high clarity"},
			{40, "40 Days • ~5B chickens / mid Diamond"},
			{50, "50 Days • Fast Diamond run (T4 Clarity set)"},
			{60, "60 Days • Standard Diamond run (~2 months)"},
			{75, "75 Days • Relaxed Diamond run (~2.5 months)"},
			{90, "90 Days • Budget Diamond run (~3 months)"},
			{100, "100 Days • Extended Diamond run (~3.3 months)"},
			{120, "120 Days • Low-IHR Diamond run (~4 months)"},
		}
		hasCustomMatch := false
		for _, opt := range dayOptions {
			if opt.days == enlightenmentDays {
				hasCustomMatch = true
				break
			}
		}
		var selOptions []dc.SelectOption
		if !hasCustomMatch && enlightenmentDays > 0 {
			selOptions = append(selOptions, dc.SelectOption{
				Label:       fmt.Sprintf("%d Days (Custom)", enlightenmentDays),
				Value:       strconv.Itoa(enlightenmentDays),
				Description: fmt.Sprintf("Custom duration: %d days", enlightenmentDays),
				Default:     true,
			})
		}
		for _, opt := range dayOptions {
			selOptions = append(selOptions, dc.SelectOption{
				Label:       fmt.Sprintf("%d Days", opt.days),
				Value:       strconv.Itoa(opt.days),
				Description: opt.desc,
				Default:     enlightenmentDays == opt.days,
			})
		}
		enlightenmentDaysMenu = dc.SelectMenu{
			CustomID:    fmt.Sprintf("launch_planner#enlightenment_days#%s", targetID),
			Placeholder: "Select Enlightenment Run Length (Days)...",
			Options:     selOptions,
		}
	}

	// Dropdown 2: Virtue Ship Pool Multi-SelectMenu (on Virtue farms)
	var virtueShipMenu dc.SelectMenu
	if isVirtueFarm {
		poolMap := make(map[ei.MissionInfo_Spaceship]bool)
		for _, s := range selectedVirtueShips {
			poolMap[s] = true
		}

		var shipOptions []dc.SelectOption
		for i := len(unlockedShips) - 1; i >= 0; i-- {
			s := unlockedShips[i]
			sName := getShipDisplayName(s)
			tierNum := int(s) + 1
			desc := fmt.Sprintf("Tier %d ship", tierNum)
			switch s {
			case ei.MissionInfo_ATREGGIES:
				desc = "Tier 11 • Highest quality drops"
			case ei.MissionInfo_HENERPRISE:
				desc = "Tier 10 • Fuel efficient alternative"
			}
			shipOptions = append(shipOptions, dc.SelectOption{
				Label:       sName,
				Value:       strconv.Itoa(int(s)),
				Description: desc,
				Default:     poolMap[s],
			})
		}

		minVal := 1
		maxVal := len(unlockedShips)
		virtueShipMenu = dc.SelectMenu{
			CustomID:    fmt.Sprintf("launch_planner#virtue_ships#%s", targetID),
			Placeholder: "Select pool of ships to use...",
			MinValues:   &minVal,
			MaxValues:   maxVal,
			Options:     shipOptions,
		}
	}

	// Action buttons
	refreshBtn := dc.Button{
		Label:    "Refresh Data",
		CustomID: fmt.Sprintf("launch_planner#refresh#%s", targetID),
		Style:    dc.ButtonSecondary,
	}
	dubcapStyle := dc.ButtonSecondary
	dubcapLabel := "Dubcap: Off"
	if considerDubcap {
		dubcapStyle = dc.ButtonPrimary
		dubcapLabel = "Dubcap: On"
	}
	dubcapBtn := dc.Button{
		Label:    dubcapLabel,
		CustomID: fmt.Sprintf("launch_planner#dubcap#%s", targetID),
		Style:    dubcapStyle,
	}
	exactFuelStyle := dc.ButtonSecondary
	exactFuelLabel := "Exact Fuel: Off"
	if exactFuel {
		exactFuelStyle = dc.ButtonPrimary
		exactFuelLabel = "Exact Fuel: On"
	}
	exactFuelBtn := dc.Button{
		Label:    exactFuelLabel,
		CustomID: fmt.Sprintf("launch_planner#exact_fuel#%s", targetID),
		Style:    exactFuelStyle,
	}
	infoBtn := dc.Button{
		Label:    "Help / Info",
		CustomID: fmt.Sprintf("launch_planner#info#%s", targetID),
		Style:    dc.ButtonSecondary,
	}

	containerSubs = append(containerSubs, dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall})
	containerSubs = append(containerSubs, dc.ActionRow{Components: []dc.InteractiveComponent{goalMenu}})
	if goal == GoalEnlightenment {
		containerSubs = append(containerSubs, dc.ActionRow{Components: []dc.InteractiveComponent{enlightenmentDaysMenu}})
	}
	if isVirtueFarm && showVirtueShips {
		containerSubs = append(containerSubs, dc.ActionRow{Components: []dc.InteractiveComponent{virtueShipMenu}})
	}

	actionButtons := []dc.InteractiveComponent{refreshBtn, dubcapBtn, exactFuelBtn}
	if isVirtueFarm {
		shipsLabel := "Select Ships"
		shipsStyle := dc.ButtonSecondary
		if showVirtueShips {
			shipsLabel = "Hide Ships"
			shipsStyle = dc.ButtonPrimary
		}
		shipsBtn := dc.Button{
			Label:    shipsLabel,
			CustomID: fmt.Sprintf("launch_planner#toggle_virtue_ships#%s", targetID),
			Style:    shipsStyle,
		}
		actionButtons = append(actionButtons, shipsBtn)
	}
	actionButtons = append(actionButtons, infoBtn)

	containerSubs = append(containerSubs, dc.ActionRow{Components: actionButtons})

	accentColor := 0x2ECC71 // Emerald Green
	if isVirtueFarm {
		accentColor = 0x9B59B6 // Purple for Virtue
	}

	components = append(components, dc.Container{
		AccentColor: accentColor,
		Components:  containerSubs,
	})

	return dc.Message{
		Components: components,
		Ephemeral:  false,
	}
}

// formatExactFuel formats a fuel value showing all digits with comma separators
// and up to 2 decimal places (e.g. 225,100,000,000,000.12).
func formatExactFuel(val float64) string {
	if math.IsNaN(val) {
		return "NaN"
	}
	if math.IsInf(val, 0) {
		return "infinity"
	}
	if val < 0 {
		return "-" + formatExactFuel(-val)
	}

	str := strconv.FormatFloat(val, 'f', 2, 64)
	parts := strings.Split(str, ".")
	intPart := parts[0]
	fracPart := ""
	if len(parts) > 1 {
		fracPart = strings.TrimRight(parts[1], "0")
	}

	n := len(intPart)
	if n <= 3 {
		if fracPart != "" {
			return intPart + "." + fracPart
		}
		return intPart
	}

	var buf []byte
	for i := 0; i < n; i++ {
		if (n-i)%3 == 0 && i != 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, intPart[i])
	}

	if fracPart != "" {
		return string(buf) + "." + fracPart
	}
	return string(buf)
}

// formatFuelAmount formats a fuel amount, showing all digits with commas if exact is true,
// or standard trimmed 1-decimal EI units (e.g. 225.1T) if false.
func formatFuelAmount(val float64, exact bool) string {
	if exact {
		return formatExactFuel(val)
	}
	return ei.FormatEIValue(val, map[string]any{"decimals": 1, "trim": true})
}

// renderVirtueFuelPlanning renders the fuel advisor for Virtue farms.
func renderVirtueFuelPlanning(b *strings.Builder, backup *ei.Backup, farmEgg ei.Egg, goal string, exactFuel bool, selectedPool []ei.MissionInfo_Spaceship) {
	b.WriteString("### 🧪 Path of Virtue Fuel Planning\n")

	virtue := backup.GetVirtue()
	if virtue == nil || virtue.GetAfx() == nil {
		b.WriteString("No Virtue AFX data found in player backup.\n")
		return
	}

	afx := virtue.GetAfx()
	tankCapacity := ei.GetPlayerFuelTankCapacity(backup)

	fuels := afx.GetTankFuels()
	if len(fuels) > 5 {
		fuels = fuels[len(fuels)-5:]
	}
	// Index 0: Curiosity, 1: Integrity, 2: Humility, 3: Resilience, 4: Kindness
	virtueEggs := []ei.Egg{ei.Egg_CURIOSITY, ei.Egg_INTEGRITY, ei.Egg_HUMILITY, ei.Egg_RESILIENCE, ei.Egg_KINDNESS}

	totalVirtueFuel := 0.0
	for _, f := range fuels {
		totalVirtueFuel += f
	}

	tankUsagePct := 0.0
	if tankCapacity > 0 {
		tankUsagePct = (totalVirtueFuel / tankCapacity) * 100
	}

	freeTankSpace := math.Max(0, tankCapacity-totalVirtueFuel)
	depotArt := ei.GetBotEmojiMarkdown("depot")
	fmt.Fprintf(b, "%s **Virtue Tank**: %s / %s (%.1f%% full • %s free)\n",
		depotArt,
		ei.FormatEIValue(totalVirtueFuel, map[string]any{"decimals": 2, "trim": true}),
		ei.FormatEIValue(tankCapacity, map[string]any{"decimals": 0, "trim": true}),
		tankUsagePct,
		ei.FormatEIValue(freeTankSpace, map[string]any{"decimals": 2, "trim": true}))

	// Farm state check
	isOnHumility := farmEgg == ei.Egg_HUMILITY
	if isOnHumility {
		b.WriteString("✅ Currently on **Egg of Humility**. Rocket launches are **ACTIVE**!\n")
		b.WriteString("-# Humility fuel is provided continuously from this farm. Other fuels are drawn from the tank.\n\n")
	} else {
		eggName := formatEggName(farmEgg)
		fmt.Fprintf(b, "⚠️ Currently on **Egg of %s**. Launches **CANNOT** occur on this egg!\n", eggName)
		b.WriteString("-# ℹ️ Launches only happen on **Humility**. Plan which eggs to visit before heading to Humility.\n\n")
	}

	// Evaluate Target Ship from selected pool
	bestShip := selectedPool[len(selectedPool)-1]
	efficiencyShip := bestShip
	if len(selectedPool) >= 2 {
		poolMap := make(map[ei.MissionInfo_Spaceship]bool)
		for _, s := range selectedPool {
			poolMap[s] = true
		}
		if bestShip == ei.MissionInfo_ATREGGIES && poolMap[ei.MissionInfo_HENERPRISE] {
			efficiencyShip = ei.MissionInfo_HENERPRISE
		} else {
			efficiencyShip = selectedPool[len(selectedPool)-2]
		}
	}

	targetShip := bestShip
	targetDur := ei.MissionInfo_EPIC
	shipName := fmt.Sprintf("Extended %s", getShipDisplayName(targetShip))

	switch goal {
	case GoalFuelEfficiency:
		targetShip = efficiencyShip
		targetDur = ei.MissionInfo_EPIC
		shipName = fmt.Sprintf("Extended %s", getShipDisplayName(targetShip))
	case GoalAllStars:
		shipName, targetShip, targetDur = findNextAllStarsShip(backup, selectedPool)
	}

	reqs := ei.GetMissionFuels(targetShip, targetDur, true)

	// Calculate total non-Humility tank fuel needed across all egg types
	totalTankFuelPerLaunch := 0.0
	for _, req := range reqs {
		if req.Egg != ei.Egg_HUMILITY {
			totalTankFuelPerLaunch += req.Amount
		}
	}

	maxLaunchesTankCanHold := 0
	if totalTankFuelPerLaunch > 0 {
		maxLaunchesTankCanHold = int(math.Floor(tankCapacity / totalTankFuelPerLaunch))
	}

	// In Virtue farm, the number of launches is calculated directly from tank capacity:
	targetLaunches := maxLaunchesTankCanHold
	if targetLaunches <= 0 {
		targetLaunches = 1
	}

	totalTankFuelNeeded := totalTankFuelPerLaunch * float64(targetLaunches)

	goalLabel := getGoalLabel(goal)
	if goal == GoalFuelEfficiency && efficiencyShip != ei.MissionInfo_HENERPRISE {
		goalLabel = fmt.Sprintf("📦 Fuel Efficiency (Extended %s)", getShipDisplayName(efficiencyShip))
	} else if goal == GoalArtifactHunt && bestShip != ei.MissionInfo_ATREGGIES {
		goalLabel = fmt.Sprintf("🏆 Artifact Hunting (Extended %s)", getShipDisplayName(bestShip))
	}
	fmt.Fprintf(b, "🎯 **Goal**: %s (`%s`)\n", goalLabel, shipName)

	if len(selectedPool) < len(getUnlockedVirtueShips(backup)) {
		var poolNames []string
		for _, s := range selectedPool {
			poolNames = append(poolNames, getShipDisplayName(s))
		}
		fmt.Fprintf(b, "🛸 **Ship Pool**: %s\n", strings.Join(poolNames, ", "))
	} else {
		b.WriteString("🛸 **Ship Pool**: All\n")
	}
	if goal == GoalFuelEfficiency && targetShip != bestShip {
		if targetShip == ei.MissionInfo_HENERPRISE && bestShip == ei.MissionInfo_ATREGGIES {
			b.WriteString("-# 💡 *ExHen requires ~2.35x less tank fuel than Henliner (70T vs 165T), maximizing artifact drops per tank fill.*\n")
		} else {
			fmt.Fprintf(b, "-# 💡 *%s requires less fuel than %s, maximizing missions per tank fill.*\n",
				getShipDisplayName(targetShip), getShipDisplayName(bestShip))
		}
	}

	if maxLaunchesTankCanHold > 0 {
		fmt.Fprintf(b, "📊 **Calculated Launch Capacity**: **%d launches** (Full tank holds %s for %s)\n\n",
			targetLaunches,
			ei.FormatEIValue(totalTankFuelNeeded, map[string]any{"decimals": 1, "trim": true}),
			shipName)
	} else {
		fmt.Fprintf(b, "⚠️ **Tank Upgrade Needed**: Tank holds %s, but 1 launch requires %s across all eggs.\n\n",
			ei.FormatEIValue(tankCapacity, map[string]any{"decimals": 0, "trim": true}),
			ei.FormatEIValue(totalTankFuelPerLaunch, map[string]any{"decimals": 1, "trim": true}))
	}

	b.WriteString("**Required Fuel Breakdown** (Humility ignored):\n")

	type eggPlan struct {
		egg           ei.Egg
		stored        float64
		needed        float64
		deficit       float64
		launchesCanDo float64
		isCurrent     bool
	}

	var eggsNeedingVisit []string
	var roundingRiskEggs []string
	currentEggIsRequired := false
	var currentEggPlan eggPlan
	minPossibleLaunches := math.MaxFloat64
	var bottleneckEgg ei.Egg

	for _, req := range reqs {
		if req.Egg == ei.Egg_HUMILITY || req.Amount <= 0 {
			continue // Ignored as per spec
		}

		eggIdx := int(req.Egg - ei.Egg_CURIOSITY)
		currentStored := 0.0
		if eggIdx >= 0 && eggIdx < len(fuels) {
			currentStored = fuels[eggIdx]
		}

		totalNeeded := req.Amount * float64(targetLaunches)
		launchesCanDo := currentStored / req.Amount
		if launchesCanDo < minPossibleLaunches {
			minPossibleLaunches = launchesCanDo
			bottleneckEgg = req.Egg
		}

		deficit := totalNeeded - currentStored
		isCurrent := req.Egg == farmEgg

		p := eggPlan{
			egg:           req.Egg,
			stored:        currentStored,
			needed:        totalNeeded,
			deficit:       deficit,
			launchesCanDo: launchesCanDo,
			isCurrent:     isCurrent,
		}

		if isCurrent {
			currentEggIsRequired = true
			currentEggPlan = p
		}

		if deficit > 0 {
			eggsNeedingVisit = append(eggsNeedingVisit, formatEggName(req.Egg))
		}

		eggEmoji, _ := ei.GetEggEmojiMarkdownIfExists(req.Egg)
		eggName := formatEggName(req.Egg)

		currIndicator := ""
		if isCurrent {
			currIndicator = " 👈 *(Current Farm)*"
		}

		isExact := isExactOrBorderlineFuel(currentStored, totalNeeded)
		if isExact {
			roundingRiskEggs = append(roundingRiskEggs, formatEggName(req.Egg))
		}

		statusStr := ""
		if deficit > 0 {
			statusStr = fmt.Sprintf("• Needs **+%s**", formatFuelAmount(deficit, exactFuel))
		} else if isExact {
			statusStr = "• ⚠️ **Exact! (Rounding Risk)**"
		} else {
			statusStr = "• ✅ **Sufficient**"
		}

		fmt.Fprintf(b, "- %s **%s**: %s / %s (has fuel for %.1f launches) %s%s\n",
			eggEmoji, eggName,
			formatFuelAmount(currentStored, exactFuel),
			ei.FormatEIValue(totalNeeded, map[string]any{"decimals": 1, "trim": true}),
			launchesCanDo,
			statusStr,
			currIndicator)
	}

	b.WriteString("\n")

	if len(roundingRiskEggs) > 0 {
		fmt.Fprintf(b, "⚠️ **Fuel Tank Rounding Warning**: **%s** is exactly at the needed fuel amount with no buffer. Egg, Inc. often suffers from floating-point rounding errors on exact tank amounts, which can prevent the final rocket launch. It is strongly recommended to bank a small extra buffer (+10B–100B) to guarantee successful launches!\n\n",
			strings.Join(roundingRiskEggs, ", "))
	}

	// Check for useless / wasted fuels in tank
	requiredEggAmounts := make(map[ei.Egg]float64)
	for _, req := range reqs {
		if req.Egg != ei.Egg_HUMILITY {
			requiredEggAmounts[req.Egg] = req.Amount * float64(targetLaunches)
		}
	}

	type uselessFuelInfo struct {
		name   string
		amount float64
		reason string
	}
	var uselessFuels []uselessFuelInfo
	totalUselessAmount := 0.0

	for i, egg := range virtueEggs {
		if i >= len(fuels) {
			continue
		}
		stored := fuels[i]
		if stored < 1e9 { // Less than 1B is negligible
			continue
		}

		if egg == ei.Egg_HUMILITY {
			uselessFuels = append(uselessFuels, uselessFuelInfo{
				name:   "Humility",
				amount: stored,
				reason: "Humility is pumped directly on-farm during launches; tank storage is wasted space",
			})
			totalUselessAmount += stored
		} else if needed, isReq := requiredEggAmounts[egg]; !isReq {
			uselessFuels = append(uselessFuels, uselessFuelInfo{
				name:   formatEggName(egg),
				amount: stored,
				reason: fmt.Sprintf("Not used by %s", shipName),
			})
			totalUselessAmount += stored
		} else if stored > needed+1e11 { // More than 100B over needed target
			excess := stored - needed
			uselessFuels = append(uselessFuels, uselessFuelInfo{
				name:   fmt.Sprintf("%s (Excess)", formatEggName(egg)),
				amount: excess,
				reason: fmt.Sprintf("Exceeds the %s needed for %d launches", ei.FormatEIValue(needed, map[string]any{"decimals": 1, "trim": true}), targetLaunches),
			})
			totalUselessAmount += excess
		}
	}

	if len(uselessFuels) > 0 {
		b.WriteString("🗑️ **Tank Waste & Cleanup Recommendations**:\n")
		for _, u := range uselessFuels {
			fmt.Fprintf(b, "• ❌ **%s**: **%s** stored • %s.\n",
				u.name,
				ei.FormatEIValue(u.amount, map[string]any{"decimals": 2, "trim": true}),
				u.reason)
		}
		b.WriteString("-# 💡 **Things to think about**:\n")
		fmt.Fprintf(b, "-# • Clearing unused or excess fuels in-game frees up **%s** of tank space to make room for required fuels.\n",
			ei.FormatEIValue(totalUselessAmount, map[string]any{"decimals": 2, "trim": true}))
		if tankCapacity >= 500e12 {
			b.WriteString("-# • If you tank 10T of fuel (7 Extended Henerprises use 490T in a 500T tank), you can get an 8th Henerprise after 7 cycles.\n")
		}
		b.WriteString("\n")
	}

	// Fuel advice and plan
	if !isOnHumility {
		b.WriteString("🗺️ **Path of Virtue Fueling Plan**:\n")
		if len(eggsNeedingVisit) > 0 {
			fmt.Fprintf(b, "• 🎯 **Eggs to Visit**: **%s** must be visited to gather required fuel before heading to Humility.\n",
				strings.Join(eggsNeedingVisit, ", "))
		} else {
			fmt.Fprintf(b, "• 🎉 **All Required Tank Fuels Banked!** You already have enough stored fuel for %d launches.\n", targetLaunches)
		}

		// Current farm action
		if currentEggIsRequired {
			if currentEggPlan.deficit > 0 {
				fillTarget := currentEggPlan.deficit
				if fillTarget > freeTankSpace {
					fmt.Fprintf(b, "• ⛽ **Current Farm (%s)**: Needs **+%s**, but only **%s** free space remains in tank across all eggs. Bank as much as tank allows before shifting!\n",
						formatEggName(farmEgg),
						formatFuelAmount(fillTarget, exactFuel),
						formatFuelAmount(freeTankSpace, exactFuel))
				} else {
					fmt.Fprintf(b, "• ⛽ **Current Farm (%s)**: Bank **+%s** more fuel here into your tank before shifting forward.\n",
						formatEggName(farmEgg),
						formatFuelAmount(fillTarget, exactFuel))
				}
			} else if isExactOrBorderlineFuel(currentEggPlan.stored, currentEggPlan.needed) {
				fmt.Fprintf(b, "• ⚠️ **Current Farm (%s)**: Stored fuel is exactly at the required amount (%s for %d launches). Due to Egg, Inc. fuel tank rounding bugs, bank a small extra buffer (+10B–100B) before shifting so your final launch isn't rejected!\n",
					formatEggName(farmEgg),
					formatFuelAmount(currentEggPlan.stored, exactFuel),
					targetLaunches)
			} else {
				fmt.Fprintf(b, "• ✅ **Current Farm (%s)**: Target already met (has fuel for %.1f launches)! No more fuel needed here; safe to shift toward other required eggs or Humility.\n",
					formatEggName(farmEgg), currentEggPlan.launchesCanDo)
			}
		} else {
			fmt.Fprintf(b, "• ℹ️ **Current Farm (%s)**: Not required for %s. Safe to shift forward toward the next required egg or Humility.\n",
				formatEggName(farmEgg), shipName)
		}

		if len(eggsNeedingVisit) == 0 {
			b.WriteString("• 🚀 **Next Destination**: Proceed along the path directly to **Humility** to start launches!\n")
		}
	} else {
		// On Humility
		if minPossibleLaunches < float64(targetLaunches) {
			fmt.Fprintf(b, "⚠️ **Fuel Warning**: Tank has non-Humility fuels for only **%d** launches (bottleneck: **%s**). Prepare to plan your next fueling circuit after these launches!\n",
				int(minPossibleLaunches), formatEggName(bottleneckEgg))
		} else {
			fmt.Fprintf(b, "✅ **Fuel Ready**: Tank contains enough fuel for all **%d** target launches!\n", targetLaunches)
		}
	}
	_ = virtueEggs
}

// renderNormalFuelPlanning renders the fuel advisor for Standard home farms.
func renderNormalFuelPlanning(b *strings.Builder, backup *ei.Backup, farmEgg ei.Egg, goal string, exactFuel bool, enlightenmentDays int) {
	b.WriteString("### ⛽ Fuel Tank Advisor & Launch Planning\n")

	artifacts := backup.GetArtifacts()
	if artifacts == nil {
		b.WriteString("No Artifacts tank data found in player backup.\n")
		return
	}

	tankLevel := ei.GetPlayerFuelTankLevel(backup)
	tankCapacity := ei.GetPlayerFuelTankCapacity(backup)

	tankFuels := artifacts.GetTankFuels()
	totalTankFuel := 0.0
	for _, f := range tankFuels {
		totalTankFuel += f
	}

	depotArt := ei.GetBotEmojiMarkdown("depot")
	tankUsagePct := 0.0
	if tankCapacity > 0 {
		tankUsagePct = (totalTankFuel / tankCapacity) * 100
	}

	fmt.Fprintf(b, "%s **Fuel Tank**: %s / %s (Level %d, %.1f%% full)\n\n",
		depotArt,
		ei.FormatEIValue(totalTankFuel, map[string]any{"decimals": 2, "trim": true}),
		ei.FormatEIValue(tankCapacity, map[string]any{"decimals": 0, "trim": true}),
		tankLevel,
		tankUsagePct)

	// Determine planned ship
	targetShip := ei.MissionInfo_ATREGGIES
	targetDur := ei.MissionInfo_EPIC
	shipName := "Extended Atreggies Henliner"

	switch goal {
	case GoalFuelEfficiency:
		targetShip = ei.MissionInfo_HENERPRISE
		targetDur = ei.MissionInfo_EPIC
		shipName = "Extended Henerprise"
	case GoalAllStars:
		shipName, targetShip, targetDur = findNextAllStarsShip(backup, nil)
	case GoalEnlightenment:
		renderEnlightenmentRunAdvisor(b, backup, tankCapacity, enlightenmentDays, exactFuel)
		return
	default:
		// Artifact hunting: Use Henliner if available, otherwise Henerprise
		if !hasUnlockedHenliner(backup) {
			targetShip = ei.MissionInfo_HENERPRISE
			targetDur = ei.MissionInfo_EPIC
			shipName = "Extended Henerprise"
		}
	}

	fmt.Fprintf(b, "🎯 **Goal**: %s (`%s`)\n", getGoalLabel(goal), shipName)

	reqs := ei.GetMissionFuels(targetShip, targetDur, false)
	if len(reqs) == 0 {
		b.WriteString("No fuel requirements found for target ship.\n")
		return
	}

	// Calculate fuel per launch & launches possible
	minLaunchesPossible := math.MaxFloat64
	var bottleneckEgg ei.Egg
	var bottleneckStored, bottleneckNeeded float64

	b.WriteString("**Fuel Requirements & Status**:\n")

	var normalRoundingRiskEggs []string

	for _, req := range reqs {
		if req.Amount <= 0 {
			continue
		}
		eggIdx := int(req.Egg) - 1
		currentStored := 0.0
		if eggIdx >= 0 && eggIdx < len(tankFuels) {
			currentStored = tankFuels[eggIdx]
		}

		eggEmoji, _ := ei.GetEggEmojiMarkdownIfExists(req.Egg)
		eggName := formatEggName(req.Egg)

		isFarmEgg := req.Egg == farmEgg
		if isFarmEgg {
			fmt.Fprintf(b, "- %s **%s**: Farm Egg (Continuous unlimited fuel) • Need %s/launch\n",
				eggEmoji, eggName, ei.FormatEIValue(req.Amount, map[string]any{"decimals": 1, "trim": true}))
			continue
		}

		launches := currentStored / req.Amount
		if launches < minLaunchesPossible {
			minLaunchesPossible = launches
			bottleneckEgg = req.Egg
			bottleneckStored = currentStored
			bottleneckNeeded = req.Amount
		}

		nLaunches := int(launches)
		exactCutoff := float64(nLaunches) * req.Amount
		isExact := nLaunches > 0 && isExactOrBorderlineFuel(currentStored, exactCutoff)
		exactNotice := ""
		if isExact {
			exactNotice = " ⚠️ *(Exact cutoff • rounding risk)*"
			normalRoundingRiskEggs = append(normalRoundingRiskEggs, formatEggName(req.Egg))
		}

		fmt.Fprintf(b, "- %s **%s**: %s in tank • Need %s/launch (Enough for **%d** launches)%s\n",
			eggEmoji, eggName,
			formatFuelAmount(currentStored, exactFuel),
			ei.FormatEIValue(req.Amount, map[string]any{"decimals": 1, "trim": true}),
			nLaunches,
			exactNotice)
	}

	b.WriteString("\n")

	if len(normalRoundingRiskEggs) > 0 {
		fmt.Fprintf(b, "⚠️ **Fuel Tank Rounding Warning**: **%s** is exactly at the cutoff for its launch count with no buffer. Egg, Inc. often suffers from floating-point rounding errors when tank amounts are exact, causing the final launch to fail. Bank a slight buffer to avoid this issue!\n\n",
			strings.Join(normalRoundingRiskEggs, ", "))
	}

	// FUEL WARNING SECTION
	if minLaunchesPossible == math.MaxFloat64 {
		fmt.Fprintf(b, "✅ **Fuel Healthy**: All required fuel for `%s` is provided directly by your current farm!\n", shipName)
		return
	}
	launchesRemaining := int(minLaunchesPossible)

	if launchesRemaining == 0 {
		fmt.Fprintf(b, "🚨 **CRITICAL FUEL WARNING**: You are **OUT OF FUEL** for `%s`! Tank has insufficient **%s** (%s stored, %s needed per launch). Prestige and refill now!\n",
			shipName,
			formatEggName(bottleneckEgg),
			formatFuelAmount(bottleneckStored, exactFuel),
			ei.FormatEIValue(bottleneckNeeded, map[string]any{"decimals": 1, "trim": true}))
	} else if launchesRemaining <= 2 {
		fmt.Fprintf(b, "⚠️ **FUEL WARNING**: Tank only has enough fuel for **%d** more launch(es) of `%s`! **%s** will run out first. Plan to prestige and refill soon!\n",
			launchesRemaining, shipName, formatEggName(bottleneckEgg))
	} else {
		fmt.Fprintf(b, "✅ **Fuel Healthy**: Stored fuel supports **%d** more `%s` launches before requiring a refill (bottleneck: %s).\n",
			launchesRemaining, shipName, formatEggName(bottleneckEgg))
	}
}

type enlightenmentTier struct {
	ship      ei.MissionInfo_Spaceship
	name      string
	shortName string
	durDays   float64
	fuelReqs  map[ei.Egg]float64
	totalFuel float64
}

type enlightenmentPlan struct {
	trios      []int
	totalFuel  float64
	totalDays  float64
	fuelPerEgg map[ei.Egg]float64
}

func buildEnlightenmentTier(ship ei.MissionInfo_Spaceship, name, shortName string, fallbackDays float64, fallbackReqs map[ei.Egg]float64, fallbackTotal float64, ftlMult float64) enlightenmentTier {
	durDays := fallbackDays * ftlMult
	if durParam, ok := ei.GetShipMissionParams(ship, ei.MissionInfo_EPIC); ok && durParam.Seconds > 0 {
		durDays = (durParam.Seconds / 86400.0) * ftlMult
	}

	fuelReqs := fallbackReqs
	totalFuel := fallbackTotal
	if reqs := ei.GetMissionFuels(ship, ei.MissionInfo_EPIC, false); len(reqs) > 0 {
		fuelReqs = make(map[ei.Egg]float64, len(reqs))
		totalFuel = 0
		for _, r := range reqs {
			fuelReqs[r.Egg] = r.Amount
			totalFuel += r.Amount
		}
	}

	return enlightenmentTier{
		ship:      ship,
		name:      name,
		shortName: shortName,
		durDays:   durDays,
		fuelReqs:  fuelReqs,
		totalFuel: totalFuel,
	}
}

func getEnlightenmentTiers(backup *ei.Backup, ftlMult float64) []enlightenmentTier {
	maxShip := highestUnlockedShip(backup, ei.MissionInfo_HENERPRISE)
	var tiers []enlightenmentTier

	if maxShip >= ei.MissionInfo_ATREGGIES {
		tiers = append(tiers, buildEnlightenmentTier(
			ei.MissionInfo_ATREGGIES,
			"Extended Atreggies Henliner",
			"ExLiner",
			4.0,
			map[ei.Egg]float64{
				ei.Egg_TACHYON:     2e12,
				ei.Egg_DILITHIUM:   6e12,
				ei.Egg_ANTIMATTER:  6e12,
				ei.Egg_DARK_MATTER: 6e12,
			},
			20e12,
			ftlMult,
		))
	}

	if maxShip >= ei.MissionInfo_HENERPRISE {
		tiers = append(tiers, buildEnlightenmentTier(
			ei.MissionInfo_HENERPRISE,
			"Extended Henerprise",
			"ExHen",
			4.0,
			map[ei.Egg]float64{
				ei.Egg_TACHYON:     1e12,
				ei.Egg_DILITHIUM:   3e12,
				ei.Egg_ANTIMATTER:  3e12,
				ei.Egg_DARK_MATTER: 3e12,
			},
			10e12,
			ftlMult,
		))
	}

	if maxShip >= ei.MissionInfo_VOYEGGER {
		tiers = append(tiers, buildEnlightenmentTier(
			ei.MissionInfo_VOYEGGER,
			"Extended Voyegger",
			"ExVoy",
			3.0,
			map[ei.Egg]float64{
				ei.Egg_TACHYON:    100e9,
				ei.Egg_DILITHIUM:  2e12,
				ei.Egg_ANTIMATTER: 2e12,
			},
			4.1e12,
			ftlMult,
		))
	}

	if maxShip >= ei.MissionInfo_CHICKFIANT || len(tiers) == 0 {
		tiers = append(tiers, buildEnlightenmentTier(
			ei.MissionInfo_CHICKFIANT,
			"Extended Defihent",
			"ExDefi",
			2.0,
			map[ei.Egg]float64{
				ei.Egg_TACHYON:    25e9,
				ei.Egg_DILITHIUM:  250e9,
				ei.Egg_ANTIMATTER: 250e9,
			},
			0.525e12,
			ftlMult,
		))
	}

	return tiers
}

func makeEnlightenmentPlan(tiers []enlightenmentTier, counts []int, totalFuel float64, totalDays float64) enlightenmentPlan {
	plan := enlightenmentPlan{
		trios:      make([]int, len(counts)),
		totalFuel:  totalFuel,
		totalDays:  totalDays,
		fuelPerEgg: make(map[ei.Egg]float64),
	}
	copy(plan.trios, counts)

	for i, c := range counts {
		if c <= 0 {
			continue
		}
		for egg, amt := range tiers[i].fuelReqs {
			plan.fuelPerEgg[egg] += float64(c) * 3.0 * amt
		}
	}
	return plan
}

func optimizeEnlightenmentLaunches(tiers []enlightenmentTier, tankCapacity float64, targetDays float64) enlightenmentPlan {
	if len(tiers) == 0 {
		return enlightenmentPlan{}
	}

	nTiers := len(tiers)
	trioFuels := make([]float64, nTiers)
	for i, t := range tiers {
		trioFuels[i] = 3.0 * t.totalFuel
	}

	var bestPlan enlightenmentPlan
	foundTargetCovered := false

	max0 := int(math.Floor(tankCapacity / trioFuels[0]))

	checkPlan := func(counts []int) {
		fuel := 0.0
		days := 0.0
		for i, c := range counts {
			fuel += float64(c) * trioFuels[i]
			days += float64(c) * tiers[i].durDays
		}
		if fuel > tankCapacity {
			return
		}

		coversTarget := days >= targetDays

		if coversTarget {
			if !foundTargetCovered {
				foundTargetCovered = true
				bestPlan = makeEnlightenmentPlan(tiers, counts, fuel, days)
				return
			}
			for i := 0; i < nTiers; i++ {
				if counts[i] > bestPlan.trios[i] {
					bestPlan = makeEnlightenmentPlan(tiers, counts, fuel, days)
					return
				} else if counts[i] < bestPlan.trios[i] {
					return
				}
			}
			if days < bestPlan.totalDays {
				bestPlan = makeEnlightenmentPlan(tiers, counts, fuel, days)
			}
		} else if !foundTargetCovered {
			if days > bestPlan.totalDays+0.01 {
				bestPlan = makeEnlightenmentPlan(tiers, counts, fuel, days)
			} else if math.Abs(days-bestPlan.totalDays) <= 0.01 {
				for i := 0; i < nTiers; i++ {
					if counts[i] > bestPlan.trios[i] {
						bestPlan = makeEnlightenmentPlan(tiers, counts, fuel, days)
						return
					} else if counts[i] < bestPlan.trios[i] {
						return
					}
				}
			}
		}
	}

	for c0 := max0; c0 >= 0; c0-- {
		remFuel0 := tankCapacity - float64(c0)*trioFuels[0]
		if remFuel0 < 0 {
			continue
		}
		days0 := float64(c0) * tiers[0].durDays
		if days0 >= targetDays {
			counts := make([]int, nTiers)
			counts[0] = c0
			checkPlan(counts)
			break
		}

		max1 := 0
		if nTiers > 1 {
			max1 = int(math.Floor(remFuel0 / trioFuels[1]))
		}
		for c1 := max1; c1 >= 0; c1-- {
			remFuel1 := remFuel0 - float64(c1)*trioFuels[1]
			if remFuel1 < 0 {
				continue
			}
			days1 := days0 + float64(c1)*tiers[1].durDays
			if days1 >= targetDays && nTiers > 2 {
				counts := make([]int, nTiers)
				counts[0] = c0
				counts[1] = c1
				checkPlan(counts)
				continue
			}

			max2 := 0
			if nTiers > 2 {
				max2 = int(math.Floor(remFuel1 / trioFuels[2]))
			}
			for c2 := max2; c2 >= 0; c2-- {
				remFuel2 := remFuel1 - float64(c2)*trioFuels[2]
				if remFuel2 < 0 {
					continue
				}
				days2 := days1 + float64(c2)*tiers[2].durDays

				if nTiers > 3 {
					neededDays := targetDays - days2
					c3 := 0
					if neededDays > 0 {
						c3 = int(math.Ceil(neededDays / tiers[3].durDays))
					}
					if float64(c3)*trioFuels[3] <= remFuel2 {
						checkPlan([]int{c0, c1, c2, c3})
					} else {
						maxC3 := int(math.Floor(remFuel2 / trioFuels[3]))
						checkPlan([]int{c0, c1, c2, maxC3})
					}
				} else {
					counts := make([]int, nTiers)
					counts[0] = c0
					counts[1] = c1
					counts[2] = c2
					checkPlan(counts)
				}
			}
		}

		if foundTargetCovered && bestPlan.trios[0] == c0 {
			break
		}
	}

	return bestPlan
}

// renderEnlightenmentRunAdvisor gives specialized planning for an Enlightenment Egg run.
func renderEnlightenmentRunAdvisor(b *strings.Builder, backup *ei.Backup, tankCapacity float64, targetDays int, exactFuel bool) {
	if targetDays <= 0 {
		targetDays = 60
	}
	fmt.Fprintf(b, "🎯 **Goal**: 🧘 **Maximize Enlightenment Egg Run** (Target: **%d Days**)\n", targetDays)
	b.WriteString("-# On the Enlightenment egg, egg value is 0 and no rocket fuel can be produced. All launches rely 100% on fuel stored in your tank!\n\n")

	ftlMult := 1.0
	if backup != nil && backup.GetGame() != nil {
		ftlMult = ei.GetEpicResearchMissionTime(backup.GetGame().GetEpicResearch())
	}

	tiers := getEnlightenmentTiers(backup, ftlMult)
	plan := optimizeEnlightenmentLaunches(tiers, tankCapacity, float64(targetDays))

	tankLevel := ei.GetPlayerFuelTankLevel(backup)

	totalCycles := 0
	totalShips := 0
	for _, c := range plan.trios {
		totalCycles += c
		totalShips += c * 3
	}

	depotArt := ei.GetBotEmojiMarkdown("depot")
	fmt.Fprintf(b, "%s **Tank Capacity**: %s (Level %d)\n",
		depotArt,
		ei.FormatEIValue(tankCapacity, map[string]any{"decimals": 0, "trim": true}),
		tankLevel)
	fmt.Fprintf(b, "⏱️ **Duration Covered**: ~**%.1f days** of non-stop launches (%d total cycles / %d rockets)\n\n",
		plan.totalDays, totalCycles, totalShips)

	// Planned Missions List
	b.WriteString("🚀 **Planned Rocket Launches**:\n")
	hasSpacer := false
	for i, count := range plan.trios {
		if count <= 0 {
			continue
		}
		tier := tiers[i]
		trioFuel := 3.0 * tier.totalFuel
		tierDays := float64(count) * tier.durDays
		fmt.Fprintf(b, "- **%d cycles** (%d ships) of `%s` • %s fuel • covers **%.1f days**\n",
			count, count*3, tier.name,
			formatFuelAmount(float64(count)*trioFuel, exactFuel),
			tierDays)
		if i > 0 {
			hasSpacer = true
		}
	}
	b.WriteString("\n")

	// Spacing Strategy
	if totalCycles > 0 {
		topTrios := plan.trios[0]
		topTierName := tiers[0].name
		topShortName := tiers[0].shortName

		if !hasSpacer || topTrios == totalCycles {
			fmt.Fprintf(b, "🎉 **Full High-Tier Coverage**: Your tank capacity supports launching **100%% %s** for the entire %d days! No lower-fuel spacer missions are needed.\n\n",
				topTierName, targetDays)
		} else if topTrios > 0 {
			spacing := int(math.Round(float64(totalCycles) / float64(topTrios)))
			if spacing < 2 {
				spacing = 2
			}
			fmt.Fprintf(b, "📅 **Launch Spacing Strategy**:\n")
			fmt.Fprintf(b, "- **Pacing Cadence**: Launch **1 %s cycle** every **%d cycles** (spaced with lower-fuel missions in between).\n",
				topShortName, spacing)
			fmt.Fprintf(b, "- **Result**: Keeps your highest-quality artifact drops flowing steadily across the full **%d days**, while ensuring rockets launch continuously without running dry before your trophy unlocks!\n\n",
				targetDays)
		} else {
			fmt.Fprintf(b, "ℹ️ **Lower-Tier Fuel Preservation**: Due to tank limits across %d days, launches are spaced using lower-fuel missions to ensure 100%% uptime.\n\n", targetDays)
		}
	}

	// Optimal Tank Fill Distribution
	b.WriteString("📦 **Optimal Tank Fill Distribution**:\n")
	eggOrder := []ei.Egg{ei.Egg_TACHYON, ei.Egg_DILITHIUM, ei.Egg_ANTIMATTER, ei.Egg_DARK_MATTER}
	usedFuel := 0.0
	for _, egg := range eggOrder {
		needed := plan.fuelPerEgg[egg]
		usedFuel += needed
		ratio := 0.0
		if tankCapacity > 0 {
			ratio = (needed / tankCapacity) * 100.0
		}
		eggEmoji, _ := ei.GetEggEmojiMarkdownIfExists(egg)
		eggName := formatEggName(egg)
		fmt.Fprintf(b, "- %s **%s**: Fill to **%s** (%.1f%% of tank)\n",
			eggEmoji, eggName,
			formatFuelAmount(needed, exactFuel),
			ratio)
	}

	freeBuffer := tankCapacity - usedFuel
	if freeBuffer < 0 {
		freeBuffer = 0
	}
	bufferRatio := 0.0
	if tankCapacity > 0 {
		bufferRatio = (freeBuffer / tankCapacity) * 100.0
	}
	fmt.Fprintf(b, "- 🛡️ **Free Buffer Space**: **%s** (%.1f%% unused for rounding safety)\n",
		formatFuelAmount(freeBuffer, exactFuel),
		bufferRatio)
	b.WriteString("-# 💡 *Tip: Fill slightly under each target so you don't accidentally overfill and lock out another fuel type!*\n")
}

// getVirtueEggStored returns the stored amount of a given virtue egg.
func getVirtueEggStored(backup *ei.Backup, egg ei.Egg) float64 {
	if backup == nil || backup.GetVirtue() == nil || backup.GetVirtue().GetAfx() == nil {
		return 0
	}
	fuels := backup.GetVirtue().GetAfx().GetTankFuels()
	if len(fuels) >= 5 {
		fuels = fuels[len(fuels)-5:]
	}
	idx := int(egg) - int(ei.Egg_CURIOSITY)
	if idx >= 0 && idx < len(fuels) {
		return fuels[idx]
	}
	return 0
}

// checkVirtueDubcapFuel calculates whether the player has enough banked virtue fuels for Extended launches.
func checkVirtueDubcapFuel(backup *ei.Backup, ship ei.MissionInfo_Spaceship, targetLaunches int) (int, string) {
	reqs := ei.GetMissionFuels(ship, ei.MissionInfo_EPIC, true)
	if len(reqs) == 0 {
		reqs = ei.GetMissionFuels(ship, ei.MissionInfo_SHORT, true)
	}
	if len(reqs) == 0 {
		return targetLaunches, ""
	}

	minLaunches := math.MaxInt32
	var missingParts []string

	for _, req := range reqs {
		// Humility egg is produced on the Humility farm where launches take place
		if req.Egg == ei.Egg_HUMILITY || req.Amount <= 0 {
			continue
		}
		stored := getVirtueEggStored(backup, req.Egg)
		launches := int(stored / req.Amount)
		if launches < minLaunches {
			minLaunches = launches
		}
		needed := req.Amount * float64(targetLaunches)
		if stored < needed {
			shortage := needed - stored
			missingParts = append(missingParts, fmt.Sprintf("%s %s",
				ei.FormatEIValue(shortage, map[string]any{"decimals": 1, "trim": true}),
				formatEggName(req.Egg)))
		}
	}

	if minLaunches == math.MaxInt32 {
		minLaunches = targetLaunches
	}

	return minLaunches, strings.Join(missingParts, ", ")
}

// checkStandardDubcapFuel calculates whether the player has enough banked fuels for Extended launches on a standard farm.
func checkStandardDubcapFuel(backup *ei.Backup, farmEgg ei.Egg, ship ei.MissionInfo_Spaceship, targetLaunches int) (int, string) {
	reqs := ei.GetMissionFuels(ship, ei.MissionInfo_EPIC, false)
	if len(reqs) == 0 {
		return targetLaunches, ""
	}
	var tankFuels []float64
	if backup != nil && backup.GetArtifacts() != nil {
		tankFuels = backup.GetArtifacts().GetTankFuels()
	}
	minLaunches := math.MaxInt32
	var missingParts []string

	for _, req := range reqs {
		if req.Egg == farmEgg || req.Amount <= 0 {
			continue
		}
		eggIdx := int(req.Egg) - 1
		stored := 0.0
		if eggIdx >= 0 && eggIdx < len(tankFuels) {
			stored = tankFuels[eggIdx]
		}
		launches := int(stored / req.Amount)
		if launches < minLaunches {
			minLaunches = launches
		}
		needed := req.Amount * float64(targetLaunches)
		if stored < needed {
			shortage := needed - stored
			missingParts = append(missingParts, fmt.Sprintf("%s %s",
				ei.FormatEIValue(shortage, map[string]any{"decimals": 1, "trim": true}),
				formatEggName(req.Egg)))
		}
	}
	if minLaunches == math.MaxInt32 {
		minLaunches = targetLaunches
	}
	return minLaunches, strings.Join(missingParts, ", ")
}

func getDubcapMissingFuel(backup *ei.Backup, farmEgg ei.Egg, isVirtueFarm bool, ship ei.MissionInfo_Spaceship, targetLaunches int) (int, string) {
	if isVirtueFarm {
		return checkVirtueDubcapFuel(backup, ship, targetLaunches)
	}
	return checkStandardDubcapFuel(backup, farmEgg, ship, targetLaunches)
}

// renderSundayDubcapAdvisor analyzes rocket return times relative to the next Sunday 48h Double Capacity event.
func renderSundayDubcapAdvisor(b *strings.Builder, activeMissions []*ei.MissionInfo, backup *ei.Backup, farmEgg ei.Egg, selectedVirtueShips []ei.MissionInfo_Spaceship) {
	b.WriteString("### 🚀 Sunday Double Capacity Event (48h) Timing\n")

	if farmEgg == ei.Egg_UNKNOWN && backup != nil {
		for _, f := range backup.GetFarms() {
			if f != nil && f.GetFarmType() == ei.FarmType_HOME {
				farmEgg = f.GetEggType()
				break
			}
		}
		if farmEgg == ei.Egg_UNKNOWN {
			if len(backup.GetFarms()) > 0 && backup.GetFarms()[0] != nil {
				farmEgg = backup.GetFarms()[0].GetEggType()
			} else if backup.GetSim() != nil {
				farmEgg = backup.GetSim().GetEggType()
			}
		}
	}

	isVirtueFarm := farmEgg >= ei.Egg_CURIOSITY && farmEgg <= ei.Egg_KINDNESS
	isOnHumility := farmEgg == ei.Egg_HUMILITY

	dubcapStart, dubcapEnd := getNextSundayEvent()
	now := dubcapNowFunc().UTC()

	isCurrentlyActive := !now.Before(dubcapStart) && now.Before(dubcapEnd)

	dubcapIcon := ei.GetBotEmojiMarkdown("std_dubcap")
	if dubcapIcon == "" {
		dubcapIcon = "✨"
	}

	if isCurrentlyActive {
		fmt.Fprintf(b, "%s **Double Capacity Event is LIVE NOW!** Ends <t:%d:R> (<t:%d:f>)\n",
			dubcapIcon, dubcapEnd.Unix(), dubcapEnd.Unix())
	} else {
		fmt.Fprintf(b, "%s **Next Sunday Dubcap**: Starts <t:%d:f> (<t:%d:R>) • Ends <t:%d:f>\n",
			dubcapIcon, dubcapStart.Unix(), dubcapStart.Unix(), dubcapEnd.Unix())
	}

	ftlMult := 1.0
	if backup != nil && backup.GetGame() != nil {
		ftlMult = ei.GetEpicResearchMissionTime(backup.GetGame().GetEpicResearch())
	}

	dubcapTargetShip := ei.MissionInfo_ATREGGIES
	if isVirtueFarm && len(selectedVirtueShips) > 0 {
		dubcapTargetShip = selectedVirtueShips[len(selectedVirtueShips)-1]
	} else if !hasUnlockedHenliner(backup) {
		dubcapTargetShip = ei.MissionInfo_HENERPRISE
	}

	targetSlots := len(activeMissions)
	if targetSlots == 0 {
		targetSlots = 3
	}
	launchesPossible, _ := getDubcapMissingFuel(backup, farmEgg, isVirtueFarm, dubcapTargetShip, targetSlots)

	extShipSec := 4.0 * 86400
	if durParam, ok := ei.GetShipMissionParams(dubcapTargetShip, ei.MissionInfo_EPIC); ok && durParam.Seconds > 0 {
		extShipSec = durParam.Seconds
	}
	exHenDur := time.Duration(extShipSec*ftlMult) * time.Second
	cutoff := dubcapEnd.Add(-exHenDur)

	if cutoff.After(dubcapStart) {
		wiggleRoom := cutoff.Sub(dubcapStart)
		fmt.Fprintf(b, "💡 *Double %s window: Launch 1st Extended by <t:%d:t> (<t:%d:R>) to fit a 2nd Dubcap launch (%s wiggle room after start).*\n",
			dubcapWindowLabel(dubcapTargetShip), cutoff.Unix(), cutoff.Unix(), bottools.FmtDuration(wiggleRoom))
	}

	if len(activeMissions) == 0 {
		b.WriteString("No active rockets deployed. You can schedule new launches freely to land within the Dubcap window!\n")
		return
	}

	b.WriteString("\n**Slot Landing Analysis**:\n")
	for i, m := range activeMissions {
		shipType := m.GetShip()
		shipName := ei.MissionInfo_Spaceship_name[int32(shipType)]
		if int(shipType) < len(ei.MissionArt.Ships) {
			shipName = ei.MissionArt.Ships[shipType].Name
		}

		returnSec := int64(m.GetStartTimeDerived() + m.GetDurationSeconds())
		if returnSec == 0 && m.GetSecondsRemaining() > 0 {
			returnSec = now.Unix() + int64(m.GetSecondsRemaining())
		}
		returnTime := time.Unix(returnSec, 0).UTC()
		isAlreadyLanded := returnSec <= now.Unix()

		canRunFiller := !isVirtueFarm || isOnHumility
		shortDurationSec := 1200.0 // Default 20m
		fillerName := "Short"

		fueledMission := getFuelingMission(backup, isVirtueFarm)
		if fueledMission != nil && len(fueledMission.GetFuel()) > 0 {
			fShipType := fueledMission.GetShip()
			fDurType := fueledMission.GetDurationType()
			if durParam, ok := ei.GetShipMissionParams(fShipType, fDurType); ok && durParam.Seconds > 0 {
				shortDurationSec = durParam.Seconds
				fName := ei.MissionInfo_Spaceship_name[int32(fShipType)]
				if int(fShipType) < len(ei.MissionArt.Ships) {
					fName = ei.MissionArt.Ships[fShipType].Name
				}
				fillerName = fmt.Sprintf("%s %s (Fueled)", formatDurationTypeName(fDurType), fName)
			}
		} else if durParam, ok := ei.GetShipMissionParams(shipType, ei.MissionInfo_SHORT); ok && durParam.Seconds > 0 {
			shortDurationSec = durParam.Seconds
		}
		shortDuration := time.Duration(shortDurationSec*ftlMult) * time.Second

		if isAlreadyLanded {
			fmt.Fprintf(b, "- **Slot %d** (`%s`): 🟢 **Landed & Ready to Collect!** (Returned <t:%d:R>)\n",
				i+1, shipName, returnSec)

			if isCurrentlyActive {
				if i < launchesPossible {
					if isVirtueFarm && !isOnHumility {
						b.WriteString("  - 🎯 *Recommendation: Tank fuel ready! Shift to Humility to launch Extended now during Dubcap!*\n")
					} else {
						b.WriteString("  - 🎯 *Recommendation: Ready for immediate Extended launch now during Dubcap!*\n")
					}
				} else {
					_, missing := getDubcapMissingFuel(backup, farmEgg, isVirtueFarm, dubcapTargetShip, i+1)
					if isVirtueFarm && !isOnHumility {
						fmt.Fprintf(b, "  - ⛽ *Recommendation: Bank required fuel (%s) into tank before shifting to Humility to launch!*\n", missing)
					} else {
						fmt.Fprintf(b, "  - ⛽ *Recommendation: Refill tank (%s) to launch Extended during Dubcap!*\n", missing)
					}
				}
			} else {
				// Before Dubcap starts
				leadTime := dubcapStart.Sub(now)
				if canRunFiller && leadTime > shortDuration {
					fillerEnd := now.Add(shortDuration)
					fmt.Fprintf(b, "  - 💡 *Recommendation: Run a **%s** filler mission next; lands at <t:%d:t>, right in time for Dubcap!*\n",
						fillerName, fillerEnd.Unix())
				} else {
					if i < launchesPossible {
						if isVirtueFarm && !isOnHumility {
							b.WriteString("  - 🎯 *Recommendation: Tank fuel ready! Ready for immediate Extended launch once you shift to Humility for Dubcap!*\n")
						} else {
							b.WriteString("  - 🎯 *Recommendation: Ready for immediate Extended launch once Dubcap begins!*\n")
						}
					} else {
						_, missing := getDubcapMissingFuel(backup, farmEgg, isVirtueFarm, dubcapTargetShip, i+1)
						if isVirtueFarm && !isOnHumility {
							fmt.Fprintf(b, "  - ⛽ *Recommendation: Bank required fuel (%s) into tank before shifting to Humility for Dubcap!*\n", missing)
						} else {
							fmt.Fprintf(b, "  - ⛽ *Recommendation: Tank needs more fuel (%s) before Dubcap begins!*\n", missing)
						}
					}
				}
			}
		} else if returnTime.Before(dubcapStart) {
			// Lands in future, but BEFORE Dubcap starts
			leadTime := dubcapStart.Sub(returnTime)
			fmt.Fprintf(b, "- **Slot %d** (`%s`): Lands <t:%d:R> (%.1fh before Dubcap)\n",
				i+1, shipName, returnSec, leadTime.Hours())

			if canRunFiller && leadTime > shortDuration {
				fillerEnd := returnTime.Add(shortDuration)
				fmt.Fprintf(b, "  - 💡 *Recommendation: Run a **%s** filler mission next; lands at <t:%d:t>, right in time for Dubcap!*\n",
					fillerName, fillerEnd.Unix())
			} else {
				if i < launchesPossible {
					if isVirtueFarm && !isOnHumility {
						b.WriteString("  - 🎯 *Recommendation: Tank fuel ready! Ready for immediate Extended launch once you shift to Humility for Dubcap!*\n")
					} else {
						b.WriteString("  - 🎯 *Recommendation: Ready for immediate Extended launch once Dubcap begins!*\n")
					}
				} else {
					_, missing := getDubcapMissingFuel(backup, farmEgg, isVirtueFarm, dubcapTargetShip, i+1)
					if isVirtueFarm && !isOnHumility {
						fmt.Fprintf(b, "  - ⛽ *Recommendation: Bank required fuel (%s) into tank before shifting to Humility for Dubcap!*\n", missing)
					} else {
						fmt.Fprintf(b, "  - ⛽ *Recommendation: Tank needs more fuel (%s) before Dubcap begins!*\n", missing)
					}
				}
			}
		} else if returnTime.Before(dubcapEnd) {
			// Lands DURING the 48h event window
			timeLeftInDubcap := dubcapEnd.Sub(returnTime)
			fmt.Fprintf(b, "- **Slot %d** (`%s`): Lands <t:%d:R> (**DURING DUBCAP!** 🎉)\n",
				i+1, shipName, returnSec)

			if timeLeftInDubcap > exHenDur {
				buffer := timeLeftInDubcap - exHenDur
				fmt.Fprintf(b, "  - 🌟 *Amazing timing: Launch an Extended mission right away; returns in time for a **2nd Dubcap launch**! (%s buffer before cutoff)*\n",
					bottools.FmtDuration(buffer))
			} else {
				fmt.Fprintf(b, "  - 🚀 *Launch your best Extended mission before event ends <t:%d:R> to claim 2x capacity!*\n", dubcapEnd.Unix())
			}
		} else {
			// Lands AFTER event ends
			fmt.Fprintf(b, "- **Slot %d** (`%s`): Lands <t:%d:R> (After Dubcap ends ⚠️)\n",
				i+1, shipName, returnSec)
		}
	}
}

var dubcapNowFunc = time.Now

// getNextSundayEvent calculates the active or next Sunday 9 AM Pacific event window (lasting 48 hours).
func getNextSundayEvent() (start time.Time, end time.Time) {
	now := dubcapNowFunc().UTC()
	pacificLoc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		pacificLoc = time.FixedZone("PDT", -7*3600)
	}

	nowPacific := now.In(pacificLoc)
	daysSinceSunday := int(nowPacific.Weekday())

	targetDate := time.Date(nowPacific.Year(), nowPacific.Month(), nowPacific.Day(), 9, 0, 0, 0, pacificLoc).AddDate(0, 0, -daysSinceSunday)
	eventEnd := targetDate.Add(48 * time.Hour)

	if !nowPacific.Before(eventEnd) {
		targetDate = targetDate.AddDate(0, 0, 7)
		eventEnd = targetDate.Add(48 * time.Hour)
	}

	return targetDate.UTC(), eventEnd.UTC()
}

// collectAllMissions returns a fresh slice combining mission archive and active missions
// without mutating the backing array of either slice.
func collectAllMissions(afxDB *ei.ArtifactsDB) []*ei.MissionInfo {
	if afxDB == nil {
		return nil
	}
	archive := afxDB.GetMissionArchive()
	infos := afxDB.GetMissionInfos()
	all := make([]*ei.MissionInfo, 0, len(archive)+len(infos))
	all = append(all, archive...)
	all = append(all, infos...)
	return all
}

// isAuthorizedLaunchPlannerTarget checks whether actorID is allowed to interact with targetID's launch planner.
func isAuthorizedLaunchPlannerTarget(actorID, channelID, targetID string) bool {
	if targetID == "" || actorID == targetID {
		return true
	}
	effectiveID := farmerstate.GetEffectiveUserID(actorID, channelID)
	if effectiveID == targetID {
		return true
	}
	for _, alt := range farmerstate.GetUserAltsWithSavedEID(effectiveID) {
		if alt.ID == targetID {
			return true
		}
	}
	if effectiveID != actorID {
		for _, alt := range farmerstate.GetUserAltsWithSavedEID(actorID) {
			if alt.ID == targetID {
				return true
			}
		}
	}
	return false
}

// dubcapWindowLabel returns a concise Extended ship label for the Dubcap double-launch window advice.
func dubcapWindowLabel(ship ei.MissionInfo_Spaceship) string {
	switch ship {
	case ei.MissionInfo_ATREGGIES:
		return "ExLiner"
	case ei.MissionInfo_HENERPRISE:
		return "ExHen"
	default:
		return "Extended " + getShipDisplayName(ship)
	}
}

// highestUnlockedShip returns the highest ship tier present in the player's mission history,
// or fallback when no missions exist.
func highestUnlockedShip(backup *ei.Backup, fallback ei.MissionInfo_Spaceship) ei.MissionInfo_Spaceship {
	if backup == nil || backup.GetArtifactsDb() == nil {
		return fallback
	}
	found := false
	maxShip := ei.MissionInfo_CHICKEN_ONE
	for _, m := range collectAllMissions(backup.GetArtifactsDb()) {
		if m != nil && int(m.GetShip()) >= 0 && int(m.GetShip()) < 11 {
			if !found || m.GetShip() > maxShip {
				maxShip = m.GetShip()
				found = true
			}
		}
	}
	if !found {
		return fallback
	}
	return maxShip
}

// hasUnlockedHenliner checks if the player has unlocked Atreggies Henliner.
func hasUnlockedHenliner(backup *ei.Backup) bool {
	if backup == nil || backup.GetArtifactsDb() == nil {
		return false
	}
	for _, m := range collectAllMissions(backup.GetArtifactsDb()) {
		if m != nil && m.GetShip() == ei.MissionInfo_ATREGGIES {
			return true
		}
	}
	return false
}

// getShipDisplayName returns the user-friendly display name for a ship.
func getShipDisplayName(s ei.MissionInfo_Spaceship) string {
	if int(s) >= 0 && int(s) < len(ei.MissionArt.Ships) {
		return ei.MissionArt.Ships[s].Name
	}
	if name, ok := ei.MissionInfo_Spaceship_name[int32(s)]; ok {
		return name
	}
	return fmt.Sprintf("Ship %d", s)
}

// getUnlockedVirtueShips returns all ships unlocked by the player up to their highest launched ship.
func getUnlockedVirtueShips(backup *ei.Backup) []ei.MissionInfo_Spaceship {
	maxShip := ei.MissionInfo_CHICKEN_ONE
	if backup != nil && backup.GetArtifactsDb() != nil {
		for _, m := range collectAllMissions(backup.GetArtifactsDb()) {
			if m != nil && m.GetShip() > maxShip && int(m.GetShip()) < 11 {
				maxShip = m.GetShip()
			}
		}
	}
	if maxShip == ei.MissionInfo_CHICKEN_ONE {
		maxShip = ei.MissionInfo_ATREGGIES
	}

	var ships []ei.MissionInfo_Spaceship
	for s := ei.MissionInfo_CHICKEN_ONE; s <= maxShip; s++ {
		ships = append(ships, s)
	}
	return ships
}

// getSelectedVirtueShips returns the player's selected pool of virtue ships.
func getSelectedVirtueShips(targetID string, unlocked []ei.MissionInfo_Spaceship) []ei.MissionInfo_Spaceship {
	saved := farmerstate.GetMiscSettingString(targetID, "launch_planner_virtue_ships")
	unlockedMap := make(map[ei.MissionInfo_Spaceship]bool)
	for _, s := range unlocked {
		unlockedMap[s] = true
	}

	if saved != "" {
		parts := strings.Split(saved, ",")
		var pool []ei.MissionInfo_Spaceship
		for _, p := range parts {
			if id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 32); err == nil {
				ship := ei.MissionInfo_Spaceship(id)
				if unlockedMap[ship] {
					pool = append(pool, ship)
				}
			}
		}
		if len(pool) > 0 {
			sort.Slice(pool, func(i, j int) bool {
				return pool[i] < pool[j]
			})
			return pool
		}
	}

	// Default to all unlocked ships
	return unlocked
}

// needsAllStarsHunt checks if any candidate ships (or all ships if pool is empty) still need Launch Points to reach max stars.
func needsAllStarsHunt(backup *ei.Backup, pool []ei.MissionInfo_Spaceship) bool {
	if backup == nil || backup.GetArtifactsDb() == nil {
		return true
	}

	allMissions := collectAllMissions(backup.GetArtifactsDb())
	if len(allMissions) == 0 {
		return true
	}

	var shipLP [11]float64
	for _, mi := range allMissions {
		if mi == nil || mi.GetStatus() < ei.MissionInfo_EXPLORING {
			continue
		}
		s := int(mi.GetShip())
		if s >= 0 && s < 11 {
			switch mi.GetDurationType() {
			case ei.MissionInfo_SHORT, ei.MissionInfo_TUTORIAL:
				shipLP[s] += 1.0
			case ei.MissionInfo_LONG:
				shipLP[s] += 1.4
			case ei.MissionInfo_EPIC:
				shipLP[s] += 1.8
			default:
				shipLP[s] += 1.0
			}
		}
	}

	candidateShips := pool
	if len(candidateShips) == 0 {
		for s := 0; s < 11; s++ {
			candidateShips = append(candidateShips, ei.MissionInfo_Spaceship(s))
		}
	}

	for _, s := range candidateShips {
		idx := int(s)
		if idx < 0 || idx >= len(ei.ShipMaxLaunchPoints) {
			continue
		}
		if shipLP[idx] < ei.ShipMaxLaunchPoints[idx] {
			return true
		}
	}

	return false
}

// findNextAllStarsShip identifies which ship to launch for fastest All Stars Club progress.
// If pool is non-empty, only ships in pool are considered.
func findNextAllStarsShip(backup *ei.Backup, pool []ei.MissionInfo_Spaceship) (string, ei.MissionInfo_Spaceship, ei.MissionInfo_DurationType) {
	defaultShip := ei.MissionInfo_ATREGGIES
	if len(pool) > 0 {
		defaultShip = pool[len(pool)-1]
	}

	if backup == nil || backup.GetArtifactsDb() == nil {
		shipName := getShipDisplayName(defaultShip)
		return fmt.Sprintf("Short %s", shipName), defaultShip, ei.MissionInfo_SHORT
	}

	allMissions := collectAllMissions(backup.GetArtifactsDb())
	var shipLP [11]float64
	for _, mi := range allMissions {
		if mi == nil || mi.GetStatus() < ei.MissionInfo_EXPLORING {
			continue
		}
		s := int(mi.GetShip())
		if s >= 0 && s < 11 {
			switch mi.GetDurationType() {
			case ei.MissionInfo_SHORT, ei.MissionInfo_TUTORIAL:
				shipLP[s] += 1.0
			case ei.MissionInfo_LONG:
				shipLP[s] += 1.4
			case ei.MissionInfo_EPIC:
				shipLP[s] += 1.8
			default:
				shipLP[s] += 1.0
			}
		}
	}

	candidateShips := pool
	if len(candidateShips) == 0 {
		maxShip := highestUnlockedShip(backup, ei.MissionInfo_ATREGGIES)
		for s := ei.MissionInfo_CHICKEN_ONE; s <= maxShip; s++ {
			candidateShips = append(candidateShips, s)
		}
	}

	// Find the unmaxed ship with the shortest estimated wall-clock time to max stars
	// (remaining LP * short mission duration), breaking ties by least remaining LP.
	minRemainingTime := math.MaxFloat64
	minRemainingLP := math.MaxFloat64
	bestShip := defaultShip

	for _, s := range candidateShips {
		idx := int(s)
		if idx < 0 || idx >= len(ei.ShipMaxLaunchPoints) {
			continue
		}
		maxLP := ei.ShipMaxLaunchPoints[idx]
		if shipLP[idx] < maxLP {
			remaining := maxLP - shipLP[idx]
			shortSec := float64(idx+1) * 1200.0
			if durParam, ok := ei.GetShipMissionParams(s, ei.MissionInfo_SHORT); ok && durParam.Seconds > 0 {
				shortSec = durParam.Seconds
			}
			estTime := remaining * shortSec
			if estTime < minRemainingTime || (estTime == minRemainingTime && remaining < minRemainingLP) {
				minRemainingTime = estTime
				minRemainingLP = remaining
				bestShip = s
			}
		}
	}

	shipName := getShipDisplayName(bestShip)
	if minRemainingLP < math.MaxFloat64 {
		return fmt.Sprintf("Short %s (%.1f LP needed)", shipName, minRemainingLP), bestShip, ei.MissionInfo_SHORT
	}

	return fmt.Sprintf("Short %s (Stars maxed ⭐)", shipName), bestShip, ei.MissionInfo_SHORT
}

func formatDurationTypeName(durType ei.MissionInfo_DurationType) string {
	switch durType {
	case ei.MissionInfo_LONG:
		return "Standard"
	case ei.MissionInfo_EPIC:
		return "Extended"
	case ei.MissionInfo_TUTORIAL:
		return "Tutorial"
	default:
		return "Short"
	}
}

func getGoalLabel(goal string) string {
	switch goal {
	case GoalArtifactHunt:
		return "🏆 Artifact Hunting (Best Ships)"
	case GoalFuelEfficiency:
		return "📦 Most Artifacts / Used Fuel (Extended Henerprise)"
	case GoalAllStars:
		return "⭐ All Stars Club (Fastest LP)"
	case GoalEnlightenment:
		return "🧘 Maximize Enlightenment Run"
	default:
		return "🏆 Artifact Hunting"
	}
}

func getTargetArtifact(m *ei.MissionInfo) (ei.ArtifactSpec_Name, bool) {
	if m == nil {
		return 0, false
	}
	if m.TargetArtifact != nil && *m.TargetArtifact != ei.ArtifactSpec_UNKNOWN {
		return *m.TargetArtifact, true
	}
	if m.GetTargetArtifact() != 0 && m.GetTargetArtifact() != ei.ArtifactSpec_UNKNOWN {
		return m.GetTargetArtifact(), true
	}
	return 0, false
}

func getTargetArtifactName(target ei.ArtifactSpec_Name) string {
	if name, ok := ei.ArtifactTypeName[int32(target)]; ok && name != "" {
		return name
	}
	s := target.String()
	s = strings.TrimPrefix(s, "ArtifactSpec_")
	s = strings.ReplaceAll(s, "_", " ")
	return s
}

func getTargetArtifactEmoji(target ei.ArtifactSpec_Name) string {
	candidates := getTargetEmojiCandidates(target)
	for _, cand := range candidates {
		if md, ok := ei.GetBotEmojiMarkdownIfExists(cand); ok {
			return md
		}
	}
	if len(candidates) > 0 {
		md := ei.GetBotEmojiMarkdown(candidates[0])
		if md != "" && md != "<::>" && !strings.Contains(md, "unknown") {
			return md
		}
	}
	return ""
}

func getTargetEmojiCandidates(target ei.ArtifactSpec_Name) []string {
	switch target {
	case ei.ArtifactSpec_TACHYON_STONE, ei.ArtifactSpec_TACHYON_STONE_FRAGMENT:
		return []string{"st_T4", "afx_tachyon_stone_4", "TACHYON_T4C", "TACHYON_4"}
	case ei.ArtifactSpec_QUANTUM_STONE, ei.ArtifactSpec_QUANTUM_STONE_FRAGMENT:
		return []string{"st_Q4", "afx_quantum_stone_4", "QUANTUM_T4C", "QUANTUM_4"}
	case ei.ArtifactSpec_LIFE_STONE, ei.ArtifactSpec_LIFE_STONE_FRAGMENT:
		return []string{"st_Li4", "afx_life_stone_4", "LIFE_T4C", "LIFE_4"}
	case ei.ArtifactSpec_LUNAR_STONE, ei.ArtifactSpec_LUNAR_STONE_FRAGMENT:
		return []string{"st_Lu4", "afx_lunar_stone_4", "LUNAR_T4C", "LUNAR_4"}
	case ei.ArtifactSpec_DILITHIUM_STONE, ei.ArtifactSpec_DILITHIUM_STONE_FRAGMENT:
		return []string{"st_Di4", "DILITHIUM_T4C", "DILITHIUM_4"}
	case ei.ArtifactSpec_SHELL_STONE, ei.ArtifactSpec_SHELL_STONE_FRAGMENT:
		return []string{"st_Sh4", "SHELL_T4C", "SHELL_4"}
	case ei.ArtifactSpec_SOUL_STONE, ei.ArtifactSpec_SOUL_STONE_FRAGMENT:
		return []string{"st_So4", "SOUL_T4C", "SOUL_4"}
	case ei.ArtifactSpec_PROPHECY_STONE, ei.ArtifactSpec_PROPHECY_STONE_FRAGMENT:
		return []string{"st_Pr4", "PROPHECY_T4C", "PROPHECY_4"}
	case ei.ArtifactSpec_CLARITY_STONE, ei.ArtifactSpec_CLARITY_STONE_FRAGMENT:
		return []string{"st_Cl4", "CLARITY_T4C", "CLARITY_4"}
	case ei.ArtifactSpec_TERRA_STONE, ei.ArtifactSpec_TERRA_STONE_FRAGMENT:
		return []string{"st_Te4", "TERRA_T4C", "TERRA_4"}
	case ei.ArtifactSpec_GOLD_METEORITE:
		return []string{"afx_gold_meteorite_3", "GOLD_T3C", "GOLD_T3", "GOLD_3"}
	case ei.ArtifactSpec_TAU_CETI_GEODE:
		return []string{"afx_tau_ceti_geode_3", "GEODE_T3C", "GEODE_T3", "GEODE_3"}
	case ei.ArtifactSpec_SOLAR_TITANIUM:
		return []string{"afx_solar_titanium_3", "TITANIUM_T3C", "TITANIUM_T3", "TITANIUM_3"}
	}

	if short, ok := ei.ShortArtifactName[int32(target)]; ok && short != "" {
		return []string{
			fmt.Sprintf("%sT4C", short),
			fmt.Sprintf("%sT4", short),
			fmt.Sprintf("%s4", short),
			fmt.Sprintf("%sT3C", short),
		}
	}
	return nil
}
