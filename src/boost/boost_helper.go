package boost

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

const (
	boostHelperComponentPrefix = "boost_helper"
	boostHelperSessionTTL      = 24 * time.Hour
	boostHelperDefaultTokens   = 6
)

type boostHelperSession struct {
	mu                sync.Mutex
	id                string
	callerID          string
	userID            string
	channelID         string
	callerNames       []string
	contractID        string
	coopID            string
	selectedFarmer    string
	showFarmerSelect  bool
	tokensOverride    int
	tokensOverrideSet bool
	currentTokens     int
	lastCoopStatus    *ei.ContractCoopStatusResponse
	lastAPIDuration   time.Duration
	prevScores        map[string]float64
	prevScoresLoaded  bool
	fullyBoosted      bool
	showCsEstimate    bool
	expiresAt         time.Time
}

var (
	boostHelperSessionsMu sync.Mutex
	boostHelperSessions   = make(map[string]*boostHelperSession)

	boostHelperCoopDedupMu    sync.Mutex
	boostHelperCoopDedupCache = make(map[string]boostHelperCoopDedupEntry)

	boostHelperHourlyPollersMu sync.Mutex
	boostHelperHourlyPollers   = make(map[string]struct{})

	getBoostHelperArchives = GetContractArchivesForNames

	getBoostHelperCoopStatus = func(contractID, coopID, eeidOverride string, bypassCache bool) (*ei.ContractCoopStatusResponse, error) {
		var (
			coopStatus *ei.ContractCoopStatusResponse
			err        error
		)
		if bypassCache {
			coopStatus, _, _, err = ei.GetCoopStatusUncached(contractID, coopID, eeidOverride)
		} else {
			coopStatus, _, _, err = ei.GetCoopStatus(contractID, coopID, eeidOverride)
		}
		return coopStatus, err
	}
)

const (
	boostHelperCoopStatusDedupWindow = 5 * time.Second
	boostHelperHourlyPollInterval    = time.Hour
	boostHelperHourlyPollMaxDuration = 72 * time.Hour
)

type boostHelperCoopDedupEntry struct {
	status    *ei.ContractCoopStatusResponse
	err       error
	fetchedAt time.Time
}

func fetchBoostHelperCoopStatusDeduped(contractID, coopID, eeidOverride string, bypassCache bool) (*ei.ContractCoopStatusResponse, error) {
	key := strings.ToLower(strings.TrimSpace(contractID)) + ":" + strings.ToLower(strings.TrimSpace(coopID))
	now := time.Now()

	if !bypassCache {
		boostHelperCoopDedupMu.Lock()
		if entry, ok := boostHelperCoopDedupCache[key]; ok && now.Sub(entry.fetchedAt) < boostHelperCoopStatusDedupWindow {
			boostHelperCoopDedupMu.Unlock()
			return entry.status, entry.err
		}
		boostHelperCoopDedupMu.Unlock()
	}

	status, err := getBoostHelperCoopStatus(contractID, coopID, eeidOverride, bypassCache)

	boostHelperCoopDedupMu.Lock()
	boostHelperCoopDedupCache[key] = boostHelperCoopDedupEntry{
		status:    status,
		err:       err,
		fetchedAt: time.Now(),
	}
	boostHelperCoopDedupMu.Unlock()

	return status, err
}

func ensureBoostHelperHourlyPoll(contractID, coopID, eeidOverride string) {
	cID := strings.TrimSpace(contractID)
	coID := strings.TrimSpace(coopID)
	if cID == "" || coID == "" {
		return
	}
	key := strings.ToLower(cID) + ":" + strings.ToLower(coID)

	boostHelperHourlyPollersMu.Lock()
	if _, exists := boostHelperHourlyPollers[key]; exists {
		boostHelperHourlyPollersMu.Unlock()
		return
	}
	boostHelperHourlyPollers[key] = struct{}{}
	boostHelperHourlyPollersMu.Unlock()

	go func() {
		defer func() {
			boostHelperHourlyPollersMu.Lock()
			delete(boostHelperHourlyPollers, key)
			boostHelperHourlyPollersMu.Unlock()
		}()

		ticker := time.NewTicker(boostHelperHourlyPollInterval)
		defer ticker.Stop()
		deadline := time.Now().Add(boostHelperHourlyPollMaxDuration)

		for range ticker.C {
			if time.Now().After(deadline) {
				return
			}
			if findTrackedContractForBoostHelper("", cID, coID) != nil {
				return
			}
			coopStatus, err := getBoostHelperCoopStatus(cID, coID, eeidOverride, true)
			if err != nil || coopStatus == nil ||
				coopStatus.GetResponseStatus() != ei.ContractCoopStatusResponse_NO_ERROR ||
				len(coopStatus.GetContributors()) == 0 ||
				coopStatus.GetSecondsRemaining() <= 0 {
				return
			}
			eiContract, hasEIContract := ei.GetEggIncContract(cID)
			if hasEIContract {
				tmpSess := &boostHelperSession{contractID: cID, coopID: coID}
				entries := buildBoostHelperContribEntries(tmpSess, coopStatus, nil)
				if areAllCoopContributorsBoosted(eiContract, hasEIContract, nil, entries, coopStatus) &&
					isCoopFullyBoosted(eiContract, nil, entries, coopStatus) {
					return
				}
			}
		}
	}()
}

// GetSlashBoostHelperCommand returns the slash command definition for /boost-helper.
func GetSlashBoostHelperCommand(cmd string) *dc.Command {
	command := anywhereCommand(cmd, "Boost schedule helper for an active contract coop.")
	command.Options = []dc.Option{
		dc.StringOption{
			Name:         "contract-id",
			Description:  "Select an active contract-id",
			Required:     true,
			Autocomplete: true,
		},
		dc.StringOption{
			Name:        "coop-id",
			Description: "Your coop-id",
			Required:    true,
		},
	}
	return &command
}

// HandleBoostHelperAutoComplete provides active contract-id autocomplete choices for /boost-helper.
func HandleBoostHelperAutoComplete(e *dc.AutocompleteEvent) {
	focused, value := e.FocusedOption()
	if focused == "coop-id" {
		handleCoopIDAutoComplete(e, value)
		return
	}

	searchString := strings.ToLower(strings.TrimSpace(value))
	if searchString == "" {
		if opt, ok := e.OptString("contract-id"); ok {
			searchString = strings.ToLower(strings.TrimSpace(opt))
		}
	}

	ei.EggIncContractsMutex.RLock()
	contracts := make([]ei.EggIncContract, len(ei.EggIncContracts))
	copy(contracts, ei.EggIncContracts)
	ei.EggIncContractsMutex.RUnlock()

	sort.SliceStable(contracts, func(i, j int) bool {
		return contracts[i].ValidFrom.After(contracts[j].ValidFrom)
	})

	choices := make([]dc.Choice[string], 0, maxAutocompleteChoices)
	seasonEmote := map[string]string{"winter": "❄️", "spring": "🌷", "summer": "☀️", "fall": "🍂"}

	for _, c := range contracts {
		if c.Predicted {
			continue
		}
		if searchString != "" &&
			!strings.Contains(strings.ToLower(c.ID), searchString) &&
			!strings.Contains(strings.ToLower(c.Name), searchString) {
			continue
		}

		seasonalStr := ""
		if c.SeasonID != "" {
			seasonParts := strings.Split(c.SeasonID, "_")
			if len(seasonParts) > 1 {
				seasonYear := seasonParts[1]
				seasonIcon := seasonParts[0]
				if len(seasonYear) >= 4 {
					seasonalStr = fmt.Sprintf("%s%s", seasonEmote[seasonIcon], seasonYear[2:4])
				} else {
					seasonalStr = seasonEmote[seasonIcon]
				}
			}
		}

		ultra := ""
		if c.Ultra {
			ultra = " -ultra"
		}
		choices = append(choices, dc.Choice[string]{
			Name:  strings.TrimSpace(fmt.Sprintf("%s (%s)%s %s", c.Name, c.ID, ultra, seasonalStr)),
			Value: c.ID,
		})
		if len(choices) >= maxAutocompleteChoices {
			break
		}
	}

	_ = e.RespondChoices(choices)
}

