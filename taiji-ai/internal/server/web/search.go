package web

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	taijicfg "github.com/coditary/taiji/internal/config"
	"github.com/coditary/taiji/internal/session"
)

type searchResponse struct {
	Query string                    `json:"query"`
	Hits  []session.GlobalSearchHit `json:"hits"`
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	p := principalFromContext(r.Context())
	query := r.URL.Query().Get("q")
	currentSession := strings.TrimSpace(r.URL.Query().Get("current_session"))
	limit := 40
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 100 {
			limit = n
		}
	}

	providerModels := map[string]string{}
	if s.rt != nil && s.rt.Config != nil {
		for id, pc := range s.rt.Config.Providers {
			if m := strings.TrimSpace(pc.Model); m != "" {
				providerModels[id] = m
			}
		}
	}

	var roots []session.SearchRoot
	if p.IsChatOnlyUser() {
		diskRoot, displayRoot, err := s.resolveWorkspaceRoot(p, "", true)
		if err != nil {
			writeJSON(w, http.StatusForbidden, APIError{Error: err.Error(), Code: "forbidden"})
			return
		}
		roots = append(roots, session.SearchRoot{
			DiskRoot:       diskRoot,
			DisplayRoot:    displayRoot,
			GroupName:      "CHATS",
			Domain:         "chats",
			ProviderModels: providerModels,
		})
	} else {
		if uRoot, err := s.userWorkspaceRoot(adminChatUserID(p)); err == nil && strings.TrimSpace(uRoot) != "" {
			roots = append(roots, session.SearchRoot{
				DiskRoot:       uRoot,
				DisplayRoot:    userWorkspaceAlias,
				GroupName:      "CHATS",
				Domain:         "chats",
				ProviderModels: providerModels,
			})
		}
		curRoot := ""
		if s.rt != nil && s.rt.Config != nil {
			curRoot = filepath.Clean(strings.TrimSpace(s.rt.Config.Root))
		}
		if folders, err := taijicfg.VisibleFolders(curRoot); err == nil {
			for _, f := range folders {
				roots = append(roots, session.SearchRoot{
					DiskRoot:       f.Root,
					DisplayRoot:    f.Root,
					GroupName:      f.Name,
					Domain:         "folders",
					ProviderModels: providerModels,
				})
			}
		}
		if projects, err := taijicfg.VisibleProjects(curRoot); err == nil {
			for _, proj := range projects {
				roots = append(roots, session.SearchRoot{
					DiskRoot:       proj.Root,
					DisplayRoot:    proj.Root,
					GroupName:      proj.Name,
					Domain:         "projects",
					ProviderModels: providerModels,
				})
			}
		}
	}

	hits, err := session.SearchAll(roots, query, currentSession, nil, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "internal"})
		return
	}
	if hits == nil {
		hits = []session.GlobalSearchHit{}
	}
	writeJSON(w, http.StatusOK, searchResponse{Query: query, Hits: hits})
}
