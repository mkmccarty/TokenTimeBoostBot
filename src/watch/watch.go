package watch

import (
	"encoding/json"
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
	WatchTypeContract     = "contract"
	WatchTypeColleggtible = "colleggtible"
	WatchTypeEvent        = "event"
)

var (
	newColleggtibles []string
	newCollMutex     sync.Mutex
)

// AddNewColleggtible registers a newly detected custom egg ID.
func AddNewColleggtible(id string) {
	newCollMutex.Lock()
	defer newCollMutex.Unlock()
	newColleggtibles = append(newColleggtibles, id)
}
func getEventName(eventType string) string {
	switch eventType {
	case "boost-duration":
		return "Boost Duration"
	case "boost-sale":
		return "Boost Sale"
	case "crafting-sale":
		return "Crafting Sale"
	case "drone-boost":
		return "Drone Boost"
	case "earnings-boost":
		return "Earnings Boost"
	case "epic-research-sale":
		return "Epic Research Sale"
	case "gift-boost":
		return "Generous Gifts"
	case "hab-sale":
		return "Hab Sale"
	case "mission-capacity":
		return "Mission Capacity"
	case "mission-duration":
		return "Mission Duration"
	case "mission-fuel":
		return "Mission Fuel"
	case "piggy-boost":
		return "Piggy Boost"
	case "piggy-cap-boost":
		return "Uncapped Piggy"
	case "prestige-boost":
		return "Prestige Boost"
	case "research-sale":
		return "Research Sale"
	case "shell-sale":
		return "Shell Sale"
	case "vehicle-sale":
		return "Vehicle Sale"
	default:
		return eventType
	}
}

var watchedEventTypes = []string{
	"boost-duration",
	"boost-sale",
	"crafting-sale",
	"drone-boost",
	"earnings-boost",
	"epic-research-sale",
	"gift-boost",
	"hab-sale",
	"mission-capacity",
	"mission-duration",
	"mission-fuel",
	"piggy-boost",
	"piggy-cap-boost",
	"prestige-boost",
	"research-sale",
	"shell-sale",
	"vehicle-sale",
}

func getEventChoices() []dc.Choice[string] {
	choices := make([]dc.Choice[string], len(watchedEventTypes))
	for i, eventType := range watchedEventTypes {
		choices[i] = dc.Choice[string]{
			Name:  getEventName(eventType),
			Value: eventType,
		}
	}
	return choices
}

func parseEventWatchTarget(targetID string) (eventType string, ultra bool, repeat bool) {
	parts := strings.Split(targetID, ":")
	if len(parts) >= 1 {
		eventType = parts[0]
	}
	ultra = false
	if len(parts) >= 2 {
		ultra = parts[1] == "true"
	}
	repeat = false
	if len(parts) >= 3 {
		repeat = parts[2] == "true"
	}
	return
}

func markEventNotified(userID string, eventID string) bool {
	notifiedStr := farmerstate.GetMiscSettingString(userID, "notified_events")
	var notified []string
	if notifiedStr != "" {
		_ = json.Unmarshal([]byte(notifiedStr), &notified)
	}
	for _, id := range notified {
		if id == eventID {
			return false // already notified
		}
	}
	notified = append(notified, eventID)
	// Keep the list size bounded, e.g., last 50 events
	if len(notified) > 50 {
		notified = notified[len(notified)-50:]
	}
	b, _ := json.Marshal(notified)
	farmerstate.SetMiscSettingString(userID, "notified_events", string(b))
	return true
}

// GetSlashWatchCommand returns the slash command definition for /watch.
func GetSlashWatchCommand(cmd string) *dc.Command {
	command := dc.Command{
		Name:        cmd,
		Description: "Watch for contracts or colleggtibles and get notified when they become available.",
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
			dc.SubCommand{
				Name:        "contract",
				Description: "Watch a specific contract.",
				Options: []dc.Option{
					dc.StringOption{
						Name:         "contract-id",
						Description:  "Contract ID to watch.",
						Required:     true,
						Autocomplete: true,
					},
				},
			},
			dc.SubCommand{
				Name:        "colleggtible",
				Description: "Watch a specific colleggtible.",
				Options: []dc.Option{
					dc.StringOption{
						Name:         "colleggtible-id",
						Description:  "Colleggtible to watch.",
						Required:     true,
						Autocomplete: true,
					},
				},
			},
			dc.SubCommand{
				Name:        "event",
				Description: "Watch for a specific type of event.",
				Options: []dc.Option{
					dc.StringOption{
						Name:        "event-type",
						Description: "Type of event to watch.",
						Required:    true,
						Choices:     getEventChoices(),
					},
					dc.BoolOption{
						Name:        "ultra",
						Description: "Include Ultra events (default: false)?",
						Required:    false,
					},
					dc.BoolOption{
						Name:        "repeat",
						Description: "Should this watch repeat (keep notifying every time the event starts)?",
						Required:    false,
					},
				},
			},
			dc.SubCommand{
				Name:        "missing",
				Description: "Automatically watch all missing contracts and colleggtibles based on your EI backup.",
			},
			dc.SubCommand{
				Name:        "status",
				Description: "View and manage your active watches.",
			},
		},
	}
	return &command
}

