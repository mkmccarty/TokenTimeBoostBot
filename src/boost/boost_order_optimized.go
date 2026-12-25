// Wonky Optimized Ordering — Smith's rule boost ordering and optimal token count solver.
// Reference: https://discord.com/channels/455380663013736479/1143650799277330523/1585376399303114947
package boost

import (
	"bytes"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strings"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

const (
	wonkyOptimizedOrderURL  = "https://discord.com/channels/455380663013736479/1143650799277330523/1585376399303114947"
	wonkyOptimizedOrderLink = "[Wonky Optimized Ordering](" + wonkyOptimizedOrderURL + ")"
	optimizedMaxRounds      = 5
	optimizedBaseFarmMin    = 10.0 // ~1 token per 10 minutes from gifts/videos
	optimizedZeroTokDivisor = 0.5  // avoid division by zero when sorting 0-token players
)

// optimizedTokenCandidates omits 3 tokens because a Supreme tach at 4 tokens dominates it.
var optimizedTokenCandidates = []int{0, 1, 2, 4, 5, 6, 7, 8}

// optimizedMinutesPerToken returns the effective minutes per token combining
// ~1 token per 10 min from farming plus the contract's token timer.
func optimizedMinutesPerToken(contract *Contract) float64 {
	farmRatePerMin := 1.0 / optimizedBaseFarmMin
	timerRatePerMin := 0.0
	if contract != nil && contract.MinutesPerToken > 0 {
		timerRatePerMin = 1.0 / float64(contract.MinutesPerToken)
	}
	return 1.0 / (farmRatePerMin + timerRatePerMin)
}

// optimizedFallbackArtifactSet returns the "beginning speedrunner" fallback set
// (T4C deflector, T3E metronome, T4R compass, T2E gusset) used when a player has
// no saved delivery artifacts.
func optimizedFallbackArtifactSet() ArtifactSet {
	keys := []string{"D-T4C", "M-T3E", "C-T4R", "G-T2E"}
	var arts []ei.Artifact
	for _, k := range keys {
		if a := ei.GetArtifactByKey(k); a != nil {
			arts = append(arts, *a)
		}
	}
	return getUserArtifacts("", &ArtifactSet{Artifacts: arts})
}

// hasSavedDeliveryArtifact reports whether the booster has at least one delivery artifact saved.
func hasSavedDeliveryArtifact(b *Booster) bool {
	if b == nil {
		return false
	}
	for _, a := range b.ArtifactSet.Artifacts {
		switch a.Type {
		case "Deflector", "Metronome", "Compass", "Gusset":
			return true
		}
	}
	return false
}

// optimizedBoosterDeliveryRate returns the effective final delivery rate for sorting
// and token optimization, falling back to the default speedrunner set if none are saved.
func optimizedBoosterDeliveryRate(b *Booster) float64 {
	if b == nil {
		return 0
	}
	if hasSavedDeliveryArtifact(b) || b.ArtifactSet.LayRate > 0 || b.ArtifactSet.ShipRate > 0 {
		if r := getBoosterDeliveryRate(b); r > 0 {
			return r
		}
	}
	fallback := optimizedFallbackArtifactSet()
	return math.Min(fallback.LayRate, fallback.ShipRate)
}

// optimizedDeflectorTier scores deflectors for Smith's rule tiebreaking:
// - T4L and T4E are treated equally (7).
// - T3R and T4C are both ranked as T4C (5).
func optimizedDeflectorTier(b *Booster) int {
	if b == nil {
		return -1
	}
	if !hasSavedDeliveryArtifact(b) {
		return 5 // Fallback set uses T4C deflector
	}
	for _, a := range b.ArtifactSet.Artifacts {
		if a.Type == "Deflector" {
			switch a.Quality {
			case "T4L", "T4E":
				return 7
			case "T4R":
				return 6
			case "T4C", "T3R":
				return 5
			case "T3E":
				return 4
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

// optimizedBoostDurationMin returns the fill duration in minutes for a booster using `tokens`
// (excluding token wait time).
func optimizedBoostDurationMin(b *Booster, tokens int) float64 {
	if b == nil {
		return CalculateBoostTime(0, tokens, 0, 20.0, 1.0)
	}
	te := max(b.TECount, 0)
	teMult := math.Pow(1.01, float64(te))
	artMult := 1.0
	if b.IHRRate > 0 && teMult > 0 {
		artMult = max(1.0, b.IHRRate/(7440.0*teMult))
	}
	return CalculateBoostTime(te, tokens, 0, 20.0, artMult)
}

// chooseOptimalTokens selects the token count in optimizedTokenCandidates that maximizes
// net coop eggs delivered given the player's delivery rate and the cumulative delivery rate
// of this player plus everyone boosting after them.
func chooseOptimalTokens(b *Booster, rate float64, suffixRate float64, minutesPerToken float64) int {
	bestTokens := 4
	bestScore := math.Inf(-1)
	for _, t := range optimizedTokenCandidates {
		durMin := optimizedBoostDurationMin(b, t)
		// Maximizing -(0.5 * rate * durMin) - (t * minutesPerToken * suffixRate)
		// weighs reaching full rate sooner against delaying this player and all downstream players.
		score := -0.5*rate*durMin - float64(t)*minutesPerToken*suffixRate
		if score > bestScore {
			bestScore = score
			bestTokens = t
		}
	}
	return bestTokens
}

type optimizedPlayerEntry struct {
	userID   string
	rolePrio int
	rate     float64
	deflTier int
	fuzzyIHR float64
	tokens   int
	signup   int
}

func smithRatio(rate float64, tokens int) float64 {
	denom := float64(tokens)
	if denom <= 0 {
		denom = optimizedZeroTokDivisor
	}
	return rate / denom
}

// reorderBoostersOptimized orders players by Smith's rule (delivery rate / optimal tokens),
// iterating up to 5 rounds to resolve the circular dependency between boost order and
// optimal token counts, and assigns the resulting optimal TokensWanted to each booster.
func reorderBoostersOptimized(contract *Contract, signupRank map[string]int) {
	if contract == nil || len(contract.Order) == 0 {
		return
	}

	minutesPerToken := optimizedMinutesPerToken(contract)
	entries := make([]optimizedPlayerEntry, 0, len(contract.Order))

	for _, id := range contract.Order {
		b := contract.Boosters[id]
		if b == nil {
			continue
		}
		baseIHR := b.IHRRate
		if baseIHR <= 0 {
			baseIHR = DefaultLeggyIHR
		}
		randomBonusMax := baseIHR * 0.06
		randomOffset := (rand.Float64()*2 - 1) * randomBonusMax
		b.FuzzyOffset = randomOffset
		b.IHRCalcLog = fmt.Sprintf("Optimized Fuzzy IHR (Base=%0.2f, Max=%0.2f, Offset=%0.2f, Sorted=%0.2f)",
			baseIHR, randomBonusMax, randomOffset, baseIHR+randomOffset)

		entries = append(entries, optimizedPlayerEntry{
			userID:   id,
			rolePrio: getBoosterRolePriority(b),
			rate:     optimizedBoosterDeliveryRate(b),
			deflTier: optimizedDeflectorTier(b),
			fuzzyIHR: baseIHR + randomOffset,
			tokens:   4, // Initial baseline before iterative convergence
			signup:   signupRank[id],
		})
	}

	sortEntries := func(s []optimizedPlayerEntry) {
		sort.SliceStable(s, func(i, j int) bool {
			if s[i].rolePrio != s[j].rolePrio {
				return s[i].rolePrio < s[j].rolePrio
			}
			rI := smithRatio(s[i].rate, s[i].tokens)
			rJ := smithRatio(s[j].rate, s[j].tokens)
			if math.Abs(rI-rJ) > 1e-9 {
				return rI > rJ
			}
			if s[i].deflTier != s[j].deflTier {
				return s[i].deflTier > s[j].deflTier
			}
			if math.Abs(s[i].fuzzyIHR-s[j].fuzzyIHR) > 1e-9 {
				return s[i].fuzzyIHR > s[j].fuzzyIHR
			}
			return s[i].signup < s[j].signup
		})
	}

	// Initial sort using baseline 4-token assumption.
	sortEntries(entries)

	for range optimizedMaxRounds {
		// Compute cumulative suffix delivery rate (self + everyone boosting after).
		suffixRates := make([]float64, len(entries))
		running := 0.0
		for i := len(entries) - 1; i >= 0; i-- {
			running += entries[i].rate
			suffixRates[i] = running
		}

		prevOrder := make([]string, len(entries))
		prevTokens := make([]int, len(entries))
		tokensChanged := false
		for i := range entries {
			prevOrder[i] = entries[i].userID
			prevTokens[i] = entries[i].tokens
			newTok := chooseOptimalTokens(contract.Boosters[entries[i].userID], entries[i].rate, suffixRates[i], minutesPerToken)
			if newTok != entries[i].tokens {
				entries[i].tokens = newTok
				tokensChanged = true
			}
		}

		sortEntries(entries)

		orderChanged := false
		for i := range entries {
			if entries[i].userID != prevOrder[i] {
				orderChanged = true
				break
			}
		}
		if !tokensChanged && !orderChanged {
			break
		}
	}

	newOrder := make([]string, len(entries))
	for i, e := range entries {
		newOrder[i] = e.userID
		if b := contract.Boosters[e.userID]; b != nil {
			b.TokensWanted = e.tokens
		}
	}
	contract.Order = newOrder
}

func optimizedDeflectorLabel(b *Booster) string {
	if b == nil {
		return "None (-1)"
	}
	if !hasSavedDeliveryArtifact(b) {
		return "T4C* (5)"
	}
	for _, a := range b.ArtifactSet.Artifacts {
		if a.Type == "Deflector" {
			tier := optimizedDeflectorTier(b)
			switch a.Quality {
			case "T4L", "T4E":
				return fmt.Sprintf("%s (%d)", a.Quality, tier)
			case "T3R":
				return fmt.Sprintf("T3R→T4C (%d)", tier)
			default:
				return fmt.Sprintf("%s (%d)", a.Quality, tier)
			}
		}
	}
	return "None (-1)"
}

func optimizedRoleLabel(b *Booster) string {
	switch getBoosterRolePriority(b) {
	case RolePrioritySIAB:
		return "SIAB"
	case RolePriorityHelper:
		return "Helper"
	case RolePriorityQuant:
		return "Quant"
	default:
		return "Main"
	}
}

// buildWonkyOptimizedTableData builds columns and rows displaying all Wonky Optimized Ordering sort details.
func buildWonkyOptimizedTableData(contract *Contract) ([]TableImageColumn, []TableImageRow, bool) {
	columns := []TableImageColumn{
		{Label: "#", Align: bottools.StringAlignRight},
		{Label: "Player", Align: bottools.StringAlignLeft},
		{Label: "Role", Align: bottools.StringAlignLeft},
		{Label: "Deliv", Align: bottools.StringAlignRight},
		{Label: "Tok", Align: bottools.StringAlignRight},
		{Label: "Rate/Tok", Align: bottools.StringAlignRight},
		{Label: "Defl (Tier)", Align: bottools.StringAlignLeft},
		{Label: "Fuzzy IHR", Align: bottools.StringAlignRight},
		{Label: "TE", Align: bottools.StringAlignRight},
	}

	usedFallback := false
	rows := make([]TableImageRow, 0, len(contract.Order))
	lastIdx := len(contract.Order) - 1

	for i, id := range contract.Order {
		b := contract.Boosters[id]
		if b == nil {
			continue
		}
		isFallback := !hasSavedDeliveryArtifact(b) && b.ArtifactSet.LayRate <= 0 && b.ArtifactSet.ShipRate <= 0
		if isFallback {
			usedFallback = true
		}

		rate := optimizedBoosterDeliveryRate(b)
		delivStr := fmt.Sprintf("%.2f", rate)
		if isFallback {
			delivStr += "*"
		}

		tok := b.TokensWanted
		tokStr := fmt.Sprintf("%d", tok)
		if i == lastIdx {
			tokStr = fmt.Sprintf("%d+", tok)
		}

		ratioStr := fmt.Sprintf("%.2f/t", smithRatio(rate, tok))

		baseIHR := b.IHRRate
		if baseIHR <= 0 {
			baseIHR = DefaultLeggyIHR
		}
		sortedIHR := baseIHR + b.FuzzyOffset
		ihrMult := sortedIHR / DefaultLeggyIHR
		var ihrStr string
		if b.FuzzyOffset != 0 {
			offsetMult := b.FuzzyOffset / DefaultLeggyIHR
			ihrStr = fmt.Sprintf("%.2fx (%+.2fx)", ihrMult, offsetMult)
		} else {
			ihrStr = fmt.Sprintf("%.2fx", ihrMult)
		}

		teStr := fmt.Sprintf("%d", max(b.TECount, 0))

		rows = append(rows, TableImageRow{
			Cells: []TableImageCell{
				{Text: fmt.Sprintf("%d", i+1)},
				{Text: b.DisplayName()},
				{Text: optimizedRoleLabel(b)},
				{Text: delivStr},
				{Text: tokStr},
				{Text: ratioStr},
				{Text: optimizedDeflectorLabel(b)},
				{Text: ihrStr},
				{Text: teStr},
			},
		})
	}

	return columns, rows, usedFallback
}

// RenderWonkyOptimizedTableImage renders a PNG table image showing all sorting details
// for Wonky Optimized Ordering.
func RenderWonkyOptimizedTableImage(contract *Contract) ([]byte, error) {
	columns, rows, _ := buildWonkyOptimizedTableData(contract)
	return RenderTableImage(columns, rows)
}

// BuildWonkyOptimizedPreviewMessage creates the ⚙️ preview message for Wonky Optimized Ordering.
func BuildWonkyOptimizedPreviewMessage(contract *Contract, showingOriginal bool) (dc.Message, error) {
	if contract == nil {
		return dc.Message{}, fmt.Errorf("contract is nil")
	}

	columns, rows, usedFallback := buildWonkyOptimizedTableData(contract)
	imgBytes, err := RenderTableImage(columns, rows)
	if err != nil {
		return dc.Message{}, err
	}

	mpt := optimizedMinutesPerToken(contract)
	var headerSb strings.Builder
	if showingOriginal {
		fmt.Fprintf(&headerSb, "## ⚙️ Boost Order: **%s** *(Original Sort Order; contract is now in Sign-up)*\n", wonkyOptimizedOrderLink)
	} else {
		fmt.Fprintf(&headerSb, "## ⚙️ Boost Order: **%s**\n", wonkyOptimizedOrderLink)
	}
	fmt.Fprintf(&headerSb, "**Contract:** `%s` | **Coop:** `%s` | **Eff. Token Time:** `%.2f min/tok` *(10m farm + %dm timer)*\n",
		contract.ContractID, contract.CoopID, mpt, contract.MinutesPerToken)
	headerSb.WriteString("**Hierarchy:**\n")
	headerSb.WriteString("-# **(1)** Role (`SIAB → Main → Helper → Quant`)\n")
	headerSb.WriteString("-# **(2)** Smith's Rule (`Delivery Rate / Optimal Tokens`)\n")
	headerSb.WriteString("-# **(3)** Deflector Tier (`T4L = T4E`, `T3R = T4C`)\n")
	headerSb.WriteString("-# **(4)** Fuzzy IHR (`±6%` random offset)\n")
	headerSb.WriteString("-# **(5)** Sign-up Order\n")
	if usedFallback {
		headerSb.WriteString("-# `*` Fallback artifacts (`T4C` defl, `T3E` metr, `T4R` comp, `T2E` guss)\n")
	}

	components := []dc.LayoutComponent{
		dc.TextDisplay{Content: headerSb.String()},
	}

	var files []dc.File
	if len(imgBytes) > 0 {
		components = append(components, dc.MediaGallery{
			Items: []dc.MediaItem{{URL: "attachment://boost_order.png"}},
		})
		files = []dc.File{{
			Name:        "boost_order.png",
			ContentType: "image/png",
			Reader:      bytes.NewReader(imgBytes),
		}}
	}

	components = append(components, dc.ActionRow{
		Components: []dc.InteractiveComponent{
			dc.Button{
				Label:    "Refresh",
				Style:    dc.ButtonSecondary,
				CustomID: "rc_#refresh#" + contract.ContractHash,
				Emoji:    &dc.Emoji{Name: "🔄"},
			},
			dc.Button{
				Label:    "Keep",
				Style:    dc.ButtonSecondary,
				CustomID: "rc_#keep#" + contract.ContractHash,
			},
			dc.Button{
				Label:    "Dismiss",
				Style:    dc.ButtonDanger,
				CustomID: "rc_#dismiss#" + contract.ContractHash,
			},
		},
	})

	return dc.Message{
		Components: components,
		Files:      files,
	}, nil
}
