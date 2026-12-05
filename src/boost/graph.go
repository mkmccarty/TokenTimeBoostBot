package boost

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

const (
	graphOptionName                  = "name"
	graphComponentPrefix             = "graph_view"
	defaultAssumedRunDuration        = time.Hour
	maxBoostPhaseDuration            = 12 * time.Hour
	importedCoopStartGrace           = 2 * time.Hour
	graphIDActivityAll               = "activity-all"
	graphIDActivityOverview          = "activity-overview"
	graphIDActivityChill             = "activity-chill"
	graphIDActivityACO               = "activity-aco"
	graphIDActivityFastrun           = "activity-fastrun"
	graphIDActivityLeaderboard       = "activity-leaderboard"
	graphIDServerActivityAll         = "server-activity-all"
	graphIDServerActivityOverview    = "server-activity-overview"
	graphIDServerActivityChill       = "server-activity-chill"
	graphIDServerActivityACO         = "server-activity-aco"
	graphIDServerActivityFastrun     = "server-activity-fastrun"
	graphIDServerActivityLeaderboard = "server-activity-leaderboard"
	graphDefaultSelectionID          = graphIDActivityAll
	sqliteContractDataPathCheck      = "ttbb-data/ContractData.sqlite"
)

// graphDayNames orders the 7 days starting Monday (matching Egg, Inc.'s Mon/Wed/Fri contract week).
var graphDayNames = [7]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

// graphFullDayNames provides full weekday names corresponding to graphDayNames.
var graphFullDayNames = [7]string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

// trackedPlaystyles lists the 4 selectable contract playstyles in display order.
var trackedPlaystyles = [4]int{
	ContractPlaystyleChill,
	ContractPlaystyleACOCooperative,
	ContractPlaystyleFastrun,
	ContractPlaystyleLeaderboard,
}

type contractLocationSummary struct {
	GuildID   string `json:"GuildID"`
	GuildName string `json:"GuildName"`
}

type contractBoosterSummary struct {
	BoostState int       `json:"BoostState"`
	StartTime  time.Time `json:"StartTime"`
	EndTime    time.Time `json:"EndTime"`
}

type contractRunRecord struct {
	ChannelID        string                            `json:"-"`
	ContractHash     string                            `json:"ContractHash"`
	ContractID       string                            `json:"ContractID"`
	CoopID           string                            `json:"CoopID"`
	Location         []contractLocationSummary         `json:"Location"`
	PredictionSignup bool                              `json:"PredictionSignup"`
	State            int                               `json:"State"`
	PlayStyle        int                               `json:"PlayStyle"`
	CoopSize         int                               `json:"CoopSize"`
	StartTime        time.Time                         `json:"StartTime"`
	EndTime          time.Time                         `json:"EndTime"`
	TimeBoosting     time.Time                         `json:"TimeBoosting"`
	Order            []string                          `json:"Order"`
	OriginalOrder    []string                          `json:"OriginalOrder"`
	TokenLog         []json.RawMessage                 `json:"TokenLog"`
	Boosters         map[string]contractBoosterSummary `json:"Boosters"`
}

// PlaystyleActivityStats holds aggregated all-time activity metrics for a single playstyle or all combined.
type PlaystyleActivityStats struct {
	PlayStyle        int
	Label            string
	TotalRuns        int
	KnownEndRuns     int
	KnownDurationSum time.Duration
	TotalActiveHours float64
	Starts           [7][24]int
	ActiveHours      [7][24]float64
	EarliestRun      time.Time
	LatestRun        time.Time
}

// PeakSlot returns the (dayIndex, hour, activeHours) of the busiest hour in the week.
func (s *PlaystyleActivityStats) PeakSlot() (int, int, float64) {
	bestDay, bestHour := 0, 0
	bestVal := -1.0
	for d := range 7 {
		for h := range 24 {
			if s.ActiveHours[d][h] > bestVal {
				bestVal = s.ActiveHours[d][h]
				bestDay = d
				bestHour = h
			}
		}
	}
	if bestVal < 0 {
		bestVal = 0
	}
	return bestDay, bestHour, bestVal
}

// DayTotals returns active hours and starts summed across all 24 hours for each day.
func (s *PlaystyleActivityStats) DayTotals() ([7]float64, [7]int) {
	var hours [7]float64
	var starts [7]int
	for d := range 7 {
		for h := range 24 {
			hours[d] += s.ActiveHours[d][h]
			starts[d] += s.Starts[d][h]
		}
	}
	return hours, starts
}

// HourTotals returns active hours and starts summed across all 7 days for each hour.
func (s *PlaystyleActivityStats) HourTotals() ([24]float64, [24]int) {
	var hours [24]float64
	var starts [24]int
	for d := range 7 {
		for h := range 24 {
			hours[h] += s.ActiveHours[d][h]
			starts[h] += s.Starts[d][h]
		}
	}
	return hours, starts
}

// ContractActivityDataset contains all-time activity across combined and individual playstyles.
type ContractActivityDataset struct {
	Combined     PlaystyleActivityStats
	ByPlayStyle  map[int]*PlaystyleActivityStats
	OtherRuns    int
	OtherHours   [24]float64
	Timezone     string
	ServerScoped bool
	ScopeLabel   string
}