func canonicalizeBoostHelperContractID(raw string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), " ", "")
	if cleaned == "" {
		return ""
	}

	ei.EggIncContractsMutex.RLock()
	defer ei.EggIncContractsMutex.RUnlock()

	if c, ok := ei.EggIncContractsAll[cleaned]; ok && c.ID != "" {
		return c.ID
	}
	for _, c := range ei.EggIncContracts {
		if strings.EqualFold(c.ID, cleaned) {
			return c.ID
		}
	}
	for _, c := range ei.EggIncContractsAll {
		if strings.EqualFold(c.ID, cleaned) {
			return c.ID
		}
	}
	return cleaned
}

func collectCallerDisplayNames(e dc.InteractionEvent) []string {
	var names []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		for _, existing := range names {
			if strings.EqualFold(existing, s) {
				return
			}
		}
		names = append(names, s)
	}
	if e != nil {
		if m := e.Member(); m != nil {
			add(m.Nick)
		}
		if u := e.User(); u != nil {
			add(u.GlobalName)
			add(u.Username)
		}
	}
	return names
}

func newBoostHelperSessionID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func saveBoostHelperSession(sess *boostHelperSession) {
	if sess == nil {
		return
	}
	now := time.Now()
	sess.expiresAt = now.Add(boostHelperSessionTTL)

	boostHelperSessionsMu.Lock()
	defer boostHelperSessionsMu.Unlock()

	for k, existing := range boostHelperSessions {
		if existing == nil || existing.expiresAt.Before(now) {
			delete(boostHelperSessions, k)
		}
	}
	boostHelperSessions[sess.id] = sess
}

func getBoostHelperSession(id string) (*boostHelperSession, bool) {
	boostHelperSessionsMu.Lock()
	defer boostHelperSessionsMu.Unlock()

	sess, ok := boostHelperSessions[id]
	if !ok || sess == nil || sess.expiresAt.Before(time.Now()) {
		if ok {
			delete(boostHelperSessions, id)
		}
		return nil, false
	}
	sess.expiresAt = time.Now().Add(boostHelperSessionTTL)
	return sess, true
}

// HandleBoostHelperCommand handles the /boost-helper slash command.
func HandleBoostHelperCommand(e *dc.CommandEvent) {
	if !CheckCoopStatusPermission(e, ei.CoopStatusFixEnabled != nil && ei.CoopStatusFixEnabled()) {
		return
	}

	var contractID, coopID string
	if opt, ok := e.OptString("contract-id"); ok {
		contractID = canonicalizeBoostHelperContractID(opt)
	}
	if opt, ok := e.OptString("coop-id"); ok {
		coopID = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(opt), " ", ""))
	}

	if contractID == "" || coopID == "" {
		_ = e.Respond(dc.Message{
			Ephemeral: true,
			Content:   "Please provide both a valid `contract-id` and `coop-id`.",
		})
		return
	}

	_ = e.Defer(true)

	effectiveUserID := farmerstate.GetEffectiveUserID(e.UserID(), e.ChannelID())
	sess := &boostHelperSession{
		id:          newBoostHelperSessionID(),
		callerID:    e.UserID(),
		userID:      effectiveUserID,
		channelID:   e.ChannelID(),
		callerNames: collectCallerDisplayNames(e),
		contractID:  contractID,
		coopID:      coopID,
	}

	sess.mu.Lock()
	components, files := fetchAndRenderBoostHelper(sess, false)
	sess.mu.Unlock()
	saveBoostHelperSession(sess)

	msg, err := e.FollowupMessage(dc.Message{
		Ephemeral:  true,
		Components: components,
		Files:      files,
	})
	if err != nil {
		log.Printf("boost-helper followup error: %v", err)
		_ = e.Followup(dc.Message{
			Ephemeral: true,
			Content:   "Unable to display boost helper. Please try running `/boost-helper` again.",
		})
		return
	}

	maybeEnrichBoostHelperArchivesAsync(sess, func(updated []dc.LayoutComponent, updatedFiles []dc.File) {
		if msg != nil && msg.ID != "" {
			_ = e.EditFollowup(msg.ID, dc.Message{Components: updated, Files: updatedFiles})
		} else {
			_ = e.EditResponse(dc.Message{Ephemeral: true, Components: updated, Files: updatedFiles})
		}
	})
}

// HandleBoostHelperButtons handles refresh, token adjustment, farmer selection, and close interactions for /boost-helper.
func HandleBoostHelperButtons(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 2 {
		_ = e.Respond(dc.Message{
			Ephemeral: true,
			Content:   "Invalid boost-helper action. Please run `/boost-helper` again.",
		})
		return
	}

	action := parts[1]
	ephemeral := e.MessageIsEphemeral()

	if action == "close" {
		_ = e.Update(dc.Message{
			Ephemeral:  ephemeral,
			Components: e.MessageComponentsWithoutActionRows(),
		})
		return
	}

	sessionID := ""
	if len(parts) >= 3 {
		sessionID = parts[2]
	}

	sess, ok := getBoostHelperSession(sessionID)
	if !ok {
		if len(parts) >= 5 && parts[3] != "" && parts[4] != "" {
			sess = &boostHelperSession{
				id:            sessionID,
				callerID:      e.UserID(),
				userID:        farmerstate.GetEffectiveUserID(e.UserID(), e.ChannelID()),
				channelID:     e.ChannelID(),
				callerNames:   collectCallerDisplayNames(e),
				contractID:    canonicalizeBoostHelperContractID(parts[3]),
				coopID:        strings.ToLower(parts[4]),
				currentTokens: boostHelperDefaultTokens,
			}
			if sess.id == "" {
				sess.id = newBoostHelperSessionID()
			}
		} else {
			_ = e.Respond(dc.Message{
				Ephemeral: true,
				Content:   "This boost-helper session has expired. Please run `/boost-helper` again.",
			})
			return
		}
	}

	if sess.callerID != "" && e.UserID() != sess.callerID && e.UserID() != sess.userID {
		_ = e.Respond(dc.Message{
			Ephemeral: true,
			Content:   "Only the original caller can use these controls.",
		})
		return
	}

	switch action {
	case "refresh":
		_ = e.DeferUpdate()
		sess.mu.Lock()
		components, files := fetchAndRenderBoostHelper(sess, true)
		sess.mu.Unlock()
		saveBoostHelperSession(sess)
		if err := e.EditResponse(dc.Message{
			Ephemeral:  ephemeral,
			Components: components,
			Files:      files,
		}); err != nil {
			log.Printf("boost-helper refresh edit error: %v", err)
			_ = e.Followup(dc.Message{
				Ephemeral:  true,
				Components: components,
				Files:      files,
			})
			return
		}
		maybeEnrichBoostHelperArchivesAsync(sess, func(updated []dc.LayoutComponent, updatedFiles []dc.File) {
			_ = e.EditResponse(dc.Message{Ephemeral: ephemeral, Components: updated, Files: updatedFiles})
		})

	case "tok_sub", "tok_add":
		sess.mu.Lock()
		base := sess.currentTokens
		if base <= 0 && !sess.tokensOverrideSet {
			base = boostHelperDefaultTokens
		}
		if action == "tok_sub" {
			sess.tokensOverride = max(0, base-1)
		} else {
			sess.tokensOverride = min(12, base+1)
		}
		sess.tokensOverrideSet = true

		if sess.lastCoopStatus == nil {
			_ = e.DeferUpdate()
			components, files := fetchAndRenderBoostHelper(sess, false)
			sess.mu.Unlock()
			saveBoostHelperSession(sess)
			_ = e.EditResponse(dc.Message{
				Ephemeral:  ephemeral,
				Components: components,
				Files:      files,
			})
			return
		}

		components, files := renderBoostHelperFromStatus(sess, sess.lastCoopStatus)
		sess.mu.Unlock()
		saveBoostHelperSession(sess)
		_ = e.Update(dc.Message{
			Ephemeral:  ephemeral,
			Components: components,
			Files:      files,
		})

	case "toggle_cs":
		sess.mu.Lock()
		sess.showCsEstimate = !sess.showCsEstimate
		if sess.lastCoopStatus == nil {
			_ = e.DeferUpdate()
			components, files := fetchAndRenderBoostHelper(sess, false)
			sess.mu.Unlock()
			saveBoostHelperSession(sess)
			_ = e.EditResponse(dc.Message{
				Ephemeral:  ephemeral,
				Components: components,
				Files:      files,
			})
			return
		}

		components, files := renderBoostHelperFromStatus(sess, sess.lastCoopStatus)
		sess.mu.Unlock()
		saveBoostHelperSession(sess)
		_ = e.Update(dc.Message{
			Ephemeral:  ephemeral,
			Components: components,
			Files:      files,
		})

	case "farmer":
		vals := e.Values()
		if len(vals) == 0 {
			return
		}
		sess.mu.Lock()
		sess.selectedFarmer = vals[0]
		sess.showFarmerSelect = true
		sess.tokensOverrideSet = false

		if sess.lastCoopStatus == nil {
			_ = e.DeferUpdate()
			components, files := fetchAndRenderBoostHelper(sess, false)
			sess.mu.Unlock()
			saveBoostHelperSession(sess)
			_ = e.EditResponse(dc.Message{
				Ephemeral:  ephemeral,
				Components: components,
				Files:      files,
			})
			return
		}

		components, files := renderBoostHelperFromStatus(sess, sess.lastCoopStatus)
		sess.mu.Unlock()
		saveBoostHelperSession(sess)
		_ = e.Update(dc.Message{
			Ephemeral:  ephemeral,
			Components: components,
			Files:      files,
		})

	default:
		_ = e.Respond(dc.Message{
			Ephemeral: true,
			Content:   "Unknown boost-helper action. Please run `/boost-helper` again.",
		})
	}
}

