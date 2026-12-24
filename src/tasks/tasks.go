package tasks

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mkmccarty/TokenTimeBoostBot/src/boost"
	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/events"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
	"github.com/mkmccarty/TokenTimeBoostBot/src/leaderboard"
	"github.com/mkmccarty/TokenTimeBoostBot/src/version"
)

const eggIncContractsURL string = "https://raw.githubusercontent.com/carpetsage/egg/main/periodicals/data/contracts.json"
const eggIncContractsFile string = "ttbb-data/ei-contracts.json"

const eggIncEventsURL string = "https://raw.githubusercontent.com/carpetsage/egg/main/periodicals/data/events.json"
const eggIncEventsFile string = "ttbb-data/ei-events.json"
const eggIncLegacyEventsURL string = "https://raw.githubusercontent.com/carpetsage/egg/main/wasmegg/events/src/legacy_events.json"
const eggIncLegacyEventsFile string = "ttbb-data/ei-legacy-events.json"

const eggIncCustomEggsURL string = "https://raw.githubusercontent.com/carpetsage/egg/main/periodicals/data/customeggs.json"
const eggIncCustomEggsFile string = "ttbb-data/ei-customeggs.json"

const eggIncDataSchemaURL string = "https://raw.githubusercontent.com/carpetsage/egg/main/lib/artifacts/data.schema.json"
const eggIncDataSchemaFile string = "ttbb-data/ei-data.schema.json"

const eggIncEiAfxDataURL string = "https://raw.githubusercontent.com/carpetsage/egg/main/wasmegg/_common/eiafx/eiafx-data.json"
const eggIncEiAfxDataFile string = "ttbb-data/ei-afx-data.json"

const eggIncEiAfxConfigURL string = "https://raw.githubusercontent.com/carpetsage/egg/main/wasmegg/_common/eiafx/eiafx-config.json"
const eggIncEiAfxConfigFile string = "ttbb-data/ei-afx-config.json"

const eggIncEiResearchesURL string = "https://raw.githubusercontent.com/carpetsage/egg/refs/heads/main/lib/researches.json"
const eggIncEiResearchesFile string = "ttbb-data/ei-researches.json"

var eggIncTokenComplaintsURL = "https://raw.githubusercontent.com/mkmccarty/TokenTimeBoostBot/refs/heads/main/data/token-complaints.json"
var eggIncTokenComplaintsFile = "ttbb-data/token-complaints.json"

var eggIncStatusMessagesURL = "https://raw.githubusercontent.com/mkmccarty/TokenTimeBoostBot/refs/heads/main/data/status-messages.json"
var eggIncStatusMessagesFile = "ttbb-data/status-messages.json"

const eggscapeCoopIDURL string = "https://raw.githubusercontent.com/mkmccarty/TokenTimeBoostBot/refs/heads/main/data/coopid-eggscape.json"
const eggscapeCoopIDFile string = "ttbb-data/coopid-eggscape.json"

func init() {
	boost.SetTokenComplaintsRefresher(RefreshTokenComplaints)
	boost.SetStatusMessagesRefresher(RefreshStatusMessages)
	boost.SetBannerPruner(PruneOldGeneratedBanners)
}

var lastContractUpdate time.Time
var lastEventUpdate time.Time

// GetSlashForceDownloadCommand returns a home-guild-only command to force re-download all data files.
func GetSlashForceDownloadCommand(cmd string) *dc.Command {
	adminPermission := dc.PermissionAdministrator

	guildID := guildstate.GetGuildSettingString("DEFAULT", "home_guild")
	if guildID == "" {
		guildID = "DISABLED"
	}

	command := dc.Command{
		Name:                     cmd,
		Description:              "Force re-download of all Egg Inc data and image files.",
		GuildID:                  guildID,
		DefaultMemberPermissions: &adminPermission,
		Contexts:                 []dc.InteractionContext{dc.ContextGuild},
		IntegrationTypes:         []dc.IntegrationType{dc.IntegrationGuildInstall},
		Options: []dc.Option{
			dc.StringOption{
				Name:        "target",
				Description: "Which files to force download",
				Required:    true,
				Choices: []dc.Choice[string]{
					{Name: "all", Value: "all"},
					{Name: "contracts+events", Value: "periodicals"},
					{Name: "rare files (afx/researches/etc)", Value: "rare"},
					{Name: "images (egg/banner)", Value: "images"},
				},
			},
		},
	}
	return &command
}

