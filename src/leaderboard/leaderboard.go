package leaderboard

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strings"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
)

// ─── Leaderboard Registry ───────────────────────────────────────────────────

// Leaderboard keys constants.
const (
	LBEarningsBonus          = "eb"
	LBFutureEarningsBonus    = "future_eb"
	LBPendingEarningsBonus   = LBFutureEarningsBonus // Deprecated: use LBFutureEarningsBonus
	LBPrestigedEarningsBonus = LBEarningsBonus       // Deprecated: use LBEarningsBonus
	LBSoulEggs               = "soul_eggs"
	LBProphecyEggs           = "prophecy_eggs"
	LBTerrorEvents           = "terror_events"
	LBEggsDelivered          = "eggs_delivered"
	LBContractExp            = "contract_exp"
	LBEggsTotal              = "eggs_total"
	LBStandardPermit         = "std_permit"
	LBDrones                 = "drones"
	LBEliteDrones            = "elite_drones"
	LBPrestiges              = "prestiges"
	LBSoulMirrors            = "soul_mirrors"
	LBVirtueShifts           = "virtue_shifts"
	LBTETotal                = "te_total"
	LBCTETotal               = "cte_total"
	LBTEPerShift             = "te_per_shift"
	LBSEPerPrestige          = "se_per_prestige"
	LBCXPWeeklyDelta         = "cxp_weekly"
	//LBAAASoloDuration = "aaa_solo_duration"
	LBEggsCuriosity  = "egg_curiosity"
	LBEggsIntegrity  = "egg_integrity"
	LBEggsHumility   = "egg_humility"
	LBEggsResilience = "egg_resilience"
	LBEggsKindness   = "egg_kindness"

	LBLegendaryActuators = "legendary_actuators"
	LBCraftingXP         = "crafting_xp"
	LBArtifactScore      = "artifact_score"

	LBEggDaySEGain = "egg_day_se_gain"
	LBEggDaySEPct  = "egg_day_se_pct"

	LBVirtueStats       = "virtue_stats"
	LBVirtueEggsSum     = "virtue_eggs_sum"
	LBVirtueTEEarnedSum = "virtue_te_earned_sum"

	LBShipChicken1           = "ship_chicken1"
	LBShipChicken9           = "ship_chicken9"
	LBShipChickenHeavy       = "ship_chicken_heavy"
	LBShipBCR                = "ship_bcr"
	LBShipMilleniumChicken   = "ship_millenium_chicken"
	LBShipCorellihenCorvette = "ship_corvette"
	LBShipGaleggtica         = "ship_galeggtica"
	LBShipDefihent           = "ship_defihent"
	LBShipVoyegger           = "ship_voyegger"
	LBShipHenerprise         = "ship_henerprise"
	LBShipAtreggies          = "ship_atreggies"

	LBShipStdChicken1           = "std_ship_chicken1"
	LBShipStdChicken9           = "std_ship_chicken9"
	LBShipStdChickenHeavy       = "std_ship_chicken_heavy"
	LBShipStdBCR                = "std_ship_bcr"
	LBShipStdMilleniumChicken   = "std_ship_millenium_chicken"
	LBShipStdCorellihenCorvette = "std_ship_corvette"
	LBShipStdGaleggtica         = "std_ship_galeggtica"
	LBShipStdDefihent           = "std_ship_defihent"
	LBShipStdVoyegger           = "std_ship_voyegger"
	LBShipStdHenerprise         = "std_ship_henerprise"
	LBShipStdAtreggies          = "std_ship_atreggies"
)

// LBDef defines a single leaderboard metric.
type LBDef struct {
	Key              string
	DisplayName      string
	HeaderName       string // optional column header override for posting (defaults to DisplayName)
	Description      string
	ValueFmt         string // "int", "float", "ei", "eb", "cxp"
	HigherIsBetter   bool
	Source           LBSource
	RetainRecentOnly bool // Only keep the most recent set of LB records
}

// LBSource represents the backend data source required to calculate a metric.
type LBSource int

// Data source constants.
const (
	SourceFirstContact LBSource = iota
	SourceContractArchive
	SourceBoth
)

// LBGroup defines a collection of leaderboard metrics that are posted together.
type LBGroup struct {
	Key         string
	DisplayName string
	Members     []string // Slice of LBDef.Key
}

