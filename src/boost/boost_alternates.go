package boost

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

const (
	BoostRoleSIAB   = "SiaB"
	BoostRoleMain   = "Main"
	BoostRoleHelper = "Helper"
	BoostRoleQuant  = "Quant"
)

// normalizeBoostRole canonicalizes a boost order role string, defaulting to Main.
func normalizeBoostRole(role string) string {
	switch strings.ToUpper(strings.TrimSpace(role)) {
	case "SIAB":
		return BoostRoleSIAB
	case "HELPER":
		return BoostRoleHelper
	case "QUANT":
		return BoostRoleQuant
	default:
		return BoostRoleMain
	}
}

// getBoosterRole returns the effective boost order role for a booster (SiaB, Main, Helper, or Quant).
func getBoosterRole(b *Booster) string {
	if b == nil {
		return BoostRoleMain
	}
	switch strings.ToUpper(strings.TrimSpace(b.BoostRole)) {
	case "SIAB":
		return BoostRoleSIAB
	case "HELPER":
		return BoostRoleHelper
	case "QUANT":
		return BoostRoleQuant
	case "MAIN":
		return BoostRoleMain
	}
	if b.IsHelper || b.IsAlt {
		return BoostRoleHelper
	}
	return BoostRoleMain
}

// applyBoosterRole updates a booster's role fields.
// When syncAlt is true (used by /boost-order-role), IsAlt is kept in sync with Helper status.
func applyBoosterRole(b *Booster, role string, syncAlt bool) {
	if b == nil {
		return
	}
	norm := normalizeBoostRole(role)
	switch norm {
	case BoostRoleSIAB:
		b.BoostRole = BoostRoleSIAB
		b.IsHelper = false
		if syncAlt {
			b.IsAlt = false
		}
	case BoostRoleHelper:
		b.BoostRole = BoostRoleHelper
		b.IsHelper = true
		if syncAlt {
			b.IsAlt = true
		}
	case BoostRoleQuant:
		b.BoostRole = BoostRoleQuant
		b.IsHelper = false
		if syncAlt {
			b.IsAlt = false
		}
	default:
		b.BoostRole = ""
		b.IsHelper = false
		if syncAlt {
			b.IsAlt = false
		}
	}
}

// GetSlashBoostOrderRoleCommand returns the definition of the /boost-order-role command.
func GetSlashBoostOrderRoleCommand(cmd string) *dc.Command {
	command := guildOnlyCommand(cmd, "Manage boost order roles (SiaB, Main, Helper, Quant) for farmers")
	command.Options = []dc.Option{
		dc.SubCommand{
			Name:        "set",
			Description: "Set boost order role for one or more farmers in this contract",
			Options: []dc.Option{
				dc.StringOption{
					Name:        "role",
					Description: "Role of farmer in boost order (SiaB, Main, Helper, or Quant)",
					Required:    true,
					Choices: []dc.Choice[string]{
						{Name: "SiaB", Value: BoostRoleSIAB},
						{Name: "Main", Value: BoostRoleMain},
						{Name: "Helper", Value: BoostRoleHelper},
						{Name: "Quant", Value: BoostRoleQuant},
					},
				},
				dc.StringOption{
					Name:        "farmers",
					Description: "List, mentions, or boost numbers of farmers (leave blank for yourself)",
					Required:    false,
				},
				dc.BoolOption{
					Name:        "sticky",
					Description: "Make role setting sticky for future contract joins",
					Required:    false,
				},
			},
		},
		dc.SubCommand{
			Name:        "clear",
			Description: "Reset boost order role to Main for one or more farmers, or 'all'",
			Options: []dc.Option{
				dc.StringOption{
					Name:        "farmers",
					Description: "Farmers to reset to Main, 'all', or leave blank for yourself and alts",
					Required:    false,
				},
				dc.BoolOption{
					Name:        "sticky",
					Description: "Remove sticky role setting for future contract joins",
					Required:    false,
				},
			},
		},
		dc.SubCommand{
			Name:        "list",
			Description: "List current boost order roles in this contract",
		},
	}
	return &command
}

