package web

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"
)

const maxPairFailures = 8

func NewPairingCode() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "TAIJILOCAL1"
	}
	code := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
	if len(code) > 12 {
		code = code[:12]
	}
	return code
}

func clientIsLoopback(r *http.Request) bool {
	ip := clientIP(r)
	return ip != nil && ip.IsLoopback()
}

func clientIsLocalNetwork(r *http.Request) bool {
	ip := clientIP(r)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func clientIP(r *http.Request) net.IP {
	if r == nil {
		return nil
	}
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return net.ParseIP(host)
}

func (s *Server) hasSession(r *http.Request) bool {
	if c, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		if s.devices.ValidateToken(c.Value) {
			return true
		}
	}
	if tok := authTokenFromRequest(r); tok != "" {
		if s.devices.ValidateToken(tok) {
			return true
		}
	}
	return false
}

func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	if !s.opts.LAN {
		writeJSON(w, http.StatusNotFound, APIError{Error: "pairing is only available in LAN mode", Code: "not_found"})
		return
	}
	ip := clientIP(r).String()
	s.sessMu.Lock()
	if s.pairFails[ip] >= maxPairFailures {
		s.sessMu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, APIError{Error: "too many pairing attempts", Code: "forbidden"})
		return
	}
	s.sessMu.Unlock()

	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid json", Code: "bad_request"})
		return
	}
	want := strings.TrimSpace(s.opts.PairingCode)
	got := strings.TrimSpace(body.Code)
	if want == "" || subtleCodeMismatch(got, want) {
		s.sessMu.Lock()
		s.pairFails[ip]++
		s.sessMu.Unlock()
		writeJSON(w, http.StatusUnauthorized, APIError{Error: "invalid pairing code", Code: "forbidden"})
		return
	}

	token := s.devices.IssueToken()
	s.sessMu.Lock()
	s.pairFails[ip] = 0
	s.sessMu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(365 * 24 * time.Hour),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"token":       token,
		"server_id":   s.devices.ServerID(),
		"server_name": s.serverName(),
	})
}

func subtleCodeMismatch(got, want string) bool {
	if len(got) != len(want) {
		return true
	}
	var diff byte
	for i := 0; i < len(got); i++ {
		diff |= got[i] ^ want[i]
	}
	return diff != 0
}

// FirstPrivateIPv4 returns a usable LAN address for QR codes.
func FirstPrivateIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok || ipnet.IP == nil || ipnet.IP.To4() == nil {
				continue
			}
			if ipnet.IP.IsPrivate() {
				return ipnet.IP.String()
			}
		}
	}
	return ""
}
