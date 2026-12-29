package boost

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

func TestMain(m *testing.M) {
	ContractsMutex.Lock()
	Contracts = make(map[string]*Contract)
	ContractsMutex.Unlock()
	os.Exit(m.Run())
}

func TestGetEggStandardTime(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("Failed to load America/Los_Angeles location: %v", err)
	}

	tests := []struct {
		name     string
		input    time.Time
		expected time.Time
	}{
		{
			name:     "Day before Spring Forward (PST)",
			input:    time.Date(2024, 3, 9, 12, 0, 0, 0, time.UTC),
			expected: time.Date(2024, 3, 9, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day of Spring Forward (PDT)",
			input:    time.Date(2024, 3, 10, 12, 0, 0, 0, time.UTC),
			expected: time.Date(2024, 3, 10, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day after Spring Forward (PDT)",
			input:    time.Date(2024, 3, 11, 12, 0, 0, 0, time.UTC),
			expected: time.Date(2024, 3, 11, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day before Fall Back (PDT)",
			input:    time.Date(2024, 11, 2, 12, 0, 0, 0, time.UTC),
			expected: time.Date(2024, 11, 2, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day of Fall Back (PST)",
			input:    time.Date(2024, 11, 3, 12, 0, 0, 0, time.UTC),
			expected: time.Date(2024, 11, 3, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day after Fall Back (PST)",
			input:    time.Date(2024, 11, 4, 12, 0, 0, 0, time.UTC),
			expected: time.Date(2024, 11, 4, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day before Spring Forward (9 AM PST)",
			input:    time.Date(2024, 3, 9, 9, 0, 0, 0, loc),
			expected: time.Date(2024, 3, 9, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day of Spring Forward (9 AM PDT)",
			input:    time.Date(2024, 3, 10, 9, 0, 0, 0, loc),
			expected: time.Date(2024, 3, 10, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day after Spring Forward (9 AM PDT)",
			input:    time.Date(2024, 3, 11, 9, 0, 0, 0, loc),
			expected: time.Date(2024, 3, 11, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day before Fall Back (9 AM PDT)",
			input:    time.Date(2024, 11, 2, 9, 0, 0, 0, loc),
			expected: time.Date(2024, 11, 2, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day of Fall Back (9 AM PST)",
			input:    time.Date(2024, 11, 3, 9, 0, 0, 0, loc),
			expected: time.Date(2024, 11, 3, 9, 0, 0, 0, loc),
		},
		{
			name:     "Day after Fall Back (9 AM PST)",
			input:    time.Date(2024, 11, 4, 9, 0, 0, 0, loc),
			expected: time.Date(2024, 11, 4, 9, 0, 0, 0, loc),
		},
		{
			name:     "Input from different timezone (Asia/Tokyo)",
			input:    time.Date(2024, 6, 15, 23, 0, 0, 0, time.FixedZone("JST", 9*3600)),
			expected: time.Date(2024, 6, 15, 9, 0, 0, 0, loc),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := GetEggStandardTime(tc.input)
			if !got.Equal(tc.expected) {
				t.Errorf("GetEggStandardTime(%v) = %v; want %v", tc.input, got, tc.expected)
			}
			if got.Hour() != 9 {
				t.Errorf("Expected hour to be 9, got %d", got.Hour())
			}
			if got.Location().String() != "America/Los_Angeles" {
				t.Errorf("Expected location to be America/Los_Angeles, got %s", got.Location().String())
			}
		})
	}
}

func TestNextWeekdayDateBeforeEggStandardTimeStaysToday(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("Failed to load America/Los_Angeles location: %v", err)
	}

	tests := []struct {
		name     string
		now      time.Time
		weekday  time.Weekday
		expected time.Time
	}{
		{
			name:     "Monday before 9 AM",
			now:      time.Date(2026, 5, 11, 7, 0, 0, 0, loc),
			weekday:  time.Monday,
			expected: time.Date(2026, 5, 11, 9, 0, 0, 0, loc),
		},
		{
			name:     "Wednesday before 9 AM",
			now:      time.Date(2026, 5, 13, 7, 0, 0, 0, loc),
			weekday:  time.Wednesday,
			expected: time.Date(2026, 5, 13, 9, 0, 0, 0, loc),
		},
		{
			name:     "Friday before 9 AM",
			now:      time.Date(2026, 5, 15, 7, 0, 0, 0, loc),
			weekday:  time.Friday,
			expected: time.Date(2026, 5, 15, 9, 0, 0, 0, loc),
		},
		{
			name:     "Wednesday after 9 AM rolls to next week",
			now:      time.Date(2026, 5, 13, 10, 0, 0, 0, loc),
			weekday:  time.Wednesday,
			expected: time.Date(2026, 5, 20, 9, 0, 0, 0, loc),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := nextWeekdayDate(tc.now, tc.weekday)
			if !got.Equal(tc.expected) {
				t.Fatalf("nextWeekdayDate(%v, %v) = %v; want %v", tc.now, tc.weekday, got, tc.expected)
			}
		})
	}
}

func TestChangePlannedStartOffsetCalculation(t *testing.T) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatalf("Failed to load America/Los_Angeles location: %v", err)
	}

	// Simulated current time: Sept 5, 2026 at 8:10 AM PT
	now := time.Date(2026, 9, 5, 8, 10, 0, 0, loc)
	baseTime := GetEggStandardTime(now) // Sept 5, 2026 at 9:00 AM PT

	tests := []struct {
		name     string
		offset   float64
		expected time.Time
	}{
		{
			name:     "Offset +24 from 8:10 AM should be tomorrow Sept 6 at 9:00 AM PT",
			offset:   24,
			expected: time.Date(2026, 9, 6, 9, 0, 0, 0, loc),
		},
		{
			name:     "Offset +48 from 8:10 AM should be Sept 7 at 9:00 AM PT",
			offset:   48,
			expected: time.Date(2026, 9, 7, 9, 0, 0, 0, loc),
		},
		{
			name:     "Offset +2.5 from 8:10 AM should be today Sept 5 at 11:30 AM PT",
			offset:   2.5,
			expected: time.Date(2026, 9, 5, 11, 30, 0, 0, loc),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			offsetDuration := time.Duration(tc.offset * float64(time.Hour))
			resultTime := baseTime.Add(offsetDuration)
			for resultTime.Before(now) {
				resultTime = resultTime.Add(24 * time.Hour)
			}
			if !resultTime.Equal(tc.expected) {
				t.Fatalf("resultTime = %v, want %v", resultTime, tc.expected)
			}
		})
	}
}

func TestPopulateThematicComplaintsForContractID(t *testing.T) {
	// Create a dummy contract and put it in Contracts map
	cID := "test-contract-123"
	cHash := "test-hash-456"
	contract := &Contract{
		ContractID:   cID,
		ContractHash: cHash,
	}

	mutex.Lock()
	Contracts[cHash] = contract
	mutex.Unlock()

	defer func() {
		mutex.Lock()
		delete(Contracts, cHash)
		mutex.Unlock()
	}()

	complaints := []string{"complaint 1", "complaint 2"}
	PopulateThematicComplaintsForContractID(cID, complaints)

	mutex.Lock()
	tc := contract.ThematicComplaints
	mutex.Unlock()

	if len(tc) != 2 {
		t.Fatalf("expected 2 complaints, got %d", len(tc))
	}
	found1 := false
	found2 := false
	for _, c := range tc {
		if c == "complaint 1" {
			found1 = true
		}
		if c == "complaint 2" {
			found2 = true
		}
	}
	if !found1 || !found2 {
		t.Errorf("complaints not populated correctly: %v", tc)
	}
}

func TestThresholdTokensCalculation(t *testing.T) {
	contract := &Contract{
		Style:            ContractFlagThresholdTokens,
		ThresholdTokensX: 4,
		ThresholdTokensY: 5,
		ThresholdTokensA: 70,
		Boosters:         make(map[string]*Booster),
	}

	b1 := &Booster{UserID: "user1", TECount: 75}
	b2 := &Booster{UserID: "user2", TECount: 65}
	b3 := &Booster{UserID: "user3", TECount: 70}

	contract.Boosters["user1"] = b1
	contract.Boosters["user2"] = b2
	contract.Boosters["user3"] = b3

	// Simulate contract start logic for setting tokens
	for i := range contract.Boosters {
		if contract.Style&ContractFlagThresholdTokens != 0 {
			x := contract.ThresholdTokensX
			y := contract.ThresholdTokensY
			a := contract.ThresholdTokensA
			if contract.Boosters[i].TECount >= a {
				contract.Boosters[i].TokensWanted = x
			} else {
				contract.Boosters[i].TokensWanted = y
			}
		}
	}

	if b1.TokensWanted != 4 {
		t.Errorf("expected user1 to want 4 tokens (TE 75 >= 70), got %d", b1.TokensWanted)
	}
	if b2.TokensWanted != 5 {
		t.Errorf("expected user2 to want 5 tokens (TE 65 < 70), got %d", b2.TokensWanted)
	}
	if b3.TokensWanted != 4 {
		t.Errorf("expected user3 to want 4 tokens (TE 70 >= 70), got %d", b3.TokensWanted)
	}
}

func TestCreateContractPlaystyleBoostOrder(t *testing.T) {
	client := newTestClient()

	contractID := "playstyle-boost-order-test"
	guildID := "guild-123"
	creatorUserID := "user-456"

	// Case 1: boostOrder is -1 (not specified) and PlayStyle is Leaderboard.
	// It should default to ContractOrderIHRFuzzy.
	channelID1 := "channel-123-1"
	contract1, err := CreateContract(client, contractID, "coop-order-test-1", ContractPlaystyleLeaderboard, 10, -1, guildID, channelID1, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract1.ContractHash)
		ContractsMutex.Unlock()
	}()
	if contract1.BoostOrder != ContractOrderIHRFuzzy {
		t.Errorf("expected default boost order for Leaderboard playstyle to be ContractOrderIHRFuzzy (%d), got %d", ContractOrderIHRFuzzy, contract1.BoostOrder)
	}
	if contract1.Style&ContractFlagFastrun == 0 {
		t.Errorf("expected default style for Leaderboard playstyle to include ContractFlagFastrun, got %x", contract1.Style)
	}
	if contract1.Style&ContractFlagBanker != 0 {
		t.Errorf("expected default style for Leaderboard playstyle to not include ContractFlagBanker, got %x", contract1.Style)
	}

	// Case 2: boostOrder is explicitly ContractOrderRandom (2) and PlayStyle is Leaderboard.
	// It should override the default playstyle boost order and remain ContractOrderRandom.
	channelID2 := "channel-123-2"
	contract2, err := CreateContract(client, contractID, "coop-order-test-2", ContractPlaystyleLeaderboard, 10, ContractOrderRandom, guildID, channelID2, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract2.ContractHash)
		ContractsMutex.Unlock()
	}()
	if contract2.BoostOrder != ContractOrderRandom {
		t.Errorf("expected explicit boost order ContractOrderRandom (%d) to override Leaderboard playstyle, got %d", ContractOrderRandom, contract2.BoostOrder)
	}

	// Case 3: boostOrder is -1 (not specified) and PlayStyle is Chill.
	// It should default to ContractOrderSignup (0).
	channelID3 := "channel-123-3"
	contract3, err := CreateContract(client, contractID, "coop-order-test-3", ContractPlaystyleChill, 10, -1, guildID, channelID3, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract3.ContractHash)
		ContractsMutex.Unlock()
	}()
	if contract3.BoostOrder != ContractOrderSignup {
		t.Errorf("expected default boost order for Chill playstyle to be ContractOrderSignup (%d), got %d", ContractOrderSignup, contract3.BoostOrder)
	}

	// Case 4: boostOrder is -1 (not specified) and PlayStyle is Fastrun.
	// It should default to ContractOrderIHRFuzzy.
	channelID4 := "channel-123-4"
	contract4, err := CreateContract(client, contractID, "coop-order-test-4", ContractPlaystyleFastrun, 10, -1, guildID, channelID4, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract4.ContractHash)
		ContractsMutex.Unlock()
	}()
	if contract4.BoostOrder != ContractOrderIHRFuzzy {
		t.Errorf("expected default boost order for Fastrun playstyle to be ContractOrderIHRFuzzy (%d), got %d", ContractOrderIHRFuzzy, contract4.BoostOrder)
	}

	// Case 5: boostOrder is explicitly ContractOrderRandom (2) and PlayStyle is Fastrun.
	// It should override the default playstyle boost order and remain ContractOrderRandom.
	channelID5 := "channel-123-5"
	contract5, err := CreateContract(client, contractID, "coop-order-test-5", ContractPlaystyleFastrun, 10, ContractOrderRandom, guildID, channelID5, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract5.ContractHash)
		ContractsMutex.Unlock()
	}()
	if contract5.BoostOrder != ContractOrderRandom {
		t.Errorf("expected explicit boost order ContractOrderRandom (%d) to override Fastrun playstyle, got %d", ContractOrderRandom, contract5.BoostOrder)
	}
}

