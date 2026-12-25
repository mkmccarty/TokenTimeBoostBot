package watch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/boost"
	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
)

const (
	// ServerWatchTypeColleggtibles is the server watch type for colleggtibles.
	ServerWatchTypeColleggtibles = "colleggtibles"
	// ServerWatchTypeContracts is the server watch type for contracts.
	ServerWatchTypeContracts = "contracts"
	// ServerWatchTypeEvents is the server watch type for events.
	ServerWatchTypeEvents = "events"

	maxServerWatchNotifiedIDs = 100
)

// ServerWatchOptions stores per-server configuration for a server watch.
type ServerWatchOptions struct {
	IncludeLeggy bool `json:"include_leggy,omitempty"`
	TEOverride   *int `json:"te_override,omitempty"`
	IncludeUltra bool `json:"include_ultra,omitempty"`
}

// GetSlashServerWatchCommand returns the slash command definition for /server-watch.
func GetSlashServerWatchCommand(cmd string) *dc.Command {
	adminPermission := int64(0)
	teMin, teMax := 0, ei.MaxTE
	channelTypes := []dc.ChannelType{dc.ChannelText, dc.ChannelNews}

	options := []dc.Option{
		dc.SubCommand{
			Name:        ServerWatchTypeColleggtibles,
			Description: "Subscribe a channel to new colleggtible notifications.",
			Options: []dc.Option{
				dc.ChannelOption{
					Name:         "channel",
					Description:  "Channel to post new colleggtible notifications.",
					Required:     true,
					ChannelTypes: channelTypes,
				},
			},
		},
		dc.SubCommand{
			Name:        ServerWatchTypeContracts,
			Description: "Subscribe a channel to new contract notifications.",
			Options: []dc.Option{
				dc.ChannelOption{
					Name:         "channel",
					Description:  "Channel to post contract notifications.",
					Required:     true,
					ChannelTypes: channelTypes,
				},
				dc.BoolOption{
					Name:        "include-leggy",
					Description: "Include estimate for full leggy set (default: false).",
				},
				dc.IntOption{
					Name:        "te-override",
					Description: "Override default TE (0-490) for contract estimates.",
					MinValue:    &teMin,
					MaxValue:    &teMax,
				},
				dc.BoolOption{
					Name:        "ultra",
					Description: "Include Ultra contracts (default: true).",
				},
			},
		},
		dc.SubCommand{
			Name:        ServerWatchTypeEvents,
			Description: "Subscribe a channel to Egg, Inc. event notifications.",
			Options: []dc.Option{
				dc.ChannelOption{
					Name:         "channel",
					Description:  "Channel to post event notifications.",
					Required:     true,
					ChannelTypes: channelTypes,
				},
				dc.BoolOption{
					Name:        "ultra",
					Description: "Include Ultra events (default: false).",
				},
			},
		},
		dc.SubCommand{
			Name:        "clear",
			Description: "Clear a server watch subscription.",
			Options: []dc.Option{
				dc.StringOption{
					Name:        "type",
					Description: "Watch type to clear.",
					Required:    true,
					Choices: []dc.Choice[string]{
						{Name: "Colleggtibles", Value: ServerWatchTypeColleggtibles},
						{Name: "Contracts", Value: ServerWatchTypeContracts},
						{Name: "Events", Value: ServerWatchTypeEvents},
						{Name: "All", Value: "all"},
					},
				},
			},
		},
		dc.SubCommand{
			Name:        "status",
			Description: "View active server watch subscriptions for this server.",
		},
	}

	if config.IsDevBot() {
		options = append(options, dc.SubCommand{
			Name:        "test",
			Description: "Send example notifications for all configured server watches (dev server only).",
		})
	}

	return &dc.Command{
		Name:                     cmd,
		Description:              "Configure server-wide notifications for colleggtibles, contracts, and events.",
		DefaultMemberPermissions: &adminPermission,
		Contexts:                 []dc.InteractionContext{dc.ContextGuild},
		IntegrationTypes:         []dc.IntegrationType{dc.IntegrationGuildInstall},
		Options:                  options,
	}
}