// HandleWatch handles the /watch command through the dc facade.
//
// It still takes a raw session for ei.GetFirstContactFromAPI, which is not on
// the facade yet. Every Discord call it makes itself goes through e.
func HandleWatch(e *dc.CommandEvent) {
	subcmd, ok := e.Subcommand()
	if !ok {
		return
	}

	effectiveUserID, expiresAt, isActAs := farmerstate.GetEffectiveUserIDAndExpiry(e.UserID(), e.ChannelID())
	userID := effectiveUserID

	var actAsNotice string
	if isActAs {
		if farmerstate.IsActAsForever(expiresAt) {
			actAsNotice = fmt.Sprintf("\n*(Acting as <@%s>)*", effectiveUserID)
		} else {
			actAsNotice = fmt.Sprintf("\n*(Acting as <@%s>, expires <t:%d:R>)*", effectiveUserID, expiresAt.Unix())
		}
	}

	switch subcmd {
	case "contract":
		_ = e.Defer(true)
		contractID, _ := e.OptString("contract-id")
		if contractID == "" {
			_ = e.Followup(dc.Message{Content: "Please provide a valid contract ID."})
			return
		}

		// If they already have a watch for this contract, toggle it off (clear it)
		hasWatch := false
		watches := farmerstate.GetWatchesForUser(userID)
		for _, w := range watches {
			if w.WatchType == WatchTypeContract && w.TargetID == contractID {
				hasWatch = true
				break
			}
		}
		if hasWatch {
			farmerstate.DeleteWatch(userID, WatchTypeContract, contractID)
			_ = e.Followup(dc.Message{Content: fmt.Sprintf("Watch for contract `%s` cleared/removed.%s", contractID, actAsNotice)})
			return
		}

		// If contract is currently active, clear the watch instead of adding it
		isActive := false
		for _, c := range ei.EggIncContracts {
			if c.ID == contractID && !c.Predicted {
				isActive = true
				break
			}
		}
		if isActive {
			farmerstate.DeleteWatch(userID, WatchTypeContract, contractID)
			_ = e.Followup(dc.Message{Content: fmt.Sprintf("Contract `%s` is currently active. Watch cleared/removed.%s", contractID, actAsNotice)})
			return
		}

		farmerstate.AddWatch(userID, WatchTypeContract, contractID)
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("Success! Added watch for contract: `%s`.%s", contractID, actAsNotice)})

	case "colleggtible":
		_ = e.Defer(true)
		colleggtibleID, _ := e.OptString("colleggtible-id")
		if colleggtibleID == "" {
			_ = e.Followup(dc.Message{Content: "Please provide a valid colleggtible ID."})
			return
		}

		// If they already have a watch for this colleggtible, toggle it off (clear it)
		hasWatch := false
		watches := farmerstate.GetWatchesForUser(userID)
		for _, w := range watches {
			if w.WatchType == WatchTypeColleggtible && w.TargetID == colleggtibleID {
				hasWatch = true
				break
			}
		}
		if hasWatch {
			farmerstate.DeleteWatch(userID, WatchTypeColleggtible, colleggtibleID)
			msg := fmt.Sprintf("Watch for colleggtible `%s` cleared/removed.", colleggtibleID)
			if colleggtibleID == "new" {
				msg = "Watch for any **NEW COLLEGGTIBLES** cleared/removed."
			}
			_ = e.Followup(dc.Message{Content: msg + actAsNotice})
			return
		}

		// If colleggtible is currently active, clear the watch instead of adding it
		if colleggtibleID != "new" {
			isActive := false
			activeContractName := ""
			for _, c := range ei.EggIncContracts {
				if c.Predicted {
					continue
				}
				if c.EggName == colleggtibleID {
					isActive = true
					activeContractName = c.Name
					break
				}
			}
			if isActive {
				farmerstate.DeleteWatch(userID, WatchTypeColleggtible, colleggtibleID)
				_ = e.Followup(dc.Message{Content: fmt.Sprintf("Colleggtible `%s` is currently active (offered in contract **%s**). Watch cleared/removed.%s", colleggtibleID, activeContractName, actAsNotice)})
				return
			}
		}

		farmerstate.AddWatch(userID, WatchTypeColleggtible, colleggtibleID)
		msgContent := fmt.Sprintf("Success! Added watch for colleggtible: `%s`.", colleggtibleID)
		if colleggtibleID == "new" {
			msgContent = "Success! Added watch for any **NEW COLLEGGTIBLES**."
		}
		_ = e.Followup(dc.Message{Content: msgContent + actAsNotice})

	case "event":
		_ = e.Defer(true)
		eventType, _ := e.OptString("event-type")
		ultra, _ := e.OptBool("ultra")
		repeat, _ := e.OptBool("repeat")
		if eventType == "" {
			_ = e.Followup(dc.Message{Content: "Please provide a valid event type."})
			return
		}

		targetID := fmt.Sprintf("%s:%t:%t", eventType, ultra, repeat)

		// If they already have a watch for this exact event configuration, toggle it off (clear it)
		hasWatch := false
		watches := farmerstate.GetWatchesForUser(userID)
		for _, w := range watches {
			if w.WatchType == WatchTypeEvent && w.TargetID == targetID {
				hasWatch = true
				break
			}
		}
		if hasWatch {
			farmerstate.DeleteWatch(userID, WatchTypeEvent, targetID)
			_ = e.Followup(dc.Message{Content: fmt.Sprintf("Watch for event `%s` (include ultra: `%t`, repeat: `%t`) cleared/removed.%s", eventType, ultra, repeat, actAsNotice)})
			return
		}

		farmerstate.AddWatch(userID, WatchTypeEvent, targetID)
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("Success! Added watch for event: `%s` (include ultra: `%t`, repeat: `%t`).%s", eventType, ultra, repeat, actAsNotice)})

	case "missing":
		_ = e.Defer(true)
		eiID := farmerstate.GetMiscSettingString(userID, "encrypted_ei_id")
		if eiID == "" {
			msg := "No EIID found. Please run the `/register` command first to link your account."
			if isActAs {
				msg = fmt.Sprintf("No EIID found for <@%s>. Please link their account first with `/register`.", effectiveUserID)
			}
			_ = e.Followup(dc.Message{Content: msg})
			return
		}
		backup, _ := ei.GetFirstContactFromAPI(eiID, userID, true)
		if backup == nil {
			_ = e.Followup(dc.Message{Content: "Failed to retrieve your player data from Egg Inc API. Please try again later."})
			return
		}
		farmerstate.SetFarmerBackupDetails(userID, backup)

		completed := make(map[string]bool)
		ownedColleggtibles := make(map[string]bool)

		if backup.GetContracts() != nil {
			for _, c := range append(backup.GetContracts().GetArchive(), backup.GetContracts().GetContracts()...) {
				if c == nil {
					continue
				}
				id := c.GetContractIdentifier()
				if id == "" && c.GetContract() != nil {
					id = c.GetContract().GetIdentifier()
				}
				if id != "" {
					completed[id] = true
				}
				eggID := ""
				if c.GetContract() != nil {
					eggID = c.GetContract().GetCustomEggId()
				} else if id != "" {
					if contractInfo, ok := ei.GetEggIncContract(id); ok {
						if contractInfo.Egg == int32(ei.Egg_CUSTOM_EGG) {
							eggID = contractInfo.EggName
						}
					}
				}
				if eggID == "" {
					continue
				}
				if c.GetMaxFarmSizeReached() >= 1e7 {
					ownedColleggtibles[eggID] = true
				}
			}
		}

		var missingContracts []string
		for id, c := range ei.EggIncContractsAll {
			if c.Predicted {
				continue
			}
			if id == "first-contract" {
				continue
			}
			if !completed[id] {
				missingContracts = append(missingContracts, id)
			}
		}

		var missingColleggtibles []string
		for id := range ei.CustomEggMap {
			if !ownedColleggtibles[id] {
				missingColleggtibles = append(missingColleggtibles, id)
			}
		}

		for _, contractID := range missingContracts {
			farmerstate.AddWatch(userID, WatchTypeContract, contractID)
		}
		for _, eggID := range missingColleggtibles {
			farmerstate.AddWatch(userID, WatchTypeColleggtible, eggID)
		}

		renderStatusPage(e, userID, 0, false)

	case "status":
		_ = e.Defer(true)
		renderStatusPage(e, userID, 0, false)
	}
}

// HandleWatchAutoComplete handles autocomplete requests for /watch parameters.
func HandleWatchAutoComplete(e *dc.AutocompleteEvent) {
	subcmd, ok := e.Subcommand()
	if !ok {
		return
	}

	if subcmd == "contract" {
		boost.HandleAllContractsAutoComplete(e)
		return
	}

	if subcmd == "colleggtible" {
		name, value := e.FocusedOption()
		searchString := ""
		if name == "colleggtible-id" {
			searchString = strings.ToLower(value)
		}

		choices := make([]dc.Choice[string], 0)
		if searchString == "" || strings.Contains("new colleggtible", searchString) {
			choices = append(choices, dc.Choice[string]{
				Name:  "NEW COLLEGGTIBLE",
				Value: "new",
			})
		}
		type eggChoice struct {
			Name string
			ID   string
		}
		var list []eggChoice
		for id, egg := range ei.CustomEggMap {
			if egg != nil {
				if searchString == "" || strings.Contains(strings.ToLower(egg.Name), searchString) || strings.Contains(strings.ToLower(id), searchString) {
					list = append(list, eggChoice{Name: egg.Name, ID: id})
				}
			}
		}
		sort.Slice(list, func(i, j int) bool {
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		})

		for _, item := range list {
			choices = append(choices, dc.Choice[string]{
				Name:  item.Name,
				Value: item.ID,
			})
		}
		if len(choices) > 25 {
			choices = choices[:25]
		}

		_ = e.RespondChoices(choices)
	}
}

