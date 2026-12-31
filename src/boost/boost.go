package boost

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"

	"github.com/divan/num2words"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
)

// UnmarshalJSON handles backward compatibility for CRMessageIDs
// which used to be stored as an array but is now a map[string]string
func (c *Contract) UnmarshalJSON(data []byte) error {
	type Alias Contract
	aux := &struct {
		CRMessageIDs  interface{} `json:"CRMessageIDs"`
		BoostPosition *int        `json:"BoostPosition"`
		*Alias
	}{
		Alias: (*Alias)(c),
	}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	// Handle CRMessageIDs backward compatibility
	if aux.CRMessageIDs != nil {
		switch v := aux.CRMessageIDs.(type) {
		case map[string]interface{}:
			// Already a map, convert to map[string]string
			c.CRMessageIDs = make(map[string]string)
			for k, val := range v {
				if str, ok := val.(string); ok {
					c.CRMessageIDs[k] = str
				}
			}
		case []interface{}:
			// Old array format; leave initialization to the common handler below
		}
	}

	// Ensure CRMessageIDs is always initialized
	if c.CRMessageIDs == nil {
		c.CRMessageIDs = make(map[string]string)
	}

	if c.PredictionSignup || len(c.PredictionsList) > 0 || len(c.PredictionInfo) > 0 {
		c.WasPredictedContract = true
	}

	// Backward compatibility: hydrate current booster from legacy position.
	c.syncCurrentBoosterFromLegacyPosition(aux.BoostPosition)
	return nil
}

// IsOrWasPrediction returns true if the contract is currently a prediction contract
// or was created as a prediction contract.
func (c *Contract) IsOrWasPrediction() bool {
	if c == nil {
		return false
	}
	return c.PredictionSignup || c.WasPredictedContract || len(c.PredictionsList) > 0 || len(c.PredictionInfo) > 0
}

// currentBoosterID returns the current booster ID without mutating state.
// It is a pure accessor safe to call without holding mutex.
func (c *Contract) currentBoosterID() string {
	if c == nil {
		return ""
	}
	if c.CurrentBoosterUserID != "" {
		if _, ok := c.Boosters[c.CurrentBoosterUserID]; ok {
			return c.CurrentBoosterUserID
		}
	}
	return ""
}

func (c *Contract) currentBooster() *Booster {
	id := c.currentBoosterID()
	if id == "" {
		return nil
	}
	return c.Boosters[id]
}

func (c *Contract) currentBoosterOrderIndex() int {
	id := c.currentBoosterID()
	if id == "" {
		return -1
	}
	return slices.Index(c.Order, id)
}

func (c *Contract) setCurrentBoosterByUserID(userID string) {
	c.CurrentBoosterUserID = userID
	if userID == "" {
		return
	}
	idx := slices.Index(c.Order, userID)
	if idx >= 0 {
		c.BoostPosition = idx
	}
}

// setCurrentBoosterByUserIDWithStart sets the active booster and updates
// that booster's StartTime only when the active booster actually changes.
func (c *Contract) setCurrentBoosterByUserIDWithStart(userID string) {
	previousID := c.currentBoosterID()
	c.setCurrentBoosterByUserID(userID)
	currentID := c.currentBoosterID()
	if currentID == "" || currentID == previousID {
		return
	}
	if booster := c.Boosters[currentID]; booster != nil {
		booster.StartTime = time.Now()
	}
}

func (c *Contract) setCurrentBoosterByIndex(idx int) {
	c.BoostPosition = idx
	if idx >= 0 && idx < len(c.Order) {
		c.CurrentBoosterUserID = c.Order[idx]
		return
	}
	c.CurrentBoosterUserID = ""
}

func (c *Contract) clearCurrentBooster() {
	c.CurrentBoosterUserID = ""
}

func (c *Contract) syncCurrentBoosterFromLegacyPosition(legacyPosition *int) {
	if c.CurrentBoosterUserID != "" {
		if _, ok := c.Boosters[c.CurrentBoosterUserID]; ok {
			c.BoostPosition = slices.Index(c.Order, c.CurrentBoosterUserID)
			return
		}
		c.CurrentBoosterUserID = ""
	}

	if legacyPosition == nil {
		return
	}
	if *legacyPosition >= 0 && *legacyPosition < len(c.Order) {
		id := c.Order[*legacyPosition]
		if _, ok := c.Boosters[id]; ok {
			c.CurrentBoosterUserID = id
			c.BoostPosition = *legacyPosition
			return
		}
	}

	nextID := findNextBoosterID(c)
	if nextID == "" {
		return
	}
	c.setCurrentBoosterByUserID(nextID)
}

// enforceOnlyOneTokenTimeBooster ensures only the current booster has BoostStateTokenTime.
// If current booster has priority and others with TokenTime state are set to Unboosted.
// Called after boost order changes to maintain invariant.
func (c *Contract) enforceOnlyOneTokenTimeBooster() {
	currentID := c.currentBoosterID()

	for userID, booster := range c.Boosters {
		if booster == nil {
			continue
		}

		if userID == currentID {
			// Current booster gets priority - ensure it has TokenTime if not already boosted
			if booster.BoostState != BoostStateBoosted {
				booster.BoostState = BoostStateTokenTime
			}
		} else if booster.BoostState == BoostStateTokenTime {
			// Other boosters should not have TokenTime state - clear them
			booster.BoostState = BoostStateUnboosted
		}
	}
}

var (
	// Contracts is a map of contracts and is saved to disk
	Contracts map[string]*Contract
	// ContractsMutex is used to synchronize access to the Contracts map
	ContractsMutex sync.RWMutex
)

func init() {
	Contracts = make(map[string]*Contract)

	var c, err = loadData()
	if err == nil {
		Contracts = c
	}
}

func changeContractState(contract *Contract, newstate int) {
	if contract.State == ContractStateSignup && newstate != ContractStateSignup && contract.CoopID != "" {
		for _, creatorID := range contract.CreatorID {
			farmerstate.AddRecentCoopID(creatorID, contract.CoopID)
		}
	}
	contract.State = newstate

	// Set the banker to a common sink variable
	// This will avoid adding this logic in multiple places
	switch contract.State {
	case ContractStateBanker:
		contract.TimeBoosting = time.Now()
		contract.Banker.CurrentBanker = contract.Banker.BoostingSinkUserID
	case ContractStateWaiting:
		if contract.Style&ContractFlagBanker != 0 {
			contract.Banker.CurrentBanker = contract.Banker.BoostingSinkUserID
		} else {
			contract.Banker.CurrentBanker = contract.Banker.PostSinkUserID
		}
	case ContractStateCompleted:
		contract.Banker.CurrentBanker = contract.Banker.PostSinkUserID
	default:
		contract.Banker.CurrentBanker = ""
	}

	if !isAwayWatchBoostingState(contract.State) {
		stopAwayWatch(contract.ContractHash)
	}
}

// DeleteContract will delete the contract
func DeleteContract(client dc.Client, guildID string, channelID string) (string, error) {
	var contract = FindContract(channelID)
	if contract == nil {
		return "", errors.New(errorNoContract)
	}

	var coopHash = contract.ContractHash
	var coopName = contract.ContractID + "/" + contract.CoopID

	for _, el := range contract.Location {
		if client != nil {
			_ = client.DeleteMessage(el.ChannelID, el.ListMsgID)
			_ = client.DeleteMessage(el.ChannelID, el.ReactionID)

			if el.RoleManagedByBot || IsRoleCreatedByBot(el.GuildContractRole.Name) {
				err := client.DeleteGuildRole(el.GuildID, el.GuildContractRole.ID)
				if err != nil {
					log.Printf("Failed to delete role %s: %v", el.GuildContractRole.Name, err)
				}
			}
		}
	}
	contract.State = ContractStateArchive
	contract.mutex.Lock()
	if contract.renameTimer != nil {
		contract.renameTimer.Stop()
		contract.renameTimer = nil
	}
	contract.mutex.Unlock()
	saveData(contract.ContractHash)
	ei.ClearCoopStatusCache(contract.ContractID, contract.CoopID)
	ContractsMutex.Lock()
	stopAwayWatch(coopHash)
	delete(Contracts, coopHash)
	ContractsMutex.Unlock()

	return coopName, nil
}

// FindEggEmoji will find the token emoji for the given guild
func FindEggEmoji(eggOrig string) string {
	// remove _ from egg
	//egg := strings.Replace(eggOrig, "_", "", -1)
	//egg = strings.Replace(egg, "-", "", -1) // carbon fibre egg

	var e = ei.FindEggEmoji(strings.ToUpper(eggOrig))
	if e != "" {
		return e
	}

	e = ei.FindEggEmoji("UNKNOWN")
	return e
}

// UpdateBannerURL will construct and set the BannerURL for the contract
func UpdateBannerURL(contract *Contract) {
	styleArray := []string{"", "c", "a", "f", "l"}
	style := ""
	if contract.PlayStyle >= 0 && contract.PlayStyle < len(styleArray) {
		style = styleArray[contract.PlayStyle]
	}

	suffix := ""
	if len(contract.Location) > 0 {
		guildID := contract.Location[0].GuildID
		defaultBannerPath := fmt.Sprintf("%s/banner_%s.png", config.BannerPath, guildID)

		hasDefaultBanner := false
		if bottools.SyncCustomBannerCallback != nil {
			hasDefaultBanner = bottools.SyncCustomBannerCallback(guildID, "DEFAULT", defaultBannerPath)
		} else if _, err := os.Stat(defaultBannerPath); err == nil {
			hasDefaultBanner = true
		}

		hasCoordinatorBanner := false
		if len(contract.CreatorID) > 0 {
			creatorID := contract.CreatorID[0]
			customBannerPath := fmt.Sprintf("%s/banner_%s_%s.png", config.BannerPath, creatorID, guildID)

			if bottools.SyncCustomBannerCallback != nil {
				hasCoordinatorBanner = bottools.SyncCustomBannerCallback(creatorID, guildID, customBannerPath)
			} else if _, err := os.Stat(customBannerPath); err == nil {
				hasCoordinatorBanner = true
			}

			if hasCoordinatorBanner {
				suffix = fmt.Sprintf("-%s_%s", creatorID, guildID)
			}
		}

		if !hasCoordinatorBanner && hasDefaultBanner {
			suffix = fmt.Sprintf("-%s", guildID)
		}

	}

	contract.BannerURL = fmt.Sprintf("%s%s-b%s%s.png", config.BannerURL, contract.ContractID, style, suffix)
}

func getBoostOrderString(contract *Contract) string {
	var thresholdStartTime = contract.StartTime.Add(time.Minute * time.Duration(BoostOrderTimeThreshold))
	if contract.State != ContractStateSignup {
		if contract.BoostOrder == ContractOrderRandom {
			var timeSinceStart = time.Since(contract.StartTime)
			var minutesSinceStart = int(timeSinceStart.Minutes())
			if minutesSinceStart > BoostOrderTimeThreshold {
				contract.BoostOrder = ContractOrderSignup
			}
		}
	}

	switch contract.BoostOrder {
	case ContractOrderSignup:
		return "in Sign-up order"
	case ContractOrderReverse:
		if contract.StartTime.IsZero() || contract.State == ContractStateSignup {
			return "in Reverse Sign-up order"
		}
		return fmt.Sprintf("Reverse -> Sign-up <t:%d:R> ", thresholdStartTime.Unix())
	case ContractOrderRandom:
		if contract.StartTime.IsZero() || contract.State == ContractStateSignup {
			return "Random order"
		}
		return fmt.Sprintf("Random -> Sign-up <t:%d:R> ", thresholdStartTime.Unix())
	case ContractOrderELR, ContractOrderTokenAsk, ContractOrderTE, ContractOrderTEFuzzy, ContractOrderIHR, ContractOrderIHRFuzzy, ContractOrderOptimized:
		if contract.StartTime.IsZero() || contract.State == ContractStateSignup {
			if contract.BoostOrder == ContractOrderELR {
				return fmt.Sprintf("Egg Lay Rate order (%s)", bottools.GetFormattedCommand("artifact"))
			}
			if contract.BoostOrder == ContractOrderOptimized {
				return wonkyOptimizedOrderLink
			}
			return contractOrderNames[contract.BoostOrder]
		}
		orderThresholdTime := contract.StartTime.Add(15 * time.Minute)
		if time.Now().After(orderThresholdTime) {
			contract.OriginalBoostOrder = contract.BoostOrder
			contract.BoostOrder = ContractOrderSignup
			return "in Sign-up order"
		}
		if contract.BoostOrder == ContractOrderOptimized {
			return fmt.Sprintf("%s -> Sign-up <t:%d:R> ", wonkyOptimizedOrderLink, orderThresholdTime.Unix())
		}
		return fmt.Sprintf("%s -> Sign-up <t:%d:R> ", contractOrderNames[contract.BoostOrder], orderThresholdTime.Unix())
	case ContractOrderCustom:
		orderName := GetContractCustomOrderName(contract)
		return strings.TrimPrefix(orderName, "CBO: ")
	}
	if contract.BoostOrder >= 0 && contract.BoostOrder < len(contractOrderNames) {
		return contractOrderNames[contract.BoostOrder]
	}
	return "Unknown"
}

// AddBoostTokensInteraction handles the interactions responses for AddBoostTokens
func AddBoostTokensInteraction(client dc.Client, e *dc.ComponentEvent, setCountWant int, countWantAdjust int) {
	var str string
	_ = e.Defer(true)

	tSent, tRecv, err := AddBoostTokens(client, e, setCountWant, countWantAdjust)
	if err != nil {
		str = err.Error()
	} else {
		str = fmt.Sprintf("Adjusted. Tokens Wanted %d, Received %d", tSent, tRecv)
	}

	_ = e.Followup(dc.Message{Content: str})
}