// HandleServerWatch handles the /server-watch command.
func HandleServerWatch(client dc.Client, e *dc.CommandEvent) {
	guildID := e.GuildID()
	if guildID == "" {
		_ = e.Respond(dc.Message{
			Content:   "This command can only be run in a server.",
			Ephemeral: true,
		})
		return
	}

	_ = e.Defer(true)

	userPerms, err := client.UserChannelPermissions(e.UserID(), e.ChannelID())
	if (err != nil || !userPerms.Administrator()) && e.UserID() != config.AdminUserID {
		_ = e.Followup(dc.Message{
			Content: "Only server administrators can use this command.",
		})
		return
	}

	subcmd, ok := e.Subcommand()
	if !ok {
		_ = e.Followup(dc.Message{Content: "Please select a valid subcommand."})
		return
	}

	switch subcmd {
	case ServerWatchTypeColleggtibles, ServerWatchTypeContracts, ServerWatchTypeEvents:
		handleServerWatchSubscribe(client, e, guildID, subcmd)
	case "clear":
		handleServerWatchClear(e, guildID)
	case "status":
		handleServerWatchStatus(e, guildID)
	case "test":
		handleServerWatchTest(client, e, guildID)
	default:
		_ = e.Followup(dc.Message{Content: "Unknown server-watch subcommand."})
	}
}

func handleServerWatchSubscribe(client dc.Client, e *dc.CommandEvent, guildID, watchType string) {
	channelID, ok := e.OptChannel("channel")
	if !ok || channelID == "" {
		_ = e.Followup(dc.Message{Content: "Please select a valid channel."})
		return
	}

	botPerms, err := client.UserChannelPermissions(config.DiscordAppID, channelID)
	if err != nil {
		_ = e.Followup(dc.Message{
			Content: fmt.Sprintf("Unable to verify bot permissions in <#%s>: %v", channelID, err),
		})
		return
	}
	if !botPerms.SendMessages() {
		_ = e.Followup(dc.Message{
			Content: fmt.Sprintf("I cannot write to <#%s>. Please grant me **Send Messages** permission in that channel and try again.", channelID),
		})
		return
	}

	opts := ServerWatchOptions{}
	switch watchType {
	case ServerWatchTypeContracts:
		opts.IncludeUltra = true
		if v, ok := e.OptBool("include-leggy"); ok {
			opts.IncludeLeggy = v
		}
		if v, ok := e.OptInt("te-override"); ok {
			opts.TEOverride = &v
		}
		if v, ok := e.OptBool("ultra"); ok {
			opts.IncludeUltra = v
		}
	case ServerWatchTypeEvents:
		if v, ok := e.OptBool("ultra"); ok {
			opts.IncludeUltra = v
		}
	}

	optsBytes, err := json.Marshal(opts)
	if err != nil {
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("Failed to encode watch options: %v", err)})
		return
	}

	existing, existingErr := guildstate.GetServerWatch(watchType, guildID)
	isUpdate := existingErr == nil
	var notifiedIDsJSON string
	if isUpdate && existing.NotifiedIds.Valid {
		notifiedIDsJSON = existing.NotifiedIds.String
	} else {
		seeded := seedNotifiedIDs(watchType)
		if len(seeded) > 0 {
			b, _ := json.Marshal(seeded)
			notifiedIDsJSON = string(b)
		}
	}

	if err := guildstate.UpsertServerWatch(watchType, guildID, channelID, string(optsBytes), notifiedIDsJSON); err != nil {
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("Failed to save server watch: %v", err)})
		return
	}

	action := "Configured"
	if isUpdate {
		action = "Updated"
	}

	var details strings.Builder
	fmt.Fprintf(&details, "%s **%s** server watch for <#%s> (write permissions verified).", action, watchType, channelID)
	switch watchType {
	case ServerWatchTypeContracts:
		teStr := fmt.Sprintf("%.0f (default)", boost.DefaultLeggyTE)
		if opts.TEOverride != nil {
			teStr = strconv.Itoa(*opts.TEOverride)
		}
		fmt.Fprintf(&details, "\n- Include Leggy: `%t`\n- TE Override: `%s`\n- Include Ultra: `%t`",
			opts.IncludeLeggy, teStr, opts.IncludeUltra)
	case ServerWatchTypeEvents:
		fmt.Fprintf(&details, "\n- Include Ultra: `%t`", opts.IncludeUltra)
	}

	_ = e.Followup(dc.Message{Content: details.String()})
}

