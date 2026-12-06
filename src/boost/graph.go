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
	graphOptionName             = "name"
	graphComponentPrefix        = "graph_view"
	defaultAssumedRunDuration   = time.Hour
	maxBoostPhaseDuration       = 12 * time.Hour
	importedCoopStartGrace      = 2 * time.Hour
	sqliteContractDataPathCheck = "ttbb-data/ContractData.sqlite"

	// All-Time Weekly Activity (Global & Server)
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

	// Rolling 30-Day Weekly Activity (Global & Server)
	graphID30dActivityAll               = "30d-activity-all"
	graphID30dActivityOverview          = "30d-activity-overview"
	graphID30dActivityChill             = "30d-activity-chill"
	graphID30dActivityACO               = "30d-activity-aco"
	graphID30dActivityFastrun           = "30d-activity-fastrun"
	graphID30dActivityLeaderboard       = "30d-activity-leaderboard"
	graphIDServer30dActivityAll         = "server-30d-activity-all"
	graphIDServer30dActivityOverview    = "server-30d-activity-overview"
	graphIDServer30dActivityChill       = "server-30d-activity-chill"
	graphIDServer30dActivityACO         = "server-30d-activity-aco"
	graphIDServer30dActivityFastrun     = "server-30d-activity-fastrun"
	graphIDServer30dActivityLeaderboard = "server-30d-activity-leaderboard"

	// Monthly Trend Analytics (Global & Server)
	graphIDMonthlyVolume              = "monthly-volume"
	graphIDMonthlySpeed               = "monthly-speed"
	graphIDMonthlyStrategy            = "monthly-strategy"
	graphIDMonthlyParticipation       = "monthly-participation"
	graphIDServerMonthlyVolume        = "server-monthly-volume"
	graphIDServerMonthlySpeed         = "server-monthly-speed"
	graphIDServerMonthlyStrategy      = "server-monthly-strategy"
	graphIDServerMonthlyParticipation = "server-monthly-participation"

	graphDefaultSelectionID = graphIDActivityAll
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
	BoostState   int       `json:"BoostState"`
	StartTime    time.Time `json:"StartTime"`
	EndTime      time.Time `json:"EndTime"`
	IsAlt        bool      `json:"IsAlt"`
	IsHelper     bool      `json:"IsHelper"`
	TokensWanted int       `json:"TokensWanted"`
}

type contractTokenSummary struct {
	Quantity int  `json:"Quantity"`
	Boost    bool `json:"Boost"`
}

type contractRunRecord struct {
	ChannelID          string                            `json:"-"`
	ContractHash       string                            `json:"ContractHash"`
	ContractID         string                            `json:"ContractID"`
	CoopID             string                            `json:"CoopID"`
	Location           []contractLocationSummary         `json:"Location"`
	CreatorID          []string                          `json:"CreatorID"`
	PredictionSignup   bool                              `json:"PredictionSignup"`
	State              int                               `json:"State"`
	Style              int64                             `json:"Style"`
	PlayStyle          int                               `json:"PlayStyle"`
	BoostOrder         int                               `json:"BoostOrder"`
	OriginalBoostOrder int                               `json:"OriginalBoostOrder"`
	CoopSize           int                               `json:"CoopSize"`
	TokensPerMinute    float64                           `json:"TokensPerMinute"`
	StartTime          time.Time                         `json:"StartTime"`
	EndTime            time.Time                         `json:"EndTime"`
	TimeBoosting       time.Time                         `json:"TimeBoosting"`
	Order              []string                          `json:"Order"`
	OriginalOrder      []string                          `json:"OriginalOrder"`
	TokenLog           []contractTokenSummary            `json:"TokenLog"`
	Boosters           map[string]contractBoosterSummary `json:"Boosters"`
}

// PlaystyleActivityStats holds aggregated activity metrics for a single playstyle or all combined.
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