func formatWatchQuietHours(now time.Time, quietSet bool, startTOD, endTOD int64) string {
	if !quietSet {
		return "Quiet: None"
	}
	qStart, qEnd := nextQuietWindow(now, startTOD, endTOD)
	startOff := quietOffsetFromTOD(startTOD)
	endOff := quietOffsetFromTOD(endTOD)
	if startOff != "unset" && endOff != "unset" {
		return fmt.Sprintf("Quiet: <t:%d:t>–<t:%d:t> (+%s to +%s EST)", qStart.Unix(), qEnd.Unix(), startOff, endOff)
	}
	return fmt.Sprintf("Quiet: <t:%d:t>–<t:%d:t>", qStart.Unix(), qEnd.Unix())
}

func appendTimerWatchesSection(sb *strings.Builder, now time.Time, virtueSilo *virtueSiloWatch, contractSilos []contractSiloWatch, contractCompletions []contractCompletionWatch) {
	if virtueSilo == nil && len(contractSilos) == 0 && len(contractCompletions) == 0 {
		return
	}

	sort.Slice(contractSilos, func(i, j int) bool {
		if contractSilos[i].ContractID != contractSilos[j].ContractID {
			return contractSilos[i].ContractID < contractSilos[j].ContractID
		}
		return contractSilos[i].CoopID < contractSilos[j].CoopID
	})
	sort.Slice(contractCompletions, func(i, j int) bool {
		if contractCompletions[i].ContractID != contractCompletions[j].ContractID {
			return contractCompletions[i].ContractID < contractCompletions[j].ContractID
		}
		return contractCompletions[i].CoopID < contractCompletions[j].CoopID
	})

	if sb.Len() > 0 {
		sb.WriteString("\n")
	}
	sb.WriteString("### Active Silo & Contract Watches:\n")

	anyQuiet := false
	siloIcon := ei.GetBotEmojiMarkdown("silo")

	if virtueSilo != nil {
		if virtueSilo.QuietHoursSet {
			anyQuiet = true
		}
		offsetLabel := bottools.FmtDuration(time.Duration(virtueSilo.OffsetSeconds) * time.Second)
		quietStr := formatWatchQuietHours(now, virtueSilo.QuietHoursSet, virtueSilo.QuietStartTOD, virtueSilo.QuietEndTOD)
		fmt.Fprintf(sb, "- %s **Virtue Silos** (%s before) — next check <t:%d:t> (<t:%d:R>) · %s\n",
			siloIcon, offsetLabel, virtueSilo.NextCheckAt, virtueSilo.NextCheckAt, quietStr)
	}

	for _, w := range contractSilos {
		if w.QuietHoursSet {
			anyQuiet = true
		}
		offsetLabel := bottools.FmtDuration(time.Duration(w.OffsetSeconds) * time.Second)
		quietStr := formatWatchQuietHours(now, w.QuietHoursSet, w.QuietStartTOD, w.QuietEndTOD)
		fmt.Fprintf(sb, "- %s **Contract Silos** `%s/%s` (%s before) — next check <t:%d:t> (<t:%d:R>) · %s\n",
			siloIcon, w.ContractID, w.CoopID, offsetLabel, w.NextCheckAt, w.NextCheckAt, quietStr)
	}

	for _, w := range contractCompletions {
		if w.QuietHoursSet {
			anyQuiet = true
		}
		offsetLabel := bottools.FmtDuration(time.Duration(w.OffsetSeconds) * time.Second)
		quietStr := formatWatchQuietHours(now, w.QuietHoursSet, w.QuietStartTOD, w.QuietEndTOD)
		fmt.Fprintf(sb, "- 🏁 **Contract Completion** `%s/%s` (%s before) — next check <t:%d:t> (<t:%d:R>) · %s\n",
			w.ContractID, w.CoopID, offsetLabel, w.NextCheckAt, w.NextCheckAt, quietStr)
	}

	if anyQuiet {
		sb.WriteString("-# Watches falling inside quiet hours notify before quiet hours start using their configured offset.\n")
	}
}

