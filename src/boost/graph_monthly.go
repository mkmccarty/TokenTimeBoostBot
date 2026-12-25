package boost

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	maxMonthlyBucketsDisplayed = 18
	rolling30DayWindowDays     = 30
)

// graphNowFunc is injectable for deterministic rolling-window tests.
var graphNowFunc = time.Now

// BoostOrderCategory groups contract boost orders into readable meta categories.
type BoostOrderCategory int

const (
	OrderCatSignup BoostOrderCategory = iota
	OrderCatTVal
	OrderCatELR
	OrderCatTE
	OrderCatIHR
	OrderCatCustom
	OrderCatOther
	orderCategoryCount
)

var boostOrderCategoryLabels = [orderCategoryCount]string{
	"Sign-up",
	"TVal",
	"ELR",
	"TE / Fuzzy",
	"IHR / Fuzzy",
	"Custom",
	"Other",
}

// TokenRuleCategory groups contract token settings into readable categories.
type TokenRuleCategory int

const (
	TokenCatManualAsk TokenRuleCategory = iota
	TokenCat4
	TokenCat6
	TokenCat8
	TokenCatDynamic
	TokenCatThreshold
	tokenCategoryCount
)

var tokenRuleCategoryLabels = [tokenCategoryCount]string{
	"User Ask",
	"4-Token",
	"6-Token",
	"8-Token",
	"Dynamic",
	"Threshold",
}

// DurationQuantiles summarizes a distribution of boosting durations in minutes.
type DurationQuantiles struct {
	Count     int
	P25Min    float64
	MedianMin float64
	P75Min    float64
	MeanMin   float64
}

// MonthlyBucket holds aggregated metrics for one calendar month (YYYY-MM).
type MonthlyBucket struct {
	Year       int
	Month      time.Month
	Key        string // "2026-10"
	ShortLabel string // "Oct '26"

	TotalRuns   int
	StyleCounts [4]int // Chill, ACO, Fastrun, Leaderboard
	OtherRuns   int

	// Item 2: Fastrun & Leaderboard speed and token velocity
	FastrunRuns        int
	LeaderboardRuns    int
	FastrunDurMins     []float64
	LeaderboardDurMins []float64
	FastrunQuantiles   DurationQuantiles
	LBQuantiles        DurationQuantiles
	SpeedTokensLogged  int
	FastrunTPMSum      float64
	FastrunTPMCount    int
	LBTPMSum           float64
	LBTPMCount         int

	// Item 3: Boost Order & Token Strategy
	OrderCounts     [orderCategoryCount]int
	TokenRuleCounts [tokenCategoryCount]int
	BankerRuns      int
	TokensWantedSum int
	TokensWantedCnt int

	// Item 4: Participation & Co-op Fill Health
	UniqueFarmers      int
	UniqueCoordinators int
	MainSeats          int
	AltSeats           int
	HelperSeats        int
	FillRatioSum       float64
	FillRatioCount     int
}

// MonthlyAnalyticsDataset holds the ordered monthly buckets and overall rollups.
type MonthlyAnalyticsDataset struct {
	Months       []MonthlyBucket
	TotalRuns    int
	ServerScoped bool
	ScopeLabel   string
	Timezone     string

	// Speed rollups (Fastrun + Leaderboard)
	TotalFastrunRuns int
	TotalLBRuns      int
	AllFastrunQuant  DurationQuantiles
	AllLBQuant       DurationQuantiles
	TotalSpeedTokens int

	// Strategy rollups
	TotalOrderCounts [orderCategoryCount]int
	TotalTokenCounts [tokenCategoryCount]int
	TotalBankerRuns  int
	OverallWantedSum int
	OverallWantedCnt int

	// Participation rollups
	PeakMonthlyFarmers int
	PeakMonthlyCoords  int
	TotalMainSeats     int
	TotalAltSeats      int
	TotalHelperSeats   int
	OverallFillSum     float64
	OverallFillCount   int
}

