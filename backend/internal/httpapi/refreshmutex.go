package httpapi

import (
	"crypto/sha256"
	"sync"
)

// shardedMutex is a keyed lock with a fixed number of shards: the same key
// always takes the same mutex, unrelated keys almost never contend.
//
// Ported from lernja-gateway/internal/restauth (refreshRotationLocks): POST
// /auth/refresh takes the lock of its session, so the refreshes of one session
// (two tabs, a reconnect next to a scheduled refresh) run one after the other.
// The session engine is correct without it (it locks the session's row and
// derives the same token for both, internal/core/auth); the lock keeps a burst
// of refreshes of one session from holding one database connection each while
// they queue on that row. It is per process, like the installation.
type shardedMutex struct {
	shards [256]sync.Mutex
}

// lock takes the shard of key and returns its unlock.
func (s *shardedMutex) lock(key string) (unlock func()) {
	m := &s.shards[shardOf(key)]
	m.Lock()
	return m.Unlock
}

// shardOf is the shard of a key: the first byte of its SHA-256, so the keys spread evenly
// whatever they look like.
func shardOf(key string) uint8 {
	sum := sha256.Sum256([]byte(key))
	return sum[0]
}
