package daemon

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

const (
	archivePurgeInterval  = time.Hour
	walCheckpointInterval = 10 * time.Minute
)

// SettingsReader reads the configuration values consumed by daemon work.
type SettingsReader interface {
	Bool(key string, fallback bool) bool
	String(key string, fallback string) string
}

// pollArchivedPurge checks eligibility at most once per hour per server.
func (s *Server) pollArchivedPurge(ctx context.Context, now time.Time) {
	if s.cfg.Store == nil || ctx.Err() != nil {
		return
	}

	s.mu.Lock()
	if !s.lastArchivePurge.IsZero() && now.Sub(s.lastArchivePurge) < archivePurgeInterval {
		s.mu.Unlock()
		return
	}
	s.lastArchivePurge = now
	s.mu.Unlock()

	if err := s.purgeArchived(now); err != nil {
		log.Printf("daemon: automatic archive purge: %v", err)
	}
}

// pollWALCheckpoint truncates the SQLite WAL at most once per interval so a
// long-lived daemon does not accumulate multi-gigabyte WAL files on disk.
func (s *Server) pollWALCheckpoint(ctx context.Context, now time.Time) {
	if s.cfg.Store == nil || ctx.Err() != nil {
		return
	}

	s.mu.Lock()
	if !s.lastWALCheckpoint.IsZero() && now.Sub(s.lastWALCheckpoint) < walCheckpointInterval {
		s.mu.Unlock()
		return
	}
	s.lastWALCheckpoint = now
	s.mu.Unlock()

	if err := s.checkpointWAL(ctx); err != nil {
		log.Printf("daemon: automatic WAL checkpoint: %v", err)
	}
}

func (s *Server) checkpointWAL(ctx context.Context) error {
	if s.cfg.Settings != nil {
		settings, err := s.cfg.Settings()
		if err != nil {
			return err
		}
		if settings != nil && !settings.Bool("records.autoCheckpointWAL", true) {
			return nil
		}
	}
	_, _, _, err := s.cfg.Store.CheckpointWAL(ctx)
	return err
}

func (s *Server) purgeArchived(now time.Time) error {
	age := data.DefaultArchivedPurgeAge
	skipStarred := true
	if s.cfg.Settings != nil {
		settings, err := s.cfg.Settings()
		if err != nil {
			return err
		}
		if settings != nil {
			if !settings.Bool("records.autoPurgeArchived", true) {
				return nil
			}
			skipStarred = settings.Bool("records.purgeSkipStarred", true)
			raw := strings.TrimSpace(settings.String("records.purgeArchivedAfter", age.String()))
			age, err = time.ParseDuration(raw)
			if err != nil {
				return fmt.Errorf("records.purgeArchivedAfter: %w", err)
			}
		}
	}
	_, err := s.cfg.Store.PurgeArchivedPurgeable(age, now, data.PurgeOptions{SkipStarred: skipStarred}, core.Actor{Kind: "system", ID: "daemon"})
	return err
}