// AddBoostTokens will add tokens to the current booster and adjust the count of the booster
func AddBoostTokens(client dc.Client, e dc.InteractionEvent, setCountWant int, countWantAdjust int) (int, int, error) {
	// Find the contract
	var contract = FindContract(e.ChannelID())
	if contract == nil {
		return 0, 0, errors.New(errorNoContract)
	}
	userID := resolveContractUserID(client, contract, e.UserID())
	// verify the user is in the contract
	if !UserInContract(contract, userID) {
		return 0, 0, errors.New(errorUserNotInContract)
	}

	// Add the token count for the userID, ensure the count is not negative
	var b = contract.Boosters[userID]
	if b == nil {
		return 0, 0, errors.New(errorUserNotInContract)
	}

	if setCountWant > 0 {
		b.TokensWanted = setCountWant
	}

	b.TokensWanted += countWantAdjust
	if b.TokensWanted < 0 {
		b.TokensWanted = 0
	}

	if (ContractFlagDynamicTokens+ContractFlag8Tokens+ContractFlag6Tokens+ContractFlag4Tokens+ContractFlagThresholdTokens)&contract.Style == 0 && contract.BoostOrder != ContractOrderOptimized {
		// Only set this if the contract isn't controlling the wanted tokens
		farmerstate.SetTokens(b.UserID, b.TokensWanted)
	}

	if contract.BoostOrder == ContractOrderIHR || contract.BoostOrder == ContractOrderIHRFuzzy {
		for uID, booster := range contract.Boosters {
			rate, logStr := CalculateIHRRateFromDB(uID)
			if rate < DefaultLeggyIHR {
				rate = DefaultLeggyIHR
			}
			booster.IHRRate = rate
			booster.IHRCalcLog = logStr
		}
	}

	refreshBoostListMessage(client, contract, false)

	return b.TokensWanted, b.TokensReceived, nil
}

// SetListMessageID will save the list messageID for the contract
func SetListMessageID(contract *Contract, channelID string, messageID string) {
	for _, element := range contract.Location {
		if element.ChannelID == channelID {
			element.ListMsgID = messageID
			if slices.Index(element.MessageIDs, messageID) == -1 {
				element.MessageIDs = append(element.MessageIDs, messageID)
			}
		}
	}
	saveData(contract.ContractHash)
}

// SetReactionID will save the reactionID for the contract
func SetReactionID(contract *Contract, channelID string, reactionID string) {
	for _, element := range contract.Location {
		if element.ChannelID == channelID {
			element.ReactionID = reactionID
			if slices.Index(element.MessageIDs, reactionID) == -1 {
				element.MessageIDs = append(element.MessageIDs, reactionID)
			}
		}
	}
	saveData(contract.ContractHash)
}

// setChickenRunMessageID stores the consolidated CR message ID for a channel.
// Key is channelID, value is the Discord message ID.
func setChickenRunMessageID(contract *Contract, channelID, messageID string) {
	if contract == nil {
		return
	}
	contract.mutex.Lock()
	if contract.CRMessageIDs == nil {
		contract.CRMessageIDs = make(map[string]string)
	}
	contract.CRMessageIDs[channelID] = messageID
	contract.mutex.Unlock()

	// Save to the disk
	saveData(contract.ContractHash)
}

// findLocation returns the LocationData for the given channelID, or nil if not found.
func (c *Contract) findLocation(channelID string) *LocationData {
	if c == nil || channelID == "" {
		return nil
	}
	for _, loc := range c.Location {
		if loc.ChannelID == channelID {
			return loc
		}
	}
	return nil
}

// isOldBoostListMessage checks if messageID belongs to contract in channelID as a former boost list message
// that is no longer the active boost list.
func isOldBoostListMessage(contract *Contract, channelID string, messageID string) bool {
	if contract == nil || channelID == "" || messageID == "" {
		return false
	}
	if contract.CRMessageIDs != nil {
		for _, crMsgID := range contract.CRMessageIDs {
			if crMsgID == messageID {
				return false
			}
		}
	}
	for _, loc := range contract.Location {
		if loc.ChannelID == channelID {
			if messageID == loc.ListMsgID || messageID == loc.ReactionID {
				return false
			}
			return slices.Contains(loc.MessageIDs, messageID)
		}
	}
	return false
}

// cleanupOldBoostListMessage deletes an old boost list message from Discord.
func cleanupOldBoostListMessage(client dc.Client, contract *Contract, channelID string, messageID string) {
	if client == nil || contract == nil || channelID == "" || messageID == "" {
		return
	}
	if contract.CRMessageIDs != nil {
		for _, crMsgID := range contract.CRMessageIDs {
			if crMsgID == messageID {
				log.Printf("cleanupOldBoostListMessage: refused to delete chicken run message %s in channel %s for contract %s",
					messageID, channelID, contract.ContractHash)
				return
			}
		}
	}
	if loc := contract.findLocation(channelID); loc != nil {
		if loc.ListMsgID == messageID || loc.ReactionID == messageID {
			return
		}
	}
	log.Printf("cleanupOldBoostListMessage: deleting stale boost list message %s in channel %s for contract %s",
		messageID, channelID, contract.ContractHash)
	_ = client.DeleteMessage(channelID, messageID)
}

func getTokenCountString(tokenStr string, tokensWanted int, tokensReceived int) (string, string) {
	countStr := ""
	signupCountStr := ""
	if tokensWanted > 0 {
		var tokens = tokensWanted - tokensReceived
		if tokens < 0 {
			tokens = 0
		}

		// make countStr string with tokens number of duplicates of tokenStr
		// Build the token string, countdown from 8 to 1 and then emoji
		if tokens == 0 {
			countStr = boostIcon
		} else {
			for i := 0; i < tokens; i++ {
				if i == 9 {
					countStr += "+"
					break
				}
				countStr += fmt.Sprintf(":%s:", num2words.Convert(i+1))
			}
		}
		countStr += tokenStr

		//signupCountStr = fmt.Sprintf(" :%s:", num2words.Convert(tokens))
		signupCountStr = fmt.Sprintf(" (%d)", tokens)
	}
	return countStr, signupCountStr
}

// FindContract will find the contract by the guildID and channelID
func FindContract(channelID string) *Contract {
	ContractsMutex.RLock()
	defer ContractsMutex.RUnlock()
	// Look for the contract
	for key, element := range Contracts {
		for _, el := range element.Location {
			// ChannelIDs are unique globally
			if el.ChannelID == channelID {
				// Found the location of the contract, which one is it?
				return Contracts[key]
			}
		}
	}
	return nil
}

// FindContractByHash will find a contract by its hash
func FindContractByHash(hash string) *Contract {
	ContractsMutex.RLock()
	defer ContractsMutex.RUnlock()
	contract, exists := Contracts[hash]
	if exists {
		return contract
	}
	return nil
}

// FindContractByMessageID will find the contract by the messageID
func FindContractByMessageID(channelID string, messageID string) *Contract {
	ContractsMutex.RLock()
	defer ContractsMutex.RUnlock()
	// Given a
	for _, c := range Contracts {
		for _, loc := range c.Location {
			//if loc.ChannelID == channelID {
			if slices.Index(loc.MessageIDs, messageID) != -1 {
				return c
			}
		}
	}
	return nil
}

// GetActiveContractIDs returns a slice of unique contract IDs for all non-archived contracts.
func GetActiveContractIDs() []string {
	ContractsMutex.RLock()
	defer ContractsMutex.RUnlock()

	seen := make(map[string]bool)
	var ids []string
	for _, c := range Contracts {
		if c != nil && c.State != ContractStateArchive && c.ContractID != "" {
			cid := strings.ToLower(c.ContractID)
			if !seen[cid] {
				seen[cid] = true
				ids = append(ids, c.ContractID)
			}
		}
	}
	return ids
}

func isTBDCoopID(coopID string) bool {
	lower := strings.ToLower(strings.TrimSpace(coopID))
	return strings.HasPrefix(lower, "tbd") || strings.HasPrefix(lower, "+") || strings.HasPrefix(lower, "-")
}

// FindContractByIDs will find the contract by the contractID and coopID, optionally filtering by channelID if it is a TBD coop
func FindContractByIDs(channelID string, contractID string, coopID string) *Contract {
	ContractsMutex.RLock()
	defer ContractsMutex.RUnlock()

	// If it's a TBD coop and we have a channelID, try to find the contract associated with that channel first
	if isTBDCoopID(coopID) && channelID != "" {
		for key, element := range Contracts {
			if strings.EqualFold(element.ContractID, contractID) && strings.EqualFold(element.CoopID, coopID) {
				for _, loc := range element.Location {
					if loc.ChannelID == channelID {
						return Contracts[key]
					}
				}
			}
		}
	}

	// Look for the contract
	for key, element := range Contracts {
		if strings.EqualFold(element.ContractID, contractID) && strings.EqualFold(element.CoopID, coopID) {
			// Found the contract matching the given ContractID and CoopID
			return Contracts[key]
		}
	}
	return nil
}

// AddContractMember adds a member to a contract
// isUserInGuild verifies that userID (and its AltController main account, if any)
// is a member of guildID.
func isUserInGuild(client dc.Client, guildID, userID string) bool {
	if guildID == "" {
		return true
	}
	if _, err := client.GuildMember(guildID, userID); err != nil {
		return false
	}
	if parentID := strings.TrimSpace(farmerstate.GetMiscSettingString(userID, "AltController")); parentID != "" {
		if _, err := client.GuildMember(guildID, parentID); err != nil {
			return false
		}
	}
	return true
}

func AddContractMember(client dc.Client, guildID string, channelID string, operator string, mention string, guest string, order int, alreadyBoosted bool, role string) error {
	var contract = FindContract(channelID)
	if contract == nil {
		return errors.New(errorNoContract)
	}

	if mention != "" {
		userID := normalizeUserIDInput(mention)
		idx := slices.Index(contract.Order, userID)
		if idx != -1 {
			return errors.New(errorUserInContract)
		}

		if !isUserInGuild(client, guildID, userID) {
			return errors.New(errorNoFarmer)
		}

		var u, err = client.User(userID)
		if err != nil || u == nil {
			return errors.New(errorNoFarmer)
		}
		if u.Bot {
			return errors.New(errorBot)
		}
		b, err := AddFarmerToContract(client, contract, guildID, channelID, u.ID, order, false, alreadyBoosted)
		if err != nil {
			return err
		}
		if b != nil && role != "" {
			applyBoosterRole(b, role, false)
		}

	}

	if guest != "" {
		if guildID != "" {
			if parentID := strings.TrimSpace(farmerstate.GetMiscSettingString(guest, "AltController")); parentID != "" {
				if _, err := client.GuildMember(guildID, parentID); err != nil {
					return errors.New(errorNoFarmer)
				}
			}
		}
		idx := slices.Index(contract.Order, guest)
		if idx != -1 {
			b := contract.Boosters[guest]
			if b != nil {
				wantedTokens := farmerstate.GetTokens(b.UserID)
				if contract.State != ContractStateSignup {
					if contract.Style&ContractFlag4Tokens != 0 {
						wantedTokens = 4
					} else if contract.Style&ContractFlag6Tokens != 0 {
						wantedTokens = 6
					} else if contract.Style&ContractFlag8Tokens != 0 {
						wantedTokens = 8
					} else if contract.Style&ContractFlagThresholdTokens != 0 {
						x := contract.ThresholdTokensX
						y := contract.ThresholdTokensY
						a := contract.ThresholdTokensA
						if x == 0 && y == 0 && a == 0 {
							x = 4
							y = 5
							a = 70
						}
						if b.TECount >= a {
							wantedTokens = x
						} else {
							wantedTokens = y
						}
					}
				}

				if b.TokensWanted != wantedTokens {
					b.TokensWanted = wantedTokens
					return fmt.Errorf("token count for **%s** adjusted to %d. This will show on the next contract refresh", guest, wantedTokens)
				}
				return errors.New(errorUserInContract)
			}
		}

		previousBoosters := len(contract.Boosters)

		b, err := AddFarmerToContract(client, contract, guildID, channelID, guest, order, false, alreadyBoosted)
		if err != nil {
			return err
		}
		if b != nil && role != "" {
			applyBoosterRole(b, role, false)
		}
		for _, loc := range contract.Location {
			var listStr = "Boost"
			if contract.State == ContractStateSignup {
				listStr = "Sign-up"
			}
			var str = fmt.Sprintf("%s was added to the %s List by %s", guest, listStr, operator)
			msg, err := client.SendMessage(loc.ChannelID, dc.Message{Content: str})
			if err == nil && msg != nil {
				time.AfterFunc(10*time.Second, func() {
					if err := client.DeleteMessage(msg.ChannelID, msg.ID); err != nil {
						log.Println(err)
					}
				})
			}

			if contract.State == ContractStateSignup {
				if previousBoosters != len(contract.Boosters) && previousBoosters == contract.CoopSize {
					updateSignupReactionMessage(client, contract, loc)
				}
			}
		}
	}

	reorderBoosters(contract)
	AutoUpdateThreadName(client, contract)

	return nil
}

func getUserArtifacts(userID string, inSet *ArtifactSet) ArtifactSet {
	var mySet ArtifactSet
	//mySet.Artifacts = make([]ei.Artifact, 5)
	// Pull in any saved artifacts
	if inSet == nil {
		prefix := []string{"", "D-", "M-", "C-", "G-", "CH-", "MO-", "ID-", "SIAB-"}
		for i, el := range []string{"collegg", "defl", "metr", "comp", "guss", "chalice", "monocle", "defl-ihr", "siab"} {
			art := farmerstate.GetMiscSettingString(userID, el)
			if art == "" && el == "siab" {
				art = farmerstate.GetMiscSettingString(userID, "SIAB")
			}
			if art == "" {
				continue
			}
			if i == 0 {
				// Colleggtible
				for _, a := range strings.Split(art, ",") {
					art = strings.ToUpper(a)
					art = strings.ReplaceAll(art, "CARBONFIBER", "CARBON FIBER")
					art = strings.ReplaceAll(art, "FLAMERETARDANT", "FLAME RETARDANT")

					if a != "" {
						colleg := ei.GetArtifactByKey(art)
						if colleg != nil {
							mySet.Artifacts = append(mySet.Artifacts, *colleg)
						}
					}
				}
			} else {
				if art != "" {
					a := ei.GetArtifactByKey(prefix[i] + art)
					if a != nil {
						//fmt.Print(prefix[i]+art, a)
						mySet.Artifacts = append(mySet.Artifacts, *a)
					}
				}
			}
		}
	} else {
		mySet = *inSet
	}

	baseLaying := 3.772
	baseShipping := 7.148
	layRate := baseLaying
	shipRate := baseShipping
	for _, a := range mySet.Artifacts {
		if a.Type == "Chalice" || a.Type == "Monocle" || a.Type == "IHR Deflector" || a.Type == "SIAB" ||
			a.Type == "2 Slot" || a.Type == "3 Slot" {
			continue
		}
		layRate *= a.LayBuff * math.Pow(1.05, float64(a.Stones))
		shipRate *= a.ShipBuff * math.Pow(1.05, float64(a.Stones))
	}
	mySet.LayRate = layRate
	mySet.ShipRate = shipRate
	return mySet
}

