package watch

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
)

var holidayYearPattern = regexp.MustCompile(`^(.+?)\s+(\d{2}|\d{4})$`)

type holidayResolver struct {
	name string
	date func(year int) time.Time
}

var holidayLookup = func() map[string]holidayResolver {
	fixed := func(name string, month time.Month, day int) holidayResolver {
		return holidayResolver{
			name: name,
			date: func(year int) time.Time {
				return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
			},
		}
	}

	m := make(map[string]holidayResolver)
	register := func(r holidayResolver, aliases ...string) {
		for _, alias := range aliases {
			m[normalizeHolidayKey(alias)] = r
		}
	}

	register(fixed("Egg Day", time.July, 14), "egg day", "eggday")
	register(fixed("New Year's Day", time.January, 1), "new years day", "new year day", "new years", "new year", "nyd")
	register(fixed("New Year's Eve", time.December, 31), "new years eve", "new year eve", "nye")
	register(fixed("Valentine's Day", time.February, 14), "valentines day", "valentine day", "valentines", "valentine")
	register(fixed("Pi Day", time.March, 14), "pi day")
	register(fixed("St. Patrick's Day", time.March, 17), "st patricks day", "saint patricks day", "st patrick day", "st patricks", "patricks day")
	register(fixed("April Fools' Day", time.April, 1), "april fools day", "april fool day", "april fools", "april fool")
	register(fixed("Earth Day", time.April, 22), "earth day")
	register(fixed("Juneteenth", time.June, 19), "juneteenth")
	register(fixed("Independence Day", time.July, 4), "independence day", "4th of july", "fourth of july", "july 4th", "july 4")
	register(fixed("Halloween", time.October, 31), "halloween")
	register(fixed("Veterans Day", time.November, 11), "veterans day", "veteran day")
	register(fixed("Christmas Eve", time.December, 24), "christmas eve", "xmas eve")
	register(fixed("Christmas", time.December, 25), "christmas", "christmas day", "xmas", "xmas day")
	register(fixed("Boxing Day", time.December, 26), "boxing day")

	register(holidayResolver{name: "MLK Day", date: func(y int) time.Time { return nthWeekdayOfMonth(y, time.January, time.Monday, 3) }},
		"mlk day", "mlk", "martin luther king day", "martin luther king jr day")
	register(holidayResolver{name: "Presidents' Day", date: func(y int) time.Time { return nthWeekdayOfMonth(y, time.February, time.Monday, 3) }},
		"presidents day", "president day")
	register(holidayResolver{name: "Easter", date: easterSundayUTC},
		"easter", "easter sunday")
	register(holidayResolver{name: "Good Friday", date: func(y int) time.Time { return easterSundayUTC(y).AddDate(0, 0, -2) }},
		"good friday")
	register(holidayResolver{name: "Mother's Day", date: func(y int) time.Time { return nthWeekdayOfMonth(y, time.May, time.Sunday, 2) }},
		"mothers day", "mother day")
	register(holidayResolver{name: "Memorial Day", date: func(y int) time.Time { return lastWeekdayOfMonth(y, time.May, time.Monday) }},
		"memorial day")
	register(holidayResolver{name: "Father's Day", date: func(y int) time.Time { return nthWeekdayOfMonth(y, time.June, time.Sunday, 3) }},
		"fathers day", "father day")
	register(holidayResolver{name: "Labor Day", date: func(y int) time.Time { return nthWeekdayOfMonth(y, time.September, time.Monday, 1) }},
		"labor day", "labour day")
	register(holidayResolver{name: "Indigenous Peoples' Day", date: func(y int) time.Time { return nthWeekdayOfMonth(y, time.October, time.Monday, 2) }},
		"columbus day", "indigenous peoples day", "indigenous people day")
	register(holidayResolver{name: "Canadian Thanksgiving", date: func(y int) time.Time { return nthWeekdayOfMonth(y, time.October, time.Monday, 2) }},
		"canadian thanksgiving", "thanksgiving canada")
	register(holidayResolver{name: "Thanksgiving", date: thanksgivingUTC},
		"thanksgiving", "thanksgiving day")
	register(holidayResolver{name: "Black Friday", date: func(y int) time.Time { return thanksgivingUTC(y).AddDate(0, 0, 1) }},
		"black friday")
	register(holidayResolver{name: "Cyber Monday", date: func(y int) time.Time { return thanksgivingUTC(y).AddDate(0, 0, 4) }},
		"cyber monday")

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
	resolver, ok := holidayLookup[key]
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

	d := resolver.date(year)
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
