package store

import (
	"context"
	"errors"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/redis/go-redis/v9"
)

const (
	cacheKeyPrefix = "link:"
	// cacheOpTimeout bounds every Redis call, so a slow or dead cache can
	// never stall a redirect for long.
	cacheOpTimeout = 200 * time.Millisecond
)

// Cached decorates a Store with a Redis cache for Resolve. Every other
// method is passed straight to the wrapped store.
//
// The cache is best effort: any Redis error falls back to the wrapped store.
type Cached struct {
	Store
	rdb      *redis.Client
	ttl      time.Duration
	requests *prometheus.CounterVec
}

// NewCached wraps inner with a Redis cache and registers the
// shortly_cache_requests_total metric on reg (nil uses a private registry).
func NewCached(inner Store, rdb *redis.Client, ttl time.Duration, reg prometheus.Registerer) *Cached {
	if reg == nil {
		reg = prometheus.NewRegistry()
	}
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "shortly_cache_requests_total",
		Help: "Redirect cache lookups by result (hit, miss or error).",
	}, []string{"result"})
	// Create every series up front so dashboards see zeros, not gaps.
	for _, result := range []string{"hit", "miss", "error"} {
		requests.WithLabelValues(result)
	}
	reg.MustRegister(requests)

	return &Cached{Store: inner, rdb: rdb, ttl: ttl, requests: requests}
}

// Resolve implements Store. It looks in Redis first and fills the cache on a
// miss. Unknown codes are not cached.
func (c *Cached) Resolve(ctx context.Context, code string) (string, error) {
	key := cacheKeyPrefix + code

	getCtx, cancel := context.WithTimeout(ctx, cacheOpTimeout)
	cached, err := c.rdb.Get(getCtx, key).Result()
	cancel()

	switch {
	case err == nil:
		c.requests.WithLabelValues("hit").Inc()
		return cached, nil
	case errors.Is(err, redis.Nil):
		c.requests.WithLabelValues("miss").Inc()
	default:
		c.requests.WithLabelValues("error").Inc()
	}

	target, err := c.Store.Resolve(ctx, code)
	if err != nil {
		return "", err
	}

	setCtx, cancel := context.WithTimeout(ctx, cacheOpTimeout)
	defer cancel()
	// Best effort: a failed write only means the next request is a miss.
	_ = c.rdb.Set(setCtx, key, target, c.ttl).Err()

	return target, nil
}
