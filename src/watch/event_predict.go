// Event forecasting methodology is adapted from Egg Event Lab
// (https://egg-inc-event-prediction.netlify.app,
// https://github.com/BroadSword13/Egg-Event-Prediction), with BoostBot's
// default configuration adding 180-day exponential recency decay on daily pools
// and a 15% 1st-order Markov transition blend.

package watch

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

type eventSlot int

const (
	slotHabNU eventSlot = iota
	slotVehicleNU
	slotDroneNU
	slotBoostDurNU
	slotGiftsNU
	slotShellsNU
	slotFuelNU
	slotCapacityNU

	slotHabU
	slotVehicleU
	slotDroneU
	slotBoostDurU
	slotGiftsU
	slotShellsU
	slotFuelU
	slotCapacityU

	numEventSlots
)

const (
	maxForecastHorizonDays = 400
	defaultPredictSimRuns  = 3000
	eggEventLabURL         = "https://egg-inc-event-prediction.netlify.app"
)

type slotMeta struct {
	id              string
	label           string
	emojiName       string
	emoji           string
	family          string
	ultra           bool
	minGap          int
	weekdayObserved bool // Tue-Thu observed pattern for Non-Ultra daily pool
	sundayOnly      bool
}

var eventSlotMeta = [numEventSlots]slotMeta{
	slotHabNU:      {id: "housing_blue", label: "Hab Sale", emojiName: "std_hab", emoji: "🏠", family: "housing", ultra: false, minGap: 6, weekdayObserved: true},
	slotVehicleNU:  {id: "shipping_blue", label: "Vehicle Sale", emojiName: "std_vehicle", emoji: "🚚", family: "shipping", ultra: false, minGap: 6, weekdayObserved: true},
	slotDroneNU:    {id: "drone_green", label: "Generous Drones", emojiName: "std_drone", emoji: "🚁", family: "drone", ultra: false, minGap: 7, weekdayObserved: true},
	slotBoostDurNU: {id: "blocker_boost_duration", label: "Boost Time+", emojiName: "std_boost_duration", emoji: "⏱️", family: "boost-duration", ultra: false, weekdayObserved: true},
	slotGiftsNU:    {id: "blocker_gifts", label: "Generous Gifts", emojiName: "std_gg", emoji: "🎁", family: "gifts", ultra: false, weekdayObserved: true},
	slotShellsNU:   {id: "blocker_shells", label: "Shell Sale", emojiName: "std_shell", emoji: "🎨", family: "shells", ultra: false, weekdayObserved: true},
	slotFuelNU:     {id: "blocker_fueling", label: "Mission Fuel Boost", emojiName: "std_fuel", emoji: "⛽", family: "fueling", ultra: false, weekdayObserved: true},
	slotCapacityNU: {id: "capacity_purple", label: "Mission Capacity Boost", emojiName: "std_dubcap", emoji: "🚀", family: "capacity", ultra: false, sundayOnly: true},

	slotHabU:      {id: "housing_pink", label: "Hab Sale", emojiName: "ultra_hab", emoji: "🏠", family: "housing", ultra: true},
	slotVehicleU:  {id: "shipping_pink", label: "Vehicle Sale", emojiName: "ultra_vehicle", emoji: "🚚", family: "shipping", ultra: true},
	slotDroneU:    {id: "drone_pink", label: "Generous Drones", emojiName: "ultra_drone", emoji: "🚁", family: "drone", ultra: true},
	slotBoostDurU: {id: "blocker_ultra_boost_duration", label: "Boost Time+", emojiName: "ultra_boost_duration", emoji: "⏱️", family: "boost-duration", ultra: true},
	slotGiftsU:    {id: "blocker_ultra_gifts", label: "Generous Gifts", emojiName: "ultra_gg", emoji: "🎁", family: "gifts", ultra: true},
	slotShellsU:   {id: "blocker_ultra_shells", label: "Shell Sale", emojiName: "ultra_shell", emoji: "🎨", family: "shells", ultra: true},
	slotFuelU:     {id: "blocker_ultra_fueling", label: "Mission Fuel Boost", emojiName: "ultra_fuel", emoji: "⛽", family: "fueling", ultra: true},
	slotCapacityU: {id: "capacity_pink", label: "Mission Capacity Boost", emojiName: "ultra_dubcap", emoji: "🚀", family: "capacity", ultra: true, sundayOnly: true},
}

var (
	nonUltraMidweekPool = []eventSlot{
		slotHabNU, slotVehicleNU, slotDroneNU,
		slotBoostDurNU, slotGiftsNU, slotShellsNU, slotFuelNU,
	}
	ultraCadencePool = []eventSlot{
		slotHabU, slotVehicleU, slotDroneU,
		slotBoostDurU, slotGiftsU, slotShellsU, slotFuelU,
		slotCapacityU,
	}
)

// FixedEvent describes a deterministic weekly Non-Ultra event.
type FixedEvent struct {
	Label     string
	EmojiName string
	Emoji     string
	Note      string
}

// PredictConfig controls the event prediction model parameters.
type PredictConfig struct {
	SimRuns              int
	DataStart            time.Time
	GapPriorWeight       float64
	GapHazardCeiling     float64
	GapBlendWeight       float64 // Weight on gap hazard vs trailing frequency (default 0.5)
	FreqWindowDays       int     // Trailing frequency window in days (default 180)
	RecencyHalfLifeDays  float64 // 0 = Egg Event Lab step weights (<1y:3, 1-2y:2, 2+y:0.5); >0 = exponential decay
	WeekdayBiasWeight    float64 // 0 = disabled; >0 = blend with empirical weekday frequency
	TransitionWeight     float64 // 0 = disabled; >0 = blend with 1st-order Markov transition from prior tier event
	UltraCadenceStart    time.Time
	UltraCadenceInterval int
	SundayRotationAnchor time.Time
}

// BaselinePredictConfig returns the Egg Event Lab v0.7 baseline configuration.
func BaselinePredictConfig() PredictConfig {
	return PredictConfig{
		SimRuns:              defaultPredictSimRuns,
		DataStart:            time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC),
		GapPriorWeight:       3.0,
		GapHazardCeiling:     0.95,
		GapBlendWeight:       0.5,
		FreqWindowDays:       180,
		RecencyHalfLifeDays:  0,
		WeekdayBiasWeight:    0,
		TransitionWeight:     0,
		UltraCadenceStart:    time.Date(2026, time.May, 4, 0, 0, 0, 0, time.UTC),
		UltraCadenceInterval: 2,
		SundayRotationAnchor: time.Date(2026, time.September, 6, 0, 0, 0, 0, time.UTC),
	}
}

// DefaultPredictConfig returns the tuned BoostBot prediction configuration
// (180-day exponential recency decay for daily pools + 15% 1st-order Markov
// transition blend, keeping multi-year history for sparse Sunday Capacity).
func DefaultPredictConfig() PredictConfig {
	cfg := BaselinePredictConfig()
	cfg.RecencyHalfLifeDays = 180
	cfg.TransitionWeight = 0.15
	return cfg
}

// PredictedPick is a single ranked event probability for display.
type PredictedPick struct {
	Slot        eventSlot
	Label       string
	EmojiName   string
	Emoji       string
	Ultra       bool
	Probability float64
}

