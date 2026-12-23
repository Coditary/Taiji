package web

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/coditary/taiji/internal/stt"
)

const maxSTTUploadBytes = 25 << 20

func (s *Server) handleSTTStatus(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.rt == nil || s.rt.Config == nil {
		writeJSON(w, http.StatusServiceUnavailable, APIError{Error: "runtime not ready", Code: "unavailable"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	status, err := stt.Status(ctx, s.rt.Config)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: err.Error(), Code: "stt_status"})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleSTTTranscribe(w http.ResponseWriter, r *http.Request) {
	if s == nil || s.rt == nil || s.rt.Config == nil {
		writeJSON(w, http.StatusServiceUnavailable, APIError{Error: "runtime not ready", Code: "unavailable"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSTTUploadBytes+512<<10)
	if err := r.ParseMultipartForm(maxSTTUploadBytes + 512<<10); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "too large") || strings.Contains(err.Error(), "request body too large") {
			writeJSON(w, http.StatusRequestEntityTooLarge, APIError{Error: "audio exceeds 25 MB limit", Code: "too_large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, APIError{Error: "invalid multipart upload", Code: "bad_request"})
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "missing audio file", Code: "bad_request"})
		return
	}
	defer file.Close()
	if hdr.Size == 0 {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "empty audio file", Code: "bad_request"})
		return
	}
	if hdr.Size > maxSTTUploadBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, APIError{Error: "audio exceeds 25 MB limit", Code: "too_large"})
		return
	}

	ext := filepath.Ext(hdr.Filename)
	if ext == "" {
		ext = ".wav"
	}
	tmp, err := os.CreateTemp("", "taiji-stt-*"+ext)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, APIError{Error: "temp file", Code: "internal"})
		return
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	written, err := io.Copy(tmp, io.LimitReader(file, maxSTTUploadBytes+1))
	_ = tmp.Close()
	if err != nil {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "could not read audio", Code: "bad_request"})
		return
	}
	if written == 0 {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "empty audio file", Code: "bad_request"})
		return
	}
	if written > maxSTTUploadBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, APIError{Error: "audio exceeds 25 MB limit", Code: "too_large"})
		return
	}

	cfgCopy := *s.rt.Config
	sttCfg := cfgCopy.ResolvedSTT()
	if lang := strings.TrimSpace(r.FormValue("language")); lang != "" {
		sttCfg.Language = lang
		cfgCopy.STT = sttCfg
	}

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	text, backend, driver, err := stt.TranscribeFileDetailed(ctx, &cfgCopy, tmpPath)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, APIError{Error: err.Error(), Code: "stt_failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"text":    text,
		"backend": backend,
		"driver":  driver,
	})
}
