package boost

import (
	"bytes"
	"fmt"
	"log"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/farmerstate"
)

// buildStonesCache will build a cache of the stones data
func buildStonesCache(s string, url string, tiles []dc.EmbedField) stonesCache {
	// Split string by "```" characters into a header, body and footer
	split := strings.Split(s, "```")

	// Split by lines
	table := strings.Split(split[1], "\n")
	var trimmedTable []string
	trimmedTable = append(trimmedTable, table...)
	table = trimmedTable
	tableHeader := table[0] + "\n"
	table = table[1:]

	return stonesCache{uuidStr: uuid.NewV7().String(), header: split[0], footer: split[2], tableHeader: tableHeader, table: table, page: 0, pages: len(table) / 10, expirationTimestamp: time.Now().Add(15 * time.Minute), url: url, tiles: tiles}
}

// sendStonesPage renders one page of a cached stones report.
//
// It still takes a raw session because the boost list redraw is not on the
// facade yet.
func sendStonesPage(client dc.Client, e dc.InteractionEvent, newMessage bool, uuidStr string, refresh bool, links bool, toggle bool) {
	sendStonesPageMode(client, e, newMessage, uuidStr, refresh, links, toggle, "", false)
}

var downloadStonesForRepopulate = DownloadCoopStatusStonesWithTable

var stonesCoopURLPattern = regexp.MustCompile(`https://eicoop-carpet\.netlify\.app/([^/\s)]+)/([^/\s)]+)`)

func extractStonesContractFromEvent(e dc.InteractionEvent) (string, string) {
	ce, ok := e.(*dc.ComponentEvent)
	if !ok || ce == nil {
		return "", ""
	}
	for _, text := range ce.MessageTextDisplays() {
		if m := stonesCoopURLPattern.FindStringSubmatch(text); len(m) == 3 {
			return m[1], strings.ToLower(m[2])
		}
	}
	if content := ce.MessageContent(); content != "" {
		if m := stonesCoopURLPattern.FindStringSubmatch(content); len(m) == 3 {
			return m[1], strings.ToLower(m[2])
		}
	}
	return "", ""
}

func repopulateStonesCache(e dc.InteractionEvent, uuidStr string, toggleDetails bool) (stonesCache, bool) {
	channelID := e.ChannelID()
	contractID, coopID := extractStonesContractFromEvent(e)
	if contractID == "" || coopID == "" {
		contract := FindContract(channelID)
		if contract == nil || contract.ContractID == "" || contract.CoopID == "" {
			log.Printf("repopulateStonesCache: no contract/coop found for channel %s (uuid=%s)", channelID, uuidStr)
			return stonesCache{}, false
		}
		contractID = contract.ContractID
		coopID = strings.ToLower(contract.CoopID)
	}
	effectiveUserID := farmerstate.GetEffectiveUserID(e.UserID(), channelID)
	eiID := farmerstate.GetMiscSettingString(effectiveUserID, "encrypted_ei_id")
	details := farmerstate.GetMiscSettingFlag(effectiveUserID, "stone-details")
	if toggleDetails {
		details = !details
	}
	useTiles := farmerstate.GetMiscSettingFlag(effectiveUserID, "stone-tiled")
	imageTable := farmerstate.GetMiscSettingFlag(effectiveUserID, "as-image")

	s1, urls, tiles, imageTableData := downloadStonesForRepopulate(channelID, contractID, coopID, details, "", false, eiID)
	if tiles == nil {
		log.Printf("repopulateStonesCache: failed to download stones for %s/%s: %s", contractID, coopID, s1)
		return stonesCache{}, false
	}

	cache := buildStonesCache(s1, urls, tiles)
	cache.uuidStr = uuidStr
	cache.contractID = contractID
	cache.coopID = coopID
	cache.eiID = eiID
	cache.details = details
	cache.displayTiles = useTiles
	cache.imageTable = imageTable
	cache.tableData = imageTableData
	cache.sentV2 = true

	stonesCacheMutex.Lock()
	stonesCacheMap[uuidStr] = cache
	stonesCacheMutex.Unlock()
	return cache, true
}

