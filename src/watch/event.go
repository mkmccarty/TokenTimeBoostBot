package watch

import (
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
)

// GetSlashEventCommand returns the slash command definition for /event.
func GetSlashEventCommand(cmd string) *dc.Command {
	return &dc.Command{
		Name:        cmd,
		Description: "Show the current Egg, Inc. event(s) for today.",
	}
}

// HandleEvent handles the /event command.
func HandleEvent(e *dc.CommandEvent) {
	_ = e.Defer(false)

	events := collectDisplayEvents(true)
	if len(events) == 0 {
		_ = e.Followup(dc.Message{Content: "No active events found."})
		return
	}

	msg := buildServerEventsMessage(events)
	_ = e.Followup(msg)
}
