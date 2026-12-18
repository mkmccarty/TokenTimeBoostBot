package boost

import (
	"fmt"
	"strings"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
)

const adminContractFinishPrefix = "admin_contract_finish"

// SlashAdminContractFinishCommand returns the /admin-contract-finish command definition.
func SlashAdminContractFinishCommand(cmd string) *dc.Command {
	command := guildOnlyCommand(cmd, "Mark the contract in this channel as finished")
	return &command
}

// HandleAdminContractFinishCommand handles the /admin-contract-finish slash command.
func HandleAdminContractFinishCommand(client dc.Client, e *dc.CommandEvent) {
	if !isAdminCommandCaller(client, e) {
		_ = e.Respond(dc.Message{
			Content:   "You are not authorized to use this command.",
			Ephemeral: true,
		})
		return
	}

	contract := FindContract(e.ChannelID())
	if contract == nil {
		_ = e.Respond(dc.Message{
			Content:   "No active contract found in this channel.",
			Ephemeral: true,
		})
		return
	}

	description := fmt.Sprintf(
		"Are you sure you want to mark **%s** (`%s`) as finished?\n\n"+
			"This will:\n"+
			"• Clear the boost list message reference so it is not deleted\n"+
			"• Remove the contract from active tracking in this channel",
		contract.Name,
		contract.CoopID,
	)

	_ = e.Respond(dc.Message{
		Ephemeral: true,
		Components: []dc.LayoutComponent{
			dc.TextDisplay{Content: description},
			dc.ActionRow{
				Components: []dc.InteractiveComponent{
					dc.Button{
						CustomID: fmt.Sprintf("%s#confirm#%s", adminContractFinishPrefix, contract.ContractHash),
						Label:    "Confirm Finish",
						Style:    dc.ButtonDanger,
					},
					dc.Button{
						CustomID: fmt.Sprintf("%s#cancel", adminContractFinishPrefix),
						Label:    "Cancel",
						Style:    dc.ButtonSecondary,
					},
				},
			},
		},
	})
}

// HandleAdminContractFinishButton handles confirm/cancel button clicks for /admin-contract-finish.
func HandleAdminContractFinishButton(client dc.Client, e *dc.ComponentEvent) {
	if !isAdminCommandCaller(client, e) {
		_ = e.Respond(dc.Message{
			Content:   "You are not authorized to use this button.",
			Ephemeral: true,
		})
		return
	}

	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 2 {
		_ = e.Respond(dc.Message{Content: "Invalid action.", Ephemeral: true})
		return
	}

	updateMessage := func(content string) {
		_ = e.Update(dc.Message{
			Ephemeral: true,
			Components: []dc.LayoutComponent{
				dc.TextDisplay{Content: content},
			},
		})
	}

	switch parts[1] {
	case "cancel":
		updateMessage("Contract finish cancelled.")
	case "confirm":
		contract := FindContract(e.ChannelID())
		if contract == nil && len(parts) >= 3 && parts[2] != "" {
			contract = FindContractByHash(parts[2])
		}
		if contract == nil {
			updateMessage("No active contract found in this channel.")
			return
		}

		name := contract.Name
		coopID := contract.CoopID
		FinishContract(client, contract)
		updateMessage(fmt.Sprintf("Contract **%s** (`%s`) has been marked as finished.", name, coopID))
	default:
		_ = e.Respond(dc.Message{Content: "Invalid action.", Ephemeral: true})
	}
}