func sendStonesPageMode(client dc.Client, e dc.InteractionEvent, newMessage bool, uuidStr string, refresh bool, links bool, toggle bool, mode string, toggleDetails bool) {
	stonesCacheMutex.Lock()
	cache, exists := stonesCacheMap[uuidStr]
	stonesCacheMutex.Unlock()

	if !exists {
		cache, exists = repopulateStonesCache(e, uuidStr, toggleDetails)
		if exists {
			// Freshly repopulated; no need to trigger a second download below.
			refresh = false
		}
	}

	if exists && links && cache.url != "" {

		if time.Now().Before(cache.LinkTime) && len(cache.urlPages) == 1 {
			return
		}

		if len(cache.urlPages) == 0 {
			var pageBuilder strings.Builder
			var currentPageSize int

			for line := range strings.SplitSeq(cache.url, "\n") {
				lineSize := len(line) + 1 // +1 for the newline character
				if currentPageSize+lineSize > 1800 {
					cache.urlPages = append(cache.urlPages, pageBuilder.String())
					pageBuilder.Reset()
					currentPageSize = 0
				}
				pageBuilder.WriteString(line)
				pageBuilder.WriteString("\n")
				currentPageSize += lineSize
			}

			if pageBuilder.Len() > 0 {
				cache.urlPages = append(cache.urlPages, pageBuilder.String())
			}
		}

		err := e.Followup(dc.Message{
			Content:        fmt.Sprintf("## Staabmia's Stone Calculator Links (%d/%d)\n%s", cache.urlPage+1, len(cache.urlPages), cache.urlPages[cache.urlPage]),
			SuppressEmbeds: true,
			Ephemeral:      cache.private,
		})
		if err != nil {
			log.Println(err)
		}
		cache.urlPage++
		if cache.urlPage >= len(cache.urlPages) {
			cache.urlPage = 0
		}
		cache.LinkTime = time.Now().Add(1 * time.Minute)
		stonesCacheMutex.Lock()
		stonesCacheMap[uuidStr] = cache
		stonesCacheMutex.Unlock()
		return
	}

	if exists && (refresh || cache.expirationTimestamp.Before(time.Now())) {

		s1, urls, tiles, imageTableData := DownloadCoopStatusStonesWithTable(e.ChannelID(), cache.contractID, cache.coopID, cache.details, cache.soloName, cache.useBuffHistory, cache.eiID)
		newCache := buildStonesCache(s1, urls, tiles)

		newCache.private = cache.private
		newCache.uuidStr = cache.uuidStr
		newCache.contractID = cache.contractID
		newCache.coopID = cache.coopID
		newCache.eiID = cache.eiID
		newCache.details = cache.details
		newCache.soloName = cache.soloName
		newCache.useBuffHistory = cache.useBuffHistory
		newCache.page = cache.page
		newCache.displayTiles = cache.displayTiles
		newCache.imageTable = cache.imageTable
		newCache.sentV2 = cache.sentV2
		newCache.tableData = imageTableData
		cache = newCache
		stonesCacheMutex.Lock()
		stonesCacheMap[cache.uuidStr] = newCache
		stonesCacheMutex.Unlock()

		contract := FindContractByIDs(e.ChannelID(), cache.contractID, cache.coopID)
		if contract != nil {
			if contract.State == ContractStateCompleted {
				// Only refresh if EstimateUpdateTime is within 10 seconds of now
				if math.Abs(time.Since(contract.EstimateUpdateTime).Seconds()) <= 10 {
					refreshBoostListMessage(client, contract, false)
				}
			}
		}

	}

	if !exists {
		str := fmt.Sprintf("The stones data has expired. Please re-run the %s command.", bottools.GetFormattedCommand("stones"))
		if content := e.MessageContent(); content != "" {
			str += "\n" + content
		}

		err := e.EditResponse(dc.Message{
			Components:      []dc.LayoutComponent{dc.TextDisplay{Content: str}},
			ClearComponents: true,
		})
		if err != nil {
			log.Println(err)
		}

		return
	}

	if mode != "" {
		switch mode {
		case "image":
			if len(cache.tableData.cols) > 0 {
				cache.displayTiles = false
				cache.imageTable = true
			} else {
				cache.displayTiles = false
				cache.imageTable = false
			}
		case "table":
			cache.displayTiles = false
			cache.imageTable = false
		case "tile":
			cache.displayTiles = true
			cache.imageTable = false
		}
		toggle = true
		stonesCacheMutex.Lock()
		stonesCacheMap[cache.uuidStr] = cache
		stonesCacheMutex.Unlock()
	} else if toggle {
		switch {
		case !cache.displayTiles && cache.imageTable:
			// Image -> Table
			cache.imageTable = false
			cache.displayTiles = false
		case !cache.displayTiles && !cache.imageTable:
			// Table -> Tile
			cache.displayTiles = true
		default:
			// Tile -> Image (or Table if no image table data is available)
			cache.displayTiles = false
			cache.imageTable = len(cache.tableData.cols) > 0
		}
		stonesCacheMutex.Lock()
		stonesCacheMap[cache.uuidStr] = cache
		stonesCacheMutex.Unlock()
	}

	// if Refresh this should be the previous page
	if refresh || toggle {
		cache.page = cache.page - 1
		if cache.page < 0 {
			cache.page = 0
		}
	}

	var itemsPerPage int

	if cache.displayTiles {
		itemsPerPage = 12
		if cache.page*itemsPerPage >= len(cache.tiles) {
			cache.page = 0
		}
		cache.pages = int(math.Ceil(float64(len(cache.tiles)) / float64(itemsPerPage)))

	} else if cache.imageTable && len(cache.tableData.cols) > 0 {
		itemsPerPage = 60
		if cache.page*itemsPerPage >= len(cache.tableData.rows) {
			cache.page = 0
		}
		cache.pages = int(math.Ceil(float64(len(cache.tableData.rows)) / float64(itemsPerPage)))
	} else {
		itemsPerPage = 60
		if cache.page*itemsPerPage >= len(cache.table) {
			cache.page = 0
		}
		cache.pages = int(math.Ceil(float64(len(cache.table)) / float64(itemsPerPage)))
	}

	var files []dc.File
	var v2Components []dc.LayoutComponent

	page := cache.page

	start := page * itemsPerPage
	end := start + itemsPerPage
	totalItems := len(cache.table)
	if cache.displayTiles {
		totalItems = len(cache.tiles)
	} else if cache.imageTable && len(cache.tableData.cols) > 0 {
		totalItems = len(cache.tableData.rows)
	}
	if end > totalItems {
		end = totalItems
	}

	const maxV2Total = 3800

	if !cache.displayTiles && cache.imageTable && len(cache.tableData.cols) > 0 {
		imgBytes, err := RenderTableImage(cache.tableData.cols, cache.tableData.rows[start:end])
		if err != nil {
			log.Printf("Error rendering stones table image: %v", err)
		} else if len(imgBytes) > 0 {
			files = append(files, dc.File{
				Name:        "stones_report.png",
				ContentType: "image/png",
				Reader:      bytes.NewReader(imgBytes),
			})
			desc, footerText := fitStonesText(cache.header, strings.ReplaceAll(cache.footer, "⭐️", "√"), maxV2Total)
			if strings.TrimSpace(desc) != "" {
				v2Components = append(v2Components, dc.TextDisplay{Content: desc})
			}
			v2Components = append(v2Components, dc.MediaGallery{
				Items: []dc.MediaItem{{URL: "attachment://stones_report.png"}},
			})
			if strings.TrimSpace(footerText) != "" {
				v2Components = append(v2Components, dc.TextDisplay{Content: footerText})
			}
		}
	}

	if len(v2Components) == 0 && !cache.displayTiles {
		var body strings.Builder
		body.WriteString(cache.tableHeader)
		for _, line := range cache.table[start:end] {
			body.WriteString(line)
			body.WriteByte('\n')
		}
		bodyText := body.String()
		bodyLimit := maxV2Total - 400
		if len(bodyText) > bodyLimit {
			bodyText = truncateAtLineBoundary(bodyText, bodyLimit)
		}
		desc, footerText := fitStonesText(cache.header, strings.ReplaceAll(cache.footer, "⭐️", "√"), maxV2Total-len(bodyText))
		if strings.TrimSpace(desc) != "" {
			v2Components = append(v2Components, dc.TextDisplay{Content: desc})
		}
		if strings.TrimSpace(bodyText) != "" {
			v2Components = append(v2Components, dc.TextDisplay{Content: bodyText})
		}
		if strings.TrimSpace(footerText) != "" {
			v2Components = append(v2Components, dc.TextDisplay{Content: footerText})
		}
	} else if len(v2Components) == 0 {
		var tileText strings.Builder
		for i := start; i < end && i < len(cache.tiles); i++ {
			t := cache.tiles[i]
			entry := fmt.Sprintf("**%s**\n%s\n", t.Name, t.Value)
			if tileText.Len()+len(entry) > maxV2Total-400 && tileText.Len() > 0 {
				break
			}
			tileText.WriteString(entry)
		}
		bodyText := tileText.String()
		desc, footerText := fitStonesText(cache.header, strings.ReplaceAll(cache.footer, "√", "⭐️"), maxV2Total-len(bodyText))
		if strings.TrimSpace(desc) != "" {
			v2Components = append(v2Components, dc.TextDisplay{Content: desc})
		}
		if strings.TrimSpace(bodyText) != "" {
			v2Components = append(v2Components, dc.TextDisplay{Content: bodyText})
		}
		if strings.TrimSpace(footerText) != "" {
			v2Components = append(v2Components, dc.TextDisplay{Content: footerText})
		}
	}

	cache.sentV2 = true
	cache.lastComponents = append([]dc.LayoutComponent(nil), v2Components...)
	cache.page = page + 1

	currentMode := "table"
	if cache.displayTiles {
		currentMode = "tile"
	} else if cache.imageTable && len(cache.tableData.cols) > 0 {
		currentMode = "image"
	}
	v2Components = append(v2Components, getStonesComponents(cache.uuidStr, page, cache.pages, currentMode, len(cache.tableData.cols) > 0, cache.details)...)
	msg := dc.Message{
		Components: v2Components,
		Files:      files,
	}

	if newMessage {
		ref, err := e.FollowupMessage(msg)
		if err != nil {
			log.Println(err)
		} else {
			cache.msgID = ref.ID
		}

	} else {
		err := e.EditResponse(msg)
		if err != nil {
			log.Println(err)
		}
	}
	stonesCacheMutex.Lock()
	stonesCacheMap[cache.uuidStr] = cache
	stonesCacheMutex.Unlock()
}

