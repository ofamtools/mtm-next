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

const archivePurgeInterval = time.Hour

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