func fetchAndRenderBoostHelper(sess *boostHelperSession, bypassCache bool) ([]dc.LayoutComponent, []dc.File) {
	eeidOverride := farmerstate.GetMiscSettingString(sess.userID, "encrypted_ei_id")
	if eeidOverride == "" && sess.callerID != "" && sess.callerID != sess.userID {
		eeidOverride = farmerstate.GetMiscSettingString(sess.callerID, "encrypted_ei_id")
	}

	apiStart := time.Now()
	coopStatus, err := fetchBoostHelperCoopStatusDeduped(sess.contractID, sess.coopID, eeidOverride, bypassCache)
	apiDuration := time.Since(apiStart)
	sess.lastAPIDuration = apiDuration

	if err != nil {
		return []dc.LayoutComponent{
			dc.TextDisplay{
				Content: fmt.Sprintf("Unable to fetch coop status for **%s/%s**: %v", sess.contractID, sess.coopID, err),
			},
			buildBoostHelperButtons(sess, true),
		}, nil
	}
	if coopStatus == nil {
		return []dc.LayoutComponent{
			dc.TextDisplay{
				Content: fmt.Sprintf("No coop status data returned for **%s/%s**.", sess.contractID, sess.coopID),
			},
			buildBoostHelperButtons(sess, true),
		}, nil
	}
	if coopStatus.GetResponseStatus() != ei.ContractCoopStatusResponse_NO_ERROR {
		statusName := ei.ContractCoopStatusResponse_ResponseStatus_name[int32(coopStatus.GetResponseStatus())]
		if statusName == "" {
			statusName = coopStatus.GetResponseStatus().String()
		}
		return []dc.LayoutComponent{
			dc.TextDisplay{
				Content: fmt.Sprintf("Coop status query for **%s/%s** returned `%s`.", sess.contractID, sess.coopID, statusName),
			},
			buildBoostHelperButtons(sess, true),
		}, nil
	}

	if actualCoopID := strings.TrimSpace(coopStatus.GetCoopIdentifier()); actualCoopID != "" {
		sess.coopID = actualCoopID
	}
	sess.lastCoopStatus = coopStatus

	components, files := renderBoostHelperFromStatus(sess, coopStatus)
	if !sess.fullyBoosted && findTrackedContractForBoostHelper(sess.channelID, sess.contractID, sess.coopID) == nil {
		ensureBoostHelperHourlyPoll(sess.contractID, sess.coopID, eeidOverride)
	}
	return components, files
}

type boostHelperContribEntry struct {
	key       string
	rawName   string
	normName  string
	discordID string
	matchTier int // 1 = exact primary, 2 = linked alt / tracked contract, 3 = Discord display name, 0 = unmatched
	contrib   *ei.ContractCoopStatusResponse_ContributionInfo
}

func findTrackedContractForBoostHelper(channelID, contractID, coopID string) *Contract {
	if c := FindContractByIDs(channelID, contractID, coopID); c != nil {
		return c
	}
	ContractsMutex.RLock()
	defer ContractsMutex.RUnlock()
	for _, c := range Contracts {
		if c != nil && strings.EqualFold(c.ContractID, contractID) && strings.EqualFold(c.CoopID, coopID) {
			return c
		}
	}
	return nil
}

func buildBoostHelperContribEntries(sess *boostHelperSession, coopStatus *ei.ContractCoopStatusResponse, tracked *Contract) []boostHelperContribEntry {
	var entries []boostHelperContribEntry
	if coopStatus == nil {
		return entries
	}

	userID := sess.userID
	primaryIGN := strings.TrimSpace(farmerstate.GetMiscSettingString(userID, "ei_ign"))
	primaryEggName := strings.TrimSpace(farmerstate.GetEggIncName(userID))

	type trackedBoosterNames struct {
		uid   string
		isAlt bool
		names []string
	}
	var trackedUserBoosters []trackedBoosterNames
	if tracked != nil && userID != "" {
		tracked.mutex.Lock()
		for uid, b := range tracked.Boosters {
			if b == nil {
				continue
			}
			if uid == userID || b.AltController == userID {
				ign := strings.TrimSpace(farmerstate.GetMiscSettingString(uid, "ei_ign"))
				trackedUserBoosters = append(trackedUserBoosters, trackedBoosterNames{
					uid:   uid,
					isAlt: uid != userID || b.IsAlt,
					names: []string{ign, strings.TrimSpace(b.Name), strings.TrimSpace(b.Nick), strings.TrimSpace(b.UserName)},
				})
			}
		}
		tracked.mutex.Unlock()
	}

	seenKeys := make(map[string]int)
	for idx, c := range coopStatus.GetContributors() {
		if c == nil || c.GetUserName() == "[departed]" {
			continue
		}
		rawName := strings.TrimSpace(c.GetUserName())
		normName := strings.TrimSpace(ei.NormalizePlayerNameForDisplay(rawName))
		if normName == "" {
			normName = fmt.Sprintf("Farmer %d", idx+1)
		}

		baseKey := rawName
		if baseKey == "" {
			baseKey = fmt.Sprintf("idx:%d", idx)
		}
		seenKeys[baseKey]++
		key := baseKey
		if seenKeys[baseKey] > 1 {
			key = fmt.Sprintf("%s:%d", baseKey, seenKeys[baseKey])
		}
		if len(key) > 90 {
			key = fmt.Sprintf("idx:%d", idx)
		}

		matchedDiscordID := ""
		tier := 0

		if rawName != "" {
			if exactID, err := farmerstate.GetDiscordUserIDFromEiIgnExact(rawName); err == nil && exactID != "" {
				matchedDiscordID = exactID
				if exactID == userID {
					tier = 1
				}
			}
			if tier == 0 && userID != "" {
				if (primaryIGN != "" && (strings.EqualFold(primaryIGN, rawName) || strings.EqualFold(primaryIGN, normName))) ||
					(primaryEggName != "" && (strings.EqualFold(primaryEggName, rawName) || strings.EqualFold(primaryEggName, normName))) {
					tier = 1
					if matchedDiscordID == "" {
						matchedDiscordID = userID
					}
				}
			}
			if tier == 0 && userID != "" {
				if collapsedID, err := farmerstate.GetDiscordUserIDFromEiIgn(rawName); err == nil && collapsedID == userID {
					tier = 2
					if matchedDiscordID == "" {
						matchedDiscordID = userID
					}
				} else if eggID, err := farmerstate.GetDiscordUserIDFromEggIncName(rawName); err == nil && eggID == userID {
					tier = 2
					if matchedDiscordID == "" {
						matchedDiscordID = userID
					}
				}
			}
			if tier == 0 {
				for _, tb := range trackedUserBoosters {
					for _, candidate := range tb.names {
						if candidate != "" && (strings.EqualFold(candidate, rawName) || strings.EqualFold(candidate, normName)) {
							if tb.isAlt {
								tier = 2
							} else {
								tier = 1
							}
							if matchedDiscordID == "" {
								matchedDiscordID = tb.uid
							}
							break
						}
					}
					if tier > 0 {
						break
					}
				}
			}
			if tier == 0 {
				for _, callerName := range sess.callerNames {
					if strings.EqualFold(callerName, rawName) || strings.EqualFold(callerName, normName) {
						tier = 3
						if matchedDiscordID == "" {
							matchedDiscordID = userID
						}
						break
					}
				}
			}
		}

		entries = append(entries, boostHelperContribEntry{
			key:       key,
			rawName:   rawName,
			normName:  normName,
			discordID: matchedDiscordID,
			matchTier: tier,
			contrib:   c,
		})
	}

	return entries
}

