package boost

import (
	"fmt"
	"log"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
)

const (
	modeOriginalFormula = 1
	modeStoneHuntMethod = 2
)

var (
	DefaultLeggyTE                = 100.0
	DefaultLeggyDeflectorBonus    = 0.20
	DefaultLeggyMetronome         = 1.35
	DefaultLeggyCompass           = 1.50
	DefaultLeggyGusset            = 1.25
	DefaultLeggyDeliverySlots     = 10.0
	DefaultLeggyIHR               = 7440.0
	DefaultLeggyChalice           = 1.40
	DefaultLeggyMonocle           = 1.30
	DefaultLeggyIHRSlots          = 8.0
	DefaultLeggyChickenRunPercent = 70.0
)

// calcLeggyBoost computes the boost tokens and multiplier dynamically based on TE.
func calcLeggyBoost(te float64) (tokens float64, multiplier float64) {
	teMult := math.Pow(1.01, te)
	if teMult > 100.0 {
		tokens = 2.0
	} else if teMult > 4.0 {
		tokens = 4.0
	} else if teMult > 2.0 {
		tokens = 5.0
	} else {
		tokens = 6.0
	}
	multiplier = calcBoostMulti(tokens)
	return tokens, multiplier
}

// GetSlashEstimateTime is the definition of the slash command
func GetSlashEstimateTime(cmd string) *dc.Command {
	teMin, teMax := 0, ei.MaxTE
	command := anywhereCommand(cmd, "Get an estimate of completion time of a contract.")
	command.Options = []dc.Option{
		dc.StringOption{
			Name:         "contract-id",
			Description:  "Contract ID",
			Autocomplete: true,
		},
		dc.BoolOption{
			Name:        "include-leggy",
			Description: "Include estimate for full leggy set.",
		},
		dc.BoolOption{
			Name:        "show-gg",
			Description: "Show Generous Gift (GG) scoring.",
		},
		dc.IntOption{
			Name:        "te-override",
			Description: "Override default TE (0-490) for this run.",
			MinValue:    &teMin,
			MaxValue:    &teMax,
		},
	}
	return &command
}

// HandleEstimateTimeCommand will handle the estimate-contract-time command
func HandleEstimateTimeCommand(e *dc.CommandEvent) {
	var contractID = ""
	var str = ""
	includeLeggySet := false
	showGG := false

	_ = e.Defer(false)

	if opt, ok := e.OptString("contract-id"); ok {
		contractID = opt
	} else {
		runningContract := FindContract(e.ChannelID())
		if runningContract != nil {
			contractID = runningContract.ContractID
		}
	}
	if opt, ok := e.OptBool("include-leggy"); ok {
		includeLeggySet = opt
	}
	if opt, ok := e.OptBool("show-gg"); ok {
		showGG = opt
	}

	var teOverride []float64
	if opt, ok := e.OptInt("te-override"); ok {
		teOverride = append(teOverride, float64(opt))
	}

	c := ei.EggIncContractsAll[contractID]
	if c.ID == "" {
		str = "No contract found in this channel, use the command parameters to pick one."
	} else if len(c.TargetAmount) == 0 {
		str = "Contract estimates are not available for predicted or incomplete contracts."
	}

	if str == "" {
		estimateText := GetContractEstimateString(contractID, includeLeggySet, showGG, teOverride...)

		_ = e.Followup(dc.Message{
			SuppressEmbeds: true,
			Components: []dc.LayoutComponent{
				dc.TextDisplay{Content: estimateText},
			},
		})
		return
	}

	_ = e.Followup(dc.Message{
		Content:        str,
		Ephemeral:      true,
		SuppressEmbeds: true,
	})
}

// GetSlashTestContractTime defines the home-server-only test-contract-time slash command.
func GetSlashTestContractTime(cmd string) *dc.Command {
	guildID := guildstate.GetGuildSettingString("DEFAULT", "home_guild")
	if guildID == "" {
		guildID = "DISABLED"
	}

	teMin, teMax := 0, ei.MaxTE
	command := guildOnlyCommand(cmd, "Compare BoostBot duration estimate with on-demand SR Sandbox simulation.")
	command.GuildID = guildID
	command.Options = []dc.Option{
		dc.StringOption{
			Name:         "contract-id",
			Description:  "Contract ID",
			Autocomplete: true,
		},
		dc.BoolOption{
			Name:        "include-leggy",
			Description: "Include estimate for full leggy set (default: true).",
		},
		dc.BoolOption{
			Name:        "show-gg",
			Description: "Show Generous Gift (GG) scoring (default: true).",
		},
		dc.IntOption{
			Name:        "te-override",
			Description: "Override default TE (0-490) for this run.",
			MinValue:    &teMin,
			MaxValue:    &teMax,
		},
	}
	return &command
}

// HandleTestContractTimeCommand handles the /test-contract-time command.
func HandleTestContractTimeCommand(e *dc.CommandEvent) {
	var contractID = ""
	var str = ""
	includeLeggySet := true
	showGG := true

	_ = e.Defer(false)

	if opt, ok := e.OptString("contract-id"); ok {
		contractID = opt
	} else {
		runningContract := FindContract(e.ChannelID())
		if runningContract != nil {
			contractID = runningContract.ContractID
		}
	}
	if opt, ok := e.OptBool("include-leggy"); ok {
		includeLeggySet = opt
	}
	if opt, ok := e.OptBool("show-gg"); ok {
		showGG = opt
	}

	var teOverride []float64
	if opt, ok := e.OptInt("te-override"); ok {
		teOverride = append(teOverride, float64(opt))
	}

	c := ei.EggIncContractsAll[contractID]
	if c.ID == "" {
		str = "No contract found in this channel, use the command parameters to pick one."
	} else if len(c.TargetAmount) == 0 {
		str = "Contract estimates are not available for predicted or incomplete contracts."
	}

	if str == "" {
		comparisonText := GetTestContractEstimateComparison(contractID, includeLeggySet, showGG, teOverride...)

		_ = e.Followup(dc.Message{
			SuppressEmbeds: true,
			Components: []dc.LayoutComponent{
				dc.TextDisplay{Content: comparisonText},
			},
		})
		return
	}

	_ = e.Followup(dc.Message{
		Content:        str,
		Ephemeral:      true,
		SuppressEmbeds: true,
	})
}

// fmtEstimateDur formats a duration rounded to the nearest minute, matching GetContractEstimateString.
func fmtEstimateDur(d time.Duration) string {
	s := d.Round(time.Minute).String()
	s = strings.TrimRight(s, "0s")
	if s == "" {
		return "0m"
	}
	return s
}

// fmtEstimateDelta formats the signed delta (sb - bb) in minutes/hours and percentage.
func fmtEstimateDelta(bb, sb time.Duration) string {
	diff := sb - bb
	sign := "+"
	absDiff := diff
	if diff < 0 {
		sign = "-"
		absDiff = -diff
	}
	rounded := absDiff.Round(time.Minute)
	diffStr := "0m"
	if rounded > 0 {
		diffStr = sign + fmtEstimateDur(rounded)
	}
	if bb <= 0 {
		return diffStr
	}
	pct := (sb.Seconds() - bb.Seconds()) / bb.Seconds() * 100.0
	return fmt.Sprintf("%s (%+.1f%%)", diffStr, pct)
}

