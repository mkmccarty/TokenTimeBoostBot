package boost

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

func TestDrawBoostListOutputScenarios(t *testing.T) {
	scenarios := []struct {
		name         string
		totalPlayers int
		currentIdx   int
	}{
		{
			name:         "Compact - 15 Players (Current in middle)",
			totalPlayers: 15,
			currentIdx:   7,
		},
		{
			name:         "Compact - 30 Players (Current near beginning)",
			totalPlayers: 30,
			currentIdx:   2,
		},
		{
			name:         "Compact - 30 Players (Current near end)",
			totalPlayers: 30,
			currentIdx:   28,
		},
		{
			name:         "Large Contract - 60 Players (Current in middle)",
			totalPlayers: 60,
			currentIdx:   30,
		},
	}

	for _, tc := range scenarios {
		t.Run(tc.name, func(t *testing.T) {
			contract := &Contract{
				ContractHash: "test-hash",
				ContractID:   "test-contract",
				CoopID:       "test-coop",
				State:        ContractStateWaiting,
				Style:        ContractStyleFastrun,
				CreatorID:    []string{"creator-id"},
				Order:        make([]string, tc.totalPlayers),
				Boosters:     make(map[string]*Booster),
				Location:     []*LocationData{{GuildID: "guild1", ChannelID: "channel1"}},
			}

			for i := 0; i < tc.totalPlayers; i++ {
				userID := fmt.Sprintf("user%02d", i)
				contract.Order[i] = userID

				// Determine boost state based on position relative to currentIdx
				boostState := BoostStateUnboosted
				if i < tc.currentIdx {
					boostState = BoostStateBoosted
				} else if i == tc.currentIdx {
					boostState = BoostStateTokenTime
				}

				contract.Boosters[userID] = &Booster{
					UserID:       userID,
					Mention:      fmt.Sprintf("<@%s>", userID),
					Name:         fmt.Sprintf("Farmer%02d", i),
					TokensWanted: 6,
					BoostState:   boostState,
				}
			}

			contract.CurrentBoosterUserID = contract.Order[tc.currentIdx]
			contract.BoostPosition = tc.currentIdx

			components := DrawBoostList(contract)

			var outputBuilder strings.Builder
			fmt.Fprintf(&outputBuilder, "\n=== Scenario: %s ===\n", tc.name)
			fmt.Fprintf(&outputBuilder, "Total Players: %d | Current Active Booster Index: %d (%s)\n", tc.totalPlayers, tc.currentIdx, contract.CurrentBoosterUserID)
			outputBuilder.WriteString("--------------------------------------------------------------------------------\n")
			for _, comp := range components {
				if textDisplay, ok := comp.(dc.TextDisplay); ok {
					outputBuilder.WriteString(textDisplay.Content)
				}
			}
			outputBuilder.WriteString("\n--------------------------------------------------------------------------------\n")

			t.Log(outputBuilder.String())
		})
	}
}

func TestHasRenderableBannerURL(t *testing.T) {
	cases := []struct {
		name string
		url  string
		want bool
	}{
		{name: "absolute https", url: "https://example.com/banners/contract-b.png", want: true},
		{name: "absolute http", url: "http://example.com/banners/contract-b.png", want: true},
		{name: "empty", url: "", want: false},
		{name: "bare filename from unset BannerURL config", url: "farmers-market-2026-b.png", want: false},
		{name: "relative path", url: "/banners/contract-b.png", want: false},
		{name: "scheme without host", url: "https:///contract-b.png", want: false},
		{name: "attachment scheme", url: "attachment://contract-b.png", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasRenderableBannerURL(tc.url); got != tc.want {
				t.Errorf("hasRenderableBannerURL(%q) = %v, want %v", tc.url, got, tc.want)
			}
		})
	}
}