// canManageBooster returns true if callerID is authorized to manage targetID's boost order role.
func canManageBooster(client dc.Client, contract *Contract, callerID string, targetID string) bool {
	if creatorOfContract(client, contract, callerID) {
		return true
	}
	if callerID == targetID {
		return true
	}
	if _, members := contractLinkedGroup(contract, callerID); slices.Contains(members, targetID) {
		return true
	}
	if b := contract.Boosters[targetID]; b != nil && b.AltController == callerID {
		return true
	}
	return false
}

// HandleBoostOrderRoleCommand handles the /boost-order-role command.
func HandleBoostOrderRoleCommand(client dc.Client, e *dc.CommandEvent) {
	_ = e.Defer(true)
	reply := func(content string) {
		_ = e.Followup(dc.Message{
			Content:   content,
			Ephemeral: true,
		})
	}

	if e.GuildID() == "" {
		reply("This command can only be run in a server.")
		return
	}

	contract := FindContract(e.ChannelID())
	if contract == nil {
		reply("Contract not found in this channel.")
		return
	}

	userID := e.UserID()
	isCoord := creatorOfContract(client, contract, userID)

	subcommand := ""
	if path := e.SubcommandPath(); len(path) > 0 {
		subcommand = path[0]
	}

	switch subcommand {
	case "set":
		farmersInput, _ := e.OptString("farmers")
		farmersInput = strings.TrimSpace(farmersInput)
		sticky, _ := e.OptBool("sticky")
		roleOpt, _ := e.OptString("role")
		role := normalizeBoostRole(roleOpt)

		var matchedIDs []string
		var notFound []string

		if farmersInput == "" {
			if contract.Boosters[userID] != nil {
				matchedIDs = []string{userID}
			} else {
				if isCoord {
					reply("Please specify one or more farmers to set a role for.")
				} else {
					reply("You are not in this contract.")
				}
				return
			}
		} else {
			matchedIDs, notFound = parseContractFarmerList(contract, farmersInput)
		}

		if len(matchedIDs) == 0 && len(notFound) > 0 {
			reply(fmt.Sprintf("Could not find the following farmers in this contract: %s", strings.Join(notFound, ", ")))
			return
		}

		if len(matchedIDs) == 0 {
			reply("No farmers specified to set a role for.")
			return
		}

		if !isCoord {
			for _, targetID := range matchedIDs {
				if !canManageBooster(client, contract, userID, targetID) {
					reply("Only contract coordinators or channel admins can manage boost order roles for other farmers.")
					return
				}
			}
		}

		contract.mutex.Lock()
		var assignedNames []string
		for _, uID := range matchedIDs {
			if b := contract.Boosters[uID]; b != nil {
				applyBoosterRole(b, role, true)
				name := b.Nick
				if name == "" {
					name = b.Name
				}
				if name == "" {
					name = uID
				}
				assignedNames = append(assignedNames, name)
			}
		}
		contract.mutex.Unlock()

		reorderBoosters(contract)
		saveData(contract.ContractHash)
		refreshBoostListMessage(client, contract, false)

		if sticky {
			for _, uID := range matchedIDs {
				farmerstate.SetOrderRole(uID, role)
			}
		}

		var msg string
		switch role {
		case BoostRoleSIAB:
			msg = fmt.Sprintf("✅ Designated as **SiaB** for boost ordering: **%s**", strings.Join(assignedNames, ", "))
			if sticky {
				msg += "\n-# Saved as sticky SiaB for future contracts."
			}
		case BoostRoleHelper:
			if len(assignedNames) == 1 {
				msg = fmt.Sprintf("✅ Designated as **Helper** for boost ordering: **%s**", assignedNames[0])
			} else {
				msg = fmt.Sprintf("✅ Designated as **Helpers** for boost ordering: **%s**", strings.Join(assignedNames, ", "))
			}
			if sticky {
				msg += "\n-# Saved as sticky Helper for future contracts."
			}
		case BoostRoleQuant:
			msg = fmt.Sprintf("✅ Designated as **Quant** for boost ordering: **%s**", strings.Join(assignedNames, ", "))
			if sticky {
				msg += "\n-# Saved as sticky Quant for future contracts."
			}
		default:
			msg = fmt.Sprintf("✅ Designated as **Main** for boost ordering: **%s**", strings.Join(assignedNames, ", "))
			if sticky {
				msg += "\n-# Removed sticky role setting for future contracts."
			}
		}
		if len(notFound) > 0 {
			msg += fmt.Sprintf("\n-# Not found in contract: %s", strings.Join(notFound, ", "))
		}
		reply(msg)

	case "clear":
		farmersInput, _ := e.OptString("farmers")
		sticky, _ := e.OptBool("sticky")
		trimmed := strings.TrimSpace(strings.ToLower(farmersInput))

		var matchedIDs []string
		var notFound []string
		isAll := false

		switch trimmed {
		case "":
			if contract.Boosters[userID] != nil {
				_, matchedIDs = contractLinkedGroup(contract, userID)
				for altID, b := range contract.Boosters {
					if b != nil && b.AltController == userID && !slices.Contains(matchedIDs, altID) {
						matchedIDs = append(matchedIDs, altID)
					}
				}
			} else {
				if isCoord {
					reply("Please specify one or more farmers to reset to Main, or 'all'.")
				} else {
					reply("You are not in this contract.")
				}
				return
			}
		case "all":
			if !isCoord {
				reply("Only contract coordinators or channel admins can clear all boost order roles.")
				return
			}
			isAll = true
		default:
			matchedIDs, notFound = parseContractFarmerList(contract, farmersInput)
			if len(matchedIDs) == 0 && len(notFound) > 0 {
				reply(fmt.Sprintf("Could not find the following farmers in this contract: %s", strings.Join(notFound, ", ")))
				return
			}
			if len(matchedIDs) == 0 {
				reply("No matching farmers found in this contract to clear.")
				return
			}
			if !isCoord {
				for _, targetID := range matchedIDs {
					if !canManageBooster(client, contract, userID, targetID) {
						reply("Only contract coordinators or channel admins can manage boost order roles for other farmers.")
						return
					}
				}
			}
		}

		contract.mutex.Lock()
		var clearedNames []string
		var clearedIDs []string
		if isAll {
			for uID, b := range contract.Boosters {
				if getBoosterRole(b) != BoostRoleMain {
					applyBoosterRole(b, BoostRoleMain, true)
					name := b.Nick
					if name == "" {
						name = b.Name
					}
					if name == "" {
						name = b.UserID
					}
					clearedNames = append(clearedNames, name)
					clearedIDs = append(clearedIDs, uID)
				}
			}
		} else {
			for _, uID := range matchedIDs {
				if b := contract.Boosters[uID]; b != nil {
					if getBoosterRole(b) != BoostRoleMain {
						applyBoosterRole(b, BoostRoleMain, true)
						name := b.Nick
						if name == "" {
							name = b.Name
						}
						if name == "" {
							name = uID
						}
						clearedNames = append(clearedNames, name)
						clearedIDs = append(clearedIDs, uID)
					}
				}
			}
		}
		contract.mutex.Unlock()

		if sticky {
			for _, uID := range clearedIDs {
				farmerstate.SetOrderRole(uID, BoostRoleMain)
			}
		}

		if len(clearedNames) == 0 {
			if sticky && len(matchedIDs) > 0 {
				clearedSticky := false
				for _, uID := range matchedIDs {
					if farmerstate.GetOrderRole(uID) != "" {
						farmerstate.SetOrderRole(uID, BoostRoleMain)
						clearedSticky = true
					}
				}
				if clearedSticky {
					reply("Removed sticky role setting for future contracts.")
					return
				}
			}
			if trimmed == "" {
				if len(matchedIDs) > 1 {
					reply("Neither you nor your linked alts currently have a non-Main role.")
				} else {
					reply("You currently have the default Main role.")
				}
			} else {
				reply("No matching non-Main roles to clear.")
			}
			return
		}

		reorderBoosters(contract)
		saveData(contract.ContractHash)
		refreshBoostListMessage(client, contract, false)

		msg := fmt.Sprintf("Reset boost order role to **Main** for: **%s**", strings.Join(clearedNames, ", "))
		if sticky {
			msg += "\n-# Removed sticky role setting for future contracts."
		}
		if len(notFound) > 0 {
			msg += fmt.Sprintf("\n-# Not found in contract: %s", strings.Join(notFound, ", "))
		}
		reply(msg)

	case "list":
		contract.mutex.Lock()
		var siabs []string
		var mains []string
		var helpers []string
		var quants []string
		for _, uID := range contract.Order {
			b := contract.Boosters[uID]
			if b == nil {
				continue
			}
			name := b.Nick
			if name == "" {
				name = b.Name
			}
			if name == "" {
				name = uID
			}
			switch getBoosterRole(b) {
			case BoostRoleSIAB:
				siabs = append(siabs, name)
			case BoostRoleHelper:
				helpers = append(helpers, name)
			case BoostRoleQuant:
				quants = append(quants, name)
			default:
				mains = append(mains, name)
			}
		}
		contract.mutex.Unlock()

		var sb strings.Builder
		sb.WriteString("## 🧑‍🌾 Contract Boost Order Roles\n")
		if len(siabs) > 0 {
			fmt.Fprintf(&sb, "**SiaB (%d):** %s\n", len(siabs), strings.Join(siabs, ", "))
		} else {
			sb.WriteString("**SiaB (0):** None designated\n")
		}
		if len(mains) > 0 {
			fmt.Fprintf(&sb, "**Main (%d):** %s\n", len(mains), strings.Join(mains, ", "))
		}
		if len(helpers) > 0 {
			fmt.Fprintf(&sb, "**Helpers (%d):** %s\n", len(helpers), strings.Join(helpers, ", "))
		} else {
			sb.WriteString("**Helpers (0):** None designated\n")
		}
		if len(quants) > 0 {
			fmt.Fprintf(&sb, "**Quant (%d):** %s\n", len(quants), strings.Join(quants, ", "))
		} else {
			sb.WriteString("**Quant (0):** None designated\n")
		}

		reply(sb.String())
	default:
		reply("Unknown subcommand. Use `set`, `clear`, or `list`.")
	}
}

