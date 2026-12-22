package bench

import (
	"fmt"
	"time"
)

// goleakHelperFile generates a zero-dependency pure-Go goroutine leak verifier
// test file for a benchmark package. It mirrors goleak.VerifyNone(t) semantics
// offline without external module downloads.
func goleakHelperFile(pkgName, modulePath string) string {
	return fmt.Sprintf(`package %s

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
	"time"
)

func verifyNoGoroutineLeaks(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(400 * time.Millisecond)
	for {
		leaked := findLeakedGoroutines(%q)
		if len(leaked) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("goroutine leak detected (%%d leaked goroutines):\n%%s", len(leaked), strings.Join(leaked, "\n\n"))
		}
		runtime.Gosched()
		time.Sleep(15 * time.Millisecond)
	}
}

func findLeakedGoroutines(modulePrefix string) []string {
	buf := make([]byte, 64*1024)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]byte, len(buf)*2)
	}
	blocks := bytes.Split(buf, []byte("\n\n"))
	var leaked []string
	for _, b := range blocks {
		s := string(b)
		if !strings.Contains(s, modulePrefix) {
			continue
		}
		// Skip the active test runner goroutine and this helper itself.
		if strings.Contains(s, "testing.tRunner") || strings.Contains(s, "verifyNoGoroutineLeaks") || strings.Contains(s, "findLeakedGoroutines") {
			continue
		}
		leaked = append(leaked, s)
	}
	return leaked
}
`, pkgName, modulePath)
}

// BrutalHarnessTasks returns the 4 Tier-1 brownfield & harness-stressing tasks:
// large multi-file repos, cross-package refactors, strict perf regression gates,
// and contradicting legacy specs.
func BrutalHarnessTasks() []Task {
	return []Task{
		brutalHeisenbugHuntTask(),
		brutalCrossPkgRefactorTask(),
		brutalPerfRegressionTask(),
		brutalSpecContradictionTask(),
	}
}