// isAuthorizedAltLink reports whether mainID can link altBooster as an alt in a contract.
func isAuthorizedAltLink(mainID string, altBooster *Booster) bool {
	return altBooster != nil && mainID != "" && altBooster.UserID != "" && mainID != altBooster.UserID
}

// linkAltInContract records the bidirectional main/alt relationship on a contract's boosters.
func linkAltInContract(contract *Contract, mainBooster, altBooster *Booster) {
	if contract == nil || mainBooster == nil || altBooster == nil || mainBooster.UserID == altBooster.UserID {
		return
	}
	// Prevent cycles (e.g. A -> B -> A)
	if mainBooster.AltController == altBooster.UserID {
		return
	}
	if prevCtrlID := altBooster.AltController; prevCtrlID != "" && prevCtrlID != mainBooster.UserID {
		if prevCtrl := contract.Boosters[prevCtrlID]; prevCtrl != nil {
			if idx := slices.Index(prevCtrl.Alts, altBooster.UserID); idx != -1 {
				prevCtrl.Alts = removeIndex(prevCtrl.Alts, idx)
			}
		}
	}
	altBooster.AltController = mainBooster.UserID
	if !slices.Contains(mainBooster.Alts, altBooster.UserID) {
		mainBooster.Alts = append(mainBooster.Alts, altBooster.UserID)
	}
	contract.buttonComponents = nil
}

// contractLinkedGroup returns the controller ID and all contract booster IDs belonging to
// userID's linked alt group (controller first, followed by its alts).
// It works identically whether userID is the main controller or any linked alt.
func contractLinkedGroup(contract *Contract, userID string) (string, []string) {
	if contract == nil || userID == "" {
		return userID, nil
	}
	b := contract.Boosters[userID]
	if b == nil {
		return userID, nil
	}
	controllerID := userID
	if b.AltController != "" && contract.Boosters[b.AltController] != nil {
		controllerID = b.AltController
	}
	controller := contract.Boosters[controllerID]
	members := make([]string, 0, 1+len(controller.Alts))
	members = append(members, controllerID)
	for _, altID := range controller.Alts {
		if altID != "" && contract.Boosters[altID] != nil && !slices.Contains(members, altID) {
			members = append(members, altID)
		}
	}
	if !slices.Contains(members, userID) {
		members = append(members, userID)
	}
	return controllerID, members
}

// AddFarmerToContract adds a farmer to a contract
func AddFarmerToContract(client dc.Client, contract *Contract, guildID string, channelID string, userID string, order int, progenitor bool, alreadyBoosted bool) (*Booster, error) {
	if contract == nil {
		return nil, errors.New(errorNoContract)
	}
	if contract.Boosters == nil {
		contract.Boosters = make(map[string]*Booster)
	}
	log.Println("AddFarmerToContract", "GuildID: ", guildID, "ChannelID: ", channelID, "UserID: ", userID, "Order: ", order)

	// Add farmers to booster list if the coop isn't full, otherwise add to waitlist
	// If this is a prediction contract (and not a predicted past contract), allow unlimited signups but not boosting
	if contract.CoopSize == min(len(contract.Order), len(contract.Boosters)) && (!contract.PredictionSignup || isPredictedPastContract(contract)) {
		// Only add to waitlist if user isn't already in it
		if !slices.Contains(contract.WaitlistBoosters, userID) {
			contract.WaitlistBoosters = append(contract.WaitlistBoosters, userID)
			refreshBoostListMessage(client, contract, false)

			return nil, nil
		}
		return nil, errors.New("contract is full")
	}

	var b = contract.Boosters[userID]
	if b == nil {
		// New Booster - add them to boost list
		b = new(Booster)
		b.Register = time.Now()
		b.UserID = userID
		b.Color = 0x00cc00
		b.IHRRate = DefaultLeggyIHR

		var user, err = client.User(userID)
		if err != nil || user == nil {
			b.GlobalName = userID
			b.Name = userID
			b.Nick = userID
			b.Unique = userID
			b.Mention = userID
		} else {
			b.GlobalName = user.GlobalName
			b.UserName = user.Username
			b.Mention = user.Mention()
			gm, memberColor, errGM := client.GuildMemberWithColor(guildID, userID, channelID)
			if errGM == nil && gm != nil {
				if gm.Nick != "" {
					b.Name = gm.Nick
					b.Nick = gm.Nick
				} else {
					b.Name = user.GlobalName
					b.Nick = user.GlobalName
				}
				if gm.User != nil {
					b.Unique = gm.User.String()
				}
				// See if we can find a color
				if memberColor != 0 {
					b.Color = memberColor
				}
			}

			if b.Nick == "" {
				if b.GlobalName != "" {
					b.Nick = b.GlobalName
				} else {
					b.Nick = b.UserName
				}
			}
			if b.Name == "" {
				b.Name = b.Nick
			}
		}

		b.Nick = bottools.EscapeDiscordMarkdown(b.Nick)
		b.Name = bottools.EscapeDiscordMarkdown(b.Name)

		b.GuildID = guildID
		// Get Guild Name
		g, errG := client.Guild(guildID)
		if errG != nil || g == nil {
			b.GuildName = "Unknown"
		} else {
			b.GuildName = g.Name
		}
		// Get Channel Name
		ch, errCh := client.Channel(channelID)
		if errCh != nil || ch == nil {
			b.ChannelName = "Unknown"
		} else {
			b.ChannelName = ch.Name
		}

		b.Ping = false
		if alreadyBoosted {
			b.BoostState = BoostStateBoosted
			b.StartTime = time.Now()
			b.EndTime = b.StartTime
			b.Duration = 0
		} else {
			b.BoostState = BoostStateUnboosted
		}
		b.TokensWanted = farmerstate.GetTokens(b.UserID)
		if b.TokensWanted <= 0 {
			b.TokensWanted = defaultFamerTokens // Default to 6
		}
		// Get TE count from Farmerstate
		te := farmerstate.GetMiscSettingString(userID, "TE")
		if te != "" {
			b.TECount, _ = strconv.Atoi(te)
		}
		b.DisableEphemeralLog = farmerstate.GetMiscSettingFlag(userID, "DisableEphemeralLog")
		b.DisableBoostSchedule = farmerstate.GetMiscSettingFlag(userID, "DisableBoostSchedule")
		stickyRole := farmerstate.GetOrderRole(userID)
		if stickyRole == "" && b.Name != "" && b.Name != userID {
			stickyRole = farmerstate.GetOrderRole(b.Name)
		}
		if stickyRole != "" {
			applyBoosterRole(b, stickyRole, false)
		}

		if contract.State != ContractStateSignup {
			if contract.Style&ContractFlag4Tokens != 0 {
				b.TokensWanted = 4
			} else if contract.Style&ContractFlag6Tokens != 0 {
				b.TokensWanted = 6
			} else if contract.Style&ContractFlag8Tokens != 0 {
				b.TokensWanted = 8
			} else if contract.Style&ContractFlagThresholdTokens != 0 {
				x := contract.ThresholdTokensX
				y := contract.ThresholdTokensY
				a := contract.ThresholdTokensA
				if x == 0 && y == 0 && a == 0 {
					x = 4
					y = 5
					a = 70
				}
				if b.TECount >= a {
					b.TokensWanted = x
				} else {
					b.TokensWanted = y
				}
			}
		}
		b.ArtifactSet = getUserArtifacts(userID, nil)
		if contract.Ultra {
			farmerstate.SetUltra(userID)
		}

		if farmerstate.IsUltra(userID) {
			contract.UltraCount++
		}

		if contract.BoostOrder == ContractOrderTE || contract.BoostOrder == ContractOrderTEFuzzy || contract.BoostOrder == ContractOrderIHR || contract.BoostOrder == ContractOrderIHRFuzzy || contract.BoostOrder == ContractOrderCustom {
			updateContractFarmerTE(client, userID, b, contract)
		}

		// Check if within the start period of a contract
		if contract.State != ContractStateSignup {
			if order == ContractOrderTimeBased || order == ContractOrderRandom {
				var timeSinceStart = time.Since(contract.StartTime)
				var minutesSinceStart = int(timeSinceStart.Minutes())
				if minutesSinceStart <= BoostOrderTimeThreshold {
					order = contract.BoostOrder
				} else {
					contract.BoostOrder = ContractOrderSignup
					order = ContractOrderSignup
				}
			}
		}

		if !UserInContract(contract, b.UserID) {
			contract.Boosters[b.UserID] = b

			if contract.PredictionSignup && len(contract.PredictionInfo) == 1 {
				if !slices.Contains(b.Availability.Contract, contract.PredictionInfo[0].ContractID) {
					b.Availability.Contract = append(b.Availability.Contract, contract.PredictionInfo[0].ContractID)
				}
			}

			// Auto-link alternate accounts if AltController is established in farmerstate.
			// Note: /act-as is a separate concept and does not auto-link AltController.
			parentID := farmerstate.GetMiscSettingString(b.UserID, "AltController")
			if parentID == "" && !dc.IsSnowflake(b.UserID) && b.Name != "" && b.Name != b.UserID {
				parentID = farmerstate.GetMiscSettingString(b.Name, "AltController")
			}
			if isAuthorizedAltLink(parentID, b) {
				if parentBooster, ok := contract.Boosters[parentID]; ok && parentBooster != nil {
					linkAltInContract(contract, parentBooster, b)
				}
			}

			// If this booster is a controller for any alts already in the contract, link them
			for _, altID := range farmerstate.GetAltControllerByMiscString("AltController", b.UserID) {
				if altID == "" || altID == b.UserID {
					continue
				}
				altBooster := contract.Boosters[altID]
				if altBooster == nil && !dc.IsSnowflake(altID) {
					for _, cand := range contract.Boosters {
						if cand != nil && !dc.IsSnowflake(cand.UserID) && cand.Name == altID {
							altBooster = cand
							break
						}
					}
				}
				if isAuthorizedAltLink(b.UserID, altBooster) {
					linkAltInContract(contract, b, altBooster)
				}
			}

			if contract.Ultra {
				contract.UltraCount++
			}
			// If contract hasn't started add booster to the end
			// or if contract is on the last booster already
			if contract.State == ContractStateSignup || contract.State == ContractStateWaiting || order == ContractOrderSignup {
				contract.Order = append(contract.Order, b.UserID)
				if contract.State == ContractStateWaiting && !alreadyBoosted {
					contract.setCurrentBoosterByIndex(len(contract.Order) - 1)
				}
			} else if isDeferredSignupOrder(contract.BoostOrder) {
				if time.Since(contract.StartTime) <= 15*time.Minute {
					insertBoosterInOrder(contract, b)
				} else {
					contract.OriginalBoostOrder = contract.BoostOrder
					contract.BoostOrder = ContractOrderSignup
					contract.Order = append(contract.Order, b.UserID)
				}
			} else {
				contract.Order = append(contract.Order, b.UserID)
			}

			if alreadyBoosted {
				contract.BoostedOrder = append(contract.BoostedOrder, b.UserID)
			}

			contract.mutex.Lock()
			contract.Order = removeDuplicates(contract.Order)
			contract.OrderRevision++
			contract.mutex.Unlock()

			for _, el := range contract.Location {
				if guildID == "" || el.GuildID == guildID {
					controllers := getBoosterMainControllers(b, el.ChannelID, channelID)
					if el.GuildContractRole.ID != "" {
						if dc.IsSnowflake(b.UserID) {
							_ = client.AddGuildMemberRole(el.GuildID, b.UserID, el.GuildContractRole.ID)
						}
						for _, controllerID := range controllers {
							_ = client.AddGuildMemberRole(el.GuildID, controllerID, el.GuildContractRole.ID)
						}
					}
					if contract.State != ContractStateSignup && el.ChannelID != "" {
						if dc.IsSnowflake(b.UserID) {
							AddThreadMemberDelayed(client, contract.ContractHash, el.ChannelID, b.UserID, manualAddThreadMemberDelay)
						}
						for _, controllerID := range controllers {
							AddThreadMemberDelayed(client, contract.ContractHash, el.ChannelID, controllerID, manualAddThreadMemberDelay)
						}
					}
				}
			}
		}
		contract.RegisteredNum = len(contract.Boosters)
		farmerstate.SetLastSeen(userID)

		if contract.Style&ContractFlagAMQP != 0 {
			FetchBoosterPreviousScore(contract, b.UserID)
		}

		// If the BoostBot is the creator, the first person joining becomes
		// the coordinator
		if len(contract.CreatorID) == 0 {
			contract.CreatorID = []string{userID}
		} else if contract.CreatorID[0] == config.DiscordAppID {
			contract.CreatorID[0] = userID
		}

		if !progenitor && !alreadyBoosted {
			if contract.State == ContractStateWaiting {
				// Reactivate the contract
				// Set the newly added booster as boosting
				if contract.Style&ContractFlagBanker != 0 {
					changeContractState(contract, ContractStateBanker)
				} else if contract.Style&ContractFlagFastrun != 0 {
					changeContractState(contract, ContractStateFastrun)
				} else {
					panic("Invalid contract style")
				}
				b.StartTime = time.Now()
				b.BoostState = BoostStateTokenTime
				contract.setCurrentBoosterByIndex(len(contract.Order) - 1)
				contract.enforceOnlyOneTokenTimeBooster()
				// for all locations delete the signup list message and send the boost list message
				//for _, loc := range contract.Location {
				//	s.ChannelMessageDelete(loc.ChannelID, loc.ListMsgID)
				//}
				sendNextNotification(client, contract, true)
				CheckAndPublishAMQPBoosterChange(contract, userID, b.Nick, "booster_join")
				return b, nil
			}
		}
	}
	if !progenitor {
		ensurePotatoTeamRoleForUserAsync(client, contract, userID)
		refreshBoostListMessage(client, contract, contract.RegisteredNum == contract.CoopSize)
	}
	if b != nil {
		CheckAndPublishAMQPBoosterChange(contract, userID, b.Nick, "booster_join")
	}
	return b, nil
}

