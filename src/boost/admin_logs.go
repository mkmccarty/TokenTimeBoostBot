package boost

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
)

// handleAdminLogsMenu handles the "adminlogs" boost menu option: it checks the user
// coordinates the contract, then posts the admin log report to the guild's admin_logs_channel.
func handleAdminLogsMenu(client dc.Client, e *dc.ComponentEvent, contract *Contract, userID string) {
	creatorIDs := make([]string, 0)
	var locations []LocationData

	contract.mutex.Lock()
	creatorIDs = append(creatorIDs, contract.CreatorID...)
	locations = make([]LocationData, 0, len(contract.Location))
	for _, loc := range contract.Location {
		if loc != nil {
			locations = append(locations, *loc)
		}
	}
	contract.mutex.Unlock()

	// Check if the user is a coordinator for the contract
	isCoordinator := slices.Contains(creatorIDs, userID)
	if !isCoordinator {
		for _, loc := range locations {
			if guildstate.IsGuildCoordinator(loc.GuildID, userID) {
				isCoordinator = true
				break
			}
			perms, err := client.UserChannelPermissions(userID, loc.ChannelID)
			if err != nil {
				log.Println(err)
				continue
			}
			if perms.Administrator() {
				isCoordinator = true
				break
			}
		}
	}

	if !isCoordinator {
		_ = e.Respond(dc.Message{
			Content:   "You are not a coordinator for this contract.",
			Ephemeral: true,
		})
		return
	}

	// Fetch target channel from guild settings
	guildID := ""
	if len(locations) > 0 {
		guildID = locations[0].GuildID
	}
	if guildID == "" {
		_ = e.Respond(dc.Message{
			Content:   "Unable to determine the guild for this contract.",
			Ephemeral: true,
		})
		return
	}
	targetChannelID := guildstate.GetGuildSettingString(guildID, "admin_logs_channel")
	if targetChannelID == "" {
		_ = e.Respond(dc.Message{
			Content:   "Admin logs are not configured for this server. Contact an admin to set the `admin_logs_channel` guildstate.",
			Ephemeral: true,
		})
		return
	}

	// Pull up the contract data in the target channel
	AdminContractReport(client, e, contract, targetChannelID)
}

// adminContractReportJSON holds full admin log contract report for admins
type adminContractReportJSON struct {
	CoordinatorID   string                      `json:"coordinator_id,omitempty"`
	GuildName       string                      `json:"guild_name"`
	GuildID         string                      `json:"guild_id"`
	ChannelID       string                      `json:"channel_id"`
	ChannelURL      string                      `json:"channel_url"`
	ContractHash    string                      `json:"contract_hash"`
	ContractID      string                      `json:"contract_id"`
	CoopID          string                      `json:"coop_id"`
	RunType         string                      `json:"run_type"`
	GGType          string                      `json:"gg_type"`
	ContractSize    int64                       `json:"contract_size"`
	StartTimestamp  int64                       `json:"start_timestamp"`
	RoleName        string                      `json:"role_name"`
	PlayStyle       string                      `json:"play_style"`
	BoostOrder      string                      `json:"boost_order"`
	Style           []string                    `json:"style"` // Style flags: Banker, 4/6/8-token, Dynamic-tokens, Threshold-tokens
	MinutesPerToken int                         `json:"minutes_per_token"`
	TokensPerMinute float64                     `json:"tokens_per_minute"`
	Members         []adminContractReportMember `json:"members"`
	TokenLog        []adminContractReportToken  `json:"token_log"`
}

// adminContractReportMember represents a single booster in the contract report.
type adminContractReportMember struct {
	UserID         string `json:"user_id"`
	Nick           string `json:"nick"`
	JoinedUnix     int64  `json:"joined_unix,omitempty"`
	TokensWanted   int    `json:"tokens_wanted"`
	TokensReceived int    `json:"tokens_received"`
}