// A contract whose banner URL is not absolute must still draw. Discord rejects
// the entire message when a media gallery item carries an unusable URL, which
// used to leave the boost list unposted whenever the BannerURL config field was
// missing.
func TestDrawBoostListSkipsUnusableBanner(t *testing.T) {
	newContract := func(bannerURL string) *Contract {
		return &Contract{
			ContractHash: "banner-test-hash",
			ContractID:   "banner-test-contract",
			CoopID:       "banner-test-coop",
			Description:  "Banner Test Contract",
			State:        ContractStateSignup,
			Style:        ContractStyleFastrun,
			CreatorID:    []string{"creator-id"},
			BannerURL:    bannerURL,
			Order:        []string{},
			Boosters:     map[string]*Booster{},
			Location:     []*LocationData{{GuildID: "guild1", ChannelID: "channel1"}},
		}
	}

	hasGallery := func(components []dc.LayoutComponent) bool {
		for _, comp := range components {
			if _, ok := comp.(dc.MediaGallery); ok {
				return true
			}
		}
		return false
	}

	if hasGallery(DrawBoostList(newContract("banner-test-contract-b.png"))) {
		t.Error("DrawBoostList included a media gallery for a banner URL that is not absolute")
	}

	if !hasGallery(DrawBoostList(newContract("https://example.com/banners/banner-test-contract-b.png"))) {
		t.Error("DrawBoostList dropped the media gallery for a usable banner URL")
	}
}

func TestDrawBoostListIHRMultiple(t *testing.T) {
	contract := &Contract{
		ContractHash: "ihr-test-hash",
		ContractID:   "ihr-test-contract",
		CoopID:       "ihr-test-coop",
		State:        ContractStateSignup,
		BoostOrder:   ContractOrderIHR,
		CreatorID:    []string{"creator-id"},
		Order:        []string{"u1", "u2", "u3"},
		Boosters: map[string]*Booster{
			"u1": {
				UserID:       "u1",
				Mention:      "<@u1>",
				Name:         "Player1",
				TokensWanted: 6,
				IHRRate:      33480.0, // 4.5x 7440.0 -> 4.5x
			},
			"u2": {
				UserID:       "u2",
				Mention:      "<@u2>",
				Name:         "Player2",
				TokensWanted: 6,
				IHRRate:      7440.0, // 1.0x 7440.0 -> 1x
			},
			"u3": {
				UserID:       "u3",
				Mention:      "<@u3>",
				Name:         "Player3",
				TokensWanted: 6,
				IHRRate:      33628.8, // 4.52x 7440.0 -> 4.52x
			},
		},
		Location: []*LocationData{{GuildID: "guild1", ChannelID: "channel1"}},
	}

	components := DrawBoostList(contract)
	var outputBuilder strings.Builder
	for _, comp := range components {
		if textDisplay, ok := comp.(dc.TextDisplay); ok {
			outputBuilder.WriteString(textDisplay.Content)
		}
	}
	output := outputBuilder.String()

	if !strings.Contains(output, "**IHR:4.5x**") {
		t.Errorf("expected output to contain **IHR:4.5x**, got %q", output)
	}
	if !strings.Contains(output, "**IHR:1x**") {
		t.Errorf("expected output to contain **IHR:1x**, got %q", output)
	}
	if !strings.Contains(output, "**IHR:4.52x**") {
		t.Errorf("expected output to contain **IHR:4.52x**, got %q", output)
	}
}

func TestDrawBoostListIHROmitPrefixLargeContract(t *testing.T) {
	contract := &Contract{
		ContractHash: "ihr-large-hash",
		ContractID:   "ihr-large-contract",
		CoopID:       "ihr-large-coop",
		State:        ContractStateSignup,
		BoostOrder:   ContractOrderIHR,
		CreatorID:    []string{"creator-id"},
		Order:        make([]string, 42),
		Boosters:     make(map[string]*Booster),
		Location:     []*LocationData{{GuildID: "guild1", ChannelID: "channel1"}},
	}

	for i := 0; i < 42; i++ {
		userID := fmt.Sprintf("u%02d", i)
		contract.Order[i] = userID
		ihr := 33480.0 // 4.5x
		if i == 0 {
			ihr = 33628.8 // 4.52x, should drop precision to 4.5x
		}
		contract.Boosters[userID] = &Booster{
			UserID:       userID,
			Mention:      fmt.Sprintf("<@%s>", userID),
			Name:         fmt.Sprintf("Player%02d", i),
			TokensWanted: 6,
			IHRRate:      ihr,
		}
	}

	components := DrawBoostList(contract)
	var outputBuilder strings.Builder
	for _, comp := range components {
		if textDisplay, ok := comp.(dc.TextDisplay); ok {
			outputBuilder.WriteString(textDisplay.Content)
		}
	}
	output := outputBuilder.String()

	if strings.Contains(output, "IHR:") {
		t.Errorf("expected output to omit IHR: prefix when > 40 players, got %q", output)
	}
	if strings.Contains(output, "**4.52x**") {
		t.Errorf("expected output to drop precision and not contain **4.52x**, got %q", output)
	}
	if !strings.Contains(output, "**4.5x**") {
		t.Errorf("expected output to contain **4.5x**, got %q", output)
	}
}