func TestMultipleTBDContracts(t *testing.T) {
	client := newTestClient()
	contractID := "tbd-test-contract"
	guildID := "guild-123"
	creatorUserID := "user-456"

	// Create first TBD contract in channel-1
	channelID1 := "channel-1"
	contract1, err := CreateContract(client, contractID, "tbd", ContractPlaystyleChill, 10, -1, guildID, channelID1, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create first TBD contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract1.ContractHash)
		ContractsMutex.Unlock()
	}()

	// Create second TBD contract in channel-2 (with a variation "tbd+3")
	channelID2 := "channel-2"
	contract2, err := CreateContract(client, contractID, "tbd+3", ContractPlaystyleChill, 10, -1, guildID, channelID2, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create second TBD contract (tbd+3): %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract2.ContractHash)
		ContractsMutex.Unlock()
	}()

	// Create third TBD contract in channel-3 (with same coopID "tbd" to test duplicate bypass)
	channelID3 := "channel-3"
	contract3, err := CreateContract(client, contractID, "tbd", ContractPlaystyleChill, 10, -1, guildID, channelID3, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create third TBD contract (duplicate tbd): %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract3.ContractHash)
		ContractsMutex.Unlock()
	}()

	// Verify lookups by coopID and channelID
	found1 := FindContractByIDs(channelID1, contractID, "tbd")
	if found1 == nil || found1.ContractHash != contract1.ContractHash {
		t.Errorf("Lookup for channel-1 / tbd returned %v, expected hash %s", found1, contract1.ContractHash)
	}

	found2 := FindContractByIDs(channelID2, contractID, "tbd+3")
	if found2 == nil || found2.ContractHash != contract2.ContractHash {
		t.Errorf("Lookup for channel-2 / tbd+3 returned %v, expected hash %s", found2, contract2.ContractHash)
	}

	found3 := FindContractByIDs(channelID3, contractID, "tbd")
	if found3 == nil || found3.ContractHash != contract3.ContractHash {
		t.Errorf("Lookup for channel-3 / tbd returned %v, expected hash %s", found3, contract3.ContractHash)
	}

	// Lookup without channel context should fallback to returning one of them
	foundFallback := FindContractByIDs("", contractID, "tbd")
	if foundFallback == nil {
		t.Errorf("Lookup without channel context returned nil")
	}

	// Verify DrawBoostList adds guidance text
	boostComponents := DrawBoostList(contract1)
	foundWarning := false
	for _, comp := range boostComponents {
		if td, ok := comp.(dc.TextDisplay); ok {
			if strings.Contains(td.Content, "Coop ID is set to TBD") {
				foundWarning = true
				break
			}
		}
	}
	if !foundWarning {
		t.Errorf("expected DrawBoostList output to contain TBD warning")
	}

	// Verify GetSignupComponents disables start button
	str, components := GetSignupComponents(contract1)
	if strings.Contains(str, "Coop ID is set to TBD") {
		t.Errorf("expected join dialog guidance text NOT to contain TBD warning, got: %s", str)
	}

	foundStartBtn := false
	for _, row := range components {
		if actionRow, ok := row.(dc.ActionRow); ok {
			for _, comp := range actionRow.Components {
				if btn, ok := comp.(dc.Button); ok && btn.CustomID == "fd_signupStart" {
					foundStartBtn = true
					if !btn.Disabled {
						t.Errorf("expected start button to be disabled for TBD contract")
					}
				}
			}
		}
	}
	if !foundStartBtn {
		t.Errorf("start button not found in signup components")
	}
}

func TestIsTBDCoopID(t *testing.T) {
	tests := []struct {
		coopID   string
		expected bool
	}{
		{"tbd", true},
		{"TBD", true},
		{"tbd+3", true},
		{"tbd-fast", true},
		{"+2", true},
		{"+2.5", true},
		{"+chill", true},
		{"+", true},
		{"-1", true},
		{"-chill", true},
		{"-", true},
		{"  +5  ", true},
		{"  -3  ", true},
		{"  tbd  ", true},
		{"regular-coop", false},
		{"chill-coop", false},
		{"egg123", false},
		{"", false},
	}

	for _, tt := range tests {
		got := isTBDCoopID(tt.coopID)
		if got != tt.expected {
			t.Errorf("isTBDCoopID(%q) = %v, expected %v", tt.coopID, got, tt.expected)
		}
	}
}

func TestPlusAndMinusCoopContracts(t *testing.T) {
	client := newTestClient()
	contractID := "plus-minus-test-contract"
	guildID := "guild-123"
	creatorUserID := "user-456"

	// Create first +2 contract in channel-plus-1
	channelID1 := "channel-plus-1"
	contract1, err := CreateContract(client, contractID, "+2", ContractPlaystyleChill, 10, -1, guildID, channelID1, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create first +2 contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract1.ContractHash)
		ContractsMutex.Unlock()
	}()

	// Create duplicate +2 contract in channel-plus-2 (duplicate bypass should allow this)
	channelID2 := "channel-plus-2"
	contract2, err := CreateContract(client, contractID, "+2", ContractPlaystyleChill, 10, -1, guildID, channelID2, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create duplicate +2 contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract2.ContractHash)
		ContractsMutex.Unlock()
	}()

	// Create -1 contract in channel-minus-1
	channelID3 := "channel-minus-1"
	contract3, err := CreateContract(client, contractID, "-1", ContractPlaystyleChill, 10, -1, guildID, channelID3, []string{creatorUserID}, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create -1 contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract3.ContractHash)
		ContractsMutex.Unlock()
	}()

	// Verify lookups by coopID and channelID
	found1 := FindContractByIDs(channelID1, contractID, "+2")
	if found1 == nil || found1.ContractHash != contract1.ContractHash {
		t.Errorf("Lookup for channel-plus-1 / +2 returned %v, expected hash %s", found1, contract1.ContractHash)
	}

	found2 := FindContractByIDs(channelID2, contractID, "+2")
	if found2 == nil || found2.ContractHash != contract2.ContractHash {
		t.Errorf("Lookup for channel-plus-2 / +2 returned %v, expected hash %s", found2, contract2.ContractHash)
	}

	found3 := FindContractByIDs(channelID3, contractID, "-1")
	if found3 == nil || found3.ContractHash != contract3.ContractHash {
		t.Errorf("Lookup for channel-minus-1 / -1 returned %v, expected hash %s", found3, contract3.ContractHash)
	}

	// Verify DrawBoostList adds guidance warning text for +2 contract
	boostComponents := DrawBoostList(contract1)
	foundWarning := false
	for _, comp := range boostComponents {
		if td, ok := comp.(dc.TextDisplay); ok {
			if strings.Contains(td.Content, "Coop ID is set to TBD") {
				foundWarning = true
				break
			}
		}
	}
	if !foundWarning {
		t.Errorf("expected DrawBoostList output to contain TBD warning for +2 contract")
	}

	// Verify GetSignupComponents disables start button for +2 contract
	_, components1 := GetSignupComponents(contract1)
	foundStartBtn := false
	for _, row := range components1 {
		if actionRow, ok := row.(dc.ActionRow); ok {
			for _, comp := range actionRow.Components {
				if btn, ok := comp.(dc.Button); ok && btn.CustomID == "fd_signupStart" {
					foundStartBtn = true
					if !btn.Disabled {
						t.Errorf("expected start button to be disabled for +2 contract")
					}
				}
			}
		}
	}
	if !foundStartBtn {
		t.Errorf("start button not found in signup components for +2 contract")
	}

	// Verify GetSignupComponents disables start button for -1 contract
	_, components3 := GetSignupComponents(contract3)
	for _, row := range components3 {
		if actionRow, ok := row.(dc.ActionRow); ok {
			for _, comp := range actionRow.Components {
				if btn, ok := comp.(dc.Button); ok && btn.CustomID == "fd_signupStart" {
					if !btn.Disabled {
						t.Errorf("expected start button to be disabled for -1 contract")
					}
				}
			}
		}
	}
}

func TestRenderContractReportImage(t *testing.T) {
	p := contractReportParameters{
		contractID:  "test-contract",
		coopID:      "test-coop",
		thresholds:  thresholds{buffTimeValue: 100, chickenRuns: 10, teamwork: 25},
		metricPeaks: metricPeaks{cxp: 1000, teamwork: 30, contributionRatio: 5.0, buffTimeValue: 150},
		playerEvalsMetrics: []evalMetrics{
			{
				player:            "VeryLongPlayerNameForTesting",
				cxp:               1000,
				contributionRatio: 5.0,
				teamwork:          30,
				chickenRunsSent:   10,
				buffTimeValue:     150,
			},
			{
				player:            "ShortName",
				cxp:               800,
				contributionRatio: 3.5,
				teamwork:          20,
				chickenRunsSent:   5,
				buffTimeValue:     90,
			},
			{
				player:            "EmojiFarmer🔥Δ",
				cxp:               950,
				contributionRatio: 4.2,
				teamwork:          28,
				chickenRunsSent:   8,
				buffTimeValue:     120,
			},
			{
				player:            "\ue40dPUAFarmer",
				cxp:               910,
				contributionRatio: 4.0,
				teamwork:          26,
				chickenRunsSent:   7,
				buffTimeValue:     110,
			},
			{
				player:            "👽Chipmunk",
				cxp:               77654,
				contributionRatio: 0.949,
				teamwork:          0.658,
				chickenRunsSent:   4,
				buffTimeValue:     55794,
			},
		},
	}

	t.Run("Default", func(t *testing.T) {
		imgBytes, err := renderContractReportImage(&p, false)
		if err != nil {
			t.Fatalf("renderContractReportImage failed: %v", err)
		}
		if len(imgBytes) == 0 {
			t.Fatal("expected non-empty PNG image bytes")
		}
	})

	t.Run("Show token details", func(t *testing.T) {
		imgBytes, err := renderContractReportImage(&p, true)
		if err != nil {
			t.Fatalf("renderContractReportImage failed: %v", err)
		}
		if len(imgBytes) == 0 {
			t.Fatal("expected non-empty PNG image bytes")
		}
	})
}

