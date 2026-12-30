package watch

import (
	jsonv2 "encoding/json/v2"
	"math"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

func loadRealEventsForBacktest(t *testing.T) []ei.EggEvent {
	t.Helper()
	path := filepath.Join("..", "..", "ttbb-data", "ei-events.json")
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("skipping backtest; %s not found: %v", path, err)
	}
	defer func() { _ = f.Close() }()

	var loaded []ei.EggEvent
	if err := jsonv2.UnmarshalRead(f, &loaded); err != nil {
		t.Fatalf("failed to parse %s: %v", path, err)
	}
	for i := range loaded {
		loaded[i].StartTime = time.Unix(int64(math.Round(loaded[i].StartTimestamp)), 0).UTC()
		loaded[i].EndTime = time.Unix(int64(math.Round(loaded[i].EndTimestamp)), 0).UTC()
	}
	sort.Slice(loaded, func(i, j int) bool {
		return loaded[i].StartTime.Before(loaded[j].StartTime)
	})
	return loaded
}

func TestPredictFixedWeeklyAndEggDay(t *testing.T) {
	cfg := DefaultPredictConfig()
	cases := []struct {
		date  string
		label string
	}{
		{"2026-09-07", "Cash Boost"},         // Monday
		{"2026-09-11", "Research Sale"},      // Friday
		{"2026-09-12", "Prestige Boost"},     // Saturday
		{"2026-09-06", "Crafting Sale"},      // Sunday anchor
		{"2026-09-13", "Epic Research Sale"}, // Next Sunday
		{"2026-09-20", "Crafting Sale"},      // Two weeks after anchor
		{"2026-07-14", ""},                   // Egg Day (anniversary)
		{"2026-09-08", ""},                   // Tuesday (modeled)
	}
	for _, tc := range cases {
		d, err := time.Parse("2006-01-02", tc.date)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.date, err)
		}
		got := fixedNonUltraEventForDate(d, cfg)
		if tc.label == "" {
			if got != nil {
				t.Errorf("date %s: expected nil fixed event, got %+v", tc.date, got)
			}
			continue
		}
		if got == nil || got.Label != tc.label {
			t.Errorf("date %s: expected %q, got %+v", tc.date, tc.label, got)
		}
	}
}

func TestPredictDeterministicAndMinGap(t *testing.T) {
	ref := time.Date(2026, time.September, 10, 0, 0, 0, 0, time.UTC)
	history := []ei.EggEvent{
		{EventType: "hab-sale", Ultra: false, StartTime: time.Date(2026, time.September, 8, 16, 0, 0, 0, time.UTC)},
		{EventType: "vehicle-sale", Ultra: false, StartTime: time.Date(2026, time.September, 9, 16, 0, 0, 0, time.UTC)},
		{EventType: "drone-boost", Ultra: false, StartTime: time.Date(2026, time.September, 1, 16, 0, 0, 0, time.UTC)},
		{EventType: "hab-sale", Ultra: true, StartTime: time.Date(2026, time.September, 10, 16, 0, 0, 0, time.UTC)},
	}
	cfg := DefaultPredictConfig()
	cfg.SimRuns = 500

	r1 := SimulateRange(history, ref, 14, cfg)
	r2 := SimulateRange(history, ref, 14, cfg)
	for i := range r1 {
		if r1[i].Probabilities != r2[i].Probabilities {
			t.Fatalf("day %d not deterministic: %v vs %v", i, r1[i].Probabilities, r2[i].Probabilities)
		}
	}

	// Sep 11 (day 0) is Friday: Ultra should be off-day (Sep 10 had Ultra, 2-day cadence -> Sep 12 is next).
	if !r1[0].UltraOffDay {
		t.Errorf("expected Sep 11 to be Ultra off-day")
	}
	// Sep 12 (day 1) is Saturday: Ultra should be ON-day.
	if r1[1].UltraOffDay {
		t.Errorf("expected Sep 12 to be Ultra cadence day")
	}
	// Sep 15 (day 4) is Tuesday: hab-sale was Sep 8 (gap 7 >= 6, allowed), vehicle-sale was Sep 9 (gap 6 >= 6, allowed).
	// Check that on Sep 10+1..Sep 10+5, no Tuesday-Thursday violates minGap.
	if r1[4].Probabilities[slotHabNU] <= 0 {
		t.Errorf("expected positive hab-sale probability on Sep 15 (gap 7)")
	}
}

