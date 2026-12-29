package boost

import (
	"strings"
	"testing"

	"github.com/mkmccarty/TokenTimeBoostBot/src/dc"
	"github.com/mkmccarty/TokenTimeBoostBot/src/dc/dctest"
)

func TestGetSlashHelpCommand(t *testing.T) {
	cmd := GetSlashHelpCommand("help")
	if cmd == nil {
		t.Fatal("expected non-nil command")
	}
	if cmd.Name != "help" {
		t.Errorf("got command name %q, want %q", cmd.Name, "help")
	}

	var foundAttributions bool
	for _, opt := range cmd.Options {
		if boolOpt, ok := opt.(dc.BoolOption); ok && boolOpt.Name == "attributions" {
			foundAttributions = true
			if boolOpt.Required {
				t.Error("expected attributions option to be optional (Required: false)")
			}
			break
		}
	}
	if !foundAttributions {
		t.Error("expected /help to have an optional 'attributions' bool option")
	}
}

func TestGetAttributions(t *testing.T) {
	embed := GetAttributions()
	if embed == nil {
		t.Fatal("expected non-nil embed")
	}

	if embed.Title != "Boost Bot Attributions" {
		t.Errorf("got title %q, want %q", embed.Title, "Boost Bot Attributions")
	}

	allContent := embed.Title + "\n" + embed.Description
	var communityFound, toolsFound, developersFound bool

	for _, field := range embed.Fields {
		allContent += "\n" + field.Name + "\n" + field.Value

		if strings.Contains(field.Name, "Egg Inc Community") || strings.Contains(field.Value, "Egg Inc Community") {
			communityFound = true
		}
		if strings.Contains(field.Value, "carpet-wasmegg") &&
			strings.Contains(field.Value, "staabmia") &&
			strings.Contains(field.Value, "Wonky") {
			toolsFound = true
		}
		if strings.Contains(field.Value, "RAIYC") &&
			strings.Contains(field.Value, "jameswst") &&
			!strings.Contains(field.Value, "mutilis") &&
			strings.Contains(field.Value, "developers contributing to the BoostBot project") {
			developersFound = true
		}
	}

	if !communityFound {
		t.Error("expected embed to thank the Egg Inc Community")
	}
	if !toolsFound {
		t.Error("expected embed to thank carpet-wasmegg, staabmia, and Wonky within the same section")
	}
	if !developersFound {
		t.Error("expected embed to thank developers contributing to the BoostBot project")
	}
}

func TestGetHelpContext(t *testing.T) {
	hasField := func(embed *dc.Embed, name string) bool {
		for _, f := range embed.Fields {
			if f.Name == name {
				return true
			}
		}
		return false
	}

	t.Run("DM with resolvable channel hides guild-only commands", func(t *testing.T) {
		client := dctest.New()
		client.Channels["dm-chan"] = &dc.Channel{ID: "dm-chan", GuildID: ""}

		embed := GetHelp(client, "", "dm-chan", "test-user")
		if hasField(embed, "CREATE CONTRACT") {
			t.Error("expected DM help not to include CREATE CONTRACT")
		}
		if hasField(embed, "COORDINATOR COMMANDS") {
			t.Error("expected DM help not to include COORDINATOR COMMANDS")
		}
		if hasField(embed, "BOOSTER COMMANDS") {
			t.Error("expected DM help not to include BOOSTER COMMANDS")
		}
		if !hasField(embed, "GENERAL COMMANDS") {
			t.Error("expected DM help to include GENERAL COMMANDS")
		}
	})

	t.Run("DM channel with empty GuildID from lookup hides guild-only commands", func(t *testing.T) {
		client := dctest.New()
		client.Channels["dm-chan"] = &dc.Channel{ID: "dm-chan", GuildID: ""}

		embed := GetHelp(client, "test-guild", "dm-chan", "test-user")
		if hasField(embed, "CREATE CONTRACT") {
			t.Error("expected guild-less channel help not to include CREATE CONTRACT")
		}
		if !hasField(embed, "GENERAL COMMANDS") {
			t.Error("expected guild-less channel help to include GENERAL COMMANDS")
		}
	})

	t.Run("unresolvable channel hides guild-only commands", func(t *testing.T) {
		client := dctest.New()

		embed := GetHelp(client, "test-guild", "missing-chan", "test-user")
		if hasField(embed, "CREATE CONTRACT") {
			t.Error("expected unresolvable channel help not to include CREATE CONTRACT")
		}
		if !hasField(embed, "GENERAL COMMANDS") {
			t.Error("expected unresolvable channel help to include GENERAL COMMANDS")
		}
	})

	t.Run("guild channel without contract shows CREATE CONTRACT", func(t *testing.T) {
		client := dctest.New()
		client.Channels["guild-chan"] = &dc.Channel{ID: "guild-chan", GuildID: "test-guild"}

		embed := GetHelp(client, "test-guild", "guild-chan", "test-user")
		if !hasField(embed, "CREATE CONTRACT") {
			t.Error("expected guild channel help to include CREATE CONTRACT")
		}
		if !hasField(embed, "GENERAL COMMANDS") {
			t.Error("expected guild channel help to include GENERAL COMMANDS")
		}
	})
}