// renderStatusPage renders the watches status page. It serves both the slash
// command, which has nothing on screen yet and answers with a followup, and
// the page buttons, which replace the message they live on.
func renderStatusPage(e dc.InteractionEvent, userID string, page int, showClearConfirm bool) {
	watches := farmerstate.GetWatchesForUser(userID)
	virtueSilo := getVirtueSiloWatchForUser(userID)
	contractSilos := getContractSiloWatchesForUser(userID)
	contractCompletions := getContractCompletionWatchesForUser(userID)
	hasTimerWatches := virtueSilo != nil || len(contractSilos) > 0 || len(contractCompletions) > 0

	if len(watches) == 0 && !hasTimerWatches {
		msg := "You currently have no active watches."
		if userID != e.UserID() {
			msg = fmt.Sprintf("<@%s> currently has no active watches.", userID)
		}
		sendStatusPage(e, dc.Message{
			Content:      msg,
			ComponentsV1: true,
		})
		return
	}

	if len(watches) == 0 {
		var sb strings.Builder
		if userID != e.UserID() {
			fmt.Fprintf(&sb, "Active watches for <@%s>:\n", userID)
		}
		appendTimerWatchesSection(&sb, time.Now(), virtueSilo, contractSilos, contractCompletions)
		sendStatusPage(e, dc.Message{
			Content: sb.String(),
			Components: []dc.LayoutComponent{
				dc.ActionRow{
					Components: []dc.InteractiveComponent{
						dc.Button{
							Label:    "🌙 Quiet Hours",
							Style:    dc.ButtonSecondary,
							CustomID: fmt.Sprintf("watch-quiet-open#%s", userID),
						},
					},
				},
			},
			ComponentsV1: true,
		})
		return
	}

	sortStyle := farmerstate.GetMiscSettingString(userID, "watch_sort")
	if sortStyle == "" {
		sortStyle = "predicted"
	}

	contractPreds, eggPreds := boost.GetPredictedTimes()
	getPredTime := func(w farmerstate.Watch) time.Time {
		if w.WatchType == WatchTypeContract {
			return contractPreds[w.TargetID]
		}
		if w.WatchType == WatchTypeColleggtible {
			return eggPreds[w.TargetID]
		}
		return time.Time{}
	}

	sort.Slice(watches, func(i, j int) bool {
		// "new" watches should always appear first
		if watches[i].TargetID == "new" && watches[j].TargetID != "new" {
			return true
		}
		if watches[j].TargetID == "new" && watches[i].TargetID != "new" {
			return false
		}

		if sortStyle == "predicted" {
			tI := getPredTime(watches[i])
			tJ := getPredTime(watches[j])
			if !tI.IsZero() && !tJ.IsZero() {
				if !tI.Equal(tJ) {
					return tI.Before(tJ)
				}
			} else if !tI.IsZero() {
				return true
			} else if !tJ.IsZero() {
				return false
			}
		}
		// Fallback to alphabetical sorting of the target name or ID
		getName := func(w farmerstate.Watch) string {
			switch w.WatchType {
			case WatchTypeColleggtible:
				if w.TargetID == "new" {
					return "New Colleggtibles"
				}
				if egg, ok := ei.CustomEggMap[w.TargetID]; ok && egg != nil {
					return egg.Name
				}
			case WatchTypeEvent:
				eventType, ultra, repeat := parseEventWatchTarget(w.TargetID)
				eventName := getEventName(eventType)
				ultraStr := ""
				if ultra {
					ultraStr = " +" + ei.GetBotEmojiMarkdown("ultra")
				}
				repeatStr := ""
				if repeat {
					repeatStr = " 🔁"
				}
				return fmt.Sprintf("Event: %s%s%s", eventName, ultraStr, repeatStr)
			default:
				if c, ok := ei.EggIncContractsAll[w.TargetID]; ok {
					return c.Name
				}
			}
			return w.TargetID
		}
		nameI := strings.ToLower(getName(watches[i]))
		nameJ := strings.ToLower(getName(watches[j]))
		return nameI < nameJ
	})

	pageSize := 10
	totalPages := int(math.Ceil(float64(len(watches)) / float64(pageSize)))
	if page < 0 {
		page = 0
	}
	if page >= totalPages {
		page = totalPages - 1
	}

	start := page * pageSize
	end := start + pageSize
	if end > len(watches) {
		end = len(watches)
	}

	var sb strings.Builder
	if hasTimerWatches {
		appendTimerWatchesSection(&sb, time.Now(), virtueSilo, contractSilos, contractCompletions)
		sb.WriteString("\n")
	}
	if userID != e.UserID() {
		fmt.Fprintf(&sb, "### Active Watches for <@%s> (Page %d/%d):\n", userID, page+1, totalPages)
	} else {
		fmt.Fprintf(&sb, "### Your Active Watches (Page %d/%d):\n", page+1, totalPages)
	}
	for idx, w := range watches[start:end] {
		targetName := w.TargetID
		switch w.WatchType {
		case WatchTypeColleggtible:
			if w.TargetID == "new" {
				targetName = "New Colleggtibles"
			} else if egg, ok := ei.CustomEggMap[w.TargetID]; ok && egg != nil {
				targetName = egg.Name
			}
		case WatchTypeEvent:
			eventType, ultra, repeat := parseEventWatchTarget(w.TargetID)
			eventName := getEventName(eventType)
			ultraStr := ""
			if ultra {
				ultraStr = " +" + ei.GetBotEmojiMarkdown("ultra")
			}
			repeatStr := ""
			if repeat {
				repeatStr = " 🔁"
			}
			targetName = fmt.Sprintf("Event: %s%s%s", eventName, ultraStr, repeatStr)
		default:
			if c, ok := ei.EggIncContractsAll[w.TargetID]; ok {
				targetName = c.Name
			}
		}

		pTime := getPredTime(w)
		timeStr := ""
		if w.WatchType != WatchTypeEvent {
			if !pTime.IsZero() {
				if w.WatchType == WatchTypeContract {
					wedTime, nonUltraTime, ultraTime := boost.GetPredictedContractTimes(w.TargetID)
					_ = wedTime
					if !nonUltraTime.IsZero() && !ultraTime.IsZero() && !nonUltraTime.Equal(ultraTime) {
						ultraIcon := ei.GetBotEmojiMarkdown("ultra")
						normalIcon := "🔮"

						var firstLabel, secondLabel string
						var firstTime, secondTime time.Time
						var firstIcon, secondIcon string

						if ultraTime.Before(nonUltraTime) {
							firstLabel = "Ultra"
							firstTime = ultraTime
							firstIcon = ultraIcon

							secondLabel = "Non-Ultra"
							secondTime = nonUltraTime
							secondIcon = normalIcon
						} else {
							firstLabel = "Non-Ultra"
							firstTime = nonUltraTime
							firstIcon = normalIcon

							secondLabel = "Ultra"
							secondTime = ultraTime
							secondIcon = ultraIcon
						}

						timeStr = fmt.Sprintf(" - %s %s: <t:%d:d> (<t:%d:R>) · %s %s: <t:%d:d>",
							firstIcon, firstLabel, firstTime.Unix(), firstTime.Unix(),
							secondIcon, secondLabel, secondTime.Unix())
					} else if !ultraTime.IsZero() && nonUltraTime.IsZero() {
						ultraIcon := ei.GetBotEmojiMarkdown("ultra")
						timeStr = fmt.Sprintf(" - %s <t:%d:d> (<t:%d:R>)", ultraIcon, ultraTime.Unix(), ultraTime.Unix())
					} else {
						timeStr = fmt.Sprintf(" - 🔮 <t:%d:d> (<t:%d:R>)", pTime.Unix(), pTime.Unix())
					}
				} else {
					timeStr = fmt.Sprintf(" - 🔮 <t:%d:d> (<t:%d:R>)", pTime.Unix(), pTime.Unix())
				}
			} else {
				timeStr = " - 🔮 Unknown"
			}
		}

		typeStr := "📜"
		switch w.WatchType {
		case WatchTypeColleggtible:
			if w.TargetID == "new" {
				typeStr = "🆕"
			} else {
				typeStr = ei.FindEggEmoji(w.TargetID)
			}
		case WatchTypeEvent:
			typeStr = "🔔"
		default:
			if c, ok := ei.EggIncContractsAll[w.TargetID]; ok {
				typeStr = ei.FindEggEmoji(c.EggName)
			}
		}

		if w.WatchType == WatchTypeEvent {
			fmt.Fprintf(&sb, "%d. %s **%s**%s\n", start+idx+1, typeStr, targetName, timeStr)
		} else {
			fmt.Fprintf(&sb, "%d. %s **%s** `%s` %s\n", start+idx+1, typeStr, targetName, w.TargetID, timeStr)
		}
	}

	// Create buttons
	var row1 []dc.InteractiveComponent
	if totalPages > 2 {
		row1 = append(row1, dc.Button{
			Label:    "⏮ First",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("watch-page-first#%s#0", userID),
			Disabled: page == 0,
		})
	}
	row1 = append(row1, dc.Button{
		Label:    "◀ Previous",
		Style:    dc.ButtonSecondary,
		CustomID: fmt.Sprintf("watch-page-prev#%s#%d", userID, page-1),
		Disabled: page == 0,
	})
	row1 = append(row1, dc.Button{
		Label:    "Next ▶",
		Style:    dc.ButtonSecondary,
		CustomID: fmt.Sprintf("watch-page-next#%s#%d", userID, page+1),
		Disabled: page == totalPages-1,
	})
	if totalPages > 2 {
		row1 = append(row1, dc.Button{
			Label:    "Last ⏭",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("watch-page-last#%s#%d", userID, totalPages-1),
			Disabled: page == totalPages-1,
		})
	}

	var row2 []dc.InteractiveComponent
	sortLabel := "Sort: Predicted"
	if sortStyle == "alpha" {
		sortLabel = "Sort: Alphabetical"
	}
	row2 = append(row2, dc.Button{
		Label:    sortLabel,
		Style:    dc.ButtonPrimary,
		CustomID: fmt.Sprintf("watch-toggle-sort#%s#%d", userID, page),
	})

	ultraEnabled := farmerstate.GetMiscSettingFlag(userID, "watch_ultra")
	ultraLabel := "Disabled"
	ultraStyle := dc.ButtonSecondary
	if ultraEnabled {
		ultraLabel = "Enabled"
		ultraStyle = dc.ButtonSuccess
	}
	row2 = append(row2, dc.Button{
		Label:    ultraLabel,
		Style:    ultraStyle,
		CustomID: fmt.Sprintf("watch-toggle-ultra#%s#%d", userID, page),
		Emoji:    ei.GetBotComponentEmoji("ultra"),
	})

	row2 = append(row2, dc.Button{
		Label:    "🌙 Quiet Hours",
		Style:    dc.ButtonSecondary,
		CustomID: fmt.Sprintf("watch-quiet-open#%s", userID),
	})

	if showClearConfirm {
		row2 = append(row2, dc.Button{
			Label:    "Are you sure?",
			Style:    dc.ButtonDanger,
			CustomID: fmt.Sprintf("watch-clear#%s", userID),
		})
		row2 = append(row2, dc.Button{
			Label:    "Cancel",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("watch-page-cancel#%s#%d", userID, page),
		})
	} else {
		row2 = append(row2, dc.Button{
			Label:    "Clear All Watches (safe)",
			Style:    dc.ButtonPrimary,
			CustomID: fmt.Sprintf("watch-clear-confirm#%s#%d", userID, page),
		})
	}

	components := []dc.LayoutComponent{
		dc.ActionRow{Components: row1},
		dc.ActionRow{Components: row2},
	}

	if config.IsDevBot() {
		row3 := []dc.InteractiveComponent{
			dc.Button{
				Label:    "Test Contract",
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("watch-test-contract#%s", userID),
			},
			dc.Button{
				Label:    "Test Colleggtible",
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("watch-test-colleggtible#%s", userID),
			},
			dc.Button{
				Label:    "Test Event",
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("watch-test-event#%s", userID),
			},
		}
		components = append(components, dc.ActionRow{Components: row3})
	}

	sendStatusPage(e, dc.Message{
		Content:      sb.String(),
		Components:   components,
		ComponentsV1: true,
	})
}