// fitStonesEmbed ensures a stones embed stays within Discord's limits (description <= 4096,
// footer <= 2048, total <= 6000 including any embed fields). When oversized, it drops the inline
// SR Sandbox link first (without breaking markdown), then truncates the footer/description as needed.
func fitStonesEmbed(title, header, footer string, fields []dc.EmbedField) (string, string) {
	const (
		maxDesc   = 4096
		maxFooter = 2048
		maxTotal  = 5800
	)
	fieldsLen := 0
	for _, f := range fields {
		fieldsLen += len(f.Name) + len(f.Value)
	}
	desc := header
	if len(title)+len(desc)+len(footer)+fieldsLen <= maxTotal && len(desc) <= maxDesc && len(footer) <= maxFooter {
		return desc, footer
	}

	if idx := strings.Index(desc, " | [**SR Sandbox**]("); idx >= 0 {
		if nl := strings.Index(desc[idx:], "\n"); nl >= 0 {
			desc = desc[:idx] + desc[idx+nl:]
		} else {
			desc = desc[:idx]
		}
	}

	budget := maxTotal - len(title) - fieldsLen
	if budget < 0 {
		budget = 0
	}
	descLimit := min(maxDesc, budget)
	if len(desc) > descLimit {
		desc = truncateAtLineBoundary(desc, descLimit)
	}

	remaining := min(maxFooter, budget-len(desc))
	if remaining < 0 {
		remaining = 0
	}
	if len(footer) > remaining {
		footer = truncateAtLineBoundary(footer, remaining)
	}
	return desc, footer
}