func TestDrawBoostListSignupPrefixNumbers(t *testing.T) {
	createTestContract := func(state int, boostOrder int) *Contract {
		return &Contract{
			ContractHash: "test-hash",
			ContractID:   "test-contract",
			CoopID:       "test-coop",
			State:        state,
			Style:        ContractStyleFastrun,
			BoostOrder:   boostOrder,
			CreatorID:    []string{"u1"},
			Order:        []string{"u1", "u2"},
			Boosters: map[string]*Booster{
				"u1": {
					UserID:       "u1",
					Mention:      "<@u1>",
					Name:         "Player1",
					TokensWanted: 6,
					BoostState:   BoostStateUnboosted,
				},
				"u2": {
					UserID:       "u2",
					Mention:      "<@u2>",
					Name:         "Player2",
					TokensWanted: 6,
					BoostState:   BoostStateUnboosted,
				},
			},
			Location: []*LocationData{{GuildID: "guild1", ChannelID: "channel1"}},
		}
	}

	render := func(c *Contract) string {
		var outputBuilder strings.Builder
		for _, comp := range DrawBoostList(c) {
			if textDisplay, ok := comp.(dc.TextDisplay); ok {
				outputBuilder.WriteString(textDisplay.Content)
			}
		}
		return outputBuilder.String()
	}

	// 1. Signup with standard/default order (ContractOrderSignup) should NOT have numbered prefixes
	signupDefaultOutput := render(createTestContract(ContractStateSignup, ContractOrderSignup))
	if strings.Contains(signupDefaultOutput, " 1 - ") || strings.Contains(signupDefaultOutput, " 2 - ") {
		t.Errorf("expected signup with default order not to contain numbers, got %q", signupDefaultOutput)
	}
	if !strings.Contains(signupDefaultOutput, " -  <@u1>") {
		t.Errorf("expected signup with default order to use bullet/dash prefix, got %q", signupDefaultOutput)
	}

	// 2. Signup with manual order (ContractManualOrder) SHOULD have numbered prefixes
	signupManualOutput := render(createTestContract(ContractStateSignup, ContractManualOrder))
	if !strings.Contains(signupManualOutput, " 1 - ") || !strings.Contains(signupManualOutput, " 2 - ") {
		t.Errorf("expected signup with manual order to contain numbers, got %q", signupManualOutput)
	}

	// 3. Active/Waiting contract with non-manual order SHOULD have numbered prefixes
	activeOutput := render(createTestContract(ContractStateWaiting, ContractOrderSignup))
	if !strings.Contains(activeOutput, " 1 - ") || !strings.Contains(activeOutput, " 2 - ") {
		t.Errorf("expected waiting/active contract to contain numbers, got %q", activeOutput)
	}
}

func TestDrawBoostList_CustomBoostOrderName(t *testing.T) {
	contract := &Contract{
		ContractHash:     "cbo-test-hash",
		ContractID:       "test-cbo",
		CoopID:           "cbo-coop",
		Description:      "Egg Inc Contract",
		State:            ContractStateSignup,
		BoostOrder:       ContractOrderCustom,
		CustomOrderLines: []string{"<IHR", "<DEFL"},
		CustomOrderName:  "Elite Speedrun Preset",
		Order:            []string{"u1"},
		Boosters: map[string]*Booster{
			"u1": {
				UserID:     "u1",
				Mention:    "<@u1>",
				Name:       "Farmer1",
				BoostState: BoostStateUnboosted,
			},
		},
		CreatorID: []string{"u1"},
		Location:  []*LocationData{{GuildID: "g1", ChannelID: "c1"}},
		CoopSize:  5,
	}

	components := DrawBoostList(contract)
	var output strings.Builder
	for _, comp := range components {
		if td, ok := comp.(dc.TextDisplay); ok {
			output.WriteString(td.Content)
		}
	}
	outStr := output.String()
	expectedHeading := "### Custom Boost Ordering is Elite Speedrun Preset"
	if !strings.Contains(outStr, expectedHeading) {
		t.Errorf("expected %q in boost_draw output, got: %s", expectedHeading, outStr)
	}

	// Test fallback to suggested name if CustomOrderName is empty
	contract.CustomOrderName = ""
	components2 := DrawBoostList(contract)
	var output2 strings.Builder
	for _, comp := range components2 {
		if td, ok := comp.(dc.TextDisplay); ok {
			output2.WriteString(td.Content)
		}
	}
	outStr2 := output2.String()
	expectedSuggestedPrefix := "### Custom Boost Ordering is "
	if !strings.Contains(outStr2, expectedSuggestedPrefix) {
		t.Errorf("expected %q in boost_draw output, got: %s", expectedSuggestedPrefix, outStr2)
	}
	if strings.Contains(outStr2, "### Custom Boost Ordering is Custom\n") || strings.Contains(outStr2, "### Boost ordering is Custom\n") {
		t.Errorf("boost_draw should not just say 'Custom', got: %s", outStr2)
	}
}