// GetTestContractEstimateComparison returns the original BoostBot estimate-contract-time output
// followed by an on-demand comparison calculated via bottools.RunSRSandboxSimulation.
func GetTestContractEstimateComparison(contractID string, includeLeggySet bool, showGG bool, teOverride ...float64) string {
	c := ei.EggIncContractsAll[contractID]
	if c.ID == "" {
		return "No contract found in this channel, use the command parameters to pick one."
	}
	if len(c.TargetAmount) == 0 {
		return "Contract estimates are not available for predicted or incomplete contracts."
	}

	teVal := DefaultLeggyTE
	if len(teOverride) > 0 {
		teVal = teOverride[0]
	}

	origOutput := GetContractEstimateString(contractID, includeLeggySet, showGG, teOverride...)

	// Compute fresh BoostBot durations for the active TE so both sides use the same inputs.
	bbEst := getContractDurationEstimate(
		c,
		c.TargetAmount[len(c.TargetAmount)-1],
		float64(c.MaxCoopSize),
		c.LengthInSeconds,
		c.ModifierSR,
		c.ModifierELR,
		c.ModifierHabCap,
		false,
		teVal,
	)

	// Run on-demand SR Sandbox simulation across all presets.
	sbStart := time.Now()
	sbCmp := getContractDurationEstimateSRSandbox(
		c,
		c.TargetAmount[len(c.TargetAmount)-1],
		float64(c.MaxCoopSize),
		c.LengthInSeconds,
		c.ModifierSR,
		c.ModifierELR,
		c.ModifierHabCap,
		teVal,
	)
	sbElapsed := time.Since(sbStart)

	var b strings.Builder
	b.WriteString(origOutput)
	b.WriteString("\n**SR Sandbox On-Demand Comparison**")
	fmt.Fprintf(&b, " *(TE=%.0f, sim=%v)*\n", teVal, sbElapsed.Round(time.Microsecond))

	type cmpRow struct {
		label     string
		bb        time.Duration
		sb        time.Duration
		sbCS      float64
		sbCompass bool
	}
	rows := []cmpRow{
		{"Upper (basic)", bbEst.Upper, sbCmp.est.Upper, sbCmp.results["basic_set"].MaxCS, sbCmp.est.UpperCompass},
		{"Lower (solid)", bbEst.Lower, sbCmp.est.Lower, sbCmp.results["solid_set"].MaxCS, sbCmp.est.LowerCompass},
		{"Leggy", bbEst.Max, sbCmp.est.Max, sbCmp.results["leggy_set"].MaxCS, sbCmp.est.MaxCompass},
		{"Leggy SIAB", bbEst.SIAB, sbCmp.est.SIAB, sbCmp.results["leggy_siab"].MaxCS, sbCmp.est.SIABCompass},
		{"Leggy GG", bbEst.MaxGG, sbCmp.est.MaxGG, sbCmp.results["leggy_set_gg"].MaxCS, sbCmp.est.MaxGGCompass},
		{"Leggy SIAB GG", bbEst.SIABGG, sbCmp.est.SIABGG, sbCmp.results["leggy_siab_gg"].MaxCS, sbCmp.est.SIABGGCompass},
	}

	b.WriteString("```\n")
	fmt.Fprintf(&b, "%-14s %9s %9s %16s %8s\n", "Preset", "BoostBot", "SR Sandbx", "Delta (SB-BB)", "SB MaxCS")
	for _, r := range rows {
		label := r.label
		if r.sbCompass {
			label += "*"
		}
		fmt.Fprintf(&b, "%-14s %9s %9s %16s %8.0f\n",
			label,
			fmtEstimateDur(r.bb),
			fmtEstimateDur(r.sb),
			fmtEstimateDelta(r.bb, r.sb),
			r.sbCS,
		)
	}
	b.WriteString("```\n")

	leggyRes := sbCmp.results["leggy_set"]
	siabRes := sbCmp.results["leggy_siab"]
	fmt.Fprintf(&b, "-# Leggy SR Sandbox: **%s** | Rate: **%.2f q/hr** | Defl: **%.0f%%** (unused %.0f%%) | CS: Max **%.0f** / Mean **%.0f** / Min **%.0f**\n",
		bottools.FormatSRSandboxDuration(leggyRes.CompletionTime),
		leggyRes.CoopRate/1e15,
		leggyRes.TotalDeflector,
		leggyRes.UnusedDeflector,
		leggyRes.MaxCS,
		leggyRes.MeanCS,
		leggyRes.MinCS,
	)
	if len(leggyRes.Players) > 0 {
		p0 := leggyRes.Players[0]
		fmt.Fprintf(&b, "-# P0 (Creator): boost @ **%s** (dur **%s**), contrib **%.2fx**",
			bottools.FormatSRSandboxDuration(p0.TimeToBoost),
			bottools.FormatSRSandboxDuration(p0.BoostingTime),
			p0.ContributionRatio,
		)
		if len(leggyRes.Players) > 1 {
			sink := leggyRes.Players[len(leggyRes.Players)-1]
			fmt.Fprintf(&b, " | Sink: boost @ **%s**, contrib **%.2fx**",
				bottools.FormatSRSandboxDuration(sink.TimeToBoost),
				sink.ContributionRatio,
			)
		}
		if siabRes.SIABActive && siabRes.SIABSwapTime > 0 {
			fmt.Fprintf(&b, " | SIAB swap @ **%s**", bottools.FormatSRSandboxDuration(siabRes.SIABSwapTime))
		}
		b.WriteString("\n")
	}
	if sbCmp.est.UpperCompass || sbCmp.est.LowerCompass || sbCmp.est.MaxCompass || sbCmp.est.SIABCompass || sbCmp.est.MaxGGCompass || sbCmp.est.SIABGGCompass {
		b.WriteString("-# `*` indicates no-compass swap was faster in SR Sandbox.\n")
	}

	return b.String()
}