// sendStatusPage delivers a status page either by editing the message the
// clicked button lives on, or, for the slash command, as a followup.
func sendStatusPage(e dc.InteractionEvent, m dc.Message) {
	if e.FromComponent() {
		if err := e.EditResponse(m); err != nil {
			log.Printf("watch: EditResponse error: %v", err)
		}
		return
	}
	if err := e.Followup(m); err != nil {
		log.Printf("watch: Followup error: %v", err)
	}
}

func isAuthorizedWatchUser(clickerID, targetUserID, channelID string) bool {
	if clickerID == targetUserID {
		return true
	}
	if farmerstate.GetEffectiveUserID(clickerID, channelID) == targetUserID {
		return true
	}
	if farmerstate.IsActAsLinked(clickerID, targetUserID) {
		return true
	}
	return false
}

func HandlePage(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 3 {
		return
	}
	userID := parts[1]
	page, err := strconv.Atoi(parts[2])
	if err != nil {
		log.Printf("watch: HandlePage Atoi error: %v", err)
		return
	}

	// Ensure clicking user is authorized
	clickerID := e.UserID()
	if !isAuthorizedWatchUser(clickerID, userID, e.ChannelID()) {
		log.Printf("watch: HandlePage clicker ID mismatch: clicker=%s, owner=%s", clickerID, userID)
		_ = e.Respond(dc.Message{
			Content:   "You can only interact with your own watch status pages.",
			Ephemeral: true,
		})
		return
	}

	_ = e.DeferUpdate()

	renderStatusPage(e, userID, page, false)
}

func HandleToggleSort(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 3 {
		return
	}
	userID := parts[1]

	clickerID := e.UserID()
	if !isAuthorizedWatchUser(clickerID, userID, e.ChannelID()) {
		_ = e.Respond(dc.Message{
			Content:   "You can only interact with your own watch status pages.",
			Ephemeral: true,
		})
		return
	}

	_ = e.DeferUpdate()

	sortStyle := farmerstate.GetMiscSettingString(userID, "watch_sort")
	if sortStyle == "alpha" {
		farmerstate.SetMiscSettingString(userID, "watch_sort", "predicted")
	} else {
		farmerstate.SetMiscSettingString(userID, "watch_sort", "alpha")
	}

	renderStatusPage(e, userID, 0, false)
}

func HandleToggleUltra(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 3 {
		return
	}
	userID := parts[1]
	page, err := strconv.Atoi(parts[2])
	if err != nil {
		page = 0
	}

	clickerID := e.UserID()
	if !isAuthorizedWatchUser(clickerID, userID, e.ChannelID()) {
		_ = e.Respond(dc.Message{
			Content:   "You can only interact with your own watch status pages.",
			Ephemeral: true,
		})
		return
	}

	_ = e.DeferUpdate()

	isUltra := farmerstate.GetMiscSettingFlag(userID, "watch_ultra")
	farmerstate.SetMiscSettingFlag(userID, "watch_ultra", !isUltra)

	renderStatusPage(e, userID, page, false)
}

func HandleClearConfirm(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 3 {
		return
	}
	userID := parts[1]
	page, err := strconv.Atoi(parts[2])
	if err != nil {
		page = 0
	}

	clickerID := e.UserID()
	if !isAuthorizedWatchUser(clickerID, userID, e.ChannelID()) {
		_ = e.Respond(dc.Message{
			Content:   "You can only clear your own watches.",
			Ephemeral: true,
		})
		return
	}

	_ = e.DeferUpdate()

	renderStatusPage(e, userID, page, true)
}

func HandleClear(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 2 {
		return
	}
	userID := parts[1]

	clickerID := e.UserID()
	if !isAuthorizedWatchUser(clickerID, userID, e.ChannelID()) {
		_ = e.Respond(dc.Message{
			Content:   "You can only clear your own watches.",
			Ephemeral: true,
		})
		return
	}

	_ = e.DeferUpdate()

	farmerstate.DeleteUserWatches(userID)
	renderStatusPage(e, userID, 0, false)
}

func buildWatchOffsetOptions(selectedSec int64) []dc.SelectOption {
	intervals := []struct {
		label string
		sec   int64
	}{
		{"5 minutes", 5 * 60},
		{"10 minutes", 10 * 60},
		{"15 minutes", 15 * 60},
		{"30 minutes", 30 * 60},
	}
	opts := make([]dc.SelectOption, 0, len(intervals))
	for _, iv := range intervals {
		opts = append(opts, dc.SelectOption{
			Label:       iv.label,
			Value:       strconv.FormatInt(iv.sec, 10),
			Description: fmt.Sprintf("Notify %s before silo/contract watch triggers", bottools.FmtDuration(time.Duration(iv.sec)*time.Second)),
			Default:     selectedSec == iv.sec,
		})
	}
	return opts
}

func buildWatchQuietHoursPrompt(targetUserID string, offsetSec int64, startVal, endVal string, refTime time.Time) []dc.LayoutComponent {
	if offsetSec <= 0 {
		offsetSec = defaultContractSiloOffsetSec
	}
	offsetLabel := bottools.FmtDuration(time.Duration(offsetSec) * time.Second)
	qStart, qEnd, startTOD, endTOD, quietValid := resolveQuietWindowFromOffsets(startVal, endVal, refTime)

	quietText := "\n\n**Quiet Hours:** None (select Start and End offsets below to avoid notifications during quiet hours, or choose **None** to clear)."
	if quietValid {
		quietText = fmt.Sprintf("\n\n**Quiet Hours:** <t:%d:t> (<t:%d:R>) to <t:%d:t> (<t:%d:R>) (+%s to +%s EST)",
			qStart.Unix(), qStart.Unix(), qEnd.Unix(), qEnd.Unix(), startVal, endVal)
	} else {
		sh, sok := parseQuietOffset(startVal)
		eh, eok := parseQuietOffset(endVal)
		switch {
		case sok && eok && sh == eh:
			quietText = "\n\n**Quiet Hours:** None (Start and End offsets are the same)."
		case sok && endVal == "unset":
			qs := nextEggStandardHour(refTime, sh)
			quietText = fmt.Sprintf("\n\n**Quiet Hours:** Start <t:%d:t> (<t:%d:R>) — select an End offset to set quiet hours.", qs.Unix(), qs.Unix())
		case eok && startVal == "unset":
			qe := nextEggStandardHour(refTime, eh)
			quietText = fmt.Sprintf("\n\n**Quiet Hours:** End <t:%d:t> (<t:%d:R>) — select a Start offset to set quiet hours.", qe.Unix(), qe.Unix())
		}
	}

	saveCustomID := fmt.Sprintf("watch-quiet-save#%s#%d#-1#-1", targetUserID, offsetSec)
	if quietValid {
		saveCustomID = fmt.Sprintf("watch-quiet-save#%s#%d#%d#%d", targetUserID, offsetSec, startTOD, endTOD)
	}

	minValues := 1
	return []dc.LayoutComponent{
		dc.TextDisplay{
			Content: fmt.Sprintf("Configure your **Notification Offset (%s)** and **Quiet Hours** for silo and contract completion watches. Watches that would normally fire during quiet hours will notify **%s** before quiet hours start. Saving updates your defaults and all currently active silo & contract completion watches.", offsetLabel, offsetLabel) + quietText,
		},
		dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.SelectMenu{
					CustomID:    fmt.Sprintf("watch-quiet-offset#%s#%d#%s#%s#%d", targetUserID, offsetSec, startVal, endVal, refTime.Unix()),
					Placeholder: "Notification Offset",
					MinValues:   &minValues,
					MaxValues:   1,
					Options:     buildWatchOffsetOptions(offsetSec),
				},
			},
		},
		dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.SelectMenu{
					CustomID:    fmt.Sprintf("watch-quiet-start#%s#%d#%s#%s#%d", targetUserID, offsetSec, startVal, endVal, refTime.Unix()),
					Placeholder: "Quiet Start Offset (Egg Standard Time)",
					MinValues:   &minValues,
					MaxValues:   1,
					Options:     buildQuietOffsetOptions(startVal, refTime),
				},
			},
		},
		dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.SelectMenu{
					CustomID:    fmt.Sprintf("watch-quiet-end#%s#%d#%s#%s#%d", targetUserID, offsetSec, startVal, endVal, refTime.Unix()),
					Placeholder: "Quiet End Offset (Egg Standard Time)",
					MinValues:   &minValues,
					MaxValues:   1,
					Options:     buildQuietOffsetOptions(endVal, refTime),
				},
			},
		},
		dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.Button{
					Label:    "Save",
					Style:    dc.ButtonSuccess,
					CustomID: saveCustomID,
				},
				dc.Button{
					Label:    "Cancel",
					Style:    dc.ButtonSecondary,
					CustomID: fmt.Sprintf("watch-quiet-cancel#%s", targetUserID),
				},
			},
		},
	}
}