func matchSingleContractFarmer(contract *Contract, token string) string {
	t := strings.TrimSpace(token)
	if t == "" || contract == nil {
		return ""
	}

	// Check for a single mention (don't partially match strings containing multiple mentions)
	if strings.HasPrefix(t, "<@") && strings.HasSuffix(t, ">") && !strings.ContainsAny(t, " \t") && strings.Count(t, "<@") == 1 {
		if mentionID, isMention := parseMentionUserID(t); isMention {
			if contract.Boosters[mentionID] != nil {
				return mentionID
			}
		}
		rawID := strings.TrimPrefix(strings.TrimSuffix(t, ">"), "<@")
		rawID = strings.TrimPrefix(rawID, "!")
		if contract.Boosters[rawID] != nil {
			return rawID
		}
	}

	cleanToken := strings.TrimPrefix(t, "@")

	// Check direct UserID
	if contract.Boosters[cleanToken] != nil {
		return cleanToken
	}

	// Search by Nick / Name / UserName / GlobalName (case-insensitive)
	tLower := strings.ToLower(cleanToken)
	for uID, b := range contract.Boosters {
		if strings.EqualFold(b.Nick, tLower) ||
			strings.EqualFold(b.Name, tLower) ||
			strings.EqualFold(b.UserName, tLower) ||
			strings.EqualFold(b.GlobalName, tLower) {
			return uID
		}
	}

	// If still not found and token is a number, check if it matches a boost list position (1-100)
	if num, err := strconv.Atoi(cleanToken); err == nil {
		if num >= 1 && num <= len(contract.Order) && num <= 100 {
			posID := contract.Order[num-1]
			if contract.Boosters[posID] != nil {
				return posID
			}
		}
	}

	return ""
}