// GetContractEstimateString returns a string with the estimated completion time of a contract
func GetContractEstimateString(contractID string, includeLeggySet bool, showGG bool, teOverride ...float64) string {

	str := ""
	c := ei.EggIncContractsAll[contractID]
	if c.ID == "" {
		return "No contract found in this channel, use the command parameters to pick one."
	}
	if len(c.TargetAmount) == 0 {
		return "Contract estimates are not available for predicted or incomplete contracts."
	}

	teVal := DefaultLeggyTE
	hasOverride := false
	if len(teOverride) > 0 {
		teVal = teOverride[0]
		hasOverride = true
	}

	fairShare := 1.00
	isShortContract := c.ID == "quant-blitz" || (c.LengthInSeconds > 0 && float64(c.LengthInSeconds) < 45*60)
	if isShortContract {
		fairShare = 3.85
	}
	if c.MaxCoopSize == 1 {
		fairShare = 1.0
	}

	if hasOverride {
		cCopy := c
		estAll := getContractDurationEstimate(cCopy, cCopy.TargetAmount[len(cCopy.TargetAmount)-1], float64(cCopy.MaxCoopSize), cCopy.LengthInSeconds,
			cCopy.ModifierSR, cCopy.ModifierELR, cCopy.ModifierHabCap, false, teVal)
		cCopy.EstimatedDuration = estAll.Upper
		cCopy.EstimatedDurationLower = estAll.Lower
		cCopy.EstimatedDurationMax = estAll.Max
		cCopy.EstimatedDurationSIAB = estAll.SIAB
		cCopy.EstimatedDurationMaxGG = estAll.MaxGG
		cCopy.EstimatedDurationSIABGG = estAll.SIABGG
		cCopy.SIABCompass = estAll.SIABCompass
		cCopy.SIABGGCompass = estAll.SIABGGCompass
		cCopy.MaxCompass = estAll.MaxCompass
		cCopy.MaxGGCompass = estAll.MaxGGCompass
		cCopy.UpperCompass = estAll.UpperCompass
		cCopy.LowerCompass = estAll.LowerCompass

		if len(cCopy.TargetAmount) != 0 {
			BTA := math.Floor(float64(cCopy.EstimatedDuration.Minutes() / float64(cCopy.MinutesPerToken)))
			cCopy.TargetTval = 3.0
			if BTA > 42.0 {
				cCopy.TargetTval = 0.07 * BTA
			}
			BTALower := math.Floor(float64(cCopy.EstimatedDurationLower.Minutes() / float64(cCopy.MinutesPerToken)))
			cCopy.TargetTvalLower = 3.0
			if BTALower > 42.0 {
				cCopy.TargetTvalLower = 0.07 * BTALower
			}
		}
		cCopy.CxpMax = float64(getContractScoreEstimateWithDuration(cCopy, ei.Contract_GRADE_AAA,
			cCopy.EstimatedDurationMax,
			fairShare,
			100, 30,
			20, 0,
			cCopy.ChickenRuns,
			100, 5))

		cCopy.CxpMaxSiab = float64(getContractScoreEstimateWithDuration(cCopy, ei.Contract_GRADE_AAA,
			cCopy.EstimatedDurationSIAB,
			fairShare,
			100, int(cCopy.EstimatedDurationSIAB.Minutes()),
			20, 0,
			cCopy.ChickenRuns,
			100, 5))

		cCopy.CxpMaxGG = float64(getContractScoreEstimateWithDuration(cCopy, ei.Contract_GRADE_AAA,
			cCopy.EstimatedDurationMaxGG,
			fairShare,
			100, 30,
			20, 0,
			cCopy.ChickenRuns,
			100, 5))

		cCopy.CxpMaxSiabGG = float64(getContractScoreEstimateWithDuration(cCopy, ei.Contract_GRADE_AAA,
			cCopy.EstimatedDurationSIABGG,
			fairShare,
			100, int(cCopy.EstimatedDurationSIABGG.Minutes()),
			20, 0,
			cCopy.ChickenRuns,
			100, 5))

		cCopy.Cxp = float64(getContractScoreEstimate(cCopy, ei.Contract_GRADE_AAA,
			true, 1.0,
			fairShare,
			100, 30,
			20, 0,
			cCopy.ChickenRuns,
			100, 5))

		c = cCopy
	}
	eggStr := FindEggEmoji(c.EggName)
	tokenStr, _, _ := ei.GetBotEmoji("token")
	runStr, _, _ := ei.GetBotEmoji("icon_chicken_run")
	seasonalStr := ""
	if c.SeasonID != "" {
		seasonYear := strings.Split(c.SeasonID, "_")[1]
		seasonIcon := strings.Split(c.SeasonID, "_")[0]
		seasonEmote := map[string]string{"winter": "❄️", "spring": "🌷", "summer": "☀️", "fall": "🍂"}
		seasonalStr = fmt.Sprintf("Seasonal: %s %s\n", seasonEmote[seasonIcon], seasonYear)
	}

	// SR sandbox calls
	cxpToggle := false
	if c.ContractVersion == 2 {
		if c.SeasonalScoring == ei.SeasonalScoringNerfed {
			cxpToggle = true
		}
	}
	playerCount := c.MaxCoopSize
	if playerCount < 1 {
		playerCount = 1
	}
	leggyTokens, _ := calcLeggyBoost(teVal)
	leggyTokensStr := strconv.Itoa(int(leggyTokens))
	leggyTEStr := strconv.FormatFloat(teVal, 'f', -1, 64)
	players := make([]SandboxPlayer, 0, playerCount)
	for i := 0; i < playerCount; i++ {
		players = append(players, SandboxPlayer{
			Name:         fmt.Sprintf("Player %d", i),
			Tokens:       leggyTokensStr,
			TE:           leggyTEStr,
			Mirror:       false,
			Colleggtible: true,
			Sink:         i == playerCount-1,
			Creator:      i == 0,
			Item1:        "00",
			Item2:        "00",
			Item3:        "00",
			Item4:        "00",
			Item5:        "00",
			Item6:        "00",
			Item7:        "00",
			Item8:        "00",
		})
	}
	staabData, staabError := EncodeSandboxData(cxpToggle, c.TargetAmount[len(c.TargetAmount)-1],
		strconv.Itoa(c.MinutesPerToken), c.LengthInSeconds, c.MaxCoopSize, &c, players)
	if staabError != nil {
		// Fallback to the default SR Sandbox configuration if encoding fails
		staabData = "data=" + url.QueryEscape("v-5MTEwMDAwMC0wLTEzLTctNTAwLTYwLTEtMS0yLVBsYXllci01LTUw=B6mEavjeExzag")
	}

	str = fmt.Sprintf("%s%s **%s** [%s](%s), [SR Sandbox](https://srsandbox-staabmia.netlify.app/?%s)\n%s%d%s - %s/%dm - %s%d/%dm - 📏%s",
		ei.GetBotEmojiMarkdown("contract_grade_aaa"),
		eggStr, c.Name, c.ID,
		fmt.Sprintf("https://eicoop-carpet.netlify.app/?q=%s", c.ID),
		staabData,
		seasonalStr,
		c.MaxCoopSize, ei.GetBotEmojiMarkdown("icon_coop"),
		tokenStr, c.MinutesPerToken,
		runStr, c.ChickenRuns, c.ChickenRunCooldownMinutes,
		bottools.FmtDuration(time.Duration(c.LengthInSeconds)*time.Second))
	if c.ModifierSR != 1.0 && c.ModifierSR > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_sr", c.ModifierSR, false, "🛻"), c.ModifierSR)
	}
	if c.ModifierELR != 1.0 && c.ModifierELR > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_elr", c.ModifierELR, false, "🥚"), c.ModifierELR)
	}
	if c.ModifierHabCap != 1.0 && c.ModifierHabCap > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_hab_cap", c.ModifierHabCap, false, "🏠"), c.ModifierHabCap)
	}
	if c.ModifierEarnings != 1.0 && c.ModifierEarnings > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_earnings", c.ModifierEarnings, false, "💰"), c.ModifierEarnings)
	}
	if c.ModifierIHR != 1.0 && c.ModifierIHR > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_ihr", c.ModifierIHR, false, "🐣"), c.ModifierIHR)
	}
	if c.ModifierAwayEarnings != 1.0 && c.ModifierAwayEarnings > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_away_earnings", c.ModifierAwayEarnings, false, "🏝️💰"), c.ModifierAwayEarnings)
	}
	if c.ModifierVehicleCost != 1.0 && c.ModifierVehicleCost > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_vehicle_cost", c.ModifierVehicleCost, true, "🚗💲"), c.ModifierVehicleCost)
	}
	if c.ModifierResearchCost != 1.0 && c.ModifierResearchCost > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_research_cost", c.ModifierResearchCost, true, "📚💲"), c.ModifierResearchCost)
	}
	if c.ModifierHabCost != 1.0 && c.ModifierHabCost > 0.0 {
		str += fmt.Sprintf(" - %s %1.3gx", contractModifierEmoji("mod_hab_cost", c.ModifierHabCost, true, "🏠💲"), c.ModifierHabCost)
	}
	str += "\n"
	estStr := c.EstimatedDuration.Round(time.Minute).String()
	estStr = strings.TrimRight(estStr, "0s")
	if c.UpperCompass {
		estStr += " (no compass)"
	}
	estStrLower := c.EstimatedDurationLower.Round(time.Minute).String()
	estStrLower = strings.TrimRight(estStrLower, "0s")
	if c.LowerCompass {
		estStrLower += " (no compass)"
	}

	/*
		upperEstEmotes := fmt.Sprintf("%s%s%s%s",
			ei.GetBotEmojiMarkdown("defl_T4C"),
			ei.GetBotEmojiMarkdown("metr_T4L"),
			ei.GetBotEmojiMarkdown("comp_T4L"),
			ei.GetBotEmojiMarkdown("gusset_T4L"))
		lowerEstEmotes := fmt.Sprintf("%s%s%s%s%s%s",
			ei.GetBotEmojiMarkdown("defl_T4L"),
			ei.GetBotEmojiMarkdown("metr_T4L"),
			ei.GetBotEmojiMarkdown("comp_T4L"),
			ei.GetBotEmojiMarkdown("gusset_T4L"),
			ei.GetBotEmojiMarkdown("egg_carbonfiber"),
			ei.GetBotEmojiMarkdown("egg_pumpkin"))
	*/
	// A speedrun or fastrun of $CONTRACT with $NUMBER farmer(s) needing to ship $GOAL eggs is estimated to take about $TIME
	options := map[string]any{
		"decimals": 2,
		"trim":     true,
	}
	if estStrLower == estStr {
		str += fmt.Sprintf("**%v** for a fastrun needing to ship **%s** eggs\n",
			estStr,
			ei.FormatEIValue(c.TargetAmount[len(c.TargetAmount)-1], options))
	} else {
		str += fmt.Sprintf("**%v** - **%v** for a fastrun needing to ship **%s** eggs\n",
			estStrLower,
			estStr,
			ei.FormatEIValue(c.TargetAmount[len(c.TargetAmount)-1], options))
	}

	footerAboutCR := false

	if c.ContractVersion == 2 {
		// Two ranges of estimates
		// Speedrun w/ perfect set through to Sink with decent set
		// Fair share from 1.05 to 0.92
		scoreSink := getContractScoreEstimateWithDuration(c, ei.Contract_GRADE_AAA,
			c.EstimatedDurationLower, // Use faster duration at a 1.0 modifier
			0.92,                     // 0.92 Fair Share (Last booster sink)
			60, 45,                   // T4C SIAB for 45m
			15, 0, // T4C Deflector for full duration
			c.MaxCoopSize-1, // All Chicken Runs
			3, 100)          // Sink token use, sent at least 3 (max) and received a lot

		// Use the current season Grade AAA final CXP goal from periodicals as the numerator.
		gradeAAAFinalCxpGoal := ei.GetEggIncCurrentSeasonAAAFinalCxpGoal()
		if gradeAAAFinalCxpGoal <= 0 {
			gradeAAAFinalCxpGoal = 800_000.0
		}

		prevSeasonScore := 980_000.0
		if value := strings.TrimSpace(guildstate.GetGuildSettingString("DEFAULT", "top_season_score")); value != "" {
			if parsed, err := strconv.ParseFloat(value, 64); err == nil && parsed > 0 {
				prevSeasonScore = parsed
			}
		}
		csTarget := gradeAAAFinalCxpGoal / prevSeasonScore

		if c.SeasonalScoring != ei.SeasonalScoringNerfed { // Leggacies originally released before Sept 22, 2025
			var cs strings.Builder
			fmt.Fprintf(&cs, "CS Est: **%d** ", int64(c.Cxp))
			if c.ChickenRuns > c.MaxCoopSize-1 {
				footerAboutCR = true
				//fmt.Fprintf(&cs, "*+%.0f/%s* ", c.CxpRunDelta, ei.GetBotEmojiMarkdown("icon_chicken_run"))
			}
			cs.WriteString("(SR)")
			if c.MaxCoopSize > 1 {
				fmt.Fprintf(&cs, " - **%d** (Sink) ", scoreSink)
			}

			fmt.Fprintf(&cs, " - **%.0f** ", c.Cxp*csTarget) // 82% of max CXP for a fair share estimate
			if c.SeasonID == "" {
				cs.WriteString(("(Low Target)\n"))
			} else {
				cs.WriteString(("(Seasonal Target)\n"))
			}
			str += cs.String()
		} else { // Seasonal contracts released starting Sept 22, 2025
			str += fmt.Sprintf("CS Est: **%d** (SR) - **%.0f** (Seasonal Target)\n",
				int64(c.Cxp),
				c.Cxp*csTarget)
		}
		if includeLeggySet || showGG {
			gg, ugg, _ := ei.GetGenerousGiftEvent()
			ggicon := ""
			if gg > 1.0 {
				ggicon = ei.GetBotEmojiMarkdown("std_gg")
			}
			if ugg > 1.0 {
				// farmers with ultra
				//gg = ugg + (float64(contract.UltraCount) / float64(contract.CoopSize))
				ggicon = ei.GetBotEmojiMarkdown("ultra_gg")
			}
			if showGG && ggicon == "" {
				ggicon = ei.GetBotEmojiMarkdown("std_gg")
			}

			estStrMax := c.EstimatedDurationMax.Round(time.Minute).String()
			estStrMax = strings.TrimRight(estStrMax, "0s")
			maxComment := ""
			if c.MaxCompass {
				maxComment = " (no compass, 11 stones)"
			}
			str += fmt.Sprintf("Leggy Set: **%s** CS:**%d**%s", estStrMax, int64(c.CxpMax), maxComment)

			if c.CxpMaxSiab > c.CxpMax {
				estStrMaxSiab := c.EstimatedDurationSIAB.Round(time.Minute).String()
				estStrMaxSiab = strings.TrimRight(estStrMaxSiab, "0s")
				siabComment := "no gusset, 9 stones"
				if c.SIABCompass {
					siabComment = "no compass, 10 stones"
				}
				str += fmt.Sprintf(" / %s **%s** CS:**%d** (%s)\n", ei.GetBotEmojiMarkdown("SIAB_T4L"), estStrMaxSiab, int64(c.CxpMaxSiab), siabComment)
			} else {
				str += "\n"
			}

			if ggicon != "" {
				estStrGG := c.EstimatedDurationMaxGG.Round(time.Minute).String()
				estStrGG = strings.TrimRight(estStrGG, "0s")
				maxGGComment := ""
				if c.MaxGGCompass {
					maxGGComment = " (no compass, 11 stones)"
				}
				str += fmt.Sprintf("%s **%s** CS:**%d**%s", ggicon, estStrGG, int64(c.CxpMaxGG), maxGGComment)
				if c.CxpMaxSiab > c.CxpMax || c.CxpMaxSiabGG > c.CxpMaxGG {
					estStrGG := c.EstimatedDurationSIABGG.Round(time.Minute).String()
					estStrGG = strings.TrimRight(estStrGG, "0s")
					str += fmt.Sprintf(" / %s **%s** CS:**%d**", ei.GetBotEmojiMarkdown("SIAB_T4L"), estStrGG, int64(c.CxpMaxSiabGG))
				}
				str += fmt.Sprintf(" (6%s)\n", ei.GetBotEmojiMarkdown("token"))
			}

			fairShareStr := "1.0"
			if fairShare != 1.0 {
				fairShareStr = fmt.Sprintf("%.2f", fairShare)
			}
			boostTokensDisplay := leggyTokens
			if ggicon != "" && includeLeggySet {
				ggTokens := 6.0
				str += fmt.Sprintf("-# Leggy set %.0f TE, %.0f IHR & %.0f delivery stone sets, %s fair share, %.0f%s boost (%.0f%s for GG).\n",
					teVal, DefaultLeggyIHRSlots, DefaultLeggyDeliverySlots, fairShareStr, boostTokensDisplay, ei.GetBotEmojiMarkdown("token"), ggTokens, ei.GetBotEmojiMarkdown("token"))
			} else if ggicon != "" {
				ggTokens := 6.0
				str += fmt.Sprintf("-# Leggy set %.0f TE, %.0f IHR & %.0f delivery stone sets, %s fair share, %.0f%s boost.\n",
					teVal, DefaultLeggyIHRSlots, DefaultLeggyDeliverySlots, fairShareStr, ggTokens, ei.GetBotEmojiMarkdown("token"))
			} else {
				str += fmt.Sprintf("-# Leggy set %.0f TE, %.0f IHR & %.0f delivery stone sets, %s fair share, %.0f%s boost.\n",
					teVal, DefaultLeggyIHRSlots, DefaultLeggyDeliverySlots, fairShareStr, boostTokensDisplay, ei.GetBotEmojiMarkdown("token"))
			}

		}
		if footerAboutCR && c.MaxCoopSize > 1 {
			str += fmt.Sprintf("-# CoopSize-1 used for CR, extras **+%.0f**/%s\n",
				c.CxpRunDelta,
				ei.GetBotEmojiMarkdown("icon_chicken_run"))
		}

		if c.SeasonalScoring != ei.SeasonalScoringNerfed && c.MaxCoopSize > 1 {
			if math.Round(c.TargetTval*100)/100 == math.Round(c.TargetTvalLower*100)/100 {
				str += fmt.Sprintf("Target TVal: **%.2f**\n", c.TargetTval)
			} else {
				str += fmt.Sprintf("Target TVal: **%.2f** for lower estimate\n", c.TargetTvalLower)
				str += fmt.Sprintf("Target TVal: **%.2f** for upper estimate\n", c.TargetTval)
			}
		}
	}

	noteStr := ""
	if c.ContractVersion == 1 {
		noteStr = fmt.Sprintf("**ELITE V1 contract** last seen <t:%d:D>.\n", c.ValidFrom.Unix())
	} else if c.ValidUntil.Before(time.Now().UTC()) {
		noteStr = fmt.Sprintf("**Unavailable V2 contract** last seen <t:%d:D>.\n", c.ValidFrom.Unix())
		noteStr += getContractPredLine(c.ID)
	}

	return noteStr + str
}

