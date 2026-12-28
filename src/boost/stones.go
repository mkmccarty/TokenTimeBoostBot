package boost

import (
	"fmt"
	"log"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

// GetSlashStones will return the discord command for calculating ideal stone set
func GetSlashStones(cmd string) *dc.Command {
	command := anywhereCommand(cmd, "Optimal stone set for running contract. Optional params for non-BoostBot coop use.")
	command.Options = []dc.Option{
		dc.StringOption{
			Name:         "contract-id",
			Description:  "Select a contract-id",
			Autocomplete: true,
		},
		dc.StringOption{
			Name:        "coop-id",
			Description: "Your coop-id",
		},
		dc.BoolOption{
			Name:        "tiled",
			Description: "Display using embedded tiles. Default is false. (sticky)",
		},
		dc.BoolOption{
			Name:        "details",
			Description: "Show full details. Default is false. (sticky)",
		},
		dc.BoolOption{
			Name:        "as-image",
			Description: "Render table as an image instead of text. Default is false (sticky).",
		},
		dc.BoolOption{
			Name:        "private-reply",
			Description: "Respond privately. Default is false.",
		},
		dc.BoolOption{
			Name:        "use-buffhistory",
			Description: "Use Buff History for unequipped Deflector. Default is false.",
		},
	}
	return &command
}

// HandleStonesCommand handles the /stones command through the dc facade.
//
// It still takes a raw session because the boost list redraw is not on the
// facade yet.
func HandleStonesCommand(client dc.Client, e *dc.CommandEvent) {
	// Check if user has permission to use CoopStatus API
	if !CheckCoopStatusPermission(e, ei.CoopStatusFixEnabled != nil && ei.CoopStatusFixEnabled()) {
		return
	}

	var contractID string
	var coopID string
	var soloName string
	privateReply := false
	ephemeral := false
	details := false
	useTiles := false

	if opt, ok := e.OptString("contract-id"); ok {
		contractID = opt
		contractID = strings.ReplaceAll(contractID, " ", "")
	}
	if opt, ok := e.OptString("coop-id"); ok {
		coopID = strings.ToLower(opt)
		coopID = strings.ReplaceAll(coopID, " ", "")
	}
	if opt, ok := e.OptString("solo-report-name"); ok {
		soloName = strings.ToLower(opt)
		ephemeral = true
	}
	userID := farmerstate.GetEffectiveUserID(e.UserID(), e.ChannelID())
	if opt, ok := e.OptBool("details"); ok {
		details = opt
		farmerstate.SetMiscSettingFlag(userID, "stone-details", details)
	} else {
		details = farmerstate.GetMiscSettingFlag(userID, "stone-details")
	}
	useBuffHistory := false
	if opt, ok := e.OptBool("use-buffhistory"); ok {
		useBuffHistory = opt
	}
	if opt, ok := e.OptBool("private-reply"); ok {
		privateReply = opt
		if privateReply {
			ephemeral = true
		}
	}
	tiledExplicit := false
	if opt, ok := e.OptBool("tiled"); ok {
		useTiles = opt
		tiledExplicit = true
		farmerstate.SetMiscSettingFlag(userID, "stone-tiled", useTiles)
	} else {
		useTiles = farmerstate.GetMiscSettingFlag(userID, "stone-tiled")
	}
	imageTable := farmerstate.GetMiscSettingFlag(userID, "as-image")
	if opt, ok := e.OptBool("as-image"); ok {
		imageTable = opt
		farmerstate.SetMiscSettingFlag(userID, "as-image", imageTable)
		if !tiledExplicit {
			useTiles = false
			farmerstate.SetMiscSettingFlag(userID, "stone-tiled", false)
		}
	}

	_ = e.Defer(ephemeral)

	// Unser contractID and coopID means we want the Boost Bot contract
	if contractID == "" || coopID == "" {
		contract := FindContract(e.ChannelID())
		if contract == nil {
			_ = e.Followup(dc.Message{
				Content: "No contract found in this channel. Please provide a contract-id and coop-id.",
			})

			return
		}
		contractID = contract.ContractID
		coopID = strings.ToLower(contract.CoopID)
	}

	eiID := farmerstate.GetMiscSettingString(userID, "encrypted_ei_id")
	s1, urls, tiles, imageTableData := DownloadCoopStatusStonesWithTable(e.ChannelID(), contractID, coopID, details, soloName, useBuffHistory, eiID)

	contract := FindContractByIDs(e.ChannelID(), contractID, coopID)
	if contract != nil {
		if contract.State == ContractStateCompleted {
			// Only refresh if EstimateUpdateTime is within 10 seconds of now
			if math.Abs(time.Since(contract.EstimateUpdateTime).Seconds()) <= 10 {
				refreshBoostListMessage(client, contract, false)
			}
		}
	}
	if tiles != nil {
		cache := buildStonesCache(s1, urls, tiles)
		// Fill in our calling parameters
		cache.contractID = contractID
		cache.coopID = coopID
		cache.eiID = eiID
		cache.details = details
		cache.soloName = soloName
		cache.private = privateReply
		cache.useBuffHistory = useBuffHistory
		cache.displayTiles = useTiles
		cache.imageTable = imageTable
		cache.tableData = imageTableData

		stonesCacheMutex.Lock()
		stonesCacheMap[cache.uuidStr] = cache
		stonesCacheMutex.Unlock()

		sendStonesPage(client, e, true, cache.uuidStr, false, false, false)

		// Traverse stonesCacheMap and delete expired entries
		stonesCacheMutex.Lock()
		for key, cache := range stonesCacheMap {
			if cache.expirationTimestamp.Before(time.Now()) {
				delete(stonesCacheMap, key)
			}
		}
		stonesCacheMutex.Unlock()
	} else {
		_ = e.Followup(dc.Message{
			Content: s1,
		})
	}
}

type artifact struct {
	name    string
	abbrev  string
	percent float64
}

type artifactSet struct {
	name             string
	nameRaw          string
	userID           string
	note             []string
	missingResearch  []string
	missingStones    bool
	offline          string
	siloMinutes      uint32
	numSilos         uint32
	numVehicles      uint32
	maxVehicles      uint32
	missingVehicle   uint32
	missingTrainCars bool
	baseLayingRate   float64
	baseShippingRate float64
	baseHab          float64
	userLayRate      float64
	deliveredEggs    float64
	stones           int
	deflector        artifact
	metronome        artifact
	compass          artifact
	gusset           artifact
	siab             artifact
	siabSlots        int

	tachStoneSlotted   int
	tachStones         []int
	tachStonesPercent  float64
	tachStonesBest     float64
	quantStones        []int
	quantStoneSlotted  int
	quantStonesPercent float64
	quantStonesBest    float64
	ownedTachStones    []int // Optional inventory counts from cached first_contact (index 0=T2, 1=T3, 2=T4)
	ownedQuantStones   []int

	elr            float64
	ihr            float64
	sr             float64
	farmCapacity   float64
	farmPopulation float64
	elr2           float64 // ELR after colleggtibles

	tachWant        int
	quantWant       int
	tachWantMix     []int
	quantWantMix    []int
	exactMixMatch   bool
	bestLR          float64 // lay rate
	bestSR          float64 // shipping rate
	bestELR         float64 // effective lay rate
	collegg         []string
	soloData        [][]string
	staabArtifacts  []string
	colleggBuffs    ei.DimensionBuffs
	fallbackCollegg bool
	artifactSlots   []string // Name of artifacts in each slot
	extraSlotCounts []int    // Stone slot counts for non-contract artifacts (e.g. 3=L, 2=E, 1=R)
	permitLevel     uint32
}

// stoneEmojiOrLabel returns the Discord emoji markdown for a tachyon/quantum stone
// tier (2, 3, or 4) when available, falling back to label (e.g. "T3T").
func stoneEmojiOrLabel(isTachyon bool, tier int, label string) string {
	var candidates []string
	if isTachyon {
		candidates = append(candidates, fmt.Sprintf("st_t%d", tier))
		if tier == 4 {
			candidates = append(candidates, "afx_tachyon_stone_4")
		}
	} else {
		candidates = append(candidates, fmt.Sprintf("st_q%d", tier))
		if tier == 4 {
			candidates = append(candidates, "afx_quantum_stone_4")
		}
	}
	for _, key := range candidates {
		if md, ok := ei.GetBotEmojiMarkdownIfExists(key); ok {
			return md
		}
	}
	return label
}

// formatNonT4StoneNote returns a concise summary of any non-T4 (T2/T3)
// tachyon or quantum stones equipped, or an empty string if all are T4.
func formatNonT4StoneNote(tachStones, quantStones []int) string {
	var parts []string
	tiers := []struct {
		level ei.ArtifactSpec_Level
		tier  int
		label string
	}{
		{ei.ArtifactSpec_INFERIOR, 2, "T2"},
		{ei.ArtifactSpec_LESSER, 3, "T3"},
	}
	for _, t := range tiers {
		tCount := 0
		if int(t.level) < len(tachStones) {
			tCount = tachStones[t.level]
		}
		qCount := 0
		if int(t.level) < len(quantStones) {
			qCount = quantStones[t.level]
		}
		if tCount > 0 {
			parts = append(parts, fmt.Sprintf("%dx %s", tCount, stoneEmojiOrLabel(true, t.tier, t.label+"T")))
		}
		if qCount > 0 {
			parts = append(parts, fmt.Sprintf("%dx %s", qCount, stoneEmojiOrLabel(false, t.tier, t.label+"Q")))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Non-T4: " + strings.Join(parts, ", ")
}

// formatStoneMix formats a per-tier stone slice (index 0=T2, 1=T3, 2=T4) as a
// concise string such as "1x <:st_q4:...>, 3x <:st_q3:...>" (or text labels when
// stone emojis are unavailable).
func formatStoneMix(stones []int, suffix string) string {
	isTachyon := suffix == "T"
	var parts []string
	tiers := []struct {
		level ei.ArtifactSpec_Level
		tier  int
		label string
	}{
		{ei.ArtifactSpec_NORMAL, 4, "T4"},
		{ei.ArtifactSpec_LESSER, 3, "T3"},
		{ei.ArtifactSpec_INFERIOR, 2, "T2"},
	}
	for _, t := range tiers {
		if int(t.level) < len(stones) && stones[t.level] > 0 {
			parts = append(parts, fmt.Sprintf("%dx %s", stones[t.level], stoneEmojiOrLabel(isTachyon, t.tier, t.label+suffix)))
		}
	}
	if len(parts) == 0 {
		return fmt.Sprintf("0 %s", suffix)
	}
	return strings.Join(parts, ", ")
}

const stonesFirstContactCacheDuration = time.Hour

// fetchFirstContactForStones fetches and caches a player's first_contact backup
// for resolving owned tachyon/quantum stones. Overridable in unit tests.
var fetchFirstContactForStones = func(encryptedEIID, discordUserID string) *ei.Backup {
	backup, _ := ei.GetFirstContactFromAPICacheDuration(encryptedEIID, discordUserID, true, stonesFirstContactCacheDuration)
	return backup
}

// countOwnedTachyonQuantumStones counts available tachyon/quantum stones
// (T2=0, T3=1, T4=2) in a player's main artifacts inventory.
// Loose stones of all tiers and slotted T2/T3 stones are counted; T4 stones
// slotted inside artifacts are skipped so we don't assume the player has GE
// to unslot T4 stones from artifacts not equipped in coop_status.
func countOwnedTachyonQuantumStones(backup *ei.Backup) ([]int, []int) {
	if backup == nil || backup.GetArtifactsDb() == nil {
		return nil, nil
	}
	tach := make([]int, 3)
	quant := make([]int, 3)
	addStone := func(spec *ei.ArtifactSpec, qty int, slotted bool) {
		if spec == nil {
			return
		}
		lvl := int(spec.GetLevel())
		if lvl < 0 || lvl >= 3 {
			return
		}
		if slotted && spec.GetLevel() == ei.ArtifactSpec_NORMAL {
			return
		}
		switch spec.GetName() {
		case ei.ArtifactSpec_TACHYON_STONE:
			tach[lvl] += qty
		case ei.ArtifactSpec_QUANTUM_STONE:
			quant[lvl] += qty
		}
	}
	for _, item := range backup.GetArtifactsDb().GetInventoryItems() {
		if item == nil || item.GetArtifact() == nil {
			continue
		}
		qty := int(item.GetQuantity())
		if qty < 1 {
			qty = 1
		}
		art := item.GetArtifact()
		addStone(art.GetSpec(), qty, false)
		for _, stone := range art.GetStones() {
			addStone(stone, qty, true)
		}
	}
	return tach, quant
}

// lookupOwnedStonesForNonT4 fetches and caches first_contact data when a player
// has a linked Discord ID and encrypted EI ID, returning available stone counts.
// For T4 it adds coop_status-equipped T4 stones to loose T4 stones from inventory
// (ignoring T4 stones slotted in other artifacts); T2/T3 are floored at equipped.
func lookupOwnedStonesForNonT4(as *artifactSet) {
	discordUserID, err := farmerstate.GetDiscordUserIDFromEiIgn(strings.TrimSpace(as.nameRaw))
	if err != nil || discordUserID == "" {
		return
	}
	eiID := farmerstate.GetMiscSettingString(discordUserID, "encrypted_ei_id")
	if eiID == "" {
		return
	}
	backup := fetchFirstContactForStones(eiID, discordUserID)
	tach, quant := countOwnedTachyonQuantumStones(backup)
	if len(tach) != 3 || len(quant) != 3 {
		return
	}
	for i := range 3 {
		if i == int(ei.ArtifactSpec_NORMAL) {
			tach[i] += as.tachStones[i]
			quant[i] += as.quantStones[i]
		} else {
			if tach[i] < as.tachStones[i] {
				tach[i] = as.tachStones[i]
			}
			if quant[i] < as.quantStones[i] {
				quant[i] = as.quantStones[i]
			}
		}
	}
	as.ownedTachStones = tach
	as.ownedQuantStones = quant
}

// applyIdealStoneMix calculates and stores the best tachyon/quantum stone split.
// For players with only T4 stones it searches over integer stone counts using 1.05x.
// For players with non-T4 stones (T2/T3) it solves for the exact best split of their
// equipped stone pool (valuing any empty slots at the lowest equipped tier).
// It mutates the artifact set with best rates, desired stone counts/mix, and match state.
func applyIdealStoneMix(as *artifactSet, layingRate, shippingRate, everyoneDeflectorPercent float64, privateFarm bool, artifactPercentLevels []float64) float64 {
	bestTotal := 0.0

	// Default this to the maximum stone quality boost.
	stoneBonusIncrease := 1.05

	hasLesserStones := as.quantStones[ei.ArtifactSpec_INFERIOR] + as.tachStones[ei.ArtifactSpec_INFERIOR] +
		as.quantStones[ei.ArtifactSpec_LESSER] + as.tachStones[ei.ArtifactSpec_LESSER]

	calcRates := func(tMult, qMult float64) (float64, float64) {
		stoneLayRate := layingRate * tMult
		stoneShipRate := shippingRate * qMult
		if !privateFarm {
			stoneLayRate *= (1 + (everyoneDeflectorPercent-as.deflector.percent)/100.0) * as.colleggBuffs.ELR
			stoneShipRate *= as.colleggBuffs.SR
		}
		return stoneLayRate, stoneShipRate
	}

	if hasLesserStones > 0 && as.stones > 0 {
		pool := []int{
			as.tachStones[ei.ArtifactSpec_INFERIOR] + as.quantStones[ei.ArtifactSpec_INFERIOR],
			as.tachStones[ei.ArtifactSpec_LESSER] + as.quantStones[ei.ArtifactSpec_LESSER],
			as.tachStones[ei.ArtifactSpec_NORMAL] + as.quantStones[ei.ArtifactSpec_NORMAL],
		}
		maxPercentage := as.quantStonesPercent * as.tachStonesPercent

		// Empty stone slots assume lowest seen artifact quality.
		if as.stones != (as.quantStoneSlotted + as.tachStoneSlotted) {
			stoneDiff := as.stones - (as.quantStoneSlotted + as.tachStoneSlotted)
			if pool[ei.ArtifactSpec_INFERIOR] > 0 {
				pool[ei.ArtifactSpec_INFERIOR] += stoneDiff
				maxPercentage *= math.Pow(artifactPercentLevels[ei.ArtifactSpec_INFERIOR], float64(stoneDiff))
				as.note = append(as.note, fmt.Sprintf("%d missing stones valued at %1.2f", stoneDiff, artifactPercentLevels[ei.ArtifactSpec_INFERIOR]))
			} else if pool[ei.ArtifactSpec_LESSER] > 0 {
				pool[ei.ArtifactSpec_LESSER] += stoneDiff
				maxPercentage *= math.Pow(artifactPercentLevels[ei.ArtifactSpec_LESSER], float64(stoneDiff))
				as.note = append(as.note, fmt.Sprintf("%d missing stones valued at %1.2f", stoneDiff, artifactPercentLevels[ei.ArtifactSpec_LESSER]))
			}
		}

		stoneBonusIncrease = math.Pow(math.E, math.Log(maxPercentage)/float64(as.stones))

		if len(as.ownedTachStones) == 3 && len(as.ownedQuantStones) == 3 && as.stones == as.quantStoneSlotted+as.tachStoneSlotted {
			capT := [3]int{
				min(as.ownedTachStones[0], as.stones),
				min(as.ownedTachStones[1], as.stones),
				min(as.ownedTachStones[2], as.stones),
			}
			capQ := [3]int{
				min(as.ownedQuantStones[0], as.stones),
				min(as.ownedQuantStones[1], as.stones),
				min(as.ownedQuantStones[2], as.stones),
			}
			bestT := make([]int, 3)
			bestQ := make([]int, 3)
			var bestLR, bestSR float64
			for t2 := 0; t2 <= capT[2]; t2++ {
				for t1 := 0; t1 <= min(capT[1], as.stones-t2); t1++ {
					for t0 := 0; t0 <= min(capT[0], as.stones-t2-t1); t0++ {
						rem := as.stones - t2 - t1 - t0
						tMult := math.Pow(artifactPercentLevels[ei.ArtifactSpec_INFERIOR], float64(t0)) *
							math.Pow(artifactPercentLevels[ei.ArtifactSpec_LESSER], float64(t1)) *
							math.Pow(artifactPercentLevels[ei.ArtifactSpec_NORMAL], float64(t2))
						for q2 := 0; q2 <= min(capQ[2], rem); q2++ {
							for q1 := 0; q1 <= min(capQ[1], rem-q2); q1++ {
								q0 := rem - q2 - q1
								if q0 > capQ[0] {
									continue
								}
								qMult := math.Pow(artifactPercentLevels[ei.ArtifactSpec_INFERIOR], float64(q0)) *
									math.Pow(artifactPercentLevels[ei.ArtifactSpec_LESSER], float64(q1)) *
									math.Pow(artifactPercentLevels[ei.ArtifactSpec_NORMAL], float64(q2))
								lr, sr := calcRates(tMult, qMult)
								curMin := min(lr, sr)
								if curMin > bestTotal {
									bestTotal = curMin
									bestT[0], bestT[1], bestT[2] = t0, t1, t2
									bestQ[0], bestQ[1], bestQ[2] = q0, q1, q2
									bestLR = lr
									bestSR = sr
								}
							}
						}
					}
				}
			}

			actualLR, actualSR := calcRates(as.tachStonesPercent, as.quantStonesPercent)
			actualMin := min(actualLR, actualSR)
			isMatch := bestTotal > 0 && math.Abs(actualMin-bestTotal)/bestTotal < 1e-7
			if isMatch {
				as.tachWantMix = slices.Clone(as.tachStones)
				as.quantWantMix = slices.Clone(as.quantStones)
				as.bestLR = actualLR
				as.bestSR = actualSR
			} else {
				as.tachWantMix = bestT
				as.quantWantMix = bestQ
				as.bestLR = bestLR
				as.bestSR = bestSR
			}
			as.tachWant = as.tachWantMix[0] + as.tachWantMix[1] + as.tachWantMix[2]
			as.quantWant = as.quantWantMix[0] + as.quantWantMix[1] + as.quantWantMix[2]
			as.exactMixMatch = isMatch

			return stoneBonusIncrease
		}

		bestT := make([]int, 3)
		bestQ := make([]int, 3)
		var bestLR, bestSR float64
		bestKeepT4Total := 0.0
		bestKeepT4T := make([]int, 3)
		bestKeepT4Q := make([]int, 3)
		var bestKeepT4LR, bestKeepT4SR float64
		equippedT4 := as.tachStones[ei.ArtifactSpec_NORMAL]
		for t0 := 0; t0 <= pool[0]; t0++ {
			q0 := pool[0] - t0
			for t1 := 0; t1 <= pool[1]; t1++ {
				q1 := pool[1] - t1
				for t2 := 0; t2 <= pool[2]; t2++ {
					q2 := pool[2] - t2
					tMult := math.Pow(artifactPercentLevels[ei.ArtifactSpec_INFERIOR], float64(t0)) *
						math.Pow(artifactPercentLevels[ei.ArtifactSpec_LESSER], float64(t1)) *
						math.Pow(artifactPercentLevels[ei.ArtifactSpec_NORMAL], float64(t2))
					qMult := math.Pow(artifactPercentLevels[ei.ArtifactSpec_INFERIOR], float64(q0)) *
						math.Pow(artifactPercentLevels[ei.ArtifactSpec_LESSER], float64(q1)) *
						math.Pow(artifactPercentLevels[ei.ArtifactSpec_NORMAL], float64(q2))
					lr, sr := calcRates(tMult, qMult)
					curMin := min(lr, sr)
					if curMin > bestTotal {
						bestTotal = curMin
						bestT[0], bestT[1], bestT[2] = t0, t1, t2
						bestQ[0], bestQ[1], bestQ[2] = q0, q1, q2
						bestLR = lr
						bestSR = sr
					}
					if t2 == equippedT4 && curMin > bestKeepT4Total {
						bestKeepT4Total = curMin
						bestKeepT4T[0], bestKeepT4T[1], bestKeepT4T[2] = t0, t1, t2
						bestKeepT4Q[0], bestKeepT4Q[1], bestKeepT4Q[2] = q0, q1, q2
						bestKeepT4LR = lr
						bestKeepT4SR = sr
					}
				}
			}
		}

		// Prefer keeping the player's equipped T4 stone split when a non-T4-only
		// swap achieves at least 99% of the unconstrained optimum, so we don't
		// assume they have spare T4 stones to swap.
		if bestT[ei.ArtifactSpec_NORMAL] != equippedT4 && bestTotal > 0 && bestKeepT4Total >= bestTotal*0.99 {
			bestTotal = bestKeepT4Total
			bestT = bestKeepT4T
			bestQ = bestKeepT4Q
			bestLR = bestKeepT4LR
			bestSR = bestKeepT4SR
		}

		actualLR, actualSR := calcRates(as.tachStonesPercent, as.quantStonesPercent)
		actualMin := min(actualLR, actualSR)
		isMatch := bestTotal > 0 && math.Abs(actualMin-bestTotal)/bestTotal < 1e-7

		if isMatch {
			as.tachWantMix = slices.Clone(as.tachStones)
			as.quantWantMix = slices.Clone(as.quantStones)
			as.bestLR = actualLR
			as.bestSR = actualSR
		} else {
			as.tachWantMix = bestT
			as.quantWantMix = bestQ
			as.bestLR = bestLR
			as.bestSR = bestSR
		}
		as.tachWant = as.tachWantMix[0] + as.tachWantMix[1] + as.tachWantMix[2]
		as.quantWant = as.quantWantMix[0] + as.quantWantMix[1] + as.quantWantMix[2]
		as.exactMixMatch = isMatch

		return stoneBonusIncrease
	}

	// Simple search for those with only one average stone bonus value.
	bestI := 0
	var bestLR, bestSR float64
	for i := 0; i <= as.stones; i++ {
		stoneLayRate, stoneShipRate := calcRates(
			math.Pow(stoneBonusIncrease, float64(i)),
			math.Pow(stoneBonusIncrease, float64(as.stones-i)),
		)

		bestMin := min(stoneLayRate, stoneShipRate)
		if bestMin > bestTotal {
			bestTotal = bestMin
			bestI = i
			bestLR = stoneLayRate
			bestSR = stoneShipRate
		}
	}

	tStones := as.tachStones[ei.ArtifactSpec_INFERIOR] + as.tachStones[ei.ArtifactSpec_LESSER] + as.tachStones[ei.ArtifactSpec_NORMAL]

	chosenI := bestI
	chosenLR := bestLR
	chosenSR := bestSR

	if tStones >= 0 && tStones <= as.stones && bestTotal > 0 {
		stoneLayRate, stoneShipRate := calcRates(
			math.Pow(stoneBonusIncrease, float64(tStones)),
			math.Pow(stoneBonusIncrease, float64(as.stones-tStones)),
		)

		playerMin := min(stoneLayRate, stoneShipRate)
		// Check if player's mix is within 1e-7 relative difference of the maximum rate
		if math.Abs(playerMin-bestTotal)/bestTotal < 1e-7 {
			chosenI = tStones
			chosenLR = stoneLayRate
			chosenSR = stoneShipRate
		}
	}

	as.tachWant = chosenI
	as.quantWant = as.stones - chosenI
	as.bestLR = chosenLR
	as.bestSR = chosenSR
	qStones := as.quantStones[ei.ArtifactSpec_INFERIOR] + as.quantStones[ei.ArtifactSpec_LESSER] + as.quantStones[ei.ArtifactSpec_NORMAL]
	as.exactMixMatch = as.tachWant == tStones && as.quantWant == qStones

	return stoneBonusIncrease
}

func artifactIconName(prefix, abbrev string) string {
	if abbrev == "" {
		return ""
	}
	return prefix + abbrev
}

func buildArtifactImageCells(as artifactSet) [4]TableImageCell {
	extras := slices.Clone(as.extraSlotCounts)
	siabUsed := false
	useSIAB := as.siab.abbrev != "" && (as.compass.abbrev == "" || as.gusset.abbrev == "")
	if !useSIAB && as.siabSlots >= 1 && as.siabSlots <= 3 {
		extras = append(extras, as.siabSlots)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(extras)))
	extraIdx := 0

	makeCell := func(prefix, abbrev string, allowSIAB bool) TableImageCell {
		if abbrev != "" {
			return TableImageCell{Text: abbrev, IconName: artifactIconName(prefix, abbrev)}
		}
		if allowSIAB && useSIAB && !siabUsed {
			siabUsed = true
			return TableImageCell{Text: as.siab.abbrev, IconName: artifactIconName("SIAB_", as.siab.abbrev)}
		}
		if extraIdx < len(extras) {
			slots := extras[extraIdx]
			extraIdx++
			switch slots {
			case 3:
				return TableImageCell{Text: "L", IconName: "legendary"}
			case 2:
				return TableImageCell{Text: "E", IconName: "epic"}
			case 1:
				return TableImageCell{Text: "R", IconName: "rare"}
			}
		}
		return TableImageCell{}
	}

	return [4]TableImageCell{
		makeCell("defl_", as.deflector.abbrev, false),
		makeCell("metr_", as.metronome.abbrev, false),
		makeCell("comp_", as.compass.abbrev, true),
		makeCell("gusset_", as.gusset.abbrev, true),
	}
}

type stonesTableData struct {
	cols []TableImageColumn
	rows []TableImageRow
}

// DownloadCoopStatusStones will download the coop status for a given contract and coop ID
func DownloadCoopStatusStones(channelID string, contractID string, coopID string, details bool, soloName string, useBuffHistory bool, eeidOverride string) (string, string, []dc.EmbedField) {
	s, url, tiles, _ := DownloadCoopStatusStonesWithTable(channelID, contractID, coopID, details, soloName, useBuffHistory, eeidOverride)
	return s, url, tiles
}

// DownloadCoopStatusStonesWithTable downloads coop status and returns both text/tile and structured image table data.
func DownloadCoopStatusStonesWithTable(channelID string, contractID string, coopID string, details bool, soloName string, useBuffHistory bool, eeidOverride string) (string, string, []dc.EmbedField, stonesTableData) {
	coopStatus, _, dataTimestampStr, err := ei.GetCoopStatus(contractID, coopID, eeidOverride)
	if err != nil {
		return err.Error(), "", nil, stonesTableData{}
	}
	return renderCoopStatusStonesWithTable(channelID, contractID, coopStatus, details, soloName, useBuffHistory, dataTimestampStr)
}

func renderCoopStatusStones(channelID string, contractID string, coopStatus *ei.ContractCoopStatusResponse, details bool, soloName string, useBuffHistory bool, dataTimestampStr string) (string, string, []dc.EmbedField) {
	s, url, tiles, _ := renderCoopStatusStonesWithTable(channelID, contractID, coopStatus, details, soloName, useBuffHistory, dataTimestampStr)
	return s, url, tiles
}

func renderCoopStatusStonesWithTable(channelID string, contractID string, coopStatus *ei.ContractCoopStatusResponse, details bool, soloName string, useBuffHistory bool, dataTimestampStr string) (string, string, []dc.EmbedField, stonesTableData) {
	var builderURL strings.Builder
	var field []dc.EmbedField
	var imageRows []TableImageRow

	var builder strings.Builder
	eiContract, _ := ei.GetEggIncContract(contractID)
	dimension := ei.GameModifier_INVALID
	rate := 1.0
	if eiContract.ModifierSR != 1.0 {
		dimension = ei.GameModifier_SHIPPING_CAPACITY
		rate = eiContract.ModifierSR
	}
	if eiContract.ModifierELR != 1.0 {
		dimension = ei.GameModifier_EGG_LAYING_RATE
		rate = eiContract.ModifierELR
	}
	if eiContract.ModifierHabCap != 1.0 {
		dimension = ei.GameModifier_HAB_CAPACITY
		rate = eiContract.ModifierHabCap
	}

	skipArtifact := false
	if coopStatus.GetResponseStatus() != ei.ContractCoopStatusResponse_NO_ERROR {
		return ei.ContractCoopStatusResponse_ResponseStatus_name[int32(coopStatus.GetResponseStatus())], "", nil, stonesTableData{}
	}

	coopID := coopStatus.GetCoopIdentifier()
	trackedContract := FindContractByIDs(channelID, contractID, coopID)

	levels := []string{"T1", "T2", "T3", "T4", "T5"}
	rarity := []string{"C", "R", "E", "L"}
	deflector := map[string]float64{
		"T1C": 5.0,
		"T2C": 8.0,
		"T3C": 12.0, "T3R": 13.0,
		"T4C": 15.0, "T4R": 17.0, "T4E": 19.0, "T4L": 20.0,
	}
	metronome := map[string]float64{
		"T1C": 5.0,
		"T2C": 10.0, "T2R": 12.0,
		"T3C": 15.0, "T3R": 17.0, "T3E": 20.0,
		"T4C": 25.0, "T4R": 27.0, "T4E": 30.0, "T4L": 35.0,
	}
	compass := map[string]float64{
		"T1C": 5.0,
		"T2C": 10.0,
		"T3C": 20.0, "T3R": 22.0,
		"T4C": 30.0, "T4R": 35.0, "T4E": 40.0, "T4L": 50.0,
	}
	gussett := map[string]float64{
		"T1C": 5.0,
		"T2C": 10.0, "T2E": 12.0,
		"T3C": 15.0, "T3R": 16.0,
		"T4C": 20.0, "T4E": 22.0, "T4L": 25.0,
	}

	var artifactSets []artifactSet

	// Find maximum Colleggtibles
	maxCollectibleELR, maxColllectibleShip, maxColleggtibleHab, _ := ei.GetColleggtibleValues()
	colleggtibleStr := []string{}
	if maxColllectibleShip > 1.0 {
		colleggtibleStr = append(colleggtibleStr, fmt.Sprintf("🚚%2.4g%%", (maxColllectibleShip-1.0)*100))
	}
	if maxCollectibleELR > 1.0 {
		colleggtibleStr = append(colleggtibleStr, fmt.Sprintf("📦%2.4g%%", (maxCollectibleELR-1.0)*100))
	}
	if maxColleggtibleHab > 1.0 {
		colleggtibleStr = append(colleggtibleStr, fmt.Sprintf("🛖%2.4g%%", (maxColleggtibleHab-1.0)*100))
	}

	//baseLaying := 3.772
	//baseShipping := 7.148

	var totalContributions float64
	var contributionRatePerSecond float64
	setContractEstimate := true

	//alternateStr := ""

	if coopStatus.GetGrade() == ei.Contract_GRADE_UNSET {
		return "This isn't a V2 contract", "", field, stonesTableData{}
	}
	grade := int(coopStatus.GetGrade())

	artifactPercentLevels := []float64{1.02, 1.04, 1.05}

	everyoneDeflectorPercent := 0.0

	contributors := coopStatus.GetContributors()
	sort.Slice(contributors, func(i, j int) bool {
		return strings.ToLower(contributors[i].GetUserName()) < strings.ToLower(contributors[j].GetUserName())
	})

	for _, c := range contributors {

		totalContributions += c.GetContributionAmount()
		totalContributions += -(c.GetContributionRate() * c.GetFarmInfo().GetTimestamp()) // offline eggs
		contributionRatePerSecond += c.GetContributionRate()

		as := artifactSet{}
		as.deliveredEggs = c.GetContributionAmount()
		as.name = ei.NormalizePlayerNameForDisplay(c.GetUserName())
		as.nameRaw = c.GetUserName()
		as.userID = c.GetUserId()
		as.permitLevel = c.GetFarmInfo().GetPermitLevel()
		// Strip any multibyte characters from as.name and replace with ~
		/*
			cleanName := make([]rune, len(as.name))
			for i, r := range as.name {
				if r > 127 {
					cleanName[i] = '?'
				} else {
					cleanName[i] = r
				}
			}
			as.name = strings.ReplaceAll(string(cleanName), "\x00", "")
		*/
		p := c.GetProductionParams() // production params
		as.farmCapacity = p.GetFarmCapacity()
		as.farmPopulation = p.GetFarmPopulation()
		as.elr = p.GetElr()
		as.ihr = p.GetIhr()
		as.sr = p.GetSr() // This is per second, convert to hour
		as.sr *= 3600.0

		as.elr2 = as.elr * as.farmPopulation * 3600.0

		// To simulate colleggtibles we can multiply these Production Params by a percentage.
		//as.farmCapacity *= 1.05
		//as.elr *= 1.03
		//as.elr *= 1.05

		as.tachStones = make([]int, 3)
		as.tachStonesPercent = 1.0
		as.quantStones = make([]int, 3)
		as.quantStonesPercent = 1.0

		as.deflector.percent = 0.0
		as.compass.percent = 0.0
		as.metronome.percent = 0.0
		as.metronome.percent = 0.0

		fi := c.GetFarmInfo()
		researchComplete := true
		var missingResearch []string

		userLayRate := (1.0 / 30.0) * ei.GetCommonResearchLayRate(fi.GetCommonResearch()) * ei.GetEpicResearchLayRate(fi.GetEpicResearch())

		universalShippingMultiplier := ei.GetCommonResearchShippingRate(fi.GetCommonResearch()) * ei.GetEpicResearchShippingRate(fi.GetEpicResearch())
		hoverOnlyMultiplier := ei.GetCommonResearchHoverOnlyMultiplier(fi.GetCommonResearch())
		hyperloopOnlyMultiplier := ei.GetCommonResearchHyperloopOnlyMultiplier(fi.GetCommonResearch())

		universalHabCapacity := ei.GetCommonResearchHabCapacity(fi.GetCommonResearch())
		portalHabCapacity := ei.GetCommonResearchPortalHabCapacity(fi.GetCommonResearch())

		as.numSilos = fi.GetSilosOwned()
		as.siloMinutes = ei.GetSiloMinutes(as.numSilos, fi.GetEpicResearch())
		as.numVehicles = uint32(len(fi.GetVehicles()))
		as.maxVehicles = ei.GetFleetSize(fi.GetCommonResearch())
		highestVehicle := uint32(0)
		for _, v := range fi.GetVehicles() {
			if v > highestVehicle {
				highestVehicle = v
			}
		}
		as.missingVehicle = highestVehicle
		if fi.GetHyperloopStation() {
			as.missingVehicle = 11
		} else {
			if as.missingVehicle > 10 {
				as.missingVehicle = 10
			}
			if len(fi.GetVehicles()) == 0 {
				as.missingVehicle = 10
			}
		}
		as.missingTrainCars = false
		if fi.GetHyperloopStation() {
			availableTrainLength := ei.GetTrainLength(fi.GetCommonResearch())
			trainLengths := fi.GetTrainLength()
			for i, v := range fi.GetVehicles() {
				if v == 11 {
					if i < len(trainLengths) && trainLengths[i] < availableTrainLength {
						as.missingTrainCars = true
						break
					}
				}
			}
		}

		// Check for incomplete research
		relevantResearch := []string{
			"comfy_nests", "hen_house_ac", "improved_genetics", "time_compress",
			"timeline_diversion", "relativity_optimization", "leafsprings", "lightweight_boxes",
			"driver_training", "super_alloy", "quantum_storage", "hover_upgrades",
			"dark_containment", "neural_net_refine", "hyper_portalling", "hab_capacity1",
			"microlux", "grav_plating", "wormhole_dampening", "epic_egg_laying",
			"transportation_lobbyist",
		}

		for _, cr := range fi.GetCommonResearch() {
			if researchData, ok := ei.EggIncResearchesMap[cr.GetId()]; ok {
				if slices.Contains(relevantResearch, cr.GetId()) && cr.GetLevel() != uint32(researchData.Levels) {
					researchComplete = false
					missingResearch = append(missingResearch, fmt.Sprintf("%s %d/%d", cr.GetId(), cr.GetLevel(), researchData.Levels))
				}
			}
		}
		/*
			for _, er := range fi.GetEpicResearch() {
				if researchData, ok := ei.EggIncResearchesMap[er.GetId()]; ok {
					if slices.Contains(relevantResearch, er.GetId()) && er.GetLevel() != uint32(researchData.Levels) {
						//researchComplete = false
						missingResearch = append(missingResearch, fmt.Sprintf("%s %d/%d", er.GetId(), er.GetLevel(), researchData.Levels))
					}
				}
			}
		*/
		colleggtibleInfo := c.GetColleggtibleInfo()
		as.fallbackCollegg = colleggtibleInfo == nil
		as.colleggBuffs = ei.GetColleggtibleBuffsFromInfo(colleggtibleInfo)

		//userLayRate *= 3600 // convert to hr rate
		habPopulation := 0.0
		for _, hab := range fi.GetHabPopulation() {
			habPopulation += float64(hab)
		}
		habCapacity := 0.0
		for _, hab := range fi.GetHabCapacity() {
			habCapacity += float64(hab)
		}

		baseHab := 0.0
		for _, hab := range fi.GetHabs() {
			// Values 1->18 for each of these
			value := 0.0
			if hab != 19 {
				value = float64(ei.Habs[hab].BaseCapacity)
				if ei.IsPortalHab(ei.Habs[hab]) {
					value *= portalHabCapacity
				}
				value *= universalHabCapacity
			}
			baseHab += value
		}

		as.userLayRate = userLayRate
		as.baseHab = math.Round(baseHab)

		// Compare production hab capacity and production hab population
		if as.farmCapacity != habCapacity || habPopulation != as.farmPopulation {
			log.Printf("Farm Capacity and Farm Population do not match for %s: farmCapacity=%v, habCapacity=%v, farmPopulation=%v, habPopulation=%v, colleggtibleInfo=%v, userHabBuff=%v, maxHabColleggtible=%v",
				c.GetUserName(), as.farmCapacity, habCapacity, as.farmPopulation, habPopulation, colleggtibleInfo, as.colleggBuffs.Hab, maxColleggtibleHab)

			// Probably a colleggtible
		}

		//userLayRate *= 3600 // convert to hr rate
		as.baseLayingRate = as.userLayRate * as.baseHab * 3600.0 / 1e15
		//as.baseLayingRate = userLayRate * min(habPopulation, as.baseHab) * 3600.0 / 1e15

		userShippingCap, shippingNote := ei.GetVehiclesShippingCapacity(fi.GetVehicles(), fi.GetTrainLength(), universalShippingMultiplier, hoverOnlyMultiplier, hyperloopOnlyMultiplier)
		as.baseShippingRate = userShippingCap * 60 / 1e15

		offlineTime := -c.GetFarmInfo().GetTimestamp() / 60
		if offlineTime >= 5 {
			as.offline = fmt.Sprintf("🎣%s ", bottools.FmtDuration(time.Duration(offlineTime)*time.Minute))
		}
		if !researchComplete {
			as.missingResearch = append(as.missingResearch, strings.Join(missingResearch, ", "))
		}
		if len(shippingNote) > 0 {
			as.note = append(as.note, shippingNote)
		}

		as.staabArtifacts = make([]string, 4)
		as.artifactSlots = make([]string, 4)

		for i, artifact := range fi.GetEquippedArtifacts() {
			spec := artifact.GetSpec()
			strType := levels[spec.GetLevel()] + rarity[spec.GetRarity()]

			numStones, _ := ei.GetStones(spec.GetName(), spec.GetLevel(), spec.GetRarity())
			if numStones != len(artifact.GetStones()) {
				as.missingStones = true
				//as.note = append(as.note, fmt.Sprintf("%s %d/%d slots used", ei.ArtifactSpec_Name_name[int32(spec.GetName())], len(artifact.GetStones()), numStones))
			}

			as.artifactSlots[i] = fmt.Sprintf("%s%s", ei.ShortArtifactName[int32(spec.GetName())], strType)

			switch spec.GetName() {
			case ei.ArtifactSpec_TACHYON_DEFLECTOR:
				as.deflector.percent = deflector[strType]
				as.deflector.name = fmt.Sprintf("%s %s %2.0f%% %d slots", "Deflector", strType, as.deflector.percent, numStones)
				as.deflector.abbrev = strType
				as.staabArtifacts[i] = fmt.Sprintf("%s Defl.", strType)
				everyoneDeflectorPercent += as.deflector.percent
			case ei.ArtifactSpec_QUANTUM_METRONOME:
				as.metronome.percent = metronome[strType]
				as.metronome.name = fmt.Sprintf("%s %s %2.0f%% %d slots", "Metronome", strType, as.metronome.percent, numStones)
				as.metronome.abbrev = strType
				as.staabArtifacts[i] = fmt.Sprintf("%s Metro", strType)
			case ei.ArtifactSpec_INTERSTELLAR_COMPASS:
				as.compass.percent = compass[strType]
				as.metronome.name = fmt.Sprintf("%s %s %2.0f%% %d slots", "Compass", strType, as.compass.percent, numStones)
				as.compass.abbrev = strType
				as.staabArtifacts[i] = fmt.Sprintf("%s Comp", strType)
			case ei.ArtifactSpec_ORNATE_GUSSET:
				as.gusset.percent = gussett[strType]
				as.metronome.name = fmt.Sprintf("%s %s %2.0f%% %d slots", "Gusset", strType, as.metronome.percent, numStones)
				as.gusset.abbrev = strType
				as.staabArtifacts[i] = fmt.Sprintf("%s Gusset", strType)
			case ei.ArtifactSpec_SHIP_IN_A_BOTTLE:
				as.staabArtifacts[i] = fmt.Sprintf("%s SIAB", strType)
				if as.siab.abbrev == "" {
					as.siab.abbrev = strType
					as.siabSlots = numStones
				} else if numStones >= 1 && numStones <= 3 {
					as.extraSlotCounts = append(as.extraSlotCounts, numStones)
				}
			case ei.ArtifactSpec_UNKNOWN:
				as.staabArtifacts[i] = "Empty"
			default:
				if numStones >= 1 && numStones <= 3 {
					as.extraSlotCounts = append(as.extraSlotCounts, numStones)
				}
				if numStones == 3 {
					as.staabArtifacts[i] = "3 Slot"
				} else {
					as.staabArtifacts[i] = "Empty"
				}
			}

			for _, stone := range artifact.GetStones() {
				if stone.GetName() == ei.ArtifactSpec_TACHYON_STONE {
					as.tachStones[stone.GetLevel()]++
					value := artifactPercentLevels[stone.GetLevel()]
					as.tachStonesPercent *= value
					if value > as.tachStonesBest {
						as.tachStonesBest = value
					}
					as.tachStoneSlotted++
				}
				if stone.GetName() == ei.ArtifactSpec_QUANTUM_STONE {
					as.quantStones[stone.GetLevel()]++
					value := artifactPercentLevels[stone.GetLevel()]
					as.quantStonesPercent *= value
					if value > as.quantStonesBest {
						as.quantStonesBest = value
					}
					as.quantStoneSlotted++
				}
			}

			// Now the count of stone slots
			as.stones += len(artifact.GetStones())
		}

		if as.deflector.percent == 0.0 {

			bestDeflectorPercent := 0.0
			lastDeflectorPercent := 0.0
			for _, b := range c.BuffHistory {
				if b.GetEggLayingRate() > 1.0 {
					buffElr := math.Round((b.GetEggLayingRate() - 1.0) * 100.0)
					if buffElr > bestDeflectorPercent {
						bestDeflectorPercent = buffElr
					}
					lastDeflectorPercent = buffElr
				}
			}
			if bestDeflectorPercent == 0.0 {
				if as.name != "[departed]" {
					as.note = append(as.note, "Missing Deflector")
				}
			} else if !useBuffHistory {
				if as.baseLayingRate == 0 && as.baseShippingRate == 0 {
					everyoneDeflectorPercent += lastDeflectorPercent
				}
			} else if useBuffHistory {
				as.note = append(as.note, fmt.Sprintf("DEFL from BuffHist %2.0f%%", bestDeflectorPercent))
				as.deflector.abbrev = fmt.Sprintf("%2.0f%%", bestDeflectorPercent)
				as.deflector.percent = bestDeflectorPercent
				everyoneDeflectorPercent += as.deflector.percent
			}
		}
		artifactSets = append(artifactSets, as)
	}
	// Sort the player list by delivered eggs, descending to create pseudo boost order
	sort.Slice(artifactSets, func(i, j int) bool {
		return artifactSets[i].deliveredEggs > artifactSets[j].deliveredEggs
	})

	var sandboxPlayers []SandboxPlayer
	for i, as := range artifactSets {
		tokensStr := "5"
		teStr := "50"
		discordUserID := ""

		if userID, err := farmerstate.GetDiscordUserIDFromEiIgn(strings.TrimSpace(as.nameRaw)); err == nil {
			discordUserID = userID
		}

		metro, comp, gusset, defl := bottools.GetSandboxItemIndices(as.staabArtifacts)
		ihrDefl, ihrSIAB, monocle, chalice := "00", "00", "00", "00"

		if trackedContract != nil && discordUserID != "" {
			if booster := trackedContract.Boosters[discordUserID]; booster != nil {
				if booster.TokensWanted > 0 {
					tokensStr = strconv.Itoa(booster.TokensWanted)
				}
				if booster.TECount > 0 {
					teStr = strconv.Itoa(booster.TECount)
				}

				// Prefer linked-contract IHR set when present so sandbox mirrors tracked booster data.
				artifactLabels := sandboxArtifactLabelsFromBooster(booster)
				if len(artifactLabels) > 0 {
					chalice, monocle, ihrDefl, ihrSIAB = bottools.GetSandboxIHRItemIndices(artifactLabels)
				}
			}

			if teStr == "50" {
				if teSaved := farmerstate.GetMiscSettingString(discordUserID, "TE"); teSaved != "" {
					teStr = teSaved
				}
			}
		}

		if teStr == "50" {
			if teSaved := farmerstate.GetMiscSettingString(as.userID, "TE"); teSaved != "" {
				teStr = teSaved
			}
		}

		sp := SandboxPlayer{
			Name:         as.nameRaw,
			Tokens:       tokensStr,
			TE:           teStr,
			Mirror:       false,
			Colleggtible: as.colleggBuffs.Hab > 1.0 || as.colleggBuffs.ELR > 1.0 || as.colleggBuffs.SR > 1.0,
			Sink:         i == len(artifactSets)-1,
			Creator:      i == 0,
			Item1:        metro,
			Item2:        comp,
			Item3:        gusset,
			Item4:        defl,
			Item5:        chalice,
			Item6:        monocle,
			Item7:        ihrDefl,
			Item8:        ihrSIAB,
		}
		sandboxPlayers = append(sandboxPlayers, sp)
	}

	var tableHeader string
	var tableData []string

	needLegend := false
	anyColleggtibles := false
	showGlitch := false
	legendOrder := []string{"🚩", "💎", "🏠", "🧩", "🔹", "🎣", "🫙"}
	legendText := map[string]string{
		"🚩": "🚩Research",
		"💎": "💎Missing",
		"🏠": "🏠Filling(🐣CR)",
		"🧩": "🧩T/Q Swap",
		"🔹": "🔹Non-T4",
		"🎣": "🎣Away",
		"🫙": "🫙Silos",
	}
	legendSet := map[string]bool{}
	addLegend := func(key string) { legendSet[key] = true }
	const precisionConst float64 = 1e4
	formatCollegg := func(emoji string, diff float64) string {
		val := fmt.Sprintf("%.2f", diff)
		val = strings.TrimSuffix(val, "0")
		val = strings.TrimSuffix(val, "0")
		val = strings.TrimSuffix(val, ".")
		return val + emoji
	}

	// 1e15
	for idx, as := range artifactSets {

		if soloName != "" && strings.ToLower(as.nameRaw) != soloName {
			continue
		}
		isDeparted := as.name == "[departed]" || as.nameRaw == "[departed]"
		if as.baseHab > 0 {
			as.baseLayingRate = as.userLayRate * as.farmPopulation * 3600.0 / 1e15
		} else {
			as.baseLayingRate = 0
		}

		layingRate := as.baseLayingRate * (1 + as.metronome.percent/100.0) * eiContract.Grade[grade].ModifierELR
		shippingRate := (as.baseShippingRate) * (1 + as.compass.percent/100.0) * eiContract.Grade[grade].ModifierSR

		privateFarm := false
		// Determine Colleggtible Increase
		if as.fallbackCollegg {
			if as.baseHab > 0.0 {
				collegHab := as.farmCapacity / (as.baseHab * (1 + as.gusset.percent/100.0))
				if collegHab < 1.00 {
					collegHab = 1.00
				}
				as.colleggBuffs.Hab = math.Round(collegHab*precisionConst) / precisionConst
			} else {
				as.colleggBuffs.Hab = 1.0
			}
		}
		if maxColleggtibleHab > 1.0 {
			roundedCollegHab := math.Round(as.colleggBuffs.Hab*precisionConst) / precisionConst
			if roundedCollegHab > 1.000 && roundedCollegHab < maxColleggtibleHab {
				//log.Printf("Colleggtible Egg Laying Rate Factored in with %2.2f%%\n", collegELR)
				//as.collegg = append(as.collegg, fmt.Sprintf("ELR:%2.0f%%", (collegELR-1.0)*100.0))
				//farmerstate.SetMiscSettingString(as.name, "coll-elr", fmt.Sprintf("%2.0f%%", (collegELR-1.0)*100.0))
				val := formatCollegg("🛖", (as.colleggBuffs.Hab-1.0)*100.0)
				as.collegg = append(as.collegg, val)
				anyColleggtibles = true
			} else if as.colleggBuffs.Hab <= 1.0 && !isDeparted {
				as.collegg = append(as.collegg, "🛖")
				//anyColleggtiblesToShow = true
			}
		}

		stoneLayRateNow := layingRate * (1 + (everyoneDeflectorPercent-as.deflector.percent)/100.0)
		stoneLayRateNow *= math.Pow(1.02, float64(as.tachStones[ei.ArtifactSpec_INFERIOR]))
		stoneLayRateNow *= math.Pow(1.04, float64(as.tachStones[ei.ArtifactSpec_LESSER]))
		stoneLayRateNow *= math.Pow(1.05, float64(as.tachStones[ei.ArtifactSpec_NORMAL]))
		chickELR := as.elr * as.farmPopulation * 3600.0 / 1e15

		if stoneLayRateNow == 0.0 {
			privateFarm = true
			stoneLayRateNow = chickELR
			as.bestLR = stoneLayRateNow
			layingRate = stoneLayRateNow
		}
		if as.fallbackCollegg {
			if stoneLayRateNow > 0.0 {
				collegELR := chickELR / stoneLayRateNow
				as.colleggBuffs.ELR = math.Round(collegELR*precisionConst) / precisionConst
			} else {
				as.colleggBuffs.ELR = 1.0
			}
		}
		if maxCollectibleELR > 1.0 {
			roundedCollegELR := math.Round(as.colleggBuffs.ELR*precisionConst) / precisionConst
			if roundedCollegELR > 1.000 && roundedCollegELR < maxCollectibleELR {
				//log.Printf("Colleggtible Egg Laying Rate Factored in with %2.2f%%\n", collegELR)
				//as.collegg = append(as.collegg, fmt.Sprintf("ELR:%2.0f%%", (collegELR-1.0)*100.0))
				//farmerstate.SetMiscSettingString(as.name, "coll-elr", fmt.Sprintf("%2.0f%%", (collegELR-1.0)*100.0))
				val := formatCollegg("📦", (roundedCollegELR-1.0)*100.0)
				as.collegg = append(as.collegg, val)
				anyColleggtibles = true
			} else if as.colleggBuffs.ELR == 1.0 && !isDeparted {
				as.collegg = append(as.collegg, "📦")
				//anyColleggtiblesToShow = true
			}
		}

		stoneShipRateNow := shippingRate
		stoneShipRateNow *= math.Pow(1.02, float64(as.quantStones[ei.ArtifactSpec_INFERIOR]))
		stoneShipRateNow *= math.Pow(1.04, float64(as.quantStones[ei.ArtifactSpec_LESSER]))
		stoneShipRateNow *= math.Pow(1.05, float64(as.quantStones[ei.ArtifactSpec_NORMAL]))

		if stoneShipRateNow == 0.0 {
			stoneShipRateNow = as.sr / 1e15
			as.bestSR = stoneShipRateNow
			shippingRate = stoneShipRateNow
		}
		//log.Printf("Calc SR: %2.3f  param.Sr: %2.3f   Diff:%2.2f\n", stoneShipRateNow, as.sr/1e15, (as.sr/1e15)/stoneShipRateNow)
		if as.fallbackCollegg {
			if stoneShipRateNow > 0.0 {
				collegShip := (as.sr / 1e15) / stoneShipRateNow
				as.colleggBuffs.SR = math.Round(collegShip*precisionConst) / precisionConst
			} else {
				as.colleggBuffs.SR = 1.0
			}
		}

		if maxColllectibleShip > 1.0 {
			roundedCollegShip := math.Round(as.colleggBuffs.SR*precisionConst) / precisionConst
			if roundedCollegShip > 1.000 && roundedCollegShip < maxColllectibleShip {
				val := formatCollegg("🚚", (roundedCollegShip-1.0)*100.0)
				as.collegg = append(as.collegg, val)
				anyColleggtibles = true
			} else if as.colleggBuffs.SR == 1.0 && !isDeparted {
				as.collegg = append(as.collegg, "🚚")
			}
		}
		/*
			else{
				// Likely because of a change in in a coop deflector value since they last synced
				artifactSets[i].note = append(artifactSets[i].note, fmt.Sprintf("SR: %2.4f(q:%d) - ei.sr: %2.4f  ratio:%2.4f", shippingRate, as.quantStones, (as.sr/1e15), collegShip))
			}
		*/

		nonT4Note := formatNonT4StoneNote(as.tachStones, as.quantStones)
		if nonT4Note != "" {
			as.note = append(as.note, nonT4Note)
			artifactSets[idx].note = append(artifactSets[idx].note, nonT4Note)
			lookupOwnedStonesForNonT4(&as)
		}

		prevNotesLen := len(as.note)
		stoneBonusIncrease := applyIdealStoneMix(&as, layingRate, shippingRate, everyoneDeflectorPercent, privateFarm, artifactPercentLevels)
		if len(as.note) > prevNotesLen {
			artifactSets[idx].note = append(artifactSets[idx].note, as.note[prevNotesLen:]...)
		}

		needMixNote := ""
		if len(as.tachWantMix) > 0 && !as.exactMixMatch {
			needMixNote = fmt.Sprintf("Need: %s / %s", formatStoneMix(as.tachWantMix, "T"), formatStoneMix(as.quantWantMix, "Q"))
			as.note = append(as.note, needMixNote)
			artifactSets[idx].note = append(artifactSets[idx].note, needMixNote)
		}

		for i := 0; i <= as.stones; i++ {
			stoneLayRate := layingRate * math.Pow(1.05, float64(i))
			stoneShipRate := shippingRate * math.Pow(1.05, float64(as.stones-i))
			if !privateFarm {
				stoneLayRate *= (1 + (everyoneDeflectorPercent-as.deflector.percent)/100.0) * as.colleggBuffs.ELR
				stoneShipRate *= as.colleggBuffs.SR
			}

			soloData := []string{
				bottools.FitString(as.name, 12, bottools.StringAlignRight),
				bottools.AlignString(fmt.Sprintf("%d", i), 3, bottools.StringAlignCenter),
				bottools.AlignString(fmt.Sprintf("%d", as.stones-i), 3, bottools.StringAlignCenter),
				bottools.AlignString(fmt.Sprintf("%2.3f", stoneLayRate), 6, bottools.StringAlignCenter),
				bottools.AlignString(fmt.Sprintf("%2.3f", stoneShipRate), 6, bottools.StringAlignCenter),
				bottools.AlignString(as.deflector.abbrev, 3, bottools.StringAlignRight),
				bottools.AlignString(as.metronome.abbrev, 3, bottools.StringAlignRight),
				bottools.AlignString(as.compass.abbrev, 3, bottools.StringAlignRight),
				bottools.AlignString(as.gusset.abbrev, 3, bottools.StringAlignRight),
			}
			if len(as.collegg) > 0 {
				combined := append(as.collegg, as.note...)
				as.note = combined
			}
			soloData = append(soloData, bottools.AlignString(strings.Join(as.note, ","), 3, bottools.StringAlignLeft))
			as.soloData = append(as.soloData, soloData)

		}
		as.bestELR = min(as.bestLR, as.bestSR)

		var notes string
		if len(as.missingResearch) > 0 {
			notes += "🚩"
			needLegend = true
			addLegend("🚩")
		}
		if as.missingStones {
			needLegend = true
			notes += "💎"
			addLegend("💎")
		}

		if as.farmPopulation < as.farmCapacity {
			needLegend = true
			notes += "🏠"
			if as.farmPopulation/as.farmCapacity < 0.95 {
				notes += "🐣"
			}
			addLegend("🏠")
		} else if as.farmPopulation > as.farmCapacity {
			needLegend = true
			showGlitch = true
			notes += "🤥"
		}

		qStones := as.quantStones[ei.ArtifactSpec_INFERIOR] + as.quantStones[ei.ArtifactSpec_LESSER] + as.quantStones[ei.ArtifactSpec_NORMAL]
		tStones := as.tachStones[ei.ArtifactSpec_INFERIOR] + as.tachStones[ei.ArtifactSpec_LESSER] + as.tachStones[ei.ArtifactSpec_NORMAL]
		if !as.exactMixMatch {
			notes += "🧩"
			needLegend = true
			addLegend("🧩")
			setContractEstimate = false
		}

		tMatched := as.exactMixMatch || (len(as.tachWantMix) == 0 && as.tachWant == tStones)
		qMatched := as.exactMixMatch || (len(as.quantWantMix) == 0 && as.quantWant == qStones)
		if !as.exactMixMatch && len(as.tachWantMix) > 0 {
			tMatched = slices.Equal(as.tachStones, as.tachWantMix)
			qMatched = slices.Equal(as.quantStones, as.quantWantMix)
		}

		displayQ := fmt.Sprintf("%d", as.quantWant)
		paddingQ := bottools.StringAlignCenter
		if qMatched {
			displayQ += "√"
			paddingQ = bottools.StringAlignRight
		}

		displayT := fmt.Sprintf("%d", as.tachWant)
		paddingT := bottools.StringAlignCenter
		if tMatched {
			displayT += "√"
			paddingT = bottools.StringAlignRight
		}
		if nonT4Note != "" || stoneBonusIncrease != 1.05 {
			notes += "🔹"
			needLegend = true
			addLegend("🔹")
		}

		if as.offline != "" {
			needLegend = true
			notes += as.offline
			addLegend("🎣")
		}

		if as.numSilos != 10 && as.permitLevel == 1 {
			needLegend = true
			notes += "🫙"
			addLegend("🫙")
		}

		if soloName != "" {
			for _, d := range as.soloData {
				//log.Print(d)
				tableData = append(tableData, strings.Join(d, " "))
			}
			for i := 0; i <= as.stones; i++ {
				stoneLayRate := layingRate * math.Pow(1.05, float64(i))
				stoneShipRate := shippingRate * math.Pow(1.05, float64(as.stones-i))
				if !privateFarm {
					stoneLayRate *= (1 + (everyoneDeflectorPercent-as.deflector.percent)/100.0) * as.colleggBuffs.ELR
					stoneShipRate *= as.colleggBuffs.SR
				}
				artCells := buildArtifactImageCells(as)
				imageRows = append(imageRows, TableImageRow{
					Cells: []TableImageCell{
						{Text: ei.NormalizePlayerNameForDisplay(as.nameRaw)},
						{Text: fmt.Sprintf("%d", i)},
						{Text: fmt.Sprintf("%d", as.stones-i)},
						{Text: fmt.Sprintf("%2.3f", stoneLayRate)},
						{Text: fmt.Sprintf("%2.3f", stoneShipRate)},
						artCells[0],
						artCells[1],
						artCells[2],
						artCells[3],
						{Text: strings.Join(as.note, ",")},
					},
				})
			}
		} else {

			lBestELR := fmt.Sprintf("%2.3f", as.bestLR)
			if as.bestLR < 1.0 {
				lBestELR = fmt.Sprintf("%2.2fT", as.bestLR*1000.0)
			}
			lBestSR := fmt.Sprintf("%2.3f", as.bestSR)
			if as.bestSR < 1.0 {
				lBestSR = fmt.Sprintf("%2.2fT", as.bestSR*1000.0)
			}

			// Build tile info
			var tileBuilder strings.Builder
			prefix := ">>> "
			for _, c := range as.artifactSlots {
				md := ei.GetBotEmojiMarkdown(c)
				if strings.Contains(md, "unknown") {
					md = ""
				}
				fmt.Fprintf(&tileBuilder, "%s%s", prefix, md)
				prefix = ""
			}
			fmt.Fprintf(&tileBuilder, "\n %s %s\n %s %s\n", ei.GetBotEmojiMarkdown("afx_tachyon_stone_4"), strings.Replace(displayT, "√", " ⭐️", 1), ei.GetBotEmojiMarkdown("afx_quantum_stone_4"), strings.Replace(displayQ, "√", " ⭐️", 1))
			fmt.Fprintf(&tileBuilder, "**LR:** %2.3f\n**SR:** %2.3f\n", as.bestLR, as.bestSR)
			if len(as.collegg) > 0 {
				fmt.Fprintf(&tileBuilder, "🥚: %s\n", strings.Join(as.collegg, ","))
			}
			if nonT4Note != "" {
				fmt.Fprintf(&tileBuilder, "%s\n", nonT4Note)
			}
			if needMixNote != "" {
				fmt.Fprintf(&tileBuilder, "%s\n", needMixNote)
			}
			if len(notes) > 0 {
				for _, n := range strings.Split(notes, ",") {
					fmt.Fprintf(&tileBuilder, "%s\n", n)
				}
			}

			//url := bottools.GetStaabmiaLink(true, dimension, rate, int(everyoneDeflectorPercent), as.staabArtifacts, as.colleggSR)
			//link := fmt.Sprintf("[%s](%s)", ei.GetBotEmojiMarkdown("staab"), url)
			//link := fmt.Sprintf("[%s](%s)", "🌌", url)

			statsLine := []string{
				bottools.FitString(as.name, 12, bottools.StringAlignRight),
				bottools.AlignString(displayT, 3, paddingT),
				bottools.AlignString(displayQ, 3, paddingQ),
			}

			if details {
				// Details
				statsLine = append(statsLine,
					bottools.AlignString(lBestELR, 6, bottools.StringAlignCenter),
					bottools.AlignString(lBestSR, 6, bottools.StringAlignCenter),
				)

				if !skipArtifact {
					statsLine = append(statsLine,
						bottools.AlignString(as.deflector.abbrev, 3, bottools.StringAlignRight),
						bottools.AlignString(as.metronome.abbrev, 3, bottools.StringAlignRight),
						bottools.AlignString(as.compass.abbrev, 3, bottools.StringAlignRight),
						bottools.AlignString(as.gusset.abbrev, 3, bottools.StringAlignRight),
					)
				}
			} else {
				lBestELR := fmt.Sprintf("%2.3f", as.bestELR)
				if as.bestELR < 1.0 {
					lBestELR = fmt.Sprintf("%2.2fT", as.bestELR*1000.0)
				}
				statsLine = append(statsLine, bottools.AlignString(lBestELR, 6, bottools.StringAlignCenter))
			}

			if len(as.collegg) > 0 {
				statsLine = append(statsLine, bottools.AlignString(strings.Join(as.collegg, ",")+","+notes, 3, bottools.StringAlignLeft))
			} else {
				statsLine = append(statsLine, bottools.AlignString(notes, 3, bottools.StringAlignLeft))
			}

			tableData = append(tableData, strings.Join(statsLine, " "))

			tColor := ""
			if tMatched {
				tColor = "green"
			}
			qColor := ""
			if qMatched {
				qColor = "green"
			}
			imgCells := []TableImageCell{
				{Text: ei.NormalizePlayerNameForDisplay(as.nameRaw)},
				{Text: displayT, Color: tColor},
				{Text: displayQ, Color: qColor},
			}
			if details {
				imgCells = append(imgCells,
					TableImageCell{Text: lBestELR},
					TableImageCell{Text: lBestSR},
				)
				if !skipArtifact {
					artCells := buildArtifactImageCells(as)
					imgCells = append(imgCells, artCells[0], artCells[1], artCells[2], artCells[3])
				}
			} else {
				bestStr := fmt.Sprintf("%2.3f", as.bestELR)
				if as.bestELR < 1.0 {
					bestStr = fmt.Sprintf("%2.2fT", as.bestELR*1000.0)
				}
				imgCells = append(imgCells, TableImageCell{Text: bestStr})
			}
			noteStr := strings.ReplaceAll(notes, "🫙", "")
			if len(as.collegg) > 0 {
				if noteStr != "" {
					noteStr = strings.Join(as.collegg, ",") + "," + noteStr
				} else {
					noteStr = strings.Join(as.collegg, ",")
				}
			}
			noteCell := TableImageCell{Text: noteStr}
			if as.numSilos != 10 && as.permitLevel == 1 {
				noteCell.TrailingIconName = "silo"
			}
			imgCells = append(imgCells, noteCell)
			imageRows = append(imageRows, TableImageRow{Cells: imgCells})

			if !isDeparted {
				url := bottools.GetStaabmiaLink(true, dimension, rate, int(everyoneDeflectorPercent), as.staabArtifacts, as.colleggBuffs.SR, as.colleggBuffs.ELR, as.colleggBuffs.Hab)
				fmt.Fprintf(&builderURL, "🔗[%s](%s)\n", as.nameRaw, url)
				fmt.Fprintf(&tileBuilder, "[%sCalc](%s)", ei.GetBotEmojiMarkdown("staab"), url)
			}

			safeName := as.nameRaw
			if strings.HasPrefix(safeName, ">") {
				safeName = "\\" + safeName
			}

			field = append(field, dc.EmbedField{
				Name:   safeName,
				Value:  tileBuilder.String(),
				Inline: true,
			})
		}
	}
	// Now add headers since we know if we have all the columns
	var imageCols []TableImageColumn
	if soloName != "" {
		imageCols = []TableImageColumn{
			{Label: "NAME", Align: bottools.StringAlignLeft},
			{Label: "T", IconName: "afx_tachyon_stone_4", Align: bottools.StringAlignCenter},
			{Label: "Q", IconName: "afx_quantum_stone_4", Align: bottools.StringAlignCenter},
			{Label: "LR", Align: bottools.StringAlignRight},
			{Label: "SR", Align: bottools.StringAlignRight},
			{Label: "DFL", Align: bottools.StringAlignCenter},
			{Label: "MET", Align: bottools.StringAlignCenter},
			{Label: "COM", Align: bottools.StringAlignCenter},
			{Label: "GUS", Align: bottools.StringAlignCenter},
			{Label: "📓", Align: bottools.StringAlignLeft},
		}
		headerStr := []string{
			bottools.AlignString("Name", 12, bottools.StringAlignCenter),
			bottools.AlignString("T", 3, bottools.StringAlignCenter),
			bottools.AlignString("Q", 3, bottools.StringAlignCenter),
			bottools.AlignString("LR", 6, bottools.StringAlignCenter),
			bottools.AlignString("SR", 6, bottools.StringAlignCenter),
			bottools.AlignString("Dfl", 3, bottools.StringAlignRight),
			bottools.AlignString("Met", 3, bottools.StringAlignRight),
			bottools.AlignString("Com", 3, bottools.StringAlignRight),
			bottools.AlignString("Gus", 3, bottools.StringAlignRight),
		}

		headerStr = append(headerStr, bottools.AlignString("📓", 3, bottools.StringAlignLeft))

		for i, h := range headerStr {
			headerStr[i] = strings.ToUpper(h)
		}
		tableHeader = strings.Join(headerStr, " ")
	} else {
		imageCols = []TableImageColumn{
			{Label: "NAME", Align: bottools.StringAlignLeft},
			{Label: "T", IconName: "afx_tachyon_stone_4", Align: bottools.StringAlignCenter},
			{Label: "Q", IconName: "afx_quantum_stone_4", Align: bottools.StringAlignCenter},
		}
		if details {
			imageCols = append(imageCols,
				TableImageColumn{Label: "LR", Align: bottools.StringAlignRight},
				TableImageColumn{Label: "SR", Align: bottools.StringAlignRight},
			)
			if !skipArtifact {
				imageCols = append(imageCols,
					TableImageColumn{Label: "DFL", Align: bottools.StringAlignCenter},
					TableImageColumn{Label: "MET", Align: bottools.StringAlignCenter},
					TableImageColumn{Label: "COM", Align: bottools.StringAlignCenter},
					TableImageColumn{Label: "GUS", Align: bottools.StringAlignCenter},
				)
			}
		} else {
			imageCols = append(imageCols, TableImageColumn{Label: "ELR", Align: bottools.StringAlignRight})
		}
		imageCols = append(imageCols, TableImageColumn{Label: "📓", Align: bottools.StringAlignLeft})

		headerStr := []string{
			bottools.AlignString("Name", 12, bottools.StringAlignCenter),
			bottools.AlignString("T", 3, bottools.StringAlignCenter),
			bottools.AlignString("Q", 3, bottools.StringAlignCenter)}

		if details {
			headerStr = append(headerStr,
				bottools.AlignString("LR", 6, bottools.StringAlignCenter),
				bottools.AlignString("SR", 6, bottools.StringAlignCenter))

			// Skip Artifacts
			if !skipArtifact {
				headerStr = append(headerStr,
					bottools.AlignString("Dfl", 3, bottools.StringAlignRight),
					bottools.AlignString("Met", 3, bottools.StringAlignRight),
					bottools.AlignString("Com", 3, bottools.StringAlignRight),
					bottools.AlignString("Gus", 3, bottools.StringAlignRight),
				)
			}

			// Show Colleggtibles only if there are anyone not at max
		} else {
			headerStr = append(headerStr, bottools.AlignString("ELR", 6, bottools.StringAlignCenter))
		}
		headerStr = append(headerStr, bottools.AlignString("📓", 3, bottools.StringAlignCenter))

		for i, h := range headerStr {
			headerStr[i] = strings.ToUpper(h)
		}
		tableHeader = strings.Join(headerStr, " ")
	}

	var contractDurationSeconds float64
	var calcSecondsRemaining float64

	sandboxContract := trackedContract
	if sandboxContract == nil {
		sandboxContract = &Contract{ContractID: contractID}
	}
	targetAmount := eiContract.Grade[grade].TargetAmount[len(eiContract.Grade[grade].TargetAmount)-1]
	tokenMinutes := eiContract.MinutesPerToken
	contractLength := eiContract.Grade[grade].LengthInSeconds
	cxpToggle := eiContract.SeasonalScoring == ei.SeasonalScoringNerfed
	generatedSandboxURL, err := GenerateContractSandboxURLWithOptions(sandboxContract, sandboxPlayers, &ContractSandboxOptions{
		TargetEggOverride:             &targetAmount,
		TokenTimerMinutesOverride:     &tokenMinutes,
		ContractLengthSecondsOverride: &contractLength,
		CxpToggleOverride:             &cxpToggle,
	})
	sandboxURL := ""
	const maxStonesSandboxURLLen = 2000
	if err == nil && len(generatedSandboxURL) <= maxStonesSandboxURLLen {
		sandboxURL = generatedSandboxURL
		fmt.Fprintf(&builder, "Stones Report for %s %s/[**%s**](%s) | [**SR Sandbox**](%s)\n", ei.GetBotEmojiMarkdown("contract_grade_"+ei.GetContractGradeString(grade)), contractID, coopID, fmt.Sprintf("%s/%s/%s", "https://eicoop-carpet.netlify.app", contractID, coopID), sandboxURL)
	} else {
		fmt.Fprintf(&builder, "Stones Report for %s %s/[**%s**](%s)\n", ei.GetBotEmojiMarkdown("contract_grade_"+ei.GetContractGradeString(grade)), contractID, coopID, fmt.Sprintf("%s/%s/%s", "https://eicoop-carpet.netlify.app", contractID, coopID))
	}
	if eiContract.ID != "" {
		nowTime := time.Now()
		startTime := nowTime
		endTime := nowTime
		endStr := "End:"
		secondsRemaining := int64(coopStatus.GetSecondsRemaining())
		if coopStatus.GetSecondsSinceAllGoalsAchieved() > 0 {
			startTime = startTime.Add(time.Duration(secondsRemaining) * time.Second)
			startTime = startTime.Add(-time.Duration(eiContract.Grade[grade].LengthInSeconds) * time.Second)
			calcSecondsRemaining = -coopStatus.GetSecondsSinceAllGoalsAchieved()
			endTime = endTime.Add(time.Duration(calcSecondsRemaining) * time.Second)
			contractDurationSeconds = endTime.Sub(startTime).Seconds()
		} else {
			startTime = startTime.Add(time.Duration(secondsRemaining) * time.Second)
			startTime = startTime.Add(-time.Duration(eiContract.Grade[grade].LengthInSeconds) * time.Second)
			totalReq := eiContract.Grade[grade].TargetAmount[len(eiContract.Grade[grade].TargetAmount)-1]
			calcSecondsRemaining = (totalReq - totalContributions) / contributionRatePerSecond
			endTime = nowTime.Add(time.Duration(calcSecondsRemaining) * time.Second)
			endStr = "Est End:"
			contractDurationSeconds = endTime.Sub(startTime).Seconds()
			if setContractEstimate {
				c := FindContractByIDs(channelID, contractID, coopID)
				if c != nil {
					expectedDuration := eiContract.Grade[grade].EstimatedDuration
					if expectedDuration == 0 {
						expectedDuration = time.Duration(eiContract.Grade[grade].LengthInSeconds) * time.Second
					}
					applyEstimatedContractDuration(c, startTime, nowTime, endTime, calcSecondsRemaining, contributionRatePerSecond, expectedDuration)
				}
			}
		}

		UpdateContractTime(coopStatus.GetContractIdentifier(), coopStatus.GetCoopIdentifier(), startTime, endTime, contractDurationSeconds)

		fmt.Fprintf(&builder, "Start: **<t:%d:t>**   %s: **<t:%d:t>** for **%v**\n", startTime.Unix(), endStr, endTime.Unix(), endTime.Sub(startTime).Round(time.Second))
		if eiContract.ModifierELR != 1.0 {
			fmt.Fprintf(&builder, "ELR Modifier: %2.2fx\n", eiContract.ModifierELR)
		}
		if eiContract.ModifierSR != 1.0 {
			fmt.Fprintf(&builder, "SR Modifier: %2.2fx\n", eiContract.ModifierSR)
		}
		if eiContract.ModifierHabCap != 1.0 {
			fmt.Fprintf(&builder, "Hab Capacity Modifier: %2.2fx\n", eiContract.ModifierHabCap)
		}
	}

	dropDeflector := getDeflectorDropPerc(artifactSets, everyoneDeflectorPercent)

	fmt.Fprintf(&builder, "Coop Deflector Bonus: %2.0f%%\n", everyoneDeflectorPercent)
	if dropDeflector > 0 {
		fmt.Fprintf(&builder, "Unused Deflector: %2.0f%%\n", dropDeflector)
	}
	if soloName == "" {
		fmt.Fprintf(&builder, "%s & %s show optimal quantity.\n", ei.GetBotEmojiMarkdown("afx_tachyon_stone_4"), ei.GetBotEmojiMarkdown("afx_quantum_stone_4"))
	} else {
		fmt.Fprint(&builder, "Showing all stone variations for solo report.\n")
	}
	if dataTimestampStr != "" {
		builder.WriteString(dataTimestampStr)
	}

	// Write out the table Header and Data
	builder.WriteString("```")
	fmt.Fprintf(&builder, "`%s`\n", tableHeader)
	for _, d := range tableData {
		fmt.Fprintf(&builder, "`%v`\n", d)
	}

	for _, as := range artifactSets {
		var missingItems []string

		if as.numSilos != 10 && as.permitLevel == 1 {
			missingItems = append(missingItems, ei.GetBotEmojiMarkdown("silo"))
		}
		if as.numVehicles < as.maxVehicles {
			missingItems = append(missingItems, ei.GetBotEmojiMarkdown(fmt.Sprintf("veh%d", as.missingVehicle)))
		}
		if as.missingTrainCars {
			missingItems = append(missingItems, ei.GetBotEmojiMarkdown("tl"))
		}
		if len(missingItems) > 0 {
			fmt.Fprintf(&builder, "**%s** %s\n", as.name, strings.Join(missingItems, " "))
		}
	}
	builder.WriteString("```")

	for _, as := range artifactSets {
		if len(as.note) > 0 {
			fmt.Fprintf(&builder, "**%s** Notes: %s\n", as.name, strings.Join(as.note, ", "))
		}
	}

	// Need to write out a legend for the stones
	if needLegend {
		parts := []string{"√ Match"}
		for _, key := range legendOrder {
			if legendSet[key] {
				parts = append(parts, legendText[key])
			}
		}
		if showGlitch {
			parts = append(parts, "🤥HabGlitch")
		}
		builder.WriteString(strings.Join(parts, " / "))
		builder.WriteString("\n")
	}
	if anyColleggtibles {
		fmt.Fprintf(&builder, "Colleggtibles show when less than %s\n", strings.Join(colleggtibleStr, ", "))
	}

	return builder.String(), builderURL.String(), field, stonesTableData{cols: imageCols, rows: imageRows}
}

// getDeflectorDropPerc will calculate the deflector drop percentage based on the players' ELR/SR ratio
// From staabmia https://srsandbox-staabmia.netlify.app/scripts.js
func getDeflectorDropPerc(players []artifactSet, totDeflector float64) float64 {
	if len(players) < 2 {
		return totDeflector
	}
	elrDivSrMin := players[0].elr2 / players[0].sr
	def := (totDeflector-players[0].deflector.percent)/100 + 1

	for _, p := range players {
		currentPlayer := p.elr2 / p.sr
		if currentPlayer < elrDivSrMin {
			elrDivSrMin = currentPlayer
			def = (totDeflector-p.deflector.percent)/100 + 1
		}
	}

	if elrDivSrMin < 1 {
		return 0
	}

	val1 := (def-1)*100 - (def/elrDivSrMin-1)*100
	return math.Min(math.Floor(val1), math.Round(totDeflector))
}
