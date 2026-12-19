package farmerstate

import (
	"database/sql"
	"encoding/base64"
	"os"
	"slices"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/config"
)

func TestMain(m *testing.M) {
	db, _ := sql.Open("sqlite", ":memory:")
	_, _ = db.ExecContext(ctx, ddl)
	queries = New(db)
	farmerstate = make(map[string]*Farmer)
	os.Exit(m.Run())
}

func TestSetEggIncName(t *testing.T) {
	SetEggIncName("TestUser", "TestEggIncName")

	if GetEggIncName("TestUser") != farmerstate["TestUser"].EggIncName {
		t.Errorf("SetEggIncName() = %v, want %v", GetEggIncName("TestUser"), farmerstate["TestUser"].EggIncName)
	}
}

func TestGetEggIncName(t *testing.T) {
	SetEggIncName("TestUser", "TestEggIncName")

	if GetEggIncName("TestUser") != farmerstate["TestUser"].EggIncName {
		t.Errorf("GetEggIncName() = %v, want %v", GetEggIncName("TestUser"), farmerstate["TestUser"].EggIncName)
	}
}

func TestSetTokens(t *testing.T) {
	SetTokens("TestUser", 5)

	if GetTokens("TestUser") != farmerstate["TestUser"].Tokens {
		t.Errorf("SetTokens() = %v, want %v", GetTokens("TestUser"), farmerstate["TestUser"].Tokens)
	}
}

func TestGetPing(t *testing.T) {
	SetPing("TestUser", true)

	if GetPing("TestUser") != farmerstate["TestUser"].Ping {
		t.Errorf("SetTokens() = %v, want %v", GetPing("TestUser"), farmerstate["TestUser"].Ping)
	}

}

func TestGetEiIgnsByMiscString(t *testing.T) {
	SetMiscSettingString("user1", "guildID", "guild-123")
	SetMiscSettingString("user1", "ei_ign", "FarmerAlpha")
	SetMiscSettingString("user2", "guildID", "guild-123")
	SetMiscSettingString("user2", "ei_ign", "FarmerBeta")
	SetMiscSettingString("user3", "guildID", "guild-999")
	SetMiscSettingString("user3", "ei_ign", "FarmerGamma")

	got := GetEiIgnsByMiscString("guildID", "guild-123")

	if len(got) != 2 {
		t.Fatalf("GetEiIgnsByMiscString() returned %d results, want 2: %v", len(got), got)
	}
	for _, alias := range []string{"FarmerAlpha", "FarmerBeta"} {
		if !slices.Contains(got, alias) {
			t.Errorf("GetEiIgnsByMiscString() missing %q in %v", alias, got)
		}
	}
}

func TestGuildMembership(t *testing.T) {
	SetMiscSettingString("gm_user1", "ei_ign", "GuildFarmerA")
	SetMiscSettingString("gm_user2", "ei_ign", "GuildFarmerB")
	SetMiscSettingString("gm_user3", "ei_ign", "GuildFarmerC")

	// Add memberships
	if !AddGuildMembership("gm_user1", "g-abc") {
		t.Error("AddGuildMembership: expected true on first add")
	}
	AddGuildMembership("gm_user2", "g-abc")
	AddGuildMembership("gm_user3", "g-xyz")

	// Duplicate should return false
	if AddGuildMembership("gm_user1", "g-abc") {
		t.Error("AddGuildMembership: expected false on duplicate")
	}

	// GetGuildMembers
	members := GetGuildMembers("g-abc")
	if len(members) != 2 {
		t.Fatalf("GetGuildMembers() = %v, want 2 members", members)
	}

	// GetUserGuilds — user1 in g-abc, add them to a second guild
	AddGuildMembership("gm_user1", "g-xyz")
	guilds := GetUserGuilds("gm_user1")
	if len(guilds) != 2 {
		t.Fatalf("GetUserGuilds() = %v, want 2 guilds", guilds)
	}

	// GetEiIgnsByGuild
	aliases := GetEiIgnsByGuild("g-abc")
	if len(aliases) != 2 {
		t.Fatalf("GetEiIgnsByGuild() = %v, want 2 aliases", aliases)
	}
	for _, alias := range []string{"GuildFarmerA", "GuildFarmerB"} {
		if !slices.Contains(aliases, alias) {
			t.Errorf("GetEiIgnsByGuild() missing %q in %v", alias, aliases)
		}
	}

	// RemoveGuildMembership
	RemoveGuildMembership("gm_user1", "g-abc")
	members = GetGuildMembers("g-abc")
	if len(members) != 1 || members[0] != "gm_user2" {
		t.Errorf("after remove, GetGuildMembers() = %v, want [gm_user2]", members)
	}
}