// adminContractReportToken is one logged token transfer in the contract report.
type adminContractReportToken struct {
	TimeUnix   int64   `json:"time_unix"`
	Quantity   int     `json:"quantity"`
	Value      float64 `json:"value"`
	FromUserID string  `json:"from_user_id"`
	FromNick   string  `json:"from_nick"`
	ToUserID   string  `json:"to_user_id"`
	ToNick     string  `json:"to_nick"`
}

// AdminContractReport sends a contract summary plus a JSON attachment containing
func AdminContractReport(client dc.Client, e *dc.ComponentEvent, contract *Contract, targetChannelID string) {
	if contract == nil {
		_ = e.Respond(dc.Message{
			Content:   "No contract found.",
			Ephemeral: true,
		})
		return
	}

	// Respond immediately to buy some time for processing and to avoid interaction timeout
	_ = e.Defer(true)

	report, err := buildAdminContractReport(contract)
	if err != nil {
		log.Println("Error marshaling contract report JSON:", err)
		// The interaction was deferred above, so this has to be a followup.
		// A second initial response is rejected as already acknowledged.
		_ = e.Followup(dc.Message{
			Content:   "Error formatting contract JSON: " + err.Error(),
			Ephemeral: true,
		})
		return
	}

	err = e.Followup(dc.Message{
		Ephemeral:  true,
		Components: []dc.LayoutComponent{report.container(false)},
	})
	if err != nil {
		log.Println("Error sending admin contract summary:", err)
		return
	}

	for _, chunk := range report.memberChunks[1:] {
		err = e.Followup(dc.Message{
			Ephemeral: true,
			Components: []dc.LayoutComponent{
				dc.Container{
					AccentColor: report.accentColor,
					Components:  []dc.ContainerSubComponent{dc.TextDisplay{Content: chunk}},
				},
			},
		})
		if err != nil {
			log.Println("Error sending admin contract member chunk:", err)
		}
	}

	sendAdminContractReport(client, targetChannelID, report)
}

// playstyleAccentColors colors the report container by play style, matching the
// thread icons. Play styles not listed (Unset, GG Rerun) get no accent bar.
var playstyleAccentColors = map[int]int{
	ContractPlaystyleChill:          0x3498DB, // blue
	ContractPlaystyleACOCooperative: 0x2ECC71, // green
	ContractPlaystyleFastrun:        0xE67E22, // orange
	ContractPlaystyleLeaderboard:    0xE74C3C, // red
}

// adminContractReport is a built admin log report, ready to post.
type adminContractReport struct {
	header          string
	contractSection string
	typeSection     string
	memberChunks    []string // Member list split into Discord-sized chunks; never empty
	roleName        string
	accentColor     int
	filename        string
	jsonData        []byte
}