// ContractActivityDataset contains activity across combined and individual playstyles.
type ContractActivityDataset struct {
	Combined     PlaystyleActivityStats
	ByPlayStyle  map[int]*PlaystyleActivityStats
	OtherRuns    int
	OtherHours   [24]float64
	Timezone     string
	ServerScoped bool
	ScopeLabel   string
	WindowLabel  string
}

type graphSpec struct {
	ID              string
	CounterpartID   string
	ServerOnly      bool
	DefaultPriority int
	Name            string
	SelectLabel     string
	Description     string
	EmojiName       string
	BotEmoji        string
	AccentColor     int
	Keywords        []string
	Render          func(guildID, guildName string) ([]byte, string, error)
}

// graphContractRecordsLoader allows tests to supply deterministic records without touching on-disk SQLite.
var graphContractRecordsLoader = loadAllContractRunRecords

func makeActivitySpecs(
	idGlobal, idServer string,
	nameSuffix, selectSuffix, descCore string,
	emojiName, botEmoji string,
	accent int,
	rolling30d bool,
	playStyle int,
	isCombined bool,
	isOverview bool,
	priority int,
	extraKeywords ...string,
) (graphSpec, graphSpec) {
	loader := loadAndAggregateActivity
	winTag := "all-time"
	if rolling30d {
		loader = loadAndAggregateRolling30DayActivity
		winTag = "30d"
	}

	renderFn := func(gID, gName string) ([]byte, string, error) {
		ds, err := loader(gID, gName)
		if err != nil {
			return nil, "", err
		}
		if isOverview {
			img, rErr := RenderContractActivityComparisonGraph(&ds)
			return img, buildActivitySummaryLine(&ds, &ds.Combined, true), rErr
		}
		if isCombined {
			img, rErr := RenderContractActivityGraph(&ds, 0, true)
			return img, buildActivitySummaryLine(&ds, &ds.Combined, true), rErr
		}
		stats := ds.StatsForPlaystyle(playStyle)
		img, rErr := RenderContractActivityGraph(&ds, playStyle, false)
		return img, buildActivitySummaryLine(&ds, stats, false), rErr
	}

	globalKW := append([]string{"all", "global", "activity", winTag}, extraKeywords...)
	serverKW := append([]string{"server", "this", "local", "guild", "activity", winTag}, extraKeywords...)

	globalSpec := graphSpec{
		ID:              idGlobal,
		CounterpartID:   idServer,
		ServerOnly:      false,
		DefaultPriority: priority,
		Name:            "All Servers: " + nameSuffix,
		SelectLabel:     selectSuffix,
		Description:     descCore + " across all servers",
		EmojiName:       emojiName,
		BotEmoji:        botEmoji,
		AccentColor:     accent,
		Keywords:        globalKW,
		Render: func(_, _ string) ([]byte, string, error) {
			return renderFn("", "")
		},
	}

	sEmoji := emojiName
	if botEmoji == "" && sEmoji == "📊" {
		sEmoji = "🏠"
	}
	serverSpec := graphSpec{
		ID:              idServer,
		CounterpartID:   idGlobal,
		ServerOnly:      true,
		DefaultPriority: priority + 1,
		Name:            "This Server: " + nameSuffix,
		SelectLabel:     selectSuffix,
		Description:     descCore + " on this server",
		EmojiName:       sEmoji,
		BotEmoji:        botEmoji,
		AccentColor:     accent,
		Keywords:        serverKW,
		Render:          renderFn,
	}
	return globalSpec, serverSpec
}

