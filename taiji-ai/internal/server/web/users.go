package web

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	taijicfg "github.com/coditary/taiji/internal/config"
)

const (
	RoleAdmin = "admin"
	RoleUser  = "user"

	StatusApproved = "approved"
	StatusPending  = "pending"

	// userWorkspaceAlias is the virtual project_root exposed for standalone chats
	// so real host filesystem paths are never revealed.
	userWorkspaceAlias = taijicfg.UserWorkspaceAlias

	pbkdf2Iterations = 210000
	pbkdf2SaltLen    = 16
	pbkdf2KeyLen     = 32
	maxPendingUsers  = 25
)

var (
	errInvalidUsername = errors.New("username must be 2-64 characters (letters, digits, '.', '_', '-')")
	errInvalidPassword = errors.New("password must be at least 4 characters")
	errInvalidRole     = errors.New("role must be 'user' or 'admin'")
	errUserExists      = errors.New("username already exists")
	errUserNotFound    = errors.New("user not found")
	errUserPending     = errors.New("account is pending admin approval")
	errSignupDisabled  = errors.New("new profile requests are disabled")
	errTooManyPending  = errors.New("too many pending profile requests")
)

// UserRecord is persisted in web_users.json.
type UserRecord struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	Role         string    `json:"role"`
	GroupIDs     []string  `json:"group_ids,omitempty"`
	Status       string    `json:"status,omitempty"`
	PasswordHash string    `json:"password_hash"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (u UserRecord) EffectiveGroupIDs() []string {
	if u.Role == RoleAdmin {
		return []string{}
	}
	if len(u.GroupIDs) == 0 {
		return []string{DefaultGroupID}
	}
	out := make([]string, 0, len(u.GroupIDs))
	seen := map[string]struct{}{}
	for _, raw := range u.GroupIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return []string{DefaultGroupID}
	}
	return out
}

func (u UserRecord) EffectiveStatus() string {
	if strings.TrimSpace(u.Status) == StatusPending {
		return StatusPending
	}
	return StatusApproved
}

// Summary strips the password hash for API responses.
func (u UserRecord) Summary() UserSummary {
	return UserSummary{
		ID:        u.ID,
		Username:  u.Username,
		Role:      u.Role,
		IsAdmin:   u.Role == RoleAdmin,
		GroupIDs:  u.EffectiveGroupIDs(),
		Status:    u.EffectiveStatus(),
		CreatedAt: u.CreatedAt,
		UpdatedAt: u.UpdatedAt,
	}
}

type persistedUsersFile struct {
	AllowSignup *bool        `json:"allow_signup,omitempty"`
	Users       []UserRecord `json:"users"`
}

// DefaultUsersPath returns the default persistent web users file path.
func DefaultUsersPath() string {
	dir := taijicfg.GlobalStateDir()
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "web_users.json")
}

// userStore manages local/remote web user accounts with PBKDF2-SHA256 password hashes.
type userStore struct {
	mu          sync.Mutex
	path        string
	allowSignup bool
	users       map[string]UserRecord // keyed by ID
	lastMod     time.Time
	lastSize    int64
}

func newUserStore(path string) *userStore {
	us := &userStore{
		path:        strings.TrimSpace(path),
		allowSignup: true,
		users:       map[string]UserRecord{},
	}
	if us.path != "" {
		us.loadLocked()
	}
	return us
}

func (us *userStore) syncFromDiskLocked() {
	if us.path == "" {
		return
	}
	st, err := os.Stat(us.path)
	if err != nil {
		return
	}
	if st.ModTime().Equal(us.lastMod) && st.Size() == us.lastSize {
		return
	}
	us.loadLocked()
}

func (us *userStore) AllowSignup() bool {
	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	return us.allowSignup
}

func (us *userStore) SetAllowSignup(allow bool) error {
	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	prev := us.allowSignup
	us.allowSignup = allow
	if err := us.saveLocked(); err != nil {
		us.allowSignup = prev
		return err
	}
	return nil
}

func (us *userStore) HasUsers() bool {
	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	for _, u := range us.users {
		if u.EffectiveStatus() == StatusApproved {
			return true
		}
	}
	return false
}

func (us *userStore) List() []UserSummary {
	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	out := make([]UserSummary, 0, len(us.users))
	for _, u := range us.users {
		out = append(out, u.Summary())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Status != out[j].Status {
			return out[i].Status == StatusPending
		}
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return strings.ToLower(out[i].Username) < strings.ToLower(out[j].Username)
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

func (us *userStore) Get(id string) (UserRecord, bool) {
	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	u, ok := us.users[strings.TrimSpace(id)]
	return u, ok
}

func (us *userStore) Create(username, password, role string) (UserRecord, error) {
	return us.CreateWithGroups(username, password, role, nil)
}

func (us *userStore) CreateWithGroups(username, password, role string, groupIDs []string) (UserRecord, error) {
	username, err := validateUsername(username)
	if err != nil {
		return UserRecord{}, err
	}
	if err := validatePassword(password); err != nil {
		return UserRecord{}, err
	}
	role, err = normalizeRole(role)
	if err != nil {
		return UserRecord{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return UserRecord{}, err
	}

	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	lower := strings.ToLower(username)
	for _, existing := range us.users {
		if strings.ToLower(existing.Username) == lower {
			return UserRecord{}, errUserExists
		}
	}
	now := time.Now().UTC()
	rec := UserRecord{
		ID:           "usr_" + randomHex(8),
		Username:     username,
		Role:         role,
		GroupIDs:     groupIDs,
		Status:       StatusApproved,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	rec.GroupIDs = rec.EffectiveGroupIDs()
	us.users[rec.ID] = rec
	if err := us.saveLocked(); err != nil {
		delete(us.users, rec.ID)
		return UserRecord{}, err
	}
	return rec, nil
}

func (us *userStore) Register(username, password string) (UserRecord, error) {
	username, err := validateUsername(username)
	if err != nil {
		return UserRecord{}, err
	}
	if err := validatePassword(password); err != nil {
		return UserRecord{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return UserRecord{}, err
	}

	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	if !us.allowSignup {
		return UserRecord{}, errSignupDisabled
	}
	lower := strings.ToLower(username)
	pendingCount := 0
	for _, existing := range us.users {
		if strings.ToLower(existing.Username) == lower {
			return UserRecord{}, errUserExists
		}
		if existing.EffectiveStatus() == StatusPending {
			pendingCount++
		}
	}
	if pendingCount >= maxPendingUsers {
		return UserRecord{}, errTooManyPending
	}
	now := time.Now().UTC()
	rec := UserRecord{
		ID:           "usr_" + randomHex(8),
		Username:     username,
		Role:         RoleUser,
		GroupIDs:     []string{DefaultGroupID},
		Status:       StatusPending,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	us.users[rec.ID] = rec
	if err := us.saveLocked(); err != nil {
		delete(us.users, rec.ID)
		return UserRecord{}, err
	}
	return rec, nil
}

func (us *userStore) Approve(id, newRole string) (UserRecord, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return UserRecord{}, errUserNotFound
	}
	role := ""
	var err error
	if strings.TrimSpace(newRole) != "" {
		role, err = normalizeRole(newRole)
		if err != nil {
			return UserRecord{}, err
		}
	}

	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	rec, ok := us.users[id]
	if !ok {
		return UserRecord{}, errUserNotFound
	}
	prev := rec
	rec.Status = StatusApproved
	if role != "" {
		rec.Role = role
	} else if rec.Role != RoleAdmin {
		rec.Role = RoleUser
	}
	rec.UpdatedAt = time.Now().UTC()
	us.users[id] = rec
	if err := us.saveLocked(); err != nil {
		us.users[id] = prev
		return UserRecord{}, err
	}
	return rec, nil
}

func (us *userStore) Update(id, newPassword, newRole string) (UserRecord, bool, error) {
	return us.UpdateProfile(id, "", newPassword, newRole)
}

func (us *userStore) UpdateProfile(id, newUsername, newPassword, newRole string) (UserRecord, bool, error) {
	return us.UpdateProfileWithGroups(id, newUsername, newPassword, newRole, nil, false)
}

func (us *userStore) UpdateProfileWithGroups(id, newUsername, newPassword, newRole string, groupIDs []string, setGroups bool) (UserRecord, bool, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return UserRecord{}, false, errUserNotFound
	}
	var validatedUsername string
	var err error
	if strings.TrimSpace(newUsername) != "" {
		validatedUsername, err = validateUsername(newUsername)
		if err != nil {
			return UserRecord{}, false, err
		}
	}
	var newHash string
	credentialsChanged := false
	if newPassword != "" {
		if err := validatePassword(newPassword); err != nil {
			return UserRecord{}, false, err
		}
		newHash, err = hashPassword(newPassword)
		if err != nil {
			return UserRecord{}, false, err
		}
		credentialsChanged = true
	}
	var role string
	if strings.TrimSpace(newRole) != "" {
		role, err = normalizeRole(newRole)
		if err != nil {
			return UserRecord{}, false, err
		}
	}

	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	rec, ok := us.users[id]
	if !ok {
		return UserRecord{}, false, errUserNotFound
	}
	if validatedUsername != "" {
		lower := strings.ToLower(validatedUsername)
		for _, existing := range us.users {
			if existing.ID != id && strings.ToLower(existing.Username) == lower {
				return UserRecord{}, false, errUserExists
			}
		}
	}
	prev := rec
	if validatedUsername != "" {
		rec.Username = validatedUsername
	}
	if newHash != "" {
		rec.PasswordHash = newHash
	}
	if role != "" && role != rec.Role {
		rec.Role = role
		credentialsChanged = true
	}
	if setGroups {
		rec.GroupIDs = groupIDs
	}
	rec.GroupIDs = rec.EffectiveGroupIDs()
	rec.UpdatedAt = time.Now().UTC()
	us.users[id] = rec
	if err := us.saveLocked(); err != nil {
		us.users[id] = prev
		return UserRecord{}, false, err
	}
	return rec, credentialsChanged, nil
}

func (us *userStore) VerifyUserPassword(id, password string) bool {
	us.mu.Lock()
	us.syncFromDiskLocked()
	rec, ok := us.users[strings.TrimSpace(id)]
	us.mu.Unlock()
	if !ok {
		return false
	}
	return verifyPassword(password, rec.PasswordHash)
}

func (us *userStore) Delete(id string) (UserRecord, error) {
	id = strings.TrimSpace(id)
	us.mu.Lock()
	defer us.mu.Unlock()
	us.syncFromDiskLocked()
	rec, ok := us.users[id]
	if !ok {
		return UserRecord{}, errUserNotFound
	}
	delete(us.users, id)
	if err := us.saveLocked(); err != nil {
		us.users[id] = rec
		return UserRecord{}, err
	}
	return rec, nil
}

func (us *userStore) Authenticate(username, password string) (UserRecord, bool) {
	rec, err := us.AuthenticateWithStatus(username, password)
	return rec, err == nil
}

func (us *userStore) AuthenticateWithStatus(username, password string) (UserRecord, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return UserRecord{}, errors.New("invalid username or password")
	}
	lower := strings.ToLower(username)
	us.mu.Lock()
	us.syncFromDiskLocked()
	var match UserRecord
	found := false
	for _, u := range us.users {
		if strings.ToLower(u.Username) == lower {
			match = u
			found = true
			break
		}
	}
	us.mu.Unlock()
	if !found {
		return UserRecord{}, errors.New("invalid username or password")
	}
	if !verifyPassword(password, match.PasswordHash) {
		return UserRecord{}, errors.New("invalid username or password")
	}
	if match.EffectiveStatus() == StatusPending {
		return match, errUserPending
	}
	return match, nil
}

func (us *userStore) loadLocked() {
	st, err := os.Stat(us.path)
	if err != nil {
		return
	}
	raw, err := os.ReadFile(us.path)
	if err != nil {
		return
	}
	var f persistedUsersFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return
	}
	nextUsers := make(map[string]UserRecord, len(f.Users))
	for _, u := range f.Users {
		u.ID = strings.TrimSpace(u.ID)
		u.Username = strings.TrimSpace(u.Username)
		if u.ID == "" || u.Username == "" || strings.TrimSpace(u.PasswordHash) == "" {
			continue
		}
		if u.Role != RoleAdmin {
			u.Role = RoleUser
		}
		u.Status = u.EffectiveStatus()
		nextUsers[u.ID] = u
	}
	us.users = nextUsers
	if f.AllowSignup != nil {
		us.allowSignup = *f.AllowSignup
	} else {
		us.allowSignup = true
	}
	us.lastMod = st.ModTime()
	us.lastSize = st.Size()
}

func (us *userStore) saveLocked() error {
	if us.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(us.path), 0o700); err != nil {
		return err
	}
	list := make([]UserRecord, 0, len(us.users))
	for _, u := range us.users {
		list = append(list, u)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	allow := us.allowSignup
	raw, err := json.MarshalIndent(persistedUsersFile{
		AllowSignup: &allow,
		Users:       list,
	}, "", "  ")
	if err != nil {
		return err
	}
	tmp := us.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, us.path); err != nil {
		return err
	}
	if st, err := os.Stat(us.path); err == nil {
		us.lastMod = st.ModTime()
		us.lastSize = st.Size()
	}
	return nil
}

func validateUsername(raw string) (string, error) {
	u := strings.TrimSpace(raw)
	if len(u) < 2 || len(u) > 64 {
		return "", errInvalidUsername
	}
	for _, r := range u {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '_' || r == '-' {
			continue
		}
		return "", errInvalidUsername
	}
	return u, nil
}

func validatePassword(pw string) error {
	if len(pw) < 4 {
		return errInvalidPassword
	}
	return nil
}

func normalizeRole(raw string) (string, error) {
	r := strings.ToLower(strings.TrimSpace(raw))
	if r == "" {
		return RoleUser, nil
	}
	if r == RoleUser || r == RoleAdmin {
		return r, nil
	}
	return "", errInvalidRole
}

func hashPassword(password string) (string, error) {
	salt := make([]byte, pbkdf2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		return "", fmt.Errorf("derive password key: %w", err)
	}
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s",
		pbkdf2Iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 10000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}
