package boost

import (
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
)

func TestHandleTeamworkPage_CloseClearsCacheAndResponds(t *testing.T) {
	uuidStr := "test-teamwork-close-uuid"
	teamworkCacheMap[uuidStr] = teamworkCache{
		uuidStr:      uuidStr,
		page:         1,
		previousPage: 0,
		pages:        2,
		names:        []string{"PlayerA", "PlayerB"},
	}

	event := dctest.ComponentButtonEvent("fd_teamwork#" + uuidStr + "#close")
	HandleTeamworkPage(event)

	if _, stillExists := teamworkCacheMap[uuidStr]; stillExists {
		t.Errorf("expected teamwork cache entry %q to be deleted on close", uuidStr)
	}
	if event.LastResponse == nil {
		t.Fatalf("expected Close button to send a message update response, got nil")
	}
}
