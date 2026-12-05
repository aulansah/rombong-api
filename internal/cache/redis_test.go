package cache

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/aulansah/rombong-api/internal/config"
)

func TestKeyPrefixSeparatesEnvironments(t *testing.T) {
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	dev := NewRedisFromClient(client).WithPrefix("dev:")
	prod := NewRedisFromClient(client).WithPrefix("prod:")
	ctx := context.Background()

	require.NoError(t, dev.Set(ctx, "product:1", "kopi", time.Minute))
	assert.True(t, mr.Exists("dev:product:1"))

	var got string
	found, err := prod.Get(ctx, "product:1", &got)
	require.NoError(t, err)
	assert.False(t, found, "prod must not see dev keys")

	_, err = dev.IncrWithTTL(ctx, "rate:1.2.3.4", time.Minute)
	require.NoError(t, err)
	assert.True(t, mr.Exists("dev:rate:1.2.3.4"))
	assert.Greater(t, mr.TTL("dev:rate:1.2.3.4"), time.Duration(0))

	require.NoError(t, dev.Delete(ctx, "product:1"))
	assert.False(t, mr.Exists("dev:product:1"))
}

func TestNewRedisFromURL(t *testing.T) {
	mr := miniredis.RunT(t)
	r, err := NewRedis(config.RedisConfig{URL: "redis://" + mr.Addr() + "/0", KeyPrefix: "dev:"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close() })

	require.NoError(t, r.Ping(context.Background()))
	require.NoError(t, r.Set(context.Background(), "k", 1, time.Minute))
	assert.True(t, mr.Exists("dev:k"))

	_, err = NewRedis(config.RedisConfig{URL: "http://wrong"})
	assert.Error(t, err)
}

func TestRedissURLEnablesTLS(t *testing.T) {
	r, err := NewRedis(config.RedisConfig{URL: "rediss://default:secret@example.upstash.io:6379"})
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close() })
	assert.NotNil(t, r.client.Options().TLSConfig, "rediss:// must use TLS")
}
