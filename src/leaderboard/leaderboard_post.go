package leaderboard

import (
	"fmt"
	"log"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/mkmccarty/TokenTimeBoostBot/src/bottools"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/ei"
	"github.com/mkmccarty/TokenTimeBoostBot/src/guildstate"
)

const discordMessageCharLimit = 1900
const leaderboardUpdateConfirmationTTL = 1 * time.Minute

var rateLimitDelay = 2000 * time.Millisecond

const maxConcurrentChannels = 2

// PostProgress tracks the progress of posting multiple leaderboards, allowing for ETA estimation and progress reporting.
type PostProgress struct {
	mu            sync.Mutex
	TotalMetrics  int
	PostedMetrics int
	TotalDuration time.Duration
}

func (p *PostProgress) recordMetric(d time.Duration) (posted int, total int, avg time.Duration) {
	if p == nil {
		return 0, 0, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.PostedMetrics++
	p.TotalDuration += d
	if p.PostedMetrics > 0 {
		avg = time.Duration(int64(p.TotalDuration) / int64(p.PostedMetrics))
	}
	return p.PostedMetrics, p.TotalMetrics, avg
}

func (p *PostProgress) snapshot() (posted int, total int, avg time.Duration) {
	if p == nil {
		return 0, 0, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.PostedMetrics > 0 {
		avg = time.Duration(int64(p.TotalDuration) / int64(p.PostedMetrics))
	}
	return p.PostedMetrics, p.TotalMetrics, avg
}

func targetMemberSet(target string) map[string]struct{} {
	if target == "" {
		return nil
	}
	m := make(map[string]struct{})
	for _, k := range ExpandConfigKey(target) {
		m[k] = struct{}{}
	}
	return m
}

func intersectsTarget(memberKeys []string, targetSet map[string]struct{}) bool {
	if len(targetSet) == 0 {
		return true
	}
	for _, k := range memberKeys {
		if _, ok := targetSet[k]; ok {
			return true
		}
	}
	return false
}

func shouldProcessMember(lbType string, targetSet map[string]struct{}) bool {
	if len(targetSet) == 0 {
		return true
	}
	_, ok := targetSet[lbType]
	return ok
}

// PostLeaderboards triggers the posting task for all configured guilds (or a specific guild if guildID is provided).
// Channels are updated concurrently using a bounded worker pool, while requests within each channel
// are paced at optimal rate-limit throughput.
func PostLeaderboards(client dc.Client, snapDate string, guildID string, target string, action string, onProgress func(string)) {
	if client != nil {
		if guildID != "" {
			PruneGuildDepartedMembers(client, guildID)
		} else {
			PruneAllDepartedMembers(client)
		}
	}

	var configs []LBConfig
	var err error
	if guildID != "" {
		configs, err = GetGuildLBConfigs(guildID)
	} else {
		configs, err = GetAllLBConfigs()
	}
	if err != nil {
		log.Printf("leaderboard: PostLeaderboards: failed to load configs: %v", err)
		return
	}

	targetSet := targetMemberSet(target)

	var filteredConfigs []LBConfig
	for _, cfg := range configs {
		if target == "" {
			hasEggDay := false
			for _, k := range ExpandConfigKey(cfg.LBType) {
				if k == LBEggDaySEGain || k == LBEggDaySEPct {
					hasEggDay = true
					break
				}
			}
			if hasEggDay {
				continue
			}
		}
		if !intersectsTarget(ExpandConfigKey(cfg.LBType), targetSet) {
			continue
		}
		filteredConfigs = append(filteredConfigs, cfg)
	}
	configs = filteredConfigs

	var prog PostProgress
	for _, cfg := range configs {
		for _, lbType := range ExpandConfigKey(cfg.LBType) {
			if shouldProcessMember(lbType, targetSet) {
				prog.TotalMetrics++
			}
		}
	}

	if prog.TotalMetrics == 0 {
		log.Println("leaderboard: no leaderboards to post")
		return
	}

	// Group configs by ChannelID so that each channel's posts are sequential and rate-limited,
	// while different channels run concurrently.
	channelConfigs := make(map[string][]LBConfig)
	var channelOrder []string
	for _, cfg := range configs {
		if len(channelConfigs[cfg.ChannelID]) == 0 {
			channelOrder = append(channelOrder, cfg.ChannelID)
		}
		channelConfigs[cfg.ChannelID] = append(channelConfigs[cfg.ChannelID], cfg)
	}

	if onProgress != nil {
		onProgress(fmt.Sprintf("📬 Posting leaderboards across %d channel(s) (%d metrics total)...", len(channelOrder), prog.TotalMetrics))
	}

	sem := make(chan struct{}, maxConcurrentChannels)
	var wg sync.WaitGroup

	for _, chID := range channelOrder {
		chID := chID
		cList := channelConfigs[chID]

		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			guildIDForChannel := cList[0].GuildID
			existingIndexMsgID := ""
			var pool *channelMessagePool
			if action != "bump" && action != "new" {
				existingIndexMsgID = guildstate.GetGuildSettingString(guildIDForChannel, channelIndexSettingKey(chID))
				pool = newChannelMessagePool(cList, targetSet, existingIndexMsgID)
			}

			if action == "new" && client != nil {
				if _, err := client.SendMessage(chID, dc.Message{Content: "———— LB Update ————"}); err != nil {
					log.Printf("leaderboard: failed to post separator in channel %s: %v", chID, err)
				} else {
					time.Sleep(rateLimitDelay)
				}
			}

			var postedMetrics []postedMetricInfo
			for _, cfg := range cList {
				metrics := postOneLeaderboard(client, cfg, snapDate, targetSet, action, existingIndexMsgID, pool, &prog, onProgress)
				postedMetrics = append(postedMetrics, metrics...)
			}

			newIndexMsgID := postChannelIndexWithPool(client, guildIDForChannel, chID, action, time.Now(), pool)
			if pool != nil && client != nil {
				for _, orphanID := range pool.remaining() {
					log.Printf("leaderboard: deleting orphaned pooled message %s in channel %s", orphanID, chID)
					_ = client.DeleteMessage(chID, orphanID)
					time.Sleep(rateLimitDelay)
				}
			}
			if newIndexMsgID != "" && newIndexMsgID != existingIndexMsgID {
				updatePostedMetricsIndexLink(client, guildIDForChannel, chID, snapDate, newIndexMsgID, postedMetrics)
			}
			postChannelUpdateConfirmation(client, chID)
		}()
	}

	wg.Wait()

	if onProgress != nil {
		onProgress("🏁 Weekly leaderboard update complete!")
	}
}

var (
	guildNameCache   = make(map[string]string)
	guildNameCacheMu sync.RWMutex
)

func resolveGuildName(client dc.Client, guildID string) string {
	if guildID == "" {
		return ""
	}
	guildNameCacheMu.RLock()
	name, ok := guildNameCache[guildID]
	guildNameCacheMu.RUnlock()
	if ok {
		return name
	}

	if client != nil {
		if g, err := client.Guild(guildID); err == nil && g != nil && g.Name != "" {
			guildNameCacheMu.Lock()
			guildNameCache[guildID] = g.Name
			guildNameCacheMu.Unlock()
			return g.Name
		}
	}
	return guildID
}

type postedMetricInfo struct {
	LBType    string
	MessageID string
}

// channelMessagePool manages an ordered pool of existing Discord message IDs
// in a channel during an "update" run so that leaderboards and the channel
// index reuse existing messages in order, append new ones at the bottom, and
// ensure the index is always the final message.
type channelMessagePool struct {
	ids     []string
	next    int
	missing map[string]bool
}

func newChannelMessagePool(cList []LBConfig, targetSet map[string]struct{}, existingIndexMsgID string) *channelMessagePool {
	reserved := make(map[string]bool)
	if len(targetSet) > 0 {
		for _, cfg := range cList {
			memberKeys := ExpandConfigKey(cfg.LBType)
			for i, lbType := range memberKeys {
				if !shouldProcessMember(lbType, targetSet) && i < len(cfg.MessageIDs) && cfg.MessageIDs[i] != "" {
					reserved[cfg.MessageIDs[i]] = true
				}
			}
		}
	}

	seen := make(map[string]bool)
	var ids []string
	addID := func(id string) {
		if id == "" || reserved[id] || seen[id] {
			return
		}
		seen[id] = true
		ids = append(ids, id)
	}

	for _, cfg := range cList {
		for _, id := range cfg.MessageIDs {
			addID(id)
		}
	}
	addID(existingIndexMsgID)

	// If all IDs are numeric Discord snowflakes, sort ascending so the pool
	// strictly follows top-to-bottom channel order even if a previous run left
	// the index above newly posted leaderboards.
	allNumeric := len(ids) > 1
	parsed := make([]uint64, len(ids))
	for i, id := range ids {
		v, err := strconv.ParseUint(id, 10, 64)
		if err != nil {
			allNumeric = false
			break
		}
		parsed[i] = v
	}
	if allNumeric {
		type idPair struct {
			raw string
			num uint64
		}
		pairs := make([]idPair, len(ids))
		for i := range ids {
			pairs[i] = idPair{raw: ids[i], num: parsed[i]}
		}
		sort.Slice(pairs, func(i, j int) bool {
			return pairs[i].num < pairs[j].num
		})
		for i := range pairs {
			ids[i] = pairs[i].raw
		}
	}

	return &channelMessagePool{
		ids:     ids,
		missing: make(map[string]bool),
	}
}

func (p *channelMessagePool) pop() (string, bool) {
	if p == nil || p.next >= len(p.ids) {
		return "", false
	}
	id := p.ids[p.next]
	p.next++
	return id, true
}

func (p *channelMessagePool) markMissing(id string) {
	if p != nil && id != "" {
		p.missing[id] = true
	}
}

func (p *channelMessagePool) remaining() []string {
	if p == nil || p.next >= len(p.ids) {
		return nil
	}
	var out []string
	for _, id := range p.ids[p.next:] {
		if id != "" && !p.missing[id] {
			out = append(out, id)
		}
	}
	return out
}

func editOrSendFromPool(client dc.Client, channelID string, components []dc.LayoutComponent, pool *channelMessagePool) (string, bool, error) {
	if pool != nil {
		for {
			candidateID, ok := pool.pop()
			if !ok {
				break
			}
			if _, err := client.EditMessage(channelID, candidateID, dc.Message{Components: components}); err != nil {
				log.Printf("leaderboard: failed to edit pooled message %s in channel %s: %v", candidateID, channelID, err)
				switch classifyEditFailure(err) {
				case editFailureRepost:
					pool.markMissing(candidateID)
					continue
				case editFailureChannelGone:
					return "", true, err
				case editFailureRetryLater:
					return candidateID, false, err
				}
			}
			return candidateID, false, nil
		}
	}

	msg, err := sendNewLBMessage(client, channelID, components)
	if err != nil {
		return "", isChannelNotFound(err), err
	}
	return msg.ID, false, nil
}

// postOneLeaderboard handles the expanded posting of a single config (which might be a group).
func postOneLeaderboard(client dc.Client, cfg LBConfig, snapDate string, targetSet map[string]struct{}, action string, indexMsgID string, pool *channelMessagePool, prog *PostProgress, onProgress func(string)) []postedMetricInfo {
	memberKeys := ExpandConfigKey(cfg.LBType)
	var newMsgIDs []string
	var postedMetrics []postedMetricInfo
	msgIDOffset := 0
	forceNewPosts := false

	switch action {
	case "bump":
		forceNewPosts = true
	case "new":
		forceNewPosts = true
		if len(targetSet) == 0 {
			cfg.MessageIDs = nil
		}
	}

	guildLabel := resolveGuildName(client, cfg.GuildID)
	indexURL := channelIndexURL(cfg.GuildID, cfg.ChannelID, indexMsgID)

	for _, lbType := range memberKeys {
		if !shouldProcessMember(lbType, targetSet) {
			existingID := ""
			if msgIDOffset < len(cfg.MessageIDs) {
				existingID = cfg.MessageIDs[msgIDOffset]
			}
			newMsgIDs = append(newMsgIDs, existingID)
			msgIDOffset++
			continue
		}

		def, ok := LBDefByKey(lbType)
		if !ok {
			log.Printf("leaderboard: unknown lb_type %q in group/config for guild %s", lbType, cfg.GuildID)
			if err := DeleteGuildLBConfig(cfg.GuildID, lbType); err != nil {
				log.Printf("leaderboard: failed to delete unknown lb_type %q for guild %s: %v", lbType, cfg.GuildID, err)
			} else {
				log.Printf("leaderboard: deleted unknown lb_type %q for guild %s", lbType, cfg.GuildID)
			}
			continue
		}

		if onProgress != nil {
			statusStr := fmt.Sprintf("📬 %s: Updating %s...", guildLabel, def.DisplayName)
			if prog != nil {
				posted, total, avg := prog.snapshot()
				if posted > 0 && total > posted {
					rem := total - posted
					workers := maxConcurrentChannels
					if workers < 1 {
						workers = 1
					}
					eta := (time.Duration(rem) * avg) / time.Duration(workers)
					finishTime := bottools.WrapTimestamp(time.Now().Add(eta).Unix(), bottools.TimestampLongTime)
					statusStr += fmt.Sprintf("\n-# ⏳ Estimating %ds remaining (~%d leaderboards left to post, finishing around %s).", int(eta.Seconds()), rem, finishTime)
				}
			}
			onProgress(statusStr)
		}

		start := time.Now()
		prevCount := len(newMsgIDs)
		postSingleMetric(client, cfg, lbType, snapDate, indexURL, pool, &newMsgIDs, &msgIDOffset, &forceNewPosts)
		if len(newMsgIDs) > prevCount {
			if msgID := newMsgIDs[len(newMsgIDs)-1]; msgID != "" {
				postedMetrics = append(postedMetrics, postedMetricInfo{
					LBType:    lbType,
					MessageID: msgID,
				})
			}
		}
		time.Sleep(rateLimitDelay)
		if prog != nil {
			prog.recordMetric(time.Since(start))
		}
	}

	// Clean up any leftover/orphaned messages from the channel that were not reused.
	// For "new" action we intentionally keep old messages and only post fresh ones.
	// When using a channel-wide pool, leftover messages are deleted after all configs
	// and the channel index finish drawing from the pool.
	if action != "new" && pool == nil {
		newMsgIDsMap := make(map[string]bool)
		for _, id := range newMsgIDs {
			if id != "" {
				newMsgIDsMap[id] = true
			}
		}
		for _, oldID := range cfg.MessageIDs {
			if oldID != "" && !newMsgIDsMap[oldID] {
				log.Printf("leaderboard: deleting orphaned message %s in channel %s", oldID, cfg.ChannelID)
				_ = client.DeleteMessage(cfg.ChannelID, oldID)
				time.Sleep(rateLimitDelay)
			}
		}
	}

	UpdateGuildLBConfigMessageIDs(cfg.GuildID, cfg.LBType, newMsgIDs)
	return postedMetrics
}

func postChannelUpdateConfirmation(client dc.Client, channelID string) {
	content := "✅ Leaderboards updated."
	msg, err := client.SendMessage(channelID, dc.Message{Content: content})
	if err != nil {
		log.Printf("leaderboard: failed to post channel update confirmation in %s: %v", channelID, err)
		return
	}

	go func(chID, msgID string) {
		time.Sleep(leaderboardUpdateConfirmationTTL)
		if err := client.DeleteMessage(chID, msgID); err != nil {
			log.Printf("leaderboard: failed to auto-delete channel update confirmation %s in %s: %v", msgID, chID, err)
		}
	}(channelID, msg.ID)
}

func channelIndexSettingKey(channelID string) string {
	return "lb_index_" + channelID
}

func channelIndexURL(guildID, channelID, indexMsgID string) string {
	if guildID == "" || channelID == "" || indexMsgID == "" {
		return ""
	}
	return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", guildID, channelID, indexMsgID)
}

type lbIndexEntry struct {
	DisplayName string
	MessageID   string
}

func buildChannelIndexComponents(guildID, channelID string, configs []LBConfig, postedAt time.Time) []dc.LayoutComponent {
	var entries []lbIndexEntry
	seen := make(map[string]bool)

	for _, cfg := range configs {
		if cfg.ChannelID != channelID {
			continue
		}
		memberKeys := ExpandConfigKey(cfg.LBType)
		for i, lbType := range memberKeys {
			if i >= len(cfg.MessageIDs) || cfg.MessageIDs[i] == "" {
				continue
			}
			if seen[lbType] {
				continue
			}
			def, ok := LBDefByKey(lbType)
			if !ok {
				continue
			}
			seen[lbType] = true
			entries = append(entries, lbIndexEntry{
				DisplayName: def.DisplayName,
				MessageID:   cfg.MessageIDs[i],
			})
		}
	}

	if len(entries) == 0 {
		return nil
	}

	title := fmt.Sprintf("## 📑 Leaderboard Index\n%s\n\n", bottools.WrapTimestamp(postedAt.Unix(), bottools.TimestampShortDateTime))
	var components []dc.LayoutComponent
	current := title
	for _, entry := range entries {
		line := fmt.Sprintf("- [%s](https://discord.com/channels/%s/%s/%s)\n", entry.DisplayName, guildID, channelID, entry.MessageID)
		if len(current)+len(line) > discordMessageCharLimit && current != title {
			components = append(components, dc.TextDisplay{Content: strings.TrimRight(current, "\n")})
			current = line
		} else {
			current += line
		}
	}
	if current != "" {
		components = append(components, dc.TextDisplay{Content: strings.TrimRight(current, "\n")})
	}
	return components
}

// postChannelIndex posts or updates the channel's leaderboard index message
// according to the requested action ("update", "bump", or "new") and returns
// the resulting index message ID if one is active.
func postChannelIndex(client dc.Client, guildID, channelID, action string, postedAt time.Time) string {
	return postChannelIndexWithPool(client, guildID, channelID, action, postedAt, nil)
}

func postChannelIndexWithPool(client dc.Client, guildID, channelID, action string, postedAt time.Time, pool *channelMessagePool) string {
	if client == nil || guildID == "" || channelID == "" {
		return ""
	}

	configs, err := GetGuildLBConfigs(guildID)
	if err != nil {
		log.Printf("leaderboard: postChannelIndex: failed to load configs for guild %s: %v", guildID, err)
		return ""
	}

	components := buildChannelIndexComponents(guildID, channelID, configs, postedAt)
	if len(components) == 0 {
		return ""
	}

	key := channelIndexSettingKey(channelID)
	oldMsgID := guildstate.GetGuildSettingString(guildID, key)
	forceNew := action == "bump" || action == "new"

	if !forceNew && pool != nil {
		msgID, channelGone, err := editOrSendFromPool(client, channelID, components, pool)
		if err != nil {
			if channelGone {
				guildstate.SetGuildSettingString(guildID, key, "")
				return ""
			}
			if msgID != "" {
				guildstate.SetGuildSettingString(guildID, key, msgID)
				return msgID
			}
			log.Printf("leaderboard: failed to post pooled index message in channel %s: %v", channelID, err)
			return ""
		}
		guildstate.SetGuildSettingString(guildID, key, msgID)
		return msgID
	}

	if !forceNew && oldMsgID != "" {
		if _, err := client.EditMessage(channelID, oldMsgID, dc.Message{Components: components}); err != nil {
			log.Printf("leaderboard: failed to edit index message %s in channel %s: %v", oldMsgID, channelID, err)
			switch classifyEditFailure(err) {
			case editFailureRepost:
				if msg, sendErr := sendNewLBMessage(client, channelID, components); sendErr == nil {
					guildstate.SetGuildSettingString(guildID, key, msg.ID)
					return msg.ID
				} else if isChannelNotFound(sendErr) {
					guildstate.SetGuildSettingString(guildID, key, "")
					return ""
				} else {
					log.Printf("leaderboard: failed to repost index message in channel %s: %v", channelID, sendErr)
					return ""
				}
			case editFailureChannelGone:
				guildstate.SetGuildSettingString(guildID, key, "")
				return ""
			case editFailureRetryLater:
				// Retain oldMsgID for the next update attempt.
			}
		}
		return oldMsgID
	}

	msg, err := sendNewLBMessage(client, channelID, components)
	if err != nil {
		if isChannelNotFound(err) {
			guildstate.SetGuildSettingString(guildID, key, "")
		} else {
			log.Printf("leaderboard: failed to post index message in channel %s: %v", channelID, err)
		}
		return ""
	}
	guildstate.SetGuildSettingString(guildID, key, msg.ID)

	if action == "bump" && oldMsgID != "" && oldMsgID != msg.ID {
		time.Sleep(rateLimitDelay)
		if err := client.DeleteMessage(channelID, oldMsgID); err != nil {
			log.Printf("leaderboard: failed to delete old index message %s in channel %s: %v", oldMsgID, channelID, err)
		}
	}
	return msg.ID
}

func updatePostedMetricsIndexLink(client dc.Client, guildID, channelID, snapDate, indexMsgID string, postedMetrics []postedMetricInfo) {
	indexURL := channelIndexURL(guildID, channelID, indexMsgID)
	if client == nil || indexURL == "" || len(postedMetrics) == 0 {
		return
	}

	for _, pm := range postedMetrics {
		if pm.MessageID == "" {
			continue
		}
		def, ok := LBDefByKey(pm.LBType)
		if !ok {
			continue
		}
		guildRows, prevMap := getGuildRows(pm.LBType, snapDate, guildID)
		if len(guildRows) == 0 {
			continue
		}
		componentBlocks := buildMetricComponentBlocks(def, pm.LBType, snapDate, guildRows, prevMap, indexURL)
		if len(componentBlocks) == 0 {
			continue
		}
		if _, err := client.EditMessage(channelID, pm.MessageID, dc.Message{Components: componentBlocks[0]}); err != nil {
			log.Printf("leaderboard: failed to add index link to %s (%s) in channel %s: %v", pm.LBType, pm.MessageID, channelID, err)
		}
		time.Sleep(rateLimitDelay)
	}
}

func parseTEFromDetails(details string) int {
	var te int
	if _, err := fmt.Sscanf(details, "te:%d", &te); err == nil {
		return te
	}
	if _, err := fmt.Sscanf(details, "%d TE", &te); err == nil {
		return te
	}
	return 0
}

func parseLayRateFromDetails(details string) (float64, bool) {
	idx := strings.Index(details, "lr:")
	if idx == -1 {
		return 0, false
	}
	var lr float64
	if _, err := fmt.Sscanf(details[idx:], "lr:%f", &lr); err == nil {
		return lr, true
	}
	return 0, false
}

func isVirtueLeaderboard(lbType string) bool {
	switch lbType {
	case LBVirtueStats, LBTETotal, LBCTETotal, LBVirtueShifts, LBTEPerShift, LBVirtueEggsSum,
		LBEggsCuriosity, LBEggsIntegrity, LBEggsHumility, LBEggsResilience, LBEggsKindness:
		return true
	default:
		return false
	}
}

func buildGuildPlayerShiftMap(snapDate string, guildID string) (hasShift map[string]bool, knownShift map[string]bool) {
	hasShift = make(map[string]bool)
	knownShift = make(map[string]bool)

	for _, r := range GetLeaderboardRows(LBVirtueShifts, snapDate, guildID) {
		knownShift[r.Player] = true
		if r.Value >= 1 {
			hasShift[r.Player] = true
		}
	}
	return hasShift, knownShift
}

func getGuildRows(lbType string, snapDate string, guildID string) ([]LBEntry, map[string]float64) {
	guildRows := GetLeaderboardRows(lbType, snapDate, guildID)
	if lbType == LBCXPWeeklyDelta {
		guildRows = buildWeeklyCSRows(snapDate, guildID)
	}
	prevSnapDate := GetPreviousSnapDateForGuild(guildID, lbType, snapDate)
	if prevSnapDate == "" {
		prevSnapDate = GetPreviousSnapDate(lbType, snapDate)
	}
	prevMap := make(map[string]float64)
	if prevSnapDate != "" {
		prevRows := GetLeaderboardRows(lbType, prevSnapDate, guildID)
		for _, r := range prevRows {
			prevMap[r.Player] = r.Value
		}
	}

	isShipLB := strings.HasPrefix(lbType, "ship_") || strings.HasPrefix(lbType, "std_ship_")
	isVirtueLB := isVirtueLeaderboard(lbType)
	var playerHasShift, playerKnownShift map[string]bool
	if isVirtueLB && lbType != LBVirtueShifts {
		playerHasShift, playerKnownShift = buildGuildPlayerShiftMap(snapDate, guildID)
	}

	var outRows []LBEntry
	for _, row := range guildRows {
		if !PlayerIsOptedIn(guildID, row.Player, lbType) {
			continue
		}

		if isShipLB && row.Value == 0 {
			continue
		}

		if isVirtueLB {
			if lbType == LBVirtueShifts {
				if row.Value < 1 {
					continue
				}
			} else if playerKnownShift[row.Player] && !playerHasShift[row.Player] {
				continue
			}
		}

		outRows = append(outRows, row)
	}
	return outRows, prevMap
}

func buildWeeklyCSRows(snapDate string, guildID string) []LBEntry {
	currentRows := GetLeaderboardRows(LBContractExp, snapDate, guildID)
	lookbackMap, hasLookback := findLookbackValueMap(LBContractExp, snapDate, guildID)

	out := make([]LBEntry, 0, len(currentRows))
	for _, r := range currentRows {
		delta := 0.0
		details := ""
		if hasLookback {
			if prev, ok := lookbackMap[r.Player]; ok {
				delta = r.Value - prev
			} else {
				details = "na"
			}
		} else {
			details = "na"
		}

		out = append(out, LBEntry{
			LBType:   LBCXPWeeklyDelta,
			Player:   r.Player,
			GameName: r.GameName,
			SnapDate: r.SnapDate,
			Value:    delta,
			Details:  details,
		})
	}

	// Weekly CS is a derived metric, so sort here by highest delta first.
	sort.Slice(out, func(i, j int) bool {
		iNA := out[i].Details == "na"
		jNA := out[j].Details == "na"
		if iNA != jNA {
			return !iNA
		}
		if out[i].Value == out[j].Value {
			return out[i].GameName < out[j].GameName
		}
		return out[i].Value > out[j].Value
	})

	return out
}

func findLookbackValueMap(lbType string, snapDate string, guildID string) (map[string]float64, bool) {
	out := make(map[string]float64)
	if prevSnapDate := GetPreviousSnapDateForGuild(guildID, lbType, snapDate); prevSnapDate != "" {
		rows := GetLeaderboardRows(lbType, prevSnapDate, guildID)
		if len(rows) > 0 {
			for _, r := range rows {
				out[r.Player] = r.Value
			}
			return out, true
		}
	}

	snapTime, err := time.Parse("2006-01-02", snapDate)
	if err != nil {
		return out, false
	}

	for daysBack := 7; daysBack >= 1; daysBack-- {
		candidateDate := snapTime.AddDate(0, 0, -daysBack).Format("2006-01-02")
		rows := GetLeaderboardRows(lbType, candidateDate, guildID)
		if len(rows) == 0 {
			continue
		}
		for _, r := range rows {
			out[r.Player] = r.Value
		}
		return out, true
	}

	return out, false
}

const leaderboardPageSize = 25

func buildMetricComponentBlocks(def LBDef, lbType, snapDate string, guildRows []LBEntry, prevMap map[string]float64, indexURL string) [][]dc.LayoutComponent {
	allBlocks := buildMessageBlocks(def, guildRows, snapDate, prevMap, 0, indexURL)
	usePagination := len(allBlocks) > 1
	page := 0

	if usePagination {
		pages := buildPaginatedPages(def, guildRows, snapDate, prevMap, indexURL)
		if len(pages) == 0 {
			return nil
		}
		if len(pages) == 1 {
			return [][]dc.LayoutComponent{{dc.TextDisplay{Content: pages[0]}}}
		}
		return [][]dc.LayoutComponent{
			{
				dc.TextDisplay{Content: pages[0]},
				dc.ActionRow{
					Components: []dc.InteractiveComponent{
						dc.Button{
							Label:    "Previous",
							Style:    dc.ButtonSecondary,
							CustomID: fmt.Sprintf("lb_p#%s#%s#%d", lbType, snapDate, page-1),
							Disabled: true,
						},
						dc.Button{
							Label:    "Next",
							Style:    dc.ButtonSecondary,
							CustomID: fmt.Sprintf("lb_p#%s#%s#%d", lbType, snapDate, page+1),
							Disabled: page >= len(pages)-1,
						},
					},
				},
			},
		}
	}

	out := make([][]dc.LayoutComponent, 0, len(allBlocks))
	for _, text := range allBlocks {
		out = append(out, []dc.LayoutComponent{
			dc.TextDisplay{Content: text},
		})
	}
	return out
}

func postSingleMetric(client dc.Client, cfg LBConfig, lbType, snapDate, indexURL string, pool *channelMessagePool, newMsgIDs *[]string, msgIDOffset *int, forceNewPosts *bool) {
	def, _ := LBDefByKey(lbType)
	guildRows, prevMap := getGuildRows(lbType, snapDate, cfg.GuildID)

	if len(guildRows) == 0 {
		log.Printf("leaderboard: no eligible guild members for %s in guild %s", lbType, cfg.GuildID)
		*newMsgIDs = append(*newMsgIDs, "")
		*msgIDOffset++
		return
	}

	componentBlocks := buildMetricComponentBlocks(def, lbType, snapDate, guildRows, prevMap, indexURL)
	for _, components := range componentBlocks {
		if !*forceNewPosts && pool != nil {
			msgID, channelGone, err := editOrSendFromPool(client, cfg.ChannelID, components, pool)
			if channelGone {
				log.Printf("leaderboard: channel %s not found for guild %s - deleting config", cfg.ChannelID, cfg.GuildID)
				_ = DeleteGuildLBConfig(cfg.GuildID, cfg.LBType)
				return
			}
			if err != nil && msgID == "" {
				log.Printf("leaderboard: failed to post pooled metric to channel %s: %v", cfg.ChannelID, err)
			}
			*newMsgIDs = append(*newMsgIDs, msgID)
			*msgIDOffset++
			continue
		}

		if !*forceNewPosts && *msgIDOffset < len(cfg.MessageIDs) && cfg.MessageIDs[*msgIDOffset] != "" {
			msgID := cfg.MessageIDs[*msgIDOffset]
			if _, err := client.EditMessage(cfg.ChannelID, msgID, dc.Message{Components: components}); err != nil {
				log.Printf("leaderboard: failed to edit message %s: %v", msgID, err)
				switch classifyEditFailure(err) {
				case editFailureRepost:
					// The message was orphaned/deleted. We must create a new one if the channel exists.
					*forceNewPosts = true
					if msg, err := sendNewLBMessage(client, cfg.ChannelID, components); err == nil {
						*newMsgIDs = append(*newMsgIDs, msg.ID)
					} else if isChannelNotFound(err) {
						log.Printf("leaderboard: channel %s not found for guild %s - deleting config", cfg.ChannelID, cfg.GuildID)
						_ = DeleteGuildLBConfig(cfg.GuildID, cfg.LBType)
						return
					} else {
						log.Printf("leaderboard: failed to post new message to channel %s: %v", cfg.ChannelID, err)
						*newMsgIDs = append(*newMsgIDs, "")
					}
				case editFailureChannelGone:
					log.Printf("leaderboard: channel %s not found for guild %s - deleting config", cfg.ChannelID, cfg.GuildID)
					_ = DeleteGuildLBConfig(cfg.GuildID, cfg.LBType)
					return
				case editFailureRetryLater:
					// For other errors (e.g. rate limit, transient), retain the ID to keep slot alignment
					*newMsgIDs = append(*newMsgIDs, msgID)
				}
			} else {
				*newMsgIDs = append(*newMsgIDs, msgID)
			}
		} else {
			if msg, err := sendNewLBMessage(client, cfg.ChannelID, components); err == nil {
				*newMsgIDs = append(*newMsgIDs, msg.ID)
			} else if isChannelNotFound(err) {
				log.Printf("leaderboard: channel %s not found for guild %s - deleting config", cfg.ChannelID, cfg.GuildID)
				_ = DeleteGuildLBConfig(cfg.GuildID, cfg.LBType)
				return
			} else {
				log.Printf("leaderboard: failed to post to channel %s: %v", cfg.ChannelID, err)
				*newMsgIDs = append(*newMsgIDs, "")
			}
		}
		*msgIDOffset++
	}
}

func HandleLBPageButton(e *dc.ComponentEvent) {
	parts := strings.Split(e.CustomID(), "#")
	if len(parts) < 4 {
		return
	}
	lbType := parts[1]
	snapDate := parts[2]
	page, _ := strconv.Atoi(parts[3])

	def, ok := LBDefByKey(lbType)
	if !ok {
		return
	}

	guildRows, prevMap := getGuildRows(lbType, snapDate, e.GuildID())
	if len(guildRows) == 0 {
		return
	}

	indexMsgID := guildstate.GetGuildSettingString(e.GuildID(), channelIndexSettingKey(e.ChannelID()))
	indexURL := channelIndexURL(e.GuildID(), e.ChannelID(), indexMsgID)
	pages := buildPaginatedPages(def, guildRows, snapDate, prevMap, indexURL)
	if len(pages) == 0 {
		return
	}
	if page < 0 {
		page = 0
	}
	if page >= len(pages) {
		page = len(pages) - 1
	}

	components := []dc.LayoutComponent{
		dc.TextDisplay{Content: pages[page]},
		dc.ActionRow{
			Components: []dc.InteractiveComponent{
				dc.Button{
					Label:    "Previous",
					Style:    dc.ButtonSecondary,
					CustomID: fmt.Sprintf("lb_p#%s#%s#%d", lbType, snapDate, page-1),
					Disabled: page <= 0,
				},
				dc.Button{
					Label:    "Next",
					Style:    dc.ButtonSecondary,
					CustomID: fmt.Sprintf("lb_p#%s#%s#%d", lbType, snapDate, page+1),
					Disabled: page >= len(pages)-1,
				},
			},
		},
	}

	_ = e.Update(dc.Message{Components: components})
}

func sendNewLBMessage(client dc.Client, channelID string, components []dc.LayoutComponent) (*dc.MessageRef, error) {
	return client.SendMessage(channelID, dc.Message{Components: components})
}

// editFailure is what a failed leaderboard message edit means for the config
// that produced it.
type editFailure int

const (
	// editFailureRetryLater is a transient failure (rate limit, network). The
	// message ID is kept so the config's slots stay aligned.
	editFailureRetryLater editFailure = iota
	// editFailureRepost means the message is gone but the channel is not, so
	// a replacement can be posted.
	editFailureRepost
	// editFailureChannelGone means the channel itself is gone and the guild's
	// config is stale.
	editFailureChannelGone
)

// classifyEditFailure decides what a failed edit means.
//
// Unknown Message is tested first because Discord answers it with HTTP 404,
// which isChannelNotFound also matches. Checking the channel first would treat
// a merely orphaned message as a dead channel and delete the guild's whole
// leaderboard config instead of reposting.
func classifyEditFailure(err error) editFailure {
	switch {
	case dc.IsUnknownMessage(err):
		return editFailureRepost
	case isChannelNotFound(err):
		return editFailureChannelGone
	default:
		return editFailureRetryLater
	}
}

// isChannelNotFound reports whether a failed call means the leaderboard's
// channel is gone, in which case the guild's config is dropped. A bare 404
// counts, so callers that could also be seeing a missing message must rule
// that out first — see classifyEditFailure.
func isChannelNotFound(err error) bool {
	return dc.IsUnknownChannel(err)
}

func prepareMessageParts(def LBDef, rows []LBEntry, snapDate string, prevMap map[string]float64, rankOffset int, indexURL string) (string, string, []string, string) {
	header := fmt.Sprintf("## 🏆 %s\n", def.DisplayName)
	if def.Key == LBCXPWeeklyDelta {
		header += fmt.Sprintf("### Week of %s\n", snapDate)
	}
	if def.Description != "" {
		header += fmt.Sprintf("> %s\n", def.Description)
	}

	colHeader, rowLines, footer := renderTable(def, rows, prevMap, rankOffset)
	if indexURL != "" {
		footer = fmt.Sprintf("-# [Index](%s) • %s", indexURL, strings.TrimPrefix(footer, "-# "))
	}
	return header, colHeader, rowLines, footer
}

// buildPaginatedPages formats leaderboard rows into one or more pages that each
// contain at most leaderboardPageSize rows and fit within discordMessageCharLimit
// while preserving the footer (index link and timestamp) on every page.
func buildPaginatedPages(def LBDef, rows []LBEntry, snapDate string, prevMap map[string]float64, indexURL string) []string {
	if len(rows) == 0 {
		return nil
	}
	header, colHeader, rowLines, footer := prepareMessageParts(def, rows, snapDate, prevMap, 0, indexURL)
	var pages []string
	current := header + colHeader
	rowsInPage := 0

	for _, line := range rowLines {
		candidate := current + line
		if rowsInPage > 0 && (rowsInPage >= leaderboardPageSize || len(candidate)+len("```\n")+len(footer) > discordMessageCharLimit) {
			pages = append(pages, current+"```\n"+footer)
			current = header + colHeader + line
			rowsInPage = 1
		} else {
			current = candidate
			rowsInPage++
		}
	}
	if rowsInPage > 0 {
		pages = append(pages, current+"```\n"+footer)
	}
	return pages
}

// buildMessageBlocks formats the leaderboard rows into one or more text blocks
// that each fit within discordMessageCharLimit.
func buildMessageBlocks(def LBDef, rows []LBEntry, snapDate string, prevMap map[string]float64, rankOffset int, indexURL string) []string {
	header, colHeader, rowLines, footer := prepareMessageParts(def, rows, snapDate, prevMap, rankOffset, indexURL)

	var blocks []string
	current := header + colHeader
	for _, line := range rowLines {
		candidate := current + line
		if len(candidate)+len("```\n")+len(footer) > discordMessageCharLimit {
			blocks = append(blocks, current+"```\n")
			current = header + colHeader + line
		} else {
			current = candidate
		}
	}
	if current != "" {
		blocks = append(blocks, current+"```\n"+footer)
	}
	return blocks
}

// renderTable returns the header, row lines, and footer for a leaderboard table.
func renderTable(def LBDef, rows []LBEntry, prevMap map[string]float64, rankOffset int) (string, []string, string) {
	_ = prevMap

	const maxNameChars = 15
	maxNameWidth := runewidth.StringWidth("Name")

	shortDisplayName := def.DisplayName
	if def.HeaderName != "" {
		shortDisplayName = def.HeaderName
	} else {
		switch def.Key {
		case LBEggsCuriosity:
			shortDisplayName = "Curiosity"
		case LBEggsIntegrity:
			shortDisplayName = "Integrity"
		case LBEggsHumility:
			shortDisplayName = "Humility"
		case LBEggsResilience:
			shortDisplayName = "Resilience"
		case LBEggsKindness:
			shortDisplayName = "Kindness"
		}
	}

	rankHeader := "Rank"
	rankWidth := runewidth.StringWidth(rankHeader)
	maxValOnlyWidth := runewidth.StringWidth(shortDisplayName)

	isEB := def.Key == LBEarningsBonus || def.Key == LBFutureEarningsBonus
	hasCTEComparisonColumn := def.Key == LBCTETotal
	hasTEColumn := def.Key == LBEggsCuriosity || def.Key == LBEggsIntegrity || def.Key == LBEggsHumility || def.Key == LBEggsResilience || def.Key == LBEggsKindness || def.Key == LBVirtueEggsSum
	isVirtueStats := def.Key == LBVirtueStats
	teWidth := runewidth.StringWidth("TE")
	virtueStatsCTEWidth := runewidth.StringWidth("CTE")
	virtueStatsPendingWidth := runewidth.StringWidth("Pend")
	virtueStatsDeliveredWidth := runewidth.StringWidth("Dlvrd")
	virtueStatsLayrateWidth := runewidth.StringWidth("Layrate")
	actualCTEWidth := runewidth.StringWidth("CTE")
	soulMirrorCommonWidth := runewidth.StringWidth("C")
	soulMirrorEpicWidth := runewidth.StringWidth("E")
	soulMirrorLegendaryWidth := runewidth.StringWidth("L")
	const soulMirrorMaxDigits = 5
	if hasCTEComparisonColumn {
		maxValOnlyWidth = runewidth.StringWidth("Pending")
	}
	if isEB {
		maxValOnlyWidth = runewidth.StringWidth("Nekkid")
	}
	maxDressedWidth := runewidth.StringWidth("Dressed")

	isTEPerShift := def.Key == LBTEPerShift
	tePerShiftTEWidth := runewidth.StringWidth("TE")
	tePerShiftShiftsWidth := runewidth.StringWidth("Shifts")

	isSEPerPrestige := def.Key == LBSEPerPrestige
	sePerPrestigeSEWidth := runewidth.StringWidth("SE")
	sePerPrestigePrestigesWidth := runewidth.StringWidth("Prestiges")

	isCraftingXP := def.Key == LBCraftingXP
	craftingLevelWidth := runewidth.StringWidth("Lvl")

	type rowInfo struct {
		row                       LBEntry
		rankStr                   string
		nameStr                   string
		displayValStr             string
		dressedValStr             string
		teStr                     string
		virtueStatsCTEStr         string
		virtueStatsPendingStr     string
		virtueStatsDeliveredStr   string
		virtueStatsLayrateStr     string
		actualCTEStr              string
		soulMirrorCommonStr       string
		soulMirrorEpicStr         string
		soulMirrorLegendaryStr    string
		tePerShiftTEStr           string
		tePerShiftShiftsStr       string
		sePerPrestigeSEStr        string
		sePerPrestigePrestigesStr string
		craftingLevelStr          string
	}
	infos := make([]rowInfo, 0, len(rows))

	formatCTE := func(v float64) string {
		return formatIntWithCommas(int64(math.Round(v)))
	}

	parseActualCTEFromDetails := func(details string) string {
		var actual float64
		if _, err := fmt.Sscanf(details, "actual:%f", &actual); err == nil {
			return formatCTE(actual)
		}
		return "-"
	}

	parseSoulMirrorTiersFromDetails := func(details string) (int, int, int) {
		var common, epic, legendary int
		if _, err := fmt.Sscanf(details, "(%d, %d, %d)", &common, &epic, &legendary); err == nil {
			return common, epic, legendary
		}
		if _, err := fmt.Sscanf(details, "%d, %d, %d", &common, &epic, &legendary); err == nil {
			return common, epic, legendary
		}
		return 0, 0, 0
	}

	parseTEPerShiftDetails := func(details string) (string, string) {
		var te int
		var shifts int
		if _, err := fmt.Sscanf(details, "te:%d shifts:%d", &te, &shifts); err == nil {
			return formatIntWithCommas(int64(te)), formatIntWithCommas(int64(shifts))
		}
		return "-", "-"
	}

	parseSEPerPrestigeDetails := func(details string) (string, string) {
		var se float64
		var prestiges int
		if _, err := fmt.Sscanf(details, "se:%g prestiges:%d", &se, &prestiges); err == nil {
			return FormatLBValue("ei", se), formatIntWithCommas(int64(prestiges))
		}
		return "-", "-"
	}

	lastRank := 0
	lastValue := 0.0
	for i, r := range rows {
		rank := i + 1 + rankOffset
		rankVal := r.Value
		if isVirtueStats {
			rankVal = parseVirtueStatsDelivered(r.Details)
		}
		isTie := false
		if i > 0 && rankVal == lastValue {
			rank = lastRank
			isTie = true
		}
		rankStr := fmt.Sprintf("#%d", rank)
		if isTie {
			rankStr = ""
		}
		if w := runewidth.StringWidth(rankStr); w > rankWidth {
			rankWidth = w
		}

		nameStr := truncateString(r.GameName, maxNameChars)
		if w := runewidth.StringWidth(nameStr); w > maxNameWidth {
			maxNameWidth = w
		}

		displayValStr := FormatLBValue(def.ValueFmt, r.Value)
		if def.Key == LBCXPWeeklyDelta {
			if r.Details == "na" {
				displayValStr = "-"
			} else {
				sign := "+"
				if r.Value < 0 {
					sign = "-"
				}
				displayValStr = sign + FormatLBValue(def.ValueFmt, absFloat(r.Value))
			}
		}
		if hasCTEComparisonColumn {
			displayValStr = formatCTE(r.Value)
		}
		if w := runewidth.StringWidth(displayValStr); w > maxValOnlyWidth {
			maxValOnlyWidth = w
		}

		dressedValStr := ""
		if isEB {
			if idx := strings.Index(r.Details, "dressed:"); idx != -1 {
				var dressed float64
				if _, err := fmt.Sscanf(r.Details[idx:], "dressed:%f", &dressed); err == nil {
					dressedValStr = FormatLBValue(def.ValueFmt, dressed)
				}
			}
			if w := runewidth.StringWidth(dressedValStr); w > maxDressedWidth {
				maxDressedWidth = w
			}
		}

		teStr := ""
		if hasTEColumn {
			teStr = fmt.Sprintf("%d", parseTEFromDetails(r.Details))
			if w := runewidth.StringWidth(teStr); w > teWidth {
				teWidth = w
			}
		}

		virtueStatsCTEStr, virtueStatsPendingStr, virtueStatsDeliveredStr, virtueStatsLayrateStr := "", "", "", ""
		if isVirtueStats {
			virtueStatsCTEStr = "-"
			virtueStatsPendingStr = "-"
			virtueStatsDeliveredStr = "-"
			virtueStatsLayrateStr = "home"
			var cte float64
			var pending int
			var eggs float64
			if _, err := fmt.Sscanf(r.Details, "cte:%f pending:%d eggs:%f", &cte, &pending, &eggs); err == nil {
				virtueStatsCTEStr = formatCTE(cte)
				virtueStatsPendingStr = fmt.Sprintf("%d", pending)
				virtueStatsDeliveredStr = FormatLBValue("ei", eggs)
			}
			if lr, ok := parseLayRateFromDetails(r.Details); ok {
				virtueStatsLayrateStr = ei.FormatEIValue(lr, map[string]any{"decimals": 2, "trim": true}) + "/hr"
			}
			if w := runewidth.StringWidth(virtueStatsCTEStr); w > virtueStatsCTEWidth {
				virtueStatsCTEWidth = w
			}
			if w := runewidth.StringWidth(virtueStatsPendingStr); w > virtueStatsPendingWidth {
				virtueStatsPendingWidth = w
			}
			if w := runewidth.StringWidth(virtueStatsDeliveredStr); w > virtueStatsDeliveredWidth {
				virtueStatsDeliveredWidth = w
			}
			if w := runewidth.StringWidth(virtueStatsLayrateStr); w > virtueStatsLayrateWidth {
				virtueStatsLayrateWidth = w
			}
		}

		actualCTEStr := ""
		if hasCTEComparisonColumn {
			actualCTEStr = parseActualCTEFromDetails(r.Details)
			if w := runewidth.StringWidth(actualCTEStr); w > actualCTEWidth {
				actualCTEWidth = w
			}
		}

		soulMirrorCommonStr, soulMirrorEpicStr, soulMirrorLegendaryStr := "", "", ""
		if def.Key == LBSoulMirrors {
			common, epic, legendary := parseSoulMirrorTiersFromDetails(r.Details)
			soulMirrorCommonStr = fmt.Sprintf("%d", common)
			soulMirrorEpicStr = fmt.Sprintf("%d", epic)
			soulMirrorLegendaryStr = fmt.Sprintf("%d", legendary)

			if w := runewidth.StringWidth(soulMirrorCommonStr); w > soulMirrorCommonWidth {
				soulMirrorCommonWidth = w
				if soulMirrorCommonWidth > soulMirrorMaxDigits {
					soulMirrorCommonWidth = soulMirrorMaxDigits
				}
			}
			if w := runewidth.StringWidth(soulMirrorEpicStr); w > soulMirrorEpicWidth {
				soulMirrorEpicWidth = w
				if soulMirrorEpicWidth > soulMirrorMaxDigits {
					soulMirrorEpicWidth = soulMirrorMaxDigits
				}
			}
			if w := runewidth.StringWidth(soulMirrorLegendaryStr); w > soulMirrorLegendaryWidth {
				soulMirrorLegendaryWidth = w
				if soulMirrorLegendaryWidth > soulMirrorMaxDigits {
					soulMirrorLegendaryWidth = soulMirrorMaxDigits
				}
			}
		}

		tePerShiftTEStr, tePerShiftShiftsStr, sePerPrestigeSEStr, sePerPrestigePrestigesStr := "", "", "", ""
		if isTEPerShift {
			tePerShiftTEStr, tePerShiftShiftsStr = parseTEPerShiftDetails(r.Details)
			if w := runewidth.StringWidth(tePerShiftTEStr); w > tePerShiftTEWidth {
				tePerShiftTEWidth = w
			}
			if w := runewidth.StringWidth(tePerShiftShiftsStr); w > tePerShiftShiftsWidth {
				tePerShiftShiftsWidth = w
			}
		} else if isSEPerPrestige {
			sePerPrestigeSEStr, sePerPrestigePrestigesStr = parseSEPerPrestigeDetails(r.Details)
			if w := runewidth.StringWidth(sePerPrestigeSEStr); w > sePerPrestigeSEWidth {
				sePerPrestigeSEWidth = w
			}
			if w := runewidth.StringWidth(sePerPrestigePrestigesStr); w > sePerPrestigePrestigesWidth {
				sePerPrestigePrestigesWidth = w
			}
		}

		craftingLevelStr := ""
		if isCraftingXP {
			craftingLevelStr = r.Details
			if w := runewidth.StringWidth(craftingLevelStr); w > craftingLevelWidth {
				craftingLevelWidth = w
			}
		}

		infos = append(infos, rowInfo{
			row:                       r,
			rankStr:                   rankStr,
			nameStr:                   nameStr,
			displayValStr:             displayValStr,
			dressedValStr:             dressedValStr,
			teStr:                     teStr,
			virtueStatsCTEStr:         virtueStatsCTEStr,
			virtueStatsPendingStr:     virtueStatsPendingStr,
			virtueStatsDeliveredStr:   virtueStatsDeliveredStr,
			virtueStatsLayrateStr:     virtueStatsLayrateStr,
			actualCTEStr:              actualCTEStr,
			soulMirrorCommonStr:       soulMirrorCommonStr,
			soulMirrorEpicStr:         soulMirrorEpicStr,
			soulMirrorLegendaryStr:    soulMirrorLegendaryStr,
			tePerShiftTEStr:           tePerShiftTEStr,
			tePerShiftShiftsStr:       tePerShiftShiftsStr,
			sePerPrestigeSEStr:        sePerPrestigeSEStr,
			sePerPrestigePrestigesStr: sePerPrestigePrestigesStr,
			craftingLevelStr:          craftingLevelStr,
		})

		lastRank = rank
		lastValue = rankVal
	}

	padField := func(s string, width int, align bottools.StringAlign) string {
		return " " + bottools.AlignString(s, width, align) + " "
	}

	var colHeader string
	if isEB {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField("Nekkid", maxValOnlyWidth, bottools.StringAlignRight),
			padField("Dressed", maxDressedWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	} else if hasCTEComparisonColumn {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField("Pending", maxValOnlyWidth, bottools.StringAlignRight),
			padField("CTE", actualCTEWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	} else if isVirtueStats {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField("TE", maxValOnlyWidth, bottools.StringAlignRight),
			padField("CTE", virtueStatsCTEWidth, bottools.StringAlignRight),
			padField("Pend", virtueStatsPendingWidth, bottools.StringAlignRight),
			padField("Dlvrd", virtueStatsDeliveredWidth, bottools.StringAlignRight),
			padField("Layrate", virtueStatsLayrateWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	} else if hasTEColumn {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField(shortDisplayName, maxValOnlyWidth, bottools.StringAlignRight),
			padField("TE", teWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	} else if def.Key == LBSoulMirrors {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField(shortDisplayName, maxValOnlyWidth, bottools.StringAlignRight),
			padField("C", soulMirrorCommonWidth, bottools.StringAlignRight),
			padField("E", soulMirrorEpicWidth, bottools.StringAlignRight),
			padField("L", soulMirrorLegendaryWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	} else if isTEPerShift {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField(shortDisplayName, maxValOnlyWidth, bottools.StringAlignRight),
			padField("TE", tePerShiftTEWidth, bottools.StringAlignRight),
			padField("Shifts", tePerShiftShiftsWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	} else if isSEPerPrestige {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField(shortDisplayName, maxValOnlyWidth, bottools.StringAlignRight),
			padField("SE", sePerPrestigeSEWidth, bottools.StringAlignRight),
			padField("Prestiges", sePerPrestigePrestigesWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	} else if isCraftingXP {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField(shortDisplayName, maxValOnlyWidth, bottools.StringAlignRight),
			padField("Lvl", craftingLevelWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	} else {
		headerLine := strings.Join([]string{
			padField(rankHeader, rankWidth, bottools.StringAlignLeft),
			padField("Name", maxNameWidth, bottools.StringAlignLeft),
			padField(shortDisplayName, maxValOnlyWidth, bottools.StringAlignRight),
		}, "|")
		colHeader = fmt.Sprintf("```\n%s\n%s\n", headerLine, strings.Repeat("-", runewidth.StringWidth(headerLine)))
	}

	rowLines := make([]string, 0, len(infos))
	for _, info := range infos {
		detail := ""
		if info.row.Details != "" && info.row.Details != "na" && !strings.HasPrefix(info.row.Details, "total:") && !strings.Contains(info.row.Details, "dressed:") && !strings.HasPrefix(info.row.Details, "te:") && !strings.HasSuffix(info.row.Details, " TE") && !strings.HasPrefix(info.row.Details, "actual:") && !strings.HasPrefix(info.row.Details, "se:") {
			detail = fmt.Sprintf(" (%s)", info.row.Details)
		}

		if isEB {
			rowLines = append(rowLines, fmt.Sprintf("%s%s\n", strings.Join([]string{
				padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
				padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
				padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
				padField(info.dressedValStr, maxDressedWidth, bottools.StringAlignRight),
			}, "|"), detail))
			continue
		}

		if hasCTEComparisonColumn {
			rowLines = append(rowLines, fmt.Sprintf("%s%s\n", strings.Join([]string{
				padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
				padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
				padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
				padField(info.actualCTEStr, actualCTEWidth, bottools.StringAlignRight),
			}, "|"), detail))
			continue
		}

		if isVirtueStats {
			rowLines = append(rowLines, fmt.Sprintf("%s\n", strings.Join([]string{
				padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
				padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
				padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
				padField(info.virtueStatsCTEStr, virtueStatsCTEWidth, bottools.StringAlignRight),
				padField(info.virtueStatsPendingStr, virtueStatsPendingWidth, bottools.StringAlignRight),
				padField(info.virtueStatsDeliveredStr, virtueStatsDeliveredWidth, bottools.StringAlignRight),
				padField(info.virtueStatsLayrateStr, virtueStatsLayrateWidth, bottools.StringAlignRight),
			}, "|")))
			continue
		}

		if hasTEColumn {
			rowLines = append(rowLines, fmt.Sprintf("%s%s\n", strings.Join([]string{
				padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
				padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
				padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
				padField(info.teStr, teWidth, bottools.StringAlignRight),
			}, "|"), detail))
			continue
		}

		if def.Key == LBSoulMirrors {
			rowLines = append(rowLines, fmt.Sprintf("%s\n", strings.Join([]string{
				padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
				padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
				padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
				padField(info.soulMirrorCommonStr, soulMirrorCommonWidth, bottools.StringAlignRight),
				padField(info.soulMirrorEpicStr, soulMirrorEpicWidth, bottools.StringAlignRight),
				padField(info.soulMirrorLegendaryStr, soulMirrorLegendaryWidth, bottools.StringAlignRight),
			}, "|")))
			continue
		}

		if isTEPerShift {
			rowLines = append(rowLines, fmt.Sprintf("%s%s\n", strings.Join([]string{
				padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
				padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
				padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
				padField(info.tePerShiftTEStr, tePerShiftTEWidth, bottools.StringAlignRight),
				padField(info.tePerShiftShiftsStr, tePerShiftShiftsWidth, bottools.StringAlignRight),
			}, "|"), detail))
			continue
		}

		if isSEPerPrestige {
			rowLines = append(rowLines, fmt.Sprintf("%s%s\n", strings.Join([]string{
				padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
				padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
				padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
				padField(info.sePerPrestigeSEStr, sePerPrestigeSEWidth, bottools.StringAlignRight),
				padField(info.sePerPrestigePrestigesStr, sePerPrestigePrestigesWidth, bottools.StringAlignRight),
			}, "|"), detail))
			continue
		}

		if isCraftingXP {
			rowLines = append(rowLines, fmt.Sprintf("%s\n", strings.Join([]string{
				padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
				padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
				padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
				padField(info.craftingLevelStr, craftingLevelWidth, bottools.StringAlignRight),
			}, "|")))
			continue
		}

		rowLines = append(rowLines, fmt.Sprintf("%s%s\n", strings.Join([]string{
			padField(info.rankStr, rankWidth, bottools.StringAlignLeft),
			padField(info.nameStr, maxNameWidth, bottools.StringAlignLeft),
			padField(info.displayValStr, maxValOnlyWidth, bottools.StringAlignRight),
		}, "|"), detail))
	}

	footer := fmt.Sprintf("-# Updated: %s\n", bottools.WrapTimestamp(time.Now().Unix(), bottools.TimestampShortDateTime))
	return colHeader, rowLines, footer
}

func absFloat(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// truncateString ensures a string is at most max monospaced characters wide, adding … if needed
func truncateString(s string, max int) string {
	if runewidth.StringWidth(s) <= max {
		return s
	}
	if max <= 1 {
		return runewidth.Truncate(s, max, "")
	}
	return runewidth.Truncate(s, max, "…")
}

// FormatLBValue formats a numeric leaderboard value according to the LBDef.ValueFmt.
func FormatLBValue(fmtValue string, v float64) string {
	switch fmtValue {
	case "int":
		return fmt.Sprintf("%.0f", v)
	case "float":
		return fmt.Sprintf("%.2f", v)
	case "pct":
		return fmt.Sprintf("%.2f%%", v)
	case "ei":
		return ei.FormatEIValue(v, map[string]any{"decimals": 3, "trim": true})
	case "eb":
		return ei.FormatEIValue(v, map[string]any{"decimals": 3, "trim": true}) + "%"
	case "cxp":
		return formatIntWithCommas(int64(math.Round(v)))
	case "duration":
		d := time.Duration(v) * time.Second
		days := int(d.Hours() / 24)
		hours := int(d.Hours()) % 24
		minutes := int(d.Minutes()) % 60
		if days > 0 {
			return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
		}
		return fmt.Sprintf("%dh %dm", hours, minutes)
	default:
		return fmt.Sprintf("%g", v)
	}
}

func formatIntWithCommas(n int64) string {
	sign := ""
	if n < 0 {
		sign = "-"
		n = -n
	}

	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return sign + s
	}

	first := len(s) % 3
	if first == 0 {
		first = 3
	}

	var b strings.Builder
	b.WriteString(sign)
	b.WriteString(s[:first])
	for i := first; i < len(s); i += 3 {
		b.WriteString(",")
		b.WriteString(s[i : i+3])
	}

	return b.String()
}

// FormatLBDelta formats a numeric difference from the previous week.
func FormatLBDelta(fmtValue string, delta float64) string {
	if delta == 0 {
		return ""
	}
	sign := "+"
	if delta < 0 {
		sign = "-"
		delta = -delta
	}

	valStr := FormatLBValue(fmtValue, delta)
	return sign + valStr
}