func TestCurrentPacificEventDateRollover(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("load tz: %v", err)
	}
	before9 := time.Date(2026, time.December, 25, 8, 59, 0, 0, loc)
	at9 := time.Date(2026, time.December, 25, 9, 0, 0, 0, loc)

	if got := currentPacificEventDate(before9).Format("2006-01-02"); got != "2026-12-24" {
		t.Errorf("before 9am PT: got %s, want 2026-12-24", got)
	}
	if got := currentPacificEventDate(at9).Format("2006-01-02"); got != "2026-12-25" {
		t.Errorf("at 9am PT: got %s, want 2026-12-25", got)
	}
}

func TestFormatForecastMessageAndHorizon(t *testing.T) {
	now := time.Date(2026, time.December, 25, 18, 0, 0, 0, time.UTC)

	// Beyond 400 days should error
	tooFar := time.Date(2028, time.June, 1, 0, 0, 0, 0, time.UTC)
	if _, err := ForecastEventDate(tooFar, now); err == nil {
		t.Fatalf("expected error for date beyond %d days", maxForecastHorizonDays)
	}

	// Egg Day formatting
	eggDay := ForecastDayResult{
		Date:          time.Date(2027, time.July, 14, 0, 0, 0, 0, time.UTC),
		ReferenceDate: time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC),
		IsAnniversary: true,
	}
	msg := formatForecastMessage(eggDay, "Egg Day 2027 (2027-07-14)")
	if msg == "" || len(msg) < 20 {
		t.Fatalf("unexpected Egg Day message: %q", msg)
	}

	// Regular Sunday formatting with custom bot emojis loaded
	origEmotes := ei.EmoteMap
	defer func() { ei.EmoteMap = origEmotes }()
	ei.EmoteMap = map[string]ei.Emotes{
		"std_craft":  {Name: "std_craft", ID: "111111"},
		"std_dubcap": {Name: "std_dubcap", ID: "222222"},
	}

	sun := ForecastDayResult{
		Date:           time.Date(2026, time.December, 27, 0, 0, 0, 0, time.UTC),
		ReferenceDate:  time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC),
		FixedNonUltra:  &FixedEvent{Label: "Crafting Sale", EmojiName: "std_craft", Emoji: "🛠️"},
		UltraOffDay:    true,
		CapacityNUProb: 0.625,
	}
	sunMsg := formatForecastMessage(sun, "2026-12-27")
	for _, want := range []string{"Forecast for 2026-12-27", "<:std_craft:111111>", "Crafting Sale", "<:std_dubcap:222222>", "Mission Capacity Boost", "62.5%", "2-day cadence off-day", "[Egg Event Lab](<https://egg-inc-event-prediction.netlify.app>)"} {
		if !containsSubstring(sunMsg, want) {
			t.Errorf("Sunday forecast missing %q:\n%s", want, sunMsg)
		}
	}

	helpMsg := formatSupportedHolidaysHelp()
	if len(helpMsg) > 2000 {
		t.Errorf("formatSupportedHolidaysHelp() length %d exceeds Discord 2000-char limit", len(helpMsg))
	}
	for _, want := range []string{"Egg Event Lab", "180d exp. recency decay", "15% Markov", "3k simulated runs", "help:true"} {
		if !containsSubstring(helpMsg, want) {
			t.Errorf("help message missing %q", want)
		}
	}
}