func makeMonthlySpecs(
	idGlobal, idServer string,
	nameSuffix, selectSuffix, descCore string,
	emojiName string,
	accent int,
	priority int,
	renderMonthly func(*MonthlyAnalyticsDataset) ([]byte, string, error),
	extraKeywords ...string,
) (graphSpec, graphSpec) {
	run := func(gID, gName string) ([]byte, string, error) {
		ds, err := loadAndAggregateMonthly(gID, gName)
		if err != nil {
			return nil, "", err
		}
		return renderMonthly(&ds)
	}

	globalKW := append([]string{"all", "global", "monthly", "month", "trend"}, extraKeywords...)
	serverKW := append([]string{"server", "this", "local", "guild", "monthly", "month", "trend"}, extraKeywords...)

	globalSpec := graphSpec{
		ID:              idGlobal,
		CounterpartID:   idServer,
		ServerOnly:      false,
		DefaultPriority: priority,
		Name:            "All Servers: " + nameSuffix,
		SelectLabel:     selectSuffix,
		Description:     descCore + " across all servers",
		EmojiName:       emojiName,
		AccentColor:     accent,
		Keywords:        globalKW,
		Render: func(_, _ string) ([]byte, string, error) {
			return run("", "")
		},
	}
	serverSpec := graphSpec{
		ID:              idServer,
		CounterpartID:   idGlobal,
		ServerOnly:      true,
		DefaultPriority: priority + 1,
		Name:            "This Server: " + nameSuffix,
		SelectLabel:     selectSuffix,
		Description:     descCore + " on this server",
		EmojiName:       emojiName,
		AccentColor:     accent,
		Keywords:        serverKW,
		Render:          run,
	}
	return globalSpec, serverSpec
}