type graphSpec struct {
	ID            string
	CounterpartID string
	ServerOnly    bool
	Name          string
	SelectLabel   string
	Description   string
	EmojiName     string
	BotEmoji      string
	AccentColor   int
	Keywords      []string
	Render        func(guildID, guildName string) ([]byte, string, error)
}

// graphContractRecordsLoader allows tests to supply deterministic records without touching on-disk SQLite.
var graphContractRecordsLoader = loadAllContractRunRecords

func getGraphRegistry() []graphSpec {
	return []graphSpec{
		// All-Servers (Global) Views
		{
			ID:            graphIDActivityAll,
			CounterpartID: graphIDServerActivityAll,
			ServerOnly:    false,
			Name:          "All Servers: All Playstyles (Combined)",
			SelectLabel:   "All Servers: All Playstyles",
			Description:   "All-time contract runs across all servers & playstyles",
			EmojiName:     "📊",
			AccentColor:   0xF1C40F,
			Keywords:      []string{"all", "global", "combined", "total", "activity", "hours", "contracts"},
			Render: func(_, _ string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity("", "")
				if err != nil {
					return nil, "", err
				}
				img, err := RenderContractActivityGraph(&ds, 0, true)
				return img, buildActivitySummaryLine(&ds, &ds.Combined, true), err
			},
		},
		{
			ID:            graphIDActivityOverview,
			CounterpartID: graphIDServerActivityOverview,
			ServerOnly:    false,
			Name:          "All Servers: Playstyles Comparison (4-up)",
			SelectLabel:   "All Servers: Playstyles (4-up)",
			Description:   "Side-by-side 7x24 heatmaps for all 4 playstyles across all servers",
			EmojiName:     "🗂️",
			AccentColor:   0x9B59B6,
			Keywords:      []string{"all", "global", "compare", "comparison", "overview", "grid", "styles", "playstyles"},
			Render: func(_, _ string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity("", "")
				if err != nil {
					return nil, "", err
				}
				img, err := RenderContractActivityComparisonGraph(&ds)
				return img, buildActivitySummaryLine(&ds, &ds.Combined, true), err
			},
		},
		{
			ID:            graphIDActivityChill,
			CounterpartID: graphIDServerActivityChill,
			ServerOnly:    false,
			Name:          "All Servers: Chill",
			SelectLabel:   "All Servers: Chill",
			Description:   "All-time Chill contract activity across all servers",
			EmojiName:     "🟦",
			BotEmoji:      "chill",
			AccentColor:   0x38BDF8,
			Keywords:      []string{"all", "global", "chill", "activity", "blue"},
			Render: func(_, _ string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity("", "")
				if err != nil {
					return nil, "", err
				}
				stats := ds.StatsForPlaystyle(ContractPlaystyleChill)
				img, err := RenderContractActivityGraph(&ds, ContractPlaystyleChill, false)
				return img, buildActivitySummaryLine(&ds, stats, false), err
			},
		},
		{
			ID:            graphIDActivityACO,
			CounterpartID: graphIDServerActivityACO,
			ServerOnly:    false,
			Name:          "All Servers: ACO Cooperative",
			SelectLabel:   "All Servers: ACO Cooperative",
			Description:   "All-time ACO Cooperative contract activity across all servers",
			EmojiName:     "🟩",
			BotEmoji:      "aco",
			AccentColor:   0x34D399,
			Keywords:      []string{"all", "global", "aco", "cooperative", "activity", "green"},
			Render: func(_, _ string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity("", "")
				if err != nil {
					return nil, "", err
				}
				stats := ds.StatsForPlaystyle(ContractPlaystyleACOCooperative)
				img, err := RenderContractActivityGraph(&ds, ContractPlaystyleACOCooperative, false)
				return img, buildActivitySummaryLine(&ds, stats, false), err
			},
		},
		{
			ID:            graphIDActivityFastrun,
			CounterpartID: graphIDServerActivityFastrun,
			ServerOnly:    false,
			Name:          "All Servers: Fastrun",
			SelectLabel:   "All Servers: Fastrun",
			Description:   "All-time Fastrun contract activity across all servers",
			EmojiName:     "🟧",
			BotEmoji:      "fastrun",
			AccentColor:   0xFB923C,
			Keywords:      []string{"all", "global", "fastrun", "fast", "speedrun", "activity", "orange"},
			Render: func(_, _ string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity("", "")
				if err != nil {
					return nil, "", err
				}
				stats := ds.StatsForPlaystyle(ContractPlaystyleFastrun)
				img, err := RenderContractActivityGraph(&ds, ContractPlaystyleFastrun, false)
				return img, buildActivitySummaryLine(&ds, stats, false), err
			},
		},
		{
			ID:            graphIDActivityLeaderboard,
			CounterpartID: graphIDServerActivityLeaderboard,
			ServerOnly:    false,
			Name:          "All Servers: Leaderboard",
			SelectLabel:   "All Servers: Leaderboard",
			Description:   "All-time Leaderboard contract activity across all servers",
			EmojiName:     "🟥",
			BotEmoji:      "leaderboard",
			AccentColor:   0xF87171,
			Keywords:      []string{"all", "global", "leaderboard", "lb", "activity", "red"},
			Render: func(_, _ string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity("", "")
				if err != nil {
					return nil, "", err
				}
				stats := ds.StatsForPlaystyle(ContractPlaystyleLeaderboard)
				img, err := RenderContractActivityGraph(&ds, ContractPlaystyleLeaderboard, false)
				return img, buildActivitySummaryLine(&ds, stats, false), err
			},
		},

		// Server-Limited Views
		{
			ID:            graphIDServerActivityAll,
			CounterpartID: graphIDActivityAll,
			ServerOnly:    true,
			Name:          "This Server: All Playstyles (Combined)",
			SelectLabel:   "This Server: All Playstyles",
			Description:   "Contract runs on this server across all playstyles",
			EmojiName:     "🏠",
			AccentColor:   0xF1C40F,
			Keywords:      []string{"server", "this", "local", "guild", "combined", "all", "activity"},
			Render: func(guildID, guildName string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity(guildID, guildName)
				if err != nil {
					return nil, "", err
				}
				img, err := RenderContractActivityGraph(&ds, 0, true)
				return img, buildActivitySummaryLine(&ds, &ds.Combined, true), err
			},
		},
		{
			ID:            graphIDServerActivityOverview,
			CounterpartID: graphIDActivityOverview,
			ServerOnly:    true,
			Name:          "This Server: Playstyles Comparison (4-up)",
			SelectLabel:   "This Server: Playstyles (4-up)",
			Description:   "Side-by-side 7x24 heatmaps for all 4 playstyles on this server",
			EmojiName:     "🏠",
			AccentColor:   0x9B59B6,
			Keywords:      []string{"server", "this", "local", "guild", "compare", "comparison", "overview", "grid", "playstyles"},
			Render: func(guildID, guildName string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity(guildID, guildName)
				if err != nil {
					return nil, "", err
				}
				img, err := RenderContractActivityComparisonGraph(&ds)
				return img, buildActivitySummaryLine(&ds, &ds.Combined, true), err
			},
		},
		{
			ID:            graphIDServerActivityChill,
			CounterpartID: graphIDActivityChill,
			ServerOnly:    true,
			Name:          "This Server: Chill",
			SelectLabel:   "This Server: Chill",
			Description:   "All-time Chill contract activity on this server",
			EmojiName:     "🟦",
			BotEmoji:      "chill",
			AccentColor:   0x38BDF8,
			Keywords:      []string{"server", "this", "local", "guild", "chill", "activity", "blue"},
			Render: func(guildID, guildName string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity(guildID, guildName)
				if err != nil {
					return nil, "", err
				}
				stats := ds.StatsForPlaystyle(ContractPlaystyleChill)
				img, err := RenderContractActivityGraph(&ds, ContractPlaystyleChill, false)
				return img, buildActivitySummaryLine(&ds, stats, false), err
			},
		},
		{
			ID:            graphIDServerActivityACO,
			CounterpartID: graphIDActivityACO,
			ServerOnly:    true,
			Name:          "This Server: ACO Cooperative",
			SelectLabel:   "This Server: ACO Cooperative",
			Description:   "All-time ACO Cooperative contract activity on this server",
			EmojiName:     "🟩",
			BotEmoji:      "aco",
			AccentColor:   0x34D399,
			Keywords:      []string{"server", "this", "local", "guild", "aco", "cooperative", "activity", "green"},
			Render: func(guildID, guildName string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity(guildID, guildName)
				if err != nil {
					return nil, "", err
				}
				stats := ds.StatsForPlaystyle(ContractPlaystyleACOCooperative)
				img, err := RenderContractActivityGraph(&ds, ContractPlaystyleACOCooperative, false)
				return img, buildActivitySummaryLine(&ds, stats, false), err
			},
		},
		{
			ID:            graphIDServerActivityFastrun,
			CounterpartID: graphIDActivityFastrun,
			ServerOnly:    true,
			Name:          "This Server: Fastrun",
			SelectLabel:   "This Server: Fastrun",
			Description:   "All-time Fastrun contract activity on this server",
			EmojiName:     "🟧",
			BotEmoji:      "fastrun",
			AccentColor:   0xFB923C,
			Keywords:      []string{"server", "this", "local", "guild", "fastrun", "fast", "speedrun", "activity", "orange"},
			Render: func(guildID, guildName string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity(guildID, guildName)
				if err != nil {
					return nil, "", err
				}
				stats := ds.StatsForPlaystyle(ContractPlaystyleFastrun)
				img, err := RenderContractActivityGraph(&ds, ContractPlaystyleFastrun, false)
				return img, buildActivitySummaryLine(&ds, stats, false), err
			},
		},
		{
			ID:            graphIDServerActivityLeaderboard,
			CounterpartID: graphIDActivityLeaderboard,
			ServerOnly:    true,
			Name:          "This Server: Leaderboard",
			SelectLabel:   "This Server: Leaderboard",
			Description:   "All-time Leaderboard contract activity on this server",
			EmojiName:     "🟥",
			BotEmoji:      "leaderboard",
			AccentColor:   0xF87171,
			Keywords:      []string{"server", "this", "local", "guild", "leaderboard", "lb", "activity", "red"},
			Render: func(guildID, guildName string) ([]byte, string, error) {
				ds, err := loadAndAggregateActivity(guildID, guildName)
				if err != nil {
					return nil, "", err
				}
				stats := ds.StatsForPlaystyle(ContractPlaystyleLeaderboard)
				img, err := RenderContractActivityGraph(&ds, ContractPlaystyleLeaderboard, false)
				return img, buildActivitySummaryLine(&ds, stats, false), err
			},
		},
	}
}