func extractActiveBoostTokenCost(activeBoosts []*ei.Backup_ActiveBoost) (int, bool) {
	if len(activeBoosts) == 0 {
		return 0, false
	}
	cost := 0
	hasPaid := false
	for _, ab := range activeBoosts {
		if ab == nil {
			continue
		}
		if ab.TimeRemaining != nil && ab.GetTimeRemaining() <= 0 {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(ab.GetBoostId())) {
		case "tachyon_prism_purple", "tachyon_prism_purple_v2", "tachyon_prism_purple_big":
			cost += 2
			hasPaid = true
		case "tachyon_prism_orange", "tachyon_prism_orange_big":
			cost += 4
			hasPaid = true
		case "boost_beacon_blue":
			cost += 1
			hasPaid = true
		case "boost_beacon_blue_big":
			cost += 2
			hasPaid = true
		case "boost_beacon_purple":
			cost += 4
			hasPaid = true
		case "boost_beacon_orange":
			cost += 8
			hasPaid = true
		}
	}
	return cost, hasPaid
}

func cloneBoosterArtifactSet(src ArtifactSet) ArtifactSet {
	dst := src
	if len(src.Artifacts) > 0 {
		dst.Artifacts = make([]ei.Artifact, len(src.Artifacts))
		copy(dst.Artifacts, src.Artifacts)
	}
	return dst
}

func formatBoostHelperCoopHeader(contractID, coopID string, eiContract ei.EggIncContract, hasEIContract bool, coopStatus *ei.ContractCoopStatusResponse) string {
	carpetLink := fmt.Sprintf("https://eicoop-carpet.netlify.app/%s/%s", contractID, coopID)
	var prefix strings.Builder
	if coopStatus != nil && coopStatus.GetGrade() != ei.Contract_GRADE_UNSET {
		grade := int(coopStatus.GetGrade())
		if gradeEmoji := ei.GetBotEmojiMarkdown("contract_grade_" + ei.GetContractGradeString(grade)); gradeEmoji != "" {
			prefix.WriteString(gradeEmoji)
			prefix.WriteByte(' ')
		}
	}
	if hasEIContract && eiContract.EggName != "" {
		if eggEmoji := ei.FindEggEmoji(eiContract.EggName); eggEmoji != "" {
			prefix.WriteString(eggEmoji)
			prefix.WriteByte(' ')
		}
	}
	if hasEIContract && eiContract.Name != "" {
		return fmt.Sprintf("%s**%s** (`%s`)/[**%s**](%s)", prefix.String(), eiContract.Name, contractID, coopID, carpetLink)
	}
	return fmt.Sprintf("%s`%s`/[**%s**](%s)", prefix.String(), contractID, coopID, carpetLink)
}

func renderBoostHelperFromStatus(sess *boostHelperSession, coopStatus *ei.ContractCoopStatusResponse) ([]dc.LayoutComponent, []dc.File) {
	tracked := findTrackedContractForBoostHelper(sess.channelID, sess.contractID, sess.coopID)
	entries := buildBoostHelperContribEntries(sess, coopStatus, tracked)
	eiContract, hasEIContract := ei.GetEggIncContract(sess.contractID)
	coopHeader := formatBoostHelperCoopHeader(sess.contractID, sess.coopID, eiContract, hasEIContract, coopStatus)

	if len(entries) == 0 {
		return []dc.LayoutComponent{
			dc.TextDisplay{
				Content: fmt.Sprintf("%s\nNo active farmers found in coop **%s/%s**.", coopHeader, sess.contractID, sess.coopID),
			},
			buildBoostHelperButtons(sess, true),
		}, nil
	}

	var matchedIndices []int
	bestIdx := -1
	bestTier := 99
	for i, ent := range entries {
		if ent.matchTier > 0 {
			matchedIndices = append(matchedIndices, i)
			if ent.matchTier < bestTier {
				bestTier = ent.matchTier
				bestIdx = i
			}
		}
	}

	selectedIdx := -1
	if sess.selectedFarmer != "" {
		for i, ent := range entries {
			if ent.key == sess.selectedFarmer || (ent.rawName != "" && strings.EqualFold(ent.rawName, sess.selectedFarmer)) {
				selectedIdx = i
				break
			}
		}
	}
	if selectedIdx == -1 {
		if bestIdx != -1 {
			selectedIdx = bestIdx
		} else if len(entries) == 1 {
			selectedIdx = 0
		}
	}

	if len(matchedIndices) > 1 || selectedIdx == -1 {
		sess.showFarmerSelect = true
	}

	if selectedIdx >= 0 {
		sess.selectedFarmer = entries[selectedIdx].key
	}

	virtualContract := &Contract{
		ContractID:      sess.contractID,
		CoopID:          sess.coopID,
		CoopSize:        len(entries),
		Boosters:        make(map[string]*Booster, len(entries)),
		LastAPIDuration: sess.lastAPIDuration,
	}
	if tracked != nil {
		tracked.mutex.Lock()
		if tracked.TokenStr != "" {
			virtualContract.TokenStr = tracked.TokenStr
		}
		tracked.mutex.Unlock()
	}

	entryBoosters := make([]*Booster, len(entries))
	entryHasPaidBoost := make([]bool, len(entries))
	usedUIDs := make(map[string]bool, len(entries))

	for i, ent := range entries {
		bUID := ent.discordID
		if bUID == "" || usedUIDs[bUID] {
			if i == selectedIdx && sess.userID != "" && ent.matchTier > 0 && !usedUIDs[sess.userID] {
				bUID = sess.userID
			} else {
				bUID = fmt.Sprintf("coop-farmer-%d", i)
			}
		}
		usedUIDs[bUID] = true

		b := &Booster{
			UserID:          bUID,
			Name:            ent.normName,
			Nick:            ent.normName,
			TokensWanted:    boostHelperDefaultTokens,
			LastAPIDuration: sess.lastAPIDuration,
		}

		if tracked != nil {
			tracked.mutex.Lock()
			if tb := tracked.Boosters[bUID]; tb != nil {
				if tb.TokensWanted > 0 {
					b.TokensWanted = tb.TokensWanted
				}
				b.Register = tb.Register
				b.BoostState = tb.BoostState
				b.EndTime = tb.EndTime
				b.IHRRate = tb.IHRRate
				b.TECount = tb.TECount
				b.IsAlt = tb.IsAlt
				b.IsHelper = tb.IsHelper
				b.BoostRole = tb.BoostRole
				b.ArtifactSet = cloneBoosterArtifactSet(tb.ArtifactSet)
			}
			tracked.mutex.Unlock()
		}

		if ent.contrib.GetEot() > 0 {
			b.TECount = int(ent.contrib.GetEot())
		}

		deflArt := extractContributorDeflector(ent.contrib)
		setBoosterDeflectorArtifact(b, deflArt)
		updateBoosterArtifactsFromFarmInfo(b, ent.contrib)
		applyContributorBoostAndPop(b, ent.contrib)

		var activeBoosts []*ei.Backup_ActiveBoost
		if fi := ent.contrib.GetFarmInfo(); fi != nil {
			activeBoosts = fi.GetActiveBoosts()
		}
		paidTokenCost, hasPaidBoost := extractActiveBoostTokenCost(activeBoosts)
		entryHasPaidBoost[i] = hasPaidBoost
		if hasPaidBoost {
			b.TokensWanted = paidTokenCost
			if b.VerifiedBoostMulti > 0 {
				b.VerifiedBoostOverride = true
			}
		} else if i == selectedIdx && sess.tokensOverrideSet {
			b.TokensWanted = sess.tokensOverride
		}

		virtualContract.Boosters[bUID] = b
		virtualContract.Order = append(virtualContract.Order, bUID)
		entryBoosters[i] = b
	}

	now := time.Now()
	allBoosted := areAllCoopContributorsBoosted(eiContract, hasEIContract, tracked, entries, coopStatus)
	fullyBoostedForCS := allBoosted && hasEIContract && isCoopFullyBoosted(eiContract, tracked, entries, coopStatus)
	sess.fullyBoosted = fullyBoostedForCS

	var secondaryComps []dc.LayoutComponent
	var secondaryFiles []dc.File
	if fullyBoostedForCS {
		secondaryComps, secondaryFiles, _ = buildBoostHelperCsEstimateText(sess, eiContract, tracked, coopStatus)
	} else {
		if !allBoosted {
			if secText := buildRemainingCoopBoostEstimatesText(sess, eiContract, hasEIContract, tracked, virtualContract, entries, entryBoosters, entryHasPaidBoost, selectedIdx, coopStatus, now); secText != "" {
				secondaryComps = []dc.LayoutComponent{dc.TextDisplay{Content: secText}}
			}
		}
		if sess.showCsEstimate && hasEIContract {
			if csComps, csFiles, ok := buildBoostHelperCsEstimateText(sess, eiContract, tracked, coopStatus); ok {
				secondaryComps = append(secondaryComps, csComps...)
				secondaryFiles = append(secondaryFiles, csFiles...)
			}
		}
	}

	if selectedIdx == -1 {
		prompt := fmt.Sprintf("%s\n## 🚀 Boost Helper\nCould not automatically match your Discord account to a farmer in this coop.\nSelect your Egg, Inc. farmer below to view your personalized boost schedule:",
			coopHeader)
		var comps []dc.LayoutComponent
		comps = append(comps, dc.TextDisplay{Content: prompt})
		if len(secondaryComps) > 0 {
			comps = append(comps, dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall})
			comps = append(comps, secondaryComps...)
		}
		if selectRow, ok := buildBoostHelperFarmerSelectRow(sess, entries, -1); ok {
			comps = append(comps, selectRow)
		}
		comps = append(comps, buildBoostHelperButtons(sess, true))
		return comps, secondaryFiles
	}

	targetEntry := entries[selectedIdx]
	targetBooster := entryBoosters[selectedIdx]

	if targetEntry.matchTier == 1 && !sess.showFarmerSelect && sess.userID != "" {
		targetBooster.Mention = "<@" + sess.userID + ">"
	} else {
		targetBooster.Mention = ""
		targetBooster.Nick = targetEntry.normName
	}

	modHab := 1.0
	if hasEIContract && eiContract.ModifierHabCap > 0 {
		modHab = eiContract.ModifierHabCap
	}

	sched := calculateBoostSchedule(virtualContract, targetBooster, now)
	sess.currentTokens = sched.Tokens
	var targetPopFull bool
	if sched.MaxShippingPopulation > 0 {
		targetPopFull = sched.CurrentPopulation >= 0.99*sched.MaxShippingPopulation
	} else {
		targetPopFull = isContributorAppearBoosted(targetEntry.contrib, modHab)
	}

	var components []dc.LayoutComponent
	scheduleMsg := coopHeader + "\n" + formatBoostScheduleWithOptions(virtualContract, targetBooster, sched, !targetPopFull)
	components = append(components, dc.TextDisplay{Content: scheduleMsg})
	if len(secondaryComps) > 0 {
		components = append(components, dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall})
		components = append(components, secondaryComps...)
	}
	if sess.showFarmerSelect && len(entries) > 1 {
		if selectRow, ok := buildBoostHelperFarmerSelectRow(sess, entries, selectedIdx); ok {
			components = append(components, selectRow)
		}
	}
	disableTokens := targetPopFull || sched.BoostsVerified || allBoosted
	if !disableTokens {
		components = append(components, dc.TextDisplay{
			Content: "-# Use **-1 Token** / **+1 Token** to preview the boost schedule with a different token count (0–12).",
		})
	}
	components = append(components, buildBoostHelperButtonRows(sess, disableTokens)...)
	return components, secondaryFiles
}