// HandleForceDownload handles the home-guild force-download command through the
// dc facade.
//
// It still takes a raw session because the download work it kicks off reaches
// into packages that are not on the facade yet.
func HandleForceDownload(client dc.Client, e *dc.CommandEvent) {
	userID := e.UserID()

	perms, err := client.UserChannelPermissions(userID, e.ChannelID())
	if err != nil {
		log.Println(err)
		_ = e.Respond(dc.Message{
			Content:   "Unable to verify your permissions right now. Please try again.",
			Ephemeral: true,
		})
		return
	}
	if !perms.Administrator() && userID != config.AdminUserID {
		_ = e.Respond(dc.Message{
			Content:   "You are not authorized to use this command.",
			Ephemeral: true,
		})
		return
	}

	_ = e.Defer(true)

	target := ""
	if opt, ok := e.OptString("target"); ok {
		target = opt
	}

	var lines []string
	dl := func(url, file string) {
		if downloadEggIncData(url, file, true, 0) {
			lines = append(lines, fmt.Sprintf("+ updated: %s", file))
		} else {
			lines = append(lines, fmt.Sprintf("  unchanged: %s", file))
		}
	}

	switch target {
	case "all", "periodicals":
		dl(eggIncContractsURL, eggIncContractsFile)
		dl(eggIncEventsURL, eggIncEventsFile)
		if target == "periodicals" {
			break
		}
		fallthrough
	case "rare":
		dl(eggIncLegacyEventsURL, eggIncLegacyEventsFile)
		dl(eggIncCustomEggsURL, eggIncCustomEggsFile)
		dl(eggIncDataSchemaURL, eggIncDataSchemaFile)
		dl(eggIncEiAfxConfigURL, eggIncEiAfxConfigFile)
		dl(eggIncEiAfxDataURL, eggIncEiAfxDataFile)
		dl(eggIncEiResearchesURL, eggIncEiResearchesFile)
		dl(eggIncTokenComplaintsURL, eggIncTokenComplaintsFile)
		dl(eggIncStatusMessagesURL, eggIncStatusMessagesFile)
		dl(eggscapeCoopIDURL, eggscapeCoopIDFile)
	case "images":
		_ = os.Remove(config.BannerPath + "/.last_scan")
		if err := bottools.DownloadLatestEggImages(config.BannerPath); err != nil {
			lines = append(lines, fmt.Sprintf("images error: %v", err))
		} else {
			lines = append(lines, "+ images rescanned")
		}
	}

	if target == "all" {
		_ = os.Remove(config.BannerPath + "/.last_scan")
		if err := bottools.DownloadLatestEggImages(config.BannerPath); err != nil {
			lines = append(lines, fmt.Sprintf("images error: %v", err))
		} else {
			lines = append(lines, "+ images rescanned")
		}
	}

	result := fmt.Sprintf("Force download complete (`%s`):\n```\n%s\n```", target, strings.Join(lines, "\n"))
	_ = e.Followup(dc.Message{Content: result, Ephemeral: true})
}

// GetSlashReloadContractsCommand returns the command definition for reloading contracts
func GetSlashReloadContractsCommand(cmd string) *dc.Command {
	var adminPermission int64
	command := dc.Command{
		Name:                     cmd,
		Description:              "Manual check for new Egg Inc contract data.",
		DefaultMemberPermissions: &adminPermission,
		Contexts:                 []dc.InteractionContext{dc.ContextGuild},
		IntegrationTypes:         []dc.IntegrationType{dc.IntegrationGuildInstall},
	}
	return &command
}

func listActiveContractsForSummary() []string {
	now := time.Now().UTC()

	ei.EggIncContractsMutex.RLock()
	defer ei.EggIncContractsMutex.RUnlock()

	type activeContractSummary struct {
		id        string
		validFrom time.Time
	}

	activeContracts := make([]activeContractSummary, 0)
	for _, contract := range ei.EggIncContracts {
		if contract.Predicted {
			continue
		}
		if !contract.ValidFrom.IsZero() && now.Before(contract.ValidFrom) {
			continue
		}
		if !contract.ValidUntil.IsZero() && !now.Before(contract.ValidUntil) {
			continue
		}
		activeContracts = append(activeContracts, activeContractSummary{
			id:        contract.ID,
			validFrom: contract.ValidFrom,
		})
	}

	sort.Slice(activeContracts, func(i, j int) bool {
		if activeContracts[i].validFrom.Equal(activeContracts[j].validFrom) {
			return activeContracts[i].id < activeContracts[j].id
		}
		if activeContracts[i].validFrom.IsZero() {
			return true
		}
		if activeContracts[j].validFrom.IsZero() {
			return false
		}
		return activeContracts[i].validFrom.Before(activeContracts[j].validFrom)
	})

	activeContractIDs := make([]string, 0, len(activeContracts))
	for _, contract := range activeContracts {
		activeContractIDs = append(activeContractIDs, contract.id)
	}

	return activeContractIDs
}

