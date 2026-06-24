package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	ConfigAmbiguityGapThreshold = "AMBIGUITY_GAP_THRESHOLD"
)

var defaultConfig = map[string]string{
	ConfigAmbiguityGapThreshold: "0.10",
}

var configDescriptions = map[string]string{
	ConfigAmbiguityGapThreshold: "Minimum confidence gap required for a confirmed face to become a reference",
}

// ConfigStore handles runtime system configuration.
type ConfigStore struct {
	db *pgxpool.Pool
}

// NewConfigStore creates a new config store.
func NewConfigStore(db *pgxpool.Pool) *ConfigStore {
	return &ConfigStore{db: db}
}

// InitializeDefaults inserts default config values if they do not exist.
func (s *ConfigStore) InitializeDefaults(ctx context.Context) error {
	for key, value := range defaultConfig {
		_, err := s.db.Exec(ctx,
			`INSERT INTO system_config (key, value, default_value, description, updated_at)
			 VALUES ($1, $2, $3, $4, NOW())
			 ON CONFLICT (key) DO NOTHING`,
			key, value, value, configDescriptions[key],
		)
		if err != nil {
			return fmt.Errorf("failed to initialize config %s: %w", key, err)
		}
	}
	return nil
}

// Get returns a configuration value as a string.
func (s *ConfigStore) Get(ctx context.Context, key string) (string, error) {
	var value string
	err := s.db.QueryRow(ctx,
		`SELECT value FROM system_config WHERE key = $1`, key,
	).Scan(&value)
	if err != nil {
		if err == pgx.ErrNoRows {
			if v, ok := defaultConfig[key]; ok {
				return v, nil
			}
			return "", fmt.Errorf("unknown config key: %s", key)
		}
		return "", fmt.Errorf("failed to get config %s: %w", key, err)
	}
	return value, nil
}

// GetFloat returns a configuration value as a float64.
func (s *ConfigStore) GetFloat(ctx context.Context, key string) (float64, error) {
	v, err := s.Get(ctx, key)
	if err != nil {
		return 0, err
	}
	var f float64
	_, err = fmt.Sscanf(v, "%f", &f)
	if err != nil {
		return 0, fmt.Errorf("invalid float value for %s: %w", key, err)
	}
	return f, nil
}

// Set updates a configuration value.
func (s *ConfigStore) Set(ctx context.Context, key, value string) error {
	res, err := s.db.Exec(ctx,
		`UPDATE system_config SET value = $1, updated_at = NOW() WHERE key = $2`,
		value, key,
	)
	if err != nil {
		return fmt.Errorf("failed to set config %s: %w", key, err)
	}
	if res.RowsAffected() == 0 {
		return fmt.Errorf("unknown config key: %s", key)
	}
	return nil
}

// Reset restores all configuration values to their defaults.
func (s *ConfigStore) Reset(ctx context.Context) error {
	_, err := s.db.Exec(ctx,
		`UPDATE system_config SET value = default_value, updated_at = NOW()`,
	)
	if err != nil {
		return fmt.Errorf("failed to reset config: %w", err)
	}
	return nil
}

// List returns all configuration entries.
func (s *ConfigStore) List(ctx context.Context) (map[string]map[string]string, error) {
	rows, err := s.db.Query(ctx,
		`SELECT key, value, default_value, description, updated_at FROM system_config ORDER BY key`,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to list config: %w", err)
	}
	defer rows.Close()

	result := make(map[string]map[string]string)
	for rows.Next() {
		var key, value, defaultValue, description, updatedAt string
		if err := rows.Scan(&key, &value, &defaultValue, &description, &updatedAt); err != nil {
			return nil, fmt.Errorf("failed to scan config row: %w", err)
		}
		result[key] = map[string]string{
			"value":        value,
			"defaultValue": defaultValue,
			"description":  description,
			"updatedAt":    updatedAt,
		}
	}

	return result, rows.Err()
}