func findGraphSpec(idOrQuery string) (graphSpec, bool) {
	registry := getGraphRegistry()
	q := strings.ToLower(strings.TrimSpace(idOrQuery))
	if q == "" {
		return registry[0], true
	}
	for _, g := range registry {
		if strings.EqualFold(g.ID, q) || strings.EqualFold(g.Name, q) || strings.EqualFold(g.SelectLabel, q) {
			return g, true
		}
	}
	for _, g := range registry {
		if strings.Contains(strings.ToLower(g.Name), q) || strings.Contains(strings.ToLower(g.ID), q) {
			return g, true
		}
		for _, kw := range g.Keywords {
			if strings.EqualFold(kw, q) {
				return g, true
			}
		}
	}
	return graphSpec{}, false
}

func resolveGuildDisplayName(client dc.Client, guildID string) string {
	if guildID == "" || client == nil {
		return ""
	}
	if g, err := client.Guild(guildID); err == nil && g != nil {
		return strings.TrimSpace(g.Name)
	}
	return ""
}

// GetSlashGraphCommand returns the /graph command definition with an autocomplete graph selector.
func GetSlashGraphCommand(cmd string) *dc.Command {
	command := anywhereCommand(cmd, "Display visual graphs of bot contract history and activity.")
	command.Options = []dc.Option{
		dc.StringOption{
			Name:         graphOptionName,
			Description:  "Select the graph to display",
			Required:     true,
			Autocomplete: true,
		},
	}
	return &command
}