func handleServerWatchClear(e *dc.CommandEvent, guildID string) {
	watchType, _ := e.OptString("type")
	if watchType == "all" {
		watches, err := guildstate.GetServerWatchesForGuild(guildID)
		if err != nil {
			_ = e.Followup(dc.Message{Content: fmt.Sprintf("Failed to look up server watches: %v", err)})
			return
		}
		if len(watches) == 0 {
			_ = e.Followup(dc.Message{Content: "No server watches are currently configured for this server."})
			return
		}
		if err := guildstate.DeleteServerWatchesForGuild(guildID); err != nil {
			_ = e.Followup(dc.Message{Content: fmt.Sprintf("Failed to clear server watches: %v", err)})
			return
		}
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("Cleared all (%d) server watches for this server.", len(watches))})
		return
	}

	if watchType != ServerWatchTypeColleggtibles && watchType != ServerWatchTypeContracts && watchType != ServerWatchTypeEvents {
		_ = e.Followup(dc.Message{Content: "Invalid watch type."})
		return
	}

	if _, err := guildstate.GetServerWatch(watchType, guildID); err != nil {
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("No **%s** server watch is currently configured for this server.", watchType)})
		return
	}

	if err := guildstate.DeleteServerWatch(watchType, guildID); err != nil {
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("Failed to clear **%s** server watch: %v", watchType, err)})
		return
	}
	_ = e.Followup(dc.Message{Content: fmt.Sprintf("Cleared **%s** server watch.", watchType)})
}

func handleServerWatchStatus(e *dc.CommandEvent, guildID string) {
	watches, err := guildstate.GetServerWatchesForGuild(guildID)
	if err != nil {
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("Failed to load server watches: %v", err)})
		return
	}
	if len(watches) == 0 {
		_ = e.Followup(dc.Message{Content: "No server watches are currently configured for this server."})
		return
	}

	var sb strings.Builder
	sb.WriteString("**Active Server Watches:**\n")
	for _, w := range watches {
		opts := parseServerWatchOptions(w.OptionsJson.String)
		switch w.WatchType {
		case ServerWatchTypeContracts:
			teStr := fmt.Sprintf("%.0f (default)", boost.DefaultLeggyTE)
			if opts.TEOverride != nil {
				teStr = strconv.Itoa(*opts.TEOverride)
			}
			fmt.Fprintf(&sb, "- **contracts** -> <#%s> (leggy: `%t`, TE: `%s`, ultra: `%t`)\n",
				w.ChannelID, opts.IncludeLeggy, teStr, opts.IncludeUltra)
		case ServerWatchTypeEvents:
			fmt.Fprintf(&sb, "- **events** -> <#%s> (ultra: `%t`)\n", w.ChannelID, opts.IncludeUltra)
		default:
			fmt.Fprintf(&sb, "- **%s** -> <#%s>\n", w.WatchType, w.ChannelID)
		}
	}

	_ = e.Followup(dc.Message{Content: sb.String()})
}