// AnniversaryEventStat summarizes a historical Egg Day (July 14) event type.
type AnniversaryEventStat struct {
	EventType      string
	Label          string
	EmojiName      string
	Emoji          string
	Ultra          bool
	YearsSeen      int
	TotalYears     int
	MostRecentYear int
	ScalesWithYear bool // true if multiplier historically equaled (year - 2016) or 1/(year - 2016)
}

// AnniversaryUltraExample records a past Ultra-era Egg Day event.
type AnniversaryUltraExample struct {
	Year      int
	EventType string
	Label     string
	EmojiName string
	Emoji     string
	Message   string
}

// AnniversaryForecast holds historical-based estimates for a future Egg Day.
type AnniversaryForecast struct {
	Year              int
	AnniversaryNumber int
	TotalYears        int
	FirstYear         int
	LastYear          int
	NonUltraStats     []AnniversaryEventStat
	UltraYearsTotal   int
	UltraYearsWithEv  int
	UltraExamples     []AnniversaryUltraExample
}

// ForecastDayResult holds the predicted event breakdown for a single future UTC day.
type ForecastDayResult struct {
	Date           time.Time
	ReferenceDate  time.Time
	IsAnniversary  bool
	Anniversary    *AnniversaryForecast
	FixedNonUltra  *FixedEvent
	UltraOffDay    bool
	Probabilities  [numEventSlots]float64
	NonUltraPicks  []PredictedPick
	UltraPicks     []PredictedPick
	CapacityNUProb float64
}

func mapEggEventToSlot(ev ei.EggEvent) (eventSlot, bool) {
	switch ev.EventType {
	case "hab-sale":
		if ev.Ultra {
			return slotHabU, true
		}
		return slotHabNU, true
	case "vehicle-sale":
		if ev.Ultra {
			return slotVehicleU, true
		}
		return slotVehicleNU, true
	case "drone-boost":
		if ev.Ultra {
			return slotDroneU, true
		}
		return slotDroneNU, true
	case "mission-capacity":
		if math.Abs(ev.Multiplier-2.0) < 0.01 {
			if ev.Ultra {
				return slotCapacityU, true
			}
			return slotCapacityNU, true
		}
	case "boost-duration":
		if math.Abs(ev.Multiplier-2.0) < 0.01 {
			if ev.Ultra {
				return slotBoostDurU, true
			}
			return slotBoostDurNU, true
		}
	case "gift-boost":
		if math.Abs(ev.Multiplier-2.0) < 0.01 {
			if ev.Ultra {
				return slotGiftsU, true
			}
			return slotGiftsNU, true
		}
	case "shell-sale":
		if math.Abs(ev.Multiplier-0.85) < 0.01 {
			if ev.Ultra {
				return slotShellsU, true
			}
			return slotShellsNU, true
		}
	case "mission-fuel":
		if math.Abs(ev.Multiplier-3.0) < 0.01 {
			if ev.Ultra {
				return slotFuelU, true
			}
			return slotFuelNU, true
		}
	}
	return 0, false
}

func utcDayNumber(t time.Time) int {
	u := t.UTC()
	d := time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
	return int(d.Unix() / 86400)
}

func dayNumberToUTC(day int) time.Time {
	return time.Unix(int64(day)*86400, 0).UTC()
}

func isAnniversaryDay(t time.Time) bool {
	u := t.UTC()
	return u.Month() == time.July && u.Day() == 14
}

func isExcludedAnomalyDay(t time.Time) bool {
	u := t.UTC()
	return u.Year() == 2026 && u.Month() == time.October && u.Day() == 17
}

func isExcludedCapacityInterval(startDay, endDay int) bool {
	s := dayNumberToUTC(startDay).Format("2006-01-02")
	e := dayNumberToUTC(endDay).Format("2006-01-02")
	return (s == "2024-04-16" && e == "2024-06-16") ||
		(s == "2024-06-16" && e == "2024-09-08") ||
		(s == "2025-05-18" && e == "2025-07-13")
}

// fixedNonUltraEventForDate returns the deterministic weekly Non-Ultra event if one applies.
func fixedNonUltraEventForDate(date time.Time, cfg PredictConfig) *FixedEvent {
	if isAnniversaryDay(date) {
		return nil
	}
	switch date.UTC().Weekday() {
	case time.Monday:
		return &FixedEvent{Label: "Cash Boost", EmojiName: "std_earnings", Emoji: "💰"}
	case time.Friday:
		return &FixedEvent{Label: "Research Sale", EmojiName: "std_research", Emoji: "🔬"}
	case time.Saturday:
		return &FixedEvent{Label: "Prestige Boost", EmojiName: "std_prestige", Emoji: "⭐", Note: "Usually 2×; special multipliers can occur."}
	case time.Sunday:
		diff := utcDayNumber(date) - utcDayNumber(cfg.SundayRotationAnchor)
		weekOffset := int(math.Round(float64(diff) / 7.0))
		if ((weekOffset%2)+2)%2 == 0 {
			return &FixedEvent{Label: "Crafting Sale", EmojiName: "std_craft", Emoji: "🛠️"}
		}
		return &FixedEvent{Label: "Epic Research Sale", EmojiName: "std_research", Emoji: "📚"}
	default:
		return nil
	}
}

func slotsConflict(a, b eventSlot) bool {
	ma := eventSlotMeta[a]
	mb := eventSlotMeta[b]
	if !ma.ultra && !mb.ultra && !ma.sundayOnly && !mb.sundayOnly {
		return true
	}
	if ma.ultra && mb.ultra {
		return true
	}
	if ma.family == mb.family && ma.ultra != mb.ultra {
		return true
	}
	return false
}

type gapStatRow struct {
	gap      int
	count    int
	weighted float64
}

type slotStatCache struct {
	rows     []gapStatRow
	exact    map[int]float64
	survivor map[int]float64
	support  float64
	meanGap  float64
	prior    float64
	maxGap   int
	tailBase float64
}

type eventHistoryIndex struct {
	slotDays       [numEventSlots][]int
	refDay         int
	latestUltraDay int
	hasUltraAnchor bool
	// Optional feature tables for model improvements
	weekdayCounts [numEventSlots][7]float64
	transitions   [numEventSlots][numEventSlots]float64
	lastTierSlot  [2]eventSlot // 0 = non-ultra midweek, 1 = ultra
	hasLastTier   [2]bool
}