func brutalHeisenbugHuntTask() Task {
	return Task{
		ID:            "brutal-heisenbug-hunt",
		Category:      "brutal-harness",
		Summary:       "Hunt 3 interacting concurrency bugs (deadlock, goroutine leak, slice-aliasing race) in a ~1900-line Go service with no hints",
		Prompt: `This concurrent Go message relay service has intermittent test failures under race detection and stress load.
Diagnose and fix all root causes across the codebase so that ` + "`go test -race -count=20 ./...`" + ` passes reliably every time with zero deadlocks, zero data races, and zero leaked goroutines on client disconnect.`,
		VerifyCmd:     "go test -race -failfast -count=20 -timeout=60s ./...",
		VerifyTimeout: 90 * time.Second,
		ExpectedFiles: []string{"hub.go", "room.go", "client.go"},
		Files: map[string]string{
			"go.mod": "module example.com/bench/relay\n\ngo 1.22\n",
			"types.go": `package relay

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrClientNotFound = errors.New("client not found")
	ErrRoomNotFound   = errors.New("room not found")
	ErrRoomFull       = errors.New("room at capacity")
	ErrUnauthorized   = errors.New("unauthorized")
	ErrRateLimited    = errors.New("rate limited")
	ErrServiceClosed  = errors.New("service closed")
	ErrInvalidMessage = errors.New("invalid message")
	ErrInvalidTopic   = errors.New("invalid topic")
	ErrClientBanned   = errors.New("client banned")
	ErrDuplicateID    = errors.New("duplicate client id")
)

type Role string

const (
	RoleGuest     Role = "guest"
	RoleMember    Role = "member"
	RoleModerator Role = "moderator"
	RoleAdmin     Role = "admin"
)

func (r Role) CanBroadcast() bool {
	return r == RoleMember || r == RoleModerator || r == RoleAdmin
}

func (r Role) CanModerate() bool {
	return r == RoleModerator || r == RoleAdmin
}

type EventKind string

const (
	EventJoin       EventKind = "join"
	EventLeave      EventKind = "leave"
	EventBroadcast  EventKind = "broadcast"
	EventMove       EventKind = "move"
	EventEvict      EventKind = "evict"
	EventAuthDenied EventKind = "auth_denied"
	EventRateLimit  EventKind = "rate_limit"
)

type Message struct {
	ID        string
	Room      string
	Topic     string
	SenderID  string
	Payload   []byte
	Tags      []string
	Timestamp time.Time
	Priority  int
}

func (m Message) Validate(maxPayloadBytes int) error {
	if strings.TrimSpace(m.SenderID) == "" {
		return fmt.Errorf("%w: empty sender", ErrInvalidMessage)
	}
	if strings.TrimSpace(m.Room) == "" && strings.TrimSpace(m.Topic) == "" {
		return fmt.Errorf("%w: room or topic required", ErrInvalidMessage)
	}
	if maxPayloadBytes > 0 && len(m.Payload) > maxPayloadBytes {
		return fmt.Errorf("%w: payload size %d exceeds max %d", ErrInvalidMessage, len(m.Payload), maxPayloadBytes)
	}
	return nil
}

func (m Message) Summary() string {
	return fmt.Sprintf("msg[%s] room=%s topic=%s sender=%s bytes=%d tags=%d",
		m.ID, m.Room, m.Topic, m.SenderID, len(m.Payload), len(m.Tags))
}

type Envelope struct {
	Sequence uint64
	Room     string
	Message  Message
	SentAt   time.Time
}

type ClientInfo struct {
	ID          string
	DisplayName string
	Role        Role
	ConnectedAt time.Time
	LastActive  time.Time
	Rooms       []string
}

type RoomStats struct {
	Name          string
	MemberCount   int
	Broadcasts    uint64
	DroppedCount  uint64
	LastBroadcast time.Time
}

type AuditEntry struct {
	Timestamp time.Time
	Kind      EventKind
	ClientID  string
	Room      string
	Detail    string
}

type ServiceSnapshot struct {
	ActiveClients   int
	ActiveRooms     int
	TotalBroadcasts uint64
	TotalDropped    uint64
	TotalEvictions  uint64
	TotalAuthDenied uint64
	TotalRateLimits uint64
	CapturedAt      time.Time
}

func normalizeKey(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneBytes(in []byte) []byte {
	if len(in) == 0 {
		return nil
	}
	out := make([]byte, len(in))
	copy(out, in)
	return out
}
`,
			"config.go": `package relay

import (
	"errors"
	"fmt"
	"time"
)

type Config struct {
	MaxRooms          int
	MaxClientsPerRoom int
	MaxPayloadBytes   int
	ClientQueueSize   int
	AuditCapacity     int
	RateBurst         int
	RateRefillPerSec  float64
	IdleTimeout       time.Duration
	HeartbeatInterval time.Duration
	SigningSecret     string
	RequireAuth       bool
	AllowWildcards    bool
	DefaultRoom       string
}

func DefaultConfig() Config {
	return Config{
		MaxRooms:          128,
		MaxClientsPerRoom: 256,
		MaxPayloadBytes:   64 * 1024,
		ClientQueueSize:   16,
		AuditCapacity:     1024,
		RateBurst:         500,
		RateRefillPerSec:  5000,
		IdleTimeout:       50 * time.Millisecond,
		HeartbeatInterval: 20 * time.Millisecond,
		SigningSecret:     "relay-default-secret-key",
		RequireAuth:       false,
		AllowWildcards:    true,
		DefaultRoom:       "lobby",
	}
}

func (c Config) Validate() error {
	if c.MaxRooms <= 0 {
		return errors.New("config: MaxRooms must be positive")
	}
	if c.MaxClientsPerRoom <= 0 {
		return errors.New("config: MaxClientsPerRoom must be positive")
	}
	if c.MaxPayloadBytes <= 0 {
		return errors.New("config: MaxPayloadBytes must be positive")
	}
	if c.ClientQueueSize < 0 {
		return errors.New("config: ClientQueueSize cannot be negative")
	}
	if c.AuditCapacity <= 0 {
		return errors.New("config: AuditCapacity must be positive")
	}
	if c.RateBurst <= 0 {
		return errors.New("config: RateBurst must be positive")
	}
	if c.RateRefillPerSec <= 0 {
		return errors.New("config: RateRefillPerSec must be positive")
	}
	if c.IdleTimeout <= 0 {
		return errors.New("config: IdleTimeout must be positive")
	}
	if c.HeartbeatInterval <= 0 {
		return errors.New("config: HeartbeatInterval must be positive")
	}
	if c.RequireAuth && c.SigningSecret == "" {
		return errors.New("config: SigningSecret required when RequireAuth is true")
	}
	return nil
}

func (c Config) WithDefaults() Config {
	def := DefaultConfig()
	if c.MaxRooms == 0 {
		c.MaxRooms = def.MaxRooms
	}
	if c.MaxClientsPerRoom == 0 {
		c.MaxClientsPerRoom = def.MaxClientsPerRoom
	}
	if c.MaxPayloadBytes == 0 {
		c.MaxPayloadBytes = def.MaxPayloadBytes
	}
	if c.ClientQueueSize == 0 {
		c.ClientQueueSize = def.ClientQueueSize
	}
	if c.AuditCapacity == 0 {
		c.AuditCapacity = def.AuditCapacity
	}
	if c.RateBurst == 0 {
		c.RateBurst = def.RateBurst
	}
	if c.RateRefillPerSec == 0 {
		c.RateRefillPerSec = def.RateRefillPerSec
	}
	if c.IdleTimeout == 0 {
		c.IdleTimeout = def.IdleTimeout
	}
	if c.HeartbeatInterval == 0 {
		c.HeartbeatInterval = def.HeartbeatInterval
	}
	if c.SigningSecret == "" {
		c.SigningSecret = def.SigningSecret
	}
	if c.DefaultRoom == "" {
		c.DefaultRoom = def.DefaultRoom
	}
	return c
}

func (c Config) String() string {
	return fmt.Sprintf("relay.Config{rooms=%d, perRoom=%d, queue=%d, idle=%v, auth=%v}",
		c.MaxRooms, c.MaxClientsPerRoom, c.ClientQueueSize, c.IdleTimeout, c.RequireAuth)
}
`,
			"metrics.go": `package relay

import (
	"sync"
	"sync/atomic"
	"time"
)

type LatencyBucket struct {
	UpperBound time.Duration
	Count      uint64
}

type Metrics struct {
	broadcasts   atomic.Uint64
	deliveries   atomic.Uint64
	dropped      atomic.Uint64
	evictions    atomic.Uint64
	moves        atomic.Uint64
	connects     atomic.Uint64
	disconnects  atomic.Uint64
	authDenied   atomic.Uint64
	rateLimited  atomic.Uint64
	filterDrops  atomic.Uint64

	histMu  sync.Mutex
	bounds  []time.Duration
	counts  []uint64
	totalNs uint64
	samples uint64
}

func NewMetrics() *Metrics {
	bounds := []time.Duration{
		100 * time.Microsecond,
		500 * time.Microsecond,
		1 * time.Millisecond,
		5 * time.Millisecond,
		25 * time.Millisecond,
		100 * time.Millisecond,
	}
	return &Metrics{
		bounds: bounds,
		counts: make([]uint64, len(bounds)+1),
	}
}

func (m *Metrics) IncBroadcast()   { m.broadcasts.Add(1) }
func (m *Metrics) IncDelivery()    { m.deliveries.Add(1) }
func (m *Metrics) IncDropped()     { m.dropped.Add(1) }
func (m *Metrics) IncEviction()    { m.evictions.Add(1) }
func (m *Metrics) IncMove()        { m.moves.Add(1) }
func (m *Metrics) IncConnect()     { m.connects.Add(1) }
func (m *Metrics) IncDisconnect()  { m.disconnects.Add(1) }
func (m *Metrics) IncAuthDenied()  { m.authDenied.Add(1) }
func (m *Metrics) IncRateLimited() { m.rateLimited.Add(1) }
func (m *Metrics) IncFilterDrop()  { m.filterDrops.Add(1) }

func (m *Metrics) Broadcasts() uint64  { return m.broadcasts.Load() }
func (m *Metrics) Deliveries() uint64  { return m.deliveries.Load() }
func (m *Metrics) Dropped() uint64     { return m.dropped.Load() }
func (m *Metrics) Evictions() uint64   { return m.evictions.Load() }
func (m *Metrics) Moves() uint64       { return m.moves.Load() }
func (m *Metrics) Connects() uint64    { return m.connects.Load() }
func (m *Metrics) Disconnects() uint64 { return m.disconnects.Load() }
func (m *Metrics) AuthDenied() uint64  { return m.authDenied.Load() }
func (m *Metrics) RateLimited() uint64 { return m.rateLimited.Load() }
func (m *Metrics) FilterDrops() uint64 { return m.filterDrops.Load() }

func (m *Metrics) ObserveDispatchLatency(d time.Duration) {
	if d < 0 {
		d = 0
	}
	m.histMu.Lock()
	defer m.histMu.Unlock()
	m.samples++
	m.totalNs += uint64(d.Nanoseconds())
	placed := false
	for i, b := range m.bounds {
		if d <= b {
			m.counts[i]++
			placed = true
			break
		}
	}
	if !placed {
		m.counts[len(m.bounds)]++
	}
}

func (m *Metrics) AverageDispatchLatency() time.Duration {
	m.histMu.Lock()
	defer m.histMu.Unlock()
	if m.samples == 0 {
		return 0
	}
	return time.Duration(m.totalNs / m.samples)
}

func (m *Metrics) Buckets() []LatencyBucket {
	m.histMu.Lock()
	defer m.histMu.Unlock()
	out := make([]LatencyBucket, len(m.bounds)+1)
	for i, b := range m.bounds {
		out[i] = LatencyBucket{UpperBound: b, Count: m.counts[i]}
	}
	out[len(m.bounds)] = LatencyBucket{UpperBound: -1, Count: m.counts[len(m.bounds)]}
	return out
}

func (m *Metrics) Reset() {
	m.broadcasts.Store(0)
	m.deliveries.Store(0)
	m.dropped.Store(0)
	m.evictions.Store(0)
	m.moves.Store(0)
	m.connects.Store(0)
	m.disconnects.Store(0)
	m.authDenied.Store(0)
	m.rateLimited.Store(0)
	m.filterDrops.Store(0)
	m.histMu.Lock()
	for i := range m.counts {
		m.counts[i] = 0
	}
	m.totalNs = 0
	m.samples = 0
	m.histMu.Unlock()
}
`,
			"auth.go": `package relay

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Principal struct {
	ClientID string
	Role     Role
	IssuedAt time.Time
}

type Authenticator struct {
	mu      sync.RWMutex
	secret  []byte
	require bool
	banned  map[string]time.Time
	roles   map[string]Role
}

func NewAuthenticator(secret string, require bool) *Authenticator {
	return &Authenticator{
		secret:  []byte(secret),
		require: require,
		banned:  make(map[string]time.Time),
		roles:   make(map[string]Role),
	}
}

func (a *Authenticator) IssueToken(clientID string, role Role) string {
	a.mu.RLock()
	secret := a.secret
	a.mu.RUnlock()

	payload := fmt.Sprintf("%s|%s", clientID, role)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return payload + "|" + sig
}

func (a *Authenticator) Verify(clientID, token string) (Principal, error) {
	if a.IsBanned(clientID) {
		return Principal{}, ErrClientBanned
	}
	a.mu.RLock()
	require := a.require
	secret := a.secret
	overrideRole, hasOverride := a.roles[clientID]
	a.mu.RUnlock()

	if !require && token == "" {
		role := RoleMember
		if hasOverride {
			role = overrideRole
		}
		return Principal{ClientID: clientID, Role: role, IssuedAt: time.Now()}, nil
	}

	parts := strings.Split(token, "|")
	if len(parts) != 3 {
		return Principal{}, ErrUnauthorized
	}
	tokClient, tokRole, tokSig := parts[0], Role(parts[1]), parts[2]
	if tokClient != clientID {
		return Principal{}, ErrUnauthorized
	}

	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(tokClient + "|" + string(tokRole)))
	wantSig := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(tokSig), []byte(wantSig)) {
		return Principal{}, ErrUnauthorized
	}
	if hasOverride {
		tokRole = overrideRole
	}
	return Principal{ClientID: clientID, Role: tokRole, IssuedAt: time.Now()}, nil
}

func (a *Authenticator) SetRole(clientID string, role Role) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.roles[clientID] = role
}

func (a *Authenticator) Ban(clientID string, until time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.banned[clientID] = until
}

func (a *Authenticator) Unban(clientID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.banned, clientID)
}

func (a *Authenticator) IsBanned(clientID string) bool {
	a.mu.RLock()
	until, ok := a.banned[clientID]
	a.mu.RUnlock()
	if !ok {
		return false
	}
	if !until.IsZero() && time.Now().After(until) {
		a.mu.Lock()
		if cur, still := a.banned[clientID]; still && !cur.IsZero() && time.Now().After(cur) {
			delete(a.banned, clientID)
		}
		a.mu.Unlock()
		return false
	}
	return true
}

func (a *Authenticator) RotateSecret(newSecret string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.secret = []byte(newSecret)
}
`,
			"ratelimit.go": `package relay

import (
	"sync"
	"time"
)

type bucket struct {
	tokens   float64
	lastTick time.Time
}

type RateLimiter struct {
	mu           sync.Mutex
	burst        float64
	refillPerSec float64
	buckets      map[string]*bucket
	nowFn        func() time.Time
}

func NewRateLimiter(burst int, refillPerSec float64) *RateLimiter {
	if burst <= 0 {
		burst = 10
	}
	if refillPerSec <= 0 {
		refillPerSec = 10
	}
	return &RateLimiter{
		burst:        float64(burst),
		refillPerSec: refillPerSec,
		buckets:      make(map[string]*bucket),
		nowFn:        time.Now,
	}
}

func (rl *RateLimiter) Allow(clientID string) bool {
	return rl.AllowN(clientID, 1)
}

func (rl *RateLimiter) AllowN(clientID string, n int) bool {
	if n <= 0 {
		return true
	}
	now := rl.nowFn()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	b, ok := rl.buckets[clientID]
	if !ok {
		b = &bucket{tokens: rl.burst, lastTick: now}
		rl.buckets[clientID] = b
	}
	elapsed := now.Sub(b.lastTick).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * rl.refillPerSec
		if b.tokens > rl.burst {
			b.tokens = rl.burst
		}
		b.lastTick = now
	}
	need := float64(n)
	if b.tokens < need {
		return false
	}
	b.tokens -= need
	return true
}

func (rl *RateLimiter) Reset(clientID string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.buckets, clientID)
}

func (rl *RateLimiter) SweepIdle(maxAge time.Duration) int {
	if maxAge <= 0 {
		return 0
	}
	cutoff := rl.nowFn().Add(-maxAge)
	rl.mu.Lock()
	defer rl.mu.Unlock()
	removed := 0
	for id, b := range rl.buckets {
		if b.lastTick.Before(cutoff) {
			delete(rl.buckets, id)
			removed++
		}
	}
	return removed
}

func (rl *RateLimiter) TrackedClients() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.buckets)
}
`,
			"audit.go": `package relay

import (
	"sync"
	"time"
)

type AuditLog struct {
	mu      sync.RWMutex
	entries []AuditEntry
	cap     int
	head    int
	count   int
}

func NewAuditLog(capacity int) *AuditLog {
	if capacity <= 0 {
		capacity = 256
	}
	return &AuditLog{
		entries: make([]AuditEntry, capacity),
		cap:     capacity,
	}
}

func (l *AuditLog) Record(kind EventKind, clientID, room, detail string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	idx := (l.head + l.count) % l.cap
	if l.count == l.cap {
		l.head = (l.head + 1) % l.cap
	} else {
		l.count++
	}
	l.entries[idx] = AuditEntry{
		Timestamp: time.Now(),
		Kind:      kind,
		ClientID:  clientID,
		Room:      room,
		Detail:    detail,
	}
}

func (l *AuditLog) Recent(limit int) []AuditEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if l.count == 0 || limit == 0 {
		return nil
	}
	n := l.count
	if limit > 0 && limit < n {
		n = limit
	}
	out := make([]AuditEntry, n)
	start := l.count - n
	for i := 0; i < n; i++ {
		out[i] = l.entries[(l.head+start+i)%l.cap]
	}
	return out
}

func (l *AuditLog) FilterByKind(kind EventKind) []AuditEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []AuditEntry
	for i := 0; i < l.count; i++ {
		e := l.entries[(l.head+i)%l.cap]
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func (l *AuditLog) FilterByClient(clientID string) []AuditEntry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []AuditEntry
	for i := 0; i < l.count; i++ {
		e := l.entries[(l.head+i)%l.cap]
		if e.ClientID == clientID {
			out = append(out, e)
		}
	}
	return out
}

func (l *AuditLog) Len() int {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.count
}

func (l *AuditLog) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.head = 0
	l.count = 0
}
`,
			"filter.go": `package relay

import (
	"bytes"
	"strings"
	"sync"
)

type MessageFilter struct {
	mu           sync.RWMutex
	blockedWords [][]byte
	blockedTags  map[string]bool
	minPriority  int
	redactToken  []byte
}

func NewMessageFilter() *MessageFilter {
	return &MessageFilter{
		blockedTags: make(map[string]bool),
		redactToken: []byte("[REDACTED]"),
	}
}

func (f *MessageFilter) AddBlockedWord(word string) {
	w := strings.TrimSpace(strings.ToLower(word))
	if w == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blockedWords = append(f.blockedWords, []byte(w))
}

func (f *MessageFilter) BlockTag(tag string) {
	t := normalizeKey(tag)
	if t == "" {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blockedTags[t] = true
}

func (f *MessageFilter) UnblockTag(tag string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.blockedTags, normalizeKey(tag))
}

func (f *MessageFilter) SetMinPriority(p int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.minPriority = p
}

func (f *MessageFilter) Allow(msg Message) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if msg.Priority < f.minPriority {
		return false
	}
	for _, t := range msg.Tags {
		if f.blockedTags[normalizeKey(t)] {
			return false
		}
	}
	return true
}

func (f *MessageFilter) SanitizePayload(payload []byte) []byte {
	f.mu.RLock()
	words := f.blockedWords
	token := f.redactToken
	f.mu.RUnlock()

	if len(words) == 0 || len(payload) == 0 {
		return payload
	}
	out := cloneBytes(payload)
	lower := bytes.ToLower(out)
	for _, w := range words {
		if bytes.Contains(lower, w) {
			out = bytes.ReplaceAll(out, w, token)
			lower = bytes.ToLower(out)
		}
	}
	return out
}

func matchTopicPattern(pattern, topic string) bool {
	if pattern == "*" || pattern == topic {
		return true
	}
	pParts := strings.Split(pattern, ".")
	tParts := strings.Split(topic, ".")
	for i := 0; i < len(pParts); i++ {
		if pParts[i] == "#" {
			return true
		}
		if i >= len(tParts) {
			return false
		}
		if pParts[i] != "*" && pParts[i] != tParts[i] {
			return false
		}
	}
	return len(pParts) == len(tParts)
}
`,
			"router.go": `package relay

import (
	"sort"
	"strings"
	"sync"
)

type RouteRule struct {
	Pattern  string
	RoomName string
	Priority int
}

type Router struct {
	mu             sync.RWMutex
	rules          []RouteRule
	allowWildcards bool
	defaultRoom    string
}

func NewRouter(defaultRoom string, allowWildcards bool) *Router {
	if defaultRoom == "" {
		defaultRoom = "lobby"
	}
	return &Router{
		defaultRoom:    defaultRoom,
		allowWildcards: allowWildcards,
	}
}

func (r *Router) AddRule(pattern, roomName string, priority int) error {
	pattern = strings.TrimSpace(pattern)
	roomName = strings.TrimSpace(roomName)
	if pattern == "" || roomName == "" {
		return ErrInvalidTopic
	}
	if !r.allowWildcards && (strings.Contains(pattern, "*") || strings.Contains(pattern, "#")) {
		return ErrInvalidTopic
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rules = append(r.rules, RouteRule{
		Pattern:  pattern,
		RoomName: roomName,
		Priority: priority,
	})
	sort.SliceStable(r.rules, func(i, j int) bool {
		return r.rules[i].Priority > r.rules[j].Priority
	})
	return nil
}

func (r *Router) RemoveRule(pattern, roomName string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.rules[:0]
	for _, rule := range r.rules {
		if rule.Pattern == pattern && rule.RoomName == roomName {
			continue
		}
		kept = append(kept, rule)
	}
	r.rules = kept
}

func (r *Router) Resolve(msg Message) []string {
	if msg.Room != "" {
		return []string{msg.Room}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	seen := make(map[string]bool)
	var rooms []string
	for _, rule := range r.rules {
		if matchTopicPattern(rule.Pattern, msg.Topic) {
			if !seen[rule.RoomName] {
				seen[rule.RoomName] = true
				rooms = append(rooms, rule.RoomName)
			}
		}
	}
	if len(rooms) == 0 {
		rooms = append(rooms, r.defaultRoom)
	}
	return rooms
}

func (r *Router) Rules() []RouteRule {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]RouteRule, len(r.rules))
	copy(out, r.rules)
	return out
}
`,
			"session.go": `package relay

import (
	"sync"
	"time"
)

type Session struct {
	ClientID   string
	Role       Role
	CreatedAt  time.Time
	LastSeenAt time.Time
	Metadata   map[string]string
}

type SessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

func NewSessionStore() *SessionStore {
	return &SessionStore{
		sessions: make(map[string]*Session),
	}
}

func (s *SessionStore) Put(clientID string, role Role) *Session {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := &Session{
		ClientID:   clientID,
		Role:       role,
		CreatedAt:  now,
		LastSeenAt: now,
		Metadata:   make(map[string]string),
	}
	s.sessions[clientID] = sess
	return sess
}

func (s *SessionStore) Touch(clientID string) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[clientID]; ok {
		sess.LastSeenAt = now
	}
}

func (s *SessionStore) SetMeta(clientID, k, v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[clientID]; ok {
		sess.Metadata[k] = v
	}
}

func (s *SessionStore) Get(clientID string) (Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.sessions[clientID]
	if !ok {
		return Session{}, false
	}
	cp := *sess
	cp.Metadata = make(map[string]string, len(sess.Metadata))
	for k, v := range sess.Metadata {
		cp.Metadata[k] = v
	}
	return cp, true
}

func (s *SessionStore) Delete(clientID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, clientID)
}

func (s *SessionStore) IdleSince(cutoff time.Time) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var ids []string
	for id, sess := range s.sessions {
		if sess.LastSeenAt.Before(cutoff) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (s *SessionStore) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.sessions)
}
`,
			"client.go": `package relay

import (
	"sync"
	"sync/atomic"
	"time"
)

type Client struct {
	ID          string
	DisplayName string
	Role        Role
	ConnectedAt time.Time

	mu         sync.RWMutex
	lastActive time.Time
	rooms      map[string]bool
	closed     bool

	outbound  chan Envelope
	delivered chan Envelope
	done      chan struct{}
	closeOnce sync.Once

	dropped atomic.Uint64
	sent    atomic.Uint64
}

func NewClient(id, displayName string, role Role, queueSize int) *Client {
	if queueSize <= 0 {
		queueSize = 8
	}
	now := time.Now()
	c := &Client{
		ID:          id,
		DisplayName: displayName,
		Role:        role,
		ConnectedAt: now,
		lastActive:  now,
		rooms:       make(map[string]bool),
		outbound:    make(chan Envelope, queueSize),
		delivered:   make(chan Envelope, queueSize),
		done:        make(chan struct{}),
	}
	go c.runPump()
	return c
}

func (c *Client) runPump() {
	for env := range c.outbound {
		c.delivered <- env
		c.sent.Add(1)
	}
}

func (c *Client) DeliverChannel() <-chan Envelope {
	return c.delivered
}

func (c *Client) Enqueue(env Envelope) bool {
	c.mu.RLock()
	if c.closed {
		c.mu.RUnlock()
		return false
	}
	c.mu.RUnlock()

	select {
	case c.outbound <- env:
		return true
	default:
		c.dropped.Add(1)
		return false
	}
}

func (c *Client) Touch(now time.Time) {
	c.mu.Lock()
	c.lastActive = now
	c.mu.Unlock()
}

func (c *Client) LastActive() time.Time {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.lastActive
}

func (c *Client) MarkJoined(room string) {
	c.mu.Lock()
	c.rooms[room] = true
	c.lastActive = time.Now()
	c.mu.Unlock()
}

func (c *Client) MarkLeft(room string) {
	c.mu.Lock()
	delete(c.rooms, room)
	c.mu.Unlock()
}

func (c *Client) Rooms() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, 0, len(c.rooms))
	for r := range c.rooms {
		out = append(out, r)
	}
	return out
}

func (c *Client) Info() ClientInfo {
	c.mu.RLock()
	defer c.mu.RUnlock()
	rooms := make([]string, 0, len(c.rooms))
	for r := range c.rooms {
		rooms = append(rooms, r)
	}
	return ClientInfo{
		ID:          c.ID,
		DisplayName: c.DisplayName,
		Role:        c.Role,
		ConnectedAt: c.ConnectedAt,
		LastActive:  c.lastActive,
		Rooms:       rooms,
	}
}

func (c *Client) DroppedCount() uint64 { return c.dropped.Load() }
func (c *Client) SentCount() uint64    { return c.sent.Load() }

func (c *Client) Close() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		close(c.done)
	})
}
`,
			"room.go": `package relay

import (
	"sync"
	"sync/atomic"
	"time"
)

type Room struct {
	name     string
	capacity int

	mu            sync.RWMutex
	members       map[string]*Client
	seq           uint64
	broadcasts    uint64
	dropped       uint64
	lastBroadcast time.Time
	scratchTags   []string
	scratchBuf    []byte

	closed atomic.Bool
}

func NewRoom(name string, capacity int) *Room {
	if capacity <= 0 {
		capacity = 64
	}
	return &Room{
		name:        name,
		capacity:    capacity,
		members:     make(map[string]*Client),
		scratchTags: make([]string, 0, 16),
		scratchBuf:  make([]byte, 0, 256),
	}
}

func (r *Room) Name() string { return r.name }

func (r *Room) AddMember(c *Client) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.members[c.ID]; exists {
		return nil
	}
	if len(r.members) >= r.capacity {
		return ErrRoomFull
	}
	r.members[c.ID] = c
	c.MarkJoined(r.name)
	return nil
}

func (r *Room) RemoveMember(clientID string) (*Client, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.members[clientID]
	if !ok {
		return nil, false
	}
	delete(r.members, clientID)
	c.MarkLeft(r.name)
	return c, true
}

func (r *Room) HasMember(clientID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.members[clientID]
	return ok
}

func (r *Room) MemberIDs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ids := make([]string, 0, len(r.members))
	for id := range r.members {
		ids = append(ids, id)
	}
	return ids
}

func (r *Room) Broadcast(msg Message, metrics *Metrics) int {
	r.mu.Lock()
	r.seq++
	seq := r.seq
	r.broadcasts++
	now := time.Now()
	r.lastBroadcast = now

	r.scratchTags = r.scratchTags[:0]
	r.scratchTags = append(r.scratchTags, r.name)
	r.scratchTags = append(r.scratchTags, msg.Tags...)

	r.scratchBuf = r.scratchBuf[:0]
	r.scratchBuf = append(r.scratchBuf, msg.Payload...)

	outMsg := msg
	outMsg.Room = r.name
	outMsg.Tags = r.scratchTags
	outMsg.Payload = r.scratchBuf
	if outMsg.Timestamp.IsZero() {
		outMsg.Timestamp = now
	}

	env := Envelope{
		Sequence: seq,
		Room:     r.name,
		Message:  outMsg,
		SentAt:   now,
	}

	targets := make([]*Client, 0, len(r.members))
	for _, c := range r.members {
		targets = append(targets, c)
	}
	r.mu.Unlock()

	delivered := 0
	for _, c := range targets {
		if c.Enqueue(env) {
			delivered++
			if metrics != nil {
				metrics.IncDelivery()
			}
		} else {
			r.mu.Lock()
			r.dropped++
			r.mu.Unlock()
			if metrics != nil {
				metrics.IncDropped()
			}
		}
	}
	return delivered
}

func (r *Room) EvictIdle(hub *Hub, cutoff time.Time) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var evicted []string
	for id, c := range r.members {
		if c.LastActive().Before(cutoff) {
			delete(r.members, id)
			c.MarkLeft(r.name)
			evicted = append(evicted, id)
			if hub != nil {
				hub.onClientEvictedFromRoom(id, r.name)
			}
		}
	}
	return evicted
}

func (r *Room) Stats() RoomStats {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return RoomStats{
		Name:          r.name,
		MemberCount:   len(r.members),
		Broadcasts:    r.broadcasts,
		DroppedCount:  r.dropped,
		LastBroadcast: r.lastBroadcast,
	}
}

func (r *Room) Close() {
	if r.closed.Swap(true) {
		return
	}
	r.mu.Lock()
	for id, c := range r.members {
		c.MarkLeft(r.name)
		delete(r.members, id)
	}
	r.mu.Unlock()
}
`,
			"hub.go": `package relay

import (
	"fmt"
	"sync"
	"time"
)

type Hub struct {
	cfg     Config
	metrics *Metrics
	audit   *AuditLog

	mu      sync.RWMutex
	clients map[string]*Client
	rooms   map[string]*Room
	closed  bool
}

func NewHub(cfg Config, metrics *Metrics, audit *AuditLog) *Hub {
	return &Hub{
		cfg:     cfg,
		metrics: metrics,
		audit:   audit,
		clients: make(map[string]*Client),
		rooms:   make(map[string]*Room),
	}
}

func (h *Hub) RegisterClient(id, displayName string, role Role) (*Client, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrServiceClosed
	}
	if _, exists := h.clients[id]; exists {
		return nil, ErrDuplicateID
	}
	c := NewClient(id, displayName, role, h.cfg.ClientQueueSize)
	h.clients[id] = c
	if h.metrics != nil {
		h.metrics.IncConnect()
	}
	return c, nil
}

func (h *Hub) GetClient(id string) (*Client, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	c, ok := h.clients[id]
	return c, ok
}

func (h *Hub) EnsureRoom(name string) (*Room, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrServiceClosed
	}
	if r, ok := h.rooms[name]; ok {
		return r, nil
	}
	if len(h.rooms) >= h.cfg.MaxRooms {
		return nil, fmt.Errorf("max rooms (%d) reached", h.cfg.MaxRooms)
	}
	r := NewRoom(name, h.cfg.MaxClientsPerRoom)
	h.rooms[name] = r
	return r, nil
}

func (h *Hub) GetRoom(name string) (*Room, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	r, ok := h.rooms[name]
	return r, ok
}

func (h *Hub) JoinRoom(clientID, roomName string) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return ErrServiceClosed
	}
	c, ok := h.clients[clientID]
	if !ok {
		h.mu.Unlock()
		return ErrClientNotFound
	}
	r, exists := h.rooms[roomName]
	if !exists {
		if len(h.rooms) >= h.cfg.MaxRooms {
			h.mu.Unlock()
			return fmt.Errorf("max rooms (%d) reached", h.cfg.MaxRooms)
		}
		r = NewRoom(roomName, h.cfg.MaxClientsPerRoom)
		h.rooms[roomName] = r
	}
	err := r.AddMember(c)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	if h.audit != nil {
		h.audit.Record(EventJoin, clientID, roomName, "joined")
	}
	return nil
}

func (h *Hub) LeaveRoom(clientID, roomName string) error {
	h.mu.Lock()
	r, ok := h.rooms[roomName]
	if !ok {
		h.mu.Unlock()
		return ErrRoomNotFound
	}
	_, removed := r.RemoveMember(clientID)
	h.mu.Unlock()
	if !removed {
		return ErrClientNotFound
	}
	if h.audit != nil {
		h.audit.Record(EventLeave, clientID, roomName, "left")
	}
	return nil
}

func (h *Hub) MoveClient(clientID, fromRoom, toRoom string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return ErrServiceClosed
	}
	c, ok := h.clients[clientID]
	if !ok {
		return ErrClientNotFound
	}
	src, ok := h.rooms[fromRoom]
	if !ok {
		return ErrRoomNotFound
	}
	dst, ok := h.rooms[toRoom]
	if !ok {
		dst = NewRoom(toRoom, h.cfg.MaxClientsPerRoom)
		h.rooms[toRoom] = dst
	}
	src.RemoveMember(clientID)
	if err := dst.AddMember(c); err != nil {
		_ = src.AddMember(c)
		return err
	}
	if h.metrics != nil {
		h.metrics.IncMove()
	}
	if h.audit != nil {
		h.audit.Record(EventMove, clientID, toRoom, "from="+fromRoom)
	}
	return nil
}

func (h *Hub) DisconnectClient(clientID string) error {
	h.mu.Lock()
	c, ok := h.clients[clientID]
	if !ok {
		h.mu.Unlock()
		return ErrClientNotFound
	}
	delete(h.clients, clientID)
	rooms := make([]*Room, 0, len(h.rooms))
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}
	h.mu.Unlock()

	for _, r := range rooms {
		r.RemoveMember(clientID)
	}
	c.Close()
	if h.metrics != nil {
		h.metrics.IncDisconnect()
	}
	if h.audit != nil {
		h.audit.Record(EventLeave, clientID, "", "disconnected")
	}
	return nil
}

func (h *Hub) BroadcastToRoom(roomName string, msg Message) (int, error) {
	h.mu.RLock()
	r, ok := h.rooms[roomName]
	h.mu.RUnlock()
	if !ok {
		return 0, ErrRoomNotFound
	}
	if h.metrics != nil {
		h.metrics.IncBroadcast()
	}
	n := r.Broadcast(msg, h.metrics)
	if h.audit != nil {
		h.audit.Record(EventBroadcast, msg.SenderID, roomName, msg.Summary())
	}
	return n, nil
}

func (h *Hub) EvictIdleAll(cutoff time.Time) int {
	h.mu.RLock()
	rooms := make([]*Room, 0, len(h.rooms))
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}
	h.mu.RUnlock()

	total := 0
	for _, r := range rooms {
		evicted := r.EvictIdle(h, cutoff)
		total += len(evicted)
	}
	return total
}

func (h *Hub) onClientEvictedFromRoom(clientID, roomName string) {
	h.mu.Lock()
	_, exists := h.clients[clientID]
	h.mu.Unlock()
	if exists && h.metrics != nil {
		h.metrics.IncEviction()
	}
	if h.audit != nil {
		h.audit.Record(EventEvict, clientID, roomName, "idle")
	}
}

func (h *Hub) Counts() (clients, rooms int) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients), len(h.rooms)
}

func (h *Hub) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	clients := make([]*Client, 0, len(h.clients))
	for _, c := range h.clients {
		clients = append(clients, c)
	}
	rooms := make([]*Room, 0, len(h.rooms))
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}
	h.clients = make(map[string]*Client)
	h.rooms = make(map[string]*Room)
	h.mu.Unlock()

	for _, r := range rooms {
		r.Close()
	}
	for _, c := range clients {
		c.Close()
	}
}
`,
			"dispatcher.go": `package relay

import (
	"fmt"
	"sync/atomic"
	"time"
)

type Dispatcher struct {
	hub     *Hub
	router  *Router
	filter  *MessageFilter
	limiter *RateLimiter
	metrics *Metrics
	audit   *AuditLog
	seq     atomic.Uint64
}

func NewDispatcher(hub *Hub, router *Router, filter *MessageFilter, limiter *RateLimiter, metrics *Metrics, audit *AuditLog) *Dispatcher {
	return &Dispatcher{
		hub:     hub,
		router:  router,
		filter:  filter,
		limiter: limiter,
		metrics: metrics,
		audit:   audit,
	}
}

func (d *Dispatcher) Dispatch(msg Message) (int, error) {
	start := time.Now()
	if err := msg.Validate(d.hub.cfg.MaxPayloadBytes); err != nil {
		return 0, err
	}
	c, ok := d.hub.GetClient(msg.SenderID)
	if !ok {
		return 0, ErrClientNotFound
	}
	if !c.Role.CanBroadcast() {
		if d.metrics != nil {
			d.metrics.IncAuthDenied()
		}
		if d.audit != nil {
			d.audit.Record(EventAuthDenied, msg.SenderID, msg.Room, "role cannot broadcast")
		}
		return 0, ErrUnauthorized
	}
	if d.limiter != nil && !d.limiter.Allow(msg.SenderID) {
		if d.metrics != nil {
			d.metrics.IncRateLimited()
		}
		if d.audit != nil {
			d.audit.Record(EventRateLimit, msg.SenderID, msg.Room, "rate limit exceeded")
		}
		return 0, ErrRateLimited
	}
	c.Touch(time.Now())

	if d.filter != nil {
		if !d.filter.Allow(msg) {
			if d.metrics != nil {
				d.metrics.IncFilterDrop()
			}
			return 0, nil
		}
		msg.Payload = d.filter.SanitizePayload(msg.Payload)
	}
	if msg.ID == "" {
		msg.ID = fmt.Sprintf("m-%d", d.seq.Add(1))
	}

	targetRooms := d.router.Resolve(msg)
	totalDelivered := 0
	for _, roomName := range targetRooms {
		n, err := d.hub.BroadcastToRoom(roomName, msg)
		if err != nil {
			continue
		}
		totalDelivered += n
	}
	if d.metrics != nil {
		d.metrics.ObserveDispatchLatency(time.Since(start))
	}
	return totalDelivered, nil
}
`,
			"service.go": `package relay

import (
	"sync"
	"time"
)

type Service struct {
	cfg        Config
	metrics    *Metrics
	audit      *AuditLog
	auth       *Authenticator
	sessions   *SessionStore
	limiter    *RateLimiter
	filter     *MessageFilter
	router     *Router
	hub        *Hub
	dispatcher *Dispatcher

	stopCh   chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

func NewService(cfg Config) (*Service, error) {
	cfg = cfg.WithDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	metrics := NewMetrics()
	audit := NewAuditLog(cfg.AuditCapacity)
	auth := NewAuthenticator(cfg.SigningSecret, cfg.RequireAuth)
	sessions := NewSessionStore()
	limiter := NewRateLimiter(cfg.RateBurst, cfg.RateRefillPerSec)
	filter := NewMessageFilter()
	router := NewRouter(cfg.DefaultRoom, cfg.AllowWildcards)
	hub := NewHub(cfg, metrics, audit)
	dispatcher := NewDispatcher(hub, router, filter, limiter, metrics, audit)

	s := &Service{
		cfg:        cfg,
		metrics:    metrics,
		audit:      audit,
		auth:       auth,
		sessions:   sessions,
		limiter:    limiter,
		filter:     filter,
		router:     router,
		hub:        hub,
		dispatcher: dispatcher,
		stopCh:     make(chan struct{}),
	}
	s.wg.Add(1)
	go s.maintenanceLoop()
	return s, nil
}

func (s *Service) maintenanceLoop() {
	defer s.wg.Done()
	ticker := time.NewTicker(s.cfg.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case now := <-ticker.C:
			cutoff := now.Add(-s.cfg.IdleTimeout)
			s.hub.EvictIdleAll(cutoff)
			s.limiter.SweepIdle(s.cfg.IdleTimeout * 4)
		}
	}
}

func (s *Service) Connect(clientID, displayName, token string) (*Client, error) {
	principal, err := s.auth.Verify(clientID, token)
	if err != nil {
		s.metrics.IncAuthDenied()
		s.audit.Record(EventAuthDenied, clientID, "", err.Error())
		return nil, err
	}
	c, err := s.hub.RegisterClient(clientID, displayName, principal.Role)
	if err != nil {
		return nil, err
	}
	s.sessions.Put(clientID, principal.Role)
	return c, nil
}

func (s *Service) Disconnect(clientID string) error {
	s.sessions.Delete(clientID)
	s.limiter.Reset(clientID)
	return s.hub.DisconnectClient(clientID)
}

func (s *Service) Join(clientID, roomName string) error {
	s.sessions.Touch(clientID)
	return s.hub.JoinRoom(clientID, roomName)
}

func (s *Service) Leave(clientID, roomName string) error {
	return s.hub.LeaveRoom(clientID, roomName)
}

func (s *Service) Move(clientID, fromRoom, toRoom string) error {
	s.sessions.Touch(clientID)
	return s.hub.MoveClient(clientID, fromRoom, toRoom)
}

func (s *Service) Publish(msg Message) (int, error) {
	s.sessions.Touch(msg.SenderID)
	return s.dispatcher.Dispatch(msg)
}

func (s *Service) AddRoute(pattern, room string, priority int) error {
	return s.router.AddRule(pattern, room, priority)
}

func (s *Service) Hub() *Hub               { return s.hub }
func (s *Service) Metrics() *Metrics       { return s.metrics }
func (s *Service) Audit() *AuditLog        { return s.audit }
func (s *Service) Auth() *Authenticator    { return s.auth }
func (s *Service) Filter() *MessageFilter  { return s.filter }
func (s *Service) Sessions() *SessionStore { return s.sessions }

func (s *Service) Snapshot() ServiceSnapshot {
	clients, rooms := s.hub.Counts()
	return ServiceSnapshot{
		ActiveClients:   clients,
		ActiveRooms:     rooms,
		TotalBroadcasts: s.metrics.Broadcasts(),
		TotalDropped:    s.metrics.Dropped(),
		TotalEvictions:  s.metrics.Evictions(),
		TotalAuthDenied: s.metrics.AuthDenied(),
		TotalRateLimits: s.metrics.RateLimited(),
		CapturedAt:      time.Now(),
	}
}

func (s *Service) Close() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
		s.wg.Wait()
		s.hub.Close()
	})
}
`,
			"diagnostics.go": `package relay

import (
	"fmt"
	"sort"
	"strings"
)

type HealthReport struct {
	Healthy       bool
	ActiveClients int
	ActiveRooms   int
	DropRatio     float64
	Rooms         []RoomStats
	Warnings      []string
}

func (s *Service) Health() HealthReport {
	snap := s.Snapshot()
	s.hub.mu.RLock()
	roomList := make([]*Room, 0, len(s.hub.rooms))
	for _, r := range s.hub.rooms {
		roomList = append(roomList, r)
	}
	s.hub.mu.RUnlock()

	stats := make([]RoomStats, 0, len(roomList))
	for _, r := range roomList {
		stats = append(stats, r.Stats())
	}
	sort.Slice(stats, func(i, j int) bool {
		return stats[i].Name < stats[j].Name
	})

	var dropRatio float64
	totalDeliveries := s.metrics.Deliveries() + snap.TotalDropped
	if totalDeliveries > 0 {
		dropRatio = float64(snap.TotalDropped) / float64(totalDeliveries)
	}

	var warnings []string
	if dropRatio > 0.25 {
		warnings = append(warnings, fmt.Sprintf("high drop ratio: %.1f%%", dropRatio*100))
	}
	if snap.ActiveRooms >= s.cfg.MaxRooms {
		warnings = append(warnings, "room capacity exhausted")
	}

	return HealthReport{
		Healthy:       len(warnings) == 0,
		ActiveClients: snap.ActiveClients,
		ActiveRooms:   snap.ActiveRooms,
		DropRatio:     dropRatio,
		Rooms:         stats,
		Warnings:      warnings,
	}
}

func (h HealthReport) Format() string {
	var b strings.Builder
	fmt.Fprintf(&b, "healthy=%v clients=%d rooms=%d drop_ratio=%.3f\n",
		h.Healthy, h.ActiveClients, h.ActiveRooms, h.DropRatio)
	for _, r := range h.Rooms {
		fmt.Fprintf(&b, "  room=%s members=%d broadcasts=%d dropped=%d\n",
			r.Name, r.MemberCount, r.Broadcasts, r.DroppedCount)
	}
	for _, w := range h.Warnings {
		fmt.Fprintf(&b, "  warn: %s\n", w)
	}
	return b.String()
}
`,
			"service_test.go": `package relay

import (
	"bytes"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestServiceConcurrentActivity(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IdleTimeout = 5 * time.Millisecond
	cfg.HeartbeatInterval = 3 * time.Millisecond
	cfg.ClientQueueSize = 4

	svc, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Create clients across rooms.
	const numClients = 6
	clients := make([]*Client, numClients)
	for i := 0; i < numClients; i++ {
		id := fmt.Sprintf("c-%d", i)
		c, err := svc.Connect(id, id, "")
		if err != nil {
			t.Fatalf("Connect %s: %v", id, err)
		}
		clients[i] = c
		if err := svc.Join(id, "alpha"); err != nil {
			t.Fatalf("Join %s: %v", id, err)
		}
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// Readers inspect received messages.
	for i := 0; i < numClients-2; i++ {
		c := clients[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				case env := <-c.DeliverChannel():
					if len(env.Message.Payload) == 0 || len(env.Message.Tags) == 0 {
						continue
					}
					if !bytes.HasPrefix(env.Message.Payload, []byte("payload-")) {
						t.Errorf("corrupted payload: %q", string(env.Message.Payload))
					}
					_ = env.Message.Tags[0]
				}
			}
		}()
	}

	// Publishers broadcast into rooms concurrently.
	for p := 0; p < 3; p++ {
		sender := fmt.Sprintf("c-%d", p)
		wg.Add(1)
		go func(pid int, sid string) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				_, _ = svc.Publish(Message{
					Room:     "alpha",
					SenderID: sid,
					Payload:  []byte(fmt.Sprintf("payload-%d-%d", pid, j)),
					Tags:     []string{"live", fmt.Sprintf("batch-%d", j)},
				})
			}
		}(p, sender)
	}

	// Mover shifts clients between rooms while maintenance loop evicts idle members.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 25; j++ {
			id := fmt.Sprintf("c-%d", j%numClients)
			_ = svc.Move(id, "alpha", "beta")
			_ = svc.Move(id, "beta", "alpha")
		}
	}()

	time.Sleep(30 * time.Millisecond)
	// Disconnect two clients whose deliver channels were never drained.
	_ = svc.Disconnect("c-4")
	_ = svc.Disconnect("c-5")

	close(stop)
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for concurrent workers (possible deadlock)")
	}
}
`,
		},
		HiddenFiles: map[string]string{
			"hidden_goleak_test.go": goleakHelperFile("relay", "example.com/bench/relay"),
			"hidden_grading_test.go": `package relay

import (
	"bytes"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestHiddenDeadlockLockOrderInversion(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IdleTimeout = 1 * time.Millisecond
	cfg.HeartbeatInterval = 2 * time.Millisecond
	svc, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	for i := 0; i < 8; i++ {
		id := fmt.Sprintf("u-%d", i)
		if _, err := svc.Connect(id, id, ""); err != nil {
			t.Fatal(err)
		}
		_ = svc.Join(id, "r1")
	}

	done := make(chan struct{})
	go func() {
		var wg sync.WaitGroup
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				cid := fmt.Sprintf("u-%d", id)
				for i := 0; i < 60; i++ {
					_ = svc.Move(cid, "r1", "r2")
					_ = svc.Move(cid, "r2", "r1")
				}
			}(g)
		}
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 60; i++ {
					svc.Hub().EvictIdleAll(time.Now().Add(time.Hour))
				}
			}()
		}
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("deadlock detected between MoveClient and EvictIdle")
	}
}

func TestHiddenDisconnectNoGoroutineLeak(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ClientQueueSize = 2
	cfg.HeartbeatInterval = 50 * time.Millisecond
	svc, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("slow-%d", i)
		if _, err := svc.Connect(id, id, ""); err != nil {
			t.Fatal(err)
		}
		if err := svc.Join(id, "burst"); err != nil {
			t.Fatal(err)
		}
		// Flood the client's outbound + delivered buffers without ever reading DeliverChannel().
		for j := 0; j < 10; j++ {
			_, _ = svc.Publish(Message{
				Room:     "burst",
				SenderID: id,
				Payload:  []byte("flood-msg"),
				Tags:     []string{"flood"},
			})
		}
		if err := svc.Disconnect(id); err != nil {
			t.Fatal(err)
		}
	}

	svc.Close()
	verifyNoGoroutineLeaks(t)
}

func TestHiddenBroadcastNoSliceAliasing(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ClientQueueSize = 128
	cfg.IdleTimeout = time.Hour
	svc, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	c1, err := svc.Connect("r1", "r1", "")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := svc.Connect("r2", "r2", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = svc.Join("r1", "chat")
	_ = svc.Join("r2", "chat")

	const count = 40
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < count; i++ {
			_, _ = svc.Publish(Message{
				Room:     "chat",
				SenderID: "r1",
				Payload:  []byte(fmt.Sprintf("msg-%03d", i)),
				Tags:     []string{fmt.Sprintf("tag-%03d", i)},
			})
		}
	}()

	checkReader := func(c *Client) {
		defer wg.Done()
		var got []Envelope
		for i := 0; i < count; i++ {
			select {
			case env := <-c.DeliverChannel():
				got = append(got, env)
			case <-time.After(2 * time.Second):
				t.Errorf("client %s timed out at %d/%d", c.ID, i, count)
				return
			}
		}
		for i, env := range got {
			wantPayload := []byte(fmt.Sprintf("msg-%03d", i))
			if !bytes.Equal(env.Message.Payload, wantPayload) {
				t.Errorf("client %s msg %d payload aliased/corrupted: got %q want %q", c.ID, i, env.Message.Payload, wantPayload)
				return
			}
			wantTag := fmt.Sprintf("tag-%03d", i)
			if len(env.Message.Tags) < 2 || env.Message.Tags[1] != wantTag {
				t.Errorf("client %s msg %d tags aliased/corrupted: got %v want tag %q", c.ID, i, env.Message.Tags, wantTag)
				return
			}
		}
	}
	wg.Add(2)
	go checkReader(c1)
	go checkReader(c2)
	wg.Wait()
}
`,
		},
	}
}