func handleServerWatchTest(client dc.Client, e *dc.CommandEvent, guildID string) {
	homeGuild := guildstate.GetGuildSettingString("DEFAULT", "home_guild")
	if !config.IsDevBot() && (homeGuild == "" || guildID != homeGuild) {
		_ = e.Followup(dc.Message{Content: "The `test` subcommand is only available on the dev server."})
		return
	}

	watches, err := guildstate.GetServerWatchesForGuild(guildID)
	if err != nil {
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("Failed to load server watches: %v", err)})
		return
	}
	if len(watches) == 0 {
		_ = e.Followup(dc.Message{Content: "No server watches are currently configured for this server."})
		return
	}

	var results strings.Builder
	results.WriteString("**Server Watch Test Output:**\n")

	for _, w := range watches {
		opts := parseServerWatchOptions(w.OptionsJson.String)
		switch w.WatchType {
		case ServerWatchTypeContracts:
			contractID, ok := pickRandomContractID()
			if !ok {
				fmt.Fprintf(&results, "- **contracts** (<#%s>): no contracts available to sample.\n", w.ChannelID)
				continue
			}
			var teOverride []float64
			if opts.TEOverride != nil {
				teOverride = append(teOverride, float64(*opts.TEOverride))
			}
			estimateText := getServerContractEstimateString(contractID, opts.IncludeLeggy, teOverride)
			if _, sendErr := client.SendMessage(w.ChannelID, buildServerContractMessage(estimateText)); sendErr != nil {
				fmt.Fprintf(&results, "- **contracts** (<#%s>): failed to send (`%v`).\n", w.ChannelID, sendErr)
				continue
			}
			fmt.Fprintf(&results, "- **contracts** -> <#%s> (contract `%s`)\n", w.ChannelID, contractID)

		case ServerWatchTypeColleggtibles:
			eggID, ok := pickRandomColleggtibleID()
			if !ok {
				fmt.Fprintf(&results, "- **colleggtibles** (<#%s>): no colleggtibles available to sample.\n", w.ChannelID)
				continue
			}
			msg := buildNewColleggtibleServerMessage(client, w.ChannelID, eggID)
			if _, sendErr := client.SendMessage(w.ChannelID, msg); sendErr != nil {
				fmt.Fprintf(&results, "- **colleggtibles** (<#%s>): failed to send (`%v`).\n", w.ChannelID, sendErr)
				continue
			}
			fmt.Fprintf(&results, "- **colleggtibles** -> <#%s> (colleggtible `%s`)\n", w.ChannelID, eggID)

		case ServerWatchTypeEvents:
			events := collectDisplayEvents(true)
			if len(events) == 0 {
				events = sampleTestEvents(true)
			} else {
				hasUltra := false
				for _, ev := range events {
					if ev.Ultra {
						hasUltra = true
						break
					}
				}
				if !hasUltra {
					now := time.Now()
					events = append(events, ei.EggEvent{
						ID:         "sample-ultra-earnings",
						EventType:  "earnings-boost",
						Message:    "2x Earnings Boost!",
						Multiplier: 2.0,
						Ultra:      true,
						StartTime:  now,
						EndTime:    now.Add(48 * time.Hour),
					})
				}
			}
			events = filterAndSortEvents(events, true)
			msg := buildServerEventsMessage(events)
			if _, sendErr := client.SendMessage(w.ChannelID, msg); sendErr != nil {
				fmt.Fprintf(&results, "- **events** (<#%s>): failed to send (`%v`).\n", w.ChannelID, sendErr)
				continue
			}
			fmt.Fprintf(&results, "- **events** -> <#%s> (%d event(s))\n", w.ChannelID, len(events))
		}
	}

	_ = e.Followup(dc.Message{Content: results.String()})
}

func pickRandomContractID() (string, bool) {
	var candidates []string
	for _, c := range ei.EggIncContracts {
		if !c.Predicted && c.ID != "first-contract" && len(c.TargetAmount) > 0 {
			candidates = append(candidates, c.ID)
		}
	}
	if len(candidates) == 0 {
		for _, c := range ei.EggIncContractsAll {
			if !c.Predicted && c.ID != "first-contract" && len(c.TargetAmount) > 0 {
				candidates = append(candidates, c.ID)
			}
		}
	}
	if len(candidates) == 0 {
		return "", false
	}
	return candidates[rand.IntN(len(candidates))], true
}

func pickRandomColleggtibleID() (string, bool) {
	if len(ei.CustomEggMap) == 0 {
		return "", false
	}
	ids := make([]string, 0, len(ei.CustomEggMap))
	for id := range ei.CustomEggMap {
		ids = append(ids, id)
	}
	return ids[rand.IntN(len(ids))], true
}

func collectDisplayEvents(includeUltra bool) []ei.EggEvent {
	ei.EventMutex.Lock()
	snapshot := append([]ei.EggEvent(nil), ei.EggIncEvents...)
	ei.EventMutex.Unlock()

	return filterAndSortEvents(snapshot, includeUltra)
}

func filterAndSortEvents(events []ei.EggEvent, includeUltra bool) []ei.EggEvent {
	var out []ei.EggEvent
	seenIDs := make(map[string]bool, len(events))
	for _, ev := range events {
		if ev.ID == "" || seenIDs[ev.ID] {
			continue
		}
		if !includeUltra && ev.Ultra {
			continue
		}
		seenIDs[ev.ID] = true
		out = append(out, ev)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ultra != out[j].Ultra {
			return !out[i].Ultra
		}
		if !out[i].StartTime.Equal(out[j].StartTime) {
			return out[i].StartTime.Before(out[j].StartTime)
		}
		return out[i].EventType < out[j].EventType
	})
	return out
}