func buildEventHistoryIndex(history []ei.EggEvent, referenceDate time.Time, cfg PredictConfig) *eventHistoryIndex {
	startDay := utcDayNumber(cfg.DataStart)
	refDay := utcDayNumber(referenceDate)
	cadenceStartDay := utcDayNumber(cfg.UltraCadenceStart)

	var sets [numEventSlots]map[int]struct{}
	for s := range sets {
		sets[s] = make(map[int]struct{})
	}

	for _, ev := range history {
		d := utcDayNumber(ev.StartTime)
		if d < startDay || d > refDay {
			continue
		}
		dt := dayNumberToUTC(d)
		if isAnniversaryDay(dt) || isExcludedAnomalyDay(dt) {
			continue
		}
		slot, ok := mapEggEventToSlot(ev)
		if !ok {
			continue
		}
		sets[slot][d] = struct{}{}
	}

	idx := &eventHistoryIndex{refDay: refDay}
	for s := eventSlot(0); s < numEventSlots; s++ {
		if len(sets[s]) == 0 {
			continue
		}
		days := make([]int, 0, len(sets[s]))
		for d := range sets[s] {
			days = append(days, d)
		}
		sort.Ints(days)
		idx.slotDays[s] = days

		if eventSlotMeta[s].ultra {
			for i := len(days) - 1; i >= 0; i-- {
				if days[i] >= cadenceStartDay {
					if !idx.hasUltraAnchor || days[i] > idx.latestUltraDay {
						idx.latestUltraDay = days[i]
						idx.hasUltraAnchor = true
					}
					break
				}
			}
		}
	}

	// Build recency-weighted weekday counts and 1st-order transition counts.
	type daySlot struct {
		day  int
		slot eventSlot
	}
	var nuSeq, uSeq []daySlot
	for s := eventSlot(0); s < numEventSlots; s++ {
		for _, d := range idx.slotDays[s] {
			w := recencyWeightForDay(d, refDay, cfg)
			wd := dayNumberToUTC(d).Weekday()
			idx.weekdayCounts[s][wd] += w
			if !eventSlotMeta[s].ultra && !eventSlotMeta[s].sundayOnly {
				nuSeq = append(nuSeq, daySlot{day: d, slot: s})
			} else if eventSlotMeta[s].ultra {
				uSeq = append(uSeq, daySlot{day: d, slot: s})
			}
		}
	}

	recordTransitions := func(seq []daySlot, tier int) {
		sort.Slice(seq, func(i, j int) bool {
			if seq[i].day != seq[j].day {
				return seq[i].day < seq[j].day
			}
			return seq[i].slot < seq[j].slot
		})
		for i := 1; i < len(seq); i++ {
			if seq[i].day == seq[i-1].day {
				continue
			}
			w := recencyWeightForDay(seq[i].day, refDay, cfg)
			idx.transitions[seq[i-1].slot][seq[i].slot] += w
		}
		if len(seq) > 0 {
			idx.lastTierSlot[tier] = seq[len(seq)-1].slot
			idx.hasLastTier[tier] = true
		}
	}
	recordTransitions(nuSeq, 0)
	recordTransitions(uSeq, 1)

	return idx
}

func recencyWeightForDay(eventDay, refDay int, cfg PredictConfig) float64 {
	ageDays := refDay - eventDay
	if ageDays < 0 {
		ageDays = 0
	}
	if cfg.RecencyHalfLifeDays > 0 {
		return math.Exp(-float64(ageDays) * math.Ln2 / cfg.RecencyHalfLifeDays)
	}
	if ageDays < 365 {
		return 3.0
	}
	if ageDays < 730 {
		return 2.0
	}
	return 0.5
}

func buildSlotStatCache(slot eventSlot, idx *eventHistoryIndex, cfg PredictConfig) slotStatCache {
	days := idx.slotDays[slot]
	meta := eventSlotMeta[slot]
	cadenceStartDay := utcDayNumber(cfg.UltraCadenceStart)

	byGap := make(map[int]*gapStatRow)
	for i := 1; i < len(days); i++ {
		startD := days[i-1]
		endD := days[i]
		gap := endD - startD

		if slot == slotCapacityNU && isExcludedCapacityInterval(startD, endD) {
			continue
		}
		if meta.ultra && endD >= cadenceStartDay && gap%cfg.UltraCadenceInterval != 0 {
			continue
		}

		row := byGap[gap]
		if row == nil {
			row = &gapStatRow{gap: gap}
			byGap[gap] = row
		}
		row.count++
		if meta.sundayOnly {
			// Sparse Sunday-only events (Double Capacity) need full multi-year gap support.
			var sundayCfg = cfg
			sundayCfg.RecencyHalfLifeDays = 0
			row.weighted += recencyWeightForDay(endD, idx.refDay, sundayCfg)
		} else {
			row.weighted += recencyWeightForDay(endD, idx.refDay, cfg)
		}
	}

	rows := make([]gapStatRow, 0, len(byGap))
	for _, r := range byGap {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].gap < rows[j].gap })

	exact := make(map[int]float64, len(rows))
	var support, weightedGapSum float64
	maxGap := 0
	for _, r := range rows {
		exact[r.gap] = r.weighted
		support += r.weighted
		weightedGapSum += float64(r.gap) * r.weighted
		if r.gap > maxGap {
			maxGap = r.gap
		}
	}

	survivor := make(map[int]float64, maxGap+1)
	for g := 0; g <= maxGap; g++ {
		var total float64
		for _, r := range rows {
			if r.gap >= g {
				total += r.weighted
			}
		}
		survivor[g] = total
	}

	meanGap := 14.0
	if meta.sundayOnly {
		meanGap = 28.0
	}
	if support > 0 {
		meanGap = weightedGapSum / support
	}

	eligibleFraction := 1.0
	if meta.ultra {
		if meta.sundayOnly {
			eligibleFraction = 1.0 / 14.0
		} else {
			eligibleFraction = 1.0 / 2.0
		}
	} else if meta.sundayOnly {
		eligibleFraction = 1.0 / 7.0
	} else if meta.weekdayObserved {
		eligibleFraction = 3.0 / 7.0
	}

	prior := 1.0 / math.Max(2.0, meanGap*eligibleFraction)
	tailMass := exact[maxGap]
	tailBase := (tailMass + cfg.GapPriorWeight*prior) / (tailMass + cfg.GapPriorWeight)

	return slotStatCache{
		rows:     rows,
		exact:    exact,
		survivor: survivor,
		support:  support,
		meanGap:  meanGap,
		prior:    prior,
		maxGap:   maxGap,
		tailBase: tailBase,
	}
}

func smoothedHazard(gap int, hasLast bool, stats *slotStatCache, cfg PredictConfig) float64 {
	if !hasLast {
		return math.Min(stats.prior, cfg.GapHazardCeiling)
	}
	var p float64
	if gap > stats.maxGap {
		p = 1.0 - (1.0-stats.tailBase)*math.Exp(-float64(gap-stats.maxGap)/stats.meanGap)
	} else {
		p = (stats.exact[gap] + cfg.GapPriorWeight*stats.prior) / (stats.survivor[gap] + cfg.GapPriorWeight)
	}
	if p < 0 {
		return 0
	}
	if p > cfg.GapHazardCeiling {
		return cfg.GapHazardCeiling
	}
	return p
}

func isUltraCadenceDay(day int, idx *eventHistoryIndex, cfg PredictConfig) bool {
	cadenceStartDay := utcDayNumber(cfg.UltraCadenceStart)
	if day < cadenceStartDay {
		return true
	}
	if isAnniversaryDay(dayNumberToUTC(day)) {
		return false
	}
	anchor := cadenceStartDay
	if idx.hasUltraAnchor {
		anchor = idx.latestUltraDay
	}
	diff := day - anchor
	return ((diff%cfg.UltraCadenceInterval)+cfg.UltraCadenceInterval)%cfg.UltraCadenceInterval == 0
}

