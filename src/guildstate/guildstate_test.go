package guildstate

import (
	"database/sql"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	db, _ := sql.Open("sqlite", ":memory:")
	_, _ = db.ExecContext(ctx, ddl)
	queries = New(db)
	guildstate = make(map[string]*GuildState)
	os.Exit(m.Run())
}

func TestSetAndGetGuildSettingString(t *testing.T) {
	SetGuildSettingString("guild-1", "admin_logs_channel", "123456789")

	got := GetGuildSettingString("guild-1", "admin_logs_channel")
	if got != "123456789" {
		t.Errorf("GetGuildSettingString() = %q, want %q", got, "123456789")
	}
}

func TestGetGuildSettingStringMissing(t *testing.T) {
	got := GetGuildSettingString("guild-missing", "no_such_key")
	if got != "" {
		t.Errorf("GetGuildSettingString() on missing key = %q, want empty string", got)
	}
}

func TestSetAndGetGuildSettingFlag(t *testing.T) {
	SetGuildSettingFlag("guild-2", "active-contracts-show-completed", true)

	if !GetGuildSettingFlag("guild-2", "active-contracts-show-completed") {
		t.Error("GetGuildSettingFlag() = false, want true")
	}

	SetGuildSettingFlag("guild-2", "active-contracts-show-completed", false)
	if GetGuildSettingFlag("guild-2", "active-contracts-show-completed") {
		t.Error("GetGuildSettingFlag() = true after setting false, want false")
	}
}

func TestCoordinatorAddAndCheck(t *testing.T) {
	if err := AddGuildCoordinator("guild-3", "user-a", "admin-1"); err != nil {
		t.Fatalf("AddGuildCoordinator() error: %v", err)
	}

	if !IsGuildCoordinator("guild-3", "user-a") {
		t.Error("IsGuildCoordinator() = false after add, want true")
	}
}

func TestCoordinatorNotPresent(t *testing.T) {
	if IsGuildCoordinator("guild-3", "user-nobody") {
		t.Error("IsGuildCoordinator() = true for unknown user, want false")
	}
}

func TestCoordinatorRemove(t *testing.T) {
	_ = AddGuildCoordinator("guild-4", "user-b", "admin-1")

	if err := RemoveGuildCoordinator("guild-4", "user-b"); err != nil {
		t.Fatalf("RemoveGuildCoordinator() error: %v", err)
	}

	if IsGuildCoordinator("guild-4", "user-b") {
		t.Error("IsGuildCoordinator() = true after remove, want false")
	}
}

func TestCoordinatorList(t *testing.T) {
	_ = AddGuildCoordinator("guild-5", "user-c", "admin-1")
	_ = AddGuildCoordinator("guild-5", "user-d", "admin-1")

	coords, err := GetCoordinatorList("guild-5")
	if err != nil {
		t.Fatalf("GetCoordinatorList() error: %v", err)
	}

	if len(coords) != 2 {
		t.Fatalf("GetCoordinatorList() returned %d, want 2", len(coords))
	}
}

func TestCoordinatorListEmpty(t *testing.T) {
	coords, err := GetCoordinatorList("guild-empty")
	if err != nil {
		t.Fatalf("GetCoordinatorList() error: %v", err)
	}

	if len(coords) != 0 {
		t.Errorf("GetCoordinatorList() returned %d, want 0", len(coords))
	}
}

func TestCoordinatorDuplicateInsert(t *testing.T) {
	_ = AddGuildCoordinator("guild-6", "user-e", "admin-1")

	if err := AddGuildCoordinator("guild-6", "user-e", "admin-2"); err == nil {
		t.Error("AddGuildCoordinator() expected error on duplicate, got nil")
	}
}

func TestServerWatchCRUD(t *testing.T) {
	guildID := "guild-sw-1"

	if err := UpsertServerWatch("contracts", guildID, "100", `{"include_leggy":true}`, `["c1"]`); err != nil {
		t.Fatalf("UpsertServerWatch() error: %v", err)
	}
	if err := UpsertServerWatch("events", guildID, "200", `{"include_ultra":false}`, ``); err != nil {
		t.Fatalf("UpsertServerWatch(events) error: %v", err)
	}

	got, err := GetServerWatch("contracts", guildID)
	if err != nil {
		t.Fatalf("GetServerWatch() error: %v", err)
	}
	if got.ChannelID != "100" || got.OptionsJson.String != `{"include_leggy":true}` || got.NotifiedIds.String != `["c1"]` {
		t.Fatalf("unexpected server watch row: %+v", got)
	}

	// Upserting the same type+guild replaces the existing watch (single watch per type per server).
	if err := UpsertServerWatch("contracts", guildID, "101", `{"include_leggy":false}`, `["c1"]`); err != nil {
		t.Fatalf("UpsertServerWatch(update) error: %v", err)
	}
	allForGuild, err := GetServerWatchesForGuild(guildID)
	if err != nil {
		t.Fatalf("GetServerWatchesForGuild() error: %v", err)
	}
	if len(allForGuild) != 2 {
		t.Fatalf("expected 2 watches for guild, got %d", len(allForGuild))
	}

	if err := UpdateServerWatchNotifiedIDs(`["c1","c2"]`, "contracts", guildID); err != nil {
		t.Fatalf("UpdateServerWatchNotifiedIDs() error: %v", err)
	}
	got, _ = GetServerWatch("contracts", guildID)
	if got.ChannelID != "101" || got.NotifiedIds.String != `["c1","c2"]` {
		t.Fatalf("unexpected updated server watch row: %+v", got)
	}

	if err := DeleteServerWatch("contracts", guildID); err != nil {
		t.Fatalf("DeleteServerWatch() error: %v", err)
	}
	if _, err := GetServerWatch("contracts", guildID); err == nil {
		t.Error("expected error after DeleteServerWatch, got nil")
	}

	if err := DeleteServerWatchesForGuild(guildID); err != nil {
		t.Fatalf("DeleteServerWatchesForGuild() error: %v", err)
	}
	allForGuild, _ = GetServerWatchesForGuild(guildID)
	if len(allForGuild) != 0 {
		t.Errorf("expected 0 watches after DeleteServerWatchesForGuild, got %d", len(allForGuild))
	}
}