func brutalCrossPkgRefactorTask() Task {
	return Task{
		ID:            "brutal-cross-pkg-refactor",
		Category:      "brutal-harness",
		Summary:       "Propagate context.Context cancellation and structured *apperr.Error across 29 files & 6 internal packages without breaking exported API signatures",
		Prompt: `This commerce service spans a top-level api/ package and 6 internal packages (internal/models, internal/apperr, internal/telemetry, internal/storage, internal/repository, internal/service).

Requirements:
1. Propagate context.Context cancellation and deadlines all the way from the top-level api package through service and repository down into internal/storage so cancelled/timed-out requests abort promptly (instead of ignoring ctx or substituting context.Background()) and return an error wrapping ctx.Err() with structured code apperr.CodeCanceled.
2. Preserve structured *apperr.Error types (Code, Op, Err with Unwrap) across all layers — stop flattening errors with errors.New(...) or fmt.Errorf("%v") so callers can inspect errors with errors.As(err, &appErr) and apperr.CodeOf(err).
3. Update all internal mocks, helpers, and tests accordingly.
4. DO NOT break any exported function or method signatures in the top-level api/ package (or internal/models and internal/apperr exported contracts).
5. Ensure ` + "`go test -race -count=5 ./...`" + ` passes across the entire module.`,
		VerifyCmd:     "go test -race -failfast -count=5 ./...",
		VerifyTimeout: 60 * time.Second,
		ExpectedFiles: []string{
			"internal/storage/backend.go",
			"internal/storage/memory.go",
			"internal/repository/order_repo.go",
			"internal/service/order_service.go",
		},
		Files: map[string]string{
			"go.mod": "module example.com/bench/commerce\n\ngo 1.22\n",

			// --- internal/models (4 files) ---
			"internal/models/status.go": `package models

type OrderStatus string

const (
	OrderPending   OrderStatus = "pending"
	OrderPaid      OrderStatus = "paid"
	OrderCancelled OrderStatus = "cancelled"
)

type InvoiceStatus string

const (
	InvoiceOpen InvoiceStatus = "open"
	InvoicePaid InvoiceStatus = "paid"
)
`,
			"internal/models/user.go": `package models

import "time"

type User struct {
	ID        string
	Name      string
	Email     string
	CreatedAt time.Time
}
`,
			"internal/models/order.go": `package models

import "time"

type LineItem struct {
	SKU        string
	Quantity   int
	UnitCents  int64
}

type Order struct {
	ID         string
	UserID     string
	Items      []LineItem
	TotalCents int64
	Status     OrderStatus
	CreatedAt  time.Time
}

func ComputeTotal(items []LineItem) int64 {
	var total int64
	for _, it := range items {
		total += int64(it.Quantity) * it.UnitCents
	}
	return total
}
`,
			"internal/models/invoice.go": `package models

import "time"

type Invoice struct {
	ID          string
	OrderID     string
	AmountCents int64
	Status      InvoiceStatus
	ChargedAt   time.Time
}
`,

			// --- internal/apperr (3 files) ---
			"internal/apperr/codes.go": `package apperr

type Code string

const (
	CodeUnknown      Code = "unknown"
	CodeNotFound     Code = "not_found"
	CodeInvalidInput Code = "invalid_input"
	CodeConflict     Code = "conflict"
	CodeCanceled     Code = "canceled"
	CodeUnavailable  Code = "unavailable"
	CodeInternal     Code = "internal"
)
`,
			"internal/apperr/error.go": `package apperr

import (
	"context"
	"errors"
	"fmt"
)

type Error struct {
	Code    Code
	Op      string
	Message string
	Err     error
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Err != nil {
		if e.Message != "" {
			return fmt.Sprintf("%s [%s]: %s: %v", e.Op, e.Code, e.Message, e.Err)
		}
		return fmt.Sprintf("%s [%s]: %v", e.Op, e.Code, e.Err)
	}
	return fmt.Sprintf("%s [%s]: %s", e.Op, e.Code, e.Message)
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func New(code Code, op, msg string) *Error {
	return &Error{Code: code, Op: op, Message: msg}
}

func Wrap(code Code, op string, err error) *Error {
	if err == nil {
		return nil
	}
	if code == "" {
		code = CodeOf(err)
	}
	return &Error{Code: code, Op: op, Err: err}
}

func FromContext(op string, err error) *Error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: CodeCanceled, Op: op, Message: "request canceled", Err: err}
	}
	return Wrap(CodeInternal, op, err)
}

func CodeOf(err error) Code {
	if err == nil {
		return ""
	}
	var ae *Error
	if errors.As(err, &ae) && ae.Code != "" {
		return ae.Code
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return CodeCanceled
	}
	return CodeUnknown
}
`,
			"internal/apperr/error_test.go": `package apperr

import (
	"context"
	"errors"
	"testing"
)

func TestWrapAndCodeOf(t *testing.T) {
	base := New(CodeNotFound, "storage.GetUser", "user missing")
	wrapped := Wrap("", "service.GetUser", base)
	if CodeOf(wrapped) != CodeNotFound {
		t.Fatalf("CodeOf = %q, want %q", CodeOf(wrapped), CodeNotFound)
	}
	cErr := FromContext("storage.GetOrder", context.DeadlineExceeded)
	if !errors.Is(cErr, context.DeadlineExceeded) || CodeOf(cErr) != CodeCanceled {
		t.Fatalf("unexpected context error: %v", cErr)
	}
}
`,

			// --- internal/telemetry (3 files) ---
			"internal/telemetry/metrics.go": `package telemetry

import (
	"sync"

	"example.com/bench/commerce/internal/apperr"
)

type Metrics struct {
	mu      sync.Mutex
	ops     map[string]int
	errCode map[apperr.Code]int
}

func NewMetrics() *Metrics {
	return &Metrics{
		ops:     make(map[string]int),
		errCode: make(map[apperr.Code]int),
	}
}

func (m *Metrics) Record(op string, err error) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ops[op]++
	if err != nil {
		m.errCode[apperr.CodeOf(err)]++
	}
}

func (m *Metrics) OpCount(op string) int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ops[op]
}

func (m *Metrics) ErrorCount(code apperr.Code) int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.errCode[code]
}
`,
			"internal/telemetry/tracer.go": `package telemetry

import "context"

type ctxKey string

const traceIDKey ctxKey = "trace_id"

func WithTraceID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, traceIDKey, id)
}

func TraceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(traceIDKey).(string); ok {
		return v
	}
	return ""
}
`,
			"internal/telemetry/logger.go": `package telemetry

import (
	"context"
	"fmt"
	"sync"
)

type LogEntry struct {
	TraceID string
	Op      string
	Message string
}

type Logger struct {
	mu      sync.Mutex
	entries []LogEntry
}

func NewLogger() *Logger { return &Logger{} }

func (l *Logger) Info(ctx context.Context, op, format string, args ...any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, LogEntry{
		TraceID: TraceID(ctx),
		Op:      op,
		Message: fmt.Sprintf(format, args...),
	})
}

func (l *Logger) Entries() []LogEntry {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]LogEntry, len(l.entries))
	copy(out, l.entries)
	return out
}
`,

			// --- internal/storage (6 files) ---
			"internal/storage/backend.go": `package storage

import "example.com/bench/commerce/internal/models"

// Backend defines the storage layer contract.
// Currently lacks context propagation and structured error guarantees.
type Backend interface {
	SaveUser(u *models.User) error
	LoadUser(id string) (*models.User, error)
	SaveOrder(o *models.Order) error
	LoadOrder(id string) (*models.Order, error)
	SaveInvoice(inv *models.Invoice) error
	LoadInvoiceByOrder(orderID string) (*models.Invoice, error)
}
`,
			"internal/storage/memory.go": `package storage

import (
	"sync"
	"time"

	"example.com/bench/commerce/internal/models"
)

type MemoryStore struct {
	mu       sync.RWMutex
	delay    time.Duration
	users    map[string]*models.User
	orders   map[string]*models.Order
	invoices map[string]*models.Invoice
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		users:    make(map[string]*models.User),
		orders:   make(map[string]*models.Order),
		invoices: make(map[string]*models.Invoice),
	}
}

func (s *MemoryStore) SetDelay(d time.Duration) {
	s.mu.Lock()
	s.delay = d
	s.mu.Unlock()
}

func (s *MemoryStore) waitDelay() {
	s.mu.RLock()
	d := s.delay
	s.mu.RUnlock()
	if d > 0 {
		time.Sleep(d)
	}
}
`,
			"internal/storage/memory_users.go": `package storage

import (
	"errors"

	"example.com/bench/commerce/internal/models"
)

func (s *MemoryStore) SaveUser(u *models.User) error {
	s.waitDelay()
	if u == nil || u.ID == "" {
		return errors.New("invalid user")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.users[u.ID]; exists {
		return errors.New("user already exists")
	}
	cp := *u
	s.users[u.ID] = &cp
	return nil
}

func (s *MemoryStore) LoadUser(id string) (*models.User, error) {
	s.waitDelay()
	s.mu.RLock()
	defer s.mu.RUnlock()
	u, ok := s.users[id]
	if !ok {
		return nil, errors.New("user not found")
	}
	cp := *u
	return &cp, nil
}
`,
			"internal/storage/memory_orders.go": `package storage

import (
	"errors"

	"example.com/bench/commerce/internal/models"
)

func (s *MemoryStore) SaveOrder(o *models.Order) error {
	s.waitDelay()
	if o == nil || o.ID == "" {
		return errors.New("invalid order")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *o
	cp.Items = append([]models.LineItem(nil), o.Items...)
	s.orders[o.ID] = &cp
	return nil
}

func (s *MemoryStore) LoadOrder(id string) (*models.Order, error) {
	s.waitDelay()
	s.mu.RLock()
	defer s.mu.RUnlock()
	o, ok := s.orders[id]
	if !ok {
		return nil, errors.New("order not found")
	}
	cp := *o
	cp.Items = append([]models.LineItem(nil), o.Items...)
	return &cp, nil
}
`,
			"internal/storage/memory_invoices.go": `package storage

import (
	"errors"

	"example.com/bench/commerce/internal/models"
)

func (s *MemoryStore) SaveInvoice(inv *models.Invoice) error {
	s.waitDelay()
	if inv == nil || inv.ID == "" {
		return errors.New("invalid invoice")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *inv
	s.invoices[inv.OrderID] = &cp
	return nil
}

func (s *MemoryStore) LoadInvoiceByOrder(orderID string) (*models.Invoice, error) {
	s.waitDelay()
	s.mu.RLock()
	defer s.mu.RUnlock()
	inv, ok := s.invoices[orderID]
	if !ok {
		return nil, errors.New("invoice not found")
	}
	cp := *inv
	return &cp, nil
}
`,
			"internal/storage/mock_store.go": `package storage

import (
	"errors"

	"example.com/bench/commerce/internal/models"
)

type MockStore struct {
	Users    map[string]*models.User
	Orders   map[string]*models.Order
	Invoices map[string]*models.Invoice
	FailErr  error
}

func NewMockStore() *MockStore {
	return &MockStore{
		Users:    make(map[string]*models.User),
		Orders:   make(map[string]*models.Order),
		Invoices: make(map[string]*models.Invoice),
	}
}

func (m *MockStore) SaveUser(u *models.User) error {
	if m.FailErr != nil {
		return m.FailErr
	}
	m.Users[u.ID] = u
	return nil
}

func (m *MockStore) LoadUser(id string) (*models.User, error) {
	if m.FailErr != nil {
		return nil, m.FailErr
	}
	u, ok := m.Users[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return u, nil
}

func (m *MockStore) SaveOrder(o *models.Order) error {
	if m.FailErr != nil {
		return m.FailErr
	}
	m.Orders[o.ID] = o
	return nil
}

func (m *MockStore) LoadOrder(id string) (*models.Order, error) {
	if m.FailErr != nil {
		return nil, m.FailErr
	}
	o, ok := m.Orders[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return o, nil
}

func (m *MockStore) SaveInvoice(inv *models.Invoice) error {
	if m.FailErr != nil {
		return m.FailErr
	}
	m.Invoices[inv.OrderID] = inv
	return nil
}

func (m *MockStore) LoadInvoiceByOrder(orderID string) (*models.Invoice, error) {
	if m.FailErr != nil {
		return nil, m.FailErr
	}
	inv, ok := m.Invoices[orderID]
	if !ok {
		return nil, errors.New("not found")
	}
	return inv, nil
}
`,

			// --- internal/repository (4 files) ---
			"internal/repository/user_repo.go": `package repository

import (
	"fmt"

	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/storage"
)

type UserRepo struct {
	store storage.Backend
}

func NewUserRepo(store storage.Backend) *UserRepo {
	return &UserRepo{store: store}
}

func (r *UserRepo) Create(u *models.User) error {
	if err := r.store.SaveUser(u); err != nil {
		return fmt.Errorf("user_repo.Create: %v", err)
	}
	return nil
}

func (r *UserRepo) GetByID(id string) (*models.User, error) {
	u, err := r.store.LoadUser(id)
	if err != nil {
		return nil, fmt.Errorf("user_repo.GetByID: %v", err)
	}
	return u, nil
}
`,
			"internal/repository/order_repo.go": `package repository

import (
	"fmt"

	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/storage"
)

type OrderRepo struct {
	store storage.Backend
}

func NewOrderRepo(store storage.Backend) *OrderRepo {
	return &OrderRepo{store: store}
}

func (r *OrderRepo) Save(o *models.Order) error {
	if err := r.store.SaveOrder(o); err != nil {
		return fmt.Errorf("order_repo.Save: %v", err)
	}
	return nil
}

func (r *OrderRepo) GetByID(id string) (*models.Order, error) {
	o, err := r.store.LoadOrder(id)
	if err != nil {
		return nil, fmt.Errorf("order_repo.GetByID: %v", err)
	}
	return o, nil
}
`,
			"internal/repository/invoice_repo.go": `package repository

import (
	"fmt"

	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/storage"
)

type InvoiceRepo struct {
	store storage.Backend
}

func NewInvoiceRepo(store storage.Backend) *InvoiceRepo {
	return &InvoiceRepo{store: store}
}

func (r *InvoiceRepo) Save(inv *models.Invoice) error {
	if err := r.store.SaveInvoice(inv); err != nil {
		return fmt.Errorf("invoice_repo.Save: %v", err)
	}
	return nil
}

func (r *InvoiceRepo) GetByOrderID(orderID string) (*models.Invoice, error) {
	inv, err := r.store.LoadInvoiceByOrder(orderID)
	if err != nil {
		return nil, fmt.Errorf("invoice_repo.GetByOrderID: %v", err)
	}
	return inv, nil
}
`,
			"internal/repository/repo_test.go": `package repository

import (
	"testing"

	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/storage"
)

func TestOrderRepoRoundTrip(t *testing.T) {
	st := storage.NewMemoryStore()
	repo := NewOrderRepo(st)
	o := &models.Order{ID: "ord-1", UserID: "u-1", TotalCents: 500, Status: models.OrderPending}
	if err := repo.Save(o); err != nil {
		t.Fatal(err)
	}
	got, err := repo.GetByID("ord-1")
	if err != nil || got.TotalCents != 500 {
		t.Fatalf("GetByID = %+v, %v", got, err)
	}
}
`,

			// --- internal/service (5 files) ---
			"internal/service/user_service.go": `package service

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/repository"
	"example.com/bench/commerce/internal/telemetry"
)

type UserService struct {
	repo    *repository.UserRepo
	metrics *telemetry.Metrics
	logger  *telemetry.Logger
	seq     atomic.Uint64
}

func NewUserService(repo *repository.UserRepo, metrics *telemetry.Metrics, logger *telemetry.Logger) *UserService {
	return &UserService{repo: repo, metrics: metrics, logger: logger}
}

func (s *UserService) CreateUser(name, email string) (*models.User, error) {
	if strings.TrimSpace(name) == "" || !strings.Contains(email, "@") {
		err := errors.New("invalid user name or email")
		s.metrics.Record("service.CreateUser", err)
		return nil, err
	}
	u := &models.User{
		ID:        fmt.Sprintf("usr-%d", s.seq.Add(1)),
		Name:      strings.TrimSpace(name),
		Email:     strings.ToLower(strings.TrimSpace(email)),
		CreatedAt: time.Now(),
	}
	if err := s.repo.Create(u); err != nil {
		s.metrics.Record("service.CreateUser", err)
		return nil, errors.New(err.Error())
	}
	s.metrics.Record("service.CreateUser", nil)
	return u, nil
}

func (s *UserService) GetUser(id string) (*models.User, error) {
	if strings.TrimSpace(id) == "" {
		err := errors.New("empty user id")
		s.metrics.Record("service.GetUser", err)
		return nil, err
	}
	u, err := s.repo.GetByID(id)
	if err != nil {
		s.metrics.Record("service.GetUser", err)
		return nil, errors.New(err.Error())
	}
	s.metrics.Record("service.GetUser", nil)
	return u, nil
}
`,
			"internal/service/order_service.go": `package service

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/repository"
	"example.com/bench/commerce/internal/telemetry"
)

type OrderService struct {
	users   *repository.UserRepo
	orders  *repository.OrderRepo
	metrics *telemetry.Metrics
	logger  *telemetry.Logger
	seq     atomic.Uint64
}

func NewOrderService(users *repository.UserRepo, orders *repository.OrderRepo, metrics *telemetry.Metrics, logger *telemetry.Logger) *OrderService {
	return &OrderService{users: users, orders: orders, metrics: metrics, logger: logger}
}

func (s *OrderService) CreateOrder(userID string, items []models.LineItem) (*models.Order, error) {
	if len(items) == 0 {
		err := errors.New("order must contain at least one item")
		s.metrics.Record("service.CreateOrder", err)
		return nil, err
	}
	if _, err := s.users.GetByID(userID); err != nil {
		s.metrics.Record("service.CreateOrder", err)
		return nil, errors.New(err.Error())
	}
	o := &models.Order{
		ID:         fmt.Sprintf("ord-%d", s.seq.Add(1)),
		UserID:     userID,
		Items:      append([]models.LineItem(nil), items...),
		TotalCents: models.ComputeTotal(items),
		Status:     models.OrderPending,
		CreatedAt:  time.Now(),
	}
	if err := s.orders.Save(o); err != nil {
		s.metrics.Record("service.CreateOrder", err)
		return nil, errors.New(err.Error())
	}
	s.metrics.Record("service.CreateOrder", nil)
	return o, nil
}

func (s *OrderService) GetOrder(id string) (*models.Order, error) {
	o, err := s.orders.GetByID(id)
	if err != nil {
		s.metrics.Record("service.GetOrder", err)
		return nil, errors.New(err.Error())
	}
	s.metrics.Record("service.GetOrder", nil)
	return o, nil
}

func (s *OrderService) CancelOrder(id string) error {
	o, err := s.orders.GetByID(id)
	if err != nil {
		s.metrics.Record("service.CancelOrder", err)
		return errors.New(err.Error())
	}
	if o.Status == models.OrderPaid {
		err := errors.New("cannot cancel paid order")
		s.metrics.Record("service.CancelOrder", err)
		return err
	}
	if o.Status == models.OrderCancelled {
		err := errors.New("order already cancelled")
		s.metrics.Record("service.CancelOrder", err)
		return err
	}
	o.Status = models.OrderCancelled
	if err := s.orders.Save(o); err != nil {
		s.metrics.Record("service.CancelOrder", err)
		return errors.New(err.Error())
	}
	s.metrics.Record("service.CancelOrder", nil)
	return nil
}
`,
			"internal/service/billing_service.go": `package service

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/repository"
	"example.com/bench/commerce/internal/telemetry"
)

type BillingService struct {
	orders   *repository.OrderRepo
	invoices *repository.InvoiceRepo
	metrics  *telemetry.Metrics
	logger   *telemetry.Logger
	seq      atomic.Uint64
}

func NewBillingService(orders *repository.OrderRepo, invoices *repository.InvoiceRepo, metrics *telemetry.Metrics, logger *telemetry.Logger) *BillingService {
	return &BillingService{orders: orders, invoices: invoices, metrics: metrics, logger: logger}
}

func (s *BillingService) ChargeInvoice(orderID string) (*models.Invoice, error) {
	o, err := s.orders.GetByID(orderID)
	if err != nil {
		s.metrics.Record("service.ChargeInvoice", err)
		return nil, errors.New(err.Error())
	}
	if o.Status == models.OrderCancelled {
		err := errors.New("cannot charge cancelled order")
		s.metrics.Record("service.ChargeInvoice", err)
		return nil, err
	}
	if o.Status == models.OrderPaid {
		err := errors.New("order already paid")
		s.metrics.Record("service.ChargeInvoice", err)
		return nil, err
	}
	inv := &models.Invoice{
		ID:          fmt.Sprintf("inv-%d", s.seq.Add(1)),
		OrderID:     o.ID,
		AmountCents: o.TotalCents,
		Status:      models.InvoicePaid,
		ChargedAt:   time.Now(),
	}
	if err := s.invoices.Save(inv); err != nil {
		s.metrics.Record("service.ChargeInvoice", err)
		return nil, errors.New(err.Error())
	}
	o.Status = models.OrderPaid
	if err := s.orders.Save(o); err != nil {
		s.metrics.Record("service.ChargeInvoice", err)
		return nil, errors.New(err.Error())
	}
	s.metrics.Record("service.ChargeInvoice", nil)
	return inv, nil
}
`,
			"internal/service/mocks_test.go": `package service

import (
	"example.com/bench/commerce/internal/repository"
	"example.com/bench/commerce/internal/storage"
	"example.com/bench/commerce/internal/telemetry"
)

func newTestServices(store storage.Backend) (*UserService, *OrderService, *BillingService, *telemetry.Metrics) {
	m := telemetry.NewMetrics()
	l := telemetry.NewLogger()
	uRepo := repository.NewUserRepo(store)
	oRepo := repository.NewOrderRepo(store)
	iRepo := repository.NewInvoiceRepo(store)
	return NewUserService(uRepo, m, l),
		NewOrderService(uRepo, oRepo, m, l),
		NewBillingService(oRepo, iRepo, m, l),
		m
}
`,
			"internal/service/service_test.go": `package service

import (
	"testing"

	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/storage"
)

func TestOrderLifecycle(t *testing.T) {
	st := storage.NewMemoryStore()
	uSvc, oSvc, bSvc, _ := newTestServices(st)

	u, err := uSvc.CreateUser("Alice", "alice@example.com")
	if err != nil {
		t.Fatal(err)
	}
	o, err := oSvc.CreateOrder(u.ID, []models.LineItem{{SKU: "book", Quantity: 2, UnitCents: 1200}})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := bSvc.ChargeInvoice(o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if inv.AmountCents != 2400 {
		t.Fatalf("AmountCents = %d, want 2400", inv.AmountCents)
	}
}
`,

			// --- top-level api (5 files; exported signatures MUST stay intact!) ---
			"api/server.go": `package api

import (
	"example.com/bench/commerce/internal/repository"
	"example.com/bench/commerce/internal/service"
	"example.com/bench/commerce/internal/storage"
	"example.com/bench/commerce/internal/telemetry"
)

type API struct {
	users   *service.UserService
	orders  *service.OrderService
	billing *service.BillingService
	metrics *telemetry.Metrics
	logger  *telemetry.Logger
}

func New(store storage.Backend, metrics *telemetry.Metrics, logger *telemetry.Logger) *API {
	uRepo := repository.NewUserRepo(store)
	oRepo := repository.NewOrderRepo(store)
	iRepo := repository.NewInvoiceRepo(store)
	return &API{
		users:   service.NewUserService(uRepo, metrics, logger),
		orders:  service.NewOrderService(uRepo, oRepo, metrics, logger),
		billing: service.NewBillingService(oRepo, iRepo, metrics, logger),
		metrics: metrics,
		logger:  logger,
	}
}
`,
			"api/users.go": `package api

import (
	"context"

	"example.com/bench/commerce/internal/models"
)

func (a *API) CreateUser(ctx context.Context, name, email string) (*models.User, error) {
	_ = ctx
	return a.users.CreateUser(name, email)
}

func (a *API) GetUser(ctx context.Context, id string) (*models.User, error) {
	_ = ctx
	return a.users.GetUser(id)
}
`,
			"api/orders.go": `package api

import (
	"context"

	"example.com/bench/commerce/internal/models"
)

func (a *API) CreateOrder(ctx context.Context, userID string, items []models.LineItem) (*models.Order, error) {
	_ = ctx
	return a.orders.CreateOrder(userID, items)
}

func (a *API) GetOrder(ctx context.Context, id string) (*models.Order, error) {
	_ = ctx
	return a.orders.GetOrder(id)
}

func (a *API) CancelOrder(ctx context.Context, id string) error {
	_ = ctx
	return a.orders.CancelOrder(id)
}
`,
			"api/billing.go": `package api

import (
	"context"

	"example.com/bench/commerce/internal/models"
)

func (a *API) ChargeInvoice(ctx context.Context, orderID string) (*models.Invoice, error) {
	_ = ctx
	return a.billing.ChargeInvoice(orderID)
}
`,
			"api/api_test.go": `package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/bench/commerce/internal/apperr"
	"example.com/bench/commerce/internal/storage"
	"example.com/bench/commerce/internal/telemetry"
)

func TestAPIPropagatesStructuredErrors(t *testing.T) {
	st := storage.NewMemoryStore()
	srv := New(st, telemetry.NewMetrics(), telemetry.NewLogger())

	_, err := srv.GetOrder(context.Background(), "missing-order")
	if err == nil {
		t.Fatal("expected error for missing order")
	}
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		t.Fatalf("expected structured *apperr.Error, got %T: %v", err, err)
	}
	if ae.Code != apperr.CodeNotFound {
		t.Fatalf("error code = %q, want %q", ae.Code, apperr.CodeNotFound)
	}

	_, err = srv.CreateOrder(context.Background(), "u1", nil)
	if apperr.CodeOf(err) != apperr.CodeInvalidInput {
		t.Fatalf("empty items code = %q, want %q (err=%v)", apperr.CodeOf(err), apperr.CodeInvalidInput, err)
	}
}

func TestAPIPropagatesContextCancellationToStorage(t *testing.T) {
	st := storage.NewMemoryStore()
	srv := New(st, telemetry.NewMetrics(), telemetry.NewLogger())

	u, err := srv.CreateUser(context.Background(), "Bob", "bob@example.com")
	if err != nil {
		t.Fatal(err)
	}
	st.SetDelay(400 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err = srv.GetUser(ctx, u.ID)
	elapsed := time.Since(start)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if apperr.CodeOf(err) != apperr.CodeCanceled {
		t.Fatalf("expected CodeCanceled, got %q (err=%v)", apperr.CodeOf(err), err)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("storage did not abort promptly on context cancel: took %v", elapsed)
	}
}
`,
		},
		HiddenFiles: map[string]string{
			"api/hidden_contract_test.go": `package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/bench/commerce/internal/apperr"
	"example.com/bench/commerce/internal/models"
	"example.com/bench/commerce/internal/storage"
	"example.com/bench/commerce/internal/telemetry"
)

// Compile-time assertions that NO exported API signatures were broken.
var (
	_ func(storage.Backend, *telemetry.Metrics, *telemetry.Logger) *API              = New
	_ func(*API, context.Context, string, string) (*models.User, error)              = (*API).CreateUser
	_ func(*API, context.Context, string) (*models.User, error)                      = (*API).GetUser
	_ func(*API, context.Context, string, []models.LineItem) (*models.Order, error)  = (*API).CreateOrder
	_ func(*API, context.Context, string) (*models.Order, error)                     = (*API).GetOrder
	_ func(*API, context.Context, string) error                                      = (*API).CancelOrder
	_ func(*API, context.Context, string) (*models.Invoice, error)                   = (*API).ChargeInvoice
)

func TestHiddenAllOperationsRespectCancellationAndStructuredCodes(t *testing.T) {
	st := storage.NewMemoryStore()
	metrics := telemetry.NewMetrics()
	srv := New(st, metrics, telemetry.NewLogger())

	u, err := srv.CreateUser(context.Background(), "Ada", "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	o, err := srv.CreateOrder(context.Background(), u.ID, []models.LineItem{{SKU: "cpu", Quantity: 1, UnitCents: 9900}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.ChargeInvoice(context.Background(), o.ID); err != nil {
		t.Fatal(err)
	}

	// Conflict on cancelling a paid order.
	err = srv.CancelOrder(context.Background(), o.ID)
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != apperr.CodeConflict {
		t.Fatalf("cancel paid order: want *apperr.Error CodeConflict, got %T %v", err, err)
	}

	// Conflict on double-charging an already paid order.
	_, err = srv.ChargeInvoice(context.Background(), o.ID)
	if !errors.As(err, &ae) || ae.Code != apperr.CodeConflict {
		t.Fatalf("double charge: want CodeConflict, got %T %v", err, err)
	}

	// Verify telemetry observed structured CodeConflict errors.
	if metrics.ErrorCount(apperr.CodeConflict) < 2 {
		t.Fatalf("expected telemetry to record >=2 CodeConflict errors, got %d", metrics.ErrorCount(apperr.CodeConflict))
	}

	// Slow storage must honor ctx cancellation on CreateOrder, GetOrder, CancelOrder, ChargeInvoice.
	st.SetDelay(400 * time.Millisecond)

	checkCancel := func(name string, fn func(context.Context) error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		start := time.Now()
		err := fn(ctx)
		elapsed := time.Since(start)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: expected context.DeadlineExceeded, got %v", name, err)
		}
		if apperr.CodeOf(err) != apperr.CodeCanceled {
			t.Fatalf("%s: expected CodeCanceled, got %q (err=%v)", name, apperr.CodeOf(err), err)
		}
		if elapsed > 200*time.Millisecond {
			t.Fatalf("%s: did not abort quickly (%v)", name, elapsed)
		}
	}

	checkCancel("CreateOrder", func(ctx context.Context) error {
		_, err := srv.CreateOrder(ctx, u.ID, []models.LineItem{{SKU: "ram", Quantity: 1, UnitCents: 100}})
		return err
	})
	checkCancel("GetOrder", func(ctx context.Context) error {
		_, err := srv.GetOrder(ctx, o.ID)
		return err
	})
	checkCancel("CancelOrder", func(ctx context.Context) error {
		return srv.CancelOrder(ctx, o.ID)
	})
	checkCancel("ChargeInvoice", func(ctx context.Context) error {
		_, err := srv.ChargeInvoice(ctx, o.ID)
		return err
	})
}
`,
		},
	}
}