func allowedOnDay(slot eventSlot, day int, idx *eventHistoryIndex, cfg PredictConfig) bool {
	dt := dayNumberToUTC(day)
	if isAnniversaryDay(dt) {
		return false
	}
	meta := eventSlotMeta[slot]
	wd := dt.Weekday()
	if meta.sundayOnly && wd != time.Sunday {
		return false
	}
	if meta.ultra && !isUltraCadenceDay(day, idx, cfg) {
		return false
	}
	if meta.weekdayObserved {
		return wd == time.Tuesday || wd == time.Wednesday || wd == time.Thursday
	}
	return true
}

func computeForecastSeed(refDay int, idx *eventHistoryIndex) uint64 {
	h := fnv.New64a()
	_, _ = fmt.Fprintf(h, "ref:%d|", refDay)
	for s := eventSlot(0); s < numEventSlots; s++ {
		_, _ = fmt.Fprintf(h, "%d:", s)
		for _, d := range idx.slotDays[s] {
			_, _ = fmt.Fprintf(h, "%d,", d)
		}
		_, _ = h.Write([]byte{';'})
	}
	return h.Sum64()
}

// SimulateRange predicts daily event probabilities for horizonDays after referenceDate.
// Index i in the returned slice corresponds to referenceDate + (i+1) days.
func SimulateRange(history []ei.EggEvent, referenceDate time.Time, horizonDays int, cfg PredictConfig) []ForecastDayResult {
	if horizonDays < 1 {
		horizonDays = 1
	}
	if horizonDays > maxForecastHorizonDays {
		horizonDays = maxForecastHorizonDays
	}
	if cfg.SimRuns <= 0 {
		cfg.SimRuns = defaultPredictSimRuns
	}

	idx := buildEventHistoryIndex(history, referenceDate, cfg)
	refDay := idx.refDay

	var stats [numEventSlots]slotStatCache
	var initialLast [numEventSlots]int
	var hasInitialLast [numEventSlots]bool
	var fallbackSupport [numEventSlots]float64

	for s := eventSlot(0); s < numEventSlots; s++ {
		stats[s] = buildSlotStatCache(s, idx, cfg)
		fallbackSupport[s] = stats[s].support
		if n := len(idx.slotDays[s]); n > 0 {
			initialLast[s] = idx.slotDays[s][n-1]
			hasInitialLast[s] = true
		}
	}

	type preparedDay struct {
		day        int
		dt         time.Time
		skip       bool
		nuPool     []eventSlot
		uPool      []eventSlot
		capNUAllow bool
		// hazards[slot][prev] where prev == 0 means no hit during sim yet (use initialLast),
		// prev in 1..d means last hit was at sim index prev-1.
		hazards      [numEventSlots][]float64
		freq         [numEventSlots]float64
		weekdayShare [numEventSlots]float64
	}

	prepared := make([]preparedDay, horizonDays)
	for d := 0; d < horizonDays; d++ {
		day := refDay + d + 1
		dt := dayNumberToUTC(day)
		pd := preparedDay{
			day:  day,
			dt:   dt,
			skip: isAnniversaryDay(dt),
		}
		if !pd.skip {
			wd := dt.Weekday()
			if wd == time.Tuesday || wd == time.Wednesday || wd == time.Thursday {
				for _, s := range nonUltraMidweekPool {
					if allowedOnDay(s, day, idx, cfg) {
						pd.nuPool = append(pd.nuPool, s)
					}
				}
			}
			if isUltraCadenceDay(day, idx, cfg) {
				for _, s := range ultraCadencePool {
					if allowedOnDay(s, day, idx, cfg) {
						pd.uPool = append(pd.uPool, s)
					}
				}
			}
			pd.capNUAllow = allowedOnDay(slotCapacityNU, day, idx, cfg)

			for s := eventSlot(0); s < numEventSlots; s++ {
				if !allowedOnDay(s, day, idx, cfg) {
					continue
				}
				vals := make([]float64, d+1)
				minGap := eventSlotMeta[s].minGap
				for prev := 0; prev <= d; prev++ {
					var gap int
					var hasLast bool
					if prev > 0 {
						gap = d - prev + 1
						hasLast = true
					} else if hasInitialLast[s] {
						gap = day - initialLast[s]
						hasLast = true
					}
					if hasLast && minGap > 0 && gap < minGap {
						vals[prev] = 0
					} else {
						vals[prev] = smoothedHazard(gap, hasLast, &stats[s], cfg)
					}
				}
				pd.hazards[s] = vals

				// Trailing frequency count (+1 Laplace prior)
				cnt := 1.0
				for _, hd := range idx.slotDays[s] {
					if day-hd <= cfg.FreqWindowDays {
						cnt += 1.0
					}
				}
				pd.freq[s] = cnt

				// Empirical weekday frequency (+1 prior)
				pd.weekdayShare[s] = 1.0 + idx.weekdayCounts[s][wd]
			}
		}
		prepared[d] = pd
	}

	totals := make([][numEventSlots]int, horizonDays)
	baseSeed := computeForecastSeed(refDay, idx)

	blendPool := func(pool []eventSlot, pd *preparedDay, lastHit *[numEventSlots]int, lastTier eventSlot, hasLastTier bool, d int, weights *[numEventSlots]float64, blocked *[numEventSlots]bool) {
		var gapTotal, freqTotal, wdTotal, transTotal float64
		var eligibleCount int
		for _, s := range pool {
			prev := lastHit[s]
			minGap := eventSlotMeta[s].minGap
			var hardBlock bool
			if minGap > 0 {
				if prev > 0 {
					hardBlock = (d - prev + 1) < minGap
				} else if hasInitialLast[s] {
					hardBlock = (pd.day - initialLast[s]) < minGap
				}
			}
			blocked[s] = hardBlock
			if hardBlock {
				weights[s] = 0
				continue
			}
			eligibleCount++
			hVal := 0.0
			if len(pd.hazards[s]) > prev {
				hVal = pd.hazards[s][prev]
			}
			weights[s] = hVal
			gapTotal += hVal
			freqTotal += pd.freq[s]
			wdTotal += pd.weekdayShare[s]
			if cfg.TransitionWeight > 0 && hasLastTier {
				transTotal += 1.0 + idx.transitions[lastTier][s]
			}
		}
		if eligibleCount == 0 {
			return
		}
		// Compute normalized blend components
		wGap := cfg.GapBlendWeight
		wWd := cfg.WeekdayBiasWeight
		wTrans := 0.0
		if cfg.TransitionWeight > 0 && hasLastTier && transTotal > 0 {
			wTrans = cfg.TransitionWeight
		}
		wFreq := 1.0 - wGap - wWd - wTrans
		if wFreq < 0 {
			wFreq = 0
		}
		for _, s := range pool {
			if blocked[s] {
				continue
			}
			gapShare := 1.0 / float64(eligibleCount)
			if gapTotal > 0 {
				gapShare = weights[s] / gapTotal
			}
			freqShare := pd.freq[s] / freqTotal
			w := wGap*gapShare + wFreq*freqShare
			if wWd > 0 && wdTotal > 0 {
				w += wWd * (pd.weekdayShare[s] / wdTotal)
			}
			if wTrans > 0 {
				w += wTrans * ((1.0 + idx.transitions[lastTier][s]) / transTotal)
			}
			weights[s] = w
		}
	}

	pickWeighted := func(pool []eventSlot, weights *[numEventSlots]float64, blocked *[numEventSlots]bool, rng *rand.Rand) (eventSlot, bool) {
		var total float64
		for _, s := range pool {
			if !blocked[s] && weights[s] > 0 {
				total += weights[s]
			}
		}
		if total <= 0 {
			// Fallback to historical support
			for _, s := range pool {
				if !blocked[s] {
					sup := fallbackSupport[s]
					if sup <= 0 {
						sup = 1.0
					}
					total += sup
				}
			}
			if total <= 0 {
				return 0, false
			}
			roll := rng.Float64() * total
			var last eventSlot
			for _, s := range pool {
				if blocked[s] {
					continue
				}
				last = s
				sup := fallbackSupport[s]
				if sup <= 0 {
					sup = 1.0
				}
				roll -= sup
				if roll <= 0 {
					return s, true
				}
			}
			return last, true
		}
		roll := rng.Float64() * total
		var last eventSlot
		for _, s := range pool {
			if blocked[s] || weights[s] <= 0 {
				continue
			}
			last = s
			roll -= weights[s]
			if roll <= 0 {
				return s, true
			}
		}
		return last, true
	}

	pickCompatiblePair := func(nuPool, uPool []eventSlot, weights *[numEventSlots]float64, blocked *[numEventSlots]bool, rng *rand.Rand) (eventSlot, bool, eventSlot, bool) {
		var total float64
		for _, nu := range nuPool {
			if blocked[nu] || weights[nu] <= 0 {
				continue
			}
			for _, u := range uPool {
				if blocked[u] || weights[u] <= 0 || slotsConflict(nu, u) {
					continue
				}
				total += weights[nu] * weights[u]
			}
		}
		if total <= 0 {
			// Fallback to support weights
			for _, nu := range nuPool {
				if blocked[nu] {
					continue
				}
				wn := math.Max(fallbackSupport[nu], 1.0)
				for _, u := range uPool {
					if blocked[u] || slotsConflict(nu, u) {
						continue
					}
					wu := math.Max(fallbackSupport[u], 1.0)
					total += wn * wu
				}
			}
			if total <= 0 {
				return 0, false, 0, false
			}
			roll := rng.Float64() * total
			var lastNU, lastU eventSlot
			for _, nu := range nuPool {
				if blocked[nu] {
					continue
				}
				wn := math.Max(fallbackSupport[nu], 1.0)
				for _, u := range uPool {
					if blocked[u] || slotsConflict(nu, u) {
						continue
					}
					lastNU, lastU = nu, u
					wu := math.Max(fallbackSupport[u], 1.0)
					roll -= wn * wu
					if roll <= 0 {
						return nu, true, u, true
					}
				}
			}
			return lastNU, true, lastU, true
		}

		roll := rng.Float64() * total
		var lastNU, lastU eventSlot
		for _, nu := range nuPool {
			if blocked[nu] || weights[nu] <= 0 {
				continue
			}
			for _, u := range uPool {
				if blocked[u] || weights[u] <= 0 || slotsConflict(nu, u) {
					continue
				}
				lastNU, lastU = nu, u
				roll -= weights[nu] * weights[u]
				if roll <= 0 {
					return nu, true, u, true
				}
			}
		}
		return lastNU, true, lastU, true
	}

	for run := 0; run < cfg.SimRuns; run++ {
		rng := rand.New(rand.NewPCG(baseSeed, uint64(run+1)))
		var lastHit [numEventSlots]int
		lastNU := idx.lastTierSlot[0]
		hasLastNU := idx.hasLastTier[0]
		lastU := idx.lastTierSlot[1]
		hasLastU := idx.hasLastTier[1]

		for d := 0; d < horizonDays; d++ {
			pd := &prepared[d]
			if pd.skip {
				continue
			}

			var weights [numEventSlots]float64
			var blocked [numEventSlots]bool

			if len(pd.nuPool) > 0 {
				blendPool(pd.nuPool, pd, &lastHit, lastNU, hasLastNU, d, &weights, &blocked)
			}
			if len(pd.uPool) > 0 {
				blendPool(pd.uPool, pd, &lastHit, lastU, hasLastU, d, &weights, &blocked)
			}

			var chosenNU, chosenU eventSlot
			var hasNU, hasU bool

			if len(pd.nuPool) > 0 && len(pd.uPool) > 0 {
				chosenNU, hasNU, chosenU, hasU = pickCompatiblePair(pd.nuPool, pd.uPool, &weights, &blocked, rng)
			} else if len(pd.nuPool) > 0 {
				chosenNU, hasNU = pickWeighted(pd.nuPool, &weights, &blocked, rng)
			} else if len(pd.uPool) > 0 {
				chosenU, hasU = pickWeighted(pd.uPool, &weights, &blocked, rng)
			}

			// Optional Sunday Non-Ultra Mission Capacity Boost
			capNUTriggered := false
			if pd.capNUAllow {
				prev := lastHit[slotCapacityNU]
				p := 0.0
				if len(pd.hazards[slotCapacityNU]) > prev {
					p = pd.hazards[slotCapacityNU][prev]
				}
				if rng.Float64() < p {
					if !hasU || !slotsConflict(slotCapacityNU, chosenU) {
						capNUTriggered = true
					}
				}
			}

			if hasNU {
				totals[d][chosenNU]++
				lastHit[chosenNU] = d + 1
				lastNU = chosenNU
				hasLastNU = true
			}
			if hasU {
				totals[d][chosenU]++
				lastHit[chosenU] = d + 1
				lastU = chosenU
				hasLastU = true
			}
			if capNUTriggered {
				totals[d][slotCapacityNU]++
				lastHit[slotCapacityNU] = d + 1
			}
		}
	}

	results := make([]ForecastDayResult, horizonDays)
	invRuns := 1.0 / float64(cfg.SimRuns)
	refUTC := dayNumberToUTC(refDay)

	for d := 0; d < horizonDays; d++ {
		pd := &prepared[d]
		res := ForecastDayResult{
			Date:          pd.dt,
			ReferenceDate: refUTC,
			IsAnniversary: pd.skip,
			FixedNonUltra: fixedNonUltraEventForDate(pd.dt, cfg),
			UltraOffDay:   !pd.skip && !isUltraCadenceDay(pd.day, idx, cfg),
		}
		for s := eventSlot(0); s < numEventSlots; s++ {
			res.Probabilities[s] = float64(totals[d][s]) * invRuns
		}
		res.CapacityNUProb = res.Probabilities[slotCapacityNU]

		for _, s := range nonUltraMidweekPool {
			p := res.Probabilities[s]
			if p > 0 {
				m := eventSlotMeta[s]
				res.NonUltraPicks = append(res.NonUltraPicks, PredictedPick{
					Slot:        s,
					Label:       m.label,
					EmojiName:   m.emojiName,
					Emoji:       m.emoji,
					Ultra:       false,
					Probability: p,
				})
			}
		}
		sort.Slice(res.NonUltraPicks, func(i, j int) bool {
			return res.NonUltraPicks[i].Probability > res.NonUltraPicks[j].Probability
		})

		for _, s := range ultraCadencePool {
			p := res.Probabilities[s]
			if p > 0 {
				m := eventSlotMeta[s]
				res.UltraPicks = append(res.UltraPicks, PredictedPick{
					Slot:        s,
					Label:       m.label,
					EmojiName:   m.emojiName,
					Emoji:       m.emoji,
					Ultra:       true,
					Probability: p,
				})
			}
		}
		sort.Slice(res.UltraPicks, func(i, j int) bool {
			return res.UltraPicks[i].Probability > res.UltraPicks[j].Probability
		})

		results[d] = res
	}

	return results
}

