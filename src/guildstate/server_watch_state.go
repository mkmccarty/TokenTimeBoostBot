package guildstate

import (
	"context"
	"database/sql"
	"log"
)

// UpsertServerWatch inserts or updates a server watch configuration.
func UpsertServerWatch(watchType, guildID, channelID, optionsJSON, notifiedIDsJSON string) error {
	if queries == nil {
		sqliteInit()
	}
	return queries.UpsertServerWatch(context.Background(), UpsertServerWatchParams{
		WatchType:   watchType,
		GuildID:     guildID,
		ChannelID:   channelID,
		OptionsJson: sql.NullString{String: optionsJSON, Valid: optionsJSON != ""},
		NotifiedIds: sql.NullString{String: notifiedIDsJSON, Valid: notifiedIDsJSON != ""},
	})
}

// GetServerWatch retrieves a single server watch configuration.
func GetServerWatch(watchType, guildID string) (ServerWatch, error) {
	if queries == nil {
		sqliteInit()
	}
	return queries.GetServerWatch(context.Background(), GetServerWatchParams{
		WatchType: watchType,
		GuildID:   guildID,
	})
}

// GetServerWatchesForGuild returns all server watches configured for a guild.
func GetServerWatchesForGuild(guildID string) ([]ServerWatch, error) {
	if queries == nil {
		sqliteInit()
	}
	return queries.GetServerWatchesForGuild(context.Background(), guildID)
}

// GetAllServerWatches returns every configured server watch across all guilds.
func GetAllServerWatches() ([]ServerWatch, error) {
	if queries == nil {
		sqliteInit()
	}
	return queries.GetAllServerWatches(context.Background())
}

// UpdateServerWatchNotifiedIDs persists the notified IDs list for a server watch.
func UpdateServerWatchNotifiedIDs(notifiedIDsJSON, watchType, guildID string) error {
	if queries == nil {
		sqliteInit()
	}
	return queries.UpdateServerWatchNotifiedIDs(context.Background(), UpdateServerWatchNotifiedIDsParams{
		NotifiedIds: sql.NullString{String: notifiedIDsJSON, Valid: notifiedIDsJSON != ""},
		WatchType:   watchType,
		GuildID:     guildID,
	})
}

// DeleteServerWatch removes a specific server watch for a guild.
func DeleteServerWatch(watchType, guildID string) error {
	if queries == nil {
		sqliteInit()
	}
	if err := queries.DeleteServerWatch(context.Background(), DeleteServerWatchParams{
		WatchType: watchType,
		GuildID:   guildID,
	}); err != nil {
		log.Printf("guildstate: DeleteServerWatch %s/%s: %v", watchType, guildID, err)
		return err
	}
	return nil
}

// DeleteServerWatchesForGuild removes all server watches for a guild.
func DeleteServerWatchesForGuild(guildID string) error {
	if queries == nil {
		sqliteInit()
	}
	if err := queries.DeleteServerWatchesForGuild(context.Background(), guildID); err != nil {
		log.Printf("guildstate: DeleteServerWatchesForGuild %s: %v", guildID, err)
		return err
	}
	return nil
}