func isContributorAppearBoosted(contrib *ei.ContractCoopStatusResponse_ContributionInfo, modHab float64) bool {
	if contrib == nil {
		return false
	}
	if modHab <= 0 {
		modHab = 1.0
	}

	pop := 0.0
	cap := 0.0
	pp := contrib.GetProductionParams()
	if pp != nil {
		if pp.GetFarmPopulation() > pop {
			pop = pp.GetFarmPopulation()
		}
		if pp.GetFarmCapacity() > cap {
			cap = pp.GetFarmCapacity()
		}
	}

	var activeBoosts []*ei.Backup_ActiveBoost
	if fi := contrib.GetFarmInfo(); fi != nil {
		var habPop, habCap uint64
		for _, hp := range fi.GetHabPopulation() {
			habPop += hp
		}
		for _, hc := range fi.GetHabCapacity() {
			habCap += hc
		}
		if float64(habPop) > pop {
			pop = float64(habPop)
		}
		if float64(habCap) > cap {
			cap = float64(habCap)
		}
		activeBoosts = fi.GetActiveBoosts()
	}

	minBoostedPop := 1_000_000_000.0 * modHab
	if pop < minBoostedPop {
		return false
	}

	// 1. Habs are >= 95% full (with at least 1B * modHab chickens).
	if cap > 0 && pop >= 0.95*cap {
		return true
	}
	// 2. Egg laying rate already saturates >= 95% of max shipping capacity.
	if pp != nil && pp.GetSr() > 0 && pp.GetElr()*pop >= 0.95*pp.GetSr() {
		return true
	}

	_, _, hasActivePaidTachyon := getActivePaidTachyonBoost(activeBoosts)
	// 3. Large post-boost population (>= 10B * modHab) with no active paid tachyon running.
	if !hasActivePaidTachyon && pop >= 10_000_000_000.0*modHab {
		return true
	}
	// 4. Spent >= 4 boost tokens, paid tachyon finished, and population >= 5B * modHab.
	if !hasActivePaidTachyon && contrib.GetBoostTokensSpent() >= 4 && pop >= 5_000_000_000.0*modHab {
		return true
	}

	return false
}

func areAllCoopContributorsBoosted(eiContract ei.EggIncContract, hasEIContract bool, tracked *Contract, entries []boostHelperContribEntry, coopStatus *ei.ContractCoopStatusResponse) bool {
	if coopStatus == nil || len(entries) == 0 {
		return false
	}
	if coopStatus.GetAllGoalsAchieved() || coopStatus.GetSecondsSinceAllGoalsAchieved() > 0 {
		return true
	}

	if tracked != nil {
		tracked.mutex.Lock()
		expectedMembers := len(tracked.Boosters)
		trackedState := tracked.State
		tracked.mutex.Unlock()
		if trackedState != ContractStateCompleted && expectedMembers > len(entries) {
			return false
		}
	}

	modHab := 1.0
	if hasEIContract && eiContract.ModifierHabCap > 0 {
		modHab = eiContract.ModifierHabCap
	}

	for _, ent := range entries {
		if !isContributorAppearBoosted(ent.contrib, modHab) {
			return false
		}
	}
	return true
}

func isCoopFullyBoosted(eiContract ei.EggIncContract, tracked *Contract, entries []boostHelperContribEntry, coopStatus *ei.ContractCoopStatusResponse) bool {
	if coopStatus == nil || len(entries) == 0 || eiContract.ID == "" {
		return false
	}
	if coopStatus.GetGrade() == ei.Contract_GRADE_UNSET {
		return false
	}
	grade := int(coopStatus.GetGrade())
	if grade < 0 || grade >= len(eiContract.Grade) || len(eiContract.Grade[grade].TargetAmount) == 0 {
		return false
	}

	if coopStatus.GetAllGoalsAchieved() || coopStatus.GetSecondsSinceAllGoalsAchieved() > 0 {
		return true
	}

	if !areAllCoopContributorsBoosted(eiContract, true, tracked, entries, coopStatus) {
		return false
	}

	totalRate := 0.0
	for _, ent := range entries {
		totalRate += ent.contrib.GetContributionRate()
	}
	return totalRate > 0
}