// currentPacificEventDate returns the current Egg, Inc. event date (9:00 AM America/Los_Angeles rollover).
func currentPacificEventDate(now time.Time) time.Time {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		loc = time.FixedZone("PST", -8*3600)
	}
	pt := now.In(loc)
	if pt.Hour() < 9 {
		pt = pt.AddDate(0, 0, -1)
	}
	return time.Date(pt.Year(), pt.Month(), pt.Day(), 0, 0, 0, 0, time.UTC)
}

type forecastCacheEntry struct {
	refDay       int
	historyLen   int
	lastEventDay int
	results      []ForecastDayResult
}

var (
	forecastCacheMu sync.Mutex
	forecastCache   *forecastCacheEntry
)

func eggDayDisplayMeta(eventType string, ultra bool) (label, emojiName, fallback string) {
	prefix := "std_"
	if ultra {
		prefix = "ultra_"
	}
	switch eventType {
	case "prestige-boost":
		return "Prestige Boost", "std_prestige", "⭐"
	case "piggy-boost":
		return "Piggy Growth", prefix + "piggy", "🐷"
	case "drone-boost":
		return "Generous Drones", prefix + "drone", "🚁"
	case "mission-fuel":
		return "Mission Fuel Boost", prefix + "fuel", "⛽"
	case "mission-duration":
		return "Mission Speed", prefix + "mission_duration", "🚀"
	case "earnings-boost":
		return "Cash Boost", prefix + "earnings", "💰"
	case "gift-boost":
		return "Generous Gifts", prefix + "gg", "🎁"
	case "research-sale":
		return "Research Sale", prefix + "research", "🔬"
	case "crafting-sale":
		return "Crafting Sale", prefix + "craft", "🛠️"
	case "boost-sale":
		return "Boost Sale", prefix + "boost_sale", "⚡"
	case "hab-sale":
		return "Hab Sale", prefix + "hab", "🏠"
	case "vehicle-sale":
		return "Vehicle Sale", prefix + "vehicle", "🚚"
	case "shell-sale":
		return "Shell Sale", prefix + "shell", "🎨"
	case "mission-capacity":
		return "Mission Capacity Boost", prefix + "dubcap", "🚀"
	default:
		return eventType, "", "🎉"
	}
}