func summarizeOngoingEventsForReload() (int, []string) {
	ei.EventMutex.Lock()
	eventsSnapshot := append([]ei.EggEvent(nil), ei.EggIncEvents...)
	ei.EventMutex.Unlock()

	if len(eventsSnapshot) == 0 {
		return 0, nil
	}

	sort.Slice(eventsSnapshot, func(i, j int) bool {
		return eventsSnapshot[i].EndTime.Before(eventsSnapshot[j].EndTime)
	})

	eventParts := make([]string, 0, len(eventsSnapshot))
	for _, event := range eventsSnapshot {
		eventName := strings.TrimSpace(event.Message)
		if eventName == "" {
			eventName = strings.TrimSpace(event.EventType)
		}
		if eventName == "" {
			eventName = "unknown-event"
		}
		if event.Multiplier > 0 {
			eventName = fmt.Sprintf("%s (x%.2g)", eventName, event.Multiplier)
		}
		eventParts = append(eventParts, eventName)
	}

	return len(eventsSnapshot), eventParts
}

// HandleReloadContracts handles the reload-contracts command through the dc
// facade.
//
// It still takes a raw session because the reload work reaches into packages
// that are not on the facade yet.
func HandleReloadContracts(client dc.Client, e *dc.CommandEvent) {
	str := "No updated Egg Inc contract data available.\n"

	updateProgress := func(lines []string) {
		if err := e.EditResponse(dc.Message{Content: strings.Join(lines, "\n")}); err != nil {
			log.Printf("reload-contracts status update failed: %v", err)
		}
	}

	userID := e.UserID()

	// Only allow command if users is in the admin list
	perms, err := client.UserChannelPermissions(userID, e.ChannelID())
	if err != nil {
		log.Println(err)
	}
	if !perms.Administrator() && userID != config.AdminUserID {
		_ = e.Respond(dc.Message{
			Content:   "You are not authorized to use this command.",
			Ephemeral: true,
		})
		return
	}

	_ = e.Defer(true)

	progressLines := []string{
		"Running manual Egg Inc data checks...",
		"- Contracts feed: checking...",
		"- Events feed: waiting...",
		"- Emotes refresh: waiting...",
		"- Periodicals refresh: waiting...",
	}
	updateProgress(progressLines)

	lastContractUpdate = time.Time{}
	lastEventUpdate = time.Time{}
	contractsUpdated := downloadEggIncData(eggIncContractsURL, eggIncContractsFile, true, 23*time.Hour)
	if contractsUpdated {
		progressLines[1] = "- Contracts feed: updated"
	} else {
		progressLines[1] = "- Contracts feed: no change"
	}
	progressLines[2] = "- Events feed: checking..."
	updateProgress(progressLines)

	eventsUpdated := downloadEggIncData(eggIncEventsURL, eggIncEventsFile, true, 23*time.Hour)
	if eventsUpdated {
		progressLines[2] = "- Events feed: updated"
	} else {
		progressLines[2] = "- Events feed: no change"
	}
	progressLines[3] = "- Emotes refresh: running..."
	updateProgress(progressLines)

	bottools.LoadEmotesWithClient(client, true)
	progressLines[3] = "- Emotes refresh: complete"
	progressLines[4] = "- Periodicals refresh: running..."
	updateProgress(progressLines)

	events.GetPeriodicalsFromAPI(client)
	progressLines[4] = "- Periodicals refresh: complete"
	updateProgress(progressLines)

	// if lastContractUpdate or lastEventUpdate was updated within the last 1 minute
	// then we have new data
	activeContractIDs := listActiveContractsForSummary()
	activeContractCount := len(activeContractIDs)
	ongoingEventsCount, ongoingEventNames := summarizeOngoingEventsForReload()
	activeContractsSummary := "None"
	if activeContractCount > 0 {
		activeContractsSummary = strings.Join(activeContractIDs, ", ")
	}
	ongoingEventsSummary := "None"
	if ongoingEventsCount > 0 {
		ongoingEventsSummary = strings.Join(ongoingEventNames, ", ")
	}

	if time.Since(lastContractUpdate) < 1*time.Minute || time.Since(lastEventUpdate) < 1*time.Minute {
		str = "Updated Egg Inc contract data:.\n"
	}
	str += fmt.Sprintf("**Boost Bot version:** %s\n", version.Version)
	str += fmt.Sprintf("**Active contracts:** %d\n", activeContractCount)
	str += fmt.Sprintf("**Active contract IDs:** %s\n", activeContractsSummary)
	str += fmt.Sprintf("**Current events:** %d\n", ongoingEventsCount)
	str += fmt.Sprintf("**Event summary:** %s\n", ongoingEventsSummary)
	str += fmt.Sprintf("**Collegeggtibles:** %d\n", len(ei.CustomEggMap))
	if config.IsDevBot() {
		progressLines = append(progressLines, "- Dev config refresh: running...")
		updateProgress(progressLines)
		ei.GetConfigFromAPI(client)
		progressLines[len(progressLines)-1] = "- Dev config refresh: complete"
		updateProgress(progressLines)
	}

	progressLines = append(progressLines, "- Contract egg metadata sync: running...")
	updateProgress(progressLines)

	// I want to go through all the active contracts and update their EggName and EggEmoji field.
	// Use the original Contract data for that info
	boost.UpdateAllContractsEggInfo()
	progressLines[len(progressLines)-1] = "- Contract egg metadata sync: complete"

	PruneOldGeneratedBanners()

	finalContent := strings.Join(progressLines, "\n") + "\n\n" + str
	if err := e.EditResponse(dc.Message{Content: finalContent}); err != nil {
		log.Printf("reload-contracts final status update failed: %v", err)
	}

}