func TestEggDayHistoricalForecast(t *testing.T) {
	history := loadRealEventsForBacktest(t)
	legacyPath := filepath.Join("..", "..", "ttbb-data", "ei-legacy-events.json")
	if f, err := os.Open(legacyPath); err == nil {
		defer func() { _ = f.Close() }()
		var legacy []ei.EggEvent
		if err := jsonv2.UnmarshalRead(f, &legacy); err == nil {
			for i := range legacy {
				legacy[i].StartTime = time.Unix(int64(math.Round(legacy[i].StartTimestamp)), 0).UTC()
				legacy[i].EndTime = time.Unix(int64(math.Round(legacy[i].EndTimestamp)), 0).UTC()
			}
			history = append(legacy, history...)
		}
	}

	af := BuildAnniversaryForecast(history, 2027)
	if af.AnniversaryNumber != 11 {
		t.Fatalf("AnniversaryNumber = %d, want 11", af.AnniversaryNumber)
	}
	if af.TotalYears < 6 {
		t.Fatalf("expected at least 6 historical Egg Days, got %d", af.TotalYears)
	}
	res := ForecastDayResult{
		Date:          time.Date(2027, time.July, 14, 0, 0, 0, 0, time.UTC),
		ReferenceDate: time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC),
		IsAnniversary: true,
		Anniversary:   af,
	}
	msg := formatForecastMessage(res, "Egg Day 2027 (2027-07-14)")
	t.Logf("\n%s", msg)
	for _, want := range []string{"#11 Anniversary", "11x Prestige Boost", "11x Piggy Growth", "100%", "Ultra-era Egg Days"} {
		if !containsSubstring(msg, want) {
			t.Errorf("Egg Day 2027 forecast missing %q", want)
		}
	}
}

