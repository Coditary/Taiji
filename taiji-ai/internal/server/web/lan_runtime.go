package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mdp/qrterminal/v3"

	taijicfg "github.com/coditary/taiji/internal/config"
)

// LANRuntimeInfo describes an active `taiji web --lan` instance so the TUI
// can display live LAN Login / Admin-Pair QR codes.
type LANRuntimeInfo struct {
	PID          int       `json:"pid"`
	Addr         string    `json:"addr"`
	LoginURL     string    `json:"login_url"`
	AdminPairURL string    `json:"admin_pair_url"`
	PairingCode  string    `json:"pairing_code"`
	ManagedByTUI bool      `json:"managed_by_tui,omitempty"`
	StartedAt    time.Time `json:"started_at"`
}

// DefaultLANRuntimePath returns the 0600 runtime metadata file for active LAN web servers.
func DefaultLANRuntimePath() string {
	dir := taijicfg.GlobalStateDir()
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "web_lan_runtime.json")
}

// BuildLANURLs computes the private-network Login URL and Admin Pairing URL for addr.
func BuildLANURLs(addr, pairingCode string) (loginURL string, adminPairURL string) {
	host := FirstPrivateIPv4()
	if host == "" {
		host = "127.0.0.1"
	}
	_, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || port == "" {
		port = "7331"
	}
	loginURL = fmt.Sprintf("http://%s:%s/", host, port)
	if code := strings.TrimSpace(pairingCode); code != "" {
		adminPairURL = fmt.Sprintf("http://%s:%s/pair?code=%s", host, port, code)
	}
	return loginURL, adminPairURL
}

// WriteLANRuntime atomically persists LAN runtime details with owner-only permissions.
func WriteLANRuntime(path string, info LANRuntimeInfo) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if info.PID == 0 {
		info.PID = os.Getpid()
	}
	if info.StartedAt.IsZero() {
		info.StartedAt = time.Now().UTC()
	}
	raw, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ClearLANRuntime removes the runtime file if it belongs to the current process (or if pid <= 0).
func ClearLANRuntime(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	if raw, err := os.ReadFile(path); err == nil {
		var cur LANRuntimeInfo
		if json.Unmarshal(raw, &cur) == nil && cur.PID > 0 && cur.PID != os.Getpid() {
			// Another active process owns it; do not delete.
			return
		}
	}
	_ = os.Remove(path)
}

// ReadActiveLANRuntime returns the live LAN runtime metadata if the owning process is still alive.
func ReadActiveLANRuntime(path string) (LANRuntimeInfo, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return LANRuntimeInfo{}, false
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return LANRuntimeInfo{}, false
	}
	var info LANRuntimeInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return LANRuntimeInfo{}, false
	}
	if info.PID <= 0 || !processAlive(info.PID) {
		return LANRuntimeInfo{}, false
	}
	if strings.TrimSpace(info.LoginURL) == "" {
		return LANRuntimeInfo{}, false
	}
	return info, true
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

// RenderQRHalfBlock renders a compact UTF-8 half-block QR code suitable for terminals and TUI widgets.
func RenderQRHalfBlock(content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return ""
	}
	var buf bytes.Buffer
	qrterminal.GenerateHalfBlock(content, qrterminal.L, &buf)
	return strings.TrimRight(buf.String(), "\r\n")
}

// AdminStateSnapshot is the JSON payload exposed to the TUI settings modal.
type AdminStateSnapshot struct {
	Running            bool          `json:"running"`
	ManagedByTUI       bool          `json:"managed_by_tui"`
	Addr               string        `json:"addr,omitempty"`
	LoginURL           string        `json:"login_url,omitempty"`
	AdminPairURL       string        `json:"admin_pair_url,omitempty"`
	PairingCode        string        `json:"pairing_code,omitempty"`
	QRLogin            string        `json:"qr_login,omitempty"`
	QRAdmin            string        `json:"qr_admin,omitempty"`
	PairedDevicesCount int           `json:"paired_devices_count"`
	AllowSignup        bool          `json:"allow_signup"`
	Users              []UserSummary `json:"users"`
}

