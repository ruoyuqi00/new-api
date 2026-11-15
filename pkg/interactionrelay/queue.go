package interactionrelay

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
)

var ErrCapacity = errors.New("relay capacity exceeded")

type admission struct {
	mu              sync.Mutex
	globalBytes     int64
	globalActive    int
	sourceBytes     map[string]int64
	sourceActive    map[string]int
	activeBatches   map[string]bool
	activeTokens    map[string]string
	reservedBatches map[string]bool
	cfg             Config
}

func newAdmission(cfg Config) *admission {
	return &admission{sourceBytes: map[string]int64{}, sourceActive: map[string]int{}, activeBatches: map[string]bool{}, activeTokens: map[string]string{}, reservedBatches: map[string]bool{}, cfg: cfg}
}
func admissionKey(source, batch string) string { return source + "\x00" + batch }
func (q *admission) limits(source string) (int64, int) {
	limit, concurrent := q.cfg.MaxBytes, q.cfg.MaxConcurrent
	for _, s := range q.cfg.Sources {
		if s.ID == source {
			if s.MaxBytes > 0 {
				limit = s.MaxBytes
			}
			if s.MaxConcurrent > 0 {
				concurrent = s.MaxConcurrent
			}
			break
		}
	}
	return limit, concurrent
}
func (q *admission) reserve(source, batch string, size int64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	limit, _ := q.limits(source)
	key := admissionKey(source, batch)
	if q.reservedBatches[key] {
		return nil
	}
	if size <= 0 || q.globalBytes+size > q.cfg.MaxBytes || q.sourceBytes[source]+size > limit {
		return ErrCapacity
	}
	q.globalBytes += size
	q.sourceBytes[source] += size
	q.reservedBatches[key] = true
	return nil
}
func (q *admission) claim(source, batch string, size int64) (string, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	limit, concurrent := q.limits(source)
	key := admissionKey(source, batch)
	if q.activeBatches[key] || q.globalActive >= q.cfg.MaxConcurrent || q.sourceActive[source] >= concurrent {
		return "", ErrCapacity
	}
	if !q.reservedBatches[key] && (q.globalBytes+size > q.cfg.MaxBytes || q.sourceBytes[source]+size > limit) {
		return "", ErrCapacity
	}
	if !q.reservedBatches[key] {
		q.globalBytes += size
		q.sourceBytes[source] += size
		q.reservedBatches[key] = true
	}
	q.globalActive++
	q.sourceActive[source]++
	q.activeBatches[key] = true
	tokenBytes := make([]byte, 16)
	if _, err := rand.Read(tokenBytes); err != nil {
		q.globalActive--
		q.sourceActive[source]--
		delete(q.activeBatches, key)
		return "", err
	}
	token := hex.EncodeToString(tokenBytes)
	q.activeTokens[key] = token
	return token, nil
}
func (q *admission) release(source, batch string, size int64, token string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	key := admissionKey(source, batch)
	if token != "" && q.activeTokens[key] != token {
		return
	}
	q.globalBytes -= size
	q.sourceBytes[source] -= size
	q.globalActive--
	q.sourceActive[source]--
	delete(q.activeBatches, key)
	delete(q.activeTokens, key)
	delete(q.reservedBatches, key)
	if q.globalBytes < 0 {
		q.globalBytes = 0
	}
	if q.sourceBytes[source] < 0 {
		q.sourceBytes[source] = 0
	}
	if q.globalActive < 0 {
		q.globalActive = 0
	}
	if q.sourceActive[source] < 0 {
		q.sourceActive[source] = 0
	}
}
func (q *admission) complete(source, batch, token string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.activeTokens[admissionKey(source, batch)] != token {
		return
	}
	q.globalActive--
	q.sourceActive[source]--
	delete(q.activeBatches, admissionKey(source, batch))
	delete(q.activeTokens, admissionKey(source, batch))
	if q.globalActive < 0 {
		q.globalActive = 0
	}
	if q.sourceActive[source] < 0 {
		q.sourceActive[source] = 0
	}
}

func (q *admission) reserveReady(source, batch string, size int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.globalBytes += size
	q.sourceBytes[source] += size
	q.reservedBatches[admissionKey(source, batch)] = true
}