func TestProgenitorsCreatorNotProgenitor(t *testing.T) {
	client := newTestClient()

	contractID := "progenitor-test-contract"
	guildID := "guild-123"
	creatorUserID := "coordinator-user"
	progenitorID1 := "progenitor-1"
	progenitorID2 := "progenitor-2"
	progenitors := []string{progenitorID1, progenitorID2}

	contract, err := CreateContract(client, contractID, "coop-prog-test", ContractPlaystyleChill, 10, -1, guildID, "channel-prog-1", progenitors, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	// Creator (who is not in progenitors) should be in CreatorID (coordinator list)
	if !slices.Contains(contract.CreatorID, creatorUserID) {
		t.Errorf("Expected creatorUserID %s to be in contract.CreatorID, got %v", creatorUserID, contract.CreatorID)
	}
	// The first progenitor should also be in CreatorID
	if !slices.Contains(contract.CreatorID, progenitorID1) {
		t.Errorf("Expected first progenitor %s to be in contract.CreatorID, got %v", progenitorID1, contract.CreatorID)
	}
	// Creator should NOT be in progenitors/order list
	if slices.Contains(contract.Order, creatorUserID) {
		t.Errorf("Expected creatorUserID %s NOT to be in contract.Order, got %v", creatorUserID, contract.Order)
	}
}

func TestRestartContractRestoresState(t *testing.T) {
	client := newTestClient()

	contractID := "restart-state-contract"
	guildID := "guild-123"
	channelID := "channel-restart-1"
	creatorUserID := "coordinator-user"
	progenitors := []string{"farmer-1", "farmer-2", "farmer-3"}

	contract, err := CreateContract(client, contractID, "coop-restart-test", ContractPlaystyleChill, 10, ContractOrderSignup, guildID, channelID, progenitors, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}

	// Customize style flags, threshold tokens, and planned start time
	contract.Style |= ContractFlag4Tokens | ContractFlagThresholdTokens
	contract.ThresholdTokensX = 6
	contract.ThresholdTokensY = 8
	contract.ThresholdTokensA = 80
	contract.BoostOrder = ContractOrderSignup
	contract.PlannedStartTime = time.Now().Add(2 * time.Hour)

	// Simulate contract starting state
	contract.State = ContractStateFastrun
	contract.OriginalOrder = append([]string{}, progenitors...)

	// Capture state as done in HandleRestartContract
	savedStyle := contract.Style
	savedProgenitors := contract.Order
	if contract.State != ContractStateSignup && len(contract.OriginalOrder) > 0 {
		savedProgenitors = contract.OriginalOrder
	}
	savedThresholdX := contract.ThresholdTokensX
	savedThresholdY := contract.ThresholdTokensY
	savedThresholdA := contract.ThresholdTokensA
	origCreatorID := contract.CreatorID[0]

	_, err = DeleteContract(client, guildID, channelID)
	if err != nil {
		t.Fatalf("Failed to delete contract: %v", err)
	}

	newContract, err := CreateContract(client, contractID, "coop-restart-test", ContractPlaystyleChill, 10, ContractOrderSignup, guildID, channelID, savedProgenitors, origCreatorID, time.Time{}, time.Now())
	if err != nil {
		t.Fatalf("Failed to recreate contract on restart: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, newContract.ContractHash)
		ContractsMutex.Unlock()
	}()

	newContract.Style = savedStyle
	newContract.BoostOrder = ContractOrderSignup
	newContract.ThresholdTokensX = savedThresholdX
	newContract.ThresholdTokensY = savedThresholdY
	newContract.ThresholdTokensA = savedThresholdA
	reorderBoosters(newContract)

	if newContract.BoostOrder != ContractOrderSignup {
		t.Errorf("Expected BoostOrder to be %d, got %d", ContractOrderSignup, newContract.BoostOrder)
	}
	if !newContract.PlannedStartTime.IsZero() {
		t.Errorf("Expected PlannedStartTime to be zero, got %v", newContract.PlannedStartTime)
	}
	if slices.Compare(newContract.Order, savedProgenitors) != 0 {
		t.Errorf("Expected Order to be preserved as %v, got %v", savedProgenitors, newContract.Order)
	}
	if newContract.Style != savedStyle {
		t.Errorf("Expected Style to be %d, got %d", savedStyle, newContract.Style)
	}
	if newContract.ThresholdTokensX != 6 || newContract.ThresholdTokensY != 8 || newContract.ThresholdTokensA != 80 {
		t.Errorf("Expected threshold tokens (6, 8, 80), got (%d, %d, %d)", newContract.ThresholdTokensX, newContract.ThresholdTokensY, newContract.ThresholdTokensA)
	}
}

func TestHandleContractSettingsReactionsFeatures(t *testing.T) {
	client := newTestClient()
	contractID := "features-contract"
	guildID := "guild-123"
	channelID := "channel-restart-1"
	creatorUserID := "coordinator-user"
	progenitors := []string{"farmer-1"}

	contract, err := CreateContract(client, contractID, "coop-features-test", ContractPlaystyleChill, 10, ContractOrderSignup, guildID, channelID, progenitors, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	customID := "cs_#features#" + contract.ContractHash

	// 1. Select both boost6 and amqp concurrently
	ev1 := dctest.ComponentSelectEvent(customID, "boost6", "amqp")
	HandleContractSettingsReactions(client, ev1)

	if contract.Style&ContractFlag6Tokens == 0 {
		t.Errorf("Expected ContractFlag6Tokens to be set, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagAMQP == 0 {
		t.Errorf("Expected ContractFlagAMQP to be set, style: %x", contract.Style)
	}

	// 2. Select boost8 and amqp concurrently; boost6 should be replaced by boost8
	ev2 := dctest.ComponentSelectEvent(customID, "boost8", "amqp")
	HandleContractSettingsReactions(client, ev2)

	if contract.Style&ContractFlag8Tokens == 0 {
		t.Errorf("Expected ContractFlag8Tokens to be set, style: %x", contract.Style)
	}
	if contract.Style&ContractFlag6Tokens != 0 {
		t.Errorf("Expected ContractFlag6Tokens to be cleared, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagAMQP == 0 {
		t.Errorf("Expected ContractFlagAMQP to remain set, style: %x", contract.Style)
	}

	// 3. Select only dynamic; AMQP should be cleared and dynamic set
	ev3 := dctest.ComponentSelectEvent(customID, "dynamic")
	HandleContractSettingsReactions(client, ev3)

	if contract.Style&ContractFlagDynamicTokens == 0 {
		t.Errorf("Expected ContractFlagDynamicTokens to be set, style: %x", contract.Style)
	}
	if contract.Style&ContractFlag8Tokens != 0 {
		t.Errorf("Expected ContractFlag8Tokens to be cleared, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagAMQP != 0 {
		t.Errorf("Expected ContractFlagAMQP to be cleared, style: %x", contract.Style)
	}

	// 4. Threshold + AMQP: should set AMQP and trigger threshold modal flow
	ev4 := dctest.ComponentSelectEvent(customID, "threshold", "amqp")
	HandleContractSettingsReactions(client, ev4)

	if contract.Style&ContractFlagAMQP == 0 {
		t.Errorf("Expected ContractFlagAMQP to be set when threshold is selected with amqp, style: %x", contract.Style)
	}

	// 5. Multiple boost token options selected at once (e.g. boost4, boost6, boost8, dynamic):
	// Only the topmost one (boost4) should be accepted, and the others cleared.
	ev5 := dctest.ComponentSelectEvent(customID, "boost8", "boost4", "dynamic", "boost6")
	HandleContractSettingsReactions(client, ev5)

	if contract.Style&ContractFlag4Tokens == 0 {
		t.Errorf("Expected topmost option ContractFlag4Tokens to be set, style: %x", contract.Style)
	}
	if contract.Style&ContractFlag6Tokens != 0 {
		t.Errorf("Expected ContractFlag6Tokens to be cleared, style: %x", contract.Style)
	}
	if contract.Style&ContractFlag8Tokens != 0 {
		t.Errorf("Expected ContractFlag8Tokens to be cleared, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagDynamicTokens != 0 {
		t.Errorf("Expected ContractFlagDynamicTokens to be cleared, style: %x", contract.Style)
	}

	// 6. Multiple options including a higher token option (boost6) and threshold:
	// boost6 is higher than threshold, so boost6 should win, threshold modal not triggered, and others cleared.
	ev6 := dctest.ComponentSelectEvent(customID, "threshold", "boost6", "amqp")
	HandleContractSettingsReactions(client, ev6)

	if contract.Style&ContractFlag6Tokens == 0 {
		t.Errorf("Expected topmost option ContractFlag6Tokens to be set, style: %x", contract.Style)
	}
	if contract.Style&ContractFlag4Tokens != 0 {
		t.Errorf("Expected ContractFlag4Tokens to be cleared, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagThresholdTokens != 0 {
		t.Errorf("Expected ContractFlagThresholdTokens to be cleared, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagAMQP == 0 {
		t.Errorf("Expected ContractFlagAMQP to remain set, style: %x", contract.Style)
	}
}

func TestHandleContractSettingsReactionsLeaderboardStyle(t *testing.T) {
	client := newTestClient()
	contractID := "leaderboard-style-contract"
	guildID := "guild-123"
	channelID := "channel-leaderboard-style-1"
	creatorUserID := "coordinator-user"
	progenitors := []string{"farmer-1"}

	contract, err := CreateContract(client, contractID, "coop-lb-style-test", ContractPlaystyleChill, 10, ContractOrderSignup, guildID, channelID, progenitors, creatorUserID, time.Now(), time.Now())
	if err != nil {
		t.Fatalf("Failed to create contract: %v", err)
	}
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	// Switch play style to leaderboard: should default to Boost List style (ContractFlagFastrun), not Banker style
	playEv := dctest.ComponentSelectEvent("cs_#play#"+contract.ContractHash, "leaderboard")
	HandleContractSettingsReactions(client, playEv)

	if contract.PlayStyle != ContractPlaystyleLeaderboard {
		t.Errorf("expected PlayStyle to be ContractPlaystyleLeaderboard (%d), got %d", ContractPlaystyleLeaderboard, contract.PlayStyle)
	}
	if contract.Style&ContractFlagFastrun == 0 {
		t.Errorf("expected ContractFlagFastrun to be set when switching to leaderboard, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagBanker != 0 {
		t.Errorf("expected ContractFlagBanker to be cleared when switching to leaderboard, style: %x", contract.Style)
	}
	if contract.BoostOrder != ContractOrderIHRFuzzy {
		t.Errorf("expected BoostOrder to be ContractOrderIHRFuzzy (%d), got %d", ContractOrderIHRFuzzy, contract.BoostOrder)
	}

	// Explicitly selecting Banker style should still work for a leaderboard contract
	bankerEv := dctest.ComponentSelectEvent("cs_#style#"+contract.ContractHash, "banker")
	HandleContractSettingsReactions(client, bankerEv)

	if contract.Style&ContractFlagBanker == 0 {
		t.Errorf("expected ContractFlagBanker to be set after explicit selection, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagFastrun != 0 {
		t.Errorf("expected ContractFlagFastrun to be cleared after explicit banker selection, style: %x", contract.Style)
	}

	// Switch play style from leaderboard to fastrun: should clear AwayWatch, ensure Fastrun style, and default to ContractOrderIHRFuzzy
	contract.Style |= ContractFlagAwayWatch
	contract.BoostOrder = ContractOrderSignup
	fastrunEv := dctest.ComponentSelectEvent("cs_#play#"+contract.ContractHash, "fastrun")
	HandleContractSettingsReactions(client, fastrunEv)

	if contract.PlayStyle != ContractPlaystyleFastrun {
		t.Errorf("expected PlayStyle to be ContractPlaystyleFastrun (%d), got %d", ContractPlaystyleFastrun, contract.PlayStyle)
	}
	if contract.Style&ContractFlagFastrun == 0 {
		t.Errorf("expected ContractFlagFastrun to be set when switching to fastrun, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagBanker != 0 {
		t.Errorf("expected ContractFlagBanker to be cleared when switching to fastrun, style: %x", contract.Style)
	}
	if contract.Style&ContractFlagAwayWatch != 0 {
		t.Errorf("expected ContractFlagAwayWatch to be cleared when switching from leaderboard to fastrun, style: %x", contract.Style)
	}
	if contract.BoostOrder != ContractOrderIHRFuzzy {
		t.Errorf("expected BoostOrder to be ContractOrderIHRFuzzy (%d) when switching to fastrun, got %d", ContractOrderIHRFuzzy, contract.BoostOrder)
	}
}

func TestBoostMenuNextBoosterTokens(t *testing.T) {
	// Restore GG event state when done
	origGG, origUGG, origEnd := ei.GetGenerousGiftEvent()
	defer ei.SetGenerousGiftEvent(origGG, origUGG, origEnd)

	contract := &Contract{
		ContractHash: "test-next-tokens",
		State:        ContractStateFastrun,
		Location: []*LocationData{
			{GuildContractRole: GuildRole{Name: "TestRole"}},
		},
		Order: []string{"user1", "user2", "user3"},
		Boosters: map[string]*Booster{
			"user1": {UserID: "user1", Nick: "Alice", TokensWanted: 6, TokensReceived: 6},
			"user2": {UserID: "user2", Nick: "Bob", TokensWanted: 6, TokensReceived: 0},
			"user3": {UserID: "user3", Nick: "Charlie", TokensWanted: 6, TokensReceived: 0},
		},
	}
	contract.setCurrentBoosterByUserID("user1")

	findNextOptions := func(comps []dc.LayoutComponent) (hasNext1 bool, hasNext2 bool, next2EmojiName string) {
		for _, row := range comps {
			if ar, ok := row.(dc.ActionRow); ok {
				for _, c := range ar.Components {
					if sm, ok := c.(dc.SelectMenu); ok && strings.HasPrefix(sm.CustomID, "menu#") {
						for _, opt := range sm.Options {
							if opt.Value == "next:user2" {
								hasNext1 = true
							}
							if opt.Value == "next2:user2" {
								hasNext2 = true
								if opt.Emoji != nil {
									next2EmojiName = opt.Emoji.Name
								}
							}
						}
					}
				}
			}
		}
		return
	}

	// 1. No GG Event (gg=1.0, ugg=1.0) -> only next:user2 should be present
	ei.SetGenerousGiftEvent(1.0, 1.0, time.Time{})
	comps := getContractReactionsComponents(contract)
	h1, h2, _ := findNextOptions(comps)
	if !h1 {
		t.Errorf("Expected next:user2 option to be present when current booster has needed tokens")
	}
	if h2 {
		t.Errorf("Did not expect next2:user2 option to be present when no GG event is active")
	}

	// 2. Standard GG Event (gg=2.0, ugg=1.0) -> next2:user2 should be present with std_gg emoji
	ei.SetGenerousGiftEvent(2.0, 1.0, time.Time{})
	comps = getContractReactionsComponents(contract)
	h1, h2, emoji := findNextOptions(comps)
	if !h1 || !h2 {
		t.Errorf("Expected both next:user2 and next2:user2 options during GG event, got h1=%v, h2=%v", h1, h2)
	}
	stdGGEmoji := ei.GetBotComponentEmoji("std_gg")
	if emoji != stdGGEmoji.Name {
		t.Errorf("Expected next2:user2 emoji to match std_gg name %q, got %q", stdGGEmoji.Name, emoji)
	}

	// 3. Ultra GG Event (gg=1.0, ugg=3.0) -> next2:user2 should be present with ultra_gg emoji
	ei.SetGenerousGiftEvent(1.0, 3.0, time.Time{})
	comps = getContractReactionsComponents(contract)
	h1, h2, emoji = findNextOptions(comps)
	if !h1 || !h2 {
		t.Errorf("Expected both next:user2 and next2:user2 options during Ultra GG event, got h1=%v, h2=%v", h1, h2)
	}
	ultraGGEmoji := ei.GetBotComponentEmoji("ultra_gg")
	if emoji != ultraGGEmoji.Name {
		t.Errorf("Expected next2:user2 emoji to match ultra_gg name %q, got %q", ultraGGEmoji.Name, emoji)
	}
}

func TestAddFarmerToContract_SignupDoesNotAddThreadMember(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("thread1", "guild1", "contract-thread").
		WithUser("123456789012345678", "farmer1", "Farmer One")

	contract := &Contract{
		ContractHash: "test-hash-thread-signup",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     10,
		State:        ContractStateSignup,
		CreatorID:    []string{"creator1"},
		Order:        make([]string, 0),
		Boosters:     make(map[string]*Booster),
		Location:     []*LocationData{{GuildID: "guild1", ChannelID: "thread1"}},
	}
	Contracts[contract.ContractHash] = contract
	defer delete(Contracts, contract.ContractHash)

	b, err := AddFarmerToContract(client, contract, "guild1", "thread1", "123456789012345678", ContractOrderSignup, false, false)
	if err != nil {
		t.Fatalf("unexpected error adding farmer: %v", err)
	}
	if b == nil {
		t.Fatalf("expected booster to be created, got nil")
	}

	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" {
			t.Errorf("unexpected AddThreadMember call in signup mode: %v", call)
		}
	}
}

func TestAddFarmerToContract_AddsThreadMember(t *testing.T) {
	oldDelay := manualAddThreadMemberDelay
	manualAddThreadMemberDelay = 10 * time.Millisecond
	defer func() { manualAddThreadMemberDelay = oldDelay }()

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("thread1", "guild1", "contract-thread").
		WithUser("123456789012345678", "farmer1", "Farmer One")

	contract := &Contract{
		ContractHash: "test-hash-thread",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     10,
		State:        ContractStateFastrun,
		CreatorID:    []string{"creator1"},
		Order:        make([]string, 0),
		Boosters:     make(map[string]*Booster),
		Location:     []*LocationData{{GuildID: "guild1", ChannelID: "thread1"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	b, err := AddFarmerToContract(client, contract, "guild1", "thread1", "123456789012345678", ContractOrderSignup, false, false)
	if err != nil {
		t.Fatalf("unexpected error adding farmer: %v", err)
	}
	if b == nil {
		t.Fatalf("expected booster to be created, got nil")
	}

	// Immediately after addition, AddThreadMember should NOT have been called yet
	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" {
			t.Fatalf("AddThreadMember called immediately, expected delay: %v", call)
		}
	}

	// Wait for the delayed check to execute
	time.Sleep(30 * time.Millisecond)

	// Verify AddThreadMember call was recorded after delay for snowflake user not in thread
	found := false
	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" {
			if len(call.Args) >= 2 && call.Args[0] == "thread1" && call.Args[1] == "123456789012345678" {
				found = true
				break
			}
		}
	}
	if !found {
		t.Errorf("expected AddThreadMember(thread1, 123456789012345678) to be called after delay, recorded calls: %v", client.AllCalls())
	}

	// Adding a non-snowflake guest should NOT call AddThreadMember even after delay
	client.ResetCalls()
	_, err = AddFarmerToContract(client, contract, "guild1", "thread1", "guest-farmer", ContractOrderSignup, false, false)
	if err != nil {
		t.Fatalf("unexpected error adding guest farmer: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" {
			t.Errorf("unexpected AddThreadMember call for guest: %v", call)
		}
	}
}

func TestAddFarmerToContract_AlreadyInThreadSkipsAdd(t *testing.T) {
	oldDelay := manualAddThreadMemberDelay
	manualAddThreadMemberDelay = 10 * time.Millisecond
	defer func() { manualAddThreadMemberDelay = oldDelay }()

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("thread1", "guild1", "contract-thread").
		WithUser("123456789012345678", "farmer1", "Farmer One").
		WithThreadMember("thread1", "123456789012345678")

	contract := &Contract{
		ContractHash: "test-hash-thread-existing",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     10,
		State:        ContractStateFastrun,
		CreatorID:    []string{"creator1"},
		Order:        make([]string, 0),
		Boosters:     make(map[string]*Booster),
		Location:     []*LocationData{{GuildID: "guild1", ChannelID: "thread1"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	_, err := AddFarmerToContract(client, contract, "guild1", "thread1", "123456789012345678", ContractOrderSignup, false, false)
	if err != nil {
		t.Fatalf("unexpected error adding farmer: %v", err)
	}

	time.Sleep(30 * time.Millisecond)

	// Since farmer is already a thread member, AddThreadMember should NOT be called
	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" {
			t.Errorf("unexpected AddThreadMember call for farmer already in thread: %v", call)
		}
	}
}

func TestJoinContract_SignupDoesNotAddThreadMember(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("thread2", "guild1", "signup-contract-thread").
		WithUser("234567890123456789", "farmer2", "Farmer Two")

	contract := &Contract{
		ContractHash: "test-hash-signup-join",
		ContractID:   "test-contract-signup",
		CoopID:       "test-coop-signup",
		CoopSize:     5,
		State:        ContractStateSignup,
		CreatorID:    []string{"creator1"},
		Order:        []string{"creator1"},
		Boosters: map[string]*Booster{
			"creator1": {UserID: "creator1", Name: "Creator", Nick: "Creator"},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "thread2"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	err := JoinContract(client, "guild1", "thread2", "234567890123456789", false)
	if err != nil {
		t.Fatalf("unexpected error joining contract: %v", err)
	}

	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" {
			t.Errorf("unexpected AddThreadMember call on signup join: %v", call)
		}
	}
}

func TestJoinRunningContract_AddsThreadMember(t *testing.T) {
	oldDelay := manualAddThreadMemberDelay
	manualAddThreadMemberDelay = 10 * time.Millisecond
	defer func() { manualAddThreadMemberDelay = oldDelay }()

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("thread2", "guild1", "running-contract-thread").
		WithUser("234567890123456789", "farmer2", "Farmer Two")

	contract := &Contract{
		ContractHash: "test-hash-running-join",
		ContractID:   "test-contract-running",
		CoopID:       "test-coop-running",
		CoopSize:     5,
		State:        ContractStateFastrun,
		CreatorID:    []string{"creator1"},
		Order:        []string{"creator1"},
		Boosters: map[string]*Booster{
			"creator1": {UserID: "creator1", Name: "Creator", Nick: "Creator"},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "thread2"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	err := JoinContract(client, "guild1", "thread2", "234567890123456789", false)
	if err != nil {
		t.Fatalf("unexpected error joining contract: %v", err)
	}

	time.Sleep(30 * time.Millisecond)

	// Verify AddThreadMember call was recorded after delay
	found := false
	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" {
			if len(call.Args) >= 2 && call.Args[0] == "thread2" && call.Args[1] == "234567890123456789" {
				found = true
				break
			}
		}
	}
	if !found {
		t.Errorf("expected AddThreadMember(thread2, 234567890123456789) to be called on join, recorded calls: %v", client.AllCalls())
	}
}

func TestStartContractBoosting_AddsBoostersToThread(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("thread3", "guild1", "contract-thread-3").
		WithUser("111111111111111111", "creator1", "Creator").
		WithUser("222222222222222222", "farmer1", "Farmer One").
		WithUser("333333333333333333", "farmer2", "Farmer Two")

	contract := &Contract{
		ContractHash: "test-hash-start-boosting",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		State:        ContractStateSignup,
		Style:        ContractStyleFastrun,
		CreatorID:    []string{"111111111111111111"},
		Order:        []string{"111111111111111111", "222222222222222222", "333333333333333333"},
		Boosters: map[string]*Booster{
			"111111111111111111": {UserID: "111111111111111111", Name: "Creator", Nick: "Creator"},
			"222222222222222222": {UserID: "222222222222222222", Name: "Farmer1", Nick: "Farmer1"},
			"333333333333333333": {UserID: "333333333333333333", Name: "Farmer2", Nick: "Farmer2"},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "thread3", ListMsgID: "msg1"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	err := StartContractBoosting(client, "guild1", "thread3", "111111111111111111")
	if err != nil {
		t.Fatalf("unexpected error starting contract: %v", err)
	}

	if contract.State != ContractStateFastrun {
		t.Fatalf("expected contract state to be Fastrun, got %d", contract.State)
	}

	// Verify all 3 users were added to thread3
	addedUsers := make(map[string]bool)
	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" && len(call.Args) >= 2 && call.Args[0] == "thread3" {
			addedUsers[call.Args[1]] = true
		}
	}

	for _, uid := range []string{"111111111111111111", "222222222222222222", "333333333333333333"} {
		if !addedUsers[uid] {
			t.Errorf("expected user %s to be added to thread3, calls: %v", uid, client.AllCalls())
		}
	}
}

func TestRefreshBoostListMessage_EmptyMsgIDs(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("chan1", "guild1", "contract-channel")

	contract := &Contract{
		ContractHash: "test-hash-empty-msgid",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		State:        ContractStateSignup,
		CreatorID:    []string{"creator1"},
		Order:        []string{"creator1"},
		Boosters: map[string]*Booster{
			"creator1": {UserID: "creator1", Name: "Creator", Nick: "Creator"},
		},
		Location: []*LocationData{{
			GuildID:    "guild1",
			ChannelID:  "chan1",
			ListMsgID:  "",
			ReactionID: "",
		}},
	}

	// Should not panic or attempt invalid edits when ListMsgID / ReactionID are empty
	refreshBoostListMessage(client, contract, true)
	if len(client.AllCalls()) != 0 {
		t.Errorf("expected 0 client calls when ListMsgID and ReactionID are empty, got %d calls: %v", len(client.AllCalls()), client.AllCalls())
	}
}

func TestUpdateThreadName_SkipIfUnchanged(t *testing.T) {
	contract := &Contract{
		ContractHash: "test-contract-skip-rename",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		State:        ContractStateSignup,
		Location: []*LocationData{{
			GuildID:   "guild1",
			ChannelID: "thread1",
		}},
	}
	expectedName := generateThreadName(contract)

	// Case 1: Thread already has desired name -> should not call EditChannel
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread1", "guild1", "parent1", expectedName)

	UpdateThreadName(client, contract)
	if client.Called("EditChannel") {
		t.Errorf("expected EditChannel NOT to be called when name is already matching, calls: %v", client.AllCalls())
	}

	// Case 2: Thread has a different name -> should call EditChannel
	client2 := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread1", "guild1", "parent1", "Old Thread Name")

	UpdateThreadName(client2, contract)
	if !client2.Called("EditChannel") {
		t.Errorf("expected EditChannel to be called when thread name changed")
	}
	edits := client2.CallsTo("EditChannel")
	if len(edits) != 1 || edits[0].Args[1] != expectedName {
		t.Errorf("expected EditChannel with name %q, got: %v", expectedName, edits)
	}
}

func TestUpdateThreadName_FinalizedWhenFullAndMatched(t *testing.T) {
	contract := &Contract{
		ContractHash: "test-contract-finalized",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     2,
		State:        ContractStateSignup,
		Location: []*LocationData{{
			GuildID:   "guild1",
			ChannelID: "thread1",
		}},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1"},
			"u2": {UserID: "u2"},
		},
	}
	expectedName := generateThreadName(contract)
	if !strings.Contains(expectedName, "(FULL)") {
		t.Fatalf("expected generated name to have (FULL), got %q", expectedName)
	}

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread1", "guild1", "parent1", "Old Thread Name")

	UpdateThreadName(client, contract)
	if !client.Called("EditChannel") {
		t.Fatalf("expected EditChannel to be called on first rename")
	}
	if !contract.ThreadRenameFinalized {
		t.Fatalf("expected contract.ThreadRenameFinalized to be true after full rename")
	}

	// Calling UpdateThreadName again should do nothing (no channel or edit calls)
	client.ResetCalls()
	UpdateThreadName(client, contract)
	if len(client.AllCalls()) != 0 {
		t.Errorf("expected 0 client calls when contract thread is finalized, got: %v", client.AllCalls())
	}

	// If participant count drops so it isn't full, it should un-finalize and update
	delete(contract.Boosters, "u2")
	contract.ThreadRenameTime = time.Now().Add(-ThreadRenameCooldown) // ensure not on cooldown
	client.ResetCalls()

	UpdateThreadName(client, contract)
	if contract.ThreadRenameFinalized {
		t.Errorf("expected contract.ThreadRenameFinalized to be false after participant count drops below full")
	}
	if !client.Called("EditChannel") {
		t.Errorf("expected EditChannel to be called when participant count drops below full")
	}
}

func TestUpdateThreadName_NotFinalizedIfTBD(t *testing.T) {
	for _, coopID := range []string{"tbd", "+2", "-1"} {
		contract := &Contract{
			ContractHash: "test-contract-" + coopID,
			ContractID:   "test-contract",
			CoopID:       coopID,
			CoopSize:     2,
			State:        ContractStateSignup,
			Location: []*LocationData{{
				GuildID:   "guild1",
				ChannelID: "thread1",
			}},
			Boosters: map[string]*Booster{
				"u1": {UserID: "u1"},
				"u2": {UserID: "u2"},
			},
		}
		client := dctest.New().
			WithGuild("guild1", "Guild 1").
			WithThread("thread1", "guild1", "parent1", "Old Thread Name")

		UpdateThreadName(client, contract)
		if contract.ThreadRenameFinalized {
			t.Errorf("expected contract.ThreadRenameFinalized to be false when CoopID is %q", coopID)
		}
	}
}

func TestUpdateThreadName_NotFinalizedIfPrediction(t *testing.T) {
	contract := &Contract{
		ContractHash:     "test-contract-predicted",
		ContractID:       "monday-2026-09-23",
		CoopID:           "test-coop",
		CoopSize:         2,
		PredictionSignup: true,
		State:            ContractStateSignup,
		Location: []*LocationData{{
			GuildID:   "guild1",
			ChannelID: "thread1",
		}},
		Boosters: map[string]*Booster{
			"u1": {UserID: "u1"},
			"u2": {UserID: "u2"},
		},
	}
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread1", "guild1", "parent1", "Old Thread Name")

	UpdateThreadName(client, contract)
	if contract.ThreadRenameFinalized {
		t.Errorf("expected contract.ThreadRenameFinalized to be false for predicted signup")
	}
}

func TestUpdateThreadName_RateLimitDebounce(t *testing.T) {
	contract := &Contract{
		ContractHash: "test-contract-debounce",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		State:        ContractStateSignup,
		Location: []*LocationData{{
			GuildID:   "guild1",
			ChannelID: "thread1",
		}},
	}
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread1", "guild1", "parent1", "Old Name")

	UpdateThreadName(client, contract)
	if !client.Called("EditChannel") {
		t.Fatalf("expected initial EditChannel call")
	}

	// Immediately calling it again with a different desired name while on cooldown
	contract.Boosters = map[string]*Booster{"u1": {UserID: "u1"}}
	client.ResetCalls()

	UpdateThreadName(client, contract)
	if client.Called("EditChannel") {
		t.Errorf("expected EditChannel NOT to be called immediately while on cooldown")
	}
	contract.mutex.Lock()
	if contract.renameTimer == nil {
		t.Errorf("expected renameTimer to be scheduled")
	} else {
		contract.renameTimer.Stop()
		contract.renameTimer = nil
	}
	contract.mutex.Unlock()
}

func TestJoinContract_IntermediateJoinRenamesAndReachingFullFinalizes(t *testing.T) {
	contract := &Contract{
		ContractHash: "test-hash-join-rename",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     3,
		State:        ContractStateSignup,
		CreatorID:    []string{"creator1"},
		Order:        []string{"creator1"},
		Boosters: map[string]*Booster{
			"creator1": {UserID: "creator1", Name: "Creator", Nick: "Creator"},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "thread-join"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread-join", "guild1", "parent1", "Initial Name").
		WithUser("user2", "farmer2", "Farmer Two").
		WithUser("user3", "farmer3", "Farmer Three")

	// Joining an intermediate slot (2/3) - should trigger EditChannel
	err := JoinContract(client, "guild1", "thread-join", "user2", false)
	if err != nil {
		t.Fatalf("unexpected JoinContract error: %v", err)
	}

	if !client.Called("EditChannel") {
		t.Errorf("expected EditChannel to be called on intermediate join")
	}
	if contract.ThreadRenameFinalized {
		t.Errorf("expected contract.ThreadRenameFinalized to be false for intermediate join")
	}

	// Joining user3 immediately while on cooldown should debounce via timer
	client.ResetCalls()
	err = JoinContract(client, "guild1", "thread-join", "user3", false)
	if err != nil {
		t.Fatalf("unexpected JoinContract error: %v", err)
	}

	// Should not call EditChannel immediately due to cooldown, but should schedule timer
	if client.Called("EditChannel") {
		t.Errorf("expected EditChannel NOT to be called immediately while on cooldown")
	}
	contract.mutex.Lock()
	if contract.renameTimer == nil {
		t.Errorf("expected renameTimer to be scheduled for debounced join update")
	} else {
		contract.renameTimer.Stop()
		contract.renameTimer = nil
	}
	contract.mutex.Unlock()
}

func TestRemoveFarmer_DropsBelowFullRenamesAndUnfinalizes(t *testing.T) {
	contract := &Contract{
		ContractHash:          "test-hash-remove-unfinalize",
		ContractID:            "test-contract",
		CoopID:                "test-coop",
		CoopSize:              2,
		State:                 ContractStateSignup,
		ThreadRenameFinalized: true,
		CreatorID:             []string{"100000000000000001"},
		Order:                 []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Creator", Nick: "Creator"},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2"},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "thread-rem"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread-rem", "guild1", "parent1", "Full Name (FULL)").
		WithUser("100000000000000002", "farmer2", "Farmer Two")

	err := RemoveFarmerByMention(client, "guild1", "thread-rem", "100000000000000002", "<@100000000000000002>")
	if err != nil {
		t.Fatalf("unexpected RemoveFarmerByMention error: %v", err)
	}

	if contract.ThreadRenameFinalized {
		t.Errorf("expected ThreadRenameFinalized to be false after dropping below full")
	}
	if !client.Called("EditChannel") {
		t.Errorf("expected EditChannel to be called to update thread name after dropping below full")
	}
}

func TestChangeContractIDs_CoopIDAndContractIDRename(t *testing.T) {
	contract := &Contract{
		ContractHash:          "test-hash-change-ids",
		ContractID:            "test-contract",
		CoopID:                "test-coop",
		CoopSize:              2,
		State:                 ContractStateSignup,
		ThreadRenameFinalized: true,
		CreatorID:             []string{"100000000000000001"},
		Order:                 []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Creator", Nick: "Creator"},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2"},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "thread-change"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread-change", "guild1", "parent1", "Old Name").
		WithUser("100000000000000001", "creator", "Creator")

	// Changing coopID should reset finalization and trigger EditChannel
	_, err := ChangeContractIDs(client, "guild1", "thread-change", "100000000000000001", "", "new-coop", "")
	if err != nil {
		t.Fatalf("unexpected ChangeContractIDs error: %v", err)
	}

	if !client.Called("EditChannel") {
		t.Errorf("expected EditChannel to be called when coopID changes")
	}
	edits := client.CallsTo("EditChannel")
	if len(edits) > 0 && !strings.Contains(edits[0].Args[1], "new-coop") {
		t.Errorf("expected EditChannel to have new-coop, got %v", edits[0].Args[1])
	}
}

func TestStartContractBoosting_TriggersThreadRename(t *testing.T) {
	contract := &Contract{
		ContractHash: "test-hash-start-boosting",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		Style:        ContractFlagFastrun,
		State:        ContractStateSignup,
		CreatorID:    []string{"100000000000000001"},
		Order:        []string{"100000000000000001"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Creator", Nick: "Creator"},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "thread-start"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread-start", "guild1", "parent1", "Signup Name").
		WithUser("100000000000000001", "creator", "Creator")

	err := StartContractBoosting(client, "guild1", "thread-start", "100000000000000001")
	if err != nil {
		t.Fatalf("unexpected StartContractBoosting error: %v", err)
	}

	if !client.Called("EditChannel") {
		t.Errorf("expected EditChannel to be called when contract starts boosting")
	}
}

func TestAutoUpdateThreadName_PredictedContracts(t *testing.T) {
	testCases := []struct {
		name         string
		contract     *Contract
		shouldRename bool
	}{
		{
			name: "active prediction signup",
			contract: &Contract{
				ContractHash:     "test-pred-active",
				ContractID:       "monday-2026-09-23",
				CoopID:           "test-coop",
				CoopSize:         2,
				PredictionSignup: true,
				State:            ContractStateSignup,
				Location:         []*LocationData{{GuildID: "guild1", ChannelID: "thread-pred-1"}},
				Boosters:         map[string]*Booster{"u1": {UserID: "u1"}},
			},
			shouldRename: false,
		},
		{
			name: "was predicted contract",
			contract: &Contract{
				ContractHash:         "test-pred-past",
				ContractID:           "live-contract-id",
				CoopID:               "test-coop",
				CoopSize:             2,
				PredictionSignup:     false,
				WasPredictedContract: true,
				State:                ContractStateSignup,
				Location:             []*LocationData{{GuildID: "guild1", ChannelID: "thread-pred-2"}},
				Boosters:             map[string]*Booster{"u1": {UserID: "u1"}},
			},
			shouldRename: true,
		},
		{
			name: "predictions list populated",
			contract: &Contract{
				ContractHash:    "test-pred-list",
				ContractID:      "live-contract-id",
				CoopID:          "test-coop",
				CoopSize:        2,
				PredictionsList: []string{"contract-1"},
				State:           ContractStateSignup,
				Location:        []*LocationData{{GuildID: "guild1", ChannelID: "thread-pred-3"}},
				Boosters:        map[string]*Booster{"u1": {UserID: "u1"}},
			},
			shouldRename: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := dctest.New().
				WithGuild("guild1", "Guild 1").
				WithThread(tc.contract.Location[0].ChannelID, "guild1", "parent1", "Original Thread Name")

			AutoUpdateThreadName(client, tc.contract)
			if tc.shouldRename {
				if !client.Called("EditChannel") {
					t.Errorf("expected AutoUpdateThreadName to call EditChannel for %s", tc.name)
				}
			} else {
				if client.Called("EditChannel") {
					t.Errorf("expected AutoUpdateThreadName NOT to call EditChannel for %s", tc.name)
				}
			}
		})
	}
}

func TestJoinContract_PredictedContractDoesNotAutoRename(t *testing.T) {
	contract := &Contract{
		ContractHash:     "test-hash-join-pred",
		ContractID:       "monday-2026-09-23",
		CoopID:           "test-coop",
		CoopSize:         2,
		PredictionSignup: true,
		State:            ContractStateSignup,
		CreatorID:        []string{"creator1"},
		Order:            []string{"creator1"},
		Boosters: map[string]*Booster{
			"creator1": {UserID: "creator1", Name: "Creator", Nick: "Creator"},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "thread-join-pred"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithThread("thread-join-pred", "guild1", "parent1", "Initial Name").
		WithUser("user2", "farmer2", "Farmer Two")

	// Joining to fill the contract to 2/2 (full)
	err := JoinContract(client, "guild1", "thread-join-pred", "user2", false)
	if err != nil {
		t.Fatalf("unexpected JoinContract error: %v", err)
	}

	if client.Called("EditChannel") {
		t.Errorf("expected EditChannel NOT to be called when predicted contract is joined")
	}
}

func TestAddFarmerToContract_MinimumIHR(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("user-without-ihr", "farmer_no_ihr", "Farmer No IHR")

	contract := &Contract{
		ContractHash: "test-hash-ihr-min",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     10,
		State:        ContractStateSignup,
		BoostOrder:   ContractOrderSignup,
		CreatorID:    []string{"creator1"},
		Order:        make([]string, 0),
		Boosters:     make(map[string]*Booster),
		Location:     []*LocationData{{GuildID: "guild1", ChannelID: "channel1"}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	b, err := AddFarmerToContract(client, contract, "guild1", "channel1", "user-without-ihr", ContractOrderSignup, false, false)
	if err != nil {
		t.Fatalf("unexpected error adding farmer: %v", err)
	}
	if b == nil {
		t.Fatalf("expected booster to be created, got nil")
	}
	if b.IHRRate < DefaultLeggyIHR {
		t.Errorf("expected b.IHRRate >= %f, got %f", DefaultLeggyIHR, b.IHRRate)
	}
}

func TestRemoveFarmerByMention_CollapsesEditsWithWaitlist(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("100000000000000001", "farmer1", "Farmer One").
		WithUser("100000000000000002", "farmer2", "Farmer Two").
		WithUser("100000000000000003", "farmer3", "Farmer Three")

	contract := &Contract{
		ContractHash: "test-hash-remove-waitlist",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     2,
		State:        ContractStateSignup,
		BoostOrder:   ContractOrderSignup,
		CreatorID:    []string{"100000000000000001"},
		Order:        []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Nick: "farmer1"},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2"},
		},
		WaitlistBoosters: []string{"100000000000000003"},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1", ListMsgID: "msg-list-1", ReactionID: "msg-rx-1"},
		},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client.ResetCalls()

	err := RemoveFarmerByMention(client, "guild1", "channel1", "100000000000000002", "<@100000000000000002>")
	if err != nil {
		t.Fatalf("unexpected error removing farmer: %v", err)
	}

	if slices.Contains(contract.Order, "100000000000000002") {
		t.Errorf("expected user2 to be removed from Order")
	}
	if !slices.Contains(contract.Order, "100000000000000003") {
		t.Errorf("expected user3 from waitlist to be in Order")
	}
	if len(contract.WaitlistBoosters) != 0 {
		t.Errorf("expected WaitlistBoosters to be empty, got %v", contract.WaitlistBoosters)
	}

	listEdits := 0
	rxEdits := 0
	for _, call := range client.AllCalls() {
		if call.Method == "EditMessage" {
			if len(call.Args) > 1 {
				switch call.Args[1] {
				case "msg-list-1":
					listEdits++
				case "msg-rx-1":
					rxEdits++
				}
			}
		}
	}

	if listEdits != 1 {
		t.Errorf("expected exactly 1 list message edit, got %d", listEdits)
	}
	if rxEdits != 0 {
		t.Errorf("expected 0 reaction message edits when waitlist keeps contract full, got %d", rxEdits)
	}
}

func TestRemoveFarmerByMention_MultipleLocationsNoN2(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel-1").
		WithChannel("channel2", "guild1", "contract-channel-2").
		WithUser("100000000000000001", "farmer1", "Farmer One").
		WithUser("100000000000000002", "farmer2", "Farmer Two")

	contract := &Contract{
		ContractHash: "test-hash-remove-multiloc",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		State:        ContractStateSignup,
		BoostOrder:   ContractOrderSignup,
		CreatorID:    []string{"100000000000000001"},
		Order:        []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Nick: "farmer1"},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2"},
		},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1", ListMsgID: "msg-list-1", ReactionID: "msg-rx-1"},
			{GuildID: "guild1", ChannelID: "channel2", ListMsgID: "msg-list-2", ReactionID: "msg-rx-2"},
		},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client.ResetCalls()

	err := RemoveFarmerByMention(client, "guild1", "channel1", "100000000000000002", "<@100000000000000002>")
	if err != nil {
		t.Fatalf("unexpected error removing farmer: %v", err)
	}

	ch1Edits := 0
	ch2Edits := 0
	for _, call := range client.AllCalls() {
		if call.Method == "EditMessage" {
			if len(call.Args) > 1 {
				switch call.Args[1] {
				case "msg-list-1":
					ch1Edits++
				case "msg-list-2":
					ch2Edits++
				}
			}
		}
	}

	if ch1Edits != 1 {
		t.Errorf("expected exactly 1 edit for channel 1, got %d", ch1Edits)
	}
	if ch2Edits != 1 {
		t.Errorf("expected exactly 1 edit for channel 2, got %d", ch2Edits)
	}
}

func TestRemoveFarmerByMention_FullToNotFullEditsSignup(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("100000000000000001", "farmer1", "Farmer One").
		WithUser("100000000000000002", "farmer2", "Farmer Two")

	contract := &Contract{
		ContractHash: "test-hash-remove-fulltonotfull",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     2,
		State:        ContractStateSignup,
		BoostOrder:   ContractOrderSignup,
		CreatorID:    []string{"100000000000000001"},
		Order:        []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Nick: "farmer1"},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2"},
		},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1", ListMsgID: "msg-list-1", ReactionID: "msg-rx-1"},
		},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client.ResetCalls()

	err := RemoveFarmerByMention(client, "guild1", "channel1", "100000000000000002", "<@100000000000000002>")
	if err != nil {
		t.Fatalf("unexpected error removing farmer: %v", err)
	}

	listEdits := 0
	rxEdits := 0
	for _, call := range client.AllCalls() {
		if call.Method == "EditMessage" {
			if len(call.Args) > 1 {
				switch call.Args[1] {
				case "msg-list-1":
					listEdits++
				case "msg-rx-1":
					rxEdits++
				}
			}
		}
	}

	if listEdits != 1 {
		t.Errorf("expected exactly 1 list message edit, got %d", listEdits)
	}
	if rxEdits != 1 {
		t.Errorf("expected exactly 1 reaction message edit when transitioning from full to not full, got %d", rxEdits)
	}
}

func TestRemoveFarmerByMention_NonFullDoesNotEditReaction(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("100000000000000001", "farmer1", "Farmer One").
		WithUser("100000000000000002", "farmer2", "Farmer Two")

	contract := &Contract{
		ContractHash: "test-hash-remove-nonfull",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		State:        ContractStateSignup,
		BoostOrder:   ContractOrderSignup,
		CreatorID:    []string{"100000000000000001"},
		Order:        []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Nick: "farmer1"},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2"},
		},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1", ListMsgID: "msg-list-1", ReactionID: "msg-rx-1"},
		},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	client.ResetCalls()

	err := RemoveFarmerByMention(client, "guild1", "channel1", "100000000000000002", "<@100000000000000002>")
	if err != nil {
		t.Fatalf("unexpected error removing farmer: %v", err)
	}

	listEdits := 0
	rxEdits := 0
	for _, call := range client.AllCalls() {
		if call.Method == "EditMessage" {
			if len(call.Args) > 1 {
				switch call.Args[1] {
				case "msg-list-1":
					listEdits++
				case "msg-rx-1":
					rxEdits++
				}
			}
		}
	}

	if listEdits != 1 {
		t.Errorf("expected exactly 1 list message edit, got %d", listEdits)
	}
	if rxEdits != 0 {
		t.Errorf("expected 0 reaction message edits when non-full contract has a member leave, got %d", rxEdits)
	}
}

func TestDrawBoostList_BoosterTValCalculation(t *testing.T) {
	startTime := time.Now().Add(-1 * time.Hour)
	contract := &Contract{
		ContractHash:      "test-hash-tval",
		ContractID:        "test-contract",
		CoopID:            "test-coop",
		CoopSize:          2,
		State:             ContractStateBanker,
		PlayStyle:         ContractPlaystyleFastrun,
		StartTime:         startTime,
		EstimatedDuration: 4 * time.Hour,
		MinutesPerToken:   60,
		CreatorID:         []string{"100000000000000001"},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1"},
		},
		Order: []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Mention: "<@100000000000000001>"},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Mention: "<@100000000000000002>"},
		},
		Banker: BankerInfo{
			CurrentBanker: "100000000000000001",
		},
		TokenLog: []ei.TokenUnitLog{
			{
				FromUserID: "100000000000000002",
				ToUserID:   "100000000000000001",
				Quantity:   4,
				Time:       startTime.Add(10 * time.Minute),
			},
			{
				FromUserID: "100000000000000001",
				ToUserID:   "100000000000000002",
				Quantity:   5,
				Time:       startTime.Add(20 * time.Minute),
			},
		},
	}

	components := DrawBoostList(contract)
	if len(components) == 0 {
		t.Fatalf("expected non-empty components")
	}

	received, sent, tvalByUser, _ := buildTokenTotalsFromLog(contract)
	if received["100000000000000002"] != 5 || sent["100000000000000002"] != 4 {
		t.Errorf("farmer2 token counts: received=%d sent=%d, want received=5 sent=4", received["100000000000000002"], sent["100000000000000002"])
	}

	// Farmer2 sent 4 tokens early, received 5 tokens later. Delta should be negative (net receiver) but accurate float (~ -0.8 to -1.0)
	if tvalByUser["100000000000000002"] >= 0 {
		t.Errorf("expected negative delta tval for farmer2 who received more tokens than sent, got %f", tvalByUser["100000000000000002"])
	}
	if tvalByUser["100000000000000001"] <= 0 {
		t.Errorf("expected positive delta tval for farmer1 who sent more tokens than received, got %f", tvalByUser["100000000000000001"])
	}
}

func TestAddFarmerToContract_AutoLinkAlts(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("userMain", "mainUser", "Main User").
		WithUser("userAlt", "altUser", "Alt User")

	mainID := "userMain"
	altID := "userAlt"
	guestAlt := "GuestAlt"

	farmerstate.SetMiscSettingString(altID, "AltController", mainID)
	farmerstate.SetMiscSettingString(guestAlt, "AltController", mainID)
	_ = farmerstate.AddActAsLink(mainID, altID)
	_ = farmerstate.AddActAsLink(mainID, guestAlt)
	defer func() {
		_ = farmerstate.RemoveActAsLink(mainID, altID)
		_ = farmerstate.RemoveActAsLink(mainID, guestAlt)
	}()

	contract := &Contract{
		ContractHash: "test-hash-autolink",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     10,
		State:        ContractStateSignup,
		CreatorID:    []string{mainID},
		Order:        make([]string, 0),
		Boosters:     make(map[string]*Booster),
		Location:     []*LocationData{{GuildID: "guild1", ChannelID: "channel1"}},
	}
	Contracts[contract.ContractHash] = contract
	defer delete(Contracts, contract.ContractHash)

	// 1. Add main user first
	mainB, err := AddFarmerToContract(client, contract, "guild1", "channel1", mainID, ContractOrderSignup, true, false)
	if err != nil || mainB == nil {
		t.Fatalf("failed to add main user: %v", err)
	}

	// 2. Add alt user when main user is already in contract
	altB, err := AddFarmerToContract(client, contract, "guild1", "channel1", altID, ContractOrderSignup, false, false)
	if err != nil || altB == nil {
		t.Fatalf("failed to add alt user: %v", err)
	}

	if altB.AltController != mainID {
		t.Errorf("altB.AltController = %q, want %q", altB.AltController, mainID)
	}
	if !slices.Contains(mainB.Alts, altID) {
		t.Errorf("mainB.Alts %v does not contain %q", mainB.Alts, altID)
	}

	// 3. Add guest alt by name when main user is in contract
	guestB, err := AddFarmerToContract(client, contract, "guild1", "channel1", guestAlt, ContractOrderSignup, false, false)
	if err != nil || guestB == nil {
		t.Fatalf("failed to add guest alt: %v", err)
	}

	if guestB.AltController != mainID {
		t.Errorf("guestB.AltController = %q, want %q", guestB.AltController, mainID)
	}
	if !slices.Contains(mainB.Alts, guestAlt) {
		t.Errorf("mainB.Alts %v does not contain %q", mainB.Alts, guestAlt)
	}

	// 4. Test reverse order: alt joins first, then main joins
	contractReverse := &Contract{
		ContractHash: "test-hash-autolink-reverse",
		ContractID:   "test-contract-rev",
		CoopID:       "test-coop-rev",
		CoopSize:     10,
		State:        ContractStateSignup,
		CreatorID:    []string{"creatorX"},
		Order:        make([]string, 0),
		Boosters:     make(map[string]*Booster),
		Location:     []*LocationData{{GuildID: "guild1", ChannelID: "channel1"}},
	}
	Contracts[contractReverse.ContractHash] = contractReverse
	defer delete(Contracts, contractReverse.ContractHash)

	// Add alt first
	altFirst, err := AddFarmerToContract(client, contractReverse, "guild1", "channel1", altID, ContractOrderSignup, false, false)
	if err != nil || altFirst == nil {
		t.Fatalf("failed to add alt user first: %v", err)
	}
	if altFirst.AltController != "" {
		t.Errorf("altFirst.AltController should be empty before main joins, got %q", altFirst.AltController)
	}

	// Now add main
	mainSecond, err := AddFarmerToContract(client, contractReverse, "guild1", "channel1", mainID, ContractOrderSignup, false, false)
	if err != nil || mainSecond == nil {
		t.Fatalf("failed to add main user second: %v", err)
	}

	if altFirst.AltController != mainID {
		t.Errorf("after main joined, altFirst.AltController = %q, want %q", altFirst.AltController, mainID)
	}
	if !slices.Contains(mainSecond.Alts, altID) {
		t.Errorf("mainSecond.Alts %v does not contain %q", mainSecond.Alts, altID)
	}
}

func TestRemoveFarmerByMention_CurrentBoosterLeavesPicksNext(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("100000000000000001", "farmer1", "Farmer One").
		WithUser("100000000000000002", "farmer2", "Farmer Two").
		WithUser("100000000000000003", "farmer3", "Farmer Three")

	contract := &Contract{
		ContractHash:         "test-hash-current-booster-leaves",
		ContractID:           "test-contract",
		CoopID:               "test-coop",
		CoopSize:             3,
		State:                ContractStateFastrun,
		BoostOrder:           ContractOrderSignup,
		CreatorID:            []string{"100000000000000001"},
		CurrentBoosterUserID: "100000000000000002",
		BoostPosition:        1,
		Order:                []string{"100000000000000001", "100000000000000002", "100000000000000003"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Nick: "farmer1", Mention: "<@100000000000000001>", BoostState: BoostStateBoosted},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2", Mention: "<@100000000000000002>", BoostState: BoostStateTokenTime},
			"100000000000000003": {UserID: "100000000000000003", Name: "Farmer Three", Nick: "farmer3", Mention: "<@100000000000000003>", BoostState: BoostStateUnboosted},
		},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1", ListMsgID: "msg-list-1"},
		},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	err := RemoveFarmerByMention(client, "guild1", "channel1", "100000000000000002", "<@100000000000000002>")
	if err != nil {
		t.Fatalf("unexpected error removing farmer: %v", err)
	}

	if slices.Contains(contract.Order, "100000000000000002") {
		t.Errorf("expected user2 to be removed from Order")
	}
	if contract.Boosters["100000000000000002"] != nil {
		t.Errorf("expected user2 to be removed from Boosters map")
	}

	// Next booster (user3) should now be active booster
	if got := contract.currentBoosterID(); got != "100000000000000003" {
		t.Errorf("currentBoosterID = %q, want %q", got, "100000000000000003")
	}
	if contract.Boosters["100000000000000003"].BoostState != BoostStateTokenTime {
		t.Errorf("user3 BoostState = %v, want BoostStateTokenTime", contract.Boosters["100000000000000003"].BoostState)
	}
	if contract.State != ContractStateFastrun {
		t.Errorf("contract.State = %v, want ContractStateFastrun", contract.State)
	}
}

func TestRemoveFarmerByMention_CurrentBoosterLeavesNoNextBooster(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("100000000000000001", "farmer1", "Farmer One").
		WithUser("100000000000000002", "farmer2", "Farmer Two")

	contract := &Contract{
		ContractHash:         "test-hash-current-booster-leaves-nonext",
		ContractID:           "test-contract",
		CoopID:               "test-coop",
		CoopSize:             3,
		State:                ContractStateFastrun,
		BoostOrder:           ContractOrderSignup,
		CreatorID:            []string{"100000000000000001"},
		CurrentBoosterUserID: "100000000000000002",
		BoostPosition:        1,
		Order:                []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Nick: "farmer1", Mention: "<@100000000000000001>", BoostState: BoostStateBoosted},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2", Mention: "<@100000000000000002>", BoostState: BoostStateTokenTime},
		},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1", ListMsgID: "msg-list-1"},
		},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	err := RemoveFarmerByMention(client, "guild1", "channel1", "100000000000000002", "<@100000000000000002>")
	if err != nil {
		t.Fatalf("unexpected error removing farmer: %v", err)
	}

	if got := contract.currentBoosterID(); got != "" {
		t.Errorf("currentBoosterID = %q, want empty string", got)
	}
	// Since CoopSize is 3 but len(Order) is 1, state should be ContractStateWaiting
	if contract.State != ContractStateWaiting {
		t.Errorf("contract.State = %v, want ContractStateWaiting", contract.State)
	}
}

func TestRemoveFarmerByMention_CurrentBoosterLeavesCompletesWhenFull(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("100000000000000001", "farmer1", "Farmer One").
		WithUser("100000000000000002", "farmer2", "Farmer Two")

	contract := &Contract{
		ContractHash:         "test-hash-current-booster-leaves-complete",
		ContractID:           "test-contract",
		CoopID:               "test-coop",
		CoopSize:             1,
		State:                ContractStateFastrun,
		BoostOrder:           ContractOrderSignup,
		CreatorID:            []string{"100000000000000001"},
		CurrentBoosterUserID: "100000000000000002",
		BoostPosition:        1,
		Order:                []string{"100000000000000001", "100000000000000002"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Nick: "farmer1", Mention: "<@100000000000000001>", BoostState: BoostStateBoosted},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2", Mention: "<@100000000000000002>", BoostState: BoostStateTokenTime},
		},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1", ListMsgID: "msg-list-1"},
		},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	err := RemoveFarmerByMention(client, "guild1", "channel1", "100000000000000002", "<@100000000000000002>")
	if err != nil {
		t.Fatalf("unexpected error removing farmer: %v", err)
	}

	if got := contract.currentBoosterID(); got != "" {
		t.Errorf("currentBoosterID = %q, want empty string", got)
	}
	// Since CoopSize is 1 and len(Order) is 1 (user1 is boosted), state should be ContractStateCompleted
	if contract.State != ContractStateCompleted {
		t.Errorf("contract.State = %v, want ContractStateCompleted", contract.State)
	}
}