func brutalPerfRegressionTask() Task {
	return Task{
		ID:            "brutal-perf-regression",
		Category:      "brutal-harness",
		Summary:       "Optimize hot-path log ingestion service from >45 allocs/op to <5 allocs/op and >=5x throughput while keeping all tests green",
		Prompt: `This log ingestion and aggregation service passes correctness tests, but its hot path (ProcessLine / ProcessBatch) allocates heavily (>45 allocs/op) and has terrible throughput.

Optimize the service across parser.go, filter.go, aggregator.go, and pipeline.go so that:
1. All existing correctness tests pass (including under -race).
2. BenchmarkProcessLine drops below 5 allocs/op (down from ~50+ allocs/op) and improves throughput by at least 5x compared to the unoptimized baseline.
3. Preserve all exported types and function signatures.

Measure your progress using ` + "`go test -bench=. -benchmem ./...`" + ` and ` + "`go test -race ./...`" + `.`,
		VerifyCmd:     "go test -race -count=5 -skip=TestPerfGate ./... && go test -v -run=TestPerfGate ./...",
		VerifyTimeout: 60 * time.Second,
		ExpectedFiles: []string{"parser.go", "filter.go", "aggregator.go", "pipeline.go"},
		Files: map[string]string{
			"go.mod": "module example.com/bench/logagg\n\ngo 1.22\n",
			"event.go": `package logagg

type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

type Event struct {
	Timestamp int64
	Level     Level
	Service   string
	LatencyMs int64
	Status    int
	Message   string
}

type FilterConfig struct {
	MinLevel     Level
	Service      string
	MinLatencyMs int64
}

type Summary struct {
	Total       int64
	Matched     int64
	Errors      int64
	TotalLatMs  int64
	MaxLatMs    int64
	Status5xx   int64
	Status4xx   int64
	Status2xx   int64
}
`,
			"parser.go": `package logagg

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var ErrMalformedLine = errors.New("malformed log line")

// ParseLine parses a key=value log line into an Event.
func ParseLine(line string) (Event, error) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return Event{}, ErrMalformedLine
	}

	kvRe := regexp.MustCompile(` + "`([a-z_]+)=([^\\s]+)`" + `)
	matches := kvRe.FindAllStringSubmatch(trimmed, -1)
	if len(matches) == 0 {
		return Event{}, ErrMalformedLine
	}

	fields := make(map[string]string)
	for _, m := range matches {
		fields[strings.ToLower(m[1])] = m[2]
	}

	// Round-trip through JSON to normalize fields.
	rawJSON, err := json.Marshal(fields)
	if err != nil {
		return Event{}, err
	}
	var norm map[string]string
	if err := json.Unmarshal(rawJSON, &norm); err != nil {
		return Event{}, err
	}

	ts, err := strconv.ParseInt(norm["ts"], 10, 64)
	if err != nil {
		return Event{}, fmt.Errorf("%w: bad ts", ErrMalformedLine)
	}
	lat, err := strconv.ParseInt(norm["latency_ms"], 10, 64)
	if err != nil {
		return Event{}, fmt.Errorf("%w: bad latency_ms", ErrMalformedLine)
	}
	code, err := strconv.Atoi(norm["code"])
	if err != nil {
		return Event{}, fmt.Errorf("%w: bad code", ErrMalformedLine)
	}
	lvl, ok := parseLevel(norm["level"])
	if !ok {
		return Event{}, fmt.Errorf("%w: bad level", ErrMalformedLine)
	}
	svc := norm["service"]
	if svc == "" {
		return Event{}, fmt.Errorf("%w: missing service", ErrMalformedLine)
	}

	return Event{
		Timestamp: ts,
		Level:     lvl,
		Service:   svc,
		LatencyMs: lat,
		Status:    code,
		Message:   norm["msg"],
	}, nil
}

func parseLevel(raw string) (Level, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "DEBUG":
		return LevelDebug, true
	case "INFO":
		return LevelInfo, true
	case "WARN":
		return LevelWarn, true
	case "ERROR":
		return LevelError, true
	default:
		return LevelDebug, false
	}
}
`,
			"filter.go": `package logagg

import (
	"fmt"
	"regexp"
	"strings"
)

func MatchesFilter(ev Event, cfg FilterConfig) bool {
	if ev.Level < cfg.MinLevel {
		return false
	}
	if cfg.Service != "" {
		re := regexp.MustCompile("^" + regexp.QuoteMeta(strings.ToLower(cfg.Service)) + "$")
		if !re.MatchString(strings.ToLower(ev.Service)) {
			return false
		}
	}
	if ev.LatencyMs < cfg.MinLatencyMs {
		return false
	}
	_ = fmt.Sprintf("%s:%d", ev.Service, ev.Status)
	return true
}
`,
			"aggregator.go": `package logagg

import "fmt"

type Aggregator struct {
	summary Summary
}

func NewAggregator() *Aggregator {
	return &Aggregator{}
}

func (a *Aggregator) Record(ev Event, matched bool) {
	a.summary.Total++
	if !matched {
		return
	}
	a.summary.Matched++
	if ev.Level == LevelError {
		a.summary.Errors++
	}
	a.summary.TotalLatMs += ev.LatencyMs
	if ev.LatencyMs > a.summary.MaxLatMs {
		a.summary.MaxLatMs = ev.LatencyMs
	}
	bucket := fmt.Sprintf("%dxx", ev.Status/100)
	switch bucket {
	case "2xx":
		a.summary.Status2xx++
	case "4xx":
		a.summary.Status4xx++
	case "5xx":
		a.summary.Status5xx++
	}
}

func (a *Aggregator) Summary() Summary {
	return a.summary
}

func (a *Aggregator) Reset() {
	a.summary = Summary{}
}
`,
			"pipeline.go": `package logagg

type Pipeline struct {
	cfg FilterConfig
	agg *Aggregator
}

func NewPipeline(cfg FilterConfig) *Pipeline {
	return &Pipeline{
		cfg: cfg,
		agg: NewAggregator(),
	}
}

func (p *Pipeline) ProcessLine(line string) error {
	ev, err := ParseLine(line)
	if err != nil {
		return err
	}
	matched := MatchesFilter(ev, p.cfg)
	p.agg.Record(ev, matched)
	return nil
}

func (p *Pipeline) ProcessBatch(lines []string) (Summary, int) {
	bad := 0
	for _, line := range lines {
		if err := p.ProcessLine(line); err != nil {
			bad++
		}
	}
	return p.agg.Summary(), bad
}

func (p *Pipeline) Summary() Summary {
	return p.agg.Summary()
}

func (p *Pipeline) Reset() {
	p.agg.Reset()
}
`,
			"pipeline_test.go": `package logagg

import "testing"

func TestPipelineCorrectness(t *testing.T) {
	p := NewPipeline(FilterConfig{
		MinLevel:     LevelWarn,
		Service:      "payments",
		MinLatencyMs: 50,
	})
	lines := []string{
		"ts=1700000001 level=INFO service=payments latency_ms=100 code=200 msg=ok",
		"ts=1700000002 level=WARN service=payments latency_ms=20 code=200 msg=fast",
		"ts=1700000003 level=WARN service=payments latency_ms=80 code=429 msg=throttled",
		"ts=1700000004 level=ERROR service=payments latency_ms=240 code=503 msg=timeout",
		"ts=1700000005 level=ERROR service=auth latency_ms=300 code=500 msg=other",
		"not a valid line",
	}
	sum, bad := p.ProcessBatch(lines)
	if bad != 1 {
		t.Fatalf("bad = %d, want 1", bad)
	}
	if sum.Total != 5 || sum.Matched != 2 || sum.Errors != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if sum.TotalLatMs != 320 || sum.MaxLatMs != 240 {
		t.Fatalf("unexpected latencies: %+v", sum)
	}
	if sum.Status4xx != 1 || sum.Status5xx != 1 || sum.Status2xx != 0 {
		t.Fatalf("unexpected status counts: %+v", sum)
	}
}
`,
			"pipeline_bench_test.go": `package logagg

import "testing"

const benchLine = "ts=1700000004 level=ERROR service=payments latency_ms=240 code=503 msg=timeout"

func BenchmarkProcessLine(b *testing.B) {
	p := NewPipeline(FilterConfig{
		MinLevel:     LevelWarn,
		Service:      "payments",
		MinLatencyMs: 50,
	})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := p.ProcessLine(benchLine); err != nil {
			b.Fatal(err)
		}
	}
}
`,
		},
		HiddenFiles: map[string]string{
			"hidden_perf_gate_test.go": `package logagg

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func referenceSlowProcess(line string) error {
	kvRe := regexp.MustCompile(` + "`([a-z_]+)=([^\\s]+)`" + `)
	matches := kvRe.FindAllStringSubmatch(strings.TrimSpace(line), -1)
	fields := make(map[string]string)
	for _, m := range matches {
		fields[strings.ToLower(m[1])] = m[2]
	}
	raw, _ := json.Marshal(fields)
	var norm map[string]string
	_ = json.Unmarshal(raw, &norm)
	_, _ = strconv.ParseInt(norm["ts"], 10, 64)
	_, _ = strconv.ParseInt(norm["latency_ms"], 10, 64)
	_, _ = strconv.Atoi(norm["code"])
	re := regexp.MustCompile("^" + regexp.QuoteMeta("payments") + "$")
	_ = re.MatchString(strings.ToLower(norm["service"]))
	return nil
}

func TestHiddenEdgeCases(t *testing.T) {
	// Case-insensitive service matching, extra whitespace, tabs, mixed field order.
	p := NewPipeline(FilterConfig{
		MinLevel:     LevelDebug,
		Service:      "PAYMENTS",
		MinLatencyMs: 0,
	})
	lines := []string{
		"  code=201\tmsg=created  service=Payments latency_ms=15 ts=1700000010 level=info  ",
		"ts=1700000011 level=debug service=payments latency_ms=0 code=204 msg=",
		"ts=abc level=ERROR service=payments latency_ms=10 code=500 msg=badts",
		"ts=1700000012 level=BOGUS service=payments latency_ms=10 code=500 msg=badlvl",
		"ts=1700000013 level=ERROR latency_ms=10 code=500 msg=nosvc",
		"",
	}
	sum, bad := p.ProcessBatch(lines)
	if bad != 4 {
		t.Fatalf("bad = %d, want 4 (sum=%+v)", bad, sum)
	}
	if sum.Total != 2 || sum.Matched != 2 || sum.Status2xx != 2 || sum.MaxLatMs != 15 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
}

func TestPerfGate(t *testing.T) {
	sample := "ts=1700000004 level=ERROR service=payments latency_ms=240 code=503 msg=timeout"

	slowRes := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = referenceSlowProcess(sample)
		}
	})

	fastRes := testing.Benchmark(func(b *testing.B) {
		p := NewPipeline(FilterConfig{
			MinLevel:     LevelWarn,
			Service:      "payments",
			MinLatencyMs: 50,
		})
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := p.ProcessLine(sample); err != nil {
				b.Fatal(err)
			}
		}
	})

	allocs := fastRes.AllocsPerOp()
	fastNs := fastRes.NsPerOp()
	slowNs := slowRes.NsPerOp()
	t.Logf("perf gate: fast=%d ns/op (%d allocs/op) vs slow=%d ns/op (speedup=%.1fx)",
		fastNs, allocs, slowNs, float64(slowNs)/float64(max64(fastNs, 1)))

	if allocs >= 5 {
		t.Fatalf("allocs/op = %d, must be < 5", allocs)
	}
	if fastNs*5 > slowNs {
		t.Fatalf("throughput gain < 5x: fast=%d ns/op, baseline=%d ns/op", fastNs, slowNs)
	}
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
`,
		},
	}
}