func TestGetDiscordUserIDFromEiIgnExactDoesNotCollapseAlt(t *testing.T) {
	SetMiscSettingString("main-user", "ei_ign", "MainFarmer")
	SetMiscSettingString("alt-user", "ei_ign", "AltFarmer")
	SetMiscSettingString("alt-user", "AltController", "main-user")

	gotExact, err := GetDiscordUserIDFromEiIgnExact("AltFarmer")
	if err != nil {
		t.Fatalf("GetDiscordUserIDFromEiIgnExact() returned error: %v", err)
	}
	if gotExact != "alt-user" {
		t.Fatalf("GetDiscordUserIDFromEiIgnExact() = %q, want %q", gotExact, "alt-user")
	}

	gotCollapsed, err := GetDiscordUserIDFromEiIgn("AltFarmer")
	if err != nil {
		t.Fatalf("GetDiscordUserIDFromEiIgn() returned error: %v", err)
	}
	if gotCollapsed != "main-user" {
		t.Fatalf("GetDiscordUserIDFromEiIgn() = %q, want %q", gotCollapsed, "main-user")
	}
}

func TestDeleteFarmerAndGetFullUserData(t *testing.T) {
	userID := "test-privacy-user"

	// Setup initial data
	SetEggIncName(userID, "PrivacyFarmer")
	AddGuildMembership(userID, "guild-x")

	_ = queries.InsertWatch(ctx, InsertWatchParams{
		UserID:    userID,
		WatchType: "contract",
		TargetID:  "test-contract",
	})

	// Get full data
	data := GetFullUserData(userID)
	if data.FarmerState.EggIncName != "PrivacyFarmer" {
		t.Errorf("expected EggIncName to be PrivacyFarmer, got %s", data.FarmerState.EggIncName)
	}
	if len(data.GuildMemberships) != 1 || data.GuildMemberships[0] != "guild-x" {
		t.Errorf("expected GuildMemberships to have guild-x, got %v", data.GuildMemberships)
	}
	if len(data.Watches) != 1 || data.Watches[0].TargetID != "test-contract" {
		t.Errorf("expected Watches to have test-contract, got %v", data.Watches)
	}

	// Delete user
	DeleteFarmer(userID)

	// Verify they are deleted
	dataAfter := GetFullUserData(userID)
	if dataAfter.FarmerState.EggIncName != "" {
		t.Errorf("expected empty EggIncName after deletion, got %s", dataAfter.FarmerState.EggIncName)
	}
	if len(dataAfter.GuildMemberships) != 0 {
		t.Errorf("expected no guild memberships after deletion, got %v", dataAfter.GuildMemberships)
	}
	if len(dataAfter.Watches) != 0 {
		t.Errorf("expected no watches after deletion, got %v", dataAfter.Watches)
	}
}

func TestReencryptFarmerEIDs(t *testing.T) {
	key1, err := config.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key1: %v", err)
	}
	key2, err := config.GenerateKey()
	if err != nil {
		t.Fatalf("failed to generate key2: %v", err)
	}

	key1B64 := base64.StdEncoding.EncodeToString(key1)
	key2B64 := base64.StdEncoding.EncodeToString(key2)

	plainEID1 := "EI1234567890123456"
	plainEID2 := "EI9876543210987654"

	enc1, err := config.EncryptAndCombine(key1, []byte(plainEID1))
	if err != nil {
		t.Fatalf("failed to encrypt eid1: %v", err)
	}
	enc2, err := config.EncryptAndCombine(key1, []byte(plainEID2))
	if err != nil {
		t.Fatalf("failed to encrypt eid2: %v", err)
	}

	SetMiscSettingString("reenc-user-1", "encrypted_ei_id", base64.StdEncoding.EncodeToString(enc1))
	SetMiscSettingString("reenc-user-2", "encrypted_ei_id", base64.StdEncoding.EncodeToString(enc2))

	migrated, total, err := ReencryptFarmerEIDs(key1B64, key2B64)
	if err != nil {
		t.Fatalf("ReencryptFarmerEIDs failed: %v", err)
	}
	if migrated != 2 || total != 2 {
		t.Fatalf("ReencryptFarmerEIDs returned migrated=%d, total=%d; want 2, 2", migrated, total)
	}

	// Verify decryption with new key
	newEnc1B64 := GetMiscSettingString("reenc-user-1", "encrypted_ei_id")
	newEnc1Bytes, err := base64.StdEncoding.DecodeString(newEnc1B64)
	if err != nil {
		t.Fatalf("failed to decode newEnc1: %v", err)
	}
	decrypted1, err := config.DecryptCombined(key2, newEnc1Bytes)
	if err != nil {
		t.Fatalf("failed to decrypt with new key: %v", err)
	}
	if string(decrypted1) != plainEID1 {
		t.Errorf("decrypted EID1 = %q, want %q", string(decrypted1), plainEID1)
	}

	newEnc2B64 := GetMiscSettingString("reenc-user-2", "encrypted_ei_id")
	newEnc2Bytes, err := base64.StdEncoding.DecodeString(newEnc2B64)
	if err != nil {
		t.Fatalf("failed to decode newEnc2: %v", err)
	}
	decrypted2, err := config.DecryptCombined(key2, newEnc2Bytes)
	if err != nil {
		t.Fatalf("failed to decrypt with new key: %v", err)
	}
	if string(decrypted2) != plainEID2 {
		t.Errorf("decrypted EID2 = %q, want %q", string(decrypted2), plainEID2)
	}
}