func TestRemoveFarmerByMention_NonActiveBoosterLeavesDoesNotAffectCurrent(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("100000000000000001", "farmer1", "Farmer One").
		WithUser("100000000000000002", "farmer2", "Farmer Two").
		WithUser("100000000000000003", "farmer3", "Farmer Three")

	contract := &Contract{
		ContractHash:         "test-hash-nonactive-booster-leaves",
		ContractID:           "test-contract",
		CoopID:               "test-coop",
		CoopSize:             3,
		State:                ContractStateFastrun,
		BoostOrder:           ContractOrderSignup,
		CreatorID:            []string{"100000000000000001"},
		CurrentBoosterUserID: "100000000000000002",
		BoostPosition:        1,
		Order:                []string{"100000000000000001", "100000000000000002", "100000000000000003"},
		Boosters: map[string]*Booster{
			"100000000000000001": {UserID: "100000000000000001", Name: "Farmer One", Nick: "farmer1", Mention: "<@100000000000000001>", BoostState: BoostStateBoosted},
			"100000000000000002": {UserID: "100000000000000002", Name: "Farmer Two", Nick: "farmer2", Mention: "<@100000000000000002>", BoostState: BoostStateTokenTime},
			"100000000000000003": {UserID: "100000000000000003", Name: "Farmer Three", Nick: "farmer3", Mention: "<@100000000000000003>", BoostState: BoostStateUnboosted},
		},
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1", ListMsgID: "msg-list-1"},
		},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	// User 3 (unboosted, not currently boosting) leaves
	err := RemoveFarmerByMention(client, "guild1", "channel1", "100000000000000003", "<@100000000000000003>")
	if err != nil {
		t.Fatalf("unexpected error removing farmer: %v", err)
	}

	if slices.Contains(contract.Order, "100000000000000003") {
		t.Errorf("expected user3 to be removed from Order")
	}

	// Current booster should still be user2
	if got := contract.currentBoosterID(); got != "100000000000000002" {
		t.Errorf("currentBoosterID = %q, want %q", got, "100000000000000002")
	}
	if contract.Boosters["100000000000000002"].BoostState != BoostStateTokenTime {
		t.Errorf("user2 BoostState = %v, want BoostStateTokenTime", contract.Boosters["100000000000000002"].BoostState)
	}
	if contract.State != ContractStateFastrun {
		t.Errorf("contract.State = %v, want ContractStateFastrun", contract.State)
	}
}