func contractModifierEmoji(baseName string, value float64, lowerIsEasier bool, fallback string) string {
	isEasier := value > 1.0
	if lowerIsEasier {
		isEasier = value < 1.0
	}
	suffix := "_amber"
	if isEasier {
		suffix = "_green"
	}
	if emoji, ok := ei.GetBotEmojiMarkdownIfExists(baseName + suffix); ok {
		return emoji
	}
	return fallback
}

// getContractPredLine returns a single prediction line for an unavailable contract,
// including the ultra prediction date on the same line if the contract is a PE ultra.
func getContractPredLine(contractID string) string {
	c, ok := ei.EggIncContractsAll[contractID]
	if !ok {
		return ""
	}

	_, wedTime, friTime, _ := contractTimes9amPacific(0)

	wed, friPE, friUltra := GetPredictionBrackets()

	var bracket []ei.EggIncContract
	var baseTime time.Time
	switch {
	case c.HasPE && !c.Ultra:
		bracket, baseTime = friUltra, friTime
	case c.HasPE && c.Ultra:
		bracket, baseTime = friPE, friTime
	default:
		bracket, baseTime = wed, wedTime
	}

	pos := -1
	for idx, bc := range bracket {
		if bc.ID == contractID {
			pos = idx
			break
		}
	}
	if pos < 0 {
		return ""
	}

	predDate := baseTime.AddDate(0, 0, 7*pos)
	line := fmt.Sprintf("-# 🔮 %s", bottools.WrapTimestamp(predDate.Unix(), bottools.TimestampShortDate))

	if c.HasPE && !c.Ultra {
		pePos := pos + len(friPE)
		ultraDate := friTime.AddDate(0, 0, 7*pePos)
		line += fmt.Sprintf(" · %s %s", ei.GetBotEmojiMarkdown("ultra"), bottools.WrapTimestamp(ultraDate.Unix(), bottools.TimestampShortDate))
	}

	return line + "\n"
}