func maxContractBoosterWords(contract *Contract) int {
	maxWords := 1
	for uID, b := range contract.Boosters {
		if b == nil {
			continue
		}
		for _, candidate := range []string{uID, b.Nick, b.Name, b.UserName, b.GlobalName} {
			if n := len(strings.Fields(candidate)); n > maxWords {
				maxWords = n
			}
		}
	}
	return maxWords
}

// parseContractFarmerList extracts userIDs in the contract matching the input string.
// Farmers are primarily separated by commas (as well as semicolons, newlines, or tabs).
// If the input (or a segment) consists solely of mentions, mentions are split regardless
// of separators. When commas are omitted, non-mentions are matched case-insensitively
// against the known boosters on the contract (preferring longest multi-word matches).
func parseContractFarmerList(contract *Contract, input string) ([]string, []string) {
	if contract == nil {
		return nil, nil
	}

	var matchedIDs []string
	var notFound []string

	recordMatch := func(foundID, raw string) {
		if foundID != "" {
			if !slices.Contains(matchedIDs, foundID) {
				matchedIDs = append(matchedIDs, foundID)
			}
		} else {
			notFound = append(notFound, raw)
		}
	}

	if mentions, ok := extractAllMentionsOnly(input); ok {
		for _, m := range mentions {
			recordMatch(matchSingleContractFarmer(contract, m), m)
		}
		return matchedIDs, notFound
	}

	// First split by comma, semicolon, newline, tab (preserving spaces so multi-word nicks match first)
	chunks := strings.FieldsFunc(input, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == '\t'
	})

	maxWords := 0

	for _, chunk := range chunks {
		t := strings.TrimSpace(chunk)
		if t == "" {
			continue
		}

		if mentions, ok := extractAllMentionsOnly(t); ok {
			for _, m := range mentions {
				recordMatch(matchSingleContractFarmer(contract, m), m)
			}
			continue
		}

		if foundID := matchSingleContractFarmer(contract, t); foundID != "" {
			recordMatch(foundID, t)
			continue
		}

		// If commas are missing in this chunk, separate any embedded mentions and
		// greedily match known contract boosters (case-insensitively, longest match first).
		expanded := userMentionRegex.ReplaceAllString(normalizeMentionSyntax(t), " $0 ")
		words := strings.Fields(expanded)
		if len(words) <= 1 {
			recordMatch("", t)
			continue
		}

		if maxWords == 0 {
			maxWords = maxContractBoosterWords(contract)
		}

		var unknownWords []string
		flushUnknown := func() {
			if len(unknownWords) > 0 {
				notFound = append(notFound, strings.Join(unknownWords, " "))
				unknownWords = nil
			}
		}

		for i := 0; i < len(words); {
			if _, isMention := extractAllMentionsOnly(words[i]); isMention {
				flushUnknown()
				recordMatch(matchSingleContractFarmer(contract, words[i]), words[i])
				i++
				continue
			}

			matched := false
			limit := min(len(words), i+maxWords)
			for j := limit; j > i; j-- {
				candidate := strings.Join(words[i:j], " ")
				if foundID := matchSingleContractFarmer(contract, candidate); foundID != "" {
					flushUnknown()
					recordMatch(foundID, candidate)
					i = j
					matched = true
					break
				}
			}
			if !matched {
				unknownWords = append(unknownWords, words[i])
				i++
			}
		}
		flushUnknown()
	}

	return matchedIDs, notFound
}