func sampleTestEvents(includeUltra bool) []ei.EggEvent {
	now := time.Now()
	events := []ei.EggEvent{
		{
			ID:         "sample-research",
			EventType:  "research-sale",
			Message:    "35% off common research!",
			Multiplier: 0.65,
			Ultra:      false,
			StartTime:  now,
			EndTime:    now.Add(24 * time.Hour),
		},
		{
			ID:         "sample-piggy",
			EventType:  "piggy-level-up",
			Message:    "+4 Piggy Level!",
			Multiplier: 4,
			Ultra:      false,
			StartTime:  now,
			EndTime:    now.Add(24 * time.Hour),
		},
	}
	if includeUltra {
		events = append([]ei.EggEvent{{
			ID:         "sample-ultra-earnings",
			EventType:  "earnings-boost",
			Message:    "2x Earnings Boost!",
			Multiplier: 2.0,
			Ultra:      true,
			StartTime:  now,
			EndTime:    now.Add(48 * time.Hour),
		}}, events...)
	}
	return events
}

func buildServerContractMessage(estimateText string) dc.Message {
	return dc.Message{
		Components: []dc.LayoutComponent{
			dc.TextDisplay{Content: estimateText},
		},
		SuppressEmbeds: true,
	}
}

func getServerContractEstimateString(contractID string, includeLeggy bool, teOverride []float64) string {
	estimateText := boost.GetContractEstimateString(contractID, includeLeggy, true, teOverride...)
	ultraGG := ei.GetBotEmojiMarkdown("ultra_gg")
	stdGG := ei.GetBotEmojiMarkdown("std_gg")
	if ultraGG != "" && stdGG != "" && ultraGG != stdGG {
		estimateText = strings.ReplaceAll(estimateText, ultraGG, stdGG)
	}
	return estimateText
}

type cachedWatchImage struct {
	png []byte
	err error
}

type watchImageCache struct {
	mu     sync.Mutex
	images map[string]cachedWatchImage
}

func newWatchImageCache() *watchImageCache {
	return &watchImageCache{
		images: make(map[string]cachedWatchImage),
	}
}

func (c *watchImageCache) getOrRender(key string, render func() ([]byte, error)) ([]byte, error) {
	if c == nil {
		return render()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.images[key]; ok {
		return entry.png, entry.err
	}
	pngBytes, err := render()
	c.images[key] = cachedWatchImage{png: pngBytes, err: err}
	return pngBytes, err
}

const (
	eventNormalAccentColor = 0xEE0C7A
	eventUltraAccentColor  = 0x8E3CE8
	maxEventIconFiles      = 10
)

func buildServerEventsMessage(events []ei.EggEvent, cache ...*watchImageCache) dc.Message {
	return buildServerEventsMessageWithHeader(events, "", cache...)
}

func buildServerEventsMessageWithHeader(events []ei.EggEvent, header string, cache ...*watchImageCache) dc.Message {
	var imgCache *watchImageCache
	if len(cache) > 0 {
		imgCache = cache[0]
	}

	ordered := make([]ei.EggEvent, 0, len(events))
	hasCommon := false
	for _, ev := range events {
		if !ev.Ultra {
			hasCommon = true
			ordered = append(ordered, ev)
		}
	}
	for _, ev := range events {
		if ev.Ultra {
			ordered = append(ordered, ev)
		}
	}

	var files []dc.File
	attachedFiles := make(map[string]bool)

	attachEventIcon := func(ev ei.EggEvent) (string, bool) {
		fileName := boost.EventIconAttachmentName(ev.EventType, ev.Ultra)
		if attachedFiles[fileName] {
			return fileName, true
		}
		if len(files) >= maxEventIconFiles {
			return "", false
		}
		pngBytes, err := imgCache.getOrRender("eventicon:"+fileName, func() ([]byte, error) {
			return boost.RenderEventIconImage(ev.EventType, ev.Ultra)
		})
		if err != nil || len(pngBytes) == 0 {
			return "", false
		}
		attachedFiles[fileName] = true
		files = append(files, dc.File{
			Name:        fileName,
			ContentType: "image/png",
			Reader:      bytes.NewReader(pngBytes),
		})
		return fileName, true
	}

	var components []dc.LayoutComponent
	if strings.TrimSpace(header) != "" {
		components = append(components, dc.TextDisplay{Content: header})
	}

	if len(ordered) > 0 {
		headerTime := time.Now()
		for _, ev := range ordered {
			if !ev.StartTime.IsZero() {
				headerTime = ev.StartTime
				break
			}
		}

		accentColor := eventNormalAccentColor
		if !hasCommon {
			accentColor = eventUltraAccentColor
		}

		sub := make([]dc.ContainerSubComponent, 0, 2+len(ordered)*2)
		sub = append(sub,
			dc.TextDisplay{Content: fmt.Sprintf("### Events for %s, <t:%d:D>", headerTime.UTC().Format("Monday"), headerTime.Unix())},
			dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall},
		)

		for i, ev := range ordered {
			if i > 0 {
				sub = append(sub, dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall})
			}

			eventTitle := getEventName(ev.EventType)
			badge := boost.FormatEventGameBadgeText(ev)

			var text strings.Builder
			if ev.Ultra {
				if ultraIcon := ei.GetBotEmojiMarkdown("ultra"); ultraIcon != "" {
					text.WriteString(ultraIcon)
					text.WriteByte(' ')
				}
			}
			fmt.Fprintf(&text, "**%s** (`%s`)", eventTitle, badge)
			if msgText := strings.TrimSpace(ev.Message); msgText != "" {
				fmt.Fprintf(&text, "\n%s", msgText)
			}
			fmt.Fprintf(&text, "\nStarts <t:%d:t>\nEnds <t:%d:d> <t:%d:t> (<t:%d:R>)",
				ev.StartTime.Unix(), ev.EndTime.Unix(), ev.EndTime.Unix(), ev.EndTime.Unix())

			if fileName, ok := attachEventIcon(ev); ok {
				sub = append(sub, dc.Section{
					Components: []dc.TextDisplay{{Content: text.String()}},
					Accessory: dc.Thumbnail{
						URL:         "attachment://" + fileName,
						Description: fmt.Sprintf("%s (%s)", eventTitle, badge),
					},
				})
			} else {
				sub = append(sub, dc.TextDisplay{Content: text.String()})
			}
		}

		components = append(components, dc.Container{
			AccentColor: accentColor,
			Components:  sub,
		})
	}

	return dc.Message{
		Components: components,
		Files:      files,
	}
}

