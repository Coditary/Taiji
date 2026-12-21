package web

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	taijicfg "github.com/coditary/taiji/internal/config"
)

type tokenEntry struct {
	Hash      string    `json:"hash"`
	UserID    string    `json:"user_id,omitempty"`
	Username  string    `json:"username,omitempty"`
	Role      string    `json:"role,omitempty"`
	CreatedAt time.Time `json:"created_at,omitempty"`
}

type persistedLANState struct {
	ServerID    string       `json:"server_id"`
	TokenHashes []string     `json:"token_hashes,omitempty"`
	Tokens      []tokenEntry `json:"tokens,omitempty"`
}

// DefaultLANStatePath returns the persistent LAN pairing state file path.
func DefaultLANStatePath() string {
	dir := taijicfg.GlobalStateDir()
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "web_lan_state.json")
}

// deviceStore manages persistent LAN device and user session tokens (stored as SHA-256 hashes)
// and a stable server_id across restarts.
type deviceStore struct {
	mu       sync.Mutex
	path     string
	serverID string
	tokens   map[string]tokenEntry
	lastMod  time.Time
	lastSize int64
}

func newDeviceStore(path string) *deviceStore {
	ds := &deviceStore{
		path:   strings.TrimSpace(path),
		tokens: map[string]tokenEntry{},
	}
	if ds.path != "" {
		ds.loadLocked()
	}
	if ds.serverID == "" {
		ds.serverID = randomHex(16)
		if ds.path != "" {
			_ = ds.saveLocked()
		}
	}
	return ds
}

func (ds *deviceStore) syncFromDiskLocked() {
	if ds.path == "" {
		return
	}
	st, err := os.Stat(ds.path)
	if err != nil {
		return
	}
	if st.ModTime().Equal(ds.lastMod) && st.Size() == ds.lastSize {
		return
	}
	ds.loadLocked()
}

func (ds *deviceStore) ServerID() string {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	ds.syncFromDiskLocked()
	return ds.serverID
}

// IssueToken creates a high-entropy device token (paired device, admin role),
// persists its SHA-256 hash, and returns the raw token to the caller.
func (ds *deviceStore) IssueToken() string {
	return ds.IssueTokenForUser("", "", RoleAdmin)
}

// IssueTokenForUser creates a high-entropy session token bound to a specific user (or paired device).
func (ds *deviceStore) IssueTokenForUser(userID, username, role string) string {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		// Fallback to pairing code concat if entropy source errors.
		buf = []byte(NewPairingCode() + NewPairingCode() + NewPairingCode())
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	hash := hashToken(token)
	if role != RoleAdmin && role != RoleUser {
		role = RoleUser
	}

	ds.mu.Lock()
	ds.syncFromDiskLocked()
	ds.tokens[hash] = tokenEntry{
		Hash:      hash,
		UserID:    strings.TrimSpace(userID),
		Username:  strings.TrimSpace(username),
		Role:      role,
		CreatedAt: time.Now().UTC(),
	}
	if ds.path != "" {
		_ = ds.saveLocked()
	}
	ds.mu.Unlock()
	return token
}

// LookupToken returns the metadata for a valid token.
func (ds *deviceStore) LookupToken(token string) (tokenEntry, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return tokenEntry{}, false
	}
	hash := hashToken(token)
	ds.mu.Lock()
	ds.syncFromDiskLocked()
	entry, ok := ds.tokens[hash]
	ds.mu.Unlock()
	return entry, ok
}

// ValidateToken reports whether token matches any persisted or active device/user token.
func (ds *deviceStore) ValidateToken(token string) bool {
	_, ok := ds.LookupToken(token)
	return ok
}

// PairedDeviceCount returns the number of active paired-device (non-user) admin tokens.
func (ds *deviceStore) PairedDeviceCount() int {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	ds.syncFromDiskLocked()
	count := 0
	for _, entry := range ds.tokens {
		if entry.UserID == "" {
			count++
		}
	}
	return count
}

// RevokePairedDevices invalidates all paired-device (non-user) admin tokens.
func (ds *deviceStore) RevokePairedDevices() int {
	ds.mu.Lock()
	defer ds.mu.Unlock()
	ds.syncFromDiskLocked()
	revoked := 0
	for h, entry := range ds.tokens {
		if entry.UserID == "" {
			delete(ds.tokens, h)
			revoked++
		}
	}
	if revoked > 0 && ds.path != "" {
		_ = ds.saveLocked()
	}
	return revoked
}

// RevokeToken invalidates a single raw token.
func (ds *deviceStore) RevokeToken(token string) {
	token = strings.TrimSpace(token)
	if token == "" {
		return
	}
	hash := hashToken(token)
	ds.mu.Lock()
	ds.syncFromDiskLocked()
	if _, ok := ds.tokens[hash]; ok {
		delete(ds.tokens, hash)
		if ds.path != "" {
			_ = ds.saveLocked()
		}
	}
	ds.mu.Unlock()
}

// RevokeUserTokens invalidates every active session token belonging to userID.
func (ds *deviceStore) RevokeUserTokens(userID string) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return
	}
	ds.mu.Lock()
	ds.syncFromDiskLocked()
	changed := false
	for h, entry := range ds.tokens {
		if entry.UserID == userID {
			delete(ds.tokens, h)
			changed = true
		}
	}
	if changed && ds.path != "" {
		_ = ds.saveLocked()
	}
	ds.mu.Unlock()
}

func (ds *deviceStore) loadLocked() {
	st, err := os.Stat(ds.path)
	if err != nil {
		return
	}
	raw, err := os.ReadFile(ds.path)
	if err != nil {
		return
	}
	var persisted persistedLANState
	if err := json.Unmarshal(raw, &persisted); err != nil {
		return
	}
	if id := strings.TrimSpace(persisted.ServerID); id != "" {
		ds.serverID = id
	}
	nextTokens := map[string]tokenEntry{}
	for _, h := range persisted.TokenHashes {
		if h = strings.TrimSpace(h); h != "" {
			nextTokens[h] = tokenEntry{
				Hash: h,
				Role: RoleAdmin,
			}
		}
	}
	for _, entry := range persisted.Tokens {
		entry.Hash = strings.TrimSpace(entry.Hash)
		if entry.Hash == "" {
			continue
		}
		if entry.Role != RoleAdmin && entry.Role != RoleUser {
			if entry.UserID == "" {
				entry.Role = RoleAdmin
			} else {
				entry.Role = RoleUser
			}
		}
		nextTokens[entry.Hash] = entry
	}
	ds.tokens = nextTokens
	ds.lastMod = st.ModTime()
	ds.lastSize = st.Size()
}

func (ds *deviceStore) saveLocked() error {
	if ds.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(ds.path), 0o700); err != nil {
		return err
	}
	legacyHashes := make([]string, 0, len(ds.tokens))
	entries := make([]tokenEntry, 0, len(ds.tokens))
	for _, entry := range ds.tokens {
		entries = append(entries, entry)
		if entry.UserID == "" {
			legacyHashes = append(legacyHashes, entry.Hash)
		}
	}
	raw, err := json.MarshalIndent(persistedLANState{
		ServerID:    ds.serverID,
		TokenHashes: legacyHashes,
		Tokens:      entries,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := ds.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, ds.path); err != nil {
		return err
	}
	if st, err := os.Stat(ds.path); err == nil {
		ds.lastMod = st.ModTime()
		ds.lastSize = st.Size()
	}
	return nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "taiji000000000000"
	}
	return hex.EncodeToString(buf)
}