func TestBooster_DisplayName(t *testing.T) {
	var nilBooster *Booster
	if got := nilBooster.DisplayName(); got != "" {
		t.Errorf("expected empty string for nil booster, got %q", got)
	}

	b := &Booster{UserID: "dummy-user"}
	if got := b.DisplayName(); got != "dummy-user" {
		t.Errorf("expected UserID fallback %q, got %q", "dummy-user", got)
	}

	b.GlobalName = "GlobalName"
	if got := b.DisplayName(); got != "GlobalName" {
		t.Errorf("expected GlobalName %q, got %q", "GlobalName", got)
	}

	b.UserName = "username"
	if got := b.DisplayName(); got != "username" {
		t.Errorf("expected UserName %q, got %q", "username", got)
	}

	b.Name = "MemberName"
	if got := b.DisplayName(); got != "MemberName" {
		t.Errorf("expected Name %q, got %q", "MemberName", got)
	}

	b.Nick = "ServerNick"
	if got := b.DisplayName(); got != "ServerNick" {
		t.Errorf("expected Nick %q, got %q", "ServerNick", got)
	}
}

func TestDrawBoostList_NoBoosterMentions(t *testing.T) {
	contract := &Contract{
		ContractHash: "no-mention-hash",
		ContractID:   "test-no-mention",
		CoopID:       "test-coop",
		State:        ContractStateBanker,
		Style:        ContractStyleFastrun | ContractFlagBanker,
		CreatorID:    []string{"creator-id"},
		Order:        []string{"user1", "user2"},
		Banker: BankerInfo{
			CurrentBanker:      "user2",
			BoostingSinkUserID: "user2",
			PostSinkUserID:     "user2",
		},
		Boosters: map[string]*Booster{
			"user1": {
				UserID:       "user1",
				Mention:      "<@user1>",
				Nick:         "FarmerAlpha",
				TokensWanted: 6,
				BoostState:   BoostStateTokenTime,
			},
			"user2": {
				UserID:       "user2",
				Mention:      "<@user2>",
				Nick:         "FarmerBeta",
				TokensWanted: 6,
				BoostState:   BoostStateUnboosted,
			},
		},
		Location: []*LocationData{{GuildID: "g1", ChannelID: "c1"}},
	}

	components := DrawBoostList(contract)
	var output strings.Builder
	for _, comp := range components {
		if td, ok := comp.(dc.TextDisplay); ok {
			output.WriteString(td.Content)
		}
	}
	content := output.String()

	// Boosters must appear by Nick/Name, never by mention
	if strings.Contains(content, "<@user1>") || strings.Contains(content, "<@user2>") {
		t.Errorf("expected DrawBoostList in active state to not contain booster mentions, got:\n%s", content)
	}
	if !strings.Contains(content, "FarmerAlpha") {
		t.Errorf("expected content to contain %q", "FarmerAlpha")
	}
	if !strings.Contains(content, "FarmerBeta") {
		t.Errorf("expected content to contain %q", "FarmerBeta")
	}

	// Verify that in signup state, DrawBoostList DOES use mentions to bring users into channels
	contract.State = ContractStateSignup
	signupComps := DrawBoostList(contract)
	var signupOutput strings.Builder
	for _, comp := range signupComps {
		if td, ok := comp.(dc.TextDisplay); ok {
			signupOutput.WriteString(td.Content)
		}
	}
	signupContent := signupOutput.String()
	if !strings.Contains(signupContent, "<@user1>") || !strings.Contains(signupContent, "<@user2>") {
		t.Errorf("expected DrawBoostList in signup state to contain booster mentions, got:\n%s", signupContent)
	}

	// Verify that DrawPureBoostList (Grange) does NOT contain booster mentions even during signup
	pureComps := DrawPureBoostList(contract)
	var pureOutput strings.Builder
	for _, comp := range pureComps {
		if td, ok := comp.(dc.TextDisplay); ok {
			pureOutput.WriteString(td.Content)
		}
	}
	pureContent := pureOutput.String()
	if strings.Contains(pureContent, "<@user1>") || strings.Contains(pureContent, "<@user2>") {
		t.Errorf("expected DrawPureBoostList (Grange) to not contain booster mentions, got:\n%s", pureContent)
	}
}

