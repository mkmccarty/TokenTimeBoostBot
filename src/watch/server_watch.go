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
			Description: "Subscribe a channel to colleggtible notifications.",
			Options: []dc.Option{
				dc.ChannelOption{
					Name:         "channel",
					Description:  "Channel to post colleggtible notifications.",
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
			if _, sendErr := client.SendMessage(w.ChannelID, dc.Message{
				Content:        estimateText,
				SuppressEmbeds: true,
			}); sendErr != nil {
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
			ev := pickRandomEvent(opts.IncludeUltra)
			msgText := formatServerEventMessage(ev)
			if _, sendErr := client.SendMessage(w.ChannelID, dc.Message{
				Content:        msgText,
				SuppressEmbeds: true,
			}); sendErr != nil {
				fmt.Fprintf(&results, "- **events** (<#%s>): failed to send (`%v`).\n", w.ChannelID, sendErr)
				continue
			}
			fmt.Fprintf(&results, "- **events** -> <#%s> (event `%s`)\n", w.ChannelID, ev.EventType)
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

func pickRandomEvent(includeUltra bool) ei.EggEvent {
	ei.EventMutex.Lock()
	var candidates []ei.EggEvent
	for _, ev := range ei.EggIncEvents {
		if ev.ID != "" && (includeUltra || !ev.Ultra) {
			candidates = append(candidates, ev)
		}
	}
	ei.EventMutex.Unlock()

	if len(candidates) > 0 {
		return candidates[rand.IntN(len(candidates))]
	}

	now := time.Now()
	eventType := watchedEventTypes[rand.IntN(len(watchedEventTypes))]
	return ei.EggEvent{
		ID:         "sample-event",
		EventType:  eventType,
		Message:    getEventName(eventType),
		Multiplier: 2.0,
		Ultra:      false,
		StartTime:  now,
		EndTime:    now.Add(24 * time.Hour),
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

func formatServerEventMessage(ev ei.EggEvent) string {
	ultraStr := "No (Common)"
	if ev.Ultra {
		ultraStr = "Yes (Ultra)"
	}
	return fmt.Sprintf("**Event Type:** `%s`\n"+
		"**Description:** %s\n"+
		"**Multiplier:** %.2fx\n"+
		"**Ultra:** %s\n"+
		"**Starts:** <t:%d:F> (<t:%d:R>)\n"+
		"**Ends:** <t:%d:F> (<t:%d:R>)\n",
		ev.EventType, ev.Message, ev.Multiplier, ultraStr,
		ev.StartTime.Unix(), ev.StartTime.Unix(),
		ev.EndTime.Unix(), ev.EndTime.Unix())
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
		for _, c := range ei.EggIncContracts {
			if c.Predicted || c.ID == "first-contract" {
				continue
			}
			if _, ok := ei.CustomEggMap[c.EggName]; ok {
				ids = append(ids, "contract:"+serverContractKey(c))
			}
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

// checkServerWatches evaluates all configured server watches and posts notifications to their channels.
func checkServerWatches(client dc.Client, newEggs map[string]bool) {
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
				if _, sendErr := client.SendMessage(w.ChannelID, dc.Message{
					Content:        estimateText,
					SuppressEmbeds: true,
				}); sendErr != nil {
					log.Printf("server watch: failed to send contract %s to guild %s channel %s: %v", c.ID, w.GuildID, w.ChannelID, sendErr)
					continue
				}
				notifiedIDs = appendNotifiedID(notifiedIDs, seen, key)
				updated = true
				time.Sleep(250 * time.Millisecond)
			}

		case ServerWatchTypeColleggtibles:
			// 1. Newly detected custom eggs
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
				msg := buildNewColleggtibleServerMessage(client, w.ChannelID, eggID)
				if _, sendErr := client.SendMessage(w.ChannelID, msg); sendErr != nil {
					log.Printf("server watch: failed to send new colleggtible %s to guild %s channel %s: %v", eggID, w.GuildID, w.ChannelID, sendErr)
					continue
				}
				notifiedIDs = appendNotifiedID(notifiedIDs, seen, key)
				updated = true
				time.Sleep(250 * time.Millisecond)
			}

			// 2. Active contracts offering a custom egg
			for _, c := range ei.EggIncContracts {
				if c.Predicted || c.ID == "first-contract" {
					continue
				}
				egg, ok := ei.CustomEggMap[c.EggName]
				if !ok || egg == nil {
					continue
				}
				key := "contract:" + serverContractKey(c)
				if seen[key] {
					continue
				}

				emojiMarkdown := ei.FindEggEmoji(egg.ID)
				estimateText := boost.GetContractEstimateString(c.ID, false, false)
				msgText := fmt.Sprintf("🥚 **Colleggtible Contract Available:** %s **%s**\n\n%s",
					emojiMarkdown, egg.Name, estimateText)
				msg := dc.Message{
					Content:        msgText,
					SuppressEmbeds: true,
				}
				if imgBytes, imgErr := boost.RenderColleggtibleAlertImage(egg, &c); imgErr == nil {
					msg.Files = []dc.File{{
						Name:   fmt.Sprintf("colleggtible_%s.png", egg.ID),
						Reader: bytes.NewReader(imgBytes),
					}}
				}
				if _, sendErr := client.SendMessage(w.ChannelID, msg); sendErr != nil {
					log.Printf("server watch: failed to send colleggtible contract %s to guild %s channel %s: %v", c.ID, w.GuildID, w.ChannelID, sendErr)
					continue
				}
				notifiedIDs = appendNotifiedID(notifiedIDs, seen, key)
				updated = true
				time.Sleep(250 * time.Millisecond)
			}

		case ServerWatchTypeEvents:
			for _, ev := range activeEvents {
				if ev.ID == "" {
					continue
				}
				if !opts.IncludeUltra && ev.Ultra {
					continue
				}
				if seen[ev.ID] {
					continue
				}

				msgText := formatServerEventMessage(ev)

				if _, sendErr := client.SendMessage(w.ChannelID, dc.Message{
					Content:        msgText,
					SuppressEmbeds: true,
				}); sendErr != nil {
					log.Printf("server watch: failed to send event %s to guild %s channel %s: %v", ev.ID, w.GuildID, w.ChannelID, sendErr)
					continue
				}
				notifiedIDs = appendNotifiedID(notifiedIDs, seen, ev.ID)
				updated = true
				time.Sleep(250 * time.Millisecond)
			}
		}

		if updated {
			b, _ := json.Marshal(notifiedIDs)
			if err := guildstate.UpdateServerWatchNotifiedIDs(string(b), w.WatchType, w.GuildID); err != nil {
				log.Printf("server watch: failed to update notified IDs for %s/%s: %v", w.WatchType, w.GuildID, err)
			}
		}
	}
}

func buildNewColleggtibleServerMessage(client dc.Client, channelID, eggID string) dc.Message {
	egg, ok := ei.CustomEggMap[eggID]
	if !ok || egg == nil {
		return dc.Message{
			Content: fmt.Sprintf("🆕 **NEW COLLEGGTIBLE DETECTED!** 🆕\n\nEgg ID: `%s`", eggID),
		}
	}

	emojiMarkdown := ei.FindEggEmoji(egg.ID)
	description := strings.Join(egg.DimensionValueString, ",") + " " + egg.DimensionName

	if imgBytes, imgErr := boost.RenderColleggtibleAlertImage(egg, nil); imgErr == nil {
		return dc.Message{
			Content: fmt.Sprintf("🆕 **NEW COLLEGGTIBLE DETECTED!** 🆕\n%s **%s**", emojiMarkdown, egg.Name),
			Files: []dc.File{{
				Name:   fmt.Sprintf("colleggtible_%s.png", egg.ID),
				Reader: bytes.NewReader(imgBytes),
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