// calculateSingleEstimate computes the completion duration for a contract
// using the provided artifact and player configuration.
// Returns the estimated duration in hours.
func calculateSingleEstimate(
	est estimatePlayer,
	c ei.EggIncContract,
	contractEggsTotal float64,
	numFarmers float64,
	contractLengthInSeconds int,
	modifierSR float64,
	modifierELR float64,
	modifierHabCap float64,
	deflectorsOnFarmer float64,
	debug bool,
) float64 {
	modHab := modifierHabCap
	modELR := modifierELR
	modShip := modifierSR

	slots := est.deliverySlots
	deflectorBonus := est.deflectorBonus
	colELR := est.colELR
	colShip := est.colShip
	colHab := est.colHab

	// Base rate with T4L Metronome +35% and T4L Gusset +25%
	baseELR := 3.772 * est.metronome * est.gusset
	// Base rate with T4L Compass +50%
	baseShipping := 7.148 * est.compass
	maxShipping := baseShipping * math.Pow(1.05, slots) * colShip
	contractBaseELR := baseELR * modELR * modHab
	contractShipCap := maxShipping * modShip
	deflectorMultiplier := 1.0 + deflectorBonus*deflectorsOnFarmer
	bestTotal := 0.0
	intSlots := int(slots)

	if debug {
		log.Printf("id: %v\n", est.id)
		log.Printf("slots: %v\n", slots)
		log.Printf("modELR: %v\n", modELR)
		log.Printf("modShip: %v\n", modShip)
		log.Printf("modHab: %v\n", modHab)
		log.Printf("colELR: %v\n", colELR)
		log.Printf("colShip: %v\n", colShip)
		log.Printf("colHab: %v\n", colHab)
		log.Printf("baseELR: %v\n", baseELR)
		log.Printf("baseShipping: %v\n", baseShipping)
		log.Printf("maxShipping: %v\n", maxShipping)
		log.Printf("contractBaseELR: %v\n", contractBaseELR)
		log.Printf("contractShipCap: %v\n", contractShipCap)
		log.Printf("deflectorMultiplier: %v\n", deflectorMultiplier)
	}

	if est.calcMode == modeStoneHuntMethod {
		tachStones := 0
		quantStones := 0
		bestELR := 0.0
		bestSR := 0.0
		for i := 0; i <= intSlots; i++ {
			stoneLayRate := contractBaseELR
			stoneLayRate *= deflectorMultiplier
			stoneLayRate *= math.Pow(1.05, float64(i)) * colELR * colHab

			stoneShipRate := baseShipping * math.Pow(1.05, float64((intSlots-i))) * colShip * modShip

			bestMin := min(stoneLayRate, stoneShipRate)
			if bestMin > bestTotal {
				bestTotal = bestMin
				tachStones = i
				quantStones = intSlots - i
				bestELR = stoneLayRate
				bestSR = stoneShipRate
				est.contractELR = stoneLayRate
			} else if bestTotal > 0 {
				break
			}
		}
		if debug {
			log.Printf("tachStones: %v\n", tachStones)
			log.Printf("quantStones: %v\n", quantStones)
			log.Printf("bestELR: %v\n", bestELR)
			log.Printf("bestSR: %v\n", bestSR)
			log.Printf("boundedELR: %v\n", bestTotal)
		}
	} else {
		// Original formula method from Halcyon
		tachStones := slots +
			((modShip * colShip) / (modELR * colELR * modHab * colHab)) -
			deflectorsOnFarmer*slots/(slots+(modShip*colShip)/(modELR*colELR*modHab*colHab))
		tachBounded := max(0.0, min(slots, tachStones))
		tachMultiplier := math.Pow(1.05, tachBounded)
		contractELR := contractBaseELR * deflectorMultiplier * tachMultiplier
		est.contractELR = contractELR
		bestTotal = min(contractShipCap, contractELR)
		if debug {
			log.Printf("tachStones: %v\n", tachStones)
			log.Printf("tachBounded: %v\n", tachBounded)
			log.Printf("tachMultiplier: %v\n", tachMultiplier)
			log.Printf("contractELR: %v\n", contractELR)
			log.Printf("boundedELR: %v\n", bestTotal)
		}
	}

	est.boundedELR = bestTotal
	eggsTotal := contractEggsTotal / 1e15
	timerTokens := 1.0
	if c.MinutesPerToken > 0 {
		timerTokens = 60.0 / float64(c.MinutesPerToken)
	}
	tokenRate := (6.0 * est.generousGifts) + timerTokens

	// For short contracts (< 45m), run the full SR Sandbox event-driven simulation so
	// token arrivals, staged boosts, and all-player hatching match staabmia's SR Sandbox.
	if float64(contractLengthInSeconds) < 45*60 {
		estimate := calculateSRSandboxEstimate(est, c, contractEggsTotal, numFarmers, contractLengthInSeconds, modifierSR, modifierELR, modifierHabCap, debug)
		if debug {
			log.Printf("Short contract SR Sandbox estimate (%s): %v (hours: %f)\n", est.id, time.Duration(estimate*float64(time.Hour)), estimate)
		}
		return estimate
	}

	tokensPerHourAllPlayers := tokenRate * numFarmers
	hoursPerTokenAllPlayers := 1.0 / tokensPerHourAllPlayers
	rampUpHours := est.boostTokens * hoursPerTokenAllPlayers

	unusedRatioELR := max(1.0, est.contractELR/bestTotal)
	population := (11_340_000_000 * est.gusset * modHab * est.colHab) / unusedRatioELR
	populationForCR := population * (est.chickenRunPercent / 100.0)
	crPopulation := populationForCR * 0.05 * max(1.0, numFarmers-1.0)
	if numFarmers == 1 {
		crPopulation = population
	}
	adjustedPop := max(populationForCR, population-crPopulation)

	ihr := est.ihr * est.chalice * math.Pow(1.04, est.ihrSlots) * est.colIHR
	ihr *= math.Pow(1.01, est.te)
	boostTime := adjustedPop / (ihr * 12 * (est.monocle * est.boostMultiplier)) / 60

	if debug {
		log.Printf("ihr: %v\n", ihr)
		log.Printf("unusedRatioELR: %v\n", unusedRatioELR)
		log.Printf("Useful population: %v\n", population)
		log.Printf("populationForCR: %v\n", populationForCR)
		log.Printf("crPopulation: %v\n", crPopulation)
		log.Printf("adjustedPop: %v\n", adjustedPop)
		log.Print("boostTime (h): ", boostTime)
		log.Printf("rampUpHours (before boost): %v\n", rampUpHours)
	}

	if est.calcMode == modeOriginalFormula {
		rampUpHours += (est.boostTokens / tokenRate) + (10.0 / 60.0)
	} else {
		rampUpHours += (est.boostTokens / tokenRate) + boostTime
	}

	rampUpDeliveries := 0.5 * (numFarmers * est.boundedELR) * rampUpHours
	remainingEggs := max(0, eggsTotal-rampUpDeliveries)
	steadyStateTime := remainingEggs / (numFarmers * est.boundedELR)
	estimate := min(float64(c.LengthInSeconds)/3600.0, rampUpHours+steadyStateTime)

	if debug {
		log.Printf("tokenRate: %v\n", tokenRate)
		log.Printf("rampUpHours: %v\n", rampUpHours)
		log.Printf("rampUpDeliveries: %v\n", rampUpDeliveries)
		log.Printf("remainingEggs: %v\n", remainingEggs)
		log.Printf("steadyStateTime: %v\n", steadyStateTime)
		log.Printf("estimate (hours): %v\n", estimate)
	}

	return estimate
}

// sandboxPlayerInputFromEstimate maps an estimatePlayer preset to a bottools.SRSandboxPlayerInput.
func sandboxPlayerInputFromEstimate(est estimatePlayer, name string, isSink, isCreator bool) bottools.SRSandboxPlayerInput {
	deflIdx := 3 // T4C Defl (15%)
	switch {
	case est.deflectorBonus >= 0.20:
		deflIdx = 0 // T4L Defl (20%)
	case est.deflectorBonus >= 0.19:
		deflIdx = 1 // T4E Defl (19%)
	case est.deflectorBonus >= 0.17:
		deflIdx = 2 // T4R Defl (17%)
	}

	metroIdx := 4 // T3E Metro
	switch {
	case est.metronome >= 1.35:
		metroIdx = 0 // T4L Metro
	case est.metronome >= 1.30:
		metroIdx = 1 // T4E Metro
	}

	compIdx := 1 // T4E Compass
	switch {
	case est.compass <= 1.0:
		if strings.Contains(est.id, "siab") && est.gusset > 1.0 {
			compIdx = 9 // T4L SIAB (swapping compass for SIAB)
		} else {
			compIdx = 8 // 3 Slot (no compass)
		}
	case est.compass >= 1.50:
		compIdx = 0 // T4L Compass
	}

	gussetIdx := 1 // T4E Gusset
	switch {
	case est.gusset <= 1.0:
		if strings.Contains(est.id, "siab") {
			gussetIdx = 9 // T4L SIAB
		} else {
			gussetIdx = 3 // 3 Slot
		}
	case est.gusset >= 1.25:
		gussetIdx = 0 // T4L Gusset
	}

	chaliceIdx := 2 // T4C Chalice
	switch {
	case est.chalice >= 1.40:
		chaliceIdx = 0 // T4L Chalice
	case est.chalice >= 1.35:
		chaliceIdx = 1 // T4E Chalice
	}

	monocleIdx := 2 // T4C Monocle
	switch {
	case est.monocle >= 1.30:
		monocleIdx = 0 // T4L Monocle
	case est.monocle >= 1.25:
		monocleIdx = 1 // T4E Monocle
	}

	ihrSIABIdx := 3 // T4C SIAB
	if est.deflectorBonus >= 0.17 {
		ihrSIABIdx = 0 // T4L SIAB
	}

	hasCollegg := est.id != "basic_set"

	return bottools.SRSandboxPlayerInput{
		Name:            name,
		Tokens:          int(math.Round(est.boostTokens)),
		TE:              int(math.Round(est.te)),
		Mirror:          false,
		Colleggtible:    hasCollegg,
		Sink:            isSink,
		Creator:         isCreator,
		MetroIdx:        metroIdx,
		CompassIdx:      compIdx,
		GussetIdx:       gussetIdx,
		DeflectorIdx:    deflIdx,
		ChaliceIdx:      chaliceIdx,
		MonocleIdx:      monocleIdx,
		IHRDeflectorIdx: deflIdx,
		IHRSIABIdx:      ihrSIABIdx,
	}
}