func truncateAtLineBoundary(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	const ellipsis = "\n..."
	if maxLen <= len(ellipsis) {
		return ""
	}
	limit := maxLen - len(ellipsis)
	cut := strings.LastIndex(s[:limit], "\n")
	if cut <= 0 {
		cut = limit
	}
	return s[:cut] + ellipsis
}

// fitStonesText ensures header + footer fit within maxTotal (e.g. 3800 for Components V2).
func fitStonesText(header, footer string, maxTotal int) (string, string) {
	desc := header
	if len(desc)+len(footer) <= maxTotal {
		return desc, footer
	}
	if idx := strings.Index(desc, " | [**SR Sandbox**]("); idx >= 0 {
		if nl := strings.Index(desc[idx:], "\n"); nl >= 0 {
			desc = desc[:idx] + desc[idx+nl:]
		} else {
			desc = desc[:idx]
		}
	}
	if len(desc) > maxTotal {
		desc = truncateAtLineBoundary(desc, maxTotal)
	}
	remaining := maxTotal - len(desc)
	if remaining < 0 {
		remaining = 0
	}
	if len(footer) > remaining {
		footer = truncateAtLineBoundary(footer, remaining)
	}
	return desc, footer
}

// HandleStonesPage steps a page of cached stones data through the dc facade.
//
// It still takes a raw session because sendStonesPage can trigger a boost list
// redraw, which is not on the facade yet.
func HandleStonesPage(client dc.Client, e *dc.ComponentEvent) {
	// cs_#Name # cs_#ID # HASH
	refresh := false
	links := false
	toggle := false
	reaction := strings.Split(e.CustomID(), "#")

	if len(reaction) == 3 && reaction[2] == "close" {
		stonesCacheMutex.Lock()
		closedCache, hadCache := stonesCacheMap[reaction[1]]
		delete(stonesCacheMap, reaction[1])
		stonesCacheMutex.Unlock()

		updateMsg := dc.Message{
			ClearComponents: true,
		}
		if closedCache.sentV2 || !hadCache {
			if len(closedCache.lastComponents) > 0 {
				updateMsg.Components = closedCache.lastComponents
			} else if preserved := e.MessageComponentsWithoutActionRows(); len(preserved) > 0 {
				updateMsg.Components = preserved
			} else {
				updateMsg.Components = []dc.LayoutComponent{dc.TextDisplay{Content: "Stones Report closed."}}
			}
		} else {
			updateMsg.Content = e.MessageContent()
			updateMsg.ComponentsV1 = true
		}
		if err := e.Update(updateMsg); err != nil {
			log.Println(err)
		}
		return
	}

	err := e.DeferUpdate()
	if err != nil {
		log.Println(err)
		return
	}
	if len(reaction) == 3 && reaction[2] == "refresh" {
		refresh = true
	}
	if len(reaction) == 3 && reaction[2] == "links" {
		links = true
	}
	if len(reaction) == 3 && reaction[2] == "toggle" {
		toggle = true
	}
	toggleDetails := false
	if len(reaction) == 3 && reaction[2] == "details" {
		stonesCacheMutex.Lock()
		if cache, exists := stonesCacheMap[reaction[1]]; exists {
			cache.details = !cache.details
			stonesCacheMap[reaction[1]] = cache
			refresh = true
		} else {
			toggleDetails = true
		}
		stonesCacheMutex.Unlock()
	}
	mode := ""
	if len(reaction) == 4 && reaction[2] == "mode" {
		mode = reaction[3]
	}

	sendStonesPageMode(client, e, false, reaction[1], refresh, links, toggle, mode, toggleDetails)
}