// IsUserCreatorOfAnyContract will return true if the user is the creator of any contract
func IsUserCreatorOfAnyContract(client dc.Client, userID string) bool {
	ContractsMutex.RLock()
	defer ContractsMutex.RUnlock()
	for _, c := range Contracts {
		if creatorOfContract(client, c, userID) {
			return true
		}
	}
	return false
}

// RefreshGuildContractsForBannerUpdate updates banner URLs and redraws boost lists for
// active contracts associated with the given guild.
func RefreshGuildContractsForBannerUpdate(client dc.Client, guildID string) {
	if client == nil || guildID == "" {
		return
	}

	ContractsMutex.RLock()
	defer ContractsMutex.RUnlock()
	for _, contract := range Contracts {
		if contract == nil || contract.State == ContractStateArchive || contract.State == ContractStateCompleted {
			continue
		}

		matchesGuild := false
		for _, loc := range contract.Location {
			if loc != nil && loc.GuildID == guildID {
				matchesGuild = true
				break
			}
		}
		if !matchesGuild {
			continue
		}

		UpdateBannerURL(contract)
		refreshBoostListMessage(client, contract, false)
	}
}

func CalculateIHRRateFromBackup(backup *ei.Backup, userID string) (float64, string) {
	if backup == nil {
		return 0.0, ""
	}
	var farm *ei.Backup_Simulation
	if len(backup.GetFarms()) > 0 {
		farm = backup.GetFarms()[0]
	}
	if farm == nil {
		return 0.0, ""
	}

	baseOnlineRatePerHab := 7440.0

	allEov := uint32(0)

	virtue := backup.GetVirtue()
	if virtue != nil {
		for i := range 5 {
			eov := virtue.GetEovEarned()[i]
			delivered := virtue.GetEggsDelivered()[i]

			eovEarned := ei.CountTruthEggTiersPassed(delivered)
			eovPending := ei.PendingTruthEggs(delivered, eov)

			allEov += max(eovEarned-eovPending, 0)
		}
	}
	teMultiplier := math.Pow(1.01, float64(allEov))

	colBuffs := ei.GetColleggtibleBuffs(backup.GetContracts())
	colMultiplier := colBuffs.IHR

	best := ei.GetBestCoopArtifactsFromInventory(backup.GetArtifactsDb().GetInventoryItems())

	chaliceMultiplier := 1.0
	chaliceKey := "CH-" + best["chalice"]
	chaliceArt := ei.GetArtifactByKey(chaliceKey)
	if chaliceArt != nil {
		chaliceMap := map[string]float64{
			"T1C": 1.05,
			"T2C": 1.10, "T2E": 1.15,
			"T3C": 1.20, "T3R": 1.23, "T3E": 1.25,
			"T4C": 1.30, "T4E": 1.35, "T4L": 1.40,
		}
		if mult, ok := chaliceMap[best["chalice"]]; ok {
			chaliceMultiplier = mult
		}
	}

	monocleMultiplier := 1.0
	monocleKey := "MO-" + best["monocle"]
	monocleArt := ei.GetArtifactByKey(monocleKey)
	if monocleArt != nil {
		monocleMap := map[string]float64{
			"T1C": 1.05,
			"T2C": 1.10,
			"T3C": 1.15,
			"T4C": 1.20, "T4E": 1.25, "T4L": 1.30,
		}
		if mult, ok := monocleMap[best["monocle"]]; ok {
			monocleMultiplier = mult
		}
	}

	artKeys := []string{"CH-" + best["chalice"], "MO-" + best["monocle"], "SIAB-" + best["SIAB"]}
	if userID != "" {
		ihrDeflSetting := farmerstate.GetMiscSettingString(userID, "defl-ihr")
		if strings.HasSuffix(ihrDeflSetting, "_L") {
			deflQuality := strings.TrimSuffix(ihrDeflSetting, "_L")
			artKeys = append(artKeys, "ID-"+deflQuality)
		}
	}

	totalSlots := 0
	for _, artKey := range artKeys {
		art := ei.GetArtifactByKey(artKey)
		if art != nil {
			totalSlots += art.Stones
		}
	}

	lifeStones := ei.FindStoneCount(backup.GetArtifactsDb().GetInventoryItems(), ei.ArtifactSpec_LIFE_STONE)
	remainingSlots := totalSlots
	lifeStoneMultiplier := 1.0

	t3Used := min(remainingSlots, lifeStones.Levels[2])
	lifeStoneMultiplier *= math.Pow(1.04, float64(t3Used))
	remainingSlots -= t3Used

	t2Used := min(remainingSlots, lifeStones.Levels[1])
	lifeStoneMultiplier *= math.Pow(1.03, float64(t2Used))
	remainingSlots -= t2Used

	t1Used := min(remainingSlots, lifeStones.Levels[0])
	lifeStoneMultiplier *= math.Pow(1.02, float64(t1Used))

	finalIHR := baseOnlineRatePerHab * teMultiplier * colMultiplier * chaliceMultiplier * monocleMultiplier * lifeStoneMultiplier
	logStr := fmt.Sprintf("IHR Calculation (Backup): Base=%0.2f, TE=%d (Mult=%0.4f), Collegg=%0.4f, Chalice=%0.4f, Monocle=%0.4f, Stones (slots=%d)=%0.4f, Final=%0.2f",
		baseOnlineRatePerHab, allEov, teMultiplier, colMultiplier, chaliceMultiplier, monocleMultiplier, totalSlots, lifeStoneMultiplier, finalIHR)
	log.Print(logStr)

	return finalIHR, logStr
}

func CalculateIHRRateFromDB(userID string) (float64, string) {
	baseOnlineRatePerHab := 7440.0

	teStr := farmerstate.GetMiscSettingString(userID, "TE")
	teVal := 0
	if teStr != "" {
		teVal, _ = strconv.Atoi(teStr)
	}
	teMultiplier := math.Pow(1.01, float64(teVal))

	coll := farmerstate.GetMiscSettingString(userID, "collegg")
	colMap := getSelectedColleggtiblesFromStored(coll)
	colMultiplier := 1.0
	for canonical, selected := range colMap {
		if selected {
			egg, ok := ei.CustomEggMap[strings.ToLower(canonical)]
			if !ok {
				egg, ok = ei.CustomEggMap[canonical]
			}
			if ok && egg.Dimension == ei.GameModifier_INTERNAL_HATCHERY_RATE {
				if len(egg.DimensionValue) > 0 {
					colMultiplier *= egg.DimensionValue[len(egg.DimensionValue)-1]
				}
			}
		}
	}

	chaliceVal := farmerstate.GetMiscSettingString(userID, "chalice")
	chaliceMultiplier := 1.0
	chaliceMap := map[string]float64{
		"T1C": 1.05,
		"T2C": 1.10, "T2E": 1.15,
		"T3C": 1.20, "T3R": 1.23, "T3E": 1.25,
		"T4C": 1.30, "T4E": 1.35, "T4L": 1.40,
	}
	if mult, ok := chaliceMap[chaliceVal]; ok {
		chaliceMultiplier = mult
	}

	monocleVal := farmerstate.GetMiscSettingString(userID, "monocle")
	monocleMultiplier := 1.0
	monocleMap := map[string]float64{
		"T1C": 1.05,
		"T2C": 1.10,
		"T3C": 1.15,
		"T4C": 1.20, "T4E": 1.25, "T4L": 1.30,
	}
	if mult, ok := monocleMap[monocleVal]; ok {
		monocleMultiplier = mult
	}

	totalSlots := 0
	for _, slotKey := range []string{"chalice", "monocle", "siab", "defl-ihr"} {
		quality := farmerstate.GetMiscSettingString(userID, slotKey)
		if slotKey == "siab" && quality == "" {
			quality = farmerstate.GetMiscSettingString(userID, "SIAB")
		}
		if slotKey == "defl-ihr" {
			if !strings.HasSuffix(quality, "_L") {
				continue
			}
			quality = strings.TrimSuffix(quality, "_L")
		}
		if quality != "" {
			prefix := ""
			switch slotKey {
			case "chalice":
				prefix = "CH-"
			case "monocle":
				prefix = "MO-"
			case "siab":
				prefix = "SIAB-"
			case "defl-ihr":
				prefix = "ID-"
			}
			art := ei.GetArtifactByKey(prefix + quality)
			if art != nil {
				totalSlots += art.Stones
			}
		}
	}
	lifeStoneMultiplier := math.Pow(1.04, float64(totalSlots))

	finalIHR := baseOnlineRatePerHab * teMultiplier * colMultiplier * chaliceMultiplier * monocleMultiplier * lifeStoneMultiplier
	logStr := fmt.Sprintf("IHR Calculation (DB for %s): Base=%0.2f, TE=%d (Mult=%0.4f), Collegg=%0.4f, Chalice=%0.4f, Monocle=%0.4f, Stones (slots=%d)=%0.4f, Final=%0.2f",
		userID, baseOnlineRatePerHab, teVal, teMultiplier, colMultiplier, chaliceMultiplier, monocleMultiplier, totalSlots, lifeStoneMultiplier, finalIHR)
	log.Print(logStr)

	return finalIHR, logStr
}

func updateContractFarmerTE(client dc.Client, userID string, b *Booster, contract *Contract) {
	// Get user EI from the db and set any relevant fields
	eggIncID := ""
	eiID := farmerstate.GetMiscSettingString(userID, "encrypted_ei_id")
	if eiID == "" && !dc.IsSnowflake(userID) {
		if discordID, err := farmerstate.GetDiscordUserIDFromEiIgnExact(userID); err == nil && discordID != "" {
			eiID = farmerstate.GetMiscSettingString(discordID, "encrypted_ei_id")
		}
	}
	encryptionKey, err := base64.StdEncoding.DecodeString(config.Key)
	if err == nil {
		decodedData, err := base64.StdEncoding.DecodeString(eiID)
		if err == nil {
			decryptedData, err := config.DecryptCombined(encryptionKey, decodedData)
			if err == nil {
				eggIncID = string(decryptedData)
			}
		}
	}
	b.TECount = -1 // Indicate we are fetching TE Count
	ihrStr := farmerstate.GetMiscSettingString(userID, "IHR")
	var manualIHR float64
	if ihrStr != "" {
		manualIHR, _ = strconv.ParseFloat(ihrStr, 64)
	}

	if len(eggIncID) == 18 && strings.HasPrefix(eggIncID, "EI") {
		go func(eggIncID, userID string, b *Booster) {
			backup, _ := ei.GetFirstContactFromAPI(eggIncID, userID, true)
			if backup == nil {
				log.Printf("Received nil backup for user %s", userID)
				return
			}

			_, _, newTE, _ := farmerstate.SetFarmerBackupDetails(userID, backup)

			contract.mutex.Lock()
			if newTE > ei.MaxTruthEggs {
				b.TECount = ei.MaxTruthEggs
			} else {
				b.TECount = int(newTE)
			}
			if manualIHR > 0 {
				b.IHRRate = manualIHR
				b.IHRCalcLog = fmt.Sprintf("IHR Calculation (Manual for %s): Final=%0.2f", userID, manualIHR)
			} else {
				rate, logStr := CalculateIHRRateFromBackup(backup, userID)
				if rate < DefaultLeggyIHR {
					rate = DefaultLeggyIHR
				}
				b.IHRRate = rate
				b.IHRCalcLog = logStr
			}
			contract.mutex.Unlock()

			// Update the farmerstate database with the retrieved artifacts
			best := ei.GetBestCoopArtifactsFromInventory(backup.GetArtifactsDb().GetInventoryItems())
			if best["chalice"] != "" {
				farmerstate.SetMiscSettingString(userID, "chalice", best["chalice"])
			}
			if best["monocle"] != "" {
				farmerstate.SetMiscSettingString(userID, "monocle", best["monocle"])
			}
			if best["defl"] != "" {
				currentDeflIHR := farmerstate.GetMiscSettingString(userID, "defl-ihr")
				if strings.HasSuffix(currentDeflIHR, "_L") && strings.TrimSuffix(currentDeflIHR, "_L") == best["defl"] {
					// Preserve existing Deflector w/Life setting
				} else {
					farmerstate.SetMiscSettingString(userID, "defl-ihr", best["defl"])
				}
			}
			if best["SIAB"] != "" {
				currentSIAB := farmerstate.GetMiscSettingString(userID, "siab")
				if currentSIAB == "" {
					currentSIAB = farmerstate.GetMiscSettingString(userID, "SIAB")
				}
				oldArt := ei.GetArtifactByKey("SIAB-" + currentSIAB)
				if oldArt != nil && oldArt.Stones >= 3 {
					// Preserve existing 3-slot SIAB / filler artifact setting
				} else {
					farmerstate.SetMiscSettingString(userID, "siab", best["SIAB"])
				}
			}

			refreshBoostListMessage(client, contract, false)

		}(eggIncID, userID, b)
	} else {
		te := farmerstate.GetMiscSettingString(userID, "TE")
		if te != "" {
			b.TECount, _ = strconv.Atoi(te)
		}
		if manualIHR > 0 {
			b.IHRRate = manualIHR
			b.IHRCalcLog = fmt.Sprintf("IHR Calculation (Manual for %s): Final=%0.2f", userID, manualIHR)
		} else {
			rate, logStr := CalculateIHRRateFromDB(userID)
			if rate < DefaultLeggyIHR {
				rate = DefaultLeggyIHR
			}
			b.IHRRate = rate
			b.IHRCalcLog = logStr
		}
	}
}

func creatorOfContract(client dc.Client, c *Contract, u string) bool {
	if c != nil {
		if slices.Contains(c.CreatorID, u) {
			return true
		}
		var channelID string
		if len(c.Location) > 0 {
			channelID = c.Location[0].ChannelID
		}
		effectiveUser := farmerstate.GetEffectiveUserID(u, channelID)
		if effectiveUser != u && slices.Contains(c.CreatorID, effectiveUser) {
			return true
		}
		for _, el := range c.Location {
			if guildstate.IsGuildCoordinator(el.GuildID, u) || (effectiveUser != u && guildstate.IsGuildCoordinator(el.GuildID, effectiveUser)) {
				return true
			}
			perms, err := client.UserChannelPermissions(u, el.ChannelID)
			if err != nil {
				log.Println(err)
			}
			if perms.Administrator() {
				return true
			}
		}
	}

	return false
}