func isAnniversaryScaledMultiplier(eventType string, mult float64, year int) bool {
	anniv := float64(year - 2016)
	if anniv <= 0 || mult <= 0 {
		return false
	}
	if eventType == "mission-duration" {
		return math.Abs(mult-1.0/anniv) < 0.01
	}
	return math.Abs(mult-anniv) < 0.01
}

// BuildAnniversaryForecast analyzes all prior Egg Days (July 14) in history
// strictly before targetYear to estimate what may occur on that future Egg Day.
func BuildAnniversaryForecast(history []ei.EggEvent, targetYear int) *AnniversaryForecast {
	const ultraEraStartYear = 2024

	type yearEvKey struct {
		eventType string
		ultra     bool
	}
	byYear := make(map[int]map[yearEvKey]ei.EggEvent)
	for _, ev := range history {
		u := ev.StartTime.UTC()
		if u.Month() != time.July || u.Day() != 14 {
			continue
		}
		y := u.Year()
		if y >= targetYear || y < 2017 {
			continue
		}
		if byYear[y] == nil {
			byYear[y] = make(map[yearEvKey]ei.EggEvent)
		}
		k := yearEvKey{eventType: ev.EventType, ultra: ev.Ultra}
		if _, exists := byYear[y][k]; !exists {
			byYear[y][k] = ev
		}
	}

	if len(byYear) == 0 {
		return &AnniversaryForecast{
			Year:              targetYear,
			AnniversaryNumber: targetYear - 2016,
		}
	}

	years := make([]int, 0, len(byYear))
	for y := range byYear {
		years = append(years, y)
	}
	sort.Ints(years)

	af := &AnniversaryForecast{
		Year:              targetYear,
		AnniversaryNumber: targetYear - 2016,
		TotalYears:        len(years),
		FirstYear:         years[0],
		LastYear:          years[len(years)-1],
	}

	type accum struct {
		seen       int
		scaledHits int
		lastYear   int
	}
	nuAccum := make(map[string]*accum)

	for _, y := range years {
		evs := byYear[y]
		hasUltra := false
		for k, ev := range evs {
			if k.ultra {
				hasUltra = true
				if y >= ultraEraStartYear {
					label, eName, fallback := eggDayDisplayMeta(ev.EventType, true)
					msg := strings.TrimSpace(ev.Message)
					if msg == "" {
						msg = label
					}
					af.UltraExamples = append(af.UltraExamples, AnniversaryUltraExample{
						Year:      y,
						EventType: ev.EventType,
						Label:     label,
						EmojiName: eName,
						Emoji:     fallback,
						Message:   msg,
					})
				}
				continue
			}
			a := nuAccum[k.eventType]
			if a == nil {
				a = &accum{}
				nuAccum[k.eventType] = a
			}
			a.seen++
			if y > a.lastYear {
				a.lastYear = y
			}
			if isAnniversaryScaledMultiplier(ev.EventType, ev.Multiplier, y) {
				a.scaledHits++
			}
		}
		if y >= ultraEraStartYear {
			af.UltraYearsTotal++
			if hasUltra {
				af.UltraYearsWithEv++
			}
		}
	}

	for evType, a := range nuAccum {
		label, eName, fallback := eggDayDisplayMeta(evType, false)
		af.NonUltraStats = append(af.NonUltraStats, AnniversaryEventStat{
			EventType:      evType,
			Label:          label,
			EmojiName:      eName,
			Emoji:          fallback,
			Ultra:          false,
			YearsSeen:      a.seen,
			TotalYears:     len(years),
			MostRecentYear: a.lastYear,
			ScalesWithYear: a.scaledHits*2 >= a.seen && a.scaledHits > 0,
		})
	}
	sort.Slice(af.NonUltraStats, func(i, j int) bool {
		if af.NonUltraStats[i].YearsSeen != af.NonUltraStats[j].YearsSeen {
			return af.NonUltraStats[i].YearsSeen > af.NonUltraStats[j].YearsSeen
		}
		if af.NonUltraStats[i].MostRecentYear != af.NonUltraStats[j].MostRecentYear {
			return af.NonUltraStats[i].MostRecentYear > af.NonUltraStats[j].MostRecentYear
		}
		return af.NonUltraStats[i].Label < af.NonUltraStats[j].Label
	})
	sort.Slice(af.UltraExamples, func(i, j int) bool {
		if af.UltraExamples[i].Year != af.UltraExamples[j].Year {
			return af.UltraExamples[i].Year > af.UltraExamples[j].Year
		}
		return af.UltraExamples[i].Label < af.UltraExamples[j].Label
	})

	return af
}