func estimateCoopTokenRates(eiContract ei.EggIncContract, hasEIContract bool, tracked *Contract, entries []boostHelperContribEntry, coopStatus *ei.ContractCoopStatusResponse) (coopTPM float64, perPlayerTPM []float64, ggIcon string) {
	minutesPerToken := 60.0
	if hasEIContract && eiContract.MinutesPerToken > 0 {
		minutesPerToken = float64(eiContract.MinutesPerToken)
	} else if tracked != nil {
		tracked.mutex.Lock()
		if tracked.MinutesPerToken > 0 {
			minutesPerToken = float64(tracked.MinutesPerToken)
		}
		tracked.mutex.Unlock()
	}

	gg, ugg, _ := ei.GetGenerousGiftEvent()
	hasUltra := false
	perPlayerTPM = make([]float64, len(entries))
	theoreticalCoopTPM := 0.0
	totalTokensSeen := 0

	for i, ent := range entries {
		giftMult := 1.0
		if gg > 1.0 {
			giftMult = gg
		}
		if ent.contrib.GetCcMember() {
			hasUltra = true
			if ugg > giftMult {
				giftMult = ugg
			}
		}
		pRate := (0.101332 * giftMult) + (1.0 / minutesPerToken)
		perPlayerTPM[i] = pRate
		theoreticalCoopTPM += pRate
		totalTokensSeen += int(ent.contrib.GetBoostTokens() + ent.contrib.GetBoostTokensSpent())
	}

	if gg > 1.0 {
		ggIcon = " " + ei.GetBotEmojiMarkdown("std_gg")
	} else if ugg > 1.0 && hasUltra {
		ggIcon = " " + ei.GetBotEmojiMarkdown("ultra_gg")
	}

	if len(entries) == 0 || theoreticalCoopTPM <= 0 {
		return max(0.05, theoreticalCoopTPM), perPlayerTPM, ggIcon
	}

	timerOnlyCoopTPM := float64(len(entries)) / minutesPerToken
	coopTPM = theoreticalCoopTPM

	var trackedPerPlayerTPM float64
	if tracked != nil {
		tracked.mutex.Lock()
		if len(tracked.TokenLog) >= 3 && tracked.TokensPerMinute > 0 {
			trackedPerPlayerTPM = tracked.TokensPerMinute
		}
		tracked.mutex.Unlock()
	}

	if trackedPerPlayerTPM > 0 {
		observedCoop := trackedPerPlayerTPM * float64(len(entries))
		blended := 0.5*theoreticalCoopTPM + 0.5*observedCoop
		coopTPM = max(timerOnlyCoopTPM, min(2.5*theoreticalCoopTPM, blended))
	} else if hasEIContract && coopStatus != nil && coopStatus.GetGrade() != ei.Contract_GRADE_UNSET {
		grade := int(coopStatus.GetGrade())
		if grade >= 0 && grade < len(eiContract.Grade) && eiContract.Grade[grade].LengthInSeconds > 0 && coopStatus.GetSecondsRemaining() > 0 {
			elapsedMin := (float64(eiContract.Grade[grade].LengthInSeconds) - coopStatus.GetSecondsRemaining()) / 60.0
			if elapsedMin >= 15.0 {
				observedCoop := float64(totalTokensSeen) / elapsedMin
				weight := min(0.7, (elapsedMin-15.0)/45.0)
				blended := (1.0-weight)*theoreticalCoopTPM + weight*observedCoop
				coopTPM = max(timerOnlyCoopTPM, min(2.5*theoreticalCoopTPM, blended))
			}
		}
	}

	scale := coopTPM / theoreticalCoopTPM
	for i := range perPlayerTPM {
		perPlayerTPM[i] *= scale
	}

	return coopTPM, perPlayerTPM, ggIcon
}