func classifyBoostOrder(r contractRunRecord) BoostOrderCategory {
	order := r.BoostOrder
	if order == ContractOrderSignup && r.OriginalBoostOrder != 0 && r.OriginalBoostOrder != ContractOrderSignup {
		order = r.OriginalBoostOrder
	}
	switch order {
	case ContractOrderSignup:
		return OrderCatSignup
	case ContractOrderTVal:
		return OrderCatTVal
	case ContractOrderELR:
		return OrderCatELR
	case ContractOrderTE, ContractOrderTEFuzzy:
		return OrderCatTE
	case ContractOrderIHR, ContractOrderIHRFuzzy:
		return OrderCatIHR
	case ContractOrderOptimized:
		return OrderCatELR
	case ContractOrderCustom:
		return OrderCatCustom
	default:
		return OrderCatOther
	}
}

func classifyTokenRule(style int64) TokenRuleCategory {
	switch {
	case style&ContractFlagDynamicTokens != 0:
		return TokenCatDynamic
	case style&ContractFlagThresholdTokens != 0:
		return TokenCatThreshold
	case style&ContractFlag4Tokens != 0:
		return TokenCat4
	case style&ContractFlag6Tokens != 0:
		return TokenCat6
	case style&ContractFlag8Tokens != 0:
		return TokenCat8
	default:
		return TokenCatManualAsk
	}
}

func computeDurationQuantiles(vals []float64) DurationQuantiles {
	if len(vals) == 0 {
		return DurationQuantiles{}
	}
	sorted := make([]float64, len(vals))
	copy(sorted, vals)
	sort.Float64s(sorted)

	sum := 0.0
	for _, v := range sorted {
		sum += v
	}
	return DurationQuantiles{
		Count:     len(sorted),
		P25Min:    percentileSorted(sorted, 0.25),
		MedianMin: percentileSorted(sorted, 0.50),
		P75Min:    percentileSorted(sorted, 0.75),
		MeanMin:   sum / float64(len(sorted)),
	}
}