// runSRSandboxForEstimate runs bottools.RunSRSandboxSimulation for a single estimatePlayer preset
// and returns the full simulation result alongside the clamped duration in hours.
func runSRSandboxForEstimate(
	est estimatePlayer,
	c ei.EggIncContract,
	contractEggsTotal float64,
	numFarmers float64,
	contractLengthInSeconds int,
	modifierSR float64,
	modifierELR float64,
	modifierHabCap float64,
) (bottools.SRSandboxResults, float64) {
	maxContractHours := float64(contractLengthInSeconds) / 3600.0
	if contractLengthInSeconds <= 0 || contractEggsTotal <= 0 {
		return bottools.SRSandboxResults{}, maxContractHours
	}

	playerCount := max(1, int(math.Round(numFarmers)))
	players := make([]bottools.SRSandboxPlayerInput, 0, playerCount)
	for i := 0; i < playerCount; i++ {
		players = append(players, sandboxPlayerInputFromEstimate(
			est,
			fmt.Sprintf("Player %d", i),
			i == playerCount-1,
			i == 0,
		))
	}

	modType := bottools.SRSandboxModHabSpace
	modMult := 1.0
	switch {
	case modifierHabCap > 0 && modifierHabCap != 1.0:
		modType = bottools.SRSandboxModHabSpace
		modMult = modifierHabCap
	case c.ModifierIHR > 0 && c.ModifierIHR != 1.0:
		modType = bottools.SRSandboxModIHR
		modMult = c.ModifierIHR
	case modifierSR > 0 && modifierSR != 1.0:
		modType = bottools.SRSandboxModShipRate
		modMult = modifierSR
	case modifierELR > 0 && modifierELR != 1.0:
		modType = bottools.SRSandboxModLayRate
		modMult = modifierELR
	}

	tokenTimer := float64(c.MinutesPerToken)
	if tokenTimer <= 0 {
		tokenTimer = 60.0
	}

	cxpToggle := c.SeasonalScoring == ei.SeasonalScoringNerfed
	btvTarget := 2.0
	if cxpToggle {
		btvTarget = 1.875
	}

	cfg := bottools.SRSandboxConfig{
		ContractName:      c.Name,
		CRTRun:            true,
		TokenToggle:       true,
		GG:                est.generousGifts > 1.0,
		EarlySwap:         false,
		CxpToggle:         cxpToggle,
		JoinDelaySeconds:  20,
		MinPerTokenGift:   13,
		DurationSeconds:   float64(contractLengthInSeconds),
		TargetEggAmount:   contractEggsTotal,
		TokenTimerMinutes: tokenTimer,
		ModifierType:      modType,
		ModifierMult:      modMult,
		BTVTarget:         btvTarget,
		Players:           players,
	}

	res := bottools.RunSRSandboxSimulation(cfg)
	if !res.Success || res.CompletionTime <= 0 || math.IsNaN(res.CompletionTime) || math.IsInf(res.CompletionTime, 0) {
		return res, maxContractHours
	}

	return res, min(maxContractHours, res.CompletionTime/3600.0)
}

// calculateSRSandboxEstimate computes the completion duration for a short contract
// using bottools.RunSRSandboxSimulation (matching staabmia's SR Sandbox).
// Returns the estimated duration in hours.
func calculateSRSandboxEstimate(
	est estimatePlayer,
	c ei.EggIncContract,
	contractEggsTotal float64,
	numFarmers float64,
	contractLengthInSeconds int,
	modifierSR float64,
	modifierELR float64,
	modifierHabCap float64,
	debug bool,
) float64 {
	res, estimate := runSRSandboxForEstimate(est, c, contractEggsTotal, numFarmers, contractLengthInSeconds, modifierSR, modifierELR, modifierHabCap)
	if debug {
		log.Printf("SR Sandbox short contract (%s): completion=%.1fs (%.2fm), maxCS=%.0f\n",
			est.id, res.CompletionTime, res.CompletionTime/60.0, res.MaxCS)
	}
	return estimate
}

type srSandboxContractComparison struct {
	est     ContractDurationEstimate
	results map[string]bottools.SRSandboxResults
}

// buildEstimatePlayers constructs the standard 6 artifact/boost presets for duration estimation.
func buildEstimatePlayers(teVal float64) []estimatePlayer {
	collectibleELR, colllectibleShip, colleggtibleHab, colleggtiblesIHR := ei.GetColleggtibleValues()
	leggyTokens, leggyMult := calcLeggyBoost(teVal)

	return []estimatePlayer{
		{
			id:                "basic_set",
			deflectorBonus:    0.15,
			boostTokens:       6.0,
			boostMultiplier:   calcBoostMulti(6.0),
			colELR:            1.0,
			colShip:           1.0,
			colHab:            1.0,
			colIHR:            1.0,
			calcMode:          modeStoneHuntMethod,
			metronome:         1.32, // T3E
			compass:           1.45, // average
			gusset:            1.24, // T4L
			deliverySlots:     8.0,  // general average of stones
			ihr:               7440.0,
			te:                0,
			chalice:           1.3, // T4C
			monocle:           1.2, // T4C
			ihrSlots:          7.0, // any(3),chalice(0),monocle(0),any(3)
			chickenRunPercent: 70.0,
			generousGifts:     1.0,
		},
		{
			id:                "solid_set",
			deflectorBonus:    0.17,
			boostTokens:       6.0,
			boostMultiplier:   calcBoostMulti(6.0),
			colELR:            collectibleELR,
			colShip:           colllectibleShip,
			colHab:            colleggtibleHab,
			colIHR:            colleggtiblesIHR,
			calcMode:          modeStoneHuntMethod,
			metronome:         1.35, // T4L
			compass:           1.5,  // T4L
			gusset:            1.25, // T4L
			deliverySlots:     9.0,  // defl(1), metr(3), comp(2), gusset(3)
			ihr:               7440.0,
			te:                0,
			chalice:           1.4, // T4L
			monocle:           1.3, // T4L
			ihrSlots:          8.0, // solid set, Deflector w/o IHR stones
			chickenRunPercent: 70.0,
			generousGifts:     1.0,
		},
		{
			id:                "leggy_set",
			deflectorBonus:    DefaultLeggyDeflectorBonus,
			boostTokens:       leggyTokens,
			boostMultiplier:   leggyMult,
			colELR:            collectibleELR,
			colShip:           colllectibleShip,
			colHab:            colleggtibleHab,
			colIHR:            colleggtiblesIHR,
			calcMode:          modeStoneHuntMethod,
			metronome:         DefaultLeggyMetronome,
			compass:           DefaultLeggyCompass,
			gusset:            DefaultLeggyGusset,
			deliverySlots:     DefaultLeggyDeliverySlots,
			ihr:               DefaultLeggyIHR,
			te:                teVal,
			chalice:           DefaultLeggyChalice,
			monocle:           DefaultLeggyMonocle,
			ihrSlots:          DefaultLeggyIHRSlots,
			chickenRunPercent: DefaultLeggyChickenRunPercent,
			generousGifts:     1.0,
		},
		{
			// Full leggacy set with TE boosts of dynamic tokens, using SIAB instead of gusset (9 delivery slots)
			id:                "leggy_siab",
			deflectorBonus:    DefaultLeggyDeflectorBonus,
			boostTokens:       leggyTokens,
			boostMultiplier:   leggyMult,
			colELR:            collectibleELR,
			colShip:           colllectibleShip,
			colHab:            colleggtibleHab,
			colIHR:            colleggtiblesIHR,
			calcMode:          modeStoneHuntMethod,
			metronome:         DefaultLeggyMetronome,
			compass:           DefaultLeggyCompass,
			gusset:            1.0, // N/A - using SIAB instead of gusset
			deliverySlots:     DefaultLeggyDeliverySlots - 1.0,
			ihr:               DefaultLeggyIHR,
			te:                teVal,
			chalice:           DefaultLeggyChalice,
			monocle:           DefaultLeggyMonocle,
			ihrSlots:          DefaultLeggyIHRSlots,
			chickenRunPercent: DefaultLeggyChickenRunPercent,
			generousGifts:     1.0,
		},
		{
			id:                "leggy_set_gg",
			deflectorBonus:    DefaultLeggyDeflectorBonus,
			boostTokens:       6.0,
			boostMultiplier:   calcBoostMulti(6.0),
			colELR:            collectibleELR,
			colShip:           colllectibleShip,
			colHab:            colleggtibleHab,
			colIHR:            colleggtiblesIHR,
			calcMode:          modeStoneHuntMethod,
			metronome:         DefaultLeggyMetronome,
			compass:           DefaultLeggyCompass,
			gusset:            DefaultLeggyGusset,
			deliverySlots:     DefaultLeggyDeliverySlots,
			ihr:               DefaultLeggyIHR,
			te:                teVal,
			chalice:           DefaultLeggyChalice,
			monocle:           DefaultLeggyMonocle,
			ihrSlots:          DefaultLeggyIHRSlots,
			chickenRunPercent: DefaultLeggyChickenRunPercent,
			generousGifts:     2.0,
		},
		{
			id:                "leggy_siab_gg",
			deflectorBonus:    DefaultLeggyDeflectorBonus,
			boostTokens:       6.0,
			boostMultiplier:   calcBoostMulti(6.0),
			colELR:            collectibleELR,
			colShip:           colllectibleShip,
			colHab:            colleggtibleHab,
			colIHR:            colleggtiblesIHR,
			calcMode:          modeStoneHuntMethod,
			metronome:         DefaultLeggyMetronome,
			compass:           DefaultLeggyCompass,
			gusset:            1.0, // N/A - using SIAB instead of gusset
			deliverySlots:     DefaultLeggyDeliverySlots - 1.0,
			ihr:               DefaultLeggyIHR,
			te:                teVal,
			chalice:           DefaultLeggyChalice,
			monocle:           DefaultLeggyMonocle,
			ihrSlots:          DefaultLeggyIHRSlots,
			chickenRunPercent: DefaultLeggyChickenRunPercent,
			generousGifts:     2.0,
		},
	}
}