// HandleGraphAutoComplete returns matching graph definitions for the /graph name option.
func HandleGraphAutoComplete(e *dc.AutocompleteEvent) {
	if e == nil {
		return
	}
	search := ""
	if name, value := e.FocusedOption(); name == graphOptionName {
		search = strings.ToLower(strings.TrimSpace(value))
	}
	inGuild := e.GuildID() != ""

	registry := getGraphRegistry()
	choices := make([]dc.Choice[string], 0, len(registry))
	for _, spec := range registry {
		if spec.ServerOnly && !inGuild {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(spec.Name), search) ||
				strings.Contains(strings.ToLower(spec.ID), search) ||
				strings.Contains(strings.ToLower(spec.Description), search)
			if !matched {
				for _, kw := range spec.Keywords {
					if strings.Contains(strings.ToLower(kw), search) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		choices = append(choices, dc.Choice[string]{
			Name:  spec.Name,
			Value: spec.ID,
		})
		if len(choices) >= maxAutocompleteChoices {
			break
		}
	}

	_ = e.RespondChoices(choices)
}

// HandleGraphCommand handles the /graph slash command.
func HandleGraphCommand(client dc.Client, e *dc.CommandEvent) {
	if e == nil {
		return
	}
	selected := graphDefaultSelectionID
	if opt, ok := e.OptString(graphOptionName); ok && strings.TrimSpace(opt) != "" {
		selected = opt
	}

	spec, ok := findGraphSpec(selected)
	if !ok {
		_ = e.Respond(dc.Message{
			Content:   fmt.Sprintf("Unknown graph %q. Please choose a graph from autocomplete.", selected),
			Ephemeral: true,
		})
		return
	}

	guildID := e.GuildID()
	if spec.ServerOnly && guildID == "" {
		_ = e.Respond(dc.Message{
			Content:   "Server-specific graphs can only be run inside a Discord server.",
			Ephemeral: true,
		})
		return
	}

	_ = e.Defer(false)

	guildName := resolveGuildDisplayName(client, guildID)
	components, files, err := buildGraphMessagePayload(spec, guildID, guildName)
	if err != nil {
		log.Printf("Error generating graph %s: %v", spec.ID, err)
		_ = e.Followup(dc.Message{
			Content: "Failed to generate graph.",
		})
		return
	}

	if err := e.Followup(dc.Message{
		Components:      components,
		Files:           files,
		AllowedMentions: &dc.AllowedMentions{},
	}); err != nil {
		log.Printf("Error sending /graph followup: %v", err)
	}
}

// HandleGraphComponent handles graph switcher dropdown, scope toggle, Refresh, and Close interactions.
func HandleGraphComponent(client dc.Client, e *dc.ComponentEvent) {
	if e == nil {
		return
	}
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 2 {
		_ = e.Respond(dc.Message{Content: "Invalid graph control interaction.", Ephemeral: true})
		return
	}

	guildID := e.GuildID()

	switch parts[1] {
	case "close":
		kept := e.MessageComponentsWithoutActionRows()
		if err := e.DeferUpdate(); err != nil {
			log.Printf("Error deferring graph close: %v", err)
			return
		}
		if err := e.EditResponse(dc.Message{Components: kept}); err != nil {
			log.Printf("Error closing graph controls: %v", err)
		}

	case "select":
		values := e.Values()
		if len(values) == 0 {
			_ = e.Respond(dc.Message{Content: "No graph selected.", Ephemeral: true})
			return
		}
		spec, ok := findGraphSpec(values[0])
		if !ok {
			_ = e.Respond(dc.Message{Content: "Unknown graph selection.", Ephemeral: true})
			return
		}
		if spec.ServerOnly && guildID == "" {
			_ = e.Respond(dc.Message{Content: "Server-specific graphs can only be viewed inside a Discord server.", Ephemeral: true})
			return
		}
		if err := e.DeferUpdate(); err != nil {
			log.Printf("Error deferring graph select: %v", err)
			return
		}
		guildName := resolveGuildDisplayName(client, guildID)
		components, files, err := buildGraphMessagePayload(spec, guildID, guildName)
		if err != nil {
			log.Printf("Error rendering selected graph %s: %v", spec.ID, err)
			return
		}
		if err := e.EditResponse(dc.Message{
			Components:      components,
			Files:           files,
			AllowedMentions: &dc.AllowedMentions{},
		}); err != nil {
			log.Printf("Error updating graph response: %v", err)
		}

	case "refresh", "scope":
		targetID := graphDefaultSelectionID
		if len(parts) >= 3 && parts[2] != "" {
			targetID = parts[2]
		}
		spec, ok := findGraphSpec(targetID)
		if !ok {
			spec = getGraphRegistry()[0]
		}
		if spec.ServerOnly && guildID == "" {
			_ = e.Respond(dc.Message{Content: "Server-specific graphs can only be viewed inside a Discord server.", Ephemeral: true})
			return
		}
		if err := e.DeferUpdate(); err != nil {
			log.Printf("Error deferring graph %s: %v", parts[1], err)
			return
		}
		guildName := resolveGuildDisplayName(client, guildID)
		components, files, err := buildGraphMessagePayload(spec, guildID, guildName)
		if err != nil {
			log.Printf("Error updating graph %s: %v", spec.ID, err)
			return
		}
		if err := e.EditResponse(dc.Message{
			Components:      components,
			Files:           files,
			AllowedMentions: &dc.AllowedMentions{},
		}); err != nil {
			log.Printf("Error editing graph message: %v", err)
		}

	default:
		_ = e.Respond(dc.Message{Content: "Unknown graph action.", Ephemeral: true})
	}
}

func buildGraphMessagePayload(spec graphSpec, guildID, guildName string) ([]dc.LayoutComponent, []dc.File, error) {
	imgBytes, summaryLine, err := spec.Render(guildID, guildName)
	if err != nil {
		return nil, nil, err
	}

	fileName := fmt.Sprintf("graph_%s.png", spec.ID)
	files := []dc.File{
		{
			Name:        fileName,
			ContentType: "image/png",
			Reader:      bytes.NewReader(imgBytes),
		},
	}

	subComponents := []dc.ContainerSubComponent{
		dc.MediaGallery{
			Items: []dc.MediaItem{
				{
					URL:         "attachment://" + fileName,
					Description: spec.Name,
				},
			},
		},
	}
	if summaryLine != "" {
		subComponents = append(subComponents, dc.TextDisplay{
			Content: summaryLine,
		})
	}

	inGuild := guildID != ""
	registry := getGraphRegistry()
	selectOpts := make([]dc.SelectOption, 0, len(registry))
	for _, g := range registry {
		if g.ServerOnly && !inGuild {
			continue
		}
		var emoji *dc.Emoji
		if g.BotEmoji != "" {
			emoji = ei.GetBotComponentEmoji(g.BotEmoji)
		}
		if emoji == nil && g.EmojiName != "" {
			emoji = &dc.Emoji{Name: g.EmojiName}
		}
		selectOpts = append(selectOpts, dc.SelectOption{
			Label:       g.SelectLabel,
			Value:       g.ID,
			Description: g.Description,
			Default:     g.ID == spec.ID,
			Emoji:       emoji,
		})
	}

	buttons := make([]dc.InteractiveComponent, 0, 3)
	if inGuild && spec.CounterpartID != "" {
		toggleLabel := "This Server"
		toggleEmoji := "🏠"
		if spec.ServerOnly {
			toggleLabel = "All Servers"
			toggleEmoji = "🌐"
		}
		buttons = append(buttons, dc.Button{
			Label:    toggleLabel,
			Style:    dc.ButtonPrimary,
			CustomID: fmt.Sprintf("%s#scope#%s", graphComponentPrefix, spec.CounterpartID),
			Emoji:    &dc.Emoji{Name: toggleEmoji},
		})
	}
	buttons = append(buttons,
		dc.Button{
			Label:    "Refresh",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("%s#refresh#%s", graphComponentPrefix, spec.ID),
			Emoji:    &dc.Emoji{Name: "🔄"},
		},
		dc.Button{
			Label:    "Close",
			Style:    dc.ButtonDanger,
			CustomID: graphComponentPrefix + "#close",
			Emoji:    &dc.Emoji{Name: "✖️"},
		},
	)

	minValues := 1
	components := []dc.LayoutComponent{
		dc.Container{
			AccentColor: spec.AccentColor,
			Components:  subComponents,
		},
		dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.SelectMenu{
					CustomID:    graphComponentPrefix + "#select",
					Placeholder: "Switch graph view",
					MinValues:   &minValues,
					MaxValues:   1,
					Options:     selectOpts,
				},
			},
		},
		dc.ActionRow{
			Components: buttons,
		},
	}

	return components, files, nil
}