// buildAdminContractReport snapshots the contract and builds the admin log summary and JSON attachment.
func buildAdminContractReport(contract *Contract) (*adminContractReport, error) {
	type reportBoosterSnapshot struct {
		UserID         string
		Nick           string
		Mention        string
		Register       time.Time
		TokensWanted   int
		TokensReceived int
	}

	contractHash := ""
	contractID := ""
	coopID := ""
	coordinatorID := ""
	var startTime time.Time
	var actualStartTime time.Time
	var playStyle, boostOrder, minutesPerToken int
	var style int64
	var tokensPerMinute float64
	var tokenLog []ei.TokenUnitLog
	loc := LocationData{
		GuildName:         "Unknown",
		GuildID:           "Unknown",
		ChannelID:         "Unknown",
		GuildContractRole: GuildRole{Name: "Unknown"},
	}
	var boosterSnapshots []reportBoosterSnapshot

	contract.mutex.Lock()
	contractHash = contract.ContractHash
	contractID = contract.ContractID
	coopID = contract.CoopID
	startTime = contract.StartTime
	actualStartTime = contract.ActualStartTime
	playStyle = contract.PlayStyle
	boostOrder = contract.BoostOrder
	style = contract.Style
	minutesPerToken = contract.MinutesPerToken
	tokensPerMinute = contract.TokensPerMinute
	tokenLog = append([]ei.TokenUnitLog(nil), contract.TokenLog...)

	if len(contract.CreatorID) > 0 {
		coordinatorID = contract.CreatorID[0]
	}

	if len(contract.Location) > 0 && contract.Location[0] != nil {
		loc = *contract.Location[0]
	}

	boosterSnapshots = make([]reportBoosterSnapshot, 0, len(contract.Boosters))
	for userID, booster := range contract.Boosters {
		if booster == nil {
			continue
		}
		boosterSnapshots = append(boosterSnapshots, reportBoosterSnapshot{
			UserID:         userID,
			Nick:           booster.Nick,
			Mention:        booster.Mention,
			Register:       booster.Register,
			TokensWanted:   booster.TokensWanted,
			TokensReceived: booster.TokensReceived,
		})
	}
	contract.mutex.Unlock()

	playStyleName := contractPlaystyleNames[ContractPlaystyleUnset]
	if playStyle >= 0 && playStyle < len(contractPlaystyleNames) {
		playStyleName = contractPlaystyleNames[playStyle]
	}
	boostOrderName := fmt.Sprintf("%d", boostOrder)
	if boostOrder >= 0 && boostOrder < len(contractOrderNames) && contractOrderNames[boostOrder] != "" {
		boostOrderName = contractOrderNames[boostOrder]
	}
	styleFlags := []string{}
	for _, f := range contractFlagNames {
		if style&f.Flag != 0 {
			styleFlags = append(styleFlags, f.Name)
		}
	}

	reportTokens := make([]adminContractReportToken, 0, len(tokenLog))
	for _, t := range tokenLog {
		reportTokens = append(reportTokens, adminContractReportToken{
			TimeUnix:   t.Time.Unix(),
			Quantity:   t.Quantity,
			Value:      t.Value,
			FromUserID: t.FromUserID,
			FromNick:   t.FromNick,
			ToUserID:   t.ToUserID,
			ToNick:     t.ToNick,
		})
	}

	// Get contract data from the list of all contract
	eiContract, ok := ei.EggIncContractsAll[contractID]
	if !ok { // ContractID not set
		eiContract.MaxCoopSize = len(boosterSnapshots)
	}

	// Determine run type based on contract valid from date
	runType := "Unknown"
	validFrom := eiContract.ValidFrom
	if !validFrom.IsZero() {
		switch validFrom.Weekday() {
		case time.Monday:
			runType = "Seasonal"
		case time.Wednesday:
			runType = "Wednesday Leggacy"
		case time.Friday:
			if eiContract.Ultra {
				runType = "Ultra PE Leggacy"
			} else {
				runType = "Non-ultra PE Leggacy"
			}
		}
	}

	// Carpet URL for summary view
	carpetURL := fmt.Sprintf("https://eicoop-carpet.netlify.app/%s/%s", contractID, coopID)

	// Set contract Start time
	if !actualStartTime.IsZero() {
		startTime = actualStartTime
	}

	// Determine whether if GG was active at the start of the contract
	ggType := "Non-GG"
	if !startTime.IsZero() {
		ggEvent := ei.FindGiftEvent(startTime)
		if ggEvent.EventType != "" {
			if ggEvent.Ultra {
				ggType = "Ultra-GG"
			} else {
				ggType = "GG"
			}
		}
	}

	// Build the list of members sorted by join date
	type boosterEntry struct {
		userID         string
		nick           string
		mention        string
		register       time.Time
		tokensWanted   int
		tokensReceived int
	}

	entries := make([]boosterEntry, 0, len(boosterSnapshots))
	for _, booster := range boosterSnapshots {
		entries = append(entries, boosterEntry{
			userID:         booster.UserID,
			nick:           booster.Nick,
			mention:        booster.Mention,
			register:       booster.Register,
			tokensWanted:   booster.TokensWanted,
			tokensReceived: booster.TokensReceived,
		})
	}
	// Sort by join date
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].register.Before(entries[j].register)
	})

	reportMembers := make([]adminContractReportMember, 0, len(entries))
	summaryMemberLines := make([]string, 0, len(entries))
	for _, entry := range entries {
		// Use nickname if available, fallback to userID
		nick := entry.nick
		if nick == "" {
			nick = entry.userID
		}
		// Joined timestamp for the current booster
		joinedUnix := int64(0)
		if !entry.register.IsZero() {
			joinedUnix = entry.register.Unix()
		}

		// Build JSON object
		member := adminContractReportMember{
			UserID:         entry.userID,
			Nick:           nick,
			JoinedUnix:     joinedUnix,
			TokensWanted:   entry.tokensWanted,
			TokensReceived: entry.tokensReceived,
		}

		reportMembers = append(reportMembers, member)
		summaryMemberLines = append(summaryMemberLines,
			fmt.Sprintf("%s %s (`%s`) joined: %s tokens: %d/%d",
				member.Nick,
				entry.mention,
				member.UserID,
				bottools.WrapTimestamp(member.JoinedUnix, bottools.TimestampShortTime),
				member.TokensReceived,
				member.TokensWanted,
			),
		)
	}

	// Generate a link to contract thread
	channelURL := ""
	if loc.GuildID != "" && loc.ChannelID != "" {
		channelURL = fmt.Sprintf("https://discord.com/channels/%s/%s", loc.GuildID, loc.ChannelID)
	}

	reportJSON := adminContractReportJSON{
		CoordinatorID:   coordinatorID,
		GuildName:       loc.GuildName,
		GuildID:         loc.GuildID,
		ChannelID:       loc.ChannelID,
		ChannelURL:      channelURL,
		ContractHash:    contractHash,
		ContractID:      contractID,
		CoopID:          coopID,
		RunType:         runType,
		GGType:          ggType,
		ContractSize:    int64(eiContract.MaxCoopSize),
		StartTimestamp:  startTime.Unix(),
		RoleName:        loc.GuildContractRole.Name,
		PlayStyle:       playStyleName,
		BoostOrder:      boostOrderName,
		Style:           styleFlags,
		MinutesPerToken: minutesPerToken,
		TokensPerMinute: tokensPerMinute,
		Members:         reportMembers,
		TokenLog:        reportTokens,
	}

	styleSummary := "None"
	if len(reportJSON.Style) > 0 {
		styleSummary = strings.Join(reportJSON.Style, ", ")
	}

	// Write the sections of the report
	coordinatorSummary := "Unknown"
	if reportJSON.CoordinatorID != "" {
		coordinatorSummary = fmt.Sprintf("<@%s> (`%s`)", reportJSON.CoordinatorID, reportJSON.CoordinatorID)
	}

	header := fmt.Sprintf(`## Admin Logs
**Coordinator:** %s
**Guild:** %s
**Thread:** %s`,
		coordinatorSummary,
		reportJSON.GuildName,
		reportJSON.ChannelURL,
	)

	contractSection := fmt.Sprintf(`### Contract
**Contract ID:** %s
**Coop ID:** [**⧉**](%s) %s
**Contract Hash:** %s
**Size:** %d
**Start Time:** %s
**Run Type:** %s
**GG Type:** %s`,
		reportJSON.ContractID,
		carpetURL, reportJSON.CoopID,
		reportJSON.ContractHash,
		reportJSON.ContractSize,
		bottools.WrapTimestamp(reportJSON.StartTimestamp, bottools.TimestampShortDateTime),
		reportJSON.RunType,
		reportJSON.GGType,
	)

	typeSection := fmt.Sprintf(`### Type & Tokens
**Play Style:** %s
**Boost Order:** %s
**Style:** %s
**Minutes per Token:** %d
**Tokens Logged:** %d`,
		reportJSON.PlayStyle,
		reportJSON.BoostOrder,
		styleSummary,
		reportJSON.MinutesPerToken,
		len(reportJSON.TokenLog),
	)

	var memberChunks []string
	if len(summaryMemberLines) == 0 {
		memberChunks = append(memberChunks, "*No boosters found for this contract.*\n")
	} else {
		var currentChunk strings.Builder
		for _, line := range summaryMemberLines {
			if currentChunk.Len()+len(line)+1 > 1800 {
				memberChunks = append(memberChunks, currentChunk.String())
				currentChunk.Reset()
			}
			if currentChunk.Len() > 0 {
				currentChunk.WriteString("\n")
			}
			currentChunk.WriteString(line)
		}
		if currentChunk.Len() > 0 {
			memberChunks = append(memberChunks, currentChunk.String())
		}
	}

	// Shouldn't ever happen but just to be safe sanitize file names
	sanitizedID := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '-'
	}, strings.ToLower(fmt.Sprintf("%s-%s", reportJSON.ContractID, reportJSON.CoopID)))

	filename := "contract-report-" + sanitizedID + ".json"

	jsonData, err := json.MarshalIndent(reportJSON, "", "  ")
	if err != nil {
		return nil, err
	}

	return &adminContractReport{
		header:          header,
		contractSection: contractSection,
		typeSection:     typeSection,
		memberChunks:    memberChunks,
		roleName:        reportJSON.RoleName,
		accentColor:     playstyleAccentColors[playStyle],
		filename:        filename,
		jsonData:        jsonData,
	}, nil
}