// HandleWatchQuietOpen opens an ephemeral prompt to edit notification offset and quiet hours from /watch status.
func HandleWatchQuietOpen(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 2 {
		return
	}
	targetUserID := parts[1]

	if !isAuthorizedWatchUser(e.UserID(), targetUserID, e.ChannelID()) {
		_ = e.Respond(dc.Message{
			Content:   "You can only manage your own quiet hours.",
			Ephemeral: true,
		})
		return
	}

	offsetSec := loadSavedWatchOffset(targetUserID, "watch_csilos_offset", defaultContractSiloOffsetSec, buildContractSiloOffsetOptions(0))
	startVal, endVal := loadSavedQuietOffsets(targetUserID)
	if startVal == "unset" && endVal == "unset" {
		if w := getVirtueSiloWatchForUser(targetUserID); w != nil && w.QuietHoursSet {
			startVal = quietOffsetFromTOD(w.QuietStartTOD)
			endVal = quietOffsetFromTOD(w.QuietEndTOD)
		} else {
			for _, w := range getContractSiloWatchesForUser(targetUserID) {
				if w.QuietHoursSet {
					startVal = quietOffsetFromTOD(w.QuietStartTOD)
					endVal = quietOffsetFromTOD(w.QuietEndTOD)
					break
				}
			}
		}
		if startVal == "unset" && endVal == "unset" {
			for _, w := range getContractCompletionWatchesForUser(targetUserID) {
				if w.QuietHoursSet {
					startVal = quietOffsetFromTOD(w.QuietStartTOD)
					endVal = quietOffsetFromTOD(w.QuietEndTOD)
					break
				}
			}
		}
	}

	_ = e.Respond(dc.Message{
		Ephemeral:  true,
		Components: buildWatchQuietHoursPrompt(targetUserID, offsetSec, startVal, endVal, time.Now()),
	})
}

// HandleWatchQuietSelect handles notification offset and quiet start/end dropdown changes in the quiet hours editor.
func HandleWatchQuietSelect(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 6 {
		return
	}
	action := parts[0]
	targetUserID := parts[1]
	offsetSec, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || offsetSec <= 0 {
		offsetSec = defaultContractSiloOffsetSec
	}
	startVal := parts[3]
	endVal := parts[4]
	refUnix, err := strconv.ParseInt(parts[5], 10, 64)
	refTime := time.Now()
	if err == nil && refUnix > 0 {
		refTime = time.Unix(refUnix, 0)
	}

	if !isAuthorizedWatchUser(e.UserID(), targetUserID, e.ChannelID()) {
		_ = e.Respond(dc.Message{
			Content:   "You can only manage your own quiet hours.",
			Ephemeral: true,
		})
		return
	}

	if vals := e.Values(); len(vals) > 0 {
		switch action {
		case "watch-quiet-offset":
			if sec, parseErr := strconv.ParseInt(vals[0], 10, 64); parseErr == nil && sec > 0 {
				offsetSec = sec
			}
		case "watch-quiet-start":
			startVal = vals[0]
		case "watch-quiet-end":
			endVal = vals[0]
		}
	}

	_ = e.Update(dc.Message{
		Components: buildWatchQuietHoursPrompt(targetUserID, offsetSec, startVal, endVal, refTime),
	})
}

// HandleWatchQuietSave saves the selected notification offset and quiet hours as defaults and applies them to all active watches.
func HandleWatchQuietSave(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 5 {
		return
	}
	targetUserID := parts[1]

	if !isAuthorizedWatchUser(e.UserID(), targetUserID, e.ChannelID()) {
		_ = e.Respond(dc.Message{
			Content:   "You can only manage your own quiet hours.",
			Ephemeral: true,
		})
		return
	}

	offsetSec, errO := strconv.ParseInt(parts[2], 10, 64)
	if errO != nil || offsetSec <= 0 {
		offsetSec = defaultContractSiloOffsetSec
	}
	startTOD, errS := strconv.ParseInt(parts[3], 10, 64)
	endTOD, errE := strconv.ParseInt(parts[4], 10, 64)
	quietValid := errS == nil && errE == nil && startTOD >= 0 && startTOD < 86400 && endTOD >= 0 && endTOD < 86400 && startTOD != endTOD

	farmerstate.SetMiscSettingString(targetUserID, "watch_csilos_offset", strconv.FormatInt(offsetSec, 10))
	if quietValid {
		saveQuietOffsets(targetUserID, quietOffsetFromTOD(startTOD), quietOffsetFromTOD(endTOD))
	} else {
		saveQuietOffsets(targetUserID, "unset", "unset")
	}

	updated := updateVirtueSiloWatchSettings(targetUserID, offsetSec, quietValid, startTOD, endTOD)
	updated += updateContractSiloWatchesSettings(targetUserID, offsetSec, quietValid, startTOD, endTOD)
	updated += updateContractCompletionWatchesSettings(targetUserID, offsetSec, quietValid, startTOD, endTOD)

	offsetLabel := bottools.FmtDuration(time.Duration(offsetSec) * time.Second)
	var confirmMsg string
	if quietValid {
		qStart, qEnd := nextQuietWindow(time.Now(), startTOD, endTOD)
		confirmMsg = fmt.Sprintf("✅ **Saved:** Notification offset set to **%s**, quiet hours set to <t:%d:t>–<t:%d:t> (+%s to +%s EST).",
			offsetLabel, qStart.Unix(), qEnd.Unix(), quietOffsetFromTOD(startTOD), quietOffsetFromTOD(endTOD))
	} else {
		confirmMsg = fmt.Sprintf("✅ **Saved:** Notification offset set to **%s**, quiet hours cleared.", offsetLabel)
	}
	if updated == 1 {
		confirmMsg += " Updated 1 active watch."
	} else if updated > 1 {
		confirmMsg += fmt.Sprintf(" Updated %d active watches.", updated)
	}

	kept := e.MessageComponentsWithoutActionRows()
	kept = append(kept, dc.TextDisplay{Content: confirmMsg})
	_ = e.Update(dc.Message{Components: kept})
}