func buildActivitySummaryLine(ds *ContractActivityDataset, stats *PlaystyleActivityStats, isCombined bool) string {
	scopePrefix := "All Servers"
	if ds != nil && ds.ServerScoped {
		if strings.TrimSpace(ds.ScopeLabel) != "" {
			scopePrefix = ds.ScopeLabel
		} else {
			scopePrefix = "This Server"
		}
	}
	styleScope := "All Playstyles"
	if stats != nil && !isCombined {
		styleScope = stats.Label
	}
	if stats == nil || stats.TotalRuns == 0 {
		return fmt.Sprintf("-# **%s — %s**: No completed or active contract runs recorded yet.", scopePrefix, styleScope)
	}
	peakDay, peakHour, peakVal := stats.PeakSlot()
	tzLabel := "PT"
	if ds != nil && ds.Timezone != "" {
		tzLabel = ds.Timezone
	}
	return fmt.Sprintf(
		"-# **%s — %s**: **%d** runs · **%.1f** active bot hrs · Peak **%s %s %s** (%.1f hrs)",
		scopePrefix,
		styleScope,
		stats.TotalRuns,
		stats.TotalActiveHours,
		graphDayNames[peakDay],
		formatHourAmPm(peakHour),
		tzLabel,
		peakVal,
	)
}