// ForecastEventDate predicts events for a future targetDate using ei.EventHistory.
func ForecastEventDate(targetDate time.Time, now time.Time) (ForecastDayResult, error) {
	refDate := currentPacificEventDate(now)
	refDay := utcDayNumber(refDate)
	targetDay := utcDayNumber(targetDate)
	offset := targetDay - refDay
	if offset <= 0 {
		return ForecastDayResult{}, fmt.Errorf("target date is not in the future")
	}
	if offset > maxForecastHorizonDays {
		return ForecastDayResult{}, fmt.Errorf("forecasts are limited to %d days ahead", maxForecastHorizonDays)
	}

	ei.EventMutex.Lock()
	snapshot := make([]ei.EggEvent, len(ei.EventHistory))
	copy(snapshot, ei.EventHistory)
	ei.EventMutex.Unlock()

	if isAnniversaryDay(targetDate) {
		return ForecastDayResult{
			Date:          targetDate.UTC(),
			ReferenceDate: refDate,
			IsAnniversary: true,
			Anniversary:   BuildAnniversaryForecast(snapshot, targetDate.UTC().Year()),
		}, nil
	}

	lastEvDay := 0
	if len(snapshot) > 0 {
		lastEvDay = utcDayNumber(snapshot[len(snapshot)-1].StartTime)
	}

	forecastCacheMu.Lock()
	if forecastCache != nil &&
		forecastCache.refDay == refDay &&
		forecastCache.historyLen == len(snapshot) &&
		forecastCache.lastEventDay == lastEvDay &&
		len(forecastCache.results) >= offset {
		res := forecastCache.results[offset-1]
		forecastCacheMu.Unlock()
		return res, nil
	}
	forecastCacheMu.Unlock()

	// Precompute up to at least 90 days (or the requested offset) so subsequent lookups are instant.
	horizon := offset
	if horizon < 90 {
		horizon = 90
	}
	if horizon > maxForecastHorizonDays {
		horizon = maxForecastHorizonDays
	}

	results := SimulateRange(snapshot, refDate, horizon, DefaultPredictConfig())

	forecastCacheMu.Lock()
	forecastCache = &forecastCacheEntry{
		refDay:       refDay,
		historyLen:   len(snapshot),
		lastEventDay: lastEvDay,
		results:      results,
	}
	forecastCacheMu.Unlock()

	return results[offset-1], nil
}

var (
	nextDaysPattern    = regexp.MustCompile(`^(?:next\s+)?(\d+)\s+days?$`)
	nextWeekdayPattern = regexp.MustCompile(`^(?:next\s+)?([a-z]+)$`)
)

func parseWeekdayName(s string) (time.Weekday, bool) {
	switch s {
	case "sun", "sunday":
		return time.Sunday, true
	case "mon", "monday":
		return time.Monday, true
	case "tue", "tues", "tuesday":
		return time.Tuesday, true
	case "wed", "weds", "wednesday":
		return time.Wednesday, true
	case "thu", "thur", "thurs", "thursday":
		return time.Thursday, true
	case "fri", "friday":
		return time.Friday, true
	case "sat", "saturday":
		return time.Saturday, true
	default:
		return time.Sunday, false
	}
}

// parseRelativeForecastQuery parses relative forecast terms:
//   - "next week", "week", "next 7 days", "next N days", "N days" (1..7)
//   - "tomorrow"
//   - "next wed", "next wednesday", "wed", "wednesday", etc.
//
// Returns (startDate, days, label, matched, err).
// If matched is false, the input is not a relative forecast term.
func parseRelativeForecastQuery(input string, refDate time.Time) (time.Time, int, string, bool, error) {
	norm := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(input)), " "))
	if norm == "" {
		return time.Time{}, 0, "", false, nil
	}

	if norm == "tomorrow" {
		d := refDate.UTC().AddDate(0, 0, 1)
		return d, 1, fmt.Sprintf("Tomorrow (%s)", d.Format("Mon 2006-01-02")), true, nil
	}
	if norm == "next week" || norm == "week" {
		start := refDate.UTC().AddDate(0, 0, 1)
		end := start.AddDate(0, 0, 6)
		return start, 7, fmt.Sprintf("Next 7 Days (%s – %s)", start.Format("Jan 2"), end.Format("Jan 2")), true, nil
	}
	if m := nextDaysPattern.FindStringSubmatch(norm); len(m) == 2 {
		n, err := strconv.Atoi(m[1])
		if err != nil || n < 1 {
			return time.Time{}, 0, "", true, fmt.Errorf("please specify between 1 and 7 days")
		}
		if n > 7 {
			return time.Time{}, 0, "", true, fmt.Errorf("multi-day schedules are limited to **7 days** (requested %d days)", n)
		}
		start := refDate.UTC().AddDate(0, 0, 1)
		if n == 1 {
			return start, 1, fmt.Sprintf("Tomorrow (%s)", start.Format("Mon 2006-01-02")), true, nil
		}
		end := start.AddDate(0, 0, n-1)
		return start, n, fmt.Sprintf("Next %d Days (%s – %s)", n, start.Format("Jan 2"), end.Format("Jan 2")), true, nil
	}
	if m := nextWeekdayPattern.FindStringSubmatch(norm); len(m) == 2 {
		if wd, ok := parseWeekdayName(m[1]); ok {
			offset := (int(wd) - int(refDate.UTC().Weekday()) + 7) % 7
			if offset == 0 {
				offset = 7
			}
			d := refDate.UTC().AddDate(0, 0, offset)
			return d, 1, fmt.Sprintf("Next %s (%s)", wd.String(), d.Format("2006-01-02")), true, nil
		}
	}

	return time.Time{}, 0, "", false, nil
}