// container lays the report out in one container: header, contract details, type and
// tokens, then the first page of members. withFile adds the attached JSON file at the bottom.
func (r *adminContractReport) container(withFile bool) dc.Container {
	divider := dc.Separator{Divider: true, Spacing: dc.SeparatorSpacingSmall}
	members := fmt.Sprintf("### %s\n%s", r.roleName, r.memberChunks[0])
	if withFile && len(r.memberChunks) > 1 {
		members += "\n*Member list continues in the attached JSON file.*"
	}

	components := []dc.ContainerSubComponent{
		dc.TextDisplay{Content: r.header},
		divider,
		dc.TextDisplay{Content: r.contractSection},
		divider,
		dc.TextDisplay{Content: r.typeSection},
		divider,
		dc.TextDisplay{Content: members},
	}
	if withFile {
		components = append(components, divider, dc.FileDisplay{Name: r.filename})
	}
	return dc.Container{AccentColor: r.accentColor, Components: components}
}

// sendAdminContractReport posts the report container and JSON file to the admin logs channel.
func sendAdminContractReport(client dc.Client, targetChannelID string, report *adminContractReport) {
	_, err := client.SendMessage(targetChannelID, dc.Message{
		Components: []dc.LayoutComponent{report.container(true)},
		Files: []dc.File{
			{
				Name:        report.filename,
				ContentType: "application/json",
				Reader:      bytes.NewReader(report.jsonData),
			},
		},
		SuppressEmbeds: true,
	})
	if apiErr, ok := dc.AsAPIError(err); ok {
		log.Printf("Failed to send JSON file to channel %s: HTTP %d, Discord message: %s\n",
			targetChannelID, apiErr.StatusCode, apiErr.Message)
	} else if err != nil {
		log.Printf("Failed to send JSON file to channel %s: %v\n", targetChannelID, err)
	}
}

// postAdminLogsOnCompletion posts the admin log report to the guild's admin_logs_channel
// when contract boosting completes. It does nothing if that setting is not configured.
// A contract that is reopened by a late joiner and completes again posts again.
func postAdminLogsOnCompletion(client dc.Client, contract *Contract) {
	if contract == nil {
		return
	}

	guildID := ""
	contract.mutex.Lock()
	if len(contract.Location) > 0 && contract.Location[0] != nil {
		guildID = contract.Location[0].GuildID
	}
	contract.mutex.Unlock()
	if guildID == "" {
		return
	}

	targetChannelID := guildstate.GetGuildSettingString(guildID, "admin_logs_channel")
	if targetChannelID == "" {
		return
	}

	// Snapshot the contract now, on the caller's path, so the member map isn't read
	// while other handlers modify it. Only the Discord call runs in the background.
	report, err := buildAdminContractReport(contract)
	if err != nil {
		log.Println("Error building admin contract report:", err)
		return
	}
	go sendAdminContractReport(client, targetChannelID, report)
}