func loadAndAggregateActivity(guildID, guildName string) (ContractActivityDataset, error) {
	records, err := graphContractRecordsLoader()
	if err != nil {
		return ContractActivityDataset{}, err
	}
	if guildID == "" {
		ds := AggregateContractActivity(records, KevinLoc)
		ds.ScopeLabel = "All Servers"
		return ds, nil
	}
	filtered, recordedGuildName := filterRecordsByGuild(records, guildID)
	ds := AggregateContractActivity(filtered, KevinLoc)
	ds.ServerScoped = true
	switch {
	case strings.TrimSpace(guildName) != "":
		ds.ScopeLabel = strings.TrimSpace(guildName)
	case recordedGuildName != "":
		ds.ScopeLabel = recordedGuildName
	default:
		ds.ScopeLabel = "This Server"
	}
	return ds, nil
}

func filterRecordsByGuild(records []contractRunRecord, guildID string) ([]contractRunRecord, string) {
	if guildID == "" {
		return records, ""
	}
	filtered := make([]contractRunRecord, 0, len(records))
	var latestName string
	var latestTime time.Time
	for _, r := range records {
		matched := false
		var candidateName string
		for _, loc := range r.Location {
			if loc.GuildID == guildID {
				matched = true
				if strings.TrimSpace(loc.GuildName) != "" {
					candidateName = strings.TrimSpace(loc.GuildName)
				}
				break
			}
		}
		if !matched {
			continue
		}
		filtered = append(filtered, r)
		if candidateName != "" && (latestName == "" || r.StartTime.After(latestTime)) {
			latestName = candidateName
			latestTime = r.StartTime
		}
	}
	return filtered, latestName
}

func loadAllContractRunRecords() ([]contractRunRecord, error) {
	flushPendingSaves()

	if dbConn == nil {
		if _, err := os.Stat(sqliteContractDataPathCheck); err == nil {
			sqliteInit()
		}
	}

	byKey := make(map[string]contractRunRecord)
	if dbConn != nil {
		dbRecords, err := loadContractRunRecordsFromSQLite(dbConn)
		if err != nil {
			return nil, err
		}
		for _, r := range dbRecords {
			key := r.dedupeKey()
			byKey[key] = r
		}
	}

	// Overlay live in-memory contracts so unsaved active state is reflected immediately.
	ContractsMutex.RLock()
	for _, c := range Contracts {
		if c == nil {
			continue
		}
		r := contractToRunRecord(c)
		byKey[r.dedupeKey()] = r
	}
	ContractsMutex.RUnlock()

	out := make([]contractRunRecord, 0, len(byKey))
	for _, r := range byKey {
		out = append(out, r)
	}
	return out, nil
}