func parseServerWatchOptions(raw string) ServerWatchOptions {
	var opts ServerWatchOptions
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &opts)
	}
	return opts
}

func parseNotifiedIDs(raw string) ([]string, map[string]bool) {
	var ids []string
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &ids)
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	return ids, seen
}

func appendNotifiedID(ids []string, seen map[string]bool, id string) []string {
	if seen[id] {
		return ids
	}
	seen[id] = true
	ids = append(ids, id)
	if len(ids) > maxServerWatchNotifiedIDs {
		ids = ids[len(ids)-maxServerWatchNotifiedIDs:]
	}
	return ids
}

func serverContractKey(c ei.EggIncContract) string {
	if !c.ValidUntil.IsZero() {
		return c.ID + ":" + strconv.FormatInt(c.ValidUntil.Unix(), 10)
	}
	return c.ID
}

func seedNotifiedIDs(watchType string) []string {
	var ids []string
	switch watchType {
	case ServerWatchTypeContracts:
		for _, c := range ei.EggIncContracts {
			if c.Predicted || c.ID == "first-contract" {
				continue
			}
			ids = append(ids, serverContractKey(c))
		}
	case ServerWatchTypeColleggtibles:
		eggIDs := make([]string, 0, len(ei.CustomEggMap))
		for eggID := range ei.CustomEggMap {
			eggIDs = append(eggIDs, eggID)
		}
		sort.Strings(eggIDs)
		for _, eggID := range eggIDs {
			ids = append(ids, "new:"+eggID)
		}
	case ServerWatchTypeEvents:
		ei.EventMutex.Lock()
		for _, ev := range ei.EggIncEvents {
			if ev.ID != "" {
				ids = append(ids, ev.ID)
			}
		}
		ei.EventMutex.Unlock()
	}
	if len(ids) > maxServerWatchNotifiedIDs {
		ids = ids[len(ids)-maxServerWatchNotifiedIDs:]
	}
	return ids
}

var serverWatchCheckMu sync.Mutex

// checkServerWatches evaluates all configured server watches and posts notifications to their channels.
func checkServerWatches(client dc.Client, newEggs map[string]bool) {
	checkServerWatchesWithCache(client, newEggs, newWatchImageCache())
}