// getContractDurationEstimateSRSandbox computes all 6 preset duration estimates on demand
// using bottools.RunSRSandboxSimulation (including modELR < 1.0 compass-swap checks).
func getContractDurationEstimateSRSandbox(
	c ei.EggIncContract,
	contractEggsTotal float64,
	numFarmers float64,
	contractLengthInSeconds int,
	modifierSR float64,
	modifierELR float64,
	modifierHabCap float64,
	teVal float64,
) srSandboxContractComparison {
	estimates := buildEstimatePlayers(teVal)
	results := make(map[string]bottools.SRSandboxResults, len(estimates))
	var out ContractDurationEstimate

	for _, est := range estimates {
		bestRes, bestHours := runSRSandboxForEstimate(est, c, contractEggsTotal, numFarmers, contractLengthInSeconds, modifierSR, modifierELR, modifierHabCap)
		bestDur := time.Duration(bestHours * float64(time.Hour))
		swapped := false

		if modifierELR < 1.0 {
			switch est.id {
			case "basic_set", "solid_set", "leggy_set", "leggy_set_gg":
				estAlt := est
				estAlt.compass = 1.0
				estAlt.deliverySlots++
				altRes, altHours := runSRSandboxForEstimate(estAlt, c, contractEggsTotal, numFarmers, contractLengthInSeconds, modifierSR, modifierELR, modifierHabCap)
				altDur := time.Duration(altHours * float64(time.Hour))
				if altDur < bestDur {
					bestDur = altDur
					bestRes = altRes
					swapped = true
				}
			case "leggy_siab", "leggy_siab_gg":
				// Config B: Swap Compass for SIAB (keep Gusset)
				estB := est
				estB.compass = 1.0
				estB.gusset = 1.25
				estB.deliverySlots = 10.0
				resB, hoursB := runSRSandboxForEstimate(estB, c, contractEggsTotal, numFarmers, contractLengthInSeconds, modifierSR, modifierELR, modifierHabCap)
				durB := time.Duration(hoursB * float64(time.Hour))

				// Config C: Swap Compass for 3-slot any (keep SIAB in gusset slot)
				estC := est
				estC.compass = 1.0
				estC.gusset = 1.0
				estC.deliverySlots = 10.0
				resC, hoursC := runSRSandboxForEstimate(estC, c, contractEggsTotal, numFarmers, contractLengthInSeconds, modifierSR, modifierELR, modifierHabCap)
				durC := time.Duration(hoursC * float64(time.Hour))

				if durB < bestDur || durC < bestDur {
					swapped = true
					if durB < durC {
						bestDur = durB
						bestRes = resB
					} else {
						bestDur = durC
						bestRes = resC
					}
				}
			}
		}

		results[est.id] = bestRes
		switch est.id {
		case "basic_set":
			out.Upper = bestDur
			out.UpperCompass = swapped
		case "solid_set":
			out.Lower = bestDur
			out.LowerCompass = swapped
		case "leggy_set":
			out.Max = bestDur
			out.MaxCompass = swapped
		case "leggy_siab":
			out.SIAB = bestDur
			out.SIABCompass = swapped
		case "leggy_set_gg":
			out.MaxGG = bestDur
			out.MaxGGCompass = swapped
		case "leggy_siab_gg":
			out.SIABGG = bestDur
			out.SIABGGCompass = swapped
		}
	}

	return srSandboxContractComparison{
		est:     out,
		results: results,
	}
}

type estimatePlayer struct {
	id                string
	deflectorBonus    float64
	boostTokens       float64
	boostMultiplier   float64
	colELR            float64
	colShip           float64
	colHab            float64
	colIHR            float64
	calcMode          int
	boundedELR        float64
	contractELR       float64
	metronome         float64 // Delivery artifacts
	gusset            float64
	compass           float64
	deliverySlots     float64
	ihr               float64 // IHR artifacts
	te                float64
	chalice           float64
	monocle           float64
	ihrSlots          float64
	chickenRunPercent float64
	generousGifts     float64
}

// ContractDurationEstimate groups the various duration estimates
// produced by getContractDurationEstimate.
type ContractDurationEstimate struct {
	Upper         time.Duration
	Lower         time.Duration
	Max           time.Duration
	SIAB          time.Duration
	MaxGG         time.Duration
	SIABGG        time.Duration
	SIABCompass   bool
	SIABGGCompass bool
	MaxCompass    bool
	MaxGGCompass  bool
	UpperCompass  bool
	LowerCompass  bool
}

// getContractDurationEstimate returns three estimated durations (upper, lower, and max) of a contract based on great and well equipped artifact sets
func getContractDurationEstimate(c ei.EggIncContract, contractEggsTotal float64, numFarmers float64, contractLengthInSeconds int, modifierSR float64, modifierELR float64, modifierHabCap float64, debug bool, teOverride ...float64) ContractDurationEstimate {

	contractDuration := time.Duration(contractLengthInSeconds) * time.Second
	modHab := modifierHabCap
	modELR := modifierELR
	modShip := modifierSR

	teVal := DefaultLeggyTE
	if len(teOverride) > 0 {
		teVal = teOverride[0]
	}

	deflectorsOnFarmer := numFarmers - 1.0

	estimates := buildEstimatePlayers(teVal)

	var estimateDurationUpper time.Duration
	var estimateDurationLower time.Duration
	var estimateDurationMax time.Duration
	var estimateDurationSIAB time.Duration
	var estimateDurationMaxGG time.Duration
	var estimateDurationSIABGG time.Duration

	siabCompassSwap := false
	siabGGCompassSwap := false
	maxCompassSwap := false
	maxGGCompassSwap := false
	upperCompassSwap := false
	lowerCompassSwap := false

	for _, est := range estimates {
		estimate := calculateSingleEstimate(est, c, contractEggsTotal, numFarmers,
			contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)

		switch est.id {
		case "basic_set":
			estimateDurationUpper = time.Duration(estimate * float64(time.Hour))
			if modELR < 1.0 {
				// Try Config: Swap Compass for 3-slot any
				estAlt := est
				estAlt.compass = 1.0
				estAlt.deliverySlots = 9.0 // 8.0 + 1.0
				estAltVal := calculateSingleEstimate(estAlt, c, contractEggsTotal, numFarmers,
					contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)
				estAltDur := time.Duration(estAltVal * float64(time.Hour))
				if estAltDur < estimateDurationUpper {
					estimateDurationUpper = estAltDur
					upperCompassSwap = true
				}
			}
			if debug {
				log.Printf("estimateDurationUpper: %v (compass swap: %v)\n", estimateDurationUpper, upperCompassSwap)
				log.Print("--------------------\n")
			}
		case "solid_set":
			estimateDurationLower = time.Duration(estimate * float64(time.Hour))
			if modELR < 1.0 {
				// Try Config: Swap Compass for 3-slot any
				estAlt := est
				estAlt.compass = 1.0
				estAlt.deliverySlots = 10.0 // 9.0 + 1.0
				estAltVal := calculateSingleEstimate(estAlt, c, contractEggsTotal, numFarmers,
					contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)
				estAltDur := time.Duration(estAltVal * float64(time.Hour))
				if estAltDur < estimateDurationLower {
					estimateDurationLower = estAltDur
					lowerCompassSwap = true
				}
			}
			if debug {
				log.Printf("estimateDurationLower: %v (compass swap: %v)\n", estimateDurationLower, lowerCompassSwap)
			}
		case "leggy_set":
			estimateDurationMax = time.Duration(estimate * float64(time.Hour))
			if modELR < 1.0 {
				// Try Config: Swap Compass for 3-slot any
				estAlt := est
				estAlt.compass = 1.0
				estAlt.deliverySlots = 11.0
				estAltVal := calculateSingleEstimate(estAlt, c, contractEggsTotal, numFarmers,
					contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)
				estAltDur := time.Duration(estAltVal * float64(time.Hour))
				if estAltDur < estimateDurationMax {
					estimateDurationMax = estAltDur
					maxCompassSwap = true
				}
			}
			if debug {
				log.Printf("estimateDurationMax: %v (compass swap: %v)\n", estimateDurationMax, maxCompassSwap)
			}
		case "leggy_siab":
			estimateDurationSIAB = time.Duration(estimate * float64(time.Hour))
			if modELR < 1.0 {
				// Try Config B: Swap Compass for SIAB
				estB := est
				estB.compass = 1.0
				estB.gusset = 1.25
				estB.deliverySlots = 10.0
				estBVal := calculateSingleEstimate(estB, c, contractEggsTotal, numFarmers,
					contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)
				estBDur := time.Duration(estBVal * float64(time.Hour))

				// Try Config C: Swap Compass for 3-slot any
				estC := est
				estC.compass = 1.0
				estC.gusset = 1.0
				estC.deliverySlots = 10.0
				estCVal := calculateSingleEstimate(estC, c, contractEggsTotal, numFarmers,
					contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)
				estCDur := time.Duration(estCVal * float64(time.Hour))

				if estBDur < estimateDurationSIAB || estCDur < estimateDurationSIAB {
					siabCompassSwap = true
					if estBDur < estCDur {
						estimateDurationSIAB = estBDur
					} else {
						estimateDurationSIAB = estCDur
					}
				}
			}
			if debug {
				log.Printf("estimateDurationSIAB: %v (compass swap: %v)\n", estimateDurationSIAB, siabCompassSwap)
			}
		case "leggy_set_gg":
			estimateDurationMaxGG = time.Duration(estimate * float64(time.Hour))
			if modELR < 1.0 {
				// Try Config: Swap Compass for 3-slot any
				estAlt := est
				estAlt.compass = 1.0
				estAlt.deliverySlots = 11.0
				estAltVal := calculateSingleEstimate(estAlt, c, contractEggsTotal, numFarmers,
					contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)
				estAltDur := time.Duration(estAltVal * float64(time.Hour))
				if estAltDur < estimateDurationMaxGG {
					estimateDurationMaxGG = estAltDur
					maxGGCompassSwap = true
				}
			}
			if debug {
				log.Printf("estimateDurationMaxGG: %v (compass swap: %v)\n", estimateDurationMaxGG, maxGGCompassSwap)
			}
		case "leggy_siab_gg":
			estimateDurationSIABGG = time.Duration(estimate * float64(time.Hour))
			if modELR < 1.0 {
				// Try Config B: Swap Compass for SIAB
				estB := est
				estB.compass = 1.0
				estB.gusset = 1.25
				estB.deliverySlots = 10.0
				estBVal := calculateSingleEstimate(estB, c, contractEggsTotal, numFarmers,
					contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)
				estBDur := time.Duration(estBVal * float64(time.Hour))

				// Try Config C: Swap Compass for 3-slot any
				estC := est
				estC.compass = 1.0
				estC.gusset = 1.0
				estC.deliverySlots = 10.0
				estCVal := calculateSingleEstimate(estC, c, contractEggsTotal, numFarmers,
					contractLengthInSeconds, modShip, modELR, modHab, deflectorsOnFarmer, debug)
				estCDur := time.Duration(estCVal * float64(time.Hour))

				if estBDur < estimateDurationSIABGG || estCDur < estimateDurationSIABGG {
					siabGGCompassSwap = true
					if estBDur < estCDur {
						estimateDurationSIABGG = estBDur
					} else {
						estimateDurationSIABGG = estCDur
					}
				}
			}
			if debug {
				log.Printf("estimateDurationSIABGG: %v (compass swap: %v)\n", estimateDurationSIABGG, siabGGCompassSwap)
			}
		}
	}

	if estimateDurationUpper > contractDuration {
		return ContractDurationEstimate{
			Upper:         contractDuration,
			Lower:         contractDuration,
			Max:           estimateDurationMax,
			SIAB:          estimateDurationSIAB,
			MaxGG:         estimateDurationMaxGG,
			SIABGG:        estimateDurationSIABGG,
			SIABCompass:   siabCompassSwap,
			SIABGGCompass: siabGGCompassSwap,
			MaxCompass:    maxCompassSwap,
			MaxGGCompass:  maxGGCompassSwap,
			UpperCompass:  upperCompassSwap,
			LowerCompass:  lowerCompassSwap,
		}
	}

	return ContractDurationEstimate{
		Upper:         estimateDurationUpper,
		Lower:         estimateDurationLower,
		Max:           estimateDurationMax,
		SIAB:          estimateDurationSIAB,
		MaxGG:         estimateDurationMaxGG,
		SIABGG:        estimateDurationSIABGG,
		SIABCompass:   siabCompassSwap,
		SIABGGCompass: siabGGCompassSwap,
		MaxCompass:    maxCompassSwap,
		MaxGGCompass:  maxGGCompassSwap,
		UpperCompass:  upperCompassSwap,
		LowerCompass:  lowerCompassSwap,
	}
}