func percentileSorted(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	pos := p * float64(n-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi || hi >= n {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo] + (sorted[hi]-sorted[lo])*frac
}

func countLoggedTokens(logs []contractTokenSummary) int {
	total := 0
	for _, entry := range logs {
		if entry.Boost {
			continue
		}
		if entry.Quantity > 0 {
			total += entry.Quantity
		}
	}
	return total
}

func filterRecordsLastNDays(records []contractRunRecord, days int, now time.Time) []contractRunRecord {
	cutoff := now.AddDate(0, 0, -days)
	out := make([]contractRunRecord, 0, len(records))
	for _, r := range records {
		if !hasContractRunStarted(r) {
			continue
		}
		start, _, _ := resolveRunBoostWindow(r)
		if !start.Before(cutoff) {
			out = append(out, r)
		}
	}
	return out
}

func loadAndAggregateRolling30DayActivity(guildID, guildName string) (ContractActivityDataset, error) {
	records, err := graphContractRecordsLoader()
	if err != nil {
		return ContractActivityDataset{}, err
	}
	var recordedGuildName string
	if guildID != "" {
		records, recordedGuildName = filterRecordsByGuild(records, guildID)
	}
	recent := filterRecordsLastNDays(records, rolling30DayWindowDays, graphNowFunc())
	ds := AggregateContractActivity(recent, KevinLoc)
	ds.WindowLabel = "Last 30 Days"
	if guildID == "" {
		ds.ScopeLabel = "All Servers"
		return ds, nil
	}
	ds.ServerScoped = true
	switch {
	case strings.TrimSpace(guildName) != "":
		ds.ScopeLabel = strings.TrimSpace(guildName)
	case recordedGuildName != "":
		ds.ScopeLabel = recordedGuildName
	default:
		ds.ScopeLabel = "This Server"
	}
	return ds, nil
}

func loadAndAggregateMonthly(guildID, guildName string) (MonthlyAnalyticsDataset, error) {
	records, err := graphContractRecordsLoader()
	if err != nil {
		return MonthlyAnalyticsDataset{}, err
	}
	var recordedGuildName string
	if guildID != "" {
		records, recordedGuildName = filterRecordsByGuild(records, guildID)
	}
	ds := AggregateMonthlyAnalytics(records, KevinLoc)
	if guildID == "" {
		ds.ScopeLabel = "All Servers"
		return ds, nil
	}
	ds.ServerScoped = true
	switch {
	case strings.TrimSpace(guildName) != "":
		ds.ScopeLabel = strings.TrimSpace(guildName)
	case recordedGuildName != "":
		ds.ScopeLabel = recordedGuildName
	default:
		ds.ScopeLabel = "This Server"
	}
	return ds, nil
}

// AggregateMonthlyAnalytics computes monthly buckets across volume, speed, strategy, and participation.
// Player identifiers are used strictly in-memory as transient set keys to compute cardinality and are never retained.
func AggregateMonthlyAnalytics(records []contractRunRecord, loc *time.Location) MonthlyAnalyticsDataset {
	if loc == nil {
		loc = time.UTC
	}
	tzLabel := "PT"
	if loc == time.UTC {
		tzLabel = "UTC"
	} else if loc.String() != "America/Los_Angeles" {
		tzLabel = loc.String()
	}

	out := MonthlyAnalyticsDataset{
		ScopeLabel: "All Servers",
		Timezone:   tzLabel,
	}

	type monthAccum struct {
		bucket  MonthlyBucket
		farmers map[string]struct{}
		coords  map[string]struct{}
	}

	byMonth := make(map[string]*monthAccum)
	var minYear, maxYear int
	var minMonth, maxMonth time.Month
	hasAny := false

	var allFRDurs []float64
	var allLBDurs []float64

	for _, r := range records {
		if !hasContractRunStarted(r) {
			continue
		}
		start, end, knownEnd := resolveRunBoostWindow(r)
		localStart := start.In(loc)
		yr, mo, _ := localStart.Date()
		key := fmt.Sprintf("%04d-%02d", yr, int(mo))

		if !hasAny || yr < minYear || (yr == minYear && mo < minMonth) {
			minYear, minMonth = yr, mo
		}
		if !hasAny || yr > maxYear || (yr == maxYear && mo > maxMonth) {
			maxYear, maxMonth = yr, mo
		}
		hasAny = true

		acc, exists := byMonth[key]
		if !exists {
			acc = &monthAccum{
				bucket: MonthlyBucket{
					Year:       yr,
					Month:      mo,
					Key:        key,
					ShortLabel: fmt.Sprintf("%s '%02d", mo.String()[:3], yr%100),
				},
				farmers: make(map[string]struct{}),
				coords:  make(map[string]struct{}),
			}
			byMonth[key] = acc
		}
		b := &acc.bucket

		b.TotalRuns++
		out.TotalRuns++

		switch r.PlayStyle {
		case ContractPlaystyleChill:
			b.StyleCounts[0]++
		case ContractPlaystyleACOCooperative:
			b.StyleCounts[1]++
		case ContractPlaystyleFastrun:
			b.StyleCounts[2]++
		case ContractPlaystyleLeaderboard:
			b.StyleCounts[3]++
		default:
			b.OtherRuns++
		}

		// Item 2: Speed & Token Velocity (limited to Fastrun and Leaderboard)
		if r.PlayStyle == ContractPlaystyleFastrun || r.PlayStyle == ContractPlaystyleLeaderboard {
			toks := countLoggedTokens(r.TokenLog)
			b.SpeedTokensLogged += toks
			out.TotalSpeedTokens += toks

			durMin := end.Sub(start).Minutes()
			if r.PlayStyle == ContractPlaystyleFastrun {
				b.FastrunRuns++
				out.TotalFastrunRuns++
				if knownEnd && durMin > 0 {
					b.FastrunDurMins = append(b.FastrunDurMins, durMin)
					allFRDurs = append(allFRDurs, durMin)
				}
				if r.TokensPerMinute > 0 {
					b.FastrunTPMSum += r.TokensPerMinute
					b.FastrunTPMCount++
				} else if toks > 0 && knownEnd && durMin >= 1 && len(r.Boosters) > 0 {
					b.FastrunTPMSum += float64(toks) / durMin / float64(len(r.Boosters))
					b.FastrunTPMCount++
				}
			} else {
				b.LeaderboardRuns++
				out.TotalLBRuns++
				if knownEnd && durMin > 0 {
					b.LeaderboardDurMins = append(b.LeaderboardDurMins, durMin)
					allLBDurs = append(allLBDurs, durMin)
				}
				if r.TokensPerMinute > 0 {
					b.LBTPMSum += r.TokensPerMinute
					b.LBTPMCount++
				} else if toks > 0 && knownEnd && durMin >= 1 && len(r.Boosters) > 0 {
					b.LBTPMSum += float64(toks) / durMin / float64(len(r.Boosters))
					b.LBTPMCount++
				}
			}
		}

		// Item 3: Boost Order & Token Strategy
		ordCat := classifyBoostOrder(r)
		b.OrderCounts[ordCat]++
		out.TotalOrderCounts[ordCat]++

		tokCat := classifyTokenRule(r.Style)
		b.TokenRuleCounts[tokCat]++
		out.TotalTokenCounts[tokCat]++

		if r.Style&ContractFlagBanker != 0 || r.State == ContractStateBanker {
			b.BankerRuns++
			out.TotalBankerRuns++
		}

		// Item 4: Participation & Co-op Fill Health
		for _, cid := range r.CreatorID {
			trimmed := strings.TrimSpace(cid)
			if trimmed != "" {
				acc.coords[trimmed] = struct{}{}
			}
		}
		seatCount := len(r.Boosters)
		if r.CoopSize > 0 && seatCount > 0 {
			ratio := float64(seatCount) / float64(r.CoopSize)
			if ratio > 1.0 {
				ratio = 1.0
			}
			b.FillRatioSum += ratio
			b.FillRatioCount++
			out.OverallFillSum += ratio
			out.OverallFillCount++
		}
		for k, bs := range r.Boosters {
			trimmed := strings.TrimSpace(k)
			if trimmed != "" {
				acc.farmers[trimmed] = struct{}{}
			}
			if bs.TokensWanted > 0 {
				b.TokensWantedSum += bs.TokensWanted
				b.TokensWantedCnt++
				out.OverallWantedSum += bs.TokensWanted
				out.OverallWantedCnt++
			}
			switch {
			case bs.IsAlt:
				b.AltSeats++
				out.TotalAltSeats++
			case bs.IsHelper:
				b.HelperSeats++
				out.TotalHelperSeats++
			default:
				b.MainSeats++
				out.TotalMainSeats++
			}
		}
	}

	out.AllFastrunQuant = computeDurationQuantiles(allFRDurs)
	out.AllLBQuant = computeDurationQuantiles(allLBDurs)

	if !hasAny {
		return out
	}

	// Build contiguous monthly spine from minYear-minMonth to maxYear-maxMonth
	var allMonths []MonthlyBucket
	curY, curM := minYear, minMonth
	for curY < maxYear || (curY == maxYear && curM <= maxMonth) {
		key := fmt.Sprintf("%04d-%02d", curY, int(curM))
		if acc, ok := byMonth[key]; ok {
			acc.bucket.FastrunQuantiles = computeDurationQuantiles(acc.bucket.FastrunDurMins)
			acc.bucket.LBQuantiles = computeDurationQuantiles(acc.bucket.LeaderboardDurMins)
			acc.bucket.UniqueFarmers = len(acc.farmers)
			acc.bucket.UniqueCoordinators = len(acc.coords)
			if acc.bucket.UniqueFarmers > out.PeakMonthlyFarmers {
				out.PeakMonthlyFarmers = acc.bucket.UniqueFarmers
			}
			if acc.bucket.UniqueCoordinators > out.PeakMonthlyCoords {
				out.PeakMonthlyCoords = acc.bucket.UniqueCoordinators
			}
			allMonths = append(allMonths, acc.bucket)
		} else {
			allMonths = append(allMonths, MonthlyBucket{
				Year:       curY,
				Month:      curM,
				Key:        key,
				ShortLabel: fmt.Sprintf("%s '%02d", curM.String()[:3], curY%100),
			})
		}
		if curM == time.December {
			curY++
			curM = time.January
		} else {
			curM++
		}
	}

	if len(allMonths) > maxMonthlyBucketsDisplayed {
		allMonths = allMonths[len(allMonths)-maxMonthlyBucketsDisplayed:]
	}
	out.Months = allMonths
	return out
}