func TestAddFarmerToContract_EscapesMarkdownCharacters(t *testing.T) {
	client := dctest.New().
		WithGuild("guild1", "Guild 1").
		WithChannel("channel1", "guild1", "contract-channel").
		WithUser("100000000000000091", "lil_lashes_", "lil_lashes_").
		WithMember("guild1", "100000000000000091", "lil_lashes_", 0).
		WithUser("100000000000000092", "star_player*", "star_player*")

	contract := &Contract{
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		ContractHash: "test-hash-markdown",
		Location: []*LocationData{
			{GuildID: "guild1", ChannelID: "channel1"},
		},
		CreatorID: []string{"creator-user"},
		Order:     []string{},
		Boosters:  make(map[string]*Booster),
		CoopSize:  10,
		State:     ContractStateSignup,
	}

	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	b1, err := AddFarmerToContract(client, contract, "guild1", "channel1", "100000000000000091", ContractOrderSignup, false, false)
	if err != nil || b1 == nil {
		t.Fatalf("AddFarmerToContract failed for user 1: %v", err)
	}

	if b1.Nick != `lil\_lashes\_` {
		t.Errorf("b1.Nick = %q, want %q", b1.Nick, `lil\_lashes\_`)
	}
	if b1.DisplayName() != `lil\_lashes\_` {
		t.Errorf("b1.DisplayName() = %q, want %q", b1.DisplayName(), `lil\_lashes\_`)
	}

	b2, err := AddFarmerToContract(client, contract, "guild1", "channel1", "100000000000000092", ContractOrderSignup, false, false)
	if err != nil || b2 == nil {
		t.Fatalf("AddFarmerToContract failed for user 2: %v", err)
	}

	if b2.Nick != `star\_player\*` {
		t.Errorf("b2.Nick = %q, want %q", b2.Nick, `star\_player\*`)
	}
	if b2.DisplayName() != `star\_player\*` {
		t.Errorf("b2.DisplayName() = %q, want %q", b2.DisplayName(), `star\_player\*`)
	}
}