func buildRemainingCoopBoostEstimatesText(
	sess *boostHelperSession,
	eiContract ei.EggIncContract,
	hasEIContract bool,
	tracked *Contract,
	virtualContract *Contract,
	entries []boostHelperContribEntry,
	entryBoosters []*Booster,
	entryHasPaidBoost []bool,
	selectedIdx int,
	coopStatus *ei.ContractCoopStatusResponse,
	now time.Time,
) string {
	if len(entries) == 0 || coopStatus == nil {
		return ""
	}

	tokenIcon := boostEmojiMarkdown("token")
	if virtualContract != nil && virtualContract.TokenStr != "" {
		tokenIcon = virtualContract.TokenStr
	}

	modHab := 1.0
	if hasEIContract && eiContract.ModifierHabCap > 0 {
		modHab = eiContract.ModifierHabCap
	}

	trackedOrderIdx := make(map[string]int)
	trackedTokensWanted := make(map[string]bool)
	type missingTrackedBooster struct {
		name         string
		tokensWanted int
		orderPos     int
		booster      *Booster
	}
	var missingBoosters []missingTrackedBooster

	presentUIDs := make(map[string]bool, len(entryBoosters))
	for _, b := range entryBoosters {
		if b != nil && b.UserID != "" {
			presentUIDs[b.UserID] = true
		}
	}

	if tracked != nil {
		tracked.mutex.Lock()
		for pos, uid := range tracked.Order {
			trackedOrderIdx[uid] = pos
			if tb := tracked.Boosters[uid]; tb != nil {
				trackedTokensWanted[uid] = true
				if !presentUIDs[uid] && tb.BoostState != BoostStateBoosted {
					tw := tb.TokensWanted
					if tw <= 0 {
						tw = boostHelperDefaultTokens
					}
					bCopy := &Booster{
						UserID:       tb.UserID,
						Register:     tb.Register,
						Name:         tb.DisplayName(),
						Nick:         tb.DisplayName(),
						TokensWanted: tw,
						IHRRate:      tb.IHRRate,
						TECount:      tb.TECount,
						IsAlt:        tb.IsAlt,
						IsHelper:     tb.IsHelper,
						BoostRole:    tb.BoostRole,
						ArtifactSet:  cloneBoosterArtifactSet(tb.ArtifactSet),
					}
					missingBoosters = append(missingBoosters, missingTrackedBooster{
						name:         tb.DisplayName(),
						tokensWanted: tw,
						orderPos:     pos,
						booster:      bCopy,
					})
				}
			}
		}
		tracked.mutex.Unlock()
	}

	type midBoostItem struct {
		name      string
		curPop    float64
		maxPop    float64
		doneDur   time.Duration
		awaitSync bool
	}
	type waitingItem struct {
		idx          int
		name         string
		heldTokens   int
		targetTokens int
		orderPos     int
		eot          uint32
		boostDur     time.Duration
		startWait    time.Duration
		doneDur      time.Duration
		fromSpare    bool
		notInCoop    bool
	}

	var midItems []midBoostItem
	var waitItems []waitingItem
	boostedCount := 0
	sparePool := 0

	for i, ent := range entries {
		b := entryBoosters[i]
		held := int(ent.contrib.GetBoostTokens())

		if isContributorAppearBoosted(ent.contrib, modHab) {
			boostedCount++
			sparePool += held
			continue
		}

		if entryHasPaidBoost[i] {
			sparePool += held
			sched := calculateBoostSchedule(virtualContract, b, now)
			awaitSync := sched.MaxShippingPopulation > 0 && sched.CurrentPopulation >= 0.99*sched.MaxShippingPopulation
			midItems = append(midItems, midBoostItem{
				name:      ent.normName,
				curPop:    sched.CurrentPopulation,
				maxPop:    sched.MaxShippingPopulation,
				doneDur:   sched.TotalBoostDuration,
				awaitSync: awaitSync,
			})
			continue
		}

		targetTokens := boostHelperDefaultTokens
		if i == selectedIdx && sess != nil && sess.tokensOverrideSet {
			targetTokens = sess.tokensOverride
		} else if b != nil && trackedTokensWanted[b.UserID] {
			targetTokens = b.TokensWanted
		} else if i == selectedIdx && sess != nil && sess.currentTokens > 0 {
			targetTokens = sess.currentTokens
		}

		if held > targetTokens {
			sparePool += held - targetTokens
		}

		planBooster := *b
		planBooster.TokensWanted = targetTokens
		planBooster.VerifiedBoostOverride = false
		planBooster.BoostState = BoostStateUnboosted
		planBooster.EndTime = time.Time{}
		sched := calculateBoostSchedule(virtualContract, &planBooster, now)

		orderPos := 1_000_000 + i
		if pos, ok := trackedOrderIdx[b.UserID]; ok {
			orderPos = pos
		}

		waitItems = append(waitItems, waitingItem{
			idx:          i,
			name:         ent.normName,
			heldTokens:   held,
			targetTokens: targetTokens,
			orderPos:     orderPos,
			eot:          ent.contrib.GetEot(),
			boostDur:     sched.TotalBoostDuration,
		})
	}

	for _, mb := range missingBoosters {
		sched := calculateBoostSchedule(virtualContract, mb.booster, now)
		name := mb.name
		if name == "" {
			name = "Pending Farmer"
		}
		waitItems = append(waitItems, waitingItem{
			idx:          -1,
			name:         name,
			heldTokens:   0,
			targetTokens: mb.tokensWanted,
			orderPos:     mb.orderPos,
			boostDur:     sched.TotalBoostDuration,
			notInCoop:    true,
		})
	}

	if len(midItems) == 0 && len(waitItems) == 0 {
		return ""
	}

	sort.SliceStable(midItems, func(i, j int) bool {
		return midItems[i].doneDur < midItems[j].doneDur
	})

	sort.SliceStable(waitItems, func(i, j int) bool {
		if tracked != nil && waitItems[i].orderPos != waitItems[j].orderPos {
			return waitItems[i].orderPos < waitItems[j].orderPos
		}
		if waitItems[i].notInCoop != waitItems[j].notInCoop {
			return !waitItems[i].notInCoop
		}
		remI := max(0, waitItems[i].targetTokens-waitItems[i].heldTokens)
		remJ := max(0, waitItems[j].targetTokens-waitItems[j].heldTokens)
		if remI != remJ {
			return remI < remJ
		}
		if waitItems[i].eot != waitItems[j].eot {
			return waitItems[i].eot > waitItems[j].eot
		}
		return waitItems[i].orderPos < waitItems[j].orderPos
	})

	coopTPM, perPlayerTPM, ggIcon := estimateCoopTokenRates(eiContract, hasEIContract, tracked, entries, coopStatus)
	isPublicSolo := tracked == nil && (coopStatus.GetPublic() || coopStatus.GetAutoGenerated())
	initialSpare := sparePool

	var maxDoneDur time.Duration
	for _, mi := range midItems {
		if mi.doneDur > maxDoneDur {
			maxDoneDur = mi.doneDur
		}
	}

	var cumFarmWait time.Duration
	for k := range waitItems {
		wi := &waitItems[k]
		ownHeld := min(wi.heldTokens, wi.targetTokens)
		need := max(0, wi.targetTokens-ownHeld)

		if isPublicSolo {
			pTPM := coopTPM / float64(max(1, len(entries)))
			if wi.idx >= 0 && wi.idx < len(perPlayerTPM) && perPlayerTPM[wi.idx] > 0 {
				pTPM = perPlayerTPM[wi.idx]
			}
			if need > 0 && pTPM > 0 {
				wi.startWait = time.Duration((float64(need) / pTPM) * float64(time.Minute))
			}
		} else {
			if need == 0 && !wi.notInCoop {
				wi.startWait = 0
			} else {
				usedSpare := min(sparePool, need)
				sparePool -= usedSpare
				deficit := need - usedSpare
				if deficit == 0 && usedSpare > 0 {
					wi.fromSpare = true
					wi.startWait = cumFarmWait
				} else if deficit > 0 && coopTPM > 0 {
					cumFarmWait += time.Duration((float64(deficit) / coopTPM) * float64(time.Minute))
					wi.startWait = cumFarmWait
				} else {
					wi.startWait = cumFarmWait
				}
			}
		}

		wi.doneDur = wi.startWait + wi.boostDur
		if wi.doneDur > maxDoneDur {
			maxDoneDur = wi.doneDur
		}
	}

	totalRoster := len(entries) + len(missingBoosters)
	var lines []string

	for _, mi := range midItems {
		doneAt := now.Add(mi.doneDur).Unix()
		durStr := bottools.FmtDuration(mi.doneDur.Round(time.Second))
		if mi.awaitSync {
			lines = append(lines, fmt.Sprintf("• **%s:** Boosted offline (awaiting sync) — `~%s` (<t:%d:R>)",
				mi.name, durStr, doneAt))
		} else {
			curStr := ei.FormatEIValue(mi.curPop, map[string]any{"decimals": 2, "trim": true})
			maxStr := ei.FormatEIValue(mi.maxPop, map[string]any{"decimals": 2, "trim": true})
			lines = append(lines, fmt.Sprintf("• **%s:** Boosting now (`%s` / `%s`) — done in `~%s` (<t:%d:R>)",
				mi.name, curStr, maxStr, durStr, doneAt))
		}
	}

	for _, wi := range waitItems {
		doneAt := now.Add(wi.doneDur).Unix()
		doneStr := bottools.FmtDuration(wi.doneDur.Round(time.Second))
		waitStr := bottools.FmtDuration(wi.startWait.Round(time.Second))

		switch {
		case wi.notInCoop:
			lines = append(lines, fmt.Sprintf("• **%s:** Not in coop yet (`0/%d` %s) — est. boost in `~%s`, done in `~%s` (<t:%d:R>)",
				wi.name, wi.targetTokens, tokenIcon, waitStr, doneStr, doneAt))
		case wi.heldTokens >= wi.targetTokens:
			lines = append(lines, fmt.Sprintf("• **%s:** `%d/%d` %s (ready to boost) — done in `~%s` (<t:%d:R>)",
				wi.name, wi.heldTokens, wi.targetTokens, tokenIcon, doneStr, doneAt))
		case wi.startWait <= 0 && wi.fromSpare:
			lines = append(lines, fmt.Sprintf("• **%s:** `%d/%d` %s (spare tokens available) — done in `~%s` (<t:%d:R>)",
				wi.name, wi.heldTokens, wi.targetTokens, tokenIcon, doneStr, doneAt))
		default:
			lines = append(lines, fmt.Sprintf("• **%s:** `%d/%d` %s — est. boost in `~%s`, done in `~%s` (<t:%d:R>)",
				wi.name, wi.heldTokens, wi.targetTokens, tokenIcon, waitStr, doneStr, doneAt))
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "### ⏳ Remaining Coop Boost Estimates (%d/%d boosted)\n", boostedCount, totalRoster)

	const maxDisplayedLines = 10
	if len(lines) <= maxDisplayedLines {
		sb.WriteString(strings.Join(lines, "\n"))
		sb.WriteByte('\n')
	} else {
		headCount := maxDisplayedLines - 1
		sb.WriteString(strings.Join(lines[:headCount], "\n"))
		fmt.Fprintf(&sb, "\n-# ... +%d more farmers ...\n", len(lines)-maxDisplayedLines)
		sb.WriteString(lines[len(lines)-1])
		sb.WriteByte('\n')
	}

	allDoneAt := now.Add(maxDoneDur).Unix()
	allDoneStr := bottools.FmtDuration(maxDoneDur.Round(time.Second))
	fmt.Fprintf(&sb, "**Est. All Boosted:** `~%s` (Done <t:%d:T> • <t:%d:R>)\n", allDoneStr, allDoneAt, allDoneAt)

	if isPublicSolo {
		avgPlayerTPM := coopTPM / float64(max(1, len(entries)))
		fmt.Fprintf(&sb, "-# Guess assumes public solo farming at `%.2f` %s/min/player%s", avgPlayerTPM, tokenIcon, ggIcon)
	} else {
		spareNote := ""
		if initialSpare > 0 {
			spareNote = fmt.Sprintf(" • `%d` spare %s in coop", initialSpare, tokenIcon)
		}
		fmt.Fprintf(&sb, "-# Guess assumes pooled tokens at `%.2f` %s/min across coop%s%s", coopTPM, tokenIcon, ggIcon, spareNote)
	}

	return sb.String()
}

func buildBoostHelperCsEstimateText(sess *boostHelperSession, eiContract ei.EggIncContract, tracked *Contract, coopStatus *ei.ContractCoopStatusResponse) ([]dc.LayoutComponent, []dc.File, bool) {
	summaryStr, fields, contractScore := computeCoopStatusTeamwork(sess.channelID, sess.contractID, sess.coopID, eiContract, coopStatus, time.Now(), "", false)
	if fields == nil || len(contractScore.playerParamters) == 0 {
		return nil, nil, false
	}

	rows := buildProjectedScoreRows(contractScore)

	var prevMap map[string]float64
	if len(sess.prevScores) > 0 {
		prevMap = make(map[string]float64, len(sess.prevScores))
		for k, v := range sess.prevScores {
			prevMap[k] = v
		}
	}

	if tracked != nil {
		tracked.mutex.Lock()
		for _, b := range tracked.Boosters {
			if b != nil && b.PreviousScore > 0 && b.Name != "" {
				key := strings.ToLower(strings.TrimSpace(b.Name))
				if prevMap == nil {
					prevMap = make(map[string]float64)
				}
				if _, exists := prevMap[key]; !exists {
					prevMap[key] = b.PreviousScore
				}
			}
		}
		tracked.mutex.Unlock()
	}

	anyDiffs := false
	if len(prevMap) > 0 {
		for idx := range rows {
			key := strings.ToLower(strings.TrimSpace(rows[idx].name))
			if prev, ok := prevMap[key]; ok && prev > 0 {
				dv := int64(math.Round(float64(rows[idx].cxp) - prev))
				rows[idx].diffVal = dv
				rows[idx].diffStr = fmt.Sprintf("%+d", dv)
				rows[idx].diffOK = true
				anyDiffs = true
			}
		}
	}

	srMode := true
	title := "## Projected SR Scores"

	header := title + "\n" + strings.TrimSpace(summaryStr)
	imgBytes, imgErr := RenderScoreTableImage(rows, srMode, anyDiffs)
	if imgErr == nil && len(imgBytes) > 0 {
		files := []dc.File{
			{
				Name:        "boost_helper_scores.png",
				ContentType: "image/png",
				Reader:      bytes.NewReader(imgBytes),
			},
		}
		comps := []dc.LayoutComponent{
			dc.TextDisplay{Content: header},
			dc.MediaGallery{Items: []dc.MediaItem{{URL: "attachment://boost_helper_scores.png"}}},
		}
		return comps, files, true
	}
	if imgErr != nil {
		log.Printf("boost-helper score table image error: %v", imgErr)
	}

	table := RenderScoreTableANSI(rows, srMode, anyDiffs)
	return []dc.LayoutComponent{
		dc.TextDisplay{Content: header + "\n" + table},
	}, nil, true
}

func maybeEnrichBoostHelperArchivesAsync(sess *boostHelperSession, onUpdated func([]dc.LayoutComponent, []dc.File)) {
	if sess == nil || onUpdated == nil {
		return
	}

	sess.mu.Lock()
	fullyBoosted := sess.fullyBoosted
	alreadyLoaded := sess.prevScoresLoaded
	coopStatus := sess.lastCoopStatus
	contractID := sess.contractID
	coopID := sess.coopID
	sess.mu.Unlock()

	if !fullyBoosted || alreadyLoaded || coopStatus == nil {
		return
	}

	var names []string
	for _, c := range coopStatus.GetContributors() {
		if c != nil && c.GetUserName() != "" && c.GetUserName() != "[departed]" {
			names = append(names, c.GetUserName())
		}
	}
	if len(names) == 0 {
		return
	}

	fetchArchives := getBoostHelperArchives
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("boost-helper archive goroutine recovered from panic: %v", r)
			}
		}()

		archives, fetched, _, err := fetchArchives(names, "cxp_v0_2_0", false, true)
		if err != nil {
			return
		}
		prev, foundPrev := PrevContractScoresFromArchives(archives, fetched, contractID, coopID)
		foundMap := make(map[string]float64)
		for i, ok := range foundPrev {
			if ok && i < len(names) && prev[i] > 0 {
				foundMap[strings.ToLower(strings.TrimSpace(names[i]))] = prev[i]
			}
		}

		sess.mu.Lock()
		sess.prevScoresLoaded = true
		if len(foundMap) == 0 || sess.lastCoopStatus == nil {
			sess.mu.Unlock()
			return
		}
		sess.prevScores = foundMap
		updated, updatedFiles := renderBoostHelperFromStatus(sess, sess.lastCoopStatus)
		sess.mu.Unlock()
		onUpdated(updated, updatedFiles)
	}()
}

