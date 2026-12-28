package ei

import (
	jsonv2 "encoding/json/v2"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strings"
	sync "sync"
	"time"
)

var currentGGEvent = 1.0
var currentUltraGGEvent = 1.0
var currentEventEndsGG time.Time
var currentEarningsEvent = 1.0
var currentEarningsEventUltra = 1.0

var currentResearchDiscountEvent = 1.0

//var currentResearchDiscountEventUltra = 1.0

// GetGenerousGiftEvent will return the current Generous Gift event multiplier
func GetGenerousGiftEvent() (float64, float64, time.Time) {
	return currentGGEvent, currentUltraGGEvent, currentEventEndsGG
}

// SetGenerousGiftEvent will return the current Generous Gift event multiplier
func SetGenerousGiftEvent(gg float64, ugg float64, endtime time.Time) {
	currentGGEvent = gg
	currentUltraGGEvent = ugg
	currentEventEndsGG = endtime
}

// SetEarningsEvent will set the current earnings event multipliers
func SetEarningsEvent(earnings float64, ultraEarnings float64) {
	currentEarningsEvent = earnings
	currentEarningsEventUltra = ultraEarnings
}

// SetResearchDiscountEvent will set the current research discount event multipliers
func SetResearchDiscountEvent(discount float64) {
	currentResearchDiscountEvent = discount
	//currentResearchDiscountEventUltra = ultraDiscount
}

// EventMutex protects access to EggIncEvents and LastEvent
var EventMutex sync.Mutex

// EggIncEvents holds a list of all Events, newest is last
var EggIncEvents []EggEvent

// LastMissionEvent holds the most recent mission event
var LastMissionEvent []EggEvent

// LastEvent holds the most recent event of each type
var LastEvent []EggEvent

// EventHistory holds all known historical and current events, sorted oldest first
var EventHistory []EggEvent

var legacyEventHistory []EggEvent

// AllEventMap holds all events by type
var AllEventMap map[string]EggEvent

func init() {
	AllEventMap = make(map[string]EggEvent)
}

// LoadEventData will load event data from a file
func LoadEventData(filename string) {

	var EggIncEventsLoaded []EggEvent
	file, err := os.Open(filename)
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			// Handle the error appropriately, e.g., logging or taking corrective actions
			log.Printf("Failed to close: %v", err)
		}
	}()
	err = jsonv2.UnmarshalRead(file, &EggIncEventsLoaded)
	if err != nil {
		log.Print(err)
		return
	}

	// allEventMap is a map of event types
	allEventMap := make(map[string]EggEvent)
	var currentEggIncEvents []EggEvent
	history := make([]EggEvent, 0, len(EggIncEventsLoaded))

	for _, e := range EggIncEventsLoaded {
		endTimestampRaw := int64(math.Round(e.EndTimestamp))
		e.EndTime = time.Unix(endTimestampRaw, 0)

		StartTimestampRaw := int64(math.Round(e.StartTimestamp))
		e.StartTime = time.Unix(StartTimestampRaw, 0)

		history = append(history, e)

		if e.StartTime.Before(time.Now().UTC()) && e.EndTime.After(time.Now().UTC()) {
			currentEggIncEvents = append(currentEggIncEvents, e)
			//continue
		}

		name := e.EventType
		if e.Ultra {
			name += "-ultra"
		}
		allEventMap[name] = e

	}
	sort.Slice(history, func(i, j int) bool {
		return history[i].StartTime.Before(history[j].StartTime)
	})
	EventMutex.Lock()
	EventHistory = mergeEventHistoryLocked(history, legacyEventHistory)
	EventMutex.Unlock()
	SortAndSwapEvents(allEventMap, currentEggIncEvents)
}

// LoadLegacyEventData loads pre-2021/legacy event history from legacy_events.json
// and merges it into EventHistory without duplicating events already present.
func LoadLegacyEventData(filename string) {
	var loaded []EggEvent
	file, err := os.Open(filename)
	if err != nil {
		log.Printf("Failed to open legacy event data %s: %v", filename, err)
		return
	}
	defer func() {
		if err := file.Close(); err != nil {
			log.Printf("Failed to close: %v", err)
		}
	}()
	if err := jsonv2.UnmarshalRead(file, &loaded); err != nil {
		log.Printf("Failed to parse legacy event data %s: %v", filename, err)
		return
	}

	legacy := make([]EggEvent, 0, len(loaded))
	for _, e := range loaded {
		endTimestampRaw := int64(math.Round(e.EndTimestamp))
		startTimestampRaw := int64(math.Round(e.StartTimestamp))
		e.EndTime = time.Unix(endTimestampRaw, 0)
		e.StartTime = time.Unix(startTimestampRaw, 0)
		if e.ID == "" {
			e.ID = fmt.Sprintf("legacy-%s-%d", e.EventType, startTimestampRaw)
		}
		legacy = append(legacy, e)
	}

	EventMutex.Lock()
	legacyEventHistory = legacy
	EventHistory = mergeEventHistoryLocked(EventHistory, legacyEventHistory)
	EventMutex.Unlock()
}