// resolveContractUserID returns the effective user ID if in the contract,
// falling back to callerID if the effective user is not in the contract but callerID is (or is creator).
func resolveContractUserID(client dc.Client, c *Contract, callerID string) string {
	var channelID string
	if c != nil && len(c.Location) > 0 {
		channelID = c.Location[0].ChannelID
	}
	effectiveID := farmerstate.GetEffectiveUserID(callerID, channelID)
	if effectiveID != callerID {
		if UserInContract(c, effectiveID) {
			return effectiveID
		}
		if UserInContract(c, callerID) || (client != nil && creatorOfContract(client, c, callerID)) {
			return callerID
		}
		return effectiveID
	}
	return callerID
}

// UserInContract will return true if the user is in the contract, also checks for any discrepancies between Boosters and Order and resolves them
func UserInContract(c *Contract, u string) bool {
	if c == nil {
		return false
	}

	c.mutex.Lock()
	defer c.mutex.Unlock()
	return userInContractLocked(c, u)
}

func userInContractLocked(c *Contract, u string) bool {
	if c == nil {
		return false
	}

	if len(c.Boosters) != len(c.Order) {
		// Prune stale Order entries whose Booster is nil
		filtered := c.Order[:0]
		for _, id := range c.Order {
			if c.Boosters[id] != nil {
				filtered = append(filtered, id)
			}
		}
		c.Order = filtered
		// Add any Boosters entries missing from Order
		for k, b := range c.Boosters {
			if b != nil && !slices.Contains(c.Order, k) {
				c.Order = append(c.Order, k)
			}
		}
	}

	for _, el := range c.Order {
		if el == u && c.Boosters[u] != nil {
			return true
		}
	}
	return false
}

// findNextBoosterID returns the next booster UserID that needs to boost.
func findNextBoosterID(contract *Contract) string {
	for i := 0; i < len(contract.Order); i++ {
		booster := contract.Boosters[contract.Order[i]]
		if booster == nil {
			continue
		}
		if booster.BoostState == BoostStateUnboosted || booster.BoostState == BoostStateTokenTime {
			return contract.Order[i]
		}
	}
	return ""
}

// findNextBooster returns the legacy index for the next booster.
func findNextBooster(contract *Contract) int {
	nextID := findNextBoosterID(contract)
	if nextID == "" {
		return -1
	}
	return slices.Index(contract.Order, nextID)
}

func findNextBoosterAfterUser(contract *Contract, userID string) int {
	for i := 0; i < len(contract.Order); i++ {
		booster := contract.Boosters[contract.Order[i]]
		if booster == nil {
			continue
		}
		if booster.BoostState == BoostStateUnboosted && contract.Order[i] != userID {
			return i
		}
	}
	return -1
}

// JoinContract will add a user to the contract
func JoinContract(client dc.Client, guildID string, channelID string, userID string, bell bool) error {
	var err error

	log.Println("JoinContract", "GuildID: ", guildID, "ChannelID: ", channelID, "UserID: ", userID, "Bell: ", bell)

	var contract = FindContract(channelID)
	if contract == nil {
		return errors.New(errorNoContract)
	}

	if contract.Boosters[userID] == nil {
		if contract.CoopSize == min(len(contract.Order), len(contract.Boosters)) {
			if contract.State != ContractStateSignup {
				return errors.New(errorContractFull)
				// Only add to waitlist if user isn't already in it
			}

		}

		_, err = AddFarmerToContract(client, contract, guildID, channelID, userID, contract.BoostOrder, false, false)
		if err != nil {
			return err
		}
		reorderBoosters(contract)

	}

	// test if userID in Boosters
	if contract.Boosters[userID] != nil {
		contract.Boosters[userID].Ping = bell
	}

	if bell {
		u, err := client.CreateUserChannel(userID)
		if err != nil || u == nil {
			log.Println("Error creating DM channel for user: ", err)
		} else {
			var str = fmt.Sprintf("Boost notifications will be sent for %s/%s.", contract.ContractID, contract.CoopID)
			_, err = client.SendMessage(u.ID, dc.Message{Content: str})
			if err != nil {
				log.Println("Error sending DM to user: ", err)
			}
		}
	}

	AutoUpdateThreadName(client, contract)

	saveData(contract.ContractHash)
	return nil
}

func removeIndex(s []string, index int) []string {
	return append(s[:index], s[index+1:]...)
}

// RemoveFarmerByMention will remove a booster from the contract by mention
func RemoveFarmerByMention(client dc.Client, guildID string, channelID string, operator string, mention string) error {
	log.Println("RemoveContractBoosterByMention", "GuildID: ", guildID, "ChannelID: ", channelID, "Operator: ", operator, "Mention: ", mention)
	var contract = FindContract(channelID)
	redrawSignup := false
	if contract == nil {
		return errors.New(errorNoContract)
	}

	previousBoosters := len(contract.Boosters)
	boosterNick := ""

	if len(contract.Boosters) == 0 {
		return errors.New(errorContractEmpty)
	}

	defer func() {
		contract.ThreadRenameFinalized = false
		AutoUpdateThreadName(client, contract)
		saveData(contract.ContractHash)
	}()
	userID := normalizeUserIDInput(mention)

	if _, isMention := parseMentionUserID(mention); isMention {
		u, _ := client.User(userID)
		if u != nil && u.Bot {
			return errors.New(errorBot)
		}
	}

	sinkChanged := false
	creatorChanged := false

	// If the farmer is on the waitlist, remove them from it
	removalIndex := slices.Index(contract.WaitlistBoosters, userID)
	if removalIndex != -1 {
		contract.mutex.Lock()
		contract.WaitlistBoosters = removeIndex(contract.WaitlistBoosters, removalIndex)
		contract.mutex.Unlock()
	} else {

		removalIndex = slices.Index(contract.Order, userID)
		if removalIndex == -1 {
			return errors.New(errorUserNotInContract)
		}
		currentBooster := ""

		// Save current booster key if the removed user isn't currently active.
		activeID := contract.currentBoosterID()
		if contract.State != ContractStateWaiting && activeID != "" && userID != activeID {
			currentBooster = activeID
		}

		booster := contract.Boosters[userID]
		boosterNick = userID
		if booster != nil && booster.Nick != "" {
			boosterNick = booster.Nick
		}

		// Remove the user from the role
		for _, el := range contract.Location {
			if el.GuildID == guildID && el.GuildContractRole.ID != "" && booster != nil && booster.Name != userID {
				_ = client.RemoveGuildMemberRole(guildID, userID, el.GuildContractRole.ID)
			}
		}

		// Remove the booster from the contract
		if userID == contract.Banker.BoostingSinkUserID {
			sinkChanged = true
			contract.Banker.BoostingSinkUserID = ""
		}
		if userID == contract.Banker.PostSinkUserID {
			sinkChanged = true
			contract.Banker.PostSinkUserID = ""
		}
		if sinkChanged {
			changeContractState(contract, contract.State)
		}

		// If this is an alt, remove its entries from main
		if booster != nil && booster.AltController != "" {
			mainUserID := booster.AltController
			if contract.Banker.BoostingSinkUserID == userID {
				contract.Banker.BoostingSinkUserID = mainUserID
			}
			if contract.Banker.PostSinkUserID == userID {
				contract.Banker.PostSinkUserID = mainUserID
			}

			if mainBooster := contract.Boosters[mainUserID]; mainBooster != nil {
				altIdx := slices.Index(mainBooster.Alts, userID)
				if altIdx != -1 {
					mainBooster.Alts = removeIndex(mainBooster.Alts, altIdx)
				}
			}
			contract.buttonComponents = nil // reset button components
		} else if booster != nil && len(booster.Alts) > 0 {
			// If this is a main with alts, clear the alts
			for _, alt := range booster.Alts {
				if contract.Boosters[alt] != nil {
					contract.Boosters[alt].AltController = ""
				}
			}
			booster.Alts = nil

			contract.buttonComponents = nil
		}
		contract.buttonComponents = nil
		contract.Order = removeIndex(contract.Order, removalIndex)
		if boostedIdx := slices.Index(contract.BoostedOrder, userID); boostedIdx != -1 {
			contract.BoostedOrder = removeIndex(contract.BoostedOrder, boostedIdx)
		}
		contract.OrderRevision++
		delete(contract.Boosters, userID)
		contract.RegisteredNum = len(contract.Boosters)
		if contract.Ultra {
			contract.UltraCount--
		} else {
			if farmerstate.IsUltra(userID) {
				contract.UltraCount--
			}
		}

		oldCreator := ""
		if len(contract.CreatorID) > 0 {
			oldCreator = contract.CreatorID[0]
		} else {
			contract.CreatorID = []string{config.DiscordAppID}
			oldCreator = config.DiscordAppID
		}

		if userID == oldCreator {
			// Reassign CreatorID to the Bot, then if there's a non-guest, make them the coordinator
			contract.CreatorID[0] = config.DiscordAppID
			for _, el := range contract.Order {
				if contract.Boosters[el] != nil {
					if contract.Boosters[el].UserID != contract.Boosters[el].Mention {
						contract.CreatorID[0] = contract.Boosters[el].UserID
						break
					}
				}
			}
			if contract.CreatorID[0] != oldCreator {
				creatorChanged = true
			}
		}

		if contract.State != ContractStateSignup {
			if currentBooster != "" {
				contract.setCurrentBoosterByUserID(currentBooster)
			} else {
				// Active Booster is leaving contract.
				if contract.State == ContractStateCompleted || contract.State == ContractStateArchive || contract.State == ContractStateWaiting {
					changeContractState(contract, ContractStateWaiting)
					contract.setCurrentBoosterByIndex(len(contract.Order))
					sendNextNotification(client, contract, true)
					CheckAndPublishAMQPBoosterChange(contract, userID, boosterNick, "booster_remove")
					return nil
				} else {
					nextID := findNextBoosterID(contract)
					if nextID != "" {
						if nextBooster := contract.Boosters[nextID]; nextBooster != nil {
							contract.setCurrentBoosterByUserID(nextID)
							nextBooster.BoostState = BoostStateTokenTime
							nextBooster.StartTime = time.Now()
							if nextID == contract.Banker.BoostingSinkUserID {
								nextBooster.TokensReceived = 0 // reset these
							}
							if contract.BoostOrder == ContractOrderTVal {
								reorderBoosters(contract)
							}
							contract.enforceOnlyOneTokenTimeBooster()
							sendNextNotification(client, contract, true)
							CheckAndPublishAMQPBoosterChange(contract, userID, boosterNick, "booster_remove")
							// Returning here since we're actively boosting and will send a new message
							return nil
						}
					}

					contract.clearCurrentBooster()
					allBoosted := len(contract.Order) > 0
					for _, id := range contract.Order {
						if b := contract.Boosters[id]; b != nil && b.BoostState != BoostStateBoosted {
							allBoosted = false
							break
						}
					}
					if allBoosted && len(contract.Order) == contract.CoopSize {
						changeContractState(contract, ContractStateCompleted)
						contract.EndTime = time.Now()
						postAdminLogsOnCompletion(client, contract)
					} else {
						changeContractState(contract, ContractStateWaiting)
					}
					sendNextNotification(client, contract, true)
					CheckAndPublishAMQPBoosterChange(contract, userID, boosterNick, "booster_remove")
					return nil
				}
			}
		} else {
			if len(contract.WaitlistBoosters) > 0 {
				// Remove the first person from the want list
				firstWaitlistUser := contract.WaitlistBoosters[0]
				contract.WaitlistBoosters = contract.WaitlistBoosters[1:]
				_, _ = AddFarmerToContract(client, contract, guildID, channelID, firstWaitlistUser, contract.BoostOrder, true, false)
			}
		}
	}

	if contract.State == ContractStateSignup && contract.Style&ContractFlagCrt != 0 {
		if len(contract.Order) == 0 {
			// Need to clear all the contract sinks
			contract.Banker.BoostingSinkUserID = ""
			contract.Banker.PostSinkUserID = ""
		}
	}

	fullnessChanged := (previousBoosters == contract.CoopSize) != (len(contract.Boosters) == contract.CoopSize)
	emptyChanged := (previousBoosters == 0) != (len(contract.Boosters) == 0)

	redrawSignup = (contract.State == ContractStateSignup) && (fullnessChanged || creatorChanged || sinkChanged || emptyChanged)
	refreshBoostListMessage(client, contract, redrawSignup)

	CheckAndPublishAMQPBoosterChange(contract, userID, boosterNick, "booster_remove")
	return nil
}