func boostHelperActionCustomID(action string, sess *boostHelperSession) string {
	if sess == nil {
		return fmt.Sprintf("%s#%s", boostHelperComponentPrefix, action)
	}
	if !strings.Contains(sess.contractID, "#") && !strings.Contains(sess.coopID, "#") {
		withCoop := fmt.Sprintf("%s#%s#%s#%s#%s", boostHelperComponentPrefix, action, sess.id, sess.contractID, sess.coopID)
		if len(withCoop) <= 100 {
			return withCoop
		}
	}
	return fmt.Sprintf("%s#%s#%s", boostHelperComponentPrefix, action, sess.id)
}

func buildBoostHelperFarmerSelectRow(sess *boostHelperSession, entries []boostHelperContribEntry, selectedIdx int) (dc.ActionRow, bool) {
	if len(entries) == 0 {
		return dc.ActionRow{}, false
	}
	limit := min(25, len(entries))
	opts := make([]dc.SelectOption, 0, limit)
	for i := range limit {
		ent := entries[i]
		label := ent.normName
		if len(label) > 100 {
			label = label[:100]
		}
		var descParts []string
		switch ent.matchTier {
		case 1:
			descParts = append(descParts, "Linked account")
		case 2:
			descParts = append(descParts, "Linked alt")
		}
		if fi := ent.contrib.GetFarmInfo(); fi != nil {
			if cost, hasPaid := extractActiveBoostTokenCost(fi.GetActiveBoosts()); hasPaid {
				descParts = append(descParts, fmt.Sprintf("Active %d-token boost", cost))
			}
		}
		opts = append(opts, dc.SelectOption{
			Label:       label,
			Value:       ent.key,
			Description: strings.Join(descParts, " • "),
			Default:     i == selectedIdx,
		})
	}
	minVals := 1
	return dc.ActionRow{
		Components: []dc.InteractiveComponent{
			dc.SelectMenu{
				CustomID:    boostHelperActionCustomID("farmer", sess),
				Placeholder: "Select farmer in coop...",
				MinValues:   &minVals,
				MaxValues:   1,
				Options:     opts,
			},
		},
	}, true
}

func buildBoostHelperButtonRows(sess *boostHelperSession, disableTokens bool) []dc.LayoutComponent {
	curTokens := boostHelperDefaultTokens
	if sess != nil && (sess.currentTokens > 0 || sess.tokensOverrideSet) {
		curTokens = sess.currentTokens
	}
	buttons := []dc.InteractiveComponent{
		dc.Button{
			Label:    "Refresh",
			Style:    dc.ButtonSecondary,
			CustomID: boostHelperActionCustomID("refresh", sess),
			Emoji:    &dc.Emoji{Name: "🔄"},
		},
	}
	if !disableTokens {
		buttons = append(buttons,
			dc.Button{
				Label:    "-1 Token",
				Style:    dc.ButtonSecondary,
				CustomID: boostHelperActionCustomID("tok_sub", sess),
				Disabled: curTokens <= 0,
			},
			dc.Button{
				Label:    "+1 Token",
				Style:    dc.ButtonSecondary,
				CustomID: boostHelperActionCustomID("tok_add", sess),
				Disabled: curTokens >= 12,
			},
		)
	}
	if sess != nil && !sess.fullyBoosted {
		csLabel := "CS Estimate"
		if sess.showCsEstimate {
			csLabel = "Hide CS Estimate"
		}
		buttons = append(buttons, dc.Button{
			Label:    csLabel,
			Style:    dc.ButtonSecondary,
			CustomID: boostHelperActionCustomID("toggle_cs", sess),
		})
	}
	if sess != nil && sess.contractID != "" && sess.coopID != "" {
		buttons = append(buttons, dc.Button{
			Label:    "Contract Watch",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("watch-ccomp-toggle#%s#%s", sess.contractID, sess.coopID),
		})
	}
	buttons = append(buttons, dc.Button{
		Label:    "Close",
		Style:    dc.ButtonDanger,
		CustomID: boostHelperActionCustomID("close", sess),
	})
	if len(buttons) <= 5 {
		return []dc.LayoutComponent{dc.ActionRow{Components: buttons}}
	}
	return []dc.LayoutComponent{
		dc.ActionRow{Components: buttons[:5]},
		dc.ActionRow{Components: buttons[5:]},
	}
}

func buildBoostHelperButtons(sess *boostHelperSession, disableTokens bool) dc.ActionRow {
	rows := buildBoostHelperButtonRows(sess, disableTokens)
	if len(rows) > 0 {
		if ar, ok := rows[0].(dc.ActionRow); ok {
			return ar
		}
	}
	return dc.ActionRow{}
}