// manifestEntry tracks the last download check time and ETag for a data file.
type manifestEntry struct {
	LastCheck time.Time `json:"last_check"`
	ETag      string    `json:"etag,omitempty"`
}

var rareFetchRandMu sync.Mutex
var rareFetchRand = rand.New(rand.NewSource(time.Now().UnixNano()))

// rareFetchInterval returns a randomized duration between 20 and 30 days,
// used for files that change infrequently to spread out network checks.
func rareFetchInterval() time.Duration {
	rareFetchRandMu.Lock()
	defer rareFetchRandMu.Unlock()
	return time.Duration(20+rareFetchRand.Intn(11)) * 24 * time.Hour
}

var manifestMutex sync.Mutex
var downloadFileLocks sync.Map

func lockDownloadFile(filename string) func() {
	mu, _ := downloadFileLocks.LoadOrStore(filename, &sync.Mutex{})
	fileMu := mu.(*sync.Mutex)
	fileMu.Lock()
	return fileMu.Unlock
}

func writeFileAtomic(filename string, content []byte, perm os.FileMode) error {
	dir := filepath.Dir(filename)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp(dir, filepath.Base(filename)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()

	n, err := tmpFile.Write(content)
	if err != nil {
		_ = tmpFile.Close()
		return err
	}
	if n != len(content) {
		_ = tmpFile.Close()
		return io.ErrShortWrite
	}
	if err := tmpFile.Chmod(perm); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	if err := os.Rename(tmpName, filename); err != nil {
		return err
	}

	return nil
}

func getManifestEntry(filename string) manifestEntry {
	manifestMutex.Lock()
	defer manifestMutex.Unlock()
	data, err := os.ReadFile("ttbb-data/download-manifest.json")
	if err != nil {
		return manifestEntry{}
	}
	var manifest map[string]manifestEntry
	if err := jsonv2.Unmarshal(data, &manifest); err != nil {
		return manifestEntry{}
	}
	return manifest[filename]
}

func updateManifestEntry(filename string, etag string) {
	manifestMutex.Lock()
	defer manifestMutex.Unlock()
	var manifest map[string]manifestEntry
	data, err := os.ReadFile("ttbb-data/download-manifest.json")
	if err == nil {
		_ = jsonv2.Unmarshal(data, &manifest)
	}
	if manifest == nil {
		manifest = make(map[string]manifestEntry)
	}
	manifest[filename] = manifestEntry{LastCheck: time.Now(), ETag: etag}
	if b, err := jsonv2.Marshal(manifest, jsontext.WithIndent("  ")); err == nil {
		_ = writeFileAtomic("ttbb-data/download-manifest.json", b, 0644)
	}
}

func crondownloadEggIncData() {
	downloadEggIncData(eggIncContractsURL, eggIncContractsFile, false, 23*time.Hour)
	downloadEggIncData(eggIncEventsURL, eggIncEventsFile, false, 23*time.Hour)
	downloadEggIncData(eggIncCustomEggsURL, eggIncCustomEggsFile, false, rareFetchInterval())
}

var (
	bannerFileRegex       = regexp.MustCompile(`(?i)^(.+)-b[a-z0-9](?:[-_].*)?\.png$`)
	legacyBannerFileRegex = regexp.MustCompile(`(?i)^b-(.+)\.png$`)
)

func extractContractIDFromBannerFileName(name string) string {
	if matches := bannerFileRegex.FindStringSubmatch(name); len(matches) == 2 {
		return strings.ToLower(matches[1])
	}
	if matches := legacyBannerFileRegex.FindStringSubmatch(name); len(matches) == 2 {
		return strings.ToLower(matches[1])
	}
	return ""
}

// PruneOldGeneratedBanners removes generated banner files from config.BannerOutputPath
// that do not belong to current unexpired periodicals contracts or active Boost Bot contracts.
func PruneOldGeneratedBanners() int {
	outputPath := config.BannerOutputPath
	if outputPath == "" {
		return 0
	}

	entries, err := os.ReadDir(outputPath)
	if err != nil {
		log.Printf("Banner prune skipped, unable to read %s: %v", outputPath, err)
		return 0
	}

	keepContractIDs := make(map[string]bool)

	// 1. Current periodicals contracts that are not expired
	now := time.Now().UTC()
	ei.EggIncContractsMutex.RLock()
	for _, c := range ei.EggIncContracts {
		if c.ID == "" {
			continue
		}
		if c.ValidUntil.IsZero() || now.Before(c.ValidUntil) {
			keepContractIDs[strings.ToLower(c.ID)] = true
		}
	}
	for id, c := range ei.EggIncContractsAll {
		if !c.ValidUntil.IsZero() && now.Before(c.ValidUntil) {
			keepContractIDs[strings.ToLower(id)] = true
		}
	}
	ei.EggIncContractsMutex.RUnlock()

	// 2. Active Boost Bot contracts
	for _, id := range boost.GetActiveContractIDs() {
		if id != "" {
			keepContractIDs[strings.ToLower(id)] = true
		}
	}

	pruned := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := entry.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".png") {
			continue
		}

		cid := extractContractIDFromBannerFileName(name)
		if cid == "" || keepContractIDs[cid] {
			continue
		}

		fullPath := filepath.Join(outputPath, name)
		if err := os.Remove(fullPath); err != nil {
			log.Printf("Banner prune failed for %s: %v", fullPath, err)
			continue
		}
		pruned++
	}

	if pruned > 0 {
		log.Printf("Banner prune removed %d old generated images from %s", pruned, outputPath)
	}

	return pruned
}