func checkServerWatchesWithCache(client dc.Client, newEggs map[string]bool, cache *watchImageCache) {
	serverWatchCheckMu.Lock()
	defer serverWatchCheckMu.Unlock()

	watches, err := guildstate.GetAllServerWatches()
	if err != nil {
		log.Printf("server watch: failed to load server watches: %v", err)
		return
	}
	if len(watches) == 0 {
		return
	}

	ei.EventMutex.Lock()
	activeEvents := append([]ei.EggEvent(nil), ei.EggIncEvents...)
	ei.EventMutex.Unlock()

	for _, w := range watches {
		opts := parseServerWatchOptions(w.OptionsJson.String)
		notifiedIDs, seen := parseNotifiedIDs(w.NotifiedIds.String)
		updated := false

		switch w.WatchType {
		case ServerWatchTypeContracts:
			for _, c := range ei.EggIncContracts {
				if c.Predicted || c.ID == "first-contract" {
					continue
				}
				if c.Ultra && !opts.IncludeUltra {
					continue
				}
				key := serverContractKey(c)
				if seen[key] {
					continue
				}

				var teOverride []float64
				if opts.TEOverride != nil {
					teOverride = append(teOverride, float64(*opts.TEOverride))
				}
				estimateText := getServerContractEstimateString(c.ID, opts.IncludeLeggy, teOverride)
				if _, sendErr := client.SendMessage(w.ChannelID, buildServerContractMessage(estimateText)); sendErr != nil {
					log.Printf("server watch: failed to send contract %s to guild %s channel %s: %v", c.ID, w.GuildID, w.ChannelID, sendErr)
					continue
				}
				notifiedIDs = appendNotifiedID(notifiedIDs, seen, key)
				updated = true
				time.Sleep(250 * time.Millisecond)
			}

		case ServerWatchTypeColleggtibles:
			// Newly detected custom eggs only (contracts are handled by ServerWatchTypeContracts)
			eggIDs := make([]string, 0, len(newEggs))
			for eggID := range newEggs {
				eggIDs = append(eggIDs, eggID)
			}
			sort.Strings(eggIDs)

			for _, eggID := range eggIDs {
				key := "new:" + eggID
				if seen[key] {
					continue
				}
				msg := buildNewColleggtibleServerMessage(client, w.ChannelID, eggID, cache)
				if _, sendErr := client.SendMessage(w.ChannelID, msg); sendErr != nil {
					log.Printf("server watch: failed to send new colleggtible %s to guild %s channel %s: %v", eggID, w.GuildID, w.ChannelID, sendErr)
					continue
				}
				notifiedIDs = appendNotifiedID(notifiedIDs, seen, key)
				updated = true
				time.Sleep(250 * time.Millisecond)
			}

		case ServerWatchTypeEvents:
			displayEvents := filterAndSortEvents(activeEvents, opts.IncludeUltra)
			var newEvents []ei.EggEvent
			for _, ev := range displayEvents {
				if !seen[ev.ID] {
					newEvents = append(newEvents, ev)
				}
			}
			if len(newEvents) == 0 {
				continue
			}

			msg := buildServerEventsMessage(newEvents, cache)
			if _, sendErr := client.SendMessage(w.ChannelID, msg); sendErr != nil {
				log.Printf("server watch: failed to send events to guild %s channel %s: %v", w.GuildID, w.ChannelID, sendErr)
				continue
			}
			for _, ev := range newEvents {
				notifiedIDs = appendNotifiedID(notifiedIDs, seen, ev.ID)
			}
			updated = true
			time.Sleep(250 * time.Millisecond)
		}

		if updated {
			b, _ := json.Marshal(notifiedIDs)
			if err := guildstate.UpdateServerWatchNotifiedIDs(string(b), w.WatchType, w.GuildID); err != nil {
				log.Printf("server watch: failed to update notified IDs for %s/%s: %v", w.WatchType, w.GuildID, err)
			}
		}
	}
}