// StartContractBoosting will start the contract
func StartContractBoosting(client dc.Client, guildID string, channelID string, userID string) error {
	var contract = FindContract(channelID)
	if contract == nil {
		return errors.New(errorNoContract)
	}

	//contract.mutex.Lock()
	//defer contract.mutex.Unlock()

	if len(contract.Boosters) == 0 {
		return errors.New(errorContractEmpty)
	}

	if contract.State != ContractStateSignup {
		return errors.New(errorContractAlreadyStarted)
	}

	if contract.PredictionSignup {
		return errors.New("cannot start a predicted contract")
	}

	if len(contract.CreatorID) == 0 {
		contract.CreatorID = []string{config.DiscordAppID}
	}

	if !creatorOfContract(client, contract, userID) && contract.CreatorID[0] != config.DiscordAppID {
		//if contract.Style&ContractFlagCrt == 0 || contract.Banker.CrtSinkUserID != userID {
		return errors.New(errorNotContractCreator)
		//}
	}

	// Trim any excess boosters if we somehow have more than the coop size,
	// this can happen if the coop size is reduced during Predicted Contract signup
	if len(contract.Order) > contract.CoopSize {
		contract.Order = contract.Order[:contract.CoopSize]
	}

	switch contract.BoostOrder {
	case ContractOrderCustom:
		contract.Order = sortCustomRemaining(contract, contract.Order, contract.CustomOrderLines, true)
	default:
		reorderBoosters(contract)
	}
	contract.OriginalOrder = append([]string(nil), contract.Order...)

	// Set tokens...
	for i := range contract.Boosters {
		if contract.Boosters[i] == nil {
			continue
		}
		if contract.Style&ContractFlag4Tokens != 0 {
			contract.Boosters[i].TokensWanted = 4
		} else if contract.Style&ContractFlag6Tokens != 0 {
			contract.Boosters[i].TokensWanted = 6
		} else if contract.Style&ContractFlag8Tokens != 0 {
			contract.Boosters[i].TokensWanted = 8
		} else if contract.Style&ContractFlagThresholdTokens != 0 {
			x := contract.ThresholdTokensX
			y := contract.ThresholdTokensY
			a := contract.ThresholdTokensA
			if x == 0 && y == 0 && a == 0 {
				x = 4
				y = 5
				a = 70
			}
			if contract.Boosters[i].TECount >= a {
				contract.Boosters[i].TokensWanted = x
			} else {
				contract.Boosters[i].TokensWanted = y
			}
		}
	}

	contract.setCurrentBoosterByIndex(0)
	contract.StartTime = time.Now()
	currentBooster := contract.currentBooster()
	if currentBooster == nil {
		return errors.New(errorContractEmpty)
	}

	if contract.Style&ContractFlagBanker != 0 {
		changeContractState(contract, ContractStateBanker)
		currentBooster.BoostState = BoostStateTokenTime
		currentBooster.StartTime = time.Now()
	} else if contract.Style&ContractFlagFastrun != 0 {
		changeContractState(contract, ContractStateFastrun)
		currentBooster.BoostState = BoostStateTokenTime
		currentBooster.StartTime = time.Now()
	} else {
		panic("Invalid contract style")
	}

	contract.enforceOnlyOneTokenTimeBooster()

	setActiveBoostClient(client)
	AddBoostersToThread(client, contract)
	go updateCoopDeflectorsFromStatus(contract)

	if contract.Style&ContractFlagAMQP != 0 && len(contract.Location) > 0 {
		guildID := contract.Location[0].GuildID
		if guildID != "" {
			amqpURL := guildstate.GetGuildSettingString(guildID, "amqp_url")
			if amqpURL != "" {
				var deliveryTarget float64
				if contractInfo, ok := ei.EggIncContractsAll[contract.ContractID]; ok && len(contractInfo.TargetAmount) > 0 {
					deliveryTarget = contractInfo.TargetAmount[len(contractInfo.TargetAmount)-1]
				}
				gg, ugg, _ := ei.GetGenerousGiftEvent()
				generousGifts := "None"
				var ggMultiplier float64
				if ugg > 1.0 {
					generousGifts = "Ultra GG"
					ggMultiplier = ugg
				} else if gg > 1.0 {
					generousGifts = "Common GG"
					ggMultiplier = gg
				}

				mods := contract.Modifiers
				if len(mods) == 0 {
					mods = GetContractModifiers(contract.ContractID)
				}

				PublishAMQPContractStart(guildID, amqpURL, AMQPContractStartMessage{
					Event:            "contract_start",
					ContractID:       contract.ContractID,
					CoopID:           contract.CoopID,
					ChannelID:        contract.Location[0].ChannelID,
					StartTime:        contract.StartTime,
					CoopSize:         contract.CoopSize,
					DeliveryTarget:   deliveryTarget,
					GenerousGifts:    generousGifts,
					GGMultiplier:     ggMultiplier,
					MinutesPerToken:  contract.MinutesPerToken,
					TimeLimitSeconds: GetContractTimeLimitSeconds(contract),
					Modifiers:        mods,
					PreviousScore:    contract.PreviousScore,
					BoostOrder:       BuildAMQPBoostOrder(contract),
				})
			}
		}
	}

	sendNextNotification(client, contract, true)

	AutoUpdateThreadName(client, contract)

	return nil
}

// UserBoost will trigger a contract boost of a user
func UserBoost(client dc.Client, guildID string, channelID string, userID string) error {
	var contract = FindContract(channelID)

	if contract == nil {
		return errors.New(errorNoContract)
	}

	if contract.State == ContractStateSignup {
		return errors.New(errorContractEmpty)
	}

	if currentID := contract.currentBoosterID(); currentID != "" && userID == currentID {
		// User is using /boost command instead of reaction
		_ = Boosting(client, guildID, channelID)
	} else {
		for i := range contract.Order {
			if contract.Order[i] == userID {
				b := contract.Boosters[contract.Order[i]]
				if b == nil {
					return errors.New(errorNoFarmer)
				}
				if b.BoostState == BoostStateBoosted {
					return errors.New(errorAlreadyBoosted)
				}
				// Mark user as complete
				// Taking start time from current booster start time
				b.BoostState = BoostStateBoosted
				// Unique insert into contract.BoostedOrder
				contract.BoostedOrder = append(contract.BoostedOrder, contract.Order[i])
				if b.StartTime.IsZero() {
					// Taking start time from current booster start time
					if active := contract.currentBooster(); active != nil {
						b.StartTime = active.StartTime
					} else {
						b.StartTime = time.Now()
					}
				}
				b.EndTime = time.Now()
				b.Duration = time.Since(b.StartTime)
				sendNextNotification(client, contract, false)
				return nil
			}
		}
		return nil
	}

	return nil
}

// Boosting will mark a as boosted and advance to the next in the list
func Boosting(client dc.Client, guildID string, channelID string) error {
	setActiveBoostClient(client)
	var contract = FindContract(channelID)
	if contract == nil {
		return errors.New(errorNoContract)
	}

	//contract.mutex.Lock()
	//defer contract.mutex.Unlock()

	if contract.State == ContractStateSignup {
		return errors.New(errorContractNotStarted)
	}

	currentBoosterID := contract.currentBoosterID()
	if currentBoosterID == "" {
		return errors.New("no active booster set")
	}
	booster := contract.Boosters[currentBoosterID]
	if booster == nil {
		return errors.New(errorNoFarmer)
	}
	booster.BoostState = BoostStateBoosted
	booster.EndTime = time.Now()
	booster.Duration = time.Since(booster.StartTime)

	// Estimate timings for remaining boosters
	setEstimatedBoostTimings(booster, contract)

	contract.BoostedOrder = append(contract.BoostedOrder, currentBoosterID)
	if len(contract.BoostedOrder) == 1 && !contract.deferFirstBoostCoopStatus {
		scheduleBoostVerification(contract)
	}

	// Advance past any that have already boosted
	// Set boost order to last spot so end of contract handling can occur
	// if nobody left unboosted
	contract.setCurrentBoosterByIndex(len(contract.Order))

	// loop through all contract.Order until we find a non-boosted user
	// Want to prevent two TokenTime boosters
	foundActiveBooster := false
	var firstUnboosted = -1
	for i := range contract.Order {
		b := contract.Boosters[contract.Order[i]]
		if b == nil {
			continue
		}
		if b.BoostState == BoostStateTokenTime {
			contract.setCurrentBoosterByIndex(i)
			foundActiveBooster = true
		} else if foundActiveBooster && b.BoostState == BoostStateTokenTime {
			b.BoostState = BoostStateUnboosted
		}
		if firstUnboosted == -1 && b.BoostState == BoostStateUnboosted {
			firstUnboosted = i
		}
	}

	if !foundActiveBooster && firstUnboosted != -1 {
		contract.setCurrentBoosterByIndex(firstUnboosted)
	}

	allBoosted := true
	for _, id := range contract.Order {
		b := contract.Boosters[id]
		if b == nil {
			continue
		}
		if b.BoostState != BoostStateBoosted {
			allBoosted = false
			break
		}
	}

	if allBoosted && len(contract.Order) == contract.CoopSize {
		contract.clearCurrentBooster()
		changeContractState(contract, ContractStateCompleted) // Waiting for sink
		contract.EndTime = time.Now()
		postAdminLogsOnCompletion(client, contract)
	} else if allBoosted {
		contract.clearCurrentBooster()
		changeContractState(contract, ContractStateWaiting) // There could be more boosters joining later
	} else {
		nextID := contract.currentBoosterID()
		nextBooster := contract.Boosters[nextID]
		if nextBooster != nil {
			nextBooster.BoostState = BoostStateTokenTime
			nextBooster.StartTime = time.Now()
			if nextID == contract.Banker.BoostingSinkUserID {
				nextBooster.TokensReceived = 0 // reset these
			}
			if contract.BoostOrder == ContractOrderTVal {
				reorderBoosters(contract)
			}
		}
	}

	contract.enforceOnlyOneTokenTimeBooster()

	sendNextNotification(client, contract, true)

	return nil
}

// Unboost will mark a user as unboosted
func Unboost(client dc.Client, guildID string, channelID string, mention string) error {
	var contract = FindContract(channelID)
	if contract == nil {
		return errors.New(errorNoContract)
	}
	//contract.mutex.Lock()
	//defer contract.mutex.Unlock()

	if contract.CoopSize == 0 {
		return errors.New(errorContractEmpty)
	}
	if contract.State == ContractStateSignup {
		return errors.New(errorContractNotStarted)
	}
	if contract.State == ContractStateArchive {
		return errors.New("contract is archived")
	}
	/*
		if contract.Speedrun {
			return errors.New(errorSpeedrunContract)
		}
	*/
	userID := normalizeUserIDInput(mention)

	var u, _ = client.User(userID)
	if u != nil {
		if u.Bot {
			return errors.New(errorBot)
		}
	}

	booster := contract.Boosters[userID]
	if booster == nil || slices.Index(contract.Order, userID) == -1 {
		return errors.New(errorUserNotInContract)
	}

	if contract.State == ContractStateWaiting || contract.State == ContractStateCompleted {
		if contract.Style&ContractFlagBanker != 0 {
			changeContractState(contract, ContractStateBanker)
		} else if contract.Style&ContractFlagFastrun != 0 {
			changeContractState(contract, ContractStateFastrun)
		} else {
			panic("Invalid contract style")
		}
		contract.EndTime = time.Time{}
	}

	// Remove user from contract.BoostedOrder
	boostedIdx := slices.Index(contract.BoostedOrder, userID)
	if boostedIdx != -1 {
		contract.BoostedOrder = removeIndex(contract.BoostedOrder, boostedIdx)
	} else {
		log.Printf("Unboost warning: user not found in BoostedOrder; contractHash=%s channelID=%s userID=%s state=%d", contract.ContractHash, channelID, userID, contract.State)
	}

	booster.EndTime = time.Time{}
	booster.Duration = 0
	booster.StartTime = time.Now()
	booster.BoostState = BoostStateTokenTime
	clearBoosterScheduleData(booster)
	contract.setCurrentBoosterByUserIDWithStart(userID)

	if contract.BoostOrder == ContractOrderTVal {
		reorderBoosters(contract)
	}

	contract.enforceOnlyOneTokenTimeBooster()

	sendNextNotification(client, contract, true)
	return nil
}

// 0 <= index <= len(a)
func insert(a []string, index int, value string) []string {
	if len(a) == index { // nil or empty slice or after last element
		return append(a, value)
	}
	a = append(a[:index+1], a[index:]...) // index < len(a)
	a[index] = value
	return a
}

// SkipBooster will skip the current booster and move to the next
func SkipBooster(client dc.Client, guildID string, channelID string, userID string) error {
	var boosterSwap = false
	var contract = FindContract(channelID)
	if contract == nil {
		return errors.New(errorNoContract)
	}

	//contract.mutex.Lock()
	//defer contract.mutex.Unlock()

	if contract.State == ContractStateSignup {
		return errors.New(errorNotStarted)
	}

	currentIdx := contract.currentBoosterOrderIndex()
	if currentIdx < 0 || currentIdx >= len(contract.Order) {
		return errors.New(errorNoFarmer)
	}
	var selectedUser = currentIdx

	if userID != "" {
		for i := range contract.Order {
			if contract.Order[i] == userID {
				selectedUser = i
				if b := contract.Boosters[contract.Order[i]]; b != nil && b.BoostState == BoostStateBoosted {
					return nil
				}
				break
			}
		}
	} else {
		boosterSwap = true
	}

	if selectedUser == currentIdx {
		if cur := contract.Boosters[contract.Order[currentIdx]]; cur != nil {
			cur.BoostState = BoostStateUnboosted
		}
		var skipped = contract.Order[currentIdx]

		if boosterSwap {
			// Bounds check: ensure currentIdx+1 is within range
			if currentIdx+1 >= len(contract.Order) {
				// Current booster is last; move to end (no-op) or fallback
				contract.Order = removeIndex(contract.Order, currentIdx)
				contract.Order = append(contract.Order, skipped)
			} else {
				contract.Order[currentIdx] = contract.Order[currentIdx+1]
				contract.Order[currentIdx+1] = skipped
			}

		} else {
			contract.Order = removeIndex(contract.Order, currentIdx)
			contract.Order = append(contract.Order, skipped)
		}

		if currentIdx == contract.CoopSize {
			contract.clearCurrentBooster()
			changeContractState(contract, ContractStateCompleted) // Finished
			contract.EndTime = time.Now()
			postAdminLogsOnCompletion(client, contract)
		} else if currentIdx == len(contract.Boosters) {
			contract.clearCurrentBooster()
			changeContractState(contract, ContractStateWaiting)
		} else {
			contract.setCurrentBoosterByIndex(currentIdx)
			if cur := contract.Boosters[contract.Order[currentIdx]]; cur != nil {
				cur.BoostState = BoostStateTokenTime
				cur.StartTime = time.Now()
			}
		}
	} else {
		var skipped = contract.Order[selectedUser]
		if cur := contract.Boosters[contract.Order[currentIdx]]; cur != nil {
			cur.BoostState = BoostStateUnboosted
		}
		contract.Order = removeIndex(contract.Order, selectedUser)
		contract.Order = insert(contract.Order, currentIdx, skipped)
		contract.setCurrentBoosterByIndex(currentIdx)
		if cur := contract.Boosters[contract.Order[currentIdx]]; cur != nil {
			cur.BoostState = BoostStateTokenTime
			cur.StartTime = time.Now()
		}
	}
	contract.Order = removeDuplicates(contract.Order)
	contract.OrderRevision++

	contract.enforceOnlyOneTokenTimeBooster()

	sendNextNotification(client, contract, true)

	return nil
}