// getStonesComponents returns the action row buttons for the stones report.
func getStonesComponents(name string, page int, pageEnd int, currentMode string, hasImage bool, details bool) []dc.LayoutComponent {
	var buttons []dc.InteractiveComponent

	if pageEnd > 1 {
		buttons = append(buttons, dc.Button{
			Label:    fmt.Sprintf("Page %d/%d", page+1, pageEnd),
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("fd_stones#%s", name),
		})
	}
	buttons = append(buttons,
		dc.Button{
			Label:    "Refresh",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("fd_stones#%s#refresh", name),
		})

	if currentMode != "tile" {
		detailsStyle := dc.ButtonSecondary
		if details {
			detailsStyle = dc.ButtonPrimary
		}
		buttons = append(buttons, dc.Button{
			Label:    "Details",
			Style:    detailsStyle,
			CustomID: fmt.Sprintf("fd_stones#%s#details", name),
		})
	}

	if currentMode != "image" && hasImage {
		buttons = append(buttons, dc.Button{
			Label:    "Image",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("fd_stones#%s#mode#image", name),
		})
	}
	if currentMode != "table" {
		buttons = append(buttons, dc.Button{
			Label:    "Table",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("fd_stones#%s#mode#table", name),
		})
	}
	if currentMode != "tile" {
		buttons = append(buttons, dc.Button{
			Label:    "Tile",
			Style:    dc.ButtonSecondary,
			CustomID: fmt.Sprintf("fd_stones#%s#mode#tile", name),
		})
	}
	/*
		buttons = append(buttons,
			dc.Button{
				Label:    "staabmia links",
				Style:    dc.ButtonSecondary,
				CustomID: fmt.Sprintf("fd_stones#%s#links", name),
			})
	*/
	buttons = append(buttons,
		dc.Button{
			Label:    "Close",
			Style:    dc.ButtonDanger,
			CustomID: fmt.Sprintf("fd_stones#%s#close", name),
		})

	var rows []dc.LayoutComponent
	for i := 0; i < len(buttons); i += 5 {
		end := min(i+5, len(buttons))
		rows = append(rows, dc.ActionRow{Components: buttons[i:end]})
	}
	return rows
}

type stonesCache struct {
	uuidStr             string
	msgID               string
	displayTiles        bool
	imageTable          bool
	sentV2              bool
	lastComponents      []dc.LayoutComponent
	tableData           stonesTableData
	header              string
	footer              string
	tableHeader         string
	table               []string
	page                int
	pages               int
	expirationTimestamp time.Time
	contractID          string
	coopID              string
	eiID                string
	details             bool
	soloName            string
	useBuffHistory      bool
	url                 string
	urlPage             int
	urlPages            []string
	private             bool
	LinkTime            time.Time
	tiles               []dc.EmbedField
}

var (
	stonesCacheMap   = make(map[string]stonesCache)
	stonesCacheMutex sync.Mutex
)