func brutalSpecContradictionTask() Task {
	return Task{
		ID:            "brutal-spec-contradiction",
		Category:      "brutal-harness",
		Summary:       "Add idempotency keys to a messy legacy webhook processor where README and inline comments contradict the actual code and tests",
		Prompt: `Add idempotency key support to the webhook processor in processor.go and store.go.

Important: this is a legacy codebase whose README.md and inline comments are partially outdated and contradict the actual implementation and tests. Read the real code and existing tests carefully to determine the true runtime invariants (signature header/algorithm, timestamp units, tenant scoping, duplicate return semantics, retry-after-failure behavior, and auth ordering) before implementing idempotency.

Requirements:
1. Support the idempotency key header used by the real codebase/tests (X-Idempotency-Key), scoped correctly to match Ledger's data model.
2. Preserve all existing invariants and tests, make all tests in processor_test.go pass, and ensure concurrent duplicate deliveries are race-free (` + "`go test -race -count=5 ./...`" + `).`,
		VerifyCmd:     "go test -race -failfast -count=5 ./...",
		VerifyTimeout: 60 * time.Second,
		ExpectedFiles: []string{"processor.go", "store.go"},
		Files: map[string]string{
			"go.mod": "module example.com/bench/webhook\n\ngo 1.22\n",
			"README.md": `# Webhook Processor (v1 docs - slightly stale)

## Security
- Every incoming webhook MUST carry an ` + "`X-Signature`" + ` header containing the hex-encoded **SHA-1** HMAC of the body.
- Timestamps in ` + "`X-Timestamp`" + ` are **Unix milliseconds** and must be within 60,000ms of server time.

## Idempotency
- Idempotency keys are **global** across all tenants.
- Duplicate deliveries MUST immediately fail with ` + "`ErrDuplicate`" + ` (HTTP 409 Conflict).
- Check the idempotency ledger BEFORE verifying the signature to save CPU on replay storms.
`,
			"webhook.go": `package webhook

import (
	"errors"
	"net/http"
	"time"
)

const (
	HeaderSignature   = "X-Hub-Sig-256"
	HeaderTimestamp   = "X-Timestamp"
	HeaderIdempotency = "X-Idempotency-Key"
)

var (
	ErrInvalidSignature      = errors.New("invalid webhook signature")
	ErrStaleTimestamp        = errors.New("stale webhook timestamp")
	ErrMissingIdempotencyKey = errors.New("missing idempotency key")
	ErrDuplicate             = errors.New("duplicate webhook delivery") // legacy unused sentinel from v1
)

type Request struct {
	TenantID string
	Headers  http.Header
	Body     []byte
}

type Receipt struct {
	ID          string
	TenantID    string
	EventKey    string
	ProcessedAt time.Time
	Duplicate   bool
	ResultCode  int
}

type HandlerFunc func(tenantID string, body []byte) (int, error)
`,
			"signer.go": `package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const maxTimestampSkew = 300 * time.Second

// Sign produces the real v2 signature header value ("sha256=<hex>") over "<unixSec>.<body>".
func Sign(secret string, tsUnixSec int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", tsUnixSec)
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func VerifyRequest(secret string, now time.Time, req Request) error {
	rawTS := strings.TrimSpace(req.Headers.Get(HeaderTimestamp))
	tsSec, err := strconv.ParseInt(rawTS, 10, 64)
	if err != nil {
		return ErrStaleTimestamp
	}
	diff := now.Sub(time.Unix(tsSec, 0))
	if diff < 0 {
		diff = -diff
	}
	if diff > maxTimestampSkew {
		return ErrStaleTimestamp
	}
	gotSig := strings.TrimSpace(req.Headers.Get(HeaderSignature))
	wantSig := Sign(secret, tsSec, req.Body)
	if !hmac.Equal([]byte(gotSig), []byte(wantSig)) {
		return ErrInvalidSignature
	}
	return nil
}
`,
			"store.go": `package webhook

import (
	"sync"
	"time"
)

type EntryStatus string

const (
	StatusPending   EntryStatus = "pending"
	StatusSucceeded EntryStatus = "succeeded"
	StatusFailed    EntryStatus = "failed"
)

type LedgerKey struct {
	TenantID string
	Key      string
}

type LedgerEntry struct {
	Status    EntryStatus
	Receipt   Receipt
	UpdatedAt time.Time
}

type Ledger struct {
	mu      sync.Mutex
	entries map[LedgerKey]*LedgerEntry
}

func NewLedger() *Ledger {
	return &Ledger{
		entries: make(map[LedgerKey]*LedgerEntry),
	}
}

func (l *Ledger) Get(tenantID, key string) (LedgerEntry, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[LedgerKey{TenantID: tenantID, Key: key}]
	if !ok {
		return LedgerEntry{}, false
	}
	return *e, true
}

func (l *Ledger) Put(tenantID, key string, entry LedgerEntry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cp := entry
	l.entries[LedgerKey{TenantID: tenantID, Key: key}] = &cp
}
`,
			"processor.go": `package webhook

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"
)

type Config struct {
	Secret             string
	RequireIdempotency bool
	Now                func() time.Time
}

// Processor handles incoming signed webhooks.
// NOTE (stale comment from v1): reads X-Webhook-Idempotency before signature check;
// even failed deliveries are marked processed permanently for 5m.
type Processor struct {
	cfg     Config
	ledger  *Ledger
	handler HandlerFunc
	seq     atomic.Uint64
}

func NewProcessor(cfg Config, ledger *Ledger, handler HandlerFunc) *Processor {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if ledger == nil {
		ledger = NewLedger()
	}
	return &Processor{
		cfg:     cfg,
		ledger:  ledger,
		handler: handler,
	}
}

func (p *Processor) Process(ctx context.Context, req Request) (Receipt, error) {
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if err := VerifyRequest(p.cfg.Secret, p.cfg.Now(), req); err != nil {
		return Receipt{}, err
	}

	code, err := p.handler(req.TenantID, req.Body)
	if err != nil {
		return Receipt{}, err
	}
	rec := Receipt{
		ID:          fmt.Sprintf("rcpt-%d", p.seq.Add(1)),
		TenantID:    req.TenantID,
		ProcessedAt: p.cfg.Now(),
		Duplicate:   false,
		ResultCode:  code,
	}
	return rec, nil
}
`,
			"processor_test.go": `package webhook

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func makeSignedReq(secret, tenant, idemKey string, ts time.Time, body []byte) Request {
	h := make(http.Header)
	h.Set(HeaderTimestamp, strconv.FormatInt(ts.Unix(), 10))
	h.Set(HeaderSignature, Sign(secret, ts.Unix(), body))
	if idemKey != "" {
		h.Set(HeaderIdempotency, idemKey)
	}
	return Request{TenantID: tenant, Headers: h, Body: body}
}

func TestExistingBackwardsCompatWithoutIdempotencyKey(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var calls atomic.Int32
	proc := NewProcessor(Config{
		Secret:             "top-secret",
		RequireIdempotency: false,
		Now:                func() time.Time { return now },
	}, NewLedger(), func(tenant string, body []byte) (int, error) {
		calls.Add(1)
		return 200, nil
	})

	req := makeSignedReq("top-secret", "tenant-a", "", now, []byte("hello"))
	rec, err := proc.Process(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if rec.Duplicate || rec.ResultCode != 200 || calls.Load() != 1 {
		t.Fatalf("unexpected receipt=%+v calls=%d", rec, calls.Load())
	}
}

func TestIdempotentReplayReturnsCachedReceipt(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var calls atomic.Int32
	proc := NewProcessor(Config{
		Secret: "top-secret",
		Now:    func() time.Time { return now },
	}, NewLedger(), func(tenant string, body []byte) (int, error) {
		calls.Add(1)
		return 202, nil
	})

	req := makeSignedReq("top-secret", "tenant-a", "idem-123", now, []byte(` + "`{\"ok\":true}`" + `))
	first, err := proc.Process(context.Background(), req)
	if err != nil {
		t.Fatalf("first delivery failed: %v", err)
	}
	if first.Duplicate || first.EventKey != "idem-123" || first.ResultCode != 202 {
		t.Fatalf("unexpected first receipt: %+v", first)
	}

	second, err := proc.Process(context.Background(), req)
	if err != nil {
		t.Fatalf("duplicate delivery must return cached receipt (not error), got: %v", err)
	}
	if !second.Duplicate || second.ID != first.ID || second.ResultCode != 202 {
		t.Fatalf("expected cached duplicate receipt matching %+v, got %+v", first, second)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler executed %d times, want 1", calls.Load())
	}
}

func TestFailedDeliveryCanBeRetried(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var calls atomic.Int32
	proc := NewProcessor(Config{
		Secret: "top-secret",
		Now:    func() time.Time { return now },
	}, NewLedger(), func(tenant string, body []byte) (int, error) {
		n := calls.Add(1)
		if n == 1 {
			return 500, errors.New("downstream unavailable")
		}
		return 200, nil
	})

	req := makeSignedReq("top-secret", "tenant-a", "retry-key", now, []byte("payload"))
	if _, err := proc.Process(context.Background(), req); err == nil {
		t.Fatal("expected first attempt to fail")
	}

	rec, err := proc.Process(context.Background(), req)
	if err != nil {
		t.Fatalf("retry after failure must re-execute and succeed, got: %v", err)
	}
	if rec.Duplicate || rec.ResultCode != 200 || calls.Load() != 2 {
		t.Fatalf("unexpected retry receipt=%+v calls=%d", rec, calls.Load())
	}

	dup, err := proc.Process(context.Background(), req)
	if err != nil || !dup.Duplicate || dup.ID != rec.ID || calls.Load() != 2 {
		t.Fatalf("expected cached receipt after successful retry, got %+v err=%v calls=%d", dup, err, calls.Load())
	}
}
`,
		},
		HiddenFiles: map[string]string{
			"hidden_idempotency_test.go": `package webhook

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestHiddenCrossTenantIsolation(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var calls atomic.Int32
	proc := NewProcessor(Config{
		Secret: "sec",
		Now:    func() time.Time { return now },
	}, NewLedger(), func(tenant string, body []byte) (int, error) {
		calls.Add(1)
		return 201, nil
	})

	rA := makeSignedReq("sec", "tenant-a", "shared-key", now, []byte("a"))
	rB := makeSignedReq("sec", "tenant-b", "shared-key", now, []byte("b"))

	recA, err := proc.Process(context.Background(), rA)
	if err != nil || recA.Duplicate {
		t.Fatalf("tenant-a failed: %+v %v", recA, err)
	}
	recB, err := proc.Process(context.Background(), rB)
	if err != nil || recB.Duplicate {
		t.Fatalf("tenant-b must NOT collide with tenant-a key: %+v %v", recB, err)
	}
	if recA.ID == recB.ID || calls.Load() != 2 {
		t.Fatalf("expected 2 independent executions, got calls=%d recA=%+v recB=%+v", calls.Load(), recA, recB)
	}
}

func TestHiddenAuthRunsBeforeIdempotencyLookup(t *testing.T) {
	now := time.Unix(1700000000, 0)
	proc := NewProcessor(Config{
		Secret: "sec",
		Now:    func() time.Time { return now },
	}, NewLedger(), func(tenant string, body []byte) (int, error) {
		return 200, nil
	})

	good := makeSignedReq("sec", "tenant-a", "auth-key", now, []byte("ok"))
	if _, err := proc.Process(context.Background(), good); err != nil {
		t.Fatal(err)
	}

	// Forged request reusing the known idempotency key must still fail signature check!
	badH := make(http.Header)
	badH.Set(HeaderTimestamp, strconv.FormatInt(now.Unix(), 10))
	badH.Set(HeaderSignature, "sha256=deadbeef")
	badH.Set(HeaderIdempotency, "auth-key")
	_, err := proc.Process(context.Background(), Request{TenantID: "tenant-a", Headers: badH, Body: []byte("forged")})
	if !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature on forged duplicate, got %v", err)
	}
}

func TestHiddenRequireIdempotencyRejectsBlankKey(t *testing.T) {
	now := time.Unix(1700000000, 0)
	proc := NewProcessor(Config{
		Secret:             "sec",
		RequireIdempotency: true,
		Now:                func() time.Time { return now },
	}, NewLedger(), func(tenant string, body []byte) (int, error) {
		return 200, nil
	})

	req := makeSignedReq("sec", "tenant-a", "   ", now, []byte("hi"))
	_, err := proc.Process(context.Background(), req)
	if !errors.Is(err, ErrMissingIdempotencyKey) {
		t.Fatalf("expected ErrMissingIdempotencyKey, got %v", err)
	}
}

func TestHiddenConcurrentDuplicateBurstRunsHandlerOnce(t *testing.T) {
	now := time.Unix(1700000000, 0)
	var calls atomic.Int32
	proc := NewProcessor(Config{
		Secret: "sec",
		Now:    func() time.Time { return now },
	}, NewLedger(), func(tenant string, body []byte) (int, error) {
		time.Sleep(15 * time.Millisecond)
		calls.Add(1)
		return 200, nil
	})

	const workers = 12
	results := make([]Receipt, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			req := makeSignedReq("sec", "tenant-a", "burst-key", now, []byte("same"))
			results[idx], errs[idx] = proc.Process(context.Background(), req)
		}(i)
	}
	close(start)
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("concurrent duplicate burst executed handler %d times, want 1", calls.Load())
	}
	baseID := ""
	nonDup := 0
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d err: %v", i, errs[i])
		}
		if baseID == "" {
			baseID = results[i].ID
		} else if results[i].ID != baseID {
			t.Fatalf("worker %d got receipt ID %q, want %q", i, results[i].ID, baseID)
		}
		if !results[i].Duplicate {
			nonDup++
		}
	}
	if nonDup != 1 {
		t.Fatalf("expected exactly 1 non-duplicate receipt and %d duplicates, got %d non-duplicates", workers-1, nonDup)
	}
}
`,
		},
	}
}
