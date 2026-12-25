package watch

import (
	"fmt"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

// GetSlashEventCommand returns the slash command definition for /event.
func GetSlashEventCommand(cmd string) *dc.Command {
	return &dc.Command{
		Name:        cmd,
		Description: "Show Egg, Inc. events for today, last occurrences, past history, or future forecasts.",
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
				Name:        "today",
				Description: "Show the current Egg, Inc. event(s) for today.",
			},
			dc.SubCommand{
				Name:        "last-occurrence",
				Description: "Display last event(s) and current event(s) information.",
				Options: []dc.Option{
					dc.BoolOption{
						Name:        "ultra",
						Description: "Show ultra event info. Default is false. [Sticky]",
						Required:    false,
					},
					dc.BoolOption{
						Name:        "private",
						Description: "Private reply, default is false. [Sticky]",
						Required:    false,
					},
				},
			},
			dc.SubCommand{
				Name:        "history",
				Description: "Look up past Egg, Inc. events (since 2020-01-01) or forecast a future date.",
				Options: []dc.Option{
					dc.StringOption{
						Name:        "date",
						Description: "YYYY-MM-DD, holiday + year, \"next 7 days\", \"next wed\", or \"help\".",
						Required:    false,
					},
					dc.BoolOption{
						Name:        "help",
						Description: "Show supported date formats, source data details, and forecast model notes.",
						Required:    false,
					},
				},
			},
		},
	}
}

// HandleEvent handles the /event command and its subcommands.
func HandleEvent(e *dc.CommandEvent) {
	sub, _ := e.Subcommand()
	switch sub {
	case "last-occurrence":
		handleEventLastOccurrence(e)
	case "history":
		handleEventHistory(e)
	case "today", "":
		handleEventToday(e)
	default:
		_ = e.Respond(dc.Message{
			Content:   "Unknown event subcommand.",
			Ephemeral: true,
		})
	}
}

func handleEventToday(e *dc.CommandEvent) {
	_ = e.Defer(false)

	events := collectDisplayEvents(true)
	if len(events) == 0 {
		_ = e.Followup(dc.Message{Content: "No active events found."})
		return
	}

	msg := buildServerEventsMessage(events)
	_ = e.Followup(msg)
}

func handleEventHistory(e *dc.CommandEvent) {
	showHelp, _ := e.OptBool("help")
	rawDate, _ := e.OptString("date")
	if showHelp || strings.TrimSpace(rawDate) == "" || strings.EqualFold(strings.TrimSpace(rawDate), "help") {
		_ = e.Respond(dc.Message{
			Content:   formatSupportedHolidaysHelp(),
			Ephemeral: true,
		})
		return
	}

	now := time.Now().UTC()
	currentEventDay := currentPacificEventDate(now)

	if startDate, days, relLabel, matched, relErr := parseRelativeForecastQuery(rawDate, currentEventDay); matched {
		if relErr != nil {
			_ = e.Respond(dc.Message{
				Content:   fmt.Sprintf("Could not parse forecast range %q: %v.", rawDate, relErr),
				Ephemeral: true,
			})
			return
		}
		_ = e.Defer(false)
		if days == 1 {
			forecast, err := ForecastEventDate(startDate, now)
			if err != nil {
				_ = e.Followup(dc.Message{Content: fmt.Sprintf("Could not generate forecast for **%s**: %v", relLabel, err)})
				return
			}
			_ = e.Followup(dc.Message{Content: formatForecastMessage(forecast, relLabel)})
			return
		}
		forecasts, err := ForecastEventRange(startDate, days, now)
		if err != nil {
			_ = e.Followup(dc.Message{Content: fmt.Sprintf("Could not generate forecast for **%s**: %v", relLabel, err)})
			return
		}
		_ = e.Followup(dc.Message{Content: formatForecastRangeMessage(forecasts, relLabel)})
		return
	}

	targetDate, label, err := parseEventHistoryDate(rawDate)
	if err != nil {
		_ = e.Respond(dc.Message{
			Content:   fmt.Sprintf("Could not parse date %q. Use `YYYY-MM-DD`, a holiday + year (e.g. `Egg Day 2026`), `next 7 days`, `next wed`, or `help:true`.", rawDate),
			Ephemeral: true,
		})
		return
	}

	earliestHistoryDate := time.Date(2020, time.January, 1, 0, 0, 0, 0, time.UTC)
	if targetDate.Before(earliestHistoryDate) {
		_ = e.Respond(dc.Message{
			Content:   fmt.Sprintf("Event history is only available starting from **2020-01-01** (requested **%s**).", label),
			Ephemeral: true,
		})
		return
	}

	if utcDayNumber(targetDate) > utcDayNumber(currentEventDay) {
		offset := utcDayNumber(targetDate) - utcDayNumber(currentEventDay)
		if offset > maxForecastHorizonDays {
			_ = e.Respond(dc.Message{
				Content:   fmt.Sprintf("Future event forecasts are limited to **%d days** ahead (requested **%s**, %d days ahead).", maxForecastHorizonDays, label, offset),
				Ephemeral: true,
			})
			return
		}

		_ = e.Defer(false)

		forecast, err := ForecastEventDate(targetDate, now)
		if err != nil {
			_ = e.Followup(dc.Message{Content: fmt.Sprintf("Could not generate forecast for **%s**: %v", label, err)})
			return
		}
		_ = e.Followup(dc.Message{
			Content: formatForecastMessage(forecast, label),
		})
		return
	}

	_ = e.Defer(false)

	events := collectHistoryEventsForDate(targetDate, true)
	if len(events) == 0 {
		_ = e.Followup(dc.Message{Content: fmt.Sprintf("No events found for **%s** in the event history (records start **2020-01-01**).", label)})
		return
	}

	msg := buildServerEventsMessageWithHeader(events, fmt.Sprintf("## Events for %s", label))
	_ = e.Followup(msg)
}

