package web

import (
	"net/http"
	"path/filepath"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

type sidebarOrderRequest struct {
	Sections []string `json:"sections,omitempty"`
	Folders  []string `json:"folders,omitempty"`
	Projects []string `json:"projects,omitempty"`
}

type moveSessionRequest struct {
	FromRoot       string `json:"from_root"`
	ToRoot         string `json:"to_root"`
	SessionID      string `json:"session_id"`
	ToIndex        int    `json:"to_index"`
	CurrentProject string `json:"current_project,omitempty"`
	CurrentSession string `json:"current_session,omitempty"`
}

func sidebarChatOrderKey(p Principal) string {
	if p.IsChatOnlyUser() && strings.TrimSpace(p.UserID) != "" {
		return "user:" + strings.TrimSpace(p.UserID) + ":chats"
	}
	return userWorkspaceAlias
}

func (s *Server) buildSidebarPayload(p Principal, projectRoot, sessionID string) (taijicfg.ProjectsSidebar, int, error) {
	if p.IsChatOnlyUser() {
		diskRoot, displayRoot, err := s.resolveWorkspaceRoot(p, projectRoot, true)
		if err != nil {
			return taijicfg.ProjectsSidebar{}, http.StatusForbidden, err
		}
		sidebar, err := session.BuildUserSidebar(diskRoot, displayRoot, "Chats", sessionID)
		if err != nil {
			return taijicfg.ProjectsSidebar{}, http.StatusInternalServerError, err
		}
		// Apply per-user chat ordering isolated from other users.
		if len(sidebar.Projects) > 0 {
			if ordered, err := session.ListSessionsForRootKey(diskRoot, sidebarChatOrderKey(p)); err == nil {
				sidebar.Projects[0].Sessions = ordered
			}
		}
		return sidebar, http.StatusOK, nil
	}

	root, displayRoot, err := s.resolveWorkspaceRoot(p, projectRoot, true)
	if err != nil {
		return taijicfg.ProjectsSidebar{}, http.StatusForbidden, err
	}
	sidebarRoot := root
	if displayRoot == userWorkspaceAlias && s.rt != nil && s.rt.Config != nil {
		sidebarRoot = filepath.Clean(strings.TrimSpace(s.rt.Config.Root))
	}
	sidebar, err := session.BuildSidebar(sidebarRoot, sessionID)
	if err != nil {
		return taijicfg.ProjectsSidebar{}, http.StatusInternalServerError, err
	}
	if displayRoot == userWorkspaceAlias {
		sidebar.CurrentProject = userWorkspaceAlias
	}
	if uRoot, err := s.userWorkspaceRoot(adminChatUserID(p)); err == nil {
		if chats, err := session.ListSessionsForRootKey(uRoot, userWorkspaceAlias); err == nil {
			sidebar.Chats = chats
		}
	}
	return sidebar, http.StatusOK, nil
}

func (s *Server) handleSidebarOrder(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var body sidebarOrderRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if len(body.Sections) > 0 {
		order := taijicfg.LoadSidebarOrder()
		order.Sections = taijicfg.NormalizeSidebarSections(body.Sections)
		if err := taijicfg.SaveSidebarOrder(order); err != nil {
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
			return
		}
	}
	if len(body.Folders) > 0 {
		if err := taijicfg.ReorderProjects(body.Folders, true); err != nil {
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
			return
		}
	}
	if len(body.Projects) > 0 {
		if err := taijicfg.ReorderProjects(body.Projects, false); err != nil {
			writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
			return
		}
	}
	sidebar, status, err := s.buildSidebarPayload(p, r.URL.Query().Get("project_root"), r.URL.Query().Get("session_id"))
	if err != nil {
		writeJSON(w, status, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	writeJSON(w, http.StatusOK, sidebar)
}

func (s *Server) handleMoveSession(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	var body moveSessionRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	if strings.TrimSpace(body.SessionID) == "" {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "session_id is required", Code: "bad_request"})
		return
	}
	srcDisk, srcDisplay, err := s.resolveWorkspaceRoot(p, body.FromRoot, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	dstDisk, dstDisplay, err := s.resolveWorkspaceRoot(p, body.ToRoot, false)
	if err != nil {
		writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
		return
	}
	srcKey := srcDisplay
	if srcDisplay == userWorkspaceAlias {
		srcKey = sidebarChatOrderKey(p)
	}
	dstKey := dstDisplay
	if dstDisplay == userWorkspaceAlias {
		dstKey = sidebarChatOrderKey(p)
	}
	if err := session.MoveSession(srcDisk, srcKey, dstDisk, dstKey, body.SessionID, body.ToIndex); err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: err.Error(), Code: "bad_request"})
		return
	}

	curProj := body.CurrentProject
	curSess := body.CurrentSession
	if curSess == body.SessionID && srcDisplay != dstDisplay {
		curProj = dstDisplay
	}
	sidebar, status, err := s.buildSidebarPayload(p, curProj, curSess)
	if err != nil {
		writeJSON(w, status, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	writeJSON(w, http.StatusOK, sidebar)
}
