package main

/*
#include <stdint.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/server/web"
)

type webAdminActionRequest struct {
	Action   string `json:"action"`
	UserID   string `json:"user_id,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Role     string `json:"role,omitempty"`
	Allow    bool   `json:"allow,omitempty"`
}

type webAdminActionResponse struct {
	OK      bool                    `json:"ok"`
	Error   string                  `json:"error,omitempty"`
	Revoked int                     `json:"revoked,omitempty"`
	State   web.AdminStateSnapshot  `json:"state"`
}

func (h *runtimeHandle) embeddedLANInfoCopy() *web.LANRuntimeInfo {
	if h == nil {
		return nil
	}
	h.webMu.Lock()
	defer h.webMu.Unlock()
	if h.webInfo == nil {
		return nil
	}
	cp := *h.webInfo
	return &cp
}

func (h *runtimeHandle) startEmbeddedLANServer(addr string) error {
	if h == nil {
		return errors.New("runtime not ready")
	}
	addr = strings.TrimSpace(addr)
	if addr == "" {
		addr = "0.0.0.0:7331"
	}

	h.webMu.Lock()
	if h.webHTTP != nil {
		h.webMu.Unlock()
		return nil
	}
	h.webMu.Unlock()

	if _, active := web.ReadActiveLANRuntime(web.DefaultLANRuntimePath()); active {
		return nil
	}

	rt, err := h.getRuntime()
	if err != nil {
		return err
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	code := web.NewPairingCode()
	opts := web.Options{
		Addr:        addr,
		LAN:         true,
		PairingCode: code,
		StatePath:   web.DefaultLANStatePath(),
		UsersPath:   web.DefaultUsersPath(),
	}
	srv := web.NewServer(rt, opts)
	httpSrv := &http.Server{Handler: srv.Handler()}
	loginURL, adminPairURL := web.BuildLANURLs(addr, code)
	info := &web.LANRuntimeInfo{
		PID:          os.Getpid(),
		Addr:         addr,
		LoginURL:     loginURL,
		AdminPairURL: adminPairURL,
		PairingCode:  code,
		ManagedByTUI: true,
		StartedAt:    time.Now().UTC(),
	}
	runtimePath := web.DefaultLANRuntimePath()
	_ = web.WriteLANRuntime(runtimePath, *info)

	var adv *web.MDNSAdvertiser
	if hostIP := web.FirstPrivateIPv4(); hostIP != "" {
		_, portStr, _ := net.SplitHostPort(addr)
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 {
			port = 7331
		}
		hostname, _ := os.Hostname()
		if hostname == "" {
			hostname = "taiji"
		}
		adv, _ = web.StartMDNS(web.MDNSConfig{
			InstanceName: "Taiji-" + hostname,
			HostName:     hostname,
			Port:         port,
			IP:           net.ParseIP(hostIP),
			ServerID:     srv.ServerID(),
			ServerName:   hostname,
		})
	}

	h.webMu.Lock()
	h.webSrv = srv
	h.webHTTP = httpSrv
	h.webInfo = info
	h.webMDNS = adv
	h.webMu.Unlock()

	go func() {
		_ = httpSrv.Serve(ln)
	}()
	return nil
}

func (h *runtimeHandle) stopEmbeddedLANServer() {
	if h == nil {
		return
	}
	h.webMu.Lock()
	httpSrv := h.webHTTP
	srv := h.webSrv
	adv := h.webMDNS
	hadInfo := h.webInfo != nil
	h.webHTTP = nil
	h.webSrv = nil
	h.webMDNS = nil
	h.webInfo = nil
	h.webMu.Unlock()

	if adv != nil {
		adv.Close()
	}
	if httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = httpSrv.Shutdown(ctx)
		cancel()
	}
	if srv != nil {
		srv.Shutdown()
	}
	if hadInfo {
		web.ClearLANRuntime(web.DefaultLANRuntimePath())
	}
}

func webAdminSnapshotForHandle(handle C.uint64_t) (*runtimeHandle, web.AdminStateSnapshot) {
	handlesMu.Lock()
	h := handles[uint64(handle)]
	handlesMu.Unlock()
	mgr := web.NewAdminManager("", "", "")
	return h, mgr.Snapshot(h.embeddedLANInfoCopy())
}

//export taiji_web_admin_state
func taiji_web_admin_state(handle C.uint64_t) *C.char {
	_, snap := webAdminSnapshotForHandle(handle)
	raw, err := json.Marshal(snap)
	if err != nil {
		return C.CString(`{}`)
	}
	return C.CString(string(raw))
}

//export taiji_web_lan_set_running
func taiji_web_lan_set_running(handle C.uint64_t, start C.int) *C.char {
	handlesMu.Lock()
	h := handles[uint64(handle)]
	handlesMu.Unlock()

	var err error
	if start != 0 {
		err = h.startEmbeddedLANServer("0.0.0.0:7331")
	} else {
		h.stopEmbeddedLANServer()
	}

	_, snap := webAdminSnapshotForHandle(handle)
	resp := webAdminActionResponse{
		OK:    err == nil,
		State: snap,
	}
	if err != nil {
		resp.Error = err.Error()
	}
	raw, _ := json.Marshal(resp)
	return C.CString(string(raw))
}

//export taiji_web_admin_action
func taiji_web_admin_action(handle C.uint64_t, jsonPayload *C.char) *C.char {
	var req webAdminActionRequest
	if jsonPayload != nil {
		_ = json.Unmarshal([]byte(C.GoString(jsonPayload)), &req)
	}

	mgr := web.NewAdminManager("", "", "")
	var err error
	var revoked int

	switch strings.TrimSpace(req.Action) {
	case "approve":
		_, err = mgr.ApproveUser(req.UserID, req.Role)
	case "delete", "reject":
		err = mgr.DeleteUser(req.UserID)
	case "create":
		_, err = mgr.CreateUser(req.Username, req.Password, req.Role)
	case "update_user":
		_, err = mgr.UpdateUserProfile(req.UserID, req.Username, req.Password, req.Role)
	case "set_role":
		_, err = mgr.UpdateUser(req.UserID, "", req.Role)
	case "reset_password":
		_, err = mgr.UpdateUser(req.UserID, req.Password, "")
	case "set_allow_signup":
		err = mgr.SetAllowSignup(req.Allow)
	case "revoke_paired":
		revoked = mgr.RevokePairedDevices()
	default:
		err = errors.New("unknown action")
	}

	_, snap := webAdminSnapshotForHandle(handle)
	resp := webAdminActionResponse{
		OK:      err == nil,
		Revoked: revoked,
		State:   snap,
	}
	if err != nil {
		resp.Error = err.Error()
	}
	raw, _ := json.Marshal(resp)
	return C.CString(string(raw))
}