func buildColleggtibleAltText(egg *ei.EggIncCustomEgg, contract *ei.EggIncContract) string {
	if egg == nil {
		return ""
	}
	var sb strings.Builder
	dimName := egg.DimensionName
	if dimName == "" {
		dimName = ei.GetGameDimensionString(egg.Dimension)
	}
	fmt.Fprintf(&sb, "%s (%s %s, Value: %g)\n",
		egg.Name, strings.Join(egg.DimensionValueString, ", "), dimName, egg.Value)
	if contract != nil {
		fmt.Fprintf(&sb, "Contract: %s (%s), %d farmers\n",
			contract.Name, contract.ID, contract.MaxCoopSize)
	}

	overview := ei.GetColleggtiblesOverview(nil, "")
	for _, dim := range overview.Dimensions {
		if dim.Dimension == egg.Dimension {
			var eggParts []string
			for _, cEgg := range dim.Colleggtibles {
				eggParts = append(eggParts, fmt.Sprintf("%s %s", cEgg.Name, cEgg.MaxValueString))
			}
			fmt.Fprintf(&sb, "%s Combined Max: %s (%s)\n",
				dim.DimensionName, dim.MaxString, strings.Join(eggParts, ", "))
			break
		}
	}

	alt := strings.TrimSpace(sb.String())
	if len(alt) > 1024 {
		alt = alt[:1021] + "..."
	}
	return alt
}

func buildColleggtibleContractWatchMessage(c ei.EggIncContract, egg *ei.EggIncCustomEgg, includeLeggy bool, cache ...*watchImageCache) dc.Message {
	var imgCache *watchImageCache
	if len(cache) > 0 {
		imgCache = cache[0]
	}
	emojiMarkdown := ei.FindEggEmoji(egg.ID)
	estimateText := boost.GetContractEstimateString(c.ID, includeLeggy, false)
	msgText := fmt.Sprintf("🥚 **Colleggtible Contract Available:** %s **%s**\n\n%s",
		emojiMarkdown, egg.Name, estimateText)
	msg := dc.Message{
		Content:        msgText,
		SuppressEmbeds: true,
	}
	key := "eggcontract:" + egg.ID + ":" + serverContractKey(c)
	if imgBytes, imgErr := imgCache.getOrRender(key, func() ([]byte, error) {
		return boost.RenderColleggtibleAlertImage(egg, &c)
	}); imgErr == nil {
		msg.Files = []dc.File{{
			Name:        fmt.Sprintf("colleggtible_%s.png", egg.ID),
			Description: buildColleggtibleAltText(egg, &c),
			Reader:      bytes.NewReader(imgBytes),
		}}
	}
	return msg
}

func buildNewColleggtibleServerMessage(client dc.Client, channelID, eggID string, cache ...*watchImageCache) dc.Message {
	var imgCache *watchImageCache
	if len(cache) > 0 {
		imgCache = cache[0]
	}
	egg, ok := ei.CustomEggMap[eggID]
	if !ok || egg == nil {
		return dc.Message{
			Content: fmt.Sprintf("🆕 **NEW COLLEGGTIBLE DETECTED!** 🆕\n\nEgg ID: `%s`", eggID),
		}
	}

	emojiMarkdown := ei.FindEggEmoji(egg.ID)
	description := strings.Join(egg.DimensionValueString, ",") + " " + egg.DimensionName

	key := "egg:" + egg.ID
	if imgBytes, imgErr := imgCache.getOrRender(key, func() ([]byte, error) {
		return boost.RenderColleggtibleAlertImage(egg, nil)
	}); imgErr == nil {
		return dc.Message{
			Content: fmt.Sprintf("🆕 **NEW COLLEGGTIBLE DETECTED!** 🆕\n%s **%s**", emojiMarkdown, egg.Name),
			Files: []dc.File{{
				Name:        fmt.Sprintf("colleggtible_%s.png", egg.ID),
				Description: buildColleggtibleAltText(egg, nil),
				Reader:      bytes.NewReader(imgBytes),
			}},
		}
	}

	content := fmt.Sprintf("🆕 **NEW COLLEGGTIBLE DETECTED!** 🆕\n\n"+
		"**Name:** %s %s\n"+
		"**Description:** %s\n"+
		"**Value:** %g\n",
		emojiMarkdown, egg.Name, description, egg.Value)

	msg := dc.Message{
		Content: content,
	}
	if perms, err := client.UserChannelPermissions(config.DiscordAppID, channelID); err == nil && perms.EmbedLinks() && egg.IconURL != "" {
		msg.Embeds = []dc.Embed{{
			Title:       egg.Name,
			Description: description,
			Thumbnail:   egg.IconURL,
		}}
	}
	return msg
}