// ForecastEventRange predicts events for `days` consecutive days starting at startDate.
func ForecastEventRange(startDate time.Time, days int, now time.Time) ([]ForecastDayResult, error) {
	if days < 1 {
		return nil, fmt.Errorf("days must be at least 1")
	}
	if days > 7 {
		return nil, fmt.Errorf("multi-day schedules are limited to 7 days")
	}
	results := make([]ForecastDayResult, 0, days)
	for i := 0; i < days; i++ {
		d := startDate.UTC().AddDate(0, 0, i)
		res, err := ForecastEventDate(d, now)
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	return results, nil
}

// formatForecastRangeMessage renders a compact multi-day schedule for Discord.
func formatForecastRangeMessage(results []ForecastDayResult, label string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "## Forecast: %s\n", label)
	if len(results) == 0 {
		sb.WriteString("*No forecast days available.*")
		return sb.String()
	}

	for _, res := range results {
		fmt.Fprintf(&sb, "\n**%s**\n", res.Date.UTC().Format("Mon, Jan 2"))
		if res.IsAnniversary {
			sb.WriteString("- 🎂 **Egg Day** — Anniversary special events replace normal rotations.\n")
			continue
		}

		// Non-Ultra line (compact)
		if res.FixedNonUltra != nil {
			icon := resolveEventEmoji(res.FixedNonUltra.EmojiName, res.FixedNonUltra.Emoji)
			line := fmt.Sprintf("- %s %s `100%%`", icon, res.FixedNonUltra.Label)
			if res.Date.UTC().Weekday() == time.Sunday {
				capMeta := eventSlotMeta[slotCapacityNU]
				capIcon := resolveEventEmoji(capMeta.emojiName, capMeta.emoji)
				line += fmt.Sprintf(" · %s %s `%.0f%%`", capIcon, "2x Cap", res.CapacityNUProb*100)
			}
			sb.WriteString(line + "\n")
		} else if len(res.NonUltraPicks) > 0 {
			sb.WriteString("- ")
			limit := 2
			if len(res.NonUltraPicks) < limit {
				limit = len(res.NonUltraPicks)
			}
			for i := 0; i < limit; i++ {
				if i > 0 {
					sb.WriteString(" · ")
				}
				p := res.NonUltraPicks[i]
				icon := resolveEventEmoji(p.EmojiName, p.Emoji)
				fmt.Fprintf(&sb, "%s %s `%.0f%%`", icon, p.Label, p.Probability*100)
			}
			sb.WriteByte('\n')
		}

		// Ultra line (compact; omitted on off-days)
		if !res.UltraOffDay && len(res.UltraPicks) > 0 {
			sb.WriteString("- ")
			limit := 2
			if len(res.UltraPicks) < limit {
				limit = len(res.UltraPicks)
			}
			for i := 0; i < limit; i++ {
				if i > 0 {
					sb.WriteString(" · ")
				}
				p := res.UltraPicks[i]
				icon := resolveEventEmoji(p.EmojiName, p.Emoji)
				fmt.Fprintf(&sb, "%s %s `%.0f%%`", icon, p.Label, p.Probability*100)
			}
			sb.WriteByte('\n')
		}
	}

	ref := results[0].ReferenceDate
	fmt.Fprintf(&sb, "\n*9:00 AM PT rollover from %s. Adapted from [Egg Event Lab](<%s>); soft estimate, not official Auxbrain data.*",
		ref.Format("2006-01-02"), eggEventLabURL)
	return sb.String()
}

// resolveEventEmoji returns custom bot emoji markdown if available, else Unicode fallback.
func resolveEventEmoji(emojiName, fallback string) string {
	if emojiName != "" {
		if md, ok := ei.GetBotEmojiMarkdownIfExists(emojiName); ok {
			return md
		}
	}
	return fallback
}

// formatForecastMessage builds a Discord message for a future date forecast.
func formatForecastMessage(res ForecastDayResult, label string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "## Forecast for %s\n", label)

	if res.IsAnniversary {
		if res.Anniversary == nil || res.Anniversary.TotalYears == 0 {
			sb.WriteString("🎂 **Egg Day (July 14)** — Anniversary special events replace normal daily rotations.\n")
			return sb.String()
		}
		af := res.Anniversary
		fmt.Fprintf(&sb, "🎂 **Egg, Inc. #%d Anniversary** — Based on %d past Egg Days (%d–%d); normal rotations are replaced.\n",
			af.AnniversaryNumber, af.TotalYears, af.FirstYear, af.LastYear)

		if len(af.NonUltraStats) > 0 {
			sb.WriteString("\n**Non-Ultra (historical frequency)**\n")
			for _, st := range af.NonUltraStats {
				icon := resolveEventEmoji(st.EmojiName, st.Emoji)
				pct := float64(st.YearsSeen) * 100.0 / float64(st.TotalYears)
				if st.ScalesWithYear {
					fmt.Fprintf(&sb, "- %s **%dx %s** — `%.0f%%` (%d/%d yrs)\n",
						icon, af.AnniversaryNumber, st.Label, pct, st.YearsSeen, st.TotalYears)
				} else {
					fmt.Fprintf(&sb, "- %s **%s** — `%.0f%%` (%d/%d yrs)\n",
						icon, st.Label, pct, st.YearsSeen, st.TotalYears)
				}
			}
		}

		if af.UltraYearsTotal > 0 {
			sb.WriteString("\n**Ultra**\n")
			fmt.Fprintf(&sb, "- Special Ultra bonus in **%d/%d** Ultra-era Egg Days:\n", af.UltraYearsWithEv, af.UltraYearsTotal)
			for _, ex := range af.UltraExamples {
				icon := resolveEventEmoji(ex.EmojiName, ex.Emoji)
				fmt.Fprintf(&sb, "  - %d: %s %s\n", ex.Year, icon, ex.Message)
			}
		}

		sb.WriteString("\n*Historical Egg Day estimate only, not official Auxbrain data.*")
		return sb.String()
	}

	// Non-Ultra section
	sb.WriteString("\n**Non-Ultra**\n")
	if res.FixedNonUltra != nil {
		icon := resolveEventEmoji(res.FixedNonUltra.EmojiName, res.FixedNonUltra.Emoji)
		fmt.Fprintf(&sb, "- %s **%s** — `100%%` *(fixed weekly)*\n", icon, res.FixedNonUltra.Label)
		if res.FixedNonUltra.Note != "" {
			fmt.Fprintf(&sb, "  - *%s*\n", res.FixedNonUltra.Note)
		}
	} else if len(res.NonUltraPicks) > 0 {
		limit := 3
		if len(res.NonUltraPicks) < limit {
			limit = len(res.NonUltraPicks)
		}
		for i := 0; i < limit; i++ {
			p := res.NonUltraPicks[i]
			icon := resolveEventEmoji(p.EmojiName, p.Emoji)
			fmt.Fprintf(&sb, "- %s **%s** — `%.1f%%`\n", icon, p.Label, p.Probability*100)
		}
	} else {
		sb.WriteString("- *No modeled Non-Ultra event*\n")
	}

	if res.Date.UTC().Weekday() == time.Sunday {
		capMeta := eventSlotMeta[slotCapacityNU]
		capIcon := resolveEventEmoji(capMeta.emojiName, capMeta.emoji)
		fmt.Fprintf(&sb, "- %s **%s** — `%.1f%%` *(Sunday bonus)*\n", capIcon, capMeta.label, res.CapacityNUProb*100)
	}

	// Ultra section
	sb.WriteString("\n**Ultra**\n")
	if res.UltraOffDay {
		sb.WriteString("- *No Ultra event expected (2-day cadence off-day)*\n")
	} else if len(res.UltraPicks) > 0 {
		limit := 3
		if len(res.UltraPicks) < limit {
			limit = len(res.UltraPicks)
		}
		for i := 0; i < limit; i++ {
			p := res.UltraPicks[i]
			icon := resolveEventEmoji(p.EmojiName, p.Emoji)
			fmt.Fprintf(&sb, "- %s **Ultra %s** — `%.1f%%`\n", icon, p.Label, p.Probability*100)
		}
	} else {
		sb.WriteString("- *No modeled Ultra event*\n")
	}

	daysAhead := utcDayNumber(res.Date) - utcDayNumber(res.ReferenceDate)
	fmt.Fprintf(&sb, "\n*Model forecast (%dd ahead from %s, 9:00 AM PT rollover). Adapted from [Egg Event Lab](<%s>); soft statistical estimate, not official Auxbrain data.*",
		daysAhead, res.ReferenceDate.Format("2006-01-02"), eggEventLabURL)
	return sb.String()
}