// AllLeaderboards is the registry of all available individual leaderboard types.
var AllLeaderboards = []LBDef{
	{Key: LBSoulEggs, DisplayName: "Soul Eggs", HeaderName: "SE", Description: "Total soul eggs collected.", ValueFmt: "ei", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBProphecyEggs, DisplayName: "Prophecy Eggs", HeaderName: "PE", Description: "Total eggs of prophecy collected.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBEarningsBonus, DisplayName: "Earnings Bonus", Description: "Nekkid and Dressed earnings bonus (excludes pending TE).", ValueFmt: "eb", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBFutureEarningsBonus, DisplayName: "Future Earnings Bonus", Description: "Nekkid and Dressed earnings bonus (includes pending TE).", ValueFmt: "eb", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBVirtueShifts, DisplayName: "Virtue Shifts", HeaderName: "Shifts", Description: "Total virtue shifts completed.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBTETotal, DisplayName: "Total Truth Eggs", HeaderName: "TE", Description: "Sum of truth eggs across all virtues.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBCTETotal, DisplayName: "Total CTE", HeaderName: "CTE", Description: "Clothed Truth Egg equivalent for pending and current TE.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBTEPerShift, DisplayName: "TE per Shift", HeaderName: "TE/Shift", Description: "Average Truth Eggs earned per Virtue Shift.", ValueFmt: "float", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBDrones, DisplayName: "Drones", Description: "Total drones taken down.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBEliteDrones, DisplayName: "Elite Drones", Description: "Total elite drones taken down.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBPrestiges, DisplayName: "Prestiges", Description: "Total number of prestiges.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBSEPerPrestige, DisplayName: "SE per Prestige", HeaderName: "SE/Prestige", Description: "Average Soul Eggs earned per Prestige.", ValueFmt: "ei", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBSoulMirrors, DisplayName: "Soul Mirrors", HeaderName: "Score", Description: "Score based on soul mirror inventory of Common, Epic & Legendary worth 1, 2, or 3 points respectively (tokens needed to burn them).", ValueFmt: "int", HigherIsBetter: false, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBContractExp, DisplayName: "Contract Score", HeaderName: "CS", Description: "Total experience earned from contracts.", ValueFmt: "cxp", HigherIsBetter: true, Source: SourceBoth},
	{Key: LBCXPWeeklyDelta, DisplayName: "Weekly CS", HeaderName: "CS Delta", Description: "CS change earned within last 7 days.", ValueFmt: "cxp", HigherIsBetter: true, Source: SourceContractArchive},
	//{Key: LBAAASoloDuration, DisplayName: "AAA Solo Duration", HeaderName: "Duration", Description: "Shortest duration across all solo grade AAA contracts.", ValueFmt: "duration", HigherIsBetter: false, Source: SourceContractArchive},
	{Key: LBEggsCuriosity, DisplayName: "Curiosity Eggs Delivered", Description: "Curiosity deliveries.", ValueFmt: "ei", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBEggsIntegrity, DisplayName: "Integrity Eggs Delivered", Description: "Integrity deliveries.", ValueFmt: "ei", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBEggsHumility, DisplayName: "Humility Eggs Delivered", Description: "Humility deliveries.", ValueFmt: "ei", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBEggsResilience, DisplayName: "Resilience Eggs Delivered", Description: "Resilience deliveries.", ValueFmt: "ei", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBEggsKindness, DisplayName: "Kindness Eggs Delivered", Description: "Kindness deliveries.", ValueFmt: "ei", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBLegendaryActuators, DisplayName: "Legendary Actuators", HeaderName: "Actuators", Description: "Total Legendary Actuators across home and virtue farms.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBCraftingXP, DisplayName: "Crafting XP", HeaderName: "XP", Description: "Total Crafting Experience.", ValueFmt: "int", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBArtifactScore, DisplayName: "Artifact Score", HeaderName: "Score", Description: "Calculated Artifact Score based on inventory.", ValueFmt: "float", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: true},
	{Key: LBEggDaySEGain, DisplayName: "Egg Day SE Gain", HeaderName: "SE Gain", Description: "Soul Eggs gained during Egg Day.", ValueFmt: "ei", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: false},
	{Key: LBEggDaySEPct, DisplayName: "Egg Day SE % Gain", HeaderName: "SE % Gain", Description: "Percentage of Soul Eggs gained during Egg Day.", ValueFmt: "pct", HigherIsBetter: true, Source: SourceFirstContact, RetainRecentOnly: false},
}

// AllGroups defines logical groupings for the UI and posting tasks.
var AllGroups = []LBGroup{
	{
		Key:         "group_core",
		DisplayName: "EB Stats",
		Members:     []string{LBEarningsBonus, LBFutureEarningsBonus, LBSoulEggs, LBProphecyEggs, LBTETotal, LBCTETotal, LBVirtueShifts, LBPrestiges},
	},
	{
		Key:         "group_cs_stats",
		DisplayName: "CS Stats",
		Members:     []string{LBContractExp, LBCXPWeeklyDelta},
	},
	{
		Key:         "group_misc",
		DisplayName: "Miscellaneous Stats",
		Members:     []string{LBDrones, LBEliteDrones, LBSoulMirrors},
	},
	{
		Key:         "group_ratios",
		DisplayName: "Ratio Leaderboards",
		Members:     []string{LBTEPerShift, LBSEPerPrestige},
	},
	{
		Key:         "group_artifacts",
		DisplayName: "Artifacts",
		Members:     []string{LBLegendaryActuators, LBCraftingXP, LBArtifactScore},
	},
	{
		Key:         "group_egg_day",
		DisplayName: "Egg Day",
		Members:     []string{LBEggDaySEGain, LBEggDaySEPct},
	},
}

// Add ships leaderboards dynamically.
func init() {

	// Combined virtue stats and virtue eggs leaderboards
	AllLeaderboards = append(AllLeaderboards, LBDef{
		Key:              LBVirtueStats,
		DisplayName:      "Virtue Stats",
		HeaderName:       "TE",
		Description:      "Overview of Truth Eggs, Clothed TE, Pending TE, Delivered virtue eggs, and Active virtue lay rate.",
		ValueFmt:         "int",
		HigherIsBetter:   true,
		Source:           SourceFirstContact,
		RetainRecentOnly: true,
	}, LBDef{
		Key:              LBVirtueEggsSum,
		DisplayName:      "Virtue Eggs Delivered",
		HeaderName:       "Delivered",
		Description:      "Sum of all virtue eggs delivered (Curiosity, Integrity, Humility, Resilience, Kindness)",
		ValueFmt:         "ei",
		HigherIsBetter:   true,
		Source:           SourceFirstContact,
		RetainRecentOnly: true,
	})

	AllGroups = append(AllGroups, LBGroup{
		Key:         "group_virtue_eggs",
		DisplayName: "Virtue Eggs",
		Members: []string{
			LBVirtueStats, LBTETotal, LBCTETotal, LBVirtueShifts, LBVirtueEggsSum, LBEggsCuriosity, LBEggsIntegrity, LBEggsHumility, LBEggsResilience, LBEggsKindness,
		},
	})

	// Add ship leaderboards using the static map in ei package.
	standardGroupMembers := []string{}
	virtueGroupShipsMembers := []string{}

	// Keys are int32 (ship ID), values are string (ship name)
	// We'll iterate in order 1-10
	for i := int32(0); i <= 10; i++ {
		name, ok := ei.ShipTypeName[i]
		if !ok {
			continue
		}

		stdKey := fmt.Sprintf("std_ship_%d", i)
		virtueKey := fmt.Sprintf("ship_%d", i)

		// Map specific IDs to our constants for compatibility
		switch i {
		case 0:
			stdKey = LBShipStdChicken1
			virtueKey = LBShipChicken1
		case 1:
			stdKey = LBShipStdChicken9
			virtueKey = LBShipChicken9
		case 2:
			stdKey = LBShipStdChickenHeavy
			virtueKey = LBShipChickenHeavy
		case 3:
			stdKey = LBShipStdBCR
			virtueKey = LBShipBCR
		case 4:
			stdKey = LBShipStdMilleniumChicken
			virtueKey = LBShipMilleniumChicken
		case 5:
			stdKey = LBShipStdCorellihenCorvette
			virtueKey = LBShipCorellihenCorvette
		case 6:
			stdKey = LBShipStdGaleggtica
			virtueKey = LBShipGaleggtica
		case 7:
			stdKey = LBShipStdDefihent
			virtueKey = LBShipDefihent
		case 8:
			stdKey = LBShipStdVoyegger
			virtueKey = LBShipVoyegger
		case 9:
			stdKey = LBShipStdHenerprise
			virtueKey = LBShipHenerprise
		case 10:
			stdKey = LBShipStdAtreggies
			virtueKey = LBShipAtreggies
		}

		AllLeaderboards = append(AllLeaderboards, LBDef{
			Key:              stdKey,
			DisplayName:      name,
			HeaderName:       "Launched",
			Description:      fmt.Sprintf("Total launches for the %s.", name),
			ValueFmt:         "int",
			HigherIsBetter:   true,
			Source:           SourceFirstContact,
			RetainRecentOnly: true,
		})
		standardGroupMembers = append(standardGroupMembers, stdKey)

		AllLeaderboards = append(AllLeaderboards, LBDef{
			Key:              virtueKey,
			DisplayName:      "Virtue " + name,
			HeaderName:       "Launched",
			Description:      fmt.Sprintf("Total virtue launches for the %s.", name),
			ValueFmt:         "int",
			HigherIsBetter:   true,
			Source:           SourceFirstContact,
			RetainRecentOnly: true,
		})
		virtueGroupShipsMembers = append(virtueGroupShipsMembers, virtueKey)
	}

	AllGroups = append(AllGroups, LBGroup{
		Key:         "group_ships_std",
		DisplayName: "Standard Ship Launches",
		Members:     standardGroupMembers,
	}, LBGroup{
		Key:         "group_ships_virtue",
		DisplayName: "Virtue Ship Launches",
		Members:     virtueGroupShipsMembers,
	})
}

// legacyKeyAliases maps old/renamed config keys to their current registered equivalents.
var legacyKeyAliases = map[string]string{
	"cxp_weekly_delta":     LBCXPWeeklyDelta,
	"group_prestige_stats": "group_misc",
	LBVirtueTEEarnedSum:    LBVirtueEggsSum,
	"prestiged_eb":         LBEarningsBonus,
	"eb_prestiged":         LBEarningsBonus,
	"pending_eb":           LBFutureEarningsBonus,
	"eb_pending":           LBFutureEarningsBonus,
	"eb_future":            LBFutureEarningsBonus,
}

func resolveAlias(key string) string {
	if alias, ok := legacyKeyAliases[key]; ok {
		return alias
	}
	return key
}

// LBDefByKey looks up a definition by its unique key.
func LBDefByKey(key string) (LBDef, bool) {
	key = resolveAlias(key)
	for _, def := range AllLeaderboards {
		if def.Key == key {
			return def, true
		}
	}
	return LBDef{}, false
}

// GroupByKey looks up a group by its unique key.
func GroupByKey(key string) (LBGroup, bool) {
	key = resolveAlias(key)
	for _, g := range AllGroups {
		if g.Key == key {
			return g, true
		}
	}
	return LBGroup{}, false
}

// ExpandConfigKey returns the individual lb_type keys that a channel config key
// resolves to. For group keys this is the group's Members slice; for individual
// type keys it's a single-element slice containing that key.
func ExpandConfigKey(key string) []string {
	key = resolveAlias(key)
	if key == OptInAll {
		keys := make([]string, 0, len(AllLeaderboards))
		for _, def := range AllLeaderboards {
			keys = append(keys, def.Key)
		}
		return keys
	}
	if g, ok := GroupByKey(key); ok {
		return g.Members
	}
	return []string{key}
}

// IsValidConfigKey returns true if key is either an individual LBDef key or a
// group key — i.e. valid for use in /admin-lb admin set-channel.
func IsValidConfigKey(key string) bool {
	key = resolveAlias(key)
	if _, ok := LBDefByKey(key); ok {
		return true
	}
	_, ok := GroupByKey(key)
	return ok
}

// DisplayNameForConfigKey returns a human-readable name for any config key
// (individual or group).
func DisplayNameForConfigKey(key string) string {
	key = resolveAlias(key)
	if def, ok := LBDefByKey(key); ok {
		return def.DisplayName
	}
	if g, ok := GroupByKey(key); ok {
		return g.DisplayName
	}
	return key
}

// ─── Player opt-in helpers ────────────────────────────────────────────────────

// OptInAll represents the option to opt into all available leaderboards.
const OptInAll = "all"

// PlayerIsOptedIn returns true if the user is opted into the given lb_type in the given guild.
func PlayerIsOptedIn(guildID, userID, lbType string) bool {
	if guildID == "" {
		return false
	}
	optins, err := farmerstate.GetLeaderboardOptInsForGuild(guildID)
	if err != nil {
		return false
	}
	targetKey := resolveAlias(lbType)

	exclusions, _ := farmerstate.GetLeaderboardExclusionsForUser(userID)
	for _, e := range exclusions {
		if e.GuildID == guildID && resolveAlias(e.LbType) == targetKey {
			return false
		}
	}

	for _, o := range optins {
		if o.UserID != userID {
			continue
		}
		for _, optType := range ExpandConfigKey(o.LbType) {
			if resolveAlias(optType) == targetKey {
				return true
			}
		}
	}
	return false
}

// GetPlayerOptInTypes returns the slice of lb_type keys the user is opted into for a guild.
func GetPlayerOptInTypes(guildID, userID string) []string {
	if guildID == "" {
		return nil
	}
	optins, err := farmerstate.GetLeaderboardOptInsForUser(userID)
	if err != nil {
		return nil
	}

	exclusions, _ := farmerstate.GetLeaderboardExclusionsForUser(userID)
	excludedSet := make(map[string]struct{})
	for _, e := range exclusions {
		if e.GuildID == guildID {
			excludedSet[resolveAlias(e.LbType)] = struct{}{}
		}
	}

	seen := make(map[string]struct{})
	var out []string
	for _, o := range optins {
		if o.GuildID == guildID {
			if o.LbType == OptInAll {
				keys := make([]string, 0, len(AllLeaderboards))
				for _, def := range AllLeaderboards {
					if _, isExcl := excludedSet[def.Key]; isExcl {
						continue
					}
					if _, ok := seen[def.Key]; ok {
						continue
					}
					seen[def.Key] = struct{}{}
					keys = append(keys, def.Key)
				}
				return keys
			}
			for _, optType := range ExpandConfigKey(o.LbType) {
				optType = resolveAlias(optType)
				if _, isExcl := excludedSet[optType]; isExcl {
					continue
				}
				if _, ok := seen[optType]; ok {
					continue
				}
				seen[optType] = struct{}{}
				out = append(out, optType)
			}
		}
	}
	return out
}

// GetAllOptInUserIDs returns all user IDs who have opted into leaderboards in ANY guild.
func GetAllOptInUserIDs() []string {
	users, _ := farmerstate.GetLeaderboardOptInUsers()
	return users
}

// AddPlayerOptInTypes adds the given types to the player's opt-in list for a guild.
func AddPlayerOptInTypes(guildID, userID string, types []string) {
	for _, t := range types {
		if t == OptInAll {
			_ = farmerstate.DeleteAllLeaderboardExclusionsForUserInGuild(guildID, userID)
		} else {
			_ = farmerstate.DeleteLeaderboardExclusion(guildID, userID, t)
		}
		_ = farmerstate.UpsertLeaderboardOptIn(guildID, userID, t)
	}
}

// RemovePlayerOptInTypes removes the given types from the player's opt-in list for a guild.
func RemovePlayerOptInTypes(guildID, userID string, types []string) {
	if len(types) == 1 && types[0] == OptInAll {
		_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, userID)
		_ = farmerstate.DeleteAllLeaderboardExclusionsForUserInGuild(guildID, userID)

		// If they have no opt-ins left in any guild, delete all stats globally.
		if len(GetUserOptInGuilds(userID)) == 0 {
			_ = farmerstate.DeleteAllLeaderboardStatsForPlayer(userID)
		}
		return
	}
	for _, t := range types {
		_ = farmerstate.DeleteLeaderboardOptIn(guildID, userID, t)
		_ = farmerstate.UpsertLeaderboardExclusion(guildID, userID, t)

		// Check if they are still opted into this metric in any other guild.
		// PlayerIsOptedIn checks exclusions as well.
		stillOptedIn := false
		for _, gID := range GetUserOptInGuilds(userID) {
			if PlayerIsOptedIn(gID, userID, t) {
				stillOptedIn = true
				break
			}
		}

		// If they are no longer opted into this metric anywhere, delete the collected data.
		if !stillOptedIn {
			for _, resolvedType := range ExpandConfigKey(t) {
				_ = farmerstate.DeleteLeaderboardStatsForPlayer(userID, resolveAlias(resolvedType))
			}
		}
	}
}

// GetUserOptInGuilds returns all guild IDs where the user has at least one opt-in.
func GetUserOptInGuilds(userID string) []string {
	optins, err := farmerstate.GetLeaderboardOptInsForUser(userID)
	if err != nil {
		return nil
	}
	guilds := make(map[string]struct{})
	for _, o := range optins {
		guilds[o.GuildID] = struct{}{}
	}
	var out []string
	for g := range guilds {
		out = append(out, g)
	}
	return out
}

// PruneGuildDepartedMembers checks all opted-in users in a guild against Discord
// and prunes anyone who is no longer a guild member (departed, kicked, or banned),
// including alternate accounts whose alt controllers are no longer on the server.
// Returns the number of members pruned.
func PruneGuildDepartedMembers(client dc.Client, guildID string) int {
	if client == nil || guildID == "" {
		return 0
	}
	optins, err := farmerstate.GetLeaderboardOptInsForGuild(guildID)
	if err != nil {
		return 0
	}
	seen := make(map[string]bool)
	var userIDs []string
	for _, o := range optins {
		if !seen[o.UserID] {
			seen[o.UserID] = true
			userIDs = append(userIDs, o.UserID)
		}
	}

	memberCache := make(map[string]bool)
	isMemberInGuild := func(discordUserID string) bool {
		discordUserID = strings.TrimSpace(discordUserID)
		if discordUserID == "" {
			return false
		}
		if inGuild, ok := memberCache[discordUserID]; ok {
			return inGuild
		}
		_, err := client.GuildMember(guildID, discordUserID)
		if err != nil {
			if dc.IsUnknownMember(err) {
				memberCache[discordUserID] = false
				return false
			}
			if apiErr, ok := dc.AsAPIError(err); ok && (apiErr.StatusCode == 400 || apiErr.Code == 50035) {
				memberCache[discordUserID] = false
				return false
			}
			// If transient or other error, assume still present to prevent accidental pruning.
			return true
		}
		memberCache[discordUserID] = true
		return true
	}

	getControllers := func(id string) []string {
		var controllers []string
		seenC := make(map[string]bool)
		if c := strings.TrimSpace(farmerstate.GetMiscSettingString(id, "AltController")); c != "" {
			controllers = append(controllers, c)
			seenC[c] = true
		}
		for _, m := range farmerstate.GetActAsMains(id) {
			m = strings.TrimSpace(m)
			if m != "" && !seenC[m] {
				controllers = append(controllers, m)
				seenC[m] = true
			}
		}
		return controllers
	}

	prunedUsers := make(map[string]bool)
	prunedCount := 0

	var pruneTarget func(targetID string)
	pruneTarget = func(targetID string) {
		targetID = strings.TrimSpace(targetID)
		if targetID == "" || prunedUsers[targetID] {
			return
		}
		prunedUsers[targetID] = true
		prunedCount++
		_ = farmerstate.DeleteAllLeaderboardOptInsForUserInGuild(guildID, targetID)
		_ = farmerstate.DeleteAllLeaderboardExclusionsForUserInGuild(guildID, targetID)
		farmerstate.RemoveGuildMembership(targetID, guildID)
		if len(GetUserOptInGuilds(targetID)) == 0 {
			_ = farmerstate.DeleteAllLeaderboardStatsForPlayer(targetID)
		}

		// Also prune any alts controlled by targetID in this guild
		var alts []string
		alts = append(alts, farmerstate.GetAltControllerByMiscString("AltController", targetID)...)
		alts = append(alts, farmerstate.GetActAsLinks(targetID)...)
		for _, altID := range alts {
			altID = strings.TrimSpace(altID)
			if altID != "" && altID != targetID && !prunedUsers[altID] {
				pruneTarget(altID)
			}
		}
	}

	for _, uid := range userIDs {
		if prunedUsers[uid] {
			continue
		}

		controllers := getControllers(uid)
		if len(controllers) > 0 {
			// uid is an alt. It stays on the guild leaderboard only if at least
			// one of its controllers is still in the guild.
			hasActiveController := false
			for _, cID := range controllers {
				if isMemberInGuild(cID) {
					hasActiveController = true
					break
				}
			}
			if !hasActiveController {
				pruneTarget(uid)
				// If any controller is also departed, prune them too
				for _, cID := range controllers {
					if farmerstate.IsDiscordSnowflake(cID) && !isMemberInGuild(cID) {
						pruneTarget(cID)
					}
				}
			}
		} else {
			// uid has no controller.
			if !isMemberInGuild(uid) {
				pruneTarget(uid)
			}
		}
	}

	if prunedCount > 0 {
		log.Printf("leaderboard: pruned %d departed member(s) from guild %s opt-in list", prunedCount, guildID)
	}
	return prunedCount
}

// PruneAllDepartedMembers checks all guilds that have opt-ins and prunes departed/banned members.
// Returns the total number of members pruned across all guilds.
func PruneAllDepartedMembers(client dc.Client) int {
	if client == nil {
		return 0
	}
	guilds, err := farmerstate.GetLeaderboardOptInGuilds()
	if err != nil {
		log.Printf("leaderboard: failed to get opt-in guilds for pruning: %v", err)
		return 0
	}
	totalPruned := 0
	for _, gID := range guilds {
		totalPruned += PruneGuildDepartedMembers(client, gID)
	}
	return totalPruned
}

// ─── Guild config helpers ─────────────────────────────────────────────────────

// LBConfig holds one row from the leaderboard_config table.
type LBConfig struct {
	LBType     string
	GuildID    string
	ChannelID  string
	MessageIDs []string // JSON-decoded message ID list
}

// UpsertGuildLBConfig saves or updates a leaderboard config row.
func UpsertGuildLBConfig(cfg LBConfig) error {
	msgJSON := "[]"
	if len(cfg.MessageIDs) > 0 {
		b, err := json.Marshal(cfg.MessageIDs)
		if err == nil {
			msgJSON = string(b)
		}
	}
	return guildstate.UpsertLeaderboardConfig(cfg.LBType, cfg.GuildID, cfg.ChannelID, msgJSON)
}

// GetGuildLBConfig retrieves a single config row.
func GetGuildLBConfig(guildID, lbType string) (*LBConfig, error) {
	row, err := guildstate.GetLeaderboardConfig(lbType, guildID)
	if err != nil {
		return nil, err
	}
	cfg := &LBConfig{
		LBType:    row.LbType,
		GuildID:   row.GuildID,
		ChannelID: row.ChannelID,
	}
	if row.MessageIds.Valid && row.MessageIds.String != "" {
		_ = json.Unmarshal([]byte(row.MessageIds.String), &cfg.MessageIDs)
	}
	return cfg, nil
}

// GetAllConfigs retrieves every configured leaderboard in the system.
func GetAllConfigs() ([]LBConfig, error) {
	rows, err := guildstate.GetAllLeaderboardConfigs()
	if err != nil {
		return nil, err
	}
	cfgs := make([]LBConfig, 0, len(rows))
	for _, row := range rows {
		cfg := LBConfig{
			LBType:    row.LbType,
			GuildID:   row.GuildID,
			ChannelID: row.ChannelID,
		}
		if row.MessageIds.Valid && row.MessageIds.String != "" {
			_ = json.Unmarshal([]byte(row.MessageIds.String), &cfg.MessageIDs)
		}
		cfgs = append(cfgs, cfg)
	}
	return cfgs, nil
}

// GetAllLBConfigs retrieves every leaderboard config (used by the weekly task).
func GetAllLBConfigs() ([]LBConfig, error) {
	rows, err := guildstate.GetAllLeaderboardConfigs()
	if err != nil {
		return nil, err
	}
	cfgs := make([]LBConfig, 0, len(rows))
	for _, row := range rows {
		cfg := LBConfig{
			LBType:    row.LbType,
			GuildID:   row.GuildID,
			ChannelID: row.ChannelID,
		}
		if row.MessageIds.Valid && row.MessageIds.String != "" {
			_ = json.Unmarshal([]byte(row.MessageIds.String), &cfg.MessageIDs)
		}
		cfgs = append(cfgs, cfg)
	}
	return cfgs, nil
}

// GetGuildLBConfigs retrieves all leaderboard configs for a single guild.
func GetGuildLBConfigs(guildID string) ([]LBConfig, error) {
	rows, err := guildstate.GetAllLeaderboardConfigsForGuild(guildID)
	if err != nil {
		return nil, err
	}
	cfgs := make([]LBConfig, 0, len(rows))
	for _, row := range rows {
		cfg := LBConfig{
			LBType:    row.LbType,
			GuildID:   row.GuildID,
			ChannelID: row.ChannelID,
		}
		if row.MessageIds.Valid && row.MessageIds.String != "" {
			_ = json.Unmarshal([]byte(row.MessageIds.String), &cfg.MessageIDs)
		}
		cfgs = append(cfgs, cfg)
	}
	return cfgs, nil
}

// UpdateGuildLBConfigMessageIDs persists message IDs after a post run.
func UpdateGuildLBConfigMessageIDs(guildID, lbType string, messageIDs []string) {
	b, err := json.Marshal(messageIDs)
	if err != nil {
		log.Printf("leaderboard: failed to marshal message IDs: %v", err)
		return
	}
	if err := guildstate.UpdateLeaderboardConfigMessageIDs(string(b), lbType, guildID); err != nil {
		log.Printf("leaderboard: failed to update message IDs for %s/%s: %v", guildID, lbType, err)
	}
}

// DeleteGuildLBConfig removes a leaderboard config row.
func DeleteGuildLBConfig(guildID, lbType string) error {
	return guildstate.DeleteLeaderboardConfig(lbType, guildID)
}

// ─── Leaderboard stat helpers (farmerstate) ───────────────────────────────────

// LBEntry is a collected data row for one player on one leaderboard.
type LBEntry struct {
	LBType   string
	Player   string // Discord user ID
	GameName string // Egg Inc in-game name
	SnapDate string // ISO date "YYYY-MM-DD"
	Value    float64
	Details  string // human-readable extra info
}

// SaveLBEntry persists one leaderboard stat row.
func SaveLBEntry(e LBEntry) {
	if err := farmerstate.UpsertLeaderboardStat(e.LBType, e.Player, e.GameName, e.SnapDate, e.Value, sql.NullString{String: e.Details, Valid: e.Details != ""}); err != nil {
		log.Printf("leaderboard: save stat %s/%s: %v", e.LBType, e.Player, err)
	}

	// Prune older entries if this leaderboard should only retain the most recent records.
	if def, ok := LBDefByKey(e.LBType); ok && def.RetainRecentOnly {
		_ = farmerstate.PruneOlderLeaderboardStatsForPlayer(e.LBType, e.Player, e.SnapDate)
	}
}

// GetLatestSnapDate returns the most recent snap_date for a lb_type, or "".
func GetLatestSnapDate(lbType string) string {
	date, err := farmerstate.GetLatestLeaderboardSnapDate(lbType)
	if err != nil {
		return ""
	}
	return date
}

// GetLatestSnapDateForGuild returns the most recent valid snap_date for a given guild and lb_type.
// It skips dates that only contain partial runs from other guilds (where player count is below half the maximum).
func GetLatestSnapDateForGuild(guildID, lbType string) string {
	if guildID == "" {
		return GetLatestSnapDate(lbType)
	}
	rows, err := farmerstate.GetLeaderboardSnapDatesForGuild(guildID, lbType)
	if err != nil || len(rows) == 0 {
		return ""
	}

	var maxCount int64
	for _, r := range rows {
		if r.PlayerCount > maxCount {
			maxCount = r.PlayerCount
		}
	}
	threshold := (maxCount + 1) / 2

	for _, r := range rows {
		if r.PlayerCount >= threshold {
			return r.SnapDate
		}
	}
	return rows[0].SnapDate
}

// GetPreviousSnapDateForGuild returns the snap_date immediately before the given one for a guild,
// skipping dates with partial runs from other guilds.
func GetPreviousSnapDateForGuild(guildID, lbType, snapDate string) string {
	if guildID == "" {
		return GetPreviousSnapDate(lbType, snapDate)
	}
	rows, err := farmerstate.GetLeaderboardSnapDatesForGuild(guildID, lbType)
	if err != nil || len(rows) == 0 {
		return ""
	}

	var maxCount int64
	for _, r := range rows {
		if r.PlayerCount > maxCount {
			maxCount = r.PlayerCount
		}
	}
	threshold := (maxCount + 1) / 2

	for _, r := range rows {
		if r.SnapDate < snapDate && r.PlayerCount >= threshold {
			return r.SnapDate
		}
	}
	return ""
}

// GetPriorStatForPlayer returns the most recent stored stat for a player+lbType.
func GetPriorStatForPlayer(lbType, playerID string) *LBEntry {
	row, err := farmerstate.GetLeaderboardStatForPlayer(lbType, playerID)
	if err != nil {
		return nil
	}
	e := &LBEntry{
		LBType:   lbType,
		Player:   row.Player,
		GameName: row.GameName,
		SnapDate: row.SnapDate,
		Value:    row.Value,
	}
	if row.Details.Valid {
		e.Details = row.Details.String
	}
	return e
}

// parseVirtueStatsDelivered extracts the delivered virtue eggs value ("eggs:<val>")
// from a virtue_stats Details string.
func parseVirtueStatsDelivered(details string) float64 {
	if idx := strings.Index(details, "eggs:"); idx != -1 {
		var eggs float64
		if _, err := fmt.Sscanf(details[idx:], "eggs:%f", &eggs); err == nil {
			return eggs
		}
	}
	return 0
}

// GetLeaderboardRows returns all rows for a lb_type on a given snap_date for a guild, ranked by value.
func GetLeaderboardRows(lbType, snapDate, guildID string) []LBEntry {
	rows, err := farmerstate.GetLeaderboardForSnapDate(lbType, guildID, snapDate)
	if err != nil {
		log.Printf("leaderboard: GetLeaderboardRows %s/%s/%s: %v", lbType, guildID, snapDate, err)
		return nil
	}
	out := make([]LBEntry, 0, len(rows))
	for _, r := range rows {
		e := LBEntry{
			LBType:   lbType,
			Player:   r.Player,
			GameName: r.GameName,
			SnapDate: snapDate,
			Value:    r.Value,
		}
		if r.Details.Valid {
			e.Details = r.Details.String
		}
		out = append(out, e)
	}

	// Sort based on definition (DB usually returns DESC, but we might want ASC or a custom key).
	if lbType == LBVirtueStats {
		sort.SliceStable(out, func(i, j int) bool {
			di := parseVirtueStatsDelivered(out[i].Details)
			dj := parseVirtueStatsDelivered(out[j].Details)
			if di != dj {
				return di > dj
			}
			if out[i].Value != out[j].Value {
				return out[i].Value > out[j].Value
			}
			return out[i].GameName < out[j].GameName
		})
	} else if def, ok := LBDefByKey(lbType); ok && !def.HigherIsBetter {
		sort.Slice(out, func(i, j int) bool {
			return out[i].Value < out[j].Value
		})
	}

	return out
}

// GetPreviousSnapDate returns the snap_date immediately before the given one.
func GetPreviousSnapDate(lbType, snapDate string) string {
	dates, err := farmerstate.GetLeaderboardSnapDates(lbType)
	if err != nil {
		return ""
	}
	for i, d := range dates {
		if d == snapDate && i+1 < len(dates) {
			return dates[i+1]
		}
	}
	return ""
}

// PlayerStat holds a single metric's latest value and its previous week's value for comparison.
type PlayerStat struct {
	Def     LBDef
	Current LBEntry
	HasPrev bool
	PrevVal float64
	Rank    int
}

// GetPlayerStats retrieves the latest data for every leaderboard type for a given player in a guild.
func GetPlayerStats(guildID, playerID string) []PlayerStat {
	rows, err := farmerstate.GetStatsForPlayerInGuild(playerID, guildID)
	if err != nil {
		return nil
	}

	// Group rows by lb_type. Rows are ordered by lb_type ASC, snap_date DESC.
	type lbGroup struct {
		current  *LBEntry
		previous *LBEntry
	}
	groups := make(map[string]*lbGroup)

	for _, r := range rows {
		g, ok := groups[r.LbType]
		if !ok {
			g = &lbGroup{}
			groups[r.LbType] = g
		}

		entry := &LBEntry{
			LBType:   r.LbType,
			Player:   r.Player,
			GameName: r.GameName,
			SnapDate: r.SnapDate,
			Value:    r.Value,
		}
		if r.Details.Valid {
			entry.Details = r.Details.String
		}

		if g.current == nil {
			g.current = entry
		} else if g.previous == nil {
			g.previous = entry
		}
	}

	var out []PlayerStat
	// Build output list using the registry order (AllLeaderboards).
	for _, def := range AllLeaderboards {
		if g, ok := groups[def.Key]; ok && g.current != nil {
			stat := PlayerStat{
				Def:     def,
				Current: *g.current,
				Rank:    -1, // Will be filled in by rankings logic
			}
			if g.previous != nil {
				stat.HasPrev = true
				stat.PrevVal = g.previous.Value
			}
			out = append(out, stat)
		}
	}
	return out
}
