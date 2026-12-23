package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/coditary/taiji/internal/config"
)

type createWorkspaceProjectRequest struct {
	Name        string                          `json:"name"`
	Description string                          `json:"description,omitempty"`
	Folders     []string                        `json:"folders,omitempty"`
	Settings    config.WorkspaceProjectSettings `json:"settings,omitempty"`
}

type updateWorkspaceProjectRequest struct {
	Name        *string                          `json:"name,omitempty"`
	Description *string                          `json:"description,omitempty"`
	Settings    *config.WorkspaceProjectSettings `json:"settings,omitempty"`
}

type workspaceProjectFolderRequest struct {
	Path string `json:"path"`
}

func defaultWorkspaceProjectsPath(usersPath string) string {
	trimmed := strings.TrimSpace(usersPath)
	if trimmed == "" {
		return config.DefaultWorkspaceProjectsPath("")
	}
	return filepath.Join(filepath.Dir(trimmed), "workspace_projects.json")
}

func writeProjectError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, APIError{Code: code, Error: msg})
}

func (s *Server) canAccessProject(p Principal, proj config.WorkspaceProject) bool {
	if p.IsAdmin() {
		return true
	}
	owner := p.OwnerKey()
	return owner != "" && proj.OwnerID == owner
}

func (s *Server) validateProjectFolders(p Principal, folders []string) error {
	if p.IsAdmin() {
		return nil
	}
	pol := p.Policy
	for _, f := range folders {
		trimmed := strings.TrimSpace(f)
		if trimmed == "" {
			continue
		}
		if !IsFolderAllowed(trimmed, pol.Resources.Folders) {
			return errors.New("folder is not allowed by your group policy: " + trimmed)
		}
	}
	return nil
}

func (s *Server) handleWorkspaceProjectsList(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated {
		writeProjectError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	list := s.projects.ListForUser(p.OwnerKey(), p.IsAdmin())
	writeJSON(w, http.StatusOK, map[string]any{"projects": list})
}

func (s *Server) handleWorkspaceProjectsCreate(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated {
		writeProjectError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	if !p.IsAdmin() && !p.Policy.Capabilities.Projects.Create {
		writeProjectError(w, http.StatusForbidden, "forbidden", "creating projects is not allowed by your group policy")
		return
	}
	var req createWorkspaceProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeProjectError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
		return
	}
	if err := s.validateProjectFolders(p, req.Folders); err != nil {
		writeProjectError(w, http.StatusForbidden, "forbidden", err.Error())
		return
	}
	proj, err := s.projects.Create(config.WorkspaceProject{
		Name:        req.Name,
		Description: req.Description,
		OwnerID:     p.OwnerKey(),
		Folders:     req.Folders,
		Settings:    req.Settings,
	})
	if err != nil {
		writeProjectError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, proj)
}

func (s *Server) handleWorkspaceProjectsGet(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated {
		writeProjectError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	proj, ok := s.projects.Get(r.PathValue("projectId"))
	if !ok {
		writeProjectError(w, http.StatusNotFound, "not_found", "project not found")
		return
	}
	if !s.canAccessProject(p, proj) {
		writeProjectError(w, http.StatusForbidden, "forbidden", "forbidden")
		return
	}
	writeJSON(w, http.StatusOK, proj)
}

func (s *Server) handleWorkspaceProjectsUpdate(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated {
		writeProjectError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id := r.PathValue("projectId")
	existing, ok := s.projects.Get(id)
	if !ok {
		writeProjectError(w, http.StatusNotFound, "not_found", "project not found")
		return
	}
	if !s.canAccessProject(p, existing) {
		writeProjectError(w, http.StatusForbidden, "forbidden", "forbidden")
		return
	}
	var req updateWorkspaceProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeProjectError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
		return
	}
	updated, err := s.projects.Update(id, func(proj *config.WorkspaceProject) error {
		if req.Name != nil {
			proj.Name = *req.Name
		}
		if req.Description != nil {
			proj.Description = *req.Description
		}
		if req.Settings != nil {
			proj.Settings = *req.Settings
		}
		return nil
	})
	if err != nil {
		writeProjectError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleWorkspaceProjectsDelete(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated {
		writeProjectError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id := r.PathValue("projectId")
	existing, ok := s.projects.Get(id)
	if !ok {
		writeProjectError(w, http.StatusNotFound, "not_found", "project not found")
		return
	}
	if !s.canAccessProject(p, existing) {
		writeProjectError(w, http.StatusForbidden, "forbidden", "forbidden")
		return
	}
	if !p.IsAdmin() && !p.Policy.Capabilities.Projects.DeleteOwn {
		writeProjectError(w, http.StatusForbidden, "forbidden", "deleting projects is not allowed by your group policy")
		return
	}
	if err := s.projects.Delete(id); err != nil {
		writeProjectError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleWorkspaceProjectsAddFolder(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated {
		writeProjectError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id := r.PathValue("projectId")
	existing, ok := s.projects.Get(id)
	if !ok {
		writeProjectError(w, http.StatusNotFound, "not_found", "project not found")
		return
	}
	if !s.canAccessProject(p, existing) {
		writeProjectError(w, http.StatusForbidden, "forbidden", "forbidden")
		return
	}
	var req workspaceProjectFolderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeProjectError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
		return
	}
	if err := s.validateProjectFolders(p, []string{req.Path}); err != nil {
		writeProjectError(w, http.StatusForbidden, "forbidden", err.Error())
		return
	}
	updated, err := s.projects.AddFolder(id, req.Path)
	if err != nil {
		writeProjectError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleWorkspaceProjectsRemoveFolder(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	if !p.Authenticated {
		writeProjectError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	id := r.PathValue("projectId")
	existing, ok := s.projects.Get(id)
	if !ok {
		writeProjectError(w, http.StatusNotFound, "not_found", "project not found")
		return
	}
	if !s.canAccessProject(p, existing) {
		writeProjectError(w, http.StatusForbidden, "forbidden", "forbidden")
		return
	}
	var req workspaceProjectFolderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeProjectError(w, http.StatusBadRequest, "bad_request", "invalid JSON")
		return
	}
	updated, err := s.projects.RemoveFolder(id, req.Path)
	if err != nil {
		writeProjectError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}
