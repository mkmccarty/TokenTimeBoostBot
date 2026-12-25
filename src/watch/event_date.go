package watch

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

var holidayYearPattern = regexp.MustCompile(`^(.+?)\s+(\d{2}|\d{4})$`)

type holidayResolver struct {
	name string
	date func(year int) (time.Time, bool)
}

var holidayLookup = func() map[string]holidayResolver {
	fixed := func(name string, month time.Month, day int) holidayResolver {
		return holidayResolver{
			name: name,
			date: func(year int) (time.Time, bool) {
				return time.Date(year, month, day, 0, 0, 0, 0, time.UTC), true
			},
		}
	}
	floating := func(name string, fn func(year int) time.Time) holidayResolver {
		return holidayResolver{
			name: name,
			date: func(year int) (time.Time, bool) {
				return fn(year), true
			},
		}
	}
	fromTable := func(name string, dates map[int][2]int, dayOffset int) holidayResolver {
		return holidayResolver{
			name: name,
			date: func(year int) (time.Time, bool) {
				md, ok := dates[year]
				if !ok {
					return time.Time{}, false
				}
				return time.Date(year, time.Month(md[0]), md[1], 0, 0, 0, 0, time.UTC).AddDate(0, 0, dayOffset), true
			},
		}
	}

	lunarNewYearDates := map[int][2]int{
		2020: {1, 25}, 2021: {2, 12}, 2022: {2, 1}, 2023: {1, 22},
		2024: {2, 10}, 2025: {1, 29}, 2026: {2, 17}, 2027: {2, 6},
	}
	qingmingDates := map[int][2]int{
		2020: {4, 4}, 2021: {4, 4}, 2022: {4, 5}, 2023: {4, 5},
		2024: {4, 4}, 2025: {4, 4}, 2026: {4, 5}, 2027: {4, 5},
	}
	dragonBoatDates := map[int][2]int{
		2020: {6, 25}, 2021: {6, 14}, 2022: {6, 3}, 2023: {6, 22},
		2024: {6, 10}, 2025: {5, 31}, 2026: {6, 19}, 2027: {6, 9},
	}
	midAutumnDates := map[int][2]int{
		2020: {10, 1}, 2021: {9, 21}, 2022: {9, 10}, 2023: {9, 29},
		2024: {9, 17}, 2025: {10, 6}, 2026: {9, 25}, 2027: {9, 15},
	}
	diwaliDates := map[int][2]int{
		2020: {11, 14}, 2021: {11, 4}, 2022: {10, 24}, 2023: {11, 12},
		2024: {11, 1}, 2025: {10, 21}, 2026: {11, 8}, 2027: {10, 29},
	}
	eidAlFitrDates := map[int][2]int{
		2020: {5, 24}, 2021: {5, 13}, 2022: {5, 2}, 2023: {4, 21},
		2024: {4, 10}, 2025: {3, 30}, 2026: {3, 20}, 2027: {3, 10},
	}

	m := make(map[string]holidayResolver)
	register := func(r holidayResolver, aliases ...string) {
		for _, alias := range aliases {
			m[normalizeHolidayKey(alias)] = r
		}
	}

	// Egg, Inc. & fixed-date holidays
	register(fixed("Egg Day", time.July, 14), "egg day", "eggday")
	register(fixed("New Year's Day", time.January, 1), "new years day", "new year day", "new years", "new year", "nyd")
	register(fixed("New Year's Eve", time.December, 31), "new years eve", "new year eve", "nye")
	register(fixed("Australia Day", time.January, 26), "australia day")
	register(fixed("Valentine's Day", time.February, 14), "valentines day", "valentine day", "valentines", "valentine")
	register(fixed("Peace Memorial Day", time.February, 28), "peace memorial day", "228", "228 day")
	register(fixed("Pi Day", time.March, 14), "pi day")
	register(fixed("St. Patrick's Day", time.March, 17), "st patricks day", "saint patricks day", "st patrick day", "st patricks", "patricks day")
	register(fixed("April Fools' Day", time.April, 1), "april fools day", "april fool day", "april fools", "april fool")
	register(fixed("Earth Day", time.April, 22), "earth day")
	register(fixed("ANZAC Day", time.April, 25), "anzac day", "anzac")
	register(fixed("May Day", time.May, 1), "may day", "international workers day", "workers day")
	register(fixed("Juneteenth", time.June, 19), "juneteenth")
	register(fixed("Canada Day", time.July, 1), "canada day")
	register(fixed("Independence Day", time.July, 4), "independence day", "4th of july", "fourth of july", "july 4th", "july 4")
	register(fixed("Bastille Day", time.July, 14), "bastille day")
	register(fixed("China National Day", time.October, 1), "china national day", "national day china", "golden week")
	register(fixed("Taiwan National Day", time.October, 10), "taiwan national day", "double ten day", "double ten", "double 10 day", "double 10")
	register(fixed("Halloween", time.October, 31), "halloween")
	register(fixed("Guy Fawkes Night", time.November, 5), "guy fawkes", "guy fawkes night", "guy fawkes day", "bonfire night")
	register(fixed("Remembrance Day", time.November, 11), "remembrance day", "armistice day")
	register(fixed("Singles' Day", time.November, 11), "singles day", "double 11", "11 11")
	register(fixed("Veterans Day", time.November, 11), "veterans day", "veteran day")
	register(fixed("Christmas Eve", time.December, 24), "christmas eve", "xmas eve")
	register(fixed("Christmas", time.December, 25), "christmas", "christmas day", "xmas", "xmas day")
	register(fixed("Boxing Day", time.December, 26), "boxing day")

	// Floating holidays
	register(floating("MLK Day", func(y int) time.Time { return nthWeekdayOfMonth(y, time.January, time.Monday, 3) }),
		"mlk day", "mlk", "martin luther king day", "martin luther king jr day")
	register(floating("Presidents' Day", func(y int) time.Time { return nthWeekdayOfMonth(y, time.February, time.Monday, 3) }),
		"presidents day", "president day")
	register(floating("Easter", easterSundayUTC),
		"easter", "easter sunday")
	register(floating("Good Friday", func(y int) time.Time { return easterSundayUTC(y).AddDate(0, 0, -2) }),
		"good friday")
	register(floating("Mother's Day", func(y int) time.Time { return nthWeekdayOfMonth(y, time.May, time.Sunday, 2) }),
		"mothers day", "mother day")
	register(floating("Memorial Day", func(y int) time.Time { return lastWeekdayOfMonth(y, time.May, time.Monday) }),
		"memorial day")
	register(floating("Father's Day", func(y int) time.Time { return nthWeekdayOfMonth(y, time.June, time.Sunday, 3) }),
		"fathers day", "father day")
	register(floating("Labor Day", func(y int) time.Time { return nthWeekdayOfMonth(y, time.September, time.Monday, 1) }),
		"labor day", "labour day")
	register(floating("Indigenous Peoples' Day", func(y int) time.Time { return nthWeekdayOfMonth(y, time.October, time.Monday, 2) }),
		"columbus day", "indigenous peoples day", "indigenous people day")
	register(floating("Canadian Thanksgiving", func(y int) time.Time { return nthWeekdayOfMonth(y, time.October, time.Monday, 2) }),
		"canadian thanksgiving", "thanksgiving canada")
	register(floating("Thanksgiving", thanksgivingUTC),
		"thanksgiving", "thanksgiving day")
	register(floating("Black Friday", func(y int) time.Time { return thanksgivingUTC(y).AddDate(0, 0, 1) }),
		"black friday")
	register(floating("Cyber Monday", func(y int) time.Time { return thanksgivingUTC(y).AddDate(0, 0, 4) }),
		"cyber monday")

	// Lunar / lunisolar holidays (2020-2027 lookup tables)
	register(fromTable("Lunar New Year's Eve", lunarNewYearDates, -1),
		"lunar new years eve", "chinese new years eve", "cny eve", "lny eve")
	register(fromTable("Lunar New Year", lunarNewYearDates, 0),
		"lunar new year", "chinese new year", "spring festival", "cny", "lny", "chunjie")
	register(fromTable("Lantern Festival", lunarNewYearDates, 14),
		"lantern festival", "yuanxiao")
	register(fromTable("Qingming Festival", qingmingDates, 0),
		"qingming", "qingming festival", "tomb sweeping day", "tomb sweeping")
	register(fromTable("Dragon Boat Festival", dragonBoatDates, 0),
		"dragon boat festival", "dragon boat", "duanwu")
	register(fromTable("Mid-Autumn Festival", midAutumnDates, 0),
		"mid autumn festival", "mid autumn", "moon festival", "mooncake festival", "zhongqiu")
	register(fromTable("Diwali", diwaliDates, 0),
		"diwali", "deepavali")
	register(fromTable("Eid al-Fitr", eidAlFitrDates, 0),
		"eid al fitr", "eid", "eid ul fitr")

	// Japan
	register(floating("Coming of Age Day", func(y int) time.Time { return nthWeekdayOfMonth(y, time.January, time.Monday, 2) }),
		"coming of age day", "seijin no hi")
	register(fixed("Japan Foundation Day", time.February, 11), "japan foundation day", "national foundation day")
	register(fixed("Showa Day", time.April, 29), "showa day")
	register(fixed("Constitution Memorial Day", time.May, 3), "japan constitution day", "constitution memorial day")
	register(fixed("Greenery Day", time.May, 4), "greenery day", "midori no hi")
	register(fixed("Children's Day", time.May, 5), "childrens day", "kodomo no hi")
	register(floating("Respect for the Aged Day", func(y int) time.Time { return nthWeekdayOfMonth(y, time.September, time.Monday, 3) }),
		"respect for the aged day", "keiro no hi")
	register(fixed("Culture Day", time.November, 3), "culture day", "bunka no hi")
	register(fixed("Labor Thanksgiving Day", time.November, 23), "labor thanksgiving day", "kinro kansha no hi")

	// Korea
	register(fromTable("Seollal", lunarNewYearDates, 0), "seollal", "korean new year")
	register(fixed("Independence Movement Day", time.March, 1), "samiljeol", "independence movement day", "march 1st")
	register(fixed("Korea Liberation Day", time.August, 15), "gwangbokjeol", "korea liberation day")
	register(fromTable("Chuseok", midAutumnDates, 0), "chuseok", "korean thanksgiving")
	register(fixed("Korea Foundation Day", time.October, 3), "gaecheonjeol", "korea foundation day")
	register(fixed("Hangeul Day", time.October, 9), "hangeul day", "hangul day")

	// Germany
	register(fixed("Epiphany", time.January, 6), "epiphany", "three kings day")
	register(floating("Ascension Day", func(y int) time.Time { return easterSundayUTC(y).AddDate(0, 0, 39) }),
		"ascension day", "christi himmelfahrt")
	register(floating("Whit Monday", func(y int) time.Time { return easterSundayUTC(y).AddDate(0, 0, 50) }),
		"whit monday", "pentecost monday", "pfingstmontag")
	register(fixed("German Unity Day", time.October, 3), "german unity day", "tag der deutschen einheit")
	register(fixed("Reformation Day", time.October, 31), "reformation day", "reformationstag")
	register(fixed("All Saints' Day", time.November, 1), "all saints day", "allerheiligen")

	// Poland
	register(fixed("Poland Constitution Day", time.May, 3), "poland constitution day", "may 3 constitution day")
	register(floating("Corpus Christi", func(y int) time.Time { return easterSundayUTC(y).AddDate(0, 0, 60) }),
		"corpus christi", "boze cialo")
	register(fixed("Assumption Day", time.August, 15), "assumption day", "polish armed forces day")
	register(fixed("All Souls' Day", time.November, 2), "all souls day", "zaduszki")
	register(fixed("Poland Independence Day", time.November, 11), "poland independence day", "polish independence day")
	register(fixed("St. Nicholas Day", time.December, 6), "st nicholas day", "mikolajki")

	// Ireland
	register(fixed("St. Brigid's Day", time.February, 1), "st brigids day", "saint brigids day", "imbolc")
	register(fixed("Bloomsday", time.June, 16), "bloomsday")
	register(fixed("St. Stephen's Day", time.December, 26), "st stephens day", "saint stephens day")

	// UK
	register(fixed("Burns Night", time.January, 25), "burns night")
	register(fixed("St. David's Day", time.March, 1), "st davids day", "saint davids day")
	register(fixed("St. George's Day", time.April, 23), "st georges day", "saint georges day")
	register(floating("Early May Bank Holiday", func(y int) time.Time { return nthWeekdayOfMonth(y, time.May, time.Monday, 1) }),
		"early may bank holiday", "may bank holiday")
	register(floating("Spring Bank Holiday", func(y int) time.Time { return lastWeekdayOfMonth(y, time.May, time.Monday) }),
		"spring bank holiday", "late may bank holiday")
	register(floating("Summer Bank Holiday", func(y int) time.Time { return lastWeekdayOfMonth(y, time.August, time.Monday) }),
		"summer bank holiday", "august bank holiday")
	register(fixed("St. Andrew's Day", time.November, 30), "st andrews day", "saint andrews day")

	return m
}()

func normalizeHolidayKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, "'", "")
	s = strings.ReplaceAll(s, "\u2019", "")
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, "-", " ")
	return strings.Join(strings.Fields(s), " ")
}

func lookupHoliday(key string) (holidayResolver, bool) {
	if r, ok := holidayLookup[key]; ok {
		return r, true
	}

	// Fallback: unique substring match, trying with trailing "day"/"night" stripped if needed.
	candidates := []string{key}
	for _, suffix := range []string{" day", " night"} {
		if trimmed := strings.TrimSpace(strings.TrimSuffix(key, suffix)); trimmed != "" && trimmed != key {
			candidates = append(candidates, trimmed)
		}
	}

	for _, needle := range candidates {
		if len(needle) < 3 {
			continue
		}
		var match holidayResolver
		matchedNames := make(map[string]bool)
		for alias, r := range holidayLookup {
			if strings.Contains(alias, needle) {
				if !matchedNames[r.name] {
					matchedNames[r.name] = true
					match = r
				}
			}
		}
		if len(matchedNames) == 1 {
			return match, true
		}
	}

	return holidayResolver{}, false
}

func formatSupportedHolidaysHelp() string {
	seen := make(map[string]bool)
	names := make([]string, 0, len(holidayLookup))
	for _, r := range holidayLookup {
		if !seen[r.name] {
			seen[r.name] = true
			names = append(names, r.name)
		}
	}
	sort.Strings(names)

	var sb strings.Builder
	sb.WriteString("**`/event history`** (`2020-01-01` to `+400d`)\n")
	sb.WriteString("- `YYYY-MM-DD`, holiday + year (lunar `2020–2027`), `next 7 days`, `next wed`, or `help:true`.\n")
	sb.WriteString("- **Forecasts:** Adapted from [Egg Event Lab](<" + eggEventLabURL + ">) ([src](<https://github.com/BroadSword13/Egg-Event-Prediction>)), using BoostBot's local history (9:00 AM PT, 3k simulated runs).\n")
	sb.WriteString("- **Diffs vs. v0.7:** 180d exp. recency decay on daily pools (not step bands), 15% Markov transition blend, and live `ei-events.json`.\n\n")
	sb.WriteString("**Supported Holidays:**\n")
	sb.WriteString(strings.Join(names, ", "))
	return sb.String()
}

