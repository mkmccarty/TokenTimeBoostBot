package boost

import "testing"

func TestSlashAdminContractFinishCommand(t *testing.T) {
	cmd := SlashAdminContractFinishCommand("admin-contract-finish")
	if cmd == nil {
		t.Fatal("SlashAdminContractFinishCommand returned nil")
	}
	if cmd.Name != "admin-contract-finish" {
		t.Errorf("cmd.Name = %q, want %q", cmd.Name, "admin-contract-finish")
	}
	if cmd.Description == "" {
		t.Error("cmd.Description should not be empty")
	}
}