func cronPruneOldGeneratedBanners() {
	PruneOldGeneratedBanners()
}

func downloadEggIncData(urlStr string, filename string, force bool, maxAge time.Duration) bool {
	unlock := lockDownloadFile(filename)
	defer unlock()

	entry := getManifestEntry(filename)

	fileExists := false
	if fi, err := os.Stat(filename); err == nil {
		fileExists = true
		if !force {
			// If this manifest entry has never captured an ETag yet, do one
			// network validation pass so we can persist metadata and stop relying
			// on file mtime fallback indefinitely.
			if entry.LastCheck.IsZero() && entry.ETag == "" {
				// continue to network request
			} else {
				lastCheck := entry.LastCheck
				if lastCheck.IsZero() {
					// No manifest entry yet; use file modification time to avoid
					// unnecessary network requests during development restarts.
					lastCheck = fi.ModTime()
				}
				if time.Since(lastCheck) < maxAge {
					return false
				}
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		log.Printf("Failed to create request for %s: %v", urlStr, err)
		return false
	}

	// Use ETag for a conditional GET — avoids downloading unchanged content
	// and does not count against the GitHub API rate limit since we hit
	// raw.githubusercontent.com directly.
	if fileExists && entry.ETag != "" {
		req.Header.Set("If-None-Match", entry.ETag)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("Failed to fetch %s: %v", urlStr, err)
		return false
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			log.Printf("Failed to close: %v", err)
		}
	}()

	if resp.StatusCode == http.StatusNotModified {
		// Content unchanged; refresh the manifest timestamp
		updateManifestEntry(filename, entry.ETag)
		return false
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		log.Printf("Download failed with status %s for %s", resp.Status, urlStr)
		return false
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Print(err)
		return false
	}

	// Save to disk
	err = writeFileAtomic(filename, body, 0644)
	if err != nil {
		log.Print(err)
		return false
	}

	updateManifestEntry(filename, resp.Header.Get("ETag"))

	// Notify bot of new data
	switch filename {
	case eggIncContractsFile:
		boost.LoadContractData(filename)
		lastContractUpdate = time.Now()
		log.Printf("EI-Contracts. New data loaded, length: %d\n", int64(len(body)))
	case eggIncEventsFile:
		ei.LoadEventData(filename)
		lastEventUpdate = time.Now()
		log.Printf("EI-Events. New data loaded, length: %d\n", int64(len(body)))
	case eggIncLegacyEventsFile:
		ei.LoadLegacyEventData(filename)
		log.Printf("EI-Legacy-Events. New data loaded, length: %d\n", int64(len(body)))
	case eggIncEiAfxDataFile:
		err := ei.LoadArtifactsData(filename)
		if err != nil {
			log.Print(err)
		} else {
			log.Printf("EI-AFX-Data. New data loaded, length: %d\n", int64(len(body)))
		}
	case eggIncEiResearchesFile:
		ei.LoadResearchData(filename)
	case eggIncTokenComplaintsFile:
		ei.LoadTokenComplaints(filename)
	case eggIncStatusMessagesFile:
		ei.LoadStatusMessages(filename)
	case eggscapeCoopIDFile:
		boost.LoadEggscapeCoopIDs(filename)
	}
	return true
}

// RefreshTokenComplaints downloads the latest token complaints, replaces the file on disk,
// and reloads the internal data into memory.
func RefreshTokenComplaints() (int, error) {
	unlock := lockDownloadFile(eggIncTokenComplaintsFile)
	defer unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, eggIncTokenComplaintsURL, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to download %s: %w", eggIncTokenComplaintsURL, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			log.Printf("Failed to close response body: %v", cerr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, fmt.Errorf("download failed with status %s for %s", resp.Status, eggIncTokenComplaintsURL)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("failed to read response body: %w", err)
	}

	var complaintsLoaded ei.TokenComplaintsFile
	if err := jsonv2.Unmarshal(body, &complaintsLoaded); err != nil {
		return 0, fmt.Errorf("invalid token complaints JSON: %w", err)
	}

	if err := writeFileAtomic(eggIncTokenComplaintsFile, body, 0644); err != nil {
		return 0, fmt.Errorf("failed to write %s: %w", eggIncTokenComplaintsFile, err)
	}

	updateManifestEntry(eggIncTokenComplaintsFile, resp.Header.Get("ETag"))

	count, err := ei.ForceLoadTokenComplaints(eggIncTokenComplaintsFile)
	if err != nil {
		return 0, fmt.Errorf("failed to reload token complaints: %w", err)
	}

	log.Printf("EI-TokenComplaints. Refreshed data loaded, length: %d, complaints: %d\n", len(body), count)
	return count, nil
}