func TestDrawBoostList_EggIncNameSlashSeparator(t *testing.T) {
	farmerstate.SetEggIncName("user1", "EggFarmerOne")
	defer farmerstate.SetEggIncName("user1", "")

	contract := &Contract{
		ContractHash: "slash-test-hash",
		ContractID:   "test-slash",
		CoopID:       "test-coop",
		State:        ContractStateWaiting,
		Style:        ContractStyleFastrun,
		CreatorID:    []string{"creator-id"},
		Order:        []string{"user1"},
		Boosters: map[string]*Booster{
			"user1": {
				UserID:       "user1",
				Mention:      "<@user1>",
				Nick:         "FarmerAlpha",
				TokensWanted: 6,
				BoostState:   BoostStateUnboosted,
			},
		},
		Location: []*LocationData{{GuildID: "g1", ChannelID: "c1"}},
	}

	components := DrawBoostList(contract)
	var output strings.Builder
	for _, comp := range components {
		if td, ok := comp.(dc.TextDisplay); ok {
			output.WriteString(td.Content)
		}
	}
	content := output.String()

	if !strings.Contains(content, "FarmerAlpha/EggFarmerOne") {
		t.Errorf("expected 'FarmerAlpha/EggFarmerOne' in boost list, got:\n%s", content)
	}
	if strings.Contains(content, "FarmerAlpha /") || strings.Contains(content, "/ EggFarmerOne") || strings.Contains(content, "FarmerAlpha EggFarmerOne") {
		t.Errorf("expected no space around slash, got:\n%s", content)
	}
}

func TestDrawBoostList_OmitDuplicateEggIncName(t *testing.T) {
	farmerstate.SetEggIncName("user1", "FarmerAlpha")
	farmerstate.SetEggIncName("user2", "farmer_beta")
	farmerstate.SetEggIncName("user3", "EggFarmerThree")
	defer func() {
		farmerstate.SetEggIncName("user1", "")
		farmerstate.SetEggIncName("user2", "")
		farmerstate.SetEggIncName("user3", "")
	}()

	makeContract := func(state int) *Contract {
		return &Contract{
			ContractHash: "dup-name-test-hash",
			ContractID:   "test-dup-name",
			CoopID:       "test-coop",
			State:        state,
			Style:        ContractStyleFastrun,
			CreatorID:    []string{"creator-id"},
			Order:        []string{"user1", "user2", "user3"},
			Boosters: map[string]*Booster{
				"user1": {
					UserID:       "user1",
					Mention:      "<@user1>",
					Nick:         "FarmerAlpha",
					TokensWanted: 6,
					BoostState:   BoostStateUnboosted,
				},
				"user2": {
					UserID:       "user2",
					Mention:      "<@user2>",
					Nick:         `Farmer\_Beta`,
					TokensWanted: 6,
					BoostState:   BoostStateUnboosted,
				},
				"user3": {
					UserID:       "user3",
					Mention:      "<@user3>",
					Nick:         "FarmerGamma",
					TokensWanted: 6,
					BoostState:   BoostStateUnboosted,
				},
			},
			Banker: BankerInfo{
				CurrentBanker: "user1",
			},
			Location: []*LocationData{{GuildID: "g1", ChannelID: "c1"}},
		}
	}

	renderText := func(c *Contract) string {
		var output strings.Builder
		for _, comp := range DrawBoostList(c) {
			if td, ok := comp.(dc.TextDisplay); ok {
				output.WriteString(td.Content)
			}
		}
		return output.String()
	}

	waitingContent := renderText(makeContract(ContractStateWaiting))
	if strings.Contains(waitingContent, "FarmerAlpha/FarmerAlpha") {
		t.Errorf("expected duplicate EggIncName to be omitted for user1, got:\n%s", waitingContent)
	}
	if !strings.Contains(waitingContent, "FarmerAlpha") {
		t.Errorf("expected FarmerAlpha in boost list, got:\n%s", waitingContent)
	}
	if strings.Contains(waitingContent, `Farmer\_Beta/farmer_beta`) {
		t.Errorf("expected case-insensitive/unescaped duplicate EggIncName to be omitted for user2, got:\n%s", waitingContent)
	}
	if !strings.Contains(waitingContent, `Farmer\_Beta`) {
		t.Errorf("expected Farmer\\_Beta in boost list, got:\n%s", waitingContent)
	}
	if !strings.Contains(waitingContent, "FarmerGamma/EggFarmerThree") {
		t.Errorf("expected differing EggIncName to be shown for user3, got:\n%s", waitingContent)
	}

	signupContent := renderText(makeContract(ContractStateSignup))
	if strings.Contains(signupContent, "<@user1>/FarmerAlpha") {
		t.Errorf("expected duplicate EggIncName to be omitted after mention for user1, got:\n%s", signupContent)
	}
	if strings.Contains(signupContent, "<@user2>/farmer_beta") {
		t.Errorf("expected duplicate EggIncName to be omitted after mention for user2, got:\n%s", signupContent)
	}
	if !strings.Contains(signupContent, "<@user3>/EggFarmerThree") {
		t.Errorf("expected differing EggIncName to be shown after mention for user3, got:\n%s", signupContent)
	}

	completedContent := renderText(makeContract(ContractStateCompleted))
	if strings.Contains(completedContent, "to our sink FarmerAlpha/FarmerAlpha") {
		t.Errorf("expected duplicate EggIncName to be omitted in sink line, got:\n%s", completedContent)
	}
	if !strings.Contains(completedContent, "to our sink FarmerAlpha") {
		t.Errorf("expected sink FarmerAlpha in completed boost list, got:\n%s", completedContent)
	}
}