// HandleWatchQuietCancel closes the quiet hours editor without saving changes.
func HandleWatchQuietCancel(e *dc.ComponentEvent) {
	kept := e.MessageComponentsWithoutActionRows()
	kept = append(kept, dc.TextDisplay{
		Content: "❌ **Cancelled:** Quiet hours were not changed.",
	})
	_ = e.Update(dc.Message{Components: kept})
}

func HandleDismiss(client dc.Client, e *dc.ComponentEvent) {
	_ = e.DeferUpdate()
	_ = client.DeleteMessage(e.ChannelID(), e.MessageID())
}

func watchDismissComponents() []dc.LayoutComponent {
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

func sendWatchNotificationDM(client dc.Client, notifyUserID, fallbackChannelID, msgContent string) error {
	return sendWatchNotificationDMWithComponents(client, notifyUserID, fallbackChannelID, msgContent, watchDismissComponents())
}

func sendWatchNotificationDMWithComponents(client dc.Client, notifyUserID, fallbackChannelID, msgContent string, components []dc.LayoutComponent) error {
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

func HandleKeep(e *dc.ComponentEvent) {
	_ = e.Update(dc.Message{
		Content:      e.MessageContent(),
		ComponentsV1: true,
	})
}

// CheckWatches is called periodically to check watches and send DM/channel notifications if matches are found.
func CheckWatches(client dc.Client) {
	newCollMutex.Lock()
	newEggs := make(map[string]bool)
	for _, id := range newColleggtibles {
		newEggs[id] = true
	}
	newColleggtibles = nil // Reset list
	newCollMutex.Unlock()

	imgCache := newWatchImageCache()
	go checkServerWatchesWithCache(client, newEggs, imgCache)

	watches := farmerstate.GetAllWatches()
	if len(watches) == 0 {
		return
	}

	// Group matches by user to prevent spamming if multiple matches occur
	type notification struct {
		userID        string
		watchType     string
		targetID      string
		contractID    string
		events        []ei.EggEvent
		matchedEvents []ei.EggEvent
		deleteTargets []string
	}
	type eventUserMatch struct {
		includeUltra  bool
		activeEvents  []ei.EggEvent
		matchedEvents []ei.EggEvent
		deleteTargets []string
	}

	var matches []notification
	eventMatchesByUser := make(map[string]*eventUserMatch)

	for _, w := range watches {
		if w.WatchType == WatchTypeContract {
			// Check if this contract is active
			active := false
			for _, c := range ei.EggIncContracts {
				if c.ID == w.TargetID && !c.Predicted {
					if c.Ultra && !farmerstate.GetMiscSettingFlag(w.UserID, "watch_ultra") {
						continue
					}
					active = true
					break
				}
			}
			if active {
				matches = append(matches, notification{
					userID:     w.UserID,
					watchType:  w.WatchType,
					targetID:   w.TargetID,
					contractID: w.TargetID,
				})
			}
		} else if w.WatchType == WatchTypeColleggtible {
			if w.TargetID == "new" {
				// Check if any new custom eggs were detected
				for eggID := range newEggs {
					var ultraContract bool
					for _, c := range ei.EggIncContracts {
						if !c.Predicted && c.EggName == eggID {
							if c.Ultra {
								ultraContract = true
							}
							break
						}
					}
					if ultraContract && !farmerstate.GetMiscSettingFlag(w.UserID, "watch_ultra") {
						continue
					}
					matches = append(matches, notification{
						userID:     w.UserID,
						watchType:  w.WatchType,
						targetID:   w.TargetID,
						contractID: eggID, // Pass the egg ID in contractID
					})
					// Automatically add a watch for this specific new egg so they get alerted when its contract drops
					farmerstate.AddWatch(w.UserID, WatchTypeColleggtible, eggID)
				}
			} else {
				// Check if any active contract offers this custom egg
				for _, c := range ei.EggIncContracts {
					if c.Predicted {
						continue
					}
					if c.EggName == w.TargetID {
						if c.Ultra && !farmerstate.GetMiscSettingFlag(w.UserID, "watch_ultra") {
							continue
						}
						matches = append(matches, notification{
							userID:     w.UserID,
							watchType:  w.WatchType,
							targetID:   w.TargetID,
							contractID: c.ID,
						})
						break
					}
				}
			}
		} else if w.WatchType == WatchTypeEvent {
			eventType, includeUltra, repeat := parseEventWatchTarget(w.TargetID)
			ei.EventMutex.Lock()
			activeEvents := append([]ei.EggEvent(nil), ei.EggIncEvents...)
			ei.EventMutex.Unlock()

			var firedEvents []ei.EggEvent
			for _, ev := range activeEvents {
				if ev.EventType == eventType {
					// Match if we also want ultra, or if it is not an ultra event.
					match := includeUltra || !ev.Ultra
					if match && markEventNotified(w.UserID, ev.ID) {
						firedEvents = append(firedEvents, ev)
					}
				}
			}
			if len(firedEvents) > 0 {
				um := eventMatchesByUser[w.UserID]
				if um == nil {
					um = &eventUserMatch{activeEvents: activeEvents}
					eventMatchesByUser[w.UserID] = um
				}
				if includeUltra {
					um.includeUltra = true
				}
				um.matchedEvents = append(um.matchedEvents, firedEvents...)
				if !repeat {
					um.deleteTargets = append(um.deleteTargets, w.TargetID)
				}
			}
		}
	}

	for userID, um := range eventMatchesByUser {
		matches = append(matches, notification{
			userID:        userID,
			watchType:     WatchTypeEvent,
			events:        filterAndSortEvents(um.activeEvents, um.includeUltra),
			matchedEvents: um.matchedEvents,
			deleteTargets: um.deleteTargets,
		})
	}

	if len(matches) > 0 {
		// Prioritize events over colleggtibles and contracts, and colleggtibles over contracts
		sort.Slice(matches, func(i, j int) bool {
			if matches[i].watchType == WatchTypeEvent && matches[j].watchType != WatchTypeEvent {
				return true
			}
			if matches[j].watchType == WatchTypeEvent && matches[i].watchType != WatchTypeEvent {
				return false
			}
			if matches[i].watchType == WatchTypeColleggtible && matches[j].watchType == WatchTypeContract {
				return true
			}
			if matches[j].watchType == WatchTypeColleggtible && matches[i].watchType == WatchTypeContract {
				return false
			}
			return false
		})

		go func() {
			numWorkers := 3
			if len(matches) < numWorkers {
				numWorkers = len(matches)
			}

			jobs := make(chan notification, len(matches))
			for _, m := range matches {
				jobs <- m
			}
			close(jobs)

			var wg sync.WaitGroup
			for w := 0; w < numWorkers; w++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for m := range jobs {
						// Create DM channel
						channel, err := client.CreateUserChannel(m.userID)
						if err != nil {
							log.Printf("watch: failed to create DM channel for user %s: %v", m.userID, err)
							continue
						}

						// Get output layout
						var msg dc.Message
						switch m.watchType {
						case WatchTypeEvent:
							var header string
							if len(m.matchedEvents) > 0 {
								var parts []string
								for _, ev := range m.matchedEvents {
									ultraTag := ""
									if ev.Ultra {
										ultraTag = " [ULTRA]"
									}
									parts = append(parts, fmt.Sprintf("**%s** (%s)%s", getEventName(ev.EventType), boost.FormatEventGameBadgeText(ev), ultraTag))
								}
								label := "Watched Event"
								if len(parts) > 1 {
									label = "Watched Events"
								}
								header = fmt.Sprintf("🔔 **%s:** %s", label, strings.Join(parts, ", "))
							}
							eventsToShow := m.matchedEvents
							if len(eventsToShow) == 0 {
								eventsToShow = m.events
							}
							msg = buildServerEventsMessageWithHeader(eventsToShow, header, imgCache)
						case WatchTypeColleggtible:
							if m.targetID == "new" {
								msg = buildNewColleggtibleServerMessage(client, channel.ID, m.contractID, imgCache)
							} else if c, ok := ei.EggIncContractsAll[m.contractID]; ok {
								if egg, ok := ei.CustomEggMap[c.EggName]; ok && egg != nil {
									msg = buildColleggtibleContractWatchMessage(c, egg, true, imgCache)
								}
							}
							if msg.Content == "" && len(msg.Files) == 0 {
								msg = dc.Message{
									Content:        boost.GetContractEstimateString(m.contractID, true, false),
									SuppressEmbeds: true,
								}
							}
						default:
							msg = dc.Message{
								Content:        boost.GetContractEstimateString(m.contractID, true, false),
								SuppressEmbeds: true,
							}
						}

						// Send DM with Dismiss and Keep buttons
						actionRow := dc.ActionRow{
							Components: []dc.InteractiveComponent{
								dc.Button{
									Label:    "Dismiss",
									Style:    dc.ButtonDanger,
									CustomID: "watch-dismiss",
								},
								dc.Button{
									Label:    "Keep",
									Style:    dc.ButtonSuccess,
									CustomID: "watch-keep",
								},
							},
						}
						if len(msg.Components) > 0 && !msg.ComponentsV1 {
							msg.Components = append(msg.Components, actionRow)
						} else {
							msg.ComponentsV1 = true
							msg.Components = []dc.LayoutComponent{actionRow}
						}
						_, err = client.SendMessage(channel.ID, msg)
						if err != nil {
							log.Printf("watch: failed to send DM message to user %s: %v", m.userID, err)
						}

						// Clear the watch from DB (unless it is a persistent "new" colleggtible watch or repeating event watch)
						if m.watchType == WatchTypeEvent {
							for _, targetID := range m.deleteTargets {
								farmerstate.DeleteWatch(m.userID, m.watchType, targetID)
							}
						} else if m.targetID != "new" {
							farmerstate.DeleteWatch(m.userID, m.watchType, m.targetID)
						}

						// Be sensitive to Discord rate limits
						time.Sleep(250 * time.Millisecond)
					}
				}()
			}
			wg.Wait()
		}()
	}
}