// RefreshStatusMessages downloads the latest status messages, replaces the file on disk,
// and reloads the internal data into memory.
func RefreshStatusMessages() (int, error) {
	unlock := lockDownloadFile(eggIncStatusMessagesFile)
	defer unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, eggIncStatusMessagesURL, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to download %s: %w", eggIncStatusMessagesURL, err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			log.Printf("Failed to close response body: %v", cerr)
		}
	}()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, fmt.Errorf("download failed with status %s for %s", resp.Status, eggIncStatusMessagesURL)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("failed to read response body: %w", err)
	}

	var messagesLoaded ei.StatusMessagesFile
	if err := jsonv2.Unmarshal(body, &messagesLoaded); err != nil {
		return 0, fmt.Errorf("invalid status messages JSON: %w", err)
	}

	if err := writeFileAtomic(eggIncStatusMessagesFile, body, 0644); err != nil {
		return 0, fmt.Errorf("failed to write %s: %w", eggIncStatusMessagesFile, err)
	}

	updateManifestEntry(eggIncStatusMessagesFile, resp.Header.Get("ETag"))

	count, err := ei.ForceLoadStatusMessages(eggIncStatusMessagesFile)
	if err != nil {
		return 0, fmt.Errorf("failed to reload status messages: %w", err)
	}

	log.Printf("EI-StatusMessages. Refreshed data loaded, length: %d, messages: %d\n", len(body), count)
	return count, nil
}

// scheduleDaily triggers a task every day at the specified local time
func scheduleDaily(hour, min, sec int, task func()) {
	go func() {
		for {
			now := time.Now()
			next := time.Date(now.Year(), now.Month(), now.Day(), hour, min, sec, 0, now.Location())
			if !now.Before(next) {
				next = next.AddDate(0, 0, 1)
			}
			time.Sleep(time.Until(next))
			task()
		}
	}()
}