func getGraphRegistry() []graphSpec {
	// 1. All-Time Weekly Activity (6 pairs)
	gAll, sAll := makeActivitySpecs(
		graphIDActivityAll, graphIDServerActivityAll,
		"All Playstyles (All-Time)", "All-Time: All Playstyles",
		"All-time day x hour contract activity",
		"📊", "", 0xF1C40F, false, 0, true, false, 10,
		"combined", "total", "hours", "contracts",
	)
	gOv, sOv := makeActivitySpecs(
		graphIDActivityOverview, graphIDServerActivityOverview,
		"Playstyles Comparison (All-Time 4-up)", "All-Time: Playstyles (4-up)",
		"Side-by-side 7x24 heatmaps for all 4 playstyles",
		"🗂️", "", 0x9B59B6, false, 0, false, true, 12,
		"compare", "comparison", "overview", "grid", "styles", "playstyles",
	)
	gChill, sChill := makeActivitySpecs(
		graphIDActivityChill, graphIDServerActivityChill,
		"Chill (All-Time)", "All-Time: Chill",
		"All-time Chill day x hour contract activity",
		"🟦", "chill", 0x38BDF8, false, ContractPlaystyleChill, false, false, 30,
		"chill", "blue",
	)
	gACO, sACO := makeActivitySpecs(
		graphIDActivityACO, graphIDServerActivityACO,
		"ACO Cooperative (All-Time)", "All-Time: ACO Cooperative",
		"All-time ACO Cooperative day x hour activity",
		"🟩", "aco", 0x34D399, false, ContractPlaystyleACOCooperative, false, false, 32,
		"aco", "cooperative", "green",
	)
	gFR, sFR := makeActivitySpecs(
		graphIDActivityFastrun, graphIDServerActivityFastrun,
		"Fastrun (All-Time)", "All-Time: Fastrun",
		"All-time Fastrun day x hour contract activity",
		"🟧", "fastrun", 0xFB923C, false, ContractPlaystyleFastrun, false, false, 34,
		"fastrun", "fast", "speedrun", "orange",
	)
	gLB, sLB := makeActivitySpecs(
		graphIDActivityLeaderboard, graphIDServerActivityLeaderboard,
		"Leaderboard (All-Time)", "All-Time: Leaderboard",
		"All-time Leaderboard day x hour contract activity",
		"🟥", "leaderboard", 0xF87171, false, ContractPlaystyleLeaderboard, false, false, 36,
		"leaderboard", "lb", "red",
	)

	// 2. Rolling 30-Day Weekly Activity (6 pairs)
	g30All, s30All := makeActivitySpecs(
		graphID30dActivityAll, graphIDServer30dActivityAll,
		"Last 30 Days: All Playstyles", "Last 30d: All Playstyles",
		"Rolling 30-day day x hour contract activity",
		"📅", "", 0xF1C40F, true, 0, true, false, 14,
		"recent", "rolling", "30", "days", "combined",
	)
	g30Ov, s30Ov := makeActivitySpecs(
		graphID30dActivityOverview, graphIDServer30dActivityOverview,
		"Last 30 Days: Playstyles (4-up)", "Last 30d: Playstyles (4-up)",
		"Rolling 30-day 4-up playstyle heatmaps",
		"📅", "", 0x9B59B6, true, 0, false, true, 16,
		"recent", "rolling", "30", "days", "compare", "comparison", "overview",
	)
	g30Chill, s30Chill := makeActivitySpecs(
		graphID30dActivityChill, graphIDServer30dActivityChill,
		"Last 30 Days: Chill", "Last 30d: Chill",
		"Rolling 30-day Chill day x hour activity",
		"🟦", "chill", 0x38BDF8, true, ContractPlaystyleChill, false, false, 40,
		"recent", "rolling", "30", "days", "chill",
	)
	g30ACO, s30ACO := makeActivitySpecs(
		graphID30dActivityACO, graphIDServer30dActivityACO,
		"Last 30 Days: ACO Cooperative", "Last 30d: ACO Cooperative",
		"Rolling 30-day ACO Cooperative day x hour activity",
		"🟩", "aco", 0x34D399, true, ContractPlaystyleACOCooperative, false, false, 42,
		"recent", "rolling", "30", "days", "aco", "cooperative",
	)
	g30FR, s30FR := makeActivitySpecs(
		graphID30dActivityFastrun, graphIDServer30dActivityFastrun,
		"Last 30 Days: Fastrun", "Last 30d: Fastrun",
		"Rolling 30-day Fastrun day x hour activity",
		"🟧", "fastrun", 0xFB923C, true, ContractPlaystyleFastrun, false, false, 44,
		"recent", "rolling", "30", "days", "fastrun", "fast",
	)
	g30LB, s30LB := makeActivitySpecs(
		graphID30dActivityLeaderboard, graphIDServer30dActivityLeaderboard,
		"Last 30 Days: Leaderboard", "Last 30d: Leaderboard",
		"Rolling 30-day Leaderboard day x hour activity",
		"🟥", "leaderboard", 0xF87171, true, ContractPlaystyleLeaderboard, false, false, 46,
		"recent", "rolling", "30", "days", "leaderboard", "lb",
	)

	// 3. Monthly Trend Graphs (4 pairs)
	gVol, sVol := makeMonthlySpecs(
		graphIDMonthlyVolume, graphIDServerMonthlyVolume,
		"Monthly Volume & Playstyle Mix", "Monthly: Volume & Style Mix",
		"Monthly contract run counts & playstyle share",
		"📈", 0xF5C431, 18,
		func(ds *MonthlyAnalyticsDataset) ([]byte, string, error) {
			img, err := RenderMonthlyVolumeGraph(ds)
			return img, buildMonthlySummaryLine(ds, "Monthly Volume"), err
		},
		"volume", "mix", "runs", "count", "share",
	)
	gSpd, sSpd := makeMonthlySpecs(
		graphIDMonthlySpeed, graphIDServerMonthlySpeed,
		"Monthly Speed & Velocity (FR & LB)", "Monthly: Speed & Velocity (FR/LB)",
		"Monthly Fastrun & Leaderboard boost speed and token velocity",
		"⚡", 0xFB923C, 20,
		func(ds *MonthlyAnalyticsDataset) ([]byte, string, error) {
			img, err := RenderMonthlySpeedGraph(ds)
			return img, buildMonthlySpeedSummaryLine(ds), err
		},
		"speed", "velocity", "duration", "tokens", "fastrun", "leaderboard", "lb", "tpm",
	)
	gStrat, sStrat := makeMonthlySpecs(
		graphIDMonthlyStrategy, graphIDServerMonthlyStrategy,
		"Monthly Boost Order & Token Strategy", "Monthly: Order & Token Strategy",
		"Monthly boost order meta, token rules, and Banker share",
		"🧭", 0xA855F7, 22,
		func(ds *MonthlyAnalyticsDataset) ([]byte, string, error) {
			img, err := RenderMonthlyStrategyGraph(ds)
			return img, buildMonthlySummaryLine(ds, "Order & Token Strategy"), err
		},
		"strategy", "meta", "order", "tokens", "banker", "dynamic", "threshold", "te", "ihr", "custom",
	)
	gPart, sPart := makeMonthlySpecs(
		graphIDMonthlyParticipation, graphIDServerMonthlyParticipation,
		"Monthly Participation & Co-op Health", "Monthly: Participation & Fill",
		"Monthly unique farmers, coordinators, roles, and fill rate",
		"👥", 0x38BDF8, 24,
		func(ds *MonthlyAnalyticsDataset) ([]byte, string, error) {
			img, err := RenderMonthlyParticipationGraph(ds)
			return img, buildMonthlyParticipationSummaryLine(ds), err
		},
		"participation", "farmers", "coordinators", "fill", "health", "alts", "helpers", "seats",
	)

	return []graphSpec{
		// Global scope (16)
		gAll, gOv, gChill, gACO, gFR, gLB,
		g30All, g30Ov, g30Chill, g30ACO, g30FR, g30LB,
		gVol, gSpd, gStrat, gPart,
		// Server scope (16)
		sAll, sOv, sChill, sACO, sFR, sLB,
		s30All, s30Ov, s30Chill, s30ACO, s30FR, s30LB,
		sVol, sSpd, sStrat, sPart,
	}
}