func notifyBellBoosters(client dc.Client, contract *Contract) {
	for _, b := range contract.Boosters {
		if b == nil || !b.Ping {
			continue
		}
		u, err := client.CreateUserChannel(b.UserID)
		if err != nil || u == nil {
			log.Println("Error creating DM channel for user:", err)
			continue
		}
		var str string
		switch contract.State {
		case ContractStateCompleted, ContractStateArchive:
			t1 := contract.EndTime
			t2 := contract.StartTime
			duration := t1.Sub(t2)
			str = fmt.Sprintf("%s: Contract Boosting Completed in %s ", b.ChannelName, duration.Round(time.Second))
		case ContractStateWaiting:
			t1 := time.Now()
			t2 := contract.StartTime
			duration := t1.Sub(t2)
			str = fmt.Sprintf("%s: Boosting Completed in %s. Still %d spots in the contract. ", b.ChannelName, duration.Round(time.Second), contract.CoopSize-len(contract.Boosters))
		default:
			currentID := contract.currentBoosterID()
			if currentID == "" {
				continue
			}
			curBooster := contract.Boosters[currentID]
			if curBooster == nil {
				continue
			}
			var name = curBooster.Nick
			var einame = farmerstate.GetEggIncName(currentID)
			if einame != "" && einame != name {
				name += " (" + einame + ")"
			}
			str = fmt.Sprintf("%s: Send Boost Tokens to %s", b.ChannelName, name)
		}
		_, err = client.SendMessage(u.ID, dc.Message{Content: str})
		if err != nil {
			log.Println(err)
		}
	}

}

// FinishContract is called only when the contract is complete
func FinishContract(client dc.Client, contract *Contract) {
	// Don't delete the final boost message
	for _, loc := range contract.Location {
		loc.ListMsgID = ""
	}
	// Location[0] for this since the original contract is on the first location
	_, _ = DeleteContract(client, contract.Location[0].GuildID, contract.Location[0].ChannelID)
}

func isDeferredSignupOrder(order int) bool {
	switch order {
	case ContractOrderELR, ContractOrderTokenAsk, ContractOrderTE, ContractOrderTEFuzzy, ContractOrderIHR, ContractOrderIHRFuzzy, ContractOrderOptimized:
		return true
	default:
		return false
	}
}

// insertBoosterInOrder inserts a late-joining booster into contract.Order according to the
// active boost order (SIAB before Main before Helper) without displacing the current booster or anyone before them.
func insertBoosterInOrder(contract *Contract, b *Booster) {
	startIdx := 0
	if currentIdx := slices.Index(contract.Order, contract.CurrentBoosterUserID); currentIdx >= 0 {
		startIdx = currentIdx + 1
	}

	bPrio := getBoosterRolePriority(b)
	insertIdx := len(contract.Order)
	for i := startIdx; i < len(contract.Order); i++ {
		existing := contract.Boosters[contract.Order[i]]
		if existing == nil {
			continue
		}
		ePrio := getBoosterRolePriority(existing)
		if bPrio < ePrio {
			insertIdx = i
			break
		}
		if bPrio == ePrio && boosterOutranks(contract.BoostOrder, b, existing) {
			insertIdx = i
			break
		}
	}

	contract.Order = slices.Insert(contract.Order, insertIdx, b.UserID)
}

// compareBoosterSignup compares two boosters by their join timestamp (Register),
// falling back to their baseline indices if either timestamp is unset or equal.
// Returns < 0 if a joined before b, > 0 if a joined after b, 0 if equal.
func compareBoosterSignup(a, b *Booster, idxA, idxB int) int {
	if a != nil && b != nil && !a.Register.IsZero() && !b.Register.IsZero() {
		if a.Register.Before(b.Register) {
			return -1
		}
		if a.Register.After(b.Register) {
			return 1
		}
	}
	if idxA < idxB {
		return -1
	}
	if idxA > idxB {
		return 1
	}
	return 0
}

// buildSignupIndexMap assigns each booster a 0-based signup rank ordered by
// Booster.Register timestamp (falling back to contract.OriginalOrder / contract.Order position
// when timestamps are unset or equal).
func buildSignupIndexMap(contract *Contract, extraIDs ...string) map[string]int {
	basePos := make(map[string]int)
	var ids []string
	addID := func(id string) {
		if _, exists := basePos[id]; !exists {
			basePos[id] = len(ids)
			ids = append(ids, id)
		}
	}
	if contract != nil {
		for _, id := range contract.OriginalOrder {
			addID(id)
		}
		for _, id := range contract.Order {
			addID(id)
		}
	}
	for _, id := range extraIDs {
		addID(id)
	}

	sort.SliceStable(ids, func(i, j int) bool {
		var bI, bJ *Booster
		if contract != nil {
			bI = contract.Boosters[ids[i]]
			bJ = contract.Boosters[ids[j]]
		}
		return compareBoosterSignup(bI, bJ, basePos[ids[i]], basePos[ids[j]]) < 0
	})

	rank := make(map[string]int, len(ids))
	for idx, id := range ids {
		rank[id] = idx
	}
	return rank
}

func boosterOutranks(order int, b, existing *Booster) bool {
	if b == nil || existing == nil {
		return false
	}
	switch order {
	case ContractOrderSignup:
		if !b.Register.IsZero() && !existing.Register.IsZero() {
			return b.Register.Before(existing.Register)
		}
		return false
	case ContractOrderReverse:
		if !b.Register.IsZero() && !existing.Register.IsZero() {
			return b.Register.After(existing.Register)
		}
		return false
	case ContractOrderELR:
		return b.ArtifactSet.LayRate > existing.ArtifactSet.LayRate
	case ContractOrderTokenAsk:
		return b.TokensWanted > existing.TokensWanted
	case ContractOrderTE, ContractOrderTEFuzzy:
		return b.TECount > existing.TECount
	case ContractOrderIHR, ContractOrderIHRFuzzy:
		return b.IHRRate > existing.IHRRate
	case ContractOrderOptimized:
		return smithRatio(optimizedBoosterDeliveryRate(b), b.TokensWanted) > smithRatio(optimizedBoosterDeliveryRate(existing), existing.TokensWanted)
	default:
		return false
	}
}

func reorderBoosters(contract *Contract) {

	type teOrderPair struct {
		name string
		te   float64
	}

	signupRank := buildSignupIndexMap(contract)

	switch contract.BoostOrder {
	case ContractOrderSignup:
		// Join Order: SIAB first, then Mains, then Helpers (each ordered by join timestamp)
		sort.SliceStable(contract.Order, func(i, j int) bool {
			idI, idJ := contract.Order[i], contract.Order[j]
			pI := getBoosterRolePriority(contract.Boosters[idI])
			pJ := getBoosterRolePriority(contract.Boosters[idJ])
			if pI != pJ {
				return pI < pJ
			}
			return signupRank[idI] < signupRank[idJ]
		})
	case ContractOrderReverse:
		// Reverse Order: SIAB first (reversed), then Mains (reversed), then Helpers (reversed)
		sort.SliceStable(contract.Order, func(i, j int) bool {
			idI, idJ := contract.Order[i], contract.Order[j]
			pI := getBoosterRolePriority(contract.Boosters[idI])
			pJ := getBoosterRolePriority(contract.Boosters[idJ])
			if pI != pJ {
				return pI < pJ
			}
			return signupRank[idI] > signupRank[idJ]
		})
	case ContractOrderRandom:
		var siabs []string
		var mains []string
		var helpers []string
		var quants []string
		for _, name := range contract.Order {
			switch getBoosterRolePriority(contract.Boosters[name]) {
			case RolePrioritySIAB:
				siabs = append(siabs, name)
			case RolePriorityHelper:
				helpers = append(helpers, name)
			case RolePriorityQuant:
				quants = append(quants, name)
			default:
				mains = append(mains, name)
			}
		}
		rand.Shuffle(len(siabs), func(i, j int) {
			siabs[i], siabs[j] = siabs[j], siabs[i]
		})
		rand.Shuffle(len(mains), func(i, j int) {
			mains[i], mains[j] = mains[j], mains[i]
		})
		rand.Shuffle(len(helpers), func(i, j int) {
			helpers[i], helpers[j] = helpers[j], helpers[i]
		})
		rand.Shuffle(len(quants), func(i, j int) {
			quants[i], quants[j] = quants[j], quants[i]
		})
		contract.Order = append(append(append(siabs, mains...), helpers...), quants...)
	case ContractOrderELR:
		type ELRPair struct {
			Name string
			ELR  float64
		}

		var elrPairs []ELRPair
		for _, el := range contract.Order {
			b := contract.Boosters[el]
			if b == nil {
				continue
			}
			elrPairs = append(elrPairs, ELRPair{
				Name: el,
				ELR:  b.ArtifactSet.LayRate,
			})
		}

		sort.SliceStable(elrPairs, func(i, j int) bool {
			pI := getBoosterRolePriority(contract.Boosters[elrPairs[i].Name])
			pJ := getBoosterRolePriority(contract.Boosters[elrPairs[j].Name])
			if pI != pJ {
				return pI < pJ
			}
			if elrPairs[i].ELR != elrPairs[j].ELR {
				return elrPairs[i].ELR > elrPairs[j].ELR
			}
			return signupRank[elrPairs[i].Name] < signupRank[elrPairs[j].Name]
		})

		var orderedNames []string
		for _, pair := range elrPairs {
			orderedNames = append(orderedNames, pair.Name)
		}
		contract.Order = orderedNames
		// Keep ContractOrderELR active for 15 minutes after start so late joiners can be inserted in place
	case ContractOrderTokenAsk:
		type TokenPair struct {
			Name string
			Ask  int
		}

		var tokenPairs []TokenPair
		for _, el := range contract.Order {
			b := contract.Boosters[el]
			if b == nil {
				continue
			}
			tokenPairs = append(tokenPairs, TokenPair{
				Name: el,
				Ask:  b.TokensWanted,
			})
		}

		sort.SliceStable(tokenPairs, func(i, j int) bool {
			pI := getBoosterRolePriority(contract.Boosters[tokenPairs[i].Name])
			pJ := getBoosterRolePriority(contract.Boosters[tokenPairs[j].Name])
			if pI != pJ {
				return pI < pJ
			}
			if tokenPairs[i].Ask != tokenPairs[j].Ask {
				return tokenPairs[i].Ask < tokenPairs[j].Ask
			}
			return signupRank[tokenPairs[i].Name] < signupRank[tokenPairs[j].Name]
		})

		var orderedNames []string
		for _, pair := range tokenPairs {
			orderedNames = append(orderedNames, pair.Name)
		}
		contract.Order = orderedNames
		// Reset this to Signup after the initial Ask sort
		// contract.BoostOrder = ContractOrderSignup

	case ContractOrderTVal:
		type TValPair struct {
			name     string
			position int
			val      float64
			tokenAsk int
		}
		var orderedNames []string
		var lastOrderNames []string
		var tvalPairs []TValPair
		lastBoostTime := time.Now()
		contract.mutex.Lock()
		allBoosted := true
		for _, id := range contract.Order {
			b := contract.Boosters[id]
			if b == nil || b.BoostState != BoostStateBoosted {
				allBoosted = false
				break
			}
		}
		if allBoosted {
			log.Print("TVal Boosting complete, all boosted, count:", len(contract.Order))
			contract.BoostOrder = ContractOrderSignup
			contract.mutex.Unlock()
			return
		}
		if contract.currentBoosterID() == "" {
			contract.mutex.Unlock()
			return
		}

		for _, el := range contract.Order {
			b := contract.Boosters[el]
			if b == nil {
				continue
			}
			if b.BoostState == BoostStateBoosted {
				orderedNames = append(orderedNames, el)
				lastBoostTime = b.EndTime
			} else if contract.Style&ContractFlagFastrun != 0 && b.BoostState == BoostStateTokenTime {
				// Fastrun style keeps current booster in place
				orderedNames = append(orderedNames, el)
			} else {
				pos := SinkBoostFollowOrder
				if el == contract.Banker.BoostingSinkUserID {
					pos = contract.Banker.SinkBoostPosition
				}
				tvalPairs = append(tvalPairs, TValPair{
					name:     el,
					position: pos,
					val:      b.TokenValue,
					tokenAsk: b.TokensWanted,
				})
			}
		}
		sort.SliceStable(tvalPairs, func(i, j int) bool {
			// Keep Sink First Boost at the front of the list
			if tvalPairs[i].position == SinkBoostFirst {
				return true
			} else if tvalPairs[j].position == SinkBoostFirst {
				return false
			}
			// Keep Sink Last Boost at the end of the list
			if tvalPairs[i].position == SinkBoostLast {
				return false
			} else if tvalPairs[j].position == SinkBoostLast {
				return true
			}

			//if tvalPairs[i].tokenWant != tvalPairs[j].tokenWant {
			//	return tvalPairs[i].tokenWant > tvalPairs[j].tokenWant
			//}

			pI := getBoosterRolePriority(contract.Boosters[tvalPairs[i].name])
			pJ := getBoosterRolePriority(contract.Boosters[tvalPairs[j].name])
			if pI != pJ {
				return pI < pJ
			}

			if tvalPairs[i].val != tvalPairs[j].val {
				return tvalPairs[i].val > tvalPairs[j].val
			}
			return signupRank[tvalPairs[i].name] < signupRank[tvalPairs[j].name]
		})

		newBoostPosition := len(orderedNames)
		if contract.Style&ContractFlagFastrun != 0 {
			newBoostPosition = contract.currentBoosterOrderIndex()
		}

		// These boosters are all dymanic, any of them could be the next booster
		for _, pair := range tvalPairs {
			if b := contract.Boosters[pair.name]; b != nil {
				b.BoostState = BoostStateUnboosted
				b.StartTime = lastBoostTime
			}
			orderedNames = append(orderedNames, pair.name)
		}
		if contract.Banker.SinkBoostPosition == SinkBoostLast {
			orderedNames = append(orderedNames, lastOrderNames...)
		}

		contract.Order = orderedNames
		contract.setCurrentBoosterByIndex(newBoostPosition)
		// Enforce that only current booster has BoostStateTokenTime
		contract.enforceOnlyOneTokenTimeBooster()
		contract.mutex.Unlock()

	case ContractOrderTE, ContractOrderTEFuzzy:
		pairs := make([]teOrderPair, 0, len(contract.Order))

		for _, name := range contract.Order {
			b := contract.Boosters[name]
			if b == nil {
				continue
			}
			baseTE := float64(max(b.TECount, 0))
			sortTE := baseTE

			if contract.BoostOrder == ContractOrderTEFuzzy {
				randomBonusMax := math.Max(
					baseTE*0.06,       // 6%
					math.Sqrt(baseTE), // Sqrt
				)
				// Maximum of 6% or sqrt of the TE count as a random bonus, can be negative or positive
				randomOffset := (rand.Float64()*2 - 1) * randomBonusMax
				sortTE = baseTE + randomOffset
				b.FuzzyOffset = randomOffset
			}

			pairs = append(pairs, teOrderPair{name: name, te: sortTE})
		}

		sort.SliceStable(pairs, func(i, j int) bool {
			pI := getBoosterRolePriority(contract.Boosters[pairs[i].name])
			pJ := getBoosterRolePriority(contract.Boosters[pairs[j].name])
			if pI != pJ {
				return pI < pJ
			}
			if pairs[i].te != pairs[j].te {
				return pairs[i].te > pairs[j].te
			}
			return signupRank[pairs[i].name] < signupRank[pairs[j].name]
		})

		orderedNames := make([]string, len(pairs))
		for i := range pairs {
			orderedNames[i] = pairs[i].name
		}
		contract.Order = orderedNames

	case ContractOrderIHR, ContractOrderIHRFuzzy:
		type ihrOrderPair struct {
			name         string
			ihr          float64
			tokensWanted int
			deflQual     int
			delivRate    float64
			te           int
		}
		pairs := make([]ihrOrderPair, 0, len(contract.Order))

		for _, name := range contract.Order {
			b := contract.Boosters[name]
			if b == nil {
				continue
			}
			deflQ := getArtifactQualityScore(b, "Deflector")
			delRate := getBoosterDeliveryRate(b)
			baseIHR := b.IHRRate
			sortIHR := baseIHR
			if contract.BoostOrder == ContractOrderIHRFuzzy {
				randomBonusMax := baseIHR * 0.06 // 6%
				randomOffset := (rand.Float64()*2 - 1) * randomBonusMax
				sortIHR = baseIHR + randomOffset
				b.FuzzyOffset = randomOffset
				if b.IHRCalcLog == "" {
					b.IHRCalcLog = fmt.Sprintf("IHR Rate = %0.2f", baseIHR)
				} else if idx := strings.Index(b.IHRCalcLog, ", Fuzzy ("); idx != -1 {
					b.IHRCalcLog = b.IHRCalcLog[:idx]
				}
				b.IHRCalcLog = fmt.Sprintf("%s, Fuzzy (Max=%0.2f, Offset=%0.2f, Sorted=%0.2f)", b.IHRCalcLog, randomBonusMax, randomOffset, sortIHR)
			}
			pairs = append(pairs, ihrOrderPair{name: name, ihr: sortIHR, tokensWanted: b.TokensWanted, deflQual: deflQ, delivRate: delRate, te: b.TECount})
		}

		sort.SliceStable(pairs, func(i, j int) bool {
			pI := getBoosterRolePriority(contract.Boosters[pairs[i].name])
			pJ := getBoosterRolePriority(contract.Boosters[pairs[j].name])
			if pI != pJ {
				return pI < pJ
			}
			if pairs[i].ihr != pairs[j].ihr {
				return pairs[i].ihr > pairs[j].ihr
			}
			if pairs[i].deflQual != pairs[j].deflQual {
				return pairs[i].deflQual > pairs[j].deflQual
			}
			if pairs[i].delivRate != pairs[j].delivRate {
				return pairs[i].delivRate > pairs[j].delivRate
			}
			if pairs[i].te != pairs[j].te {
				return pairs[i].te > pairs[j].te
			}
			return signupRank[pairs[i].name] < signupRank[pairs[j].name]
		})

		orderedNames := make([]string, len(pairs))
		for i := range pairs {
			orderedNames[i] = pairs[i].name
		}
		contract.Order = orderedNames

	case ContractOrderCustom:
		contract.Order = sortCustomRemaining(contract, contract.Order, contract.CustomOrderLines, false)
	case ContractOrderOptimized:
		reorderBoostersOptimized(contract, signupRank)
	}

	if contract.BoostOrder != ContractOrderTVal {
		// Enforce singleton TokenTime invariant after TE/FuzzyTE reordering
		if contract.State != ContractStateSignup {
			contract.mutex.Lock()
			contract.enforceOnlyOneTokenTimeBooster()
			contract.mutex.Unlock()
		}

		if contract.Style&ContractFlagBanker != 0 && contract.Banker.BoostingSinkUserID != "" {
			repositionSinkBoostPosition(contract)
		}
	}
}