// schedulePeriodicals natively handles Pacific Time (PST/PDT) and triggers polling
/*
	Here's the exact cron config for the cloudflare worker that triggers the github action that updates contracts.
	Normal contract time is either 16 or 17 utc depending on US daylight savings.
	at utc 16, 17, and 18 it checks on the hour and every minute for the first 9 minutes after and then every 5 minutes the rest of the hour. The rest of the time it checks every 30 minutes. It happens rarely but sometimes contracts get released late.

	TLDR yes it checks right at contract release time and also fairly frequently for the next hour or two after contract release time and then every 30 minutes
*/
func schedulePeriodicals(client dc.Client) {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		log.Printf("Error loading timezone America/Los_Angeles: %v", err)
		return
	}

	// Check if we missed today's load time upon startup
	now := time.Now().In(loc)
	todayLoadTime := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, loc)
	wd := now.Weekday()
	isPollDay := wd == time.Monday || wd == time.Wednesday || wd == time.Friday

	if now.After(todayLoadTime) {
		needsReload := true

		if !lastContractUpdate.IsZero() && lastContractUpdate.After(todayLoadTime) {
			needsReload = false
		} else if !lastEventUpdate.IsZero() && lastEventUpdate.After(todayLoadTime) {
			needsReload = false
		} else if fileInfo, err := os.Stat(eggIncContractsFile); err == nil && fileInfo.ModTime().In(loc).After(todayLoadTime) {
			needsReload = false
		} else if fileInfo, err := os.Stat(eggIncEventsFile); err == nil && fileInfo.ModTime().In(loc).After(todayLoadTime) {
			needsReload = false
		}

		if needsReload {
			if isPollDay {
				log.Println("Startup check: Periodicals data hasn't been updated since today's load time. Triggering reload loop.")
				go pollPeriodicalsUntilUpdated(client)
			} else {
				log.Println("Startup check: Periodicals data hasn't been updated since today's load time. Triggering single reload.")
				go events.GetPeriodicalsFromAPI(client)
			}
		}
	}

	for {
		now = time.Now().In(loc)
		// Set target time to 9:00:00 AM PT today
		next := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, loc)

		// If it's already past 9:00:00 AM PT, schedule for tomorrow
		if !now.Before(next) {
			next = next.AddDate(0, 0, 1)
		}

		// Sleep until the next 9:00:00 AM PT
		time.Sleep(time.Until(next))

		// Run retry loop on Mon, Wed, Fri; otherwise, run once
		wd = next.Weekday()
		if wd == time.Monday || wd == time.Wednesday || wd == time.Friday {
			go pollPeriodicalsUntilUpdated(client)
		} else {
			go events.GetPeriodicalsFromAPI(client)
		}
	}
}

// hasActiveContracts returns true if ei.EggIncContracts contains at least 6 non-predicted contracts,
// indicating the periodicals API has returned a full set of active contracts.
func hasActiveContracts() bool {
	count := 0
	for _, c := range ei.EggIncContracts {
		if !c.Predicted {
			count++
		}
	}
	return count >= 6
}

func pollPeriodicalsUntilUpdated(client dc.Client) {
	log.Println("Starting periodic checks for Egg Inc updates...")
	// Poll every minute for the first 9 minutes, then every 5 minutes for roughly 2 hours
	maxRetries := 32 // 10 attempts in the first 9 mins + 22 attempts every 5 mins
	for i := 0; i < maxRetries; i++ {
		gotEvents := events.GetPeriodicalsFromAPI(client)

		// Check if a manual reload successfully updated the contracts or events
		recentContract := !lastContractUpdate.IsZero() && time.Since(lastContractUpdate) < 5*time.Minute
		recentEvent := !lastEventUpdate.IsZero() && time.Since(lastEventUpdate) < 5*time.Minute
		activeContracts := hasActiveContracts()
		now := time.Now()
		todayEvents := events.HasEventsStartedToday(ei.EggIncEvents, now)
		ongoingEvents := events.HasOngoingEventsNow(ei.EggIncEvents, now)
		hasTodayEvent := len(todayEvents) > 0

		if activeContracts && hasTodayEvent {
			log.Printf("Periodicals successfully updated via manual reload. Today's events (%d):", len(todayEvents))
			for idx, event := range todayEvents {
				log.Printf("  [%d/%d] type=%s ultra=%t multiplier=%.2f start=%s end=%s",
					idx+1,
					len(todayEvents),
					event.EventType,
					event.Ultra,
					event.Multiplier,
					event.StartTime.In(time.Local).Format(time.RFC3339),
					event.EndTime.In(time.Local).Format(time.RFC3339),
				)
			}

			ongoingNotToday := make([]ei.EggEvent, 0, len(ongoingEvents))
			for _, event := range ongoingEvents {
				eventStartedToday := false
				for _, todayEvent := range todayEvents {
					if todayEvent.ID == event.ID {
						eventStartedToday = true
						break
					}
				}
				if !eventStartedToday {
					ongoingNotToday = append(ongoingNotToday, event)
				}
			}

			if len(ongoingNotToday) > 0 {
				log.Printf("Other ongoing periodical events (%d):", len(ongoingNotToday))
				for idx, event := range ongoingNotToday {
					log.Printf("  [%d/%d] type=%s ultra=%t multiplier=%.2f start=%s end=%s",
						idx+1,
						len(ongoingNotToday),
						event.EventType,
						event.Ultra,
						event.Multiplier,
						event.StartTime.In(time.Local).Format(time.RFC3339),
						event.EndTime.In(time.Local).Format(time.RFC3339),
					)
				}
			} else {
				log.Print("No other ongoing periodical events right now.")
			}
			PruneOldGeneratedBanners()
			break
		}

		if recentContract || recentEvent || gotEvents {
			log.Printf("Detected periodicals activity but still waiting for complete data: active_contracts=%t event_started_today=%t",
				activeContracts,
				hasTodayEvent,
			)
		}

		var waitTime time.Duration
		if i < 9 {
			waitTime = 1 * time.Minute
		} else {
			waitTime = 5 * time.Minute
		}
		log.Printf("Update not yet detected, waiting %v before retrying...", waitTime)
		time.Sleep(waitTime)
	}
}