func parseEventHistoryDate(input string) (time.Time, string, error) {
	trimmed := strings.Join(strings.Fields(strings.TrimSpace(input)), " ")
	if trimmed == "" {
		return time.Time{}, "", fmt.Errorf("empty date")
	}

	if d, err := time.Parse("2006-01-02", trimmed); err == nil {
		utcDate := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
		return utcDate, utcDate.Format("2006-01-02"), nil
	}

	matches := holidayYearPattern.FindStringSubmatch(trimmed)
	if len(matches) != 3 {
		return time.Time{}, "", fmt.Errorf("unrecognized date format")
	}

	key := normalizeHolidayKey(matches[1])
	resolver, ok := lookupHoliday(key)
	if !ok {
		return time.Time{}, "", fmt.Errorf("unknown holiday %q", matches[1])
	}

	year, err := strconv.Atoi(matches[2])
	if err != nil {
		return time.Time{}, "", fmt.Errorf("invalid year %q", matches[2])
	}
	if len(matches[2]) == 2 {
		year += 2000
	}

	d, ok := resolver.date(year)
	if !ok {
		return time.Time{}, "", fmt.Errorf("year %d out of supported range for %s", year, resolver.name)
	}
	label := fmt.Sprintf("%s %d (%s)", resolver.name, year, d.Format("2006-01-02"))
	return d, label, nil
}