func loadContractRunRecordsFromSQLite(db *sql.DB) ([]contractRunRecord, error) {
	if db == nil {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT channelID, value FROM contract_data WHERE value IS NOT NULL")
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := rows.Close(); cerr != nil {
			log.Printf("loadContractRunRecordsFromSQLite: error closing rows: %v", cerr)
		}
	}()

	var records []contractRunRecord
	for rows.Next() {
		var channelID string
		var raw sql.NullString
		if err := rows.Scan(&channelID, &raw); err != nil {
			return nil, err
		}
		if !raw.Valid || strings.TrimSpace(raw.String) == "" {
			continue
		}
		var rec contractRunRecord
		if err := json.Unmarshal([]byte(raw.String), &rec); err != nil {
			continue
		}
		rec.ChannelID = channelID
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func contractToRunRecord(c *Contract) contractRunRecord {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	var chanID string
	locations := make([]contractLocationSummary, 0, len(c.Location))
	for idx, loc := range c.Location {
		if loc == nil {
			continue
		}
		if idx == 0 {
			chanID = loc.ChannelID
		}
		locations = append(locations, contractLocationSummary{
			GuildID:   loc.GuildID,
			GuildName: loc.GuildName,
		})
	}

	boosters := make(map[string]contractBoosterSummary, len(c.Boosters))
	for k, b := range c.Boosters {
		if b == nil {
			continue
		}
		boosters[k] = contractBoosterSummary{
			BoostState: b.BoostState,
			StartTime:  b.StartTime,
			EndTime:    b.EndTime,
		}
	}

	var tokenStubs []json.RawMessage
	if len(c.TokenLog) > 0 {
		tokenStubs = make([]json.RawMessage, len(c.TokenLog))
	}

	return contractRunRecord{
		ChannelID:        chanID,
		ContractHash:     c.ContractHash,
		ContractID:       c.ContractID,
		CoopID:           c.CoopID,
		Location:         locations,
		PredictionSignup: c.PredictionSignup,
		State:            c.State,
		PlayStyle:        c.PlayStyle,
		CoopSize:         c.CoopSize,
		StartTime:        c.StartTime,
		EndTime:          c.EndTime,
		TimeBoosting:     c.TimeBoosting,
		Order:            append([]string(nil), c.Order...),
		OriginalOrder:    append([]string(nil), c.OriginalOrder...),
		TokenLog:         tokenStubs,
		Boosters:         boosters,
	}
}

func (r contractRunRecord) dedupeKey() string {
	if strings.TrimSpace(r.ContractHash) != "" {
		return "hash:" + r.ContractHash
	}
	if strings.TrimSpace(r.ChannelID) != "" {
		return "chan:" + r.ChannelID
	}
	return fmt.Sprintf("coop:%s/%s/%d", r.ContractID, r.CoopID, r.StartTime.UnixNano())
}

func playstyleDisplayName(ps int) string {
	switch ps {
	case ContractPlaystyleChill:
		return "Chill"
	case ContractPlaystyleACOCooperative:
		return "ACO Cooperative"
	case ContractPlaystyleFastrun:
		return "Fastrun"
	case ContractPlaystyleLeaderboard:
		return "Leaderboard"
	case ContractPlaystyleGGRerun:
		return "GG Rerun"
	default:
		return "Unset"
	}
}

func hasContractRunStarted(r contractRunRecord) bool {
	if r.StartTime.IsZero() {
		return false
	}
	if r.State == ContractStateSignup || r.PredictionSignup || isTBDCoopID(r.CoopID) {
		return false
	}
	switch r.State {
	case ContractStateFastrun, ContractStateBanker, ContractStateWaiting, ContractStateCompleted:
		return true
	case ContractStateArchive:
		if !r.EndTime.IsZero() || !r.TimeBoosting.IsZero() || len(r.OriginalOrder) > 0 || len(r.TokenLog) > 0 {
			return true
		}
		for _, b := range r.Boosters {
			if b.BoostState != BoostStateUnboosted || !b.StartTime.IsZero() || !b.EndTime.IsZero() {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func resolveRunBoostWindow(r contractRunRecord) (start time.Time, end time.Time, knownEnd bool) {
	start = r.StartTime
	if !r.TimeBoosting.IsZero() && r.TimeBoosting.After(start) && r.TimeBoosting.Sub(start) > importedCoopStartGrace {
		start = r.TimeBoosting
	}

	if !r.EndTime.IsZero() && r.EndTime.After(start) {
		end = r.EndTime
		knownEnd = true
	} else if len(r.Boosters) > 0 {
		allBoosted := false
		var maxBoosterEnd time.Time
		if len(r.Order) > 0 {
			allBoosted = true
			for _, key := range r.Order {
				b, exists := r.Boosters[key]
				if !exists || b.BoostState != BoostStateBoosted || b.EndTime.IsZero() {
					allBoosted = false
					break
				}
				if b.EndTime.After(maxBoosterEnd) {
					maxBoosterEnd = b.EndTime
				}
			}
		} else {
			allBoosted = true
			for _, b := range r.Boosters {
				if b.BoostState != BoostStateBoosted || b.EndTime.IsZero() {
					allBoosted = false
					break
				}
				if b.EndTime.After(maxBoosterEnd) {
					maxBoosterEnd = b.EndTime
				}
			}
		}
		if allBoosted && maxBoosterEnd.After(start) {
			end = maxBoosterEnd
			knownEnd = true
		}
	}

	if !knownEnd {
		end = start.Add(defaultAssumedRunDuration)
	} else if end.Sub(start) > maxBoostPhaseDuration {
		end = start.Add(maxBoostPhaseDuration)
	}

	return start, end, knownEnd
}

func weekdayMondayIndex(wd time.Weekday) int {
	return (int(wd) + 6) % 7
}

// StatsForPlaystyle returns the PlaystyleActivityStats for ps, never nil.
func (ds *ContractActivityDataset) StatsForPlaystyle(ps int) *PlaystyleActivityStats {
	if ds != nil && ds.ByPlayStyle != nil {
		if s, ok := ds.ByPlayStyle[ps]; ok && s != nil {
			return s
		}
	}
	return &PlaystyleActivityStats{
		PlayStyle: ps,
		Label:     playstyleDisplayName(ps),
	}
}

// AggregateContractActivity computes day-of-week x hour-of-day start counts and active contract-hours.
func AggregateContractActivity(records []contractRunRecord, loc *time.Location) ContractActivityDataset {
	if loc == nil {
		loc = time.UTC
	}
	tzLabel := "PT"
	if loc == time.UTC {
		tzLabel = "UTC"
	} else if loc.String() != "America/Los_Angeles" {
		tzLabel = loc.String()
	}

	ds := ContractActivityDataset{
		Combined: PlaystyleActivityStats{
			PlayStyle: 0,
			Label:     "All Playstyles",
		},
		ByPlayStyle: make(map[int]*PlaystyleActivityStats, len(trackedPlaystyles)),
		Timezone:    tzLabel,
		ScopeLabel:  "All Servers",
	}
	for _, ps := range trackedPlaystyles {
		ds.ByPlayStyle[ps] = &PlaystyleActivityStats{
			PlayStyle: ps,
			Label:     playstyleDisplayName(ps),
		}
	}

	for _, r := range records {
		if !hasContractRunStarted(r) {
			continue
		}
		start, end, knownEnd := resolveRunBoostWindow(r)
		localStart := start.In(loc)
		localEnd := end.In(loc)
		if !localEnd.After(localStart) {
			localEnd = localStart.Add(defaultAssumedRunDuration)
		}

		styleStats, isTracked := ds.ByPlayStyle[r.PlayStyle]
		if !isTracked {
			ds.OtherRuns++
		}

		recordSingleStats(&ds.Combined, localStart, localEnd, knownEnd)
		if isTracked {
			recordSingleStats(styleStats, localStart, localEnd, knownEnd)
		} else {
			accumulateHourlyOnly(&ds.OtherHours, localStart, localEnd, loc)
		}
	}

	return ds
}

func recordSingleStats(stats *PlaystyleActivityStats, localStart, localEnd time.Time, knownEnd bool) {
	stats.TotalRuns++
	if knownEnd {
		stats.KnownEndRuns++
		stats.KnownDurationSum += localEnd.Sub(localStart)
	}
	if stats.EarliestRun.IsZero() || localStart.Before(stats.EarliestRun) {
		stats.EarliestRun = localStart
	}
	if stats.LatestRun.IsZero() || localStart.After(stats.LatestRun) {
		stats.LatestRun = localStart
	}

	startDay := weekdayMondayIndex(localStart.Weekday())
	startHour := localStart.Hour()
	stats.Starts[startDay][startHour]++

	loc := localStart.Location()
	cur := localStart
	for cur.Before(localEnd) {
		nextHour := nextClockHourBoundary(cur, loc)
		if nextHour.After(localEnd) {
			nextHour = localEnd
		}
		hrs := nextHour.Sub(cur).Hours()
		dayIdx := weekdayMondayIndex(cur.Weekday())
		hourIdx := cur.Hour()
		stats.ActiveHours[dayIdx][hourIdx] += hrs
		stats.TotalActiveHours += hrs
		cur = nextHour
	}
}

func accumulateHourlyOnly(hourly *[24]float64, localStart, localEnd time.Time, loc *time.Location) {
	cur := localStart
	for cur.Before(localEnd) {
		nextHour := nextClockHourBoundary(cur, loc)
		if nextHour.After(localEnd) {
			nextHour = localEnd
		}
		hourly[cur.Hour()] += nextHour.Sub(cur).Hours()
		cur = nextHour
	}
}

// nextClockHourBoundary advances strictly forward to the next hour boundary in loc, safe across DST transitions.
func nextClockHourBoundary(t time.Time, loc *time.Location) time.Time {
	_, offsetSec := t.Zone()
	if offsetSec%3600 == 0 {
		return t.UTC().Truncate(time.Hour).Add(time.Hour).In(loc)
	}
	next := time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, loc).Add(time.Hour)
	if !next.After(t) {
		return t.Add(time.Hour)
	}
	return next
}

func formatHourAmPm(h int) string {
	h = ((h % 24) + 24) % 24
	switch {
	case h == 0:
		return "12a"
	case h < 12:
		return fmt.Sprintf("%da", h)
	case h == 12:
		return "12p"
	default:
		return fmt.Sprintf("%dp", h-12)
	}
}
