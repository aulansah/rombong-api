package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// load runs Load with only the given environment variables set. t.Setenv
// also restores them after the test. Load reads ./.env when present; tests
// run in this package directory, where there is none.
func load(t *testing.T, env map[string]string) (*Config, error) {
	t.Helper()
	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
	for k, v := range env {
		t.Setenv(k, v)
	}
	return Load()
}

func TestDefaultsAreTheLocalSetup(t *testing.T) {
	cfg, err := load(t, nil)
	require.NoError(t, err)
	assert.Equal(t, "localhost", cfg.DB.Host)
	assert.Equal(t, "rombong", cfg.DB.Name)
	assert.Equal(t, "localhost:6379", cfg.Redis.Addr)
	assert.Equal(t, "sql", cfg.Search.Engine)
	assert.False(t, cfg.Search.Enabled())
}

func TestOnlineSetup(t *testing.T) {
	cfg, err := load(t, map[string]string{
		"DB_HOST":              "rombong-sql.database.windows.net",
		"DB_ENCRYPT":           "true",
		"DB_CREATE_IF_MISSING": "false",
		"REDIS_URL":            "rediss://default:pw@apt-gnu-1234.upstash.io:6379",
		"REDIS_KEY_PREFIX":     "dev:",
		"SEARCH_ENGINE":        "opensearch",
		"SEARCH_URL":           "https://user:pw@rombong-1234.us-east-1.bonsaisearch.net",
		"SEARCH_INDEX":         "rombong-dev",
	})
	require.NoError(t, err)
	assert.Equal(t, "elastic", cfg.Search.Engine, "opensearch is an alias")
	assert.True(t, cfg.Search.Enabled())
	assert.Equal(t, "dev:", cfg.Redis.KeyPrefix)
}

func TestInvalidSearchAndRedisSettings(t *testing.T) {
	cases := map[string]map[string]string{
		"unknown engine":       {"SEARCH_ENGINE": "solr"},
		"elastic without url":  {"SEARCH_ENGINE": "elastic"},
		"elastic with bad url": {"SEARCH_ENGINE": "elastic", "SEARCH_URL": "localhost:9200"},
		"redis url scheme":     {"REDIS_URL": "https://example.com"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load(t, env)
			assert.Error(t, err)
		})
	}
}