func specMatchScore(spec graphSpec, words []string) (int, bool) {
	if len(words) == 0 {
		return 1, true
	}
	nameLow := strings.ToLower(spec.Name)
	idLow := strings.ToLower(spec.ID)
	descLow := strings.ToLower(spec.Description)
	selLow := strings.ToLower(spec.SelectLabel)
	nameWords := strings.FieldsFunc(nameLow, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	idWords := strings.Split(idLow, "-")

	totalScore := 0
	for _, w := range words {
		wordScore := 0
		for _, nw := range nameWords {
			if nw == w {
				wordScore = max(wordScore, 20)
			} else if strings.HasPrefix(nw, w) {
				wordScore = max(wordScore, 14)
			}
		}
		for _, iw := range idWords {
			if iw == w {
				wordScore = max(wordScore, 18)
			} else if strings.HasPrefix(iw, w) {
				wordScore = max(wordScore, 12)
			}
		}
		if wordScore == 0 && (strings.Contains(nameLow, w) || strings.Contains(idLow, w) || strings.Contains(selLow, w)) {
			wordScore = 8
		}
		for _, kw := range spec.Keywords {
			kwLow := strings.ToLower(kw)
			if kwLow == w {
				wordScore = max(wordScore, 10)
			} else if strings.Contains(kwLow, w) {
				wordScore = max(wordScore, 4)
			}
		}
		if wordScore == 0 && strings.Contains(descLow, w) {
			wordScore = 3
		}
		if wordScore == 0 {
			return 0, false
		}
		totalScore += wordScore
	}
	return totalScore, true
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
	words := strings.Fields(q)
	bestIdx := -1
	bestScore := 0
	for idx, g := range registry {
		if sc, ok := specMatchScore(g, words); ok && sc > bestScore {
			bestScore = sc
			bestIdx = idx
		}
	}
	if bestIdx >= 0 {
		return registry[bestIdx], true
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
	words := strings.Fields(search)
	inGuild := e.GuildID() != ""

	type scoredSpec struct {
		spec  graphSpec
		score int
	}
	registry := getGraphRegistry()
	matched := make([]scoredSpec, 0, len(registry))
	for _, spec := range registry {
		if spec.ServerOnly && !inGuild {
			continue
		}
		sc, ok := specMatchScore(spec, words)
		if !ok {
			continue
		}
		matched = append(matched, scoredSpec{spec: spec, score: sc})
	}

	if len(words) > 0 {
		for i := 1; i < len(matched); i++ {
			cur := matched[i]
			j := i - 1
			for j >= 0 && (matched[j].score < cur.score || (matched[j].score == cur.score && matched[j].spec.DefaultPriority > cur.spec.DefaultPriority)) {
				matched[j+1] = matched[j]
				j--
			}
			matched[j+1] = cur
		}
	} else if len(matched) > maxAutocompleteChoices {
		for i := 1; i < len(matched); i++ {
			cur := matched[i]
			j := i - 1
			for j >= 0 && matched[j].spec.DefaultPriority > cur.spec.DefaultPriority {
				matched[j+1] = matched[j]
				j--
			}
			matched[j+1] = cur
		}
	}

	choices := make([]dc.Choice[string], 0, min(len(matched), maxAutocompleteChoices))
	for _, item := range matched {
		choices = append(choices, dc.Choice[string]{
			Name:  item.spec.Name,
			Value: item.spec.ID,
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
	// Show all 16 options for the active scope (All Servers vs This Server), staying well below Discord's 25-option cap.
	selectOpts := make([]dc.SelectOption, 0, 16)
	for _, g := range registry {
		if g.ServerOnly != spec.ServerOnly {
			continue
		}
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

	placeholder := "Switch All-Servers graph view"
	if spec.ServerOnly {
		placeholder = "Switch This-Server graph view"
	}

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
					Placeholder: placeholder,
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
	winSuffix := ""
	if ds != nil && strings.TrimSpace(ds.WindowLabel) != "" {
		winSuffix = " (" + strings.TrimSpace(ds.WindowLabel) + ")"
	}
	if stats == nil || stats.TotalRuns == 0 {
		return fmt.Sprintf("-# **%s — %s%s**: No completed or active contract runs recorded.", scopePrefix, styleScope, winSuffix)
	}
	peakDay, peakHour, peakVal := stats.PeakSlot()
	tzLabel := "PT"
	if ds != nil && ds.Timezone != "" {
		tzLabel = ds.Timezone
	}
	return fmt.Sprintf(
		"-# **%s — %s%s**: **%d** runs · **%.1f** active bot hrs · Peak **%s %s %s** (%.1f hrs)",
		scopePrefix,
		styleScope,
		winSuffix,
		stats.TotalRuns,
		stats.TotalActiveHours,
		graphDayNames[peakDay],
		formatHourAmPm(peakHour),
		tzLabel,
		peakVal,
	)
}

func resolveMonthlyScopePrefix(ds *MonthlyAnalyticsDataset) string {
	if ds != nil && ds.ServerScoped {
		if strings.TrimSpace(ds.ScopeLabel) != "" {
			return ds.ScopeLabel
		}
		return "This Server"
	}
	return "All Servers"
}

func buildMonthlySummaryLine(ds *MonthlyAnalyticsDataset, label string) string {
	scope := resolveMonthlyScopePrefix(ds)
	if ds == nil || ds.TotalRuns == 0 {
		return fmt.Sprintf("-# **%s — %s**: No completed or active contract runs recorded.", scope, label)
	}
	return fmt.Sprintf("-# **%s — %s**: **%d** runs across **%d** months", scope, label, ds.TotalRuns, len(ds.Months))
}

func buildMonthlySpeedSummaryLine(ds *MonthlyAnalyticsDataset) string {
	scope := resolveMonthlyScopePrefix(ds)
	if ds == nil || (ds.TotalFastrunRuns == 0 && ds.TotalLBRuns == 0) {
		return fmt.Sprintf("-# **%s — Speed & Velocity (FR & LB)**: No Fastrun or Leaderboard runs recorded.", scope)
	}
	frMed := "—"
	if ds.AllFastrunQuant.Count > 0 {
		frMed = fmt.Sprintf("%.0fm", ds.AllFastrunQuant.MedianMin)
	}
	lbMed := "—"
	if ds.AllLBQuant.Count > 0 {
		lbMed = fmt.Sprintf("%.0fm", ds.AllLBQuant.MedianMin)
	}
	return fmt.Sprintf(
		"-# **%s — Speed & Velocity**: **%d** Fastrun (median **%s**) · **%d** Leaderboard (median **%s**) · **%d** tokens logged",
		scope,
		ds.TotalFastrunRuns,
		frMed,
		ds.TotalLBRuns,
		lbMed,
		ds.TotalSpeedTokens,
	)
}

func buildMonthlyParticipationSummaryLine(ds *MonthlyAnalyticsDataset) string {
	scope := resolveMonthlyScopePrefix(ds)
	if ds == nil || ds.TotalRuns == 0 {
		return fmt.Sprintf("-# **%s — Participation & Co-op Health**: No contract runs recorded.", scope)
	}
	fillStr := "—"
	if ds.OverallFillCount > 0 {
		fillStr = fmt.Sprintf("%.0f%%", (ds.OverallFillSum/float64(ds.OverallFillCount))*100.0)
	}
	return fmt.Sprintf(
		"-# **%s — Participation**: Peak **%d** farmers/mo · Peak **%d** coordinators/mo · Avg fill **%s**",
		scope,
		ds.PeakMonthlyFarmers,
		ds.PeakMonthlyCoords,
		fillStr,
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
			BoostState:   b.BoostState,
			StartTime:    b.StartTime,
			EndTime:      b.EndTime,
			IsAlt:        b.IsAlt,
			IsHelper:     b.IsHelper,
			TokensWanted: b.TokensWanted,
		}
	}

	tokenLogs := make([]contractTokenSummary, 0, len(c.TokenLog))
	for _, tl := range c.TokenLog {
		tokenLogs = append(tokenLogs, contractTokenSummary{
			Quantity: tl.Quantity,
			Boost:    tl.Boost,
		})
	}

	return contractRunRecord{
		ChannelID:          chanID,
		ContractHash:       c.ContractHash,
		ContractID:         c.ContractID,
		CoopID:             c.CoopID,
		Location:           locations,
		CreatorID:          append([]string(nil), c.CreatorID...),
		PredictionSignup:   c.PredictionSignup,
		State:              c.State,
		Style:              c.Style,
		PlayStyle:          c.PlayStyle,
		BoostOrder:         c.BoostOrder,
		OriginalBoostOrder: c.OriginalBoostOrder,
		CoopSize:           c.CoopSize,
		TokensPerMinute:    c.TokensPerMinute,
		StartTime:          c.StartTime,
		EndTime:            c.EndTime,
		TimeBoosting:       c.TimeBoosting,
		Order:              append([]string(nil), c.Order...),
		OriginalOrder:      append([]string(nil), c.OriginalOrder...),
		TokenLog:           tokenLogs,
		Boosters:           boosters,
	}
}

func (r contractRunRecord) dedupeKey() string {
	// contract_data is keyed by channelID (1 row per Discord thread), whereas
	// ContractHash uses a finite random name pool that only checks active in-memory
	// contracts and therefore repeats across archived runs over time.
	if strings.TrimSpace(r.ChannelID) != "" {
		return "chan:" + r.ChannelID
	}
	if strings.TrimSpace(r.ContractHash) != "" {
		return fmt.Sprintf("hash:%s/%s/%s/%d", r.ContractHash, r.ContractID, r.CoopID, r.StartTime.UnixNano())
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