// calcBoostMulti converts a number of active boost tokens into an overall
// production multiplier used when estimating contract completion time.
//
// tokens represents the count of boost tokens applied to the farm. It is
// truncated to an integer and mapped to a pre-defined multiplier schedule
// that approximates the combined effect of different boost levels.
//
// The returned value is the aggregate multiplier that should be applied to
// the baseline production/earning rate when calculating how quickly a
// contract can be completed under the current boost configuration.
func calcBoostMulti(tokens float64) float64 {
	var mult float64
	tokenInt := int(tokens)

	switch tokenInt {
	case 1:
		mult = (4 * 10) * 2
	case 2:
		mult = 100 + 4*10
	case 3:
		mult = (100 + 3*10) * 2
	case 4:
		mult = 1000 + 4*10
	case 5:
		mult = (1000 + 3*10) * 2
	case 6:
		mult = (1000 + 2*10) * (2 + 2)
	case 7:
		mult = (1000 + 10) * (2 + 2 + 2)
	case 8:
		mult = (1000 + 3*10) * 10
	case 9:
		mult = (1000 + 2*10) * (10 + 2)
	case 10:
		mult = (1000 + 10) * (10 + 2 + 2)
	case 11:
		mult = 1000 * (10 + 2 + 2 + 2)
	case 12:
		mult = (1000 + 3*10) * 50
	default:
		mult = 50
	}

	return mult
}

// BoostResult holds the strategy name, token count, boost multiplier, and calculated total time.
type BoostResult struct {
	Strategy   string
	Tokens     int
	Multiplier float64
	TotalTime  float64
}

// CalculateBoostTime calculates the total time in minutes for a specific token strategy.
// Parameters:
//
//	te: Tachyon Deflector / Enrichment level (e.g., 0, 1, 2...)
//	tokens: Number of tokens used (0 to 8)
//	tokenRate: Token generation rate (minutes per token, e.g., 13.0)
//	sixTokBoostTime: The nominal 6-token boost time parameter from the sheet (e.g., 20.0)
//	artifactMult: Optional artifact multiplier (chalice, monocle, life stones, etc.)
func CalculateBoostTime(te int, tokens int, tokenRate float64, sixTokBoostTime float64, artifactMult ...float64) float64 {
	var baseRemainingTime float64

	// Base remaining times at TE = 0 derived from the sheet's constants
	switch tokens {
	case 0:
		baseRemainingTime = 1600.0
	case 1:
		baseRemainingTime = 1000.0
	case 2:
		baseRemainingTime = 571.43
	case 3:
		baseRemainingTime = 307.69
	case 4:
		baseRemainingTime = 76.92
	case 5:
		baseRemainingTime = 38.83
	case 6:
		// Scales the nominal 20-minute parameter to the exact 19.61 baseline used in the sheet
		baseRemainingTime = sixTokBoostTime * (19.61 / 20.0)
	case 7:
		baseRemainingTime = 13.2
	case 8:
		baseRemainingTime = 8.0
	default:
		return 0.0
	}

	artMult := 1.0
	if len(artifactMult) > 0 && artifactMult[0] > 0 {
		artMult = artifactMult[0]
	}

	// Core Formula: Total Time = (Tokens * Token Rate) + Base Remaining Time / ((1.01 ^ TE) * artifactMult)
	teMultiplier := math.Pow(1.01, float64(te)) * artMult
	totalTime := (float64(tokens) * tokenRate) + (baseRemainingTime / teMultiplier)

	return totalTime
}

// FindFastestBoost determines the optimal boost strategy and its duration for a given TE level and optional artifact multiplier.
func FindFastestBoost(te int, tokenRate float64, sixTokBoostTime float64, artifactMult ...float64) BoostResult {
	bestStrategy := ""
	bestTokens := 0
	minTime := math.MaxFloat64

	artMult := 1.0
	if len(artifactMult) > 0 && artifactMult[0] > 0 {
		artMult = artifactMult[0]
	}

	if config.IsDevBot() {
		log.Printf("FindFastestBoost: TE=%d, TokenRate=%.2f, SixTokBoostTime=%.2f, ArtifactMult=%.4f",
			te, tokenRate, sixTokBoostTime, artMult)
	}

	for tokens := 0; tokens <= 8; tokens++ {
		time := CalculateBoostTime(te, tokens, tokenRate, sixTokBoostTime, artifactMult...)
		if config.IsDevBot() {
			log.Printf("  -> Strategy: %dtok, Time: %.2f mins", tokens, time)
		}
		if time < minTime {
			minTime = time
			bestTokens = tokens
			bestStrategy = fmt.Sprintf("%dtok", tokens)
		}
	}

	mult := calcBoostMulti(float64(bestTokens))
	if config.IsDevBot() {
		log.Printf("  => Optimal Strategy: %s (Tokens=%d, Multiplier=%.2f, TotalTime=%.2f mins)",
			bestStrategy, bestTokens, mult, minTime)
	}
	return BoostResult{Strategy: bestStrategy, Tokens: bestTokens, Multiplier: mult, TotalTime: minTime}
}

// GetPlayerBoostConfig returns the optimal number of tokens used for boost and the boost multiplier
// based on the player's Tachyon Deflector / Enrichment (TE) level and optional artifact multiplier.
func GetPlayerBoostConfig(te float64, artifactMult ...float64) (tokens float64, multiplier float64) {
	fastest := FindFastestBoost(int(te), 13.0, 20.0, artifactMult...)
	return float64(fastest.Tokens), fastest.Multiplier
}

// GetBoostMultiplierForTokens returns the boost multiplier for a specific number of tokens.
func GetBoostMultiplierForTokens(tokens float64) float64 {
	return calcBoostMulti(tokens)
}