func TestAddFarmerToContract_ActAsAddsMainControllerToGroup(t *testing.T) {
	oldDelay := manualAddThreadMemberDelay
	manualAddThreadMemberDelay = 10 * time.Millisecond
	defer func() { manualAddThreadMemberDelay = oldDelay }()

	mainID := "100000000000000101"
	altID := "100000000000000102"
	_ = farmerstate.AddActAsLink(mainID, altID)
	defer func() { _ = farmerstate.RemoveActAsLink(mainID, altID) }()
	_ = farmerstate.SetActAsSwitch(mainID, "thread-actas", altID, time.Now().Add(1*time.Hour))
	defer func() { _ = farmerstate.ClearActAsSwitch(mainID, "thread-actas") }()

	client := dctest.New()
	contract := &Contract{
		ContractHash: "test-hash-actas-group",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		State:        ContractStateFastrun,
		Style:        ContractStyleFastrun,
		CreatorID:    []string{"100000000000000100"},
		Boosters:     make(map[string]*Booster),
		Location: []*LocationData{{
			GuildID:           "guild1",
			ChannelID:         "thread-actas",
			GuildContractRole: GuildRole{ID: "role-actas"},
		}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	_, err := AddFarmerToContract(client, contract, "guild1", "thread-actas", altID, ContractOrderSignup, false, false)
	if err != nil {
		t.Fatalf("AddFarmerToContract failed: %v", err)
	}

	var addedMainThread, addedAltThread, addedMainRole bool
	deadline := time.Now().Add(1 * time.Second)
	for time.Now().Before(deadline) {
		addedMainThread, addedAltThread, addedMainRole = false, false, false
		for _, call := range client.AllCalls() {
			if call.Method == "AddThreadMember" && len(call.Args) >= 2 && call.Args[0] == "thread-actas" {
				if call.Args[1] == mainID {
					addedMainThread = true
				}
				if call.Args[1] == altID {
					addedAltThread = true
				}
			}
			if call.Method == "AddGuildMemberRole" && len(call.Args) >= 3 && call.Args[0] == "guild1" && call.Args[2] == "role-actas" {
				if call.Args[1] == mainID {
					addedMainRole = true
				}
			}
		}
		if addedMainThread && addedAltThread && addedMainRole {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if !addedMainThread {
		t.Errorf("expected AddThreadMember for main controller %s, calls: %v", mainID, client.AllCalls())
	}
	if !addedAltThread {
		t.Errorf("expected AddThreadMember for alt %s, calls: %v", altID, client.AllCalls())
	}
	if !addedMainRole {
		t.Errorf("expected AddGuildMemberRole for main controller %s, calls: %v", mainID, client.AllCalls())
	}
}

func TestAddFarmerToContract_LinkedAltWithoutActAsDoesNotAddMainController(t *testing.T) {
	oldDelay := manualAddThreadMemberDelay
	manualAddThreadMemberDelay = 10 * time.Millisecond
	defer func() { manualAddThreadMemberDelay = oldDelay }()

	mainID := "100000000000000111"
	altID := "100000000000000112"
	_ = farmerstate.AddActAsLink(mainID, altID)
	defer func() { _ = farmerstate.RemoveActAsLink(mainID, altID) }()

	client := dctest.New()
	contract := &Contract{
		ContractHash: "test-hash-no-actas-group",
		ContractID:   "test-contract",
		CoopID:       "test-coop",
		CoopSize:     5,
		State:        ContractStateFastrun,
		Style:        ContractStyleFastrun,
		CreatorID:    []string{"100000000000000100"},
		Boosters:     make(map[string]*Booster),
		Location: []*LocationData{{
			GuildID:           "guild1",
			ChannelID:         "thread-no-actas",
			GuildContractRole: GuildRole{ID: "role-no-actas"},
		}},
	}
	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	_, err := AddFarmerToContract(client, contract, "guild1", "thread-no-actas", altID, ContractOrderSignup, false, false)
	if err != nil {
		t.Fatalf("AddFarmerToContract failed: %v", err)
	}

	time.Sleep(50 * time.Millisecond)

	var addedMainThread, addedAltThread, addedMainRole, addedAltRole bool
	for _, call := range client.AllCalls() {
		if call.Method == "AddThreadMember" && len(call.Args) >= 2 && call.Args[0] == "thread-no-actas" {
			if call.Args[1] == mainID {
				addedMainThread = true
			}
			if call.Args[1] == altID {
				addedAltThread = true
			}
		}
		if call.Method == "AddGuildMemberRole" && len(call.Args) >= 3 && call.Args[0] == "guild1" && call.Args[2] == "role-no-actas" {
			if call.Args[1] == mainID {
				addedMainRole = true
			}
			if call.Args[1] == altID {
				addedAltRole = true
			}
		}
	}

	if addedMainThread {
		t.Errorf("did not expect AddThreadMember for main controller %s without /act-as, calls: %v", mainID, client.AllCalls())
	}
	if addedMainRole {
		t.Errorf("did not expect AddGuildMemberRole for main controller %s without /act-as, calls: %v", mainID, client.AllCalls())
	}
	if !addedAltThread {
		t.Errorf("expected AddThreadMember for alt %s, calls: %v", altID, client.AllCalls())
	}
	if !addedAltRole {
		t.Errorf("expected AddGuildMemberRole for alt %s, calls: %v", altID, client.AllCalls())
	}
}

func TestBoosting_SkipsNilBoosterInOrder(t *testing.T) {
	client := dctest.New()
	contract := &Contract{
		ContractHash:         "test-boosting-nil-order",
		ContractID:           "test-contract",
		CoopID:               "test-coop",
		CoopSize:             3,
		State:                ContractStateBanker,
		StartTime:            time.Now().Add(-5 * time.Minute),
		EstimatedDuration:    time.Hour,
		Order:                []string{"userA", "missing-user", "userB"},
		CurrentBoosterUserID: "userA",
		Location: []*LocationData{{
			GuildID:   "guild1",
			ChannelID: "thread-boosting-nil",
		}},
		Boosters: map[string]*Booster{
			"userA": {
				UserID:     "userA",
				Nick:       "UserA",
				Mention:    "<@userA>",
				BoostState: BoostStateTokenTime,
				StartTime:  time.Now().Add(-1 * time.Minute),
			},
			"userB": {
				UserID:     "userB",
				Nick:       "UserB",
				Mention:    "<@userB>",
				BoostState: BoostStateUnboosted,
			},
		},
	}

	ContractsMutex.Lock()
	Contracts[contract.ContractHash] = contract
	ContractsMutex.Unlock()
	defer func() {
		ContractsMutex.Lock()
		delete(Contracts, contract.ContractHash)
		ContractsMutex.Unlock()
	}()

	if err := Boosting(client, "guild1", "thread-boosting-nil"); err != nil {
		t.Fatalf("Boosting returned unexpected error: %v", err)
	}

	if got := contract.Boosters["userA"].BoostState; got != BoostStateBoosted {
		t.Fatalf("expected userA state BoostStateBoosted, got %v", got)
	}
	if got := contract.currentBoosterID(); got != "userB" {
		t.Fatalf("expected current booster to advance to userB, got %q", got)
	}
	if got := contract.Boosters["userB"].BoostState; got != BoostStateTokenTime {
		t.Fatalf("expected userB state BoostStateTokenTime, got %v", got)
	}
}
