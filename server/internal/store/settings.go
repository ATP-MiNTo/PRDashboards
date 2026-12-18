package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Settings are the global settings. Defaults apply to keys that were never written.
type Settings struct {
	GitHubSec              int
	JiraSec                int
	Theme                  string
	DefaultMethod          string
	DeleteBranchAfterMerge bool
	// MultiPrTickets is when a ticket shared by several pull requests moves for the rules in mode
	// "default": "all" (the last PR meets the rule) or "any" (the first one does).
	MultiPrTickets string
	JiraSiteID     *string
	// ExcludedStatuses are the Jira statuses whose tickets no sync rule moves.
	ExcludedStatuses []string
}

// DefaultSettings returns the settings of a fresh install.
func DefaultSettings() Settings {
	return Settings{GitHubSec: 60, JiraSec: 300, Theme: "auto", DefaultMethod: "squash", MultiPrTickets: "all", ExcludedStatuses: []string{"Done"}}
}

const (
	keyGitHubSec     = "polling.githubSec"
	keyJiraSec       = "polling.jiraSec"
	keyTheme         = "theme"
	keyDefaultMethod = "defaultMethodForNewRepos"
	keyDeleteBranch  = "deleteBranchAfterMerge"
	keyMultiPr       = "multiPrTickets"
	keyJiraSite      = "jiraSiteId"
	keyExcluded      = "excludedStatuses"
)

// GetSettings reads every settings row in one query.
func (s *Store) GetSettings(ctx context.Context) (Settings, error) {
	out := DefaultSettings()
	rows, err := s.r.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		var dst any
		switch k {
		case keyGitHubSec:
			dst = &out.GitHubSec
		case keyJiraSec:
			dst = &out.JiraSec
		case keyTheme:
			dst = &out.Theme
		case keyDefaultMethod:
			dst = &out.DefaultMethod
		case keyDeleteBranch:
			dst = &out.DeleteBranchAfterMerge
		case keyMultiPr:
			dst = &out.MultiPrTickets
		case keyJiraSite:
			dst = &out.JiraSiteID
		case keyExcluded:
			out.ExcludedStatuses = nil
			dst = &out.ExcludedStatuses
		default:
			continue
		}
		if err := json.Unmarshal([]byte(v), dst); err != nil {
			return out, fmt.Errorf("setting %s: %w", k, err)
		}
	}
	return out, rows.Err()
}

// PutSettings replaces every setting in one transaction.
func (s *Store) PutSettings(ctx context.Context, v Settings) error {
	pairs := []struct {
		key string
		val any
	}{
		{keyGitHubSec, v.GitHubSec},
		{keyJiraSec, v.JiraSec},
		{keyTheme, v.Theme},
		{keyDefaultMethod, v.DefaultMethod},
		{keyDeleteBranch, v.DeleteBranchAfterMerge},
		{keyMultiPr, v.MultiPrTickets},
		{keyJiraSite, v.JiraSiteID},
		{keyExcluded, v.ExcludedStatuses},
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		stmt, err := tx.PrepareContext(ctx,
			`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`)
		if err != nil {
			return err
		}
		defer func() { _ = stmt.Close() }()
		for _, p := range pairs {
			b, err := json.Marshal(p.val)
			if err != nil {
				return err
			}
			if _, err := stmt.ExecContext(ctx, p.key, string(b)); err != nil {
				return err
			}
		}
		return nil
	})
}

const keyNotificationRoutes = "notifications.routes"

// NotificationRoutes returns the stored HomeBase notification routes as JSON, or nil when never saved.
func (s *Store) NotificationRoutes(ctx context.Context) ([]byte, error) {
	var v string
	err := s.r.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, keyNotificationRoutes).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return []byte(v), err
}

// SaveNotificationRoutes stores the routes JSON under its own key, apart from Settings.
func (s *Store) SaveNotificationRoutes(ctx context.Context, raw []byte) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
			keyNotificationRoutes, string(raw))
		return err
	})
}

const keyUpdatePausedVersion = "update.paused_at_version"

// UpdatePausedVersion returns the app version at which the automatic update checks were paused, or
// "" when they are not paused.
func (s *Store) UpdatePausedVersion(ctx context.Context) (string, error) {
	var v string
	err := s.r.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, keyUpdatePausedVersion).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SaveUpdatePausedVersion stores the version at which the checks were paused. An empty version
// removes the key.
func (s *Store) SaveUpdatePausedVersion(ctx context.Context, version string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if version == "" {
			_, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, keyUpdatePausedVersion)
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
			keyUpdatePausedVersion, version)
		return err
	})
}