// scheduleImageDownloads natively handles Pacific Time (PST/PDT) and triggers an image pre-fetch at 8:55 AM.
func scheduleImageDownloads() {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		log.Printf("Error loading timezone America/Los_Angeles for images: %v", err)
		return
	}

	for {
		now := time.Now().In(loc)
		// Set target time to 8:55:00 AM PT today
		next := time.Date(now.Year(), now.Month(), now.Day(), 8, 55, 0, 0, loc)

		// If it's already past 8:55:00 AM PT, schedule for tomorrow
		if !now.Before(next) {
			next = next.AddDate(0, 0, 1)
		}

		// Sleep until the next 8:55:00 AM PT
		time.Sleep(time.Until(next))

		log.Println("Pre-fetching latest egg/banner images...")
		if err := bottools.DownloadLatestEggImages(config.BannerPath); err != nil {
			log.Printf("Error pre-fetching images: %v", err)
		}
	}
}

// ExecuteCronJob runs the cron jobs for the bot
func ExecuteCronJob(client dc.Client) {
	// Look for new Custom Eggs

	var err error
	ei.CustomEggMap, err = events.LoadCustomEggData()
	if err != nil {
		ei.CustomEggMap = make(map[string]*ei.EggIncCustomEgg)
		events.GetPeriodicalsFromAPI(client)
	}
	ei.SetColleggtibleValues()

	if !downloadEggIncData(eggIncContractsURL, eggIncContractsFile, false, 23*time.Hour) {
		boost.LoadContractData(eggIncContractsFile)
	}
	if !downloadEggIncData(eggIncEventsURL, eggIncEventsFile, false, 23*time.Hour) {
		ei.LoadEventData(eggIncEventsFile)
	}
	if !downloadEggIncData(eggIncLegacyEventsURL, eggIncLegacyEventsFile, false, rareFetchInterval()) {
		ei.LoadLegacyEventData(eggIncLegacyEventsFile)
	}
	downloadEggIncData(eggIncCustomEggsURL, eggIncCustomEggsFile, false, rareFetchInterval())
	downloadEggIncData(eggIncDataSchemaURL, eggIncDataSchemaFile, false, rareFetchInterval())
	downloadEggIncData(eggIncEiAfxConfigURL, eggIncEiAfxConfigFile, false, rareFetchInterval())

	if !downloadEggIncData(eggIncEiAfxDataURL, eggIncEiAfxDataFile, false, rareFetchInterval()) {
		err := ei.LoadArtifactsData(eggIncEiAfxDataFile)
		if err != nil {
			log.Print(err)
		}
	}

	if !downloadEggIncData(eggIncEiResearchesURL, eggIncEiResearchesFile, false, rareFetchInterval()) {
		ei.LoadResearchData(eggIncEiResearchesFile)
	}

	if !downloadEggIncData(eggIncTokenComplaintsURL, eggIncTokenComplaintsFile, false, rareFetchInterval()) {
		ei.LoadTokenComplaints(eggIncTokenComplaintsFile)
	}

	if !downloadEggIncData(eggIncStatusMessagesURL, eggIncStatusMessagesFile, false, rareFetchInterval()) {
		ei.LoadStatusMessages(eggIncStatusMessagesFile)
	}

	if !downloadEggIncData(eggscapeCoopIDURL, eggscapeCoopIDFile, false, rareFetchInterval()) {
		boost.LoadEggscapeCoopIDs(eggscapeCoopIDFile)
	}

	events.GetPeriodicalsFromAPI(client)

	// Archive contracts every 8 hours
	go func() {
		ticker := time.NewTicker(8 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			boost.ArchiveContracts(client)
		}
	}()

	// Want to check Egg Inc data once a day day minutes
	scheduleDaily(0, 0, 5, crondownloadEggIncData)

	// Prune old generated banners on startup and schedule daily at 00:30:05.
	PruneOldGeneratedBanners()
	scheduleDaily(0, 30, 5, cronPruneOldGeneratedBanners)

	// Start timezone-aware loop to poll Periodicals on Mon, Wed, Fri at 9 AM PT
	go schedulePeriodicals(client)

	// Start timezone-aware loop to pre-fetch images at 8:55 AM PT daily
	go scheduleImageDownloads()

	// Start weekly leaderboard collection run (Friday 15:00 PT)
	leaderboard.ScheduleWeeklyCollection(client)

	// Start Egg Day scheduler
	leaderboard.StartEggDayScheduler(client)

	log.Print("Cron jobs scheduled")
}