// AdminManager provides safe, cross-process user and LAN admin operations for the TUI embed bridge.
type AdminManager struct {
	users       *userStore
	devices     *deviceStore
	runtimePath string
}

// NewAdminManager opens persistent web user, device, and LAN runtime stores.
func NewAdminManager(usersPath, statePath, runtimePath string) *AdminManager {
	if strings.TrimSpace(usersPath) == "" {
		usersPath = DefaultUsersPath()
	}
	if strings.TrimSpace(statePath) == "" {
		statePath = DefaultLANStatePath()
	}
	if strings.TrimSpace(runtimePath) == "" {
		runtimePath = DefaultLANRuntimePath()
	}
	return &AdminManager{
		users:       newUserStore(usersPath),
		devices:     newDeviceStore(statePath),
		runtimePath: runtimePath,
	}
}

func (m *AdminManager) Snapshot(embeddedInfo *LANRuntimeInfo) AdminStateSnapshot {
	snap := AdminStateSnapshot{
		PairedDevicesCount: m.devices.PairedDeviceCount(),
		AllowSignup:        m.users.AllowSignup(),
		Users:              m.users.List(),
	}
	if embeddedInfo != nil && strings.TrimSpace(embeddedInfo.LoginURL) != "" {
		snap.Running = true
		snap.ManagedByTUI = true
		snap.Addr = embeddedInfo.Addr
		snap.LoginURL = embeddedInfo.LoginURL
		snap.AdminPairURL = embeddedInfo.AdminPairURL
		snap.PairingCode = embeddedInfo.PairingCode
	} else if ext, ok := ReadActiveLANRuntime(m.runtimePath); ok {
		snap.Running = true
		snap.ManagedByTUI = ext.ManagedByTUI && ext.PID == os.Getpid()
		snap.Addr = ext.Addr
		snap.LoginURL = ext.LoginURL
		snap.AdminPairURL = ext.AdminPairURL
		snap.PairingCode = ext.PairingCode
	}
	if snap.LoginURL != "" {
		snap.QRLogin = RenderQRHalfBlock(snap.LoginURL)
	}
	if snap.AdminPairURL != "" {
		snap.QRAdmin = RenderQRHalfBlock(snap.AdminPairURL)
	}
	return snap
}

func (m *AdminManager) CreateUser(username, password, role string) (UserSummary, error) {
	rec, err := m.users.Create(username, password, role)
	if err != nil {
		return UserSummary{}, err
	}
	return rec.Summary(), nil
}

func (m *AdminManager) ApproveUser(id, role string) (UserSummary, error) {
	rec, err := m.users.Approve(id, role)
	if err != nil {
		return UserSummary{}, err
	}
	return rec.Summary(), nil
}

func (m *AdminManager) UpdateUser(id, password, role string) (UserSummary, error) {
	return m.UpdateUserProfile(id, "", password, role)
}

func (m *AdminManager) UpdateUserProfile(id, username, password, role string) (UserSummary, error) {
	rec, credChanged, err := m.users.UpdateProfile(id, username, password, role)
	if err != nil {
		return UserSummary{}, err
	}
	if credChanged {
		m.devices.RevokeUserTokens(id)
	}
	return rec.Summary(), nil
}

func (m *AdminManager) DeleteUser(id string) error {
	if _, err := m.users.Delete(id); err != nil {
		return err
	}
	m.devices.RevokeUserTokens(id)
	base := DefaultUsersPath()
	if strings.TrimSpace(m.users.path) != "" {
		base = m.users.path
	}
	purgeUserWorkspace(base, id)
	return nil
}

func (m *AdminManager) SetAllowSignup(allow bool) error {
	return m.users.SetAllowSignup(allow)
}

func (m *AdminManager) RevokePairedDevices() int {
	return m.devices.RevokePairedDevices()
}