func contractHasValidThread(client dc.Client, contract *Contract) bool {
	if client == nil || contract == nil {
		return false
	}

	for _, loc := range contract.Location {
		if loc == nil || loc.ChannelID == "" {
			continue
		}

		ch, err := client.Channel(loc.ChannelID)
		if err != nil || ch == nil {
			continue
		}

		if ch.IsThread {
			return true
		}
	}

	return false
}

func getContractThreadCreatedAtFromLastMessageID(client dc.Client, contract *Contract) (time.Time, bool) {
	if client == nil || contract == nil {
		return time.Time{}, false
	}

	var earliest time.Time
	found := false

	for _, loc := range contract.Location {
		if loc == nil || loc.ChannelID == "" {
			continue
		}

		ch, err := client.Channel(loc.ChannelID)
		if err != nil || ch == nil || !ch.IsThread || ch.LastMessageID == "" {
			continue
		}

		createdAt, err := dc.SnowflakeTimestamp(ch.LastMessageID)
		if err != nil {
			continue
		}

		if !found || createdAt.Before(earliest) {
			earliest = createdAt
			found = true
		}
	}

	return earliest, found
}

// ArchiveContracts will set a contract state to Archive if it is older than 5 days
func ArchiveContracts(client dc.Client) {

	var finishHash []string
	currentTime := time.Now()
	predictedContracts := CreatePredictedContract()
	var predictedIDs []string
	for _, p := range predictedContracts {
		predictedIDs = append(predictedIDs, p.ID)
		predictedIDs = append(predictedIDs, p.PredictionsList...)
	}

	ContractsMutex.RLock()
	for _, contract := range Contracts {
		if contract.State == ContractStateSignup {
			if isPredictedPastContract(contract) {
				createdAt := contract.StartTime
				if threadCreatedAt, ok := getContractThreadCreatedAtFromLastMessageID(client, contract); ok && !threadCreatedAt.IsZero() {
					if createdAt.IsZero() || threadCreatedAt.Before(createdAt) {
						createdAt = threadCreatedAt
					}
				}
				if !createdAt.IsZero() && currentTime.After(createdAt.Add(predictedPastContractMaxDuration)) {
					log.Println("Archiving predicted past contract (3-week limit): ", contract.ContractID, " / ", contract.CoopID)
					changeContractState(contract, ContractStateArchive)
					finishHash = append(finishHash, contract.ContractHash)
					continue
				}
				if !contractHasValidThread(client, contract) {
					log.Println("Archiving predicted past contract (invalid thread): ", contract.ContractID, " / ", contract.CoopID)
					changeContractState(contract, ContractStateArchive)
					finishHash = append(finishHash, contract.ContractHash)
					continue
				}
				continue
			}

			isPredicted := false
			for _, pid := range predictedIDs {
				if contract.ContractID == pid {
					isPredicted = true
					break
				}
			}
			if isPredicted {
				continue
			}
		}

		hasValidThread := contractHasValidThread(client, contract)

		// If the contract thread is no longer valid, archive immediately.
		if !hasValidThread {
			log.Println("Archiving contract (invalid thread): ", contract.ContractID, " / ", contract.CoopID)
			changeContractState(contract, ContractStateArchive)
			finishHash = append(finishHash, contract.ContractHash)
			continue
		}

		// For signup contracts, archive at contract expiration when available.
		// If contract metadata is unavailable, fall back to a 3-week thread-age backstop.
		if contract.State == ContractStateSignup {
			eiContract, found := ei.EggIncContractsAll[contract.ContractID]
			if found && !eiContract.ValidUntil.IsZero() {
				if currentTime.After(eiContract.ValidUntil) {
					log.Println("Archiving signup contract (contract expiration): ", contract.ContractID, " / ", contract.CoopID)
					changeContractState(contract, ContractStateArchive)
					finishHash = append(finishHash, contract.ContractHash)
					continue
				}
			} else {
				if threadCreatedAt, ok := getContractThreadCreatedAtFromLastMessageID(client, contract); ok {
					if currentTime.After(threadCreatedAt.Add(signupThreadBackstopDuration)) {
						log.Println("Archiving signup contract (3-week backstop):", contract.ContractID, " / ", contract.CoopID)
						changeContractState(contract, ContractStateArchive)
						finishHash = append(finishHash, contract.ContractHash)
						continue
					}
				}
			}

			// Signup contracts with valid durations continue to stay active.
			continue
		}

		// It's been 3 days since the contract.StartTime and at least 36 hours since the ListInteractionTime
		if currentTime.After(contract.StartTime.Add(3 * 24 * time.Hour)) {
			if currentTime.After(contract.LastInteractionTime.Add(36 * time.Hour)) {
				log.Println("Archiving contract: ", contract.ContractID, " / ", contract.CoopID)
				changeContractState(contract, ContractStateArchive)
				finishHash = append(finishHash, contract.ContractHash)
			}
		}
	}
	ContractsMutex.RUnlock()

	for _, hash := range finishHash {
		_ = finishContractByHash(client, hash)
	}

	// clear finishHash
	ei.ClearCoopStatusCachedData()
}

// UpdateContractTime will update the contract start time and estimated duration
func UpdateContractTime(contractID string, coopID string, startTime, endTime time.Time, contractDurationSeconds float64) {
	// Update the contract start time and estimated duration
	contract := FindContractByIDs("", contractID, coopID)
	if contract == nil || (contract.State != ContractStateCompleted && contract.State != ContractStateWaiting) {
		return
	}

	// Only update if startTime or EstimatedDuration are different
	newDuration := time.Duration(contractDurationSeconds) * time.Second
	if !contract.StartTime.Equal(startTime) || contract.EstimatedDuration != newDuration {
		contract.StartTime = startTime
		contract.EstimatedDuration = newDuration
		contract.EstimatedEndTime = endTime
		contract.EstimateUpdateTime = time.Now()
	}
}

// GetSlashUploadBannerCommand returns the command definition for uploading a custom banner
func GetSlashUploadBannerCommand(cmd string) *dc.Command {
	command := guildOnlyCommand(cmd, "Upload a custom contract banner for this server (Server Boosters only, auto-fitted to 640x85)")
	command.Options = []dc.Option{
		dc.AttachmentOption{
			Name:        "image",
			Description: "Your custom banner image (PNG, JPG, or GIF, auto-fitted to 640x85)",
		},
	}
	return &command
}

// HandleUploadBannerCommand handles the /upload-banner command
func HandleUploadBannerCommand(client dc.Client, e *dc.CommandEvent) {
	_ = e.Defer(true)

	user := e.User()
	if user == nil {
		_ = e.Followup(dc.Message{
			Content: "Unable to identify the calling user.",
		})
		return
	}

	guildID := e.GuildID()
	isServerOwner := false
	isServerBooster := false

	if guildID != "" {
		guild, err := client.Guild(guildID)
		if err == nil && guild.OwnerID == user.ID {
			isServerOwner = true
		}
		if member := e.Member(); member != nil && member.PremiumSince != nil {
			isServerBooster = true
		}

	}

	if !isServerBooster && !isServerOwner {
		_ = e.Followup(dc.Message{
			Content: "You must be a Server Booster in this server or the Server Owner to upload a custom banner.",
		})
		return
	}

	if !e.HasOption("image") {
		outPath := filepath.Join(config.BannerPath, fmt.Sprintf("banner_%s_%s.png", user.ID, guildID))
		if err := os.Remove(outPath); err != nil && !os.IsNotExist(err) {
			_ = e.Followup(dc.Message{
				Content: "Failed to remove your custom banner.",
			})
			return
		}
		_ = farmerstate.RemoveCustomBanner(user.ID, guildID)
		bottools.RemoveGeneratedBannersForUser(user.ID, guildID)
		_ = e.Followup(dc.Message{
			Content: "Custom banner successfully removed. You will now use standard banners.",
		})
		return
	}

	attachment, ok := e.OptAttachment("image")
	if !ok {
		_ = e.Followup(dc.Message{
			Content: "Failed to read the image attachment.",
		})
		return
	}

	imgBytes, err := bottools.DownloadAttachmentBytesDC(attachment)
	if err != nil {
		_ = e.Followup(dc.Message{
			Content: "Failed to download the image attachment.",
		})
		return
	}

	img, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		_ = e.Followup(dc.Message{
			Content: "Invalid image format. Please upload a valid PNG, JPG, or GIF.",
		})
		return
	}

	pngBytes, feedback, err := bottools.NormalizeBannerImage(img)
	if err != nil {
		_ = e.Followup(dc.Message{
			Content: "Failed to encode the image to PNG.",
		})
		return
	}

	if err := os.MkdirAll(config.BannerPath, 0755); err != nil {
		log.Println("Error creating banner directory:", err)
	}

	outPath := filepath.Join(config.BannerPath, fmt.Sprintf("banner_%s_%s.png", user.ID, guildID))
	if err := os.WriteFile(outPath, pngBytes, 0644); err != nil {
		_ = e.Followup(dc.Message{
			Content: "Failed to save the image on the server.",
		})
		return
	}

	_ = farmerstate.SetCustomBanner(user.ID, guildID, pngBytes)
	message := "Custom banner successfully uploaded and saved! It will be used for your next /contract."
	if feedback != "" {
		message += " " + feedback
	}

	_ = e.Followup(dc.Message{
		Content: message,
	})
}

func getArtifactQualityScore(b *Booster, artType string) int {
	if b == nil {
		return -1
	}
	for _, a := range b.ArtifactSet.Artifacts {
		if a.Type == artType {
			switch a.Quality {
			case "T4L":
				return 8
			case "T4E":
				return 7
			case "T4R":
				return 6
			case "T4C":
				return 5
			case "T3E":
				return 4
			case "T3R":
				return 3
			case "T3C":
				return 2
			case "T2E":
				return 1
			case "T2C":
				return 0
			}
		}
	}
	return -1
}

func getBoosterDeliveryRate(b *Booster) float64 {
	if b == nil {
		return 0
	}
	if b.ArtifactSet.LayRate > 0 && b.ArtifactSet.ShipRate > 0 {
		return math.Min(b.ArtifactSet.LayRate, b.ArtifactSet.ShipRate)
	}
	if b.ArtifactSet.LayRate > 0 {
		return b.ArtifactSet.LayRate
	}
	if b.ArtifactSet.ShipRate > 0 {
		return b.ArtifactSet.ShipRate
	}
	return 0
}