// HandleTestContract triggers a mock DM notification for a contract.
func HandleTestContract(client dc.Client, e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 2 {
		return
	}
	userID := parts[1]

	clickerID := e.UserID()
	if !isAuthorizedWatchUser(clickerID, userID, e.ChannelID()) {
		return
	}

	_ = e.Respond(dc.Message{Content: "Testing contract watch DM notification...", Ephemeral: true})

	contractID := "first-contract"
	for _, c := range ei.EggIncContracts {
		if !c.Predicted {
			contractID = c.ID
			break
		}
	}

	estimateText := boost.GetContractEstimateString(contractID, true, false)

	channel, err := client.CreateUserChannel(userID)
	if err == nil {
		_, _ = client.SendMessage(channel.ID, dc.Message{
			Content:        estimateText,
			SuppressEmbeds: true,
			ComponentsV1:   true,
			Components: []dc.LayoutComponent{
				dc.ActionRow{
					Components: []dc.InteractiveComponent{
						dc.Button{
							Label:    "Dismiss",
							Style:    dc.ButtonDanger,
							CustomID: "watch-dismiss",
						},
						dc.Button{
							Label:    "Keep",
							Style:    dc.ButtonSuccess,
							CustomID: "watch-keep",
						},
					},
				},
			},
		})
	}
}

// HandleTestColleggtible triggers a mock DM notification for a colleggtible.
func HandleTestColleggtible(client dc.Client, e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 2 {
		return
	}
	userID := parts[1]

	clickerID := e.UserID()
	if !isAuthorizedWatchUser(clickerID, userID, e.ChannelID()) {
		return
	}

	_ = e.Respond(dc.Message{Content: "Testing colleggtible watch DM notification...", Ephemeral: true})

	var foundContract ei.EggIncContract
	var foundEgg *ei.EggIncCustomEgg
	for _, c := range ei.EggIncContracts {
		if c.Predicted || len(c.TargetAmount) == 0 {
			continue
		}
		if egg, ok := ei.CustomEggMap[c.EggName]; ok && egg != nil {
			foundContract = c
			foundEgg = egg
			break
		}
	}
	if foundContract.ID == "" {
		for _, c := range ei.EggIncContractsAll {
			if c.Predicted || len(c.TargetAmount) == 0 {
				continue
			}
			if egg, ok := ei.CustomEggMap[c.EggName]; ok && egg != nil {
				foundContract = c
				foundEgg = egg
				break
			}
		}
	}

	channel, err := client.CreateUserChannel(userID)
	if err != nil {
		return
	}

	var msg dc.Message
	if foundContract.ID != "" && foundEgg != nil {
		msg = buildColleggtibleContractWatchMessage(foundContract, foundEgg, true)
	} else if eggID, ok := pickRandomColleggtibleID(); ok {
		msg = buildNewColleggtibleServerMessage(client, channel.ID, eggID)
	} else {
		msg = dc.Message{
			Content:        "No colleggtible contracts available to test.",
			SuppressEmbeds: true,
		}
	}

	msg.ComponentsV1 = true
	msg.Components = []dc.LayoutComponent{
		dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.Button{
					Label:    "Dismiss",
					Style:    dc.ButtonDanger,
					CustomID: "watch-dismiss",
				},
				dc.Button{
					Label:    "Keep",
					Style:    dc.ButtonSuccess,
					CustomID: "watch-keep",
				},
			},
		},
	}
	_, _ = client.SendMessage(channel.ID, msg)
}

// HandleTestEvent triggers a mock DM notification for an event watch.
func HandleTestEvent(client dc.Client, e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 2 {
		return
	}
	userID := parts[1]

	clickerID := e.UserID()
	if !isAuthorizedWatchUser(clickerID, userID, e.ChannelID()) {
		return
	}

	_ = e.Respond(dc.Message{Content: "Testing event watch DM notification...", Ephemeral: true})

	displayEvents := collectDisplayEvents(true)
	if len(displayEvents) == 0 {
		displayEvents = sampleTestEvents(true)
	}
	var header string
	if len(displayEvents) > 0 {
		ev := displayEvents[0]
		ultraTag := ""
		if ev.Ultra {
			ultraTag = " [ULTRA]"
		}
		header = fmt.Sprintf("🔔 **Watched Event:** **%s** (%s)%s", getEventName(ev.EventType), boost.FormatEventGameBadgeText(ev), ultraTag)
	}
	eventsToShow := displayEvents
	if len(displayEvents) > 0 {
		eventsToShow = displayEvents[:1]
	}
	msg := buildServerEventsMessageWithHeader(eventsToShow, header)
	actionRow := dc.ActionRow{
		Components: []dc.InteractiveComponent{
			dc.Button{
				Label:    "Dismiss",
				Style:    dc.ButtonDanger,
				CustomID: "watch-dismiss",
			},
			dc.Button{
				Label:    "Keep",
				Style:    dc.ButtonSuccess,
				CustomID: "watch-keep",
			},
		},
	}
	if len(msg.Components) > 0 && !msg.ComponentsV1 {
		msg.Components = append(msg.Components, actionRow)
	} else {
		msg.ComponentsV1 = true
		msg.Components = []dc.LayoutComponent{actionRow}
	}

	channel, err := client.CreateUserChannel(userID)
	if err == nil {
		_, _ = client.SendMessage(channel.ID, msg)
	}
}