func collectHistoryEventsForDate(targetDate time.Time, includeUltra bool) []ei.EggEvent {
	targetKey := targetDate.UTC().Format("2006-01-02")

	ei.EventMutex.Lock()
	snapshot := make([]ei.EggEvent, len(ei.EventHistory))
	copy(snapshot, ei.EventHistory)
	ei.EventMutex.Unlock()

	var matches []ei.EggEvent
	for _, ev := range snapshot {
		if ev.StartTime.UTC().Format("2006-01-02") == targetKey {
			matches = append(matches, ev)
		}
	}

	return filterAndSortEvents(matches, includeUltra)
}

func nthWeekdayOfMonth(year int, month time.Month, weekday time.Weekday, n int) time.Time {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(weekday) - int(first.Weekday()) + 7) % 7
	day := 1 + offset + (n-1)*7
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func lastWeekdayOfMonth(year int, month time.Month, weekday time.Weekday) time.Time {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)
	offset := (int(last.Weekday()) - int(weekday) + 7) % 7
	return time.Date(year, month, last.Day()-offset, 0, 0, 0, 0, time.UTC)
}

func thanksgivingUTC(year int) time.Time {
	return nthWeekdayOfMonth(year, time.November, time.Thursday, 4)
}

// easterSundayUTC computes Easter Sunday in the Gregorian calendar (Anonymous Gregorian algorithm).
func easterSundayUTC(year int) time.Time {
	a := year % 19
	b := year / 100
	c := year % 100
	d := b / 4
	e := b % 4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i := c / 4
	k := c % 4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := ((h + l - 7*m + 114) % 31) + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}