func TestDrawBoostList_CustomOrderTEAndIHR(t *testing.T) {
	renderSignup := func(lines []string) string {
		contract := &Contract{
			ContractHash:     "cbo-metrics-hash",
			ContractID:       "test-cbo-metrics",
			CoopID:           "cbo-metrics-coop",
			State:            ContractStateSignup,
			BoostOrder:       ContractOrderCustom,
			CustomOrderLines: lines,
			Order:            []string{"u1"},
			Boosters: map[string]*Booster{
				"u1": {
					UserID:       "u1",
					Mention:      "<@u1>",
					Name:         "Player1",
					TokensWanted: 6,
					TECount:      42,
					IHRRate:      33480.0, // 4.5x
				},
			},
			CreatorID: []string{"u1"},
			Location:  []*LocationData{{GuildID: "g1", ChannelID: "c1"}},
		}
		var output strings.Builder
		for _, comp := range DrawBoostList(contract) {
			if td, ok := comp.(dc.TextDisplay); ok {
				output.WriteString(td.Content)
			}
		}
		return output.String()
	}

	// Custom order with IHR only
	ihrOnly := renderSignup([]string{"<IHR[6%]", "<DEFL"})
	if !strings.Contains(ihrOnly, "**IHR:4.5x**") {
		t.Errorf("expected **IHR:4.5x** for custom order with IHR, got:\n%s", ihrOnly)
	}
	if strings.Contains(ihrOnly, "TE:") {
		t.Errorf("did not expect TE: for custom order without TE, got:\n%s", ihrOnly)
	}

	// Custom order with TE only
	teOnly := renderSignup([]string{"<ROLE", "<TE[sqrt]"})
	if !strings.Contains(teOnly, "**TE:42**") {
		t.Errorf("expected **TE:42** for custom order with TE, got:\n%s", teOnly)
	}
	if strings.Contains(teOnly, "IHR:") {
		t.Errorf("did not expect IHR: for custom order without IHR, got:\n%s", teOnly)
	}

	// Custom order with conditional IF/ELSE referencing both IHR and TE
	both := renderSignup([]string{"IF MAIN <IHR ELSE <TE"})
	if !strings.Contains(both, "**TE:42**") || !strings.Contains(both, "**IHR:4.5x**") {
		t.Errorf("expected both **TE:42** and **IHR:4.5x** for conditional custom order, got:\n%s", both)
	}

	// Custom order with neither TE nor IHR
	neither := renderSignup([]string{"<DEFL", ">TOKENS"})
	if strings.Contains(neither, "TE:") || strings.Contains(neither, "IHR:") {
		t.Errorf("did not expect TE: or IHR: for custom order without TE/IHR, got:\n%s", neither)
	}
}