func TestParseRelativeForecastQueryAndRangeMessage(t *testing.T) {
	// Ref: Friday 2026-12-25
	ref := time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		input     string
		wantMatch bool
		wantErr   bool
		wantStart string
		wantDays  int
	}{
		{"tomorrow", true, false, "2026-12-26", 1},
		{"next week", true, false, "2026-12-26", 7},
		{"next 7 days", true, false, "2026-12-26", 7},
		{"3 days", true, false, "2026-12-26", 3},
		{"next 1 day", true, false, "2026-12-26", 1},
		{"next 8 days", true, true, "", 0},
		{"next wed", true, false, "2026-12-30", 1},
		{"next wednesday", true, false, "2026-12-30", 1},
		{"wed", true, false, "2026-12-30", 1},
		{"next friday", true, false, "2027-01-01", 1}, // same weekday -> next week
		{"Egg Day 2027", false, false, "", 0},
		{"2027-01-01", false, false, "", 0},
	}

	for _, tc := range tests {
		start, days, _, matched, err := parseRelativeForecastQuery(tc.input, ref)
		if matched != tc.wantMatch {
			t.Errorf("%q: matched=%v, want %v", tc.input, matched, tc.wantMatch)
			continue
		}
		if tc.wantErr {
			if err == nil {
				t.Errorf("%q: expected error, got nil", tc.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: unexpected error: %v", tc.input, err)
			continue
		}
		if !matched {
			continue
		}
		if start.Format("2006-01-02") != tc.wantStart || days != tc.wantDays {
			t.Errorf("%q: got (%s, %d), want (%s, %d)", tc.input, start.Format("2006-01-02"), days, tc.wantStart, tc.wantDays)
		}
	}

	// Render a real 7-day forecast and verify Discord 2000-char limit
	history := loadRealEventsForBacktest(t)
	results := SimulateRange(history, ref, 7, DefaultPredictConfig())
	msg := formatForecastRangeMessage(results, "Next 7 Days (Dec 26 – Jan 1)")
	if len(msg) > 2000 {
		t.Errorf("7-day forecast message length %d exceeds Discord 2000-char limit:\n%s", len(msg), msg)
	}
	for _, want := range []string{"Next 7 Days", "Sat, Dec 26", "Prestige Boost", "Sun, Dec 27", "Crafting Sale", "Egg Event Lab"} {
		if !containsSubstring(msg, want) {
			t.Errorf("7-day forecast missing %q:\n%s", want, msg)
		}
	}
}

func containsSubstring(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexString(s, sub) >= 0)
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

type tierMetrics struct {
	count   int
	brier   float64 // 0..100 (Egg Event Lab scale)
	logLoss float64 // lower is better
	top1    float64
	top3    float64
}

type backtestSummary struct {
	overall  tierMetrics
	nonUltra tierMetrics
	ultra    tierMetrics
	capacity tierMetrics
}

func evaluateBacktest(history []ei.EggEvent, startDay, endDay int, horizonMode string, cfg PredictConfig) backtestSummary {
	// Build ground truth map: day -> set of slots
	truth := make(map[int]map[eventSlot]bool)
	for _, ev := range history {
		d := utcDayNumber(ev.StartTime)
		slot, ok := mapEggEventToSlot(ev)
		if !ok {
			continue
		}
		if truth[d] == nil {
			truth[d] = make(map[eventSlot]bool)
		}
		truth[d][slot] = true
	}

	type row struct {
		brier   float64
		logLoss float64
		top1    bool
		top3    bool
	}
	var nuRows, uRows, capRows []row

	scoreDay := func(res ForecastDayResult) {
		d := utcDayNumber(res.Date)
		if isAnniversaryDay(res.Date) || isExcludedAnomalyDay(res.Date) {
			return
		}
		actual := truth[d]

		scorePool := func(pool []eventSlot, isNU bool) {
			if isNU && fixedNonUltraEventForDate(res.Date, cfg) != nil {
				return
			}
			var sum float64
			var hits []eventSlot
			for _, s := range pool {
				sum += res.Probabilities[s]
				if actual[s] {
					hits = append(hits, s)
				}
			}
			if len(hits) > 1 || (sum < 1e-6 && len(hits) == 0) {
				return
			}
			probs := make([]float64, len(pool)+1)
			for i, s := range pool {
				probs[i] = res.Probabilities[s]
			}
			probs[len(pool)] = math.Max(0, 1.0-sum)

			target := len(pool)
			if len(hits) == 1 {
				for i, s := range pool {
					if s == hits[0] {
						target = i
						break
					}
				}
			}

			var brierSum float64
			for i, p := range probs {
				y := 0.0
				if i == target {
					y = 1.0
				}
				diff := p - y
				brierSum += diff * diff
			}
			loss := brierSum / 2.0

			pTarget := math.Max(probs[target], 1e-6)
			ll := -math.Log(pTarget)

			type idxProb struct {
				idx int
				p   float64
			}
			ranked := make([]idxProb, len(probs))
			for i, p := range probs {
				ranked[i] = idxProb{idx: i, p: p}
			}
			sort.Slice(ranked, func(i, j int) bool { return ranked[i].p > ranked[j].p })
			top1 := ranked[0].idx == target
			top3 := false
			for i := 0; i < 3 && i < len(ranked); i++ {
				if ranked[i].idx == target {
					top3 = true
					break
				}
			}
			r := row{brier: loss, logLoss: ll, top1: top1, top3: top3}
			if isNU {
				nuRows = append(nuRows, r)
			} else {
				uRows = append(uRows, r)
			}
		}

		scorePool(nonUltraMidweekPool, true)
		scorePool(ultraCadencePool, false)

		if res.Date.UTC().Weekday() == time.Sunday {
			y := 0.0
			if actual[slotCapacityNU] {
				y = 1.0
			}
			p := res.Probabilities[slotCapacityNU]
			diff := p - y
			pClip := math.Min(math.Max(p, 1e-6), 1-1e-6)
			ll := -(y*math.Log(pClip) + (1-y)*math.Log(1-pClip))
			capRows = append(capRows, row{brier: diff * diff, logLoss: ll, top1: (p >= 0.5) == (y == 1.0)})
		}
	}

	if horizonMode == "frozen" {
		// Predict entire [startDay, endDay] from history frozen at startDay-1
		refDate := dayNumberToUTC(startDay - 1)
		horizon := endDay - startDay + 1
		preds := SimulateRange(history, refDate, horizon, cfg)
		for _, res := range preds {
			scoreDay(res)
		}
	} else {
		// Rolling 1-day-ahead walk-forward
		for d := startDay; d <= endDay; d++ {
			refDate := dayNumberToUTC(d - 1)
			preds := SimulateRange(history, refDate, 1, cfg)
			scoreDay(preds[0])
		}
	}

	summarize := func(rows []row) tierMetrics {
		if len(rows) == 0 {
			return tierMetrics{}
		}
		var bSum, llSum float64
		var t1, t3 int
		for _, r := range rows {
			bSum += r.brier
			llSum += r.logLoss
			if r.top1 {
				t1++
			}
			if r.top3 {
				t3++
			}
		}
		n := float64(len(rows))
		return tierMetrics{
			count:   len(rows),
			brier:   100.0 * (1.0 - bSum/n),
			logLoss: llSum / n,
			top1:    100.0 * float64(t1) / n,
			top3:    100.0 * float64(t3) / n,
		}
	}

	allRows := append(append([]row(nil), nuRows...), uRows...)
	return backtestSummary{
		overall:  summarize(allRows),
		nonUltra: summarize(nuRows),
		ultra:    summarize(uRows),
		capacity: summarize(capRows),
	}
}

func TestBacktestEventPredictor(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping backtest in -short mode")
	}
	history := loadRealEventsForBacktest(t)
	latestDay := utcDayNumber(history[len(history)-1].StartTime)
	t.Logf("Loaded %d events, latest date: %s", len(history), dayNumberToUTC(latestDay).Format("2006-01-02"))

	// Use 1500 runs for fast, low-variance backtesting across many configs
	base := BaselinePredictConfig()
	base.SimRuns = 1500

	type variant struct {
		name string
		cfg  PredictConfig
	}

	exp180 := base
	exp180.RecencyHalfLifeDays = 180

	exp365 := base
	exp365.RecencyHalfLifeDays = 365

	withTrans := base
	withTrans.TransitionWeight = 0.20

	higherPrior := base
	higherPrior.GapPriorWeight = 6.0

	combo180 := base
	combo180.RecencyHalfLifeDays = 180
	combo180.TransitionWeight = 0.15

	combo240 := base
	combo240.RecencyHalfLifeDays = 240
	combo240.TransitionWeight = 0.15

	variants := []variant{
		{"Baseline (EggEventLab v0.7)", base},
		{"ExpDecay 180d (daily only)", exp180},
		{"ExpDecay 365d (daily only)", exp365},
		{"MarkovTransition 0.20", withTrans},
		{"Exp180 + Markov 0.15", combo180},
		{"Exp240 + Markov 0.15", combo240},
		{"GapPriorWeight 6.0", higherPrior},
	}

	yrStart := latestDay - 392
	yrEnd := latestDay - 28
	devStart := latestDay - 209
	devEnd := latestDay - 28
	hoStart := latestDay - 27
	hoEnd := latestDay

	frozenVariants := []variant{
		{"Baseline (frozen T-28)", base},
		{"Exp180+M15 (frozen T-28)", combo180},
		{"Exp240+M15 (frozen T-28)", combo240},
	}

	// Run all independent backtest evaluations in parallel, then log in deterministic order.
	yrResults := make([]backtestSummary, len(variants))
	devResults := make([]backtestSummary, len(variants))
	hoResults := make([]backtestSummary, len(variants))
	frozenResults := make([]backtestSummary, len(frozenVariants))
	var b90 backtestSummary

	var wg sync.WaitGroup
	run := func(dst *backtestSummary, startDay, endDay int, mode string, cfg PredictConfig) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			*dst = evaluateBacktest(history, startDay, endDay, mode, cfg)
		}()
	}

	for i, v := range variants {
		run(&yrResults[i], yrStart, yrEnd, "rolling", v.cfg)
		run(&devResults[i], devStart, devEnd, "rolling", v.cfg)
		run(&hoResults[i], hoStart, hoEnd, "rolling", v.cfg)
	}
	run(&b90, latestDay-89, latestDay, "rolling", base)
	for i, v := range frozenVariants {
		run(&frozenResults[i], hoStart, hoEnd, "frozen", v.cfg)
	}
	wg.Wait()

	// 0) Full 1-year rolling benchmark (before held-out 4w)
	t.Logf("\n=== 1-YEAR DEV WALK-FORWARD (%s to %s, 365d) ===",
		dayNumberToUTC(yrStart).Format("2006-01-02"), dayNumberToUTC(yrEnd).Format("2006-01-02"))
	for i, v := range variants {
		s := yrResults[i]
		t.Logf("  %-28s | Overall Brier=%5.2f LL=%.3f T1=%4.1f%% T3=%4.1f%% (n=%d) | NU=%5.2f U=%5.2f Cap=%5.2f",
			v.name, s.overall.brier, s.overall.logLoss, s.overall.top1, s.overall.top3, s.overall.count,
			s.nonUltra.brier, s.ultra.brier, s.capacity.brier)
	}

	// 1) 90-day rolling benchmark (matches Egg Event Lab's public 90d window)
	t.Logf("\n=== BASELINE 90-DAY ROLLING (%s to %s) ===",
		dayNumberToUTC(latestDay-89).Format("2006-01-02"), dayNumberToUTC(latestDay).Format("2006-01-02"))
	t.Logf("  Overall:  Brier=%.2f  LogLoss=%.3f  Top1=%.1f%%  Top3=%.1f%%  (n=%d)",
		b90.overall.brier, b90.overall.logLoss, b90.overall.top1, b90.overall.top3, b90.overall.count)
	t.Logf("  NonUltra: Brier=%.2f  LogLoss=%.3f  Top1=%.1f%%  Top3=%.1f%%  (n=%d)",
		b90.nonUltra.brier, b90.nonUltra.logLoss, b90.nonUltra.top1, b90.nonUltra.top3, b90.nonUltra.count)
	t.Logf("  Ultra:    Brier=%.2f  LogLoss=%.3f  Top1=%.1f%%  Top3=%.1f%%  (n=%d)",
		b90.ultra.brier, b90.ultra.logLoss, b90.ultra.top1, b90.ultra.top3, b90.ultra.count)
	t.Logf("  CapNU:    Brier=%.2f  LogLoss=%.3f  (n=%d)",
		b90.capacity.brier, b90.capacity.logLoss, b90.capacity.count)

	// 2) Development window: days [latest-209 .. latest-28] (182 days before the last 4 weeks)
	t.Logf("\n=== DEV WALK-FORWARD (%s to %s, 182d) ===",
		dayNumberToUTC(devStart).Format("2006-01-02"), dayNumberToUTC(devEnd).Format("2006-01-02"))
	for i, v := range variants {
		s := devResults[i]
		t.Logf("  %-28s | Overall Brier=%5.2f LL=%.3f T1=%4.1f%% T3=%4.1f%% (n=%d) | NU=%5.2f U=%5.2f Cap=%5.2f",
			v.name, s.overall.brier, s.overall.logLoss, s.overall.top1, s.overall.top3, s.overall.count,
			s.nonUltra.brier, s.ultra.brier, s.capacity.brier)
	}

	// 3) Held-out last 4 weeks: both rolling 1-day-ahead AND frozen 28-day-ahead from T-28
	t.Logf("\n=== HELD-OUT LAST 4 WEEKS (%s to %s) - ROLLING 1-DAY ===",
		dayNumberToUTC(hoStart).Format("2006-01-02"), dayNumberToUTC(hoEnd).Format("2006-01-02"))
	for i, v := range variants {
		s := hoResults[i]
		t.Logf("  %-28s | Overall Brier=%5.2f LL=%.3f T1=%4.1f%% T3=%4.1f%% (n=%d) | NU=%5.2f U=%5.2f Cap=%5.2f",
			v.name, s.overall.brier, s.overall.logLoss, s.overall.top1, s.overall.top3, s.overall.count,
			s.nonUltra.brier, s.ultra.brier, s.capacity.brier)
	}

	t.Logf("\n=== HELD-OUT LAST 4 WEEKS (%s to %s) - FROZEN AT T-28 ===",
		dayNumberToUTC(hoStart).Format("2006-01-02"), dayNumberToUTC(hoEnd).Format("2006-01-02"))
	for i, v := range frozenVariants {
		sFrozen := frozenResults[i]
		t.Logf("  %-28s | Overall Brier=%5.2f LL=%.3f T1=%4.1f%% T3=%4.1f%% (n=%d) | NU=%5.2f U=%5.2f Cap=%5.2f",
			v.name, sFrozen.overall.brier, sFrozen.overall.logLoss, sFrozen.overall.top1, sFrozen.overall.top3, sFrozen.overall.count,
			sFrozen.nonUltra.brier, sFrozen.ultra.brier, sFrozen.capacity.brier)
	}
}