func handleEventLastOccurrence(e *dc.CommandEvent) {
	ultraIcon, _, _ := ei.GetBotEmoji("ultra")

	userID := e.UserID()

	privateReply := false

	ultra := false
	if opt, ok := e.OptBool("ultra"); ok {
		ultra = opt
		farmerstate.SetMiscSettingFlag(userID, "ultra", ultra)
	} else {
		ultra = farmerstate.GetMiscSettingFlag(userID, "ultra")
	}
	if opt, ok := e.OptBool("private"); ok {
		privateReply = opt
		farmerstate.SetMiscSettingFlag(userID, "event-private", privateReply)
	} else {
		privateReply = farmerstate.GetMiscSettingFlag(userID, "event-private")
	}

	_ = e.Defer(privateReply)

	var field []dc.EmbedField
	var events strings.Builder

	ei.EventMutex.Lock()
	localLastEvent := make([]ei.EggEvent, len(ei.LastEvent))
	copy(localLastEvent, ei.LastEvent)

	localEggIncEvents := make([]ei.EggEvent, len(ei.EggIncEvents))
	copy(localEggIncEvents, ei.EggIncEvents)
	ei.EventMutex.Unlock()

	events.WriteString("## Current Events:\n")
	for _, ev := range localEggIncEvents {
		ultraStr := ""
		if ev.Ultra {
			ultraStr = ultraIcon
			if !ultra {
				continue
			}
		}
		hours := ev.EndTime.Sub(ev.StartTime).Hours()
		if hours < 1.0 {
			mins := ev.EndTime.Sub(ev.StartTime).Minutes()
			fmt.Fprintf(&events, "%s%s for %.2dm ends <t:%d:R>\n", ultraStr, ev.Message, int(mins), ev.EndTime.Unix())
		} else {
			fmt.Fprintf(&events, "%s%s for %.2dh ends <t:%d:R>\n", ultraStr, ev.Message, int(hours), ev.EndTime.Unix())
		}
	}

	var prevEvents strings.Builder
	var ultraEvents strings.Builder

	for _, ev := range localLastEvent {
		ultraStr := ""
		if ev.Ultra {
			ultraStr = ultraIcon
			if !ultra {
				continue
			}
		}
		var str string
		hours := ev.EndTime.Sub(ev.StartTime).Hours()
		if hours < 1.0 {
			mins := ev.EndTime.Sub(ev.StartTime).Minutes()
			str = fmt.Sprintf("%s%s for %.2dm <t:%d:R>\n", ultraStr, ev.Message, int(mins), ev.StartTime.Unix())
		} else {
			str = fmt.Sprintf("%s%s for %.2dh <t:%d:R>\n", ultraStr, ev.Message, int(hours), ev.StartTime.Unix())
		}

		if ev.Ultra {
			ultraEvents.WriteString(str)
		} else {
			prevEvents.WriteString(str)
		}
	}

	field = append(field, dc.EmbedField{
		Name:   "Event History",
		Value:  prevEvents.String(),
		Inline: false,
	})

	if ultra {
		field = append(field, dc.EmbedField{
			Name:   "Ultra Event History",
			Value:  ultraEvents.String(),
			Inline: false,
		})
	}

	if len(config.EventsURL) > 0 {
		events.WriteString("[Event Calendar](")
		events.WriteString(config.EventsURL)
		events.WriteString(")")
	}

	_ = e.Followup(dc.Message{
		Content: events.String() + "\n\n",
		Embeds: []dc.Embed{{
			Color:  0x0055FF,
			Fields: field,
		}},
	})
}