func TestSetUltraAndClearUltra(t *testing.T) {
	userID := "test-ultra-toggle-user"

	// Initially false
	ClearUltra(userID)
	if IsUltra(userID) {
		t.Errorf("expected IsUltra to be false initially")
	}

	// Set ultra to true
	SetUltra(userID, true)
	if !IsUltra(userID) {
		t.Errorf("expected IsUltra to be true after SetUltra(userID, true)")
	}

	// Set ultra to false
	SetUltra(userID, false)
	if IsUltra(userID) {
		t.Errorf("expected IsUltra to be false after SetUltra(userID, false)")
	}

	// Default SetUltra (no bool arg) should set to true
	SetUltra(userID)
	if !IsUltra(userID) {
		t.Errorf("expected IsUltra to be true after SetUltra(userID)")
	}

	// ClearUltra should set to false
	ClearUltra(userID)
	if IsUltra(userID) {
		t.Errorf("expected IsUltra to be false after ClearUltra(userID)")
	}

	// Empty userID should safely return false and no-op
	if IsUltra("") {
		t.Errorf("expected IsUltra(\"\") to be false")
	}
	SetUltra("")
	ClearUltra("")
}

func TestSetPermitLevelAndGetPermitLevel(t *testing.T) {
	userID := "userA-permit-test"

	// Default when unset should be Pro (1)
	if GetPermitLevel(userID) != 1 || !HasProPermit(userID) {
		t.Errorf("expected default permit level to be 1, got %d", GetPermitLevel(userID))
	}

	// Set standard permit (0)
	SetPermitLevel(userID, 0)
	if GetPermitLevel(userID) != 0 || HasProPermit(userID) {
		t.Errorf("expected permit level 0, got %d", GetPermitLevel(userID))
	}

	// Set pro permit (1)
	SetPermitLevel(userID, 1)
	if GetPermitLevel(userID) != 1 || !HasProPermit(userID) {
		t.Errorf("expected permit level 1, got %d", GetPermitLevel(userID))
	}

	// Out of bounds / invalid fallback to 1
	SetMiscSettingString(userID, "permit_level", "-1")
	if GetPermitLevel(userID) != 1 {
		t.Errorf("expected invalid negative permit level to fallback to 1, got %d", GetPermitLevel(userID))
	}

	SetMiscSettingString(userID, "permit_level", "99")
	if GetPermitLevel(userID) != 1 {
		t.Errorf("expected out-of-bounds permit level to fallback to 1, got %d", GetPermitLevel(userID))
	}
}

func TestSetOrderHelperAndGetOrderHelper(t *testing.T) {
	userID := "userA-order-helper-test"

	// Default should be false
	if GetOrderHelper(userID) {
		t.Errorf("expected default GetOrderHelper to be false")
	}

	// Set to true
	SetOrderHelper(userID, true)
	if !GetOrderHelper(userID) {
		t.Errorf("expected GetOrderHelper to be true after SetOrderHelper(true)")
	}

	// Set to false (removes the setting)
	SetOrderHelper(userID, false)
	if GetOrderHelper(userID) {
		t.Errorf("expected GetOrderHelper to be false after SetOrderHelper(false)")
	}

	// Ensure key is actually deleted from MiscSettingsFlag
	f := getFarmer(userID)
	if _, exists := f.MiscSettingsFlag["OrderHelper"]; exists {
		t.Errorf("expected OrderHelper key to be removed from MiscSettingsFlag map")
	}
}

func TestSetOrderRoleAndGetOrderRole(t *testing.T) {
	userID := "userA-order-role-test"

	if got := GetOrderRole(userID); got != "" {
		t.Errorf("expected default GetOrderRole to be empty, got %q", got)
	}

	SetOrderRole(userID, "SiaB")
	if got := GetOrderRole(userID); got != "SiaB" {
		t.Errorf("expected GetOrderRole to be SiaB, got %q", got)
	}
	if GetOrderHelper(userID) {
		t.Errorf("expected GetOrderHelper to be false when role is SiaB")
	}

	SetOrderRole(userID, "Helper")
	if got := GetOrderRole(userID); got != "Helper" {
		t.Errorf("expected GetOrderRole to be Helper, got %q", got)
	}
	if !GetOrderHelper(userID) {
		t.Errorf("expected GetOrderHelper to be true when role is Helper")
	}

	SetOrderRole(userID, "Quant")
	if got := GetOrderRole(userID); got != "Quant" {
		t.Errorf("expected GetOrderRole to be Quant, got %q", got)
	}
	if GetOrderHelper(userID) {
		t.Errorf("expected GetOrderHelper to be false when role is Quant")
	}

	SetOrderRole(userID, "Main")
	if got := GetOrderRole(userID); got != "" {
		t.Errorf("expected GetOrderRole to be empty after setting Main, got %q", got)
	}
	if GetOrderHelper(userID) {
		t.Errorf("expected GetOrderHelper to be false after setting Main")
	}
}