func eventHistoryDayKey(ev EggEvent) string {
	return fmt.Sprintf("%s|%t|%s", ev.EventType, ev.Ultra, ev.StartTime.UTC().Format("2006-01-02"))
}

// mergeEventHistoryLocked merges primary and legacy events, keeping primary entries
// when both sources cover the same event type/ultra flag on the same UTC start date.
// Deduplicating by day key rather than ID is necessary because Egg, Inc. reuses IDs
// (e.g. "event-11-5") across years.
func mergeEventHistoryLocked(primary, legacy []EggEvent) []EggEvent {
	seenKey := make(map[string]bool, len(primary)+len(legacy))
	merged := make([]EggEvent, 0, len(primary)+len(legacy))

	for _, ev := range primary {
		key := eventHistoryDayKey(ev)
		if seenKey[key] {
			continue
		}
		seenKey[key] = true
		merged = append(merged, ev)
	}
	for _, ev := range legacy {
		key := eventHistoryDayKey(ev)
		if seenKey[key] {
			continue
		}
		seenKey[key] = true
		merged = append(merged, ev)
	}

	sort.Slice(merged, func(i, j int) bool {
		return merged[i].StartTime.Before(merged[j].StartTime)
	})
	return merged
}

// SortAndSwapEvents will sort and swap in the new event data
func SortAndSwapEvents(allEventMap map[string]EggEvent, currentEggIncEvents []EggEvent) {
	// Sort missionEventMap by StartTime, oldest first into LastMissionEvent
	var missionEvent []EggEvent

	// Spin through all events in the map and extract mission and all events for sorting
	var allEvent []EggEvent
	for _, event := range allEventMap {
		allEvent = append(allEvent, event)

		if strings.HasPrefix(event.EventType, "mission-") {
			missionEvent = append(missionEvent, event)
		}
	}

	sort.Slice(missionEvent, func(i, j int) bool {
		return missionEvent[i].StartTime.Before(missionEvent[j].StartTime)
	})

	sort.Slice(allEvent, func(i, j int) bool {
		return allEvent[i].StartTime.Before(allEvent[j].StartTime)
	})

	// Swap in our new data
	EventMutex.Lock()
	EggIncEvents = currentEggIncEvents
	LastMissionEvent = missionEvent
	LastEvent = allEvent
	AllEventMap = allEventMap
	EventMutex.Unlock()
}

// AddEventHistory appends any events not already present (by type, ultra flag,
// and UTC start date) to EventHistory.
func AddEventHistory(events []EggEvent) {
	if len(events) == 0 {
		return
	}
	EventMutex.Lock()
	defer EventMutex.Unlock()

	seen := make(map[string]bool, len(EventHistory))
	for _, ev := range EventHistory {
		seen[eventHistoryDayKey(ev)] = true
	}
	added := false
	for _, ev := range events {
		key := eventHistoryDayKey(ev)
		if seen[key] {
			continue
		}
		seen[key] = true
		EventHistory = append(EventHistory, ev)
		added = true
	}
	if added {
		sort.Slice(EventHistory, func(i, j int) bool {
			return EventHistory[i].StartTime.Before(EventHistory[j].StartTime)
		})
	}
}

// FindGiftEvent returns gift-boost events that occur during the specified time
func FindGiftEvent(eventTime time.Time) EggEvent {
	var event EggEvent
	EventMutex.Lock()
	defer EventMutex.Unlock()
	for _, e := range AllEventMap {
		if e.EventType == "gift-boost" && e.StartTime.Before(eventTime) && e.EndTime.After(eventTime) {
			return e
		}
	}
	return event
}

// FindGiftEventOnDate returns a gift-boost event from EventHistory that started
// on the same UTC calendar day as targetDate. If both a normal and an ultra
// gift-boost event started on that date, the normal event is preferred.
func FindGiftEventOnDate(targetDate time.Time) EggEvent {
	if targetDate.IsZero() {
		return EggEvent{}
	}
	targetKey := targetDate.UTC().Format("2006-01-02")
	EventMutex.Lock()
	defer EventMutex.Unlock()
	var found EggEvent
	for _, e := range EventHistory {
		if e.EventType != "gift-boost" {
			continue
		}
		if e.StartTime.UTC().Format("2006-01-02") != targetKey {
			continue
		}
		if !e.Ultra {
			return e
		}
		found = e
	}
	return found
}

// FindFasterMissionEvent returns faster-missions events that occur during the specified time
func FindFasterMissionEvent(eventTime time.Time) EggEvent {
	var event EggEvent
	EventMutex.Lock()
	defer EventMutex.Unlock()
	for _, e := range AllEventMap {
		if e.EventType == "mission-duration" && e.StartTime.Before(eventTime) && e.EndTime.After(eventTime) {
			return e
		}
	}
	return event
}
