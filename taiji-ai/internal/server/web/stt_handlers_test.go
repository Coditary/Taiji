package web

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coditary/taiji/internal/session"
)

func TestSettingsSTTDriversAreDynamicNotHardcoded(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	srv.rt.Config.Wuji.Endpoint = "127.0.0.1:1"
	srv.rt.Config.Wuji.WujiRoot = filepath.Join(root, "no-wuji")

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	q := "project_root=" + filepath.Clean(root) + "&session_id=" + sess.State.ID
	resp, err := http.Get(ts.URL + "/api/v1/settings?" + q)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var settings WebSettings
	if err := json.NewDecoder(resp.Body).Decode(&settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.STTDriverOptions) == 2 && settings.STTDriverOptions[0] == "" && settings.STTDriverOptions[1] == "llama" && settings.STTDriversError == "" {
		t.Fatalf("hardcoded driver options still used: %#v", settings.STTDriverOptions)
	}
	if settings.STTActiveBackend == "" {
		t.Fatal("stt_active_backend missing")
	}
}

func TestSettingsApplyManualSTTBackendFields(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body, _ := json.Marshal(map[string]any{
		"scope":           "chat",
		"project_root":    root,
		"session_id":      sess.State.ID,
		"stt_enabled":     true,
		"stt_backend":     "openai_compat",
		"stt_base_url":    "http://127.0.0.1:8080/v1",
		"stt_api_key_env": "OPENAI_API_KEY",
		"stt_command":     "whisper-cli -f {audio}",
		"stt_model":       "whisper-1",
	})
	resp, err := http.Post(ts.URL+"/api/v1/settings", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("apply status=%d body=%s", resp.StatusCode, raw)
	}

	q := "project_root=" + filepath.Clean(root) + "&session_id=" + sess.State.ID
	resp, err = http.Get(ts.URL + "/api/v1/settings?" + q)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var settings WebSettings
	if err := json.NewDecoder(resp.Body).Decode(&settings); err != nil {
		t.Fatal(err)
	}
	if settings.STTBackend != "openai_compat" || settings.STTBaseURL != "http://127.0.0.1:8080/v1" {
		t.Fatalf("backend=%q url=%q", settings.STTBackend, settings.STTBaseURL)
	}
	if settings.STTAPIKeyEnv != "OPENAI_API_KEY" || settings.STTCommand != "whisper-cli -f {audio}" {
		t.Fatalf("env=%q command=%q", settings.STTAPIKeyEnv, settings.STTCommand)
	}
	raw, _ := json.Marshal(settings)
	if strings.Contains(string(raw), "sk-") {
		t.Fatalf("possible secret in settings: %s", raw)
	}
}

func postSettings(t *testing.T, tsURL, root, sessionID string, body map[string]any) {
	t.Helper()
	body["scope"] = "chat"
	body["project_root"] = root
	body["session_id"] = sessionID
	raw, _ := json.Marshal(body)
	resp, err := http.Post(tsURL+"/api/v1/settings", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		got, _ := io.ReadAll(resp.Body)
		t.Fatalf("apply status=%d body=%s", resp.StatusCode, got)
	}
}

func getChatSettings(t *testing.T, tsURL, root, sessionID string) WebSettings {
	t.Helper()
	q := "project_root=" + filepath.Clean(root) + "&session_id=" + sessionID
	resp, err := http.Get(tsURL + "/api/v1/settings?" + q)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var settings WebSettings
	if err := json.NewDecoder(resp.Body).Decode(&settings); err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestSettingsApplySTTDriverAndModelWithoutEnabledFlag(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	postSettings(t, ts.URL, root, sess.State.ID, map[string]any{
		"stt_driver": "llama",
		"stt_model":  "gemma4:e2b",
	})
	got := getChatSettings(t, ts.URL, root, sess.State.ID)
	if got.STTDriver != "llama" || got.STTModel != "gemma4:e2b" {
		t.Fatalf("driver=%q model=%q", got.STTDriver, got.STTModel)
	}

	postSettings(t, ts.URL, root, sess.State.ID, map[string]any{
		"stt_driver":  "whisper-local",
		"stt_model":   "tiny",
		"stt_quality": "careful",
	})
	got = getChatSettings(t, ts.URL, root, sess.State.ID)
	if got.STTDriver != "whisper-local" || got.STTModel != "tiny" || got.STTQuality != "careful" {
		t.Fatalf("driver=%q model=%q quality=%q", got.STTDriver, got.STTModel, got.STTQuality)
	}
}

func TestSettingsClearSTTConnectionFields(t *testing.T) {
	srv, root := newTestServer(t)
	sess, err := session.New(root, "", "dummy", "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	postSettings(t, ts.URL, root, sess.State.ID, map[string]any{
		"stt_backend":     "openai_compat",
		"stt_base_url":    "http://127.0.0.1:8080/v1",
		"stt_api_key_env": "OPENAI_API_KEY",
		"stt_command":     "whisper-cli -f {audio}",
		"stt_driver":      "llama",
	})
	postSettings(t, ts.URL, root, sess.State.ID, map[string]any{
		"stt_base_url":    "",
		"stt_api_key_env": "",
		"stt_command":     "",
		"stt_driver":      "",
	})
	got := getChatSettings(t, ts.URL, root, sess.State.ID)
	if got.STTBaseURL != "" || got.STTAPIKeyEnv != "" || got.STTCommand != "" || got.STTDriver != "" {
		t.Fatalf("cleared fields remain: url=%q env=%q command=%q driver=%q", got.STTBaseURL, got.STTAPIKeyEnv, got.STTCommand, got.STTDriver)
	}

	postSettings(t, ts.URL, root, sess.State.ID, map[string]any{
		"stt_base_url": "http://127.0.0.1:9090/v1",
	})
	postSettings(t, ts.URL, root, sess.State.ID, map[string]any{
		"stt_command": "",
	})
	got = getChatSettings(t, ts.URL, root, sess.State.ID)
	if got.STTBaseURL != "http://127.0.0.1:9090/v1" {
		t.Fatalf("omitted base_url was cleared: %q", got.STTBaseURL)
	}
}

func TestChatOnlySettingsHideActiveSTTBackend(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	srv.rt.Config.STT.Backend = "command"
	srv.rt.Config.STT.Command = "whisper-cli -f {audio}"
	h := srv.Handler()

	doReq(t, h, http.MethodPost, "/api/v1/admin/users", "127.0.0.1:9", CreateUserRequest{
		Username: "bob", Password: "secret", Role: RoleUser,
	}, nil)
	cookie := sessionCookieFromRecorder(doReq(t, h, http.MethodPost, "/api/v1/auth/login", "192.168.1.20:9", LoginRequest{
		Username: "bob", Password: "secret",
	}, nil))
	createdRR := doReq(t, h, http.MethodPost, "/api/v1/sessions", "192.168.1.20:9", CreateSessionRequest{
		ProjectRoot: userWorkspaceAlias,
		Provider:    "capture",
	}, cookie)
	if createdRR.Code != http.StatusOK && createdRR.Code != http.StatusCreated {
		t.Fatalf("create session status=%d body=%s", createdRR.Code, createdRR.Body.String())
	}
	var created CreateSessionResponse
	if err := json.NewDecoder(createdRR.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	rr := doReq(t, h, http.MethodGet, "/api/v1/settings?project_root="+url.QueryEscape(userWorkspaceAlias)+"&session_id="+created.SessionID, "192.168.1.20:9", nil, cookie)
	if rr.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var got WebSettings
	if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.STTActiveBackend != "" {
		t.Fatalf("chat-only active backend leaked: %q", got.STTActiveBackend)
	}
}

func TestPersonalSettingsExposeClientSTTAndHideHostFieldsFromUsers(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	srv.rt.Config.STT.Quality = "balanced"
	srv.rt.Config.STT.SampleRate = 22050
	srv.rt.Config.STT.Backend = "command"
	srv.rt.Config.STT.Command = "whisper-cli -f {audio}"
	h := srv.Handler()

	adminRR := doReq(t, h, http.MethodGet, "/api/v1/settings/personal", "127.0.0.1:9", nil, nil)
	if adminRR.Code != http.StatusOK {
		t.Fatalf("admin personal get status=%d body=%s", adminRR.Code, adminRR.Body.String())
	}
	var admin WebSettings
	if err := json.NewDecoder(adminRR.Body).Decode(&admin); err != nil {
		t.Fatal(err)
	}
	if !admin.STTEnabled || admin.STTLanguage == "" {
		t.Fatalf("admin client STT missing: enabled=%v language=%q", admin.STTEnabled, admin.STTLanguage)
	}
	if admin.STTQuality != "balanced" || admin.STTSampleRate != 22050 {
		t.Fatalf("admin quality=%q sample_rate=%d", admin.STTQuality, admin.STTSampleRate)
	}

	doReq(t, h, http.MethodPost, "/api/v1/admin/users", "127.0.0.1:9", CreateUserRequest{
		Username: "alice", Password: "secret", Role: RoleUser,
	}, nil)
	userCookie := sessionCookieFromRecorder(doReq(t, h, http.MethodPost, "/api/v1/auth/login", "192.168.1.20:9", LoginRequest{
		Username: "alice", Password: "secret",
	}, nil))
	userRR := doReq(t, h, http.MethodGet, "/api/v1/settings/personal", "192.168.1.20:9", nil, userCookie)
	if userRR.Code != http.StatusOK {
		t.Fatalf("user personal get status=%d body=%s", userRR.Code, userRR.Body.String())
	}
	var user WebSettings
	if err := json.NewDecoder(userRR.Body).Decode(&user); err != nil {
		t.Fatal(err)
	}
	if user.STTBackend != "" || user.STTCommand != "" || user.STTBaseURL != "" || user.STTAPIKeyEnv != "" || user.STTDriver != "" {
		t.Fatalf("host STT leaked to user: backend=%q command=%q url=%q env=%q driver=%q",
			user.STTBackend, user.STTCommand, user.STTBaseURL, user.STTAPIKeyEnv, user.STTDriver)
	}
	if user.STTQuality != "balanced" || user.STTSampleRate != 22050 {
		t.Fatalf("user quality=%q sample_rate=%d", user.STTQuality, user.STTSampleRate)
	}
}

func TestSTTStatusEndpoint(t *testing.T) {
	srv, root := newTestServer(t)
	helper := filepath.Join(t.TempDir(), "stt.sh")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\necho status-ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv.rt.Config.Wuji.Endpoint = "127.0.0.1:1"
	srv.rt.Config.Wuji.WujiRoot = filepath.Join(root, "no-wuji")
	srv.rt.Config.STT.Backend = "auto"
	srv.rt.Config.STT.Command = helper

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/stt/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if payload["active_backend"] != "command" {
		t.Fatalf("active_backend=%v", payload["active_backend"])
	}
}

func TestSTTTranscribeCommandSuccessAndCleansTemp(t *testing.T) {
	srv, _ := newTestServer(t)
	helper := filepath.Join(t.TempDir(), "stt.sh")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\necho transcribed-ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv.rt.Config.STT.Backend = "command"
	srv.rt.Config.STT.Command = helper

	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "clip.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("RIFFDATA")); err != nil {
		t.Fatal(err)
	}
	_ = mw.WriteField("language", "en")
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/stt/transcribe", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, raw)
	}
	var out struct {
		Text    string `json:"text"`
		Backend string `json:"backend"`
		Driver  string `json:"driver"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Text != "transcribed-ok" || out.Backend != "command" {
		t.Fatalf("response=%+v", out)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestSTTTranscribeConvertsBrowserWebMToWAV(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg required to synthesize browser webm")
	}
	srv, _ := newTestServer(t)
	helper := filepath.Join(t.TempDir(), "stt.sh")
	script := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  *.wav|*.WAV) ;;\n" +
		"  *) echo \"expected wav, got $1\" >&2; exit 1 ;;\n" +
		"esac\n" +
		"hdr=$(dd if=\"$1\" bs=4 count=1 2>/dev/null)\n" +
		"if [ \"$hdr\" != \"RIFF\" ]; then echo \"not wav: $hdr\" >&2; exit 1; fi\n" +
		"echo webm-converted\n"
	if err := os.WriteFile(helper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	srv.rt.Config.STT.Backend = "command"
	srv.rt.Config.STT.Command = helper + " {audio}"

	dir := t.TempDir()
	wav := filepath.Join(dir, "clip.wav")
	webm := filepath.Join(dir, "clip.webm")
	cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=0.3",
		"-ac", "1", "-ar", "16000", wav)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg wav: %v (%s)", err, out)
	}
	cmd = exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-i", wav, webm)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg webm: %v (%s)", err, out)
	}
	raw, err := os.ReadFile(webm)
	if err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body := multipartBody(t, "file", "speech.webm", raw)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/stt/transcribe", body.body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", body.contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d body=%s", resp.StatusCode, got)
	}
	if !strings.Contains(string(got), "webm-converted") {
		t.Fatalf("body=%s", got)
	}
	entries, err := os.ReadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestSTTTranscribeRejectsEmptyOversizedAndUnauth(t *testing.T) {
	srv, _, _ := newUserTestServer(t)
	h := srv.Handler()

	empty := multipartBody(t, "file", "empty.wav", nil)
	rr := doMultipart(t, h, "/api/v1/stt/transcribe", "127.0.0.1:9", empty)
	if rr.Code == http.StatusOK {
		t.Fatalf("empty file accepted: %s", rr.Body.String())
	}

	big := multipartBody(t, "file", "big.wav", bytes.Repeat([]byte("a"), 25<<20+1))
	rr = doMultipart(t, h, "/api/v1/stt/transcribe", "127.0.0.1:9", big)
	if rr.Code != http.StatusRequestEntityTooLarge && rr.Code != http.StatusBadRequest {
		t.Fatalf("oversized status=%d body=%s", rr.Code, rr.Body.String())
	}

	okBody := multipartBody(t, "file", "clip.wav", []byte("RIFF"))
	rr = doMultipart(t, h, "/api/v1/stt/transcribe", "192.168.1.20:9", okBody)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status=%d body=%s", rr.Code, rr.Body.String())
	}
}

type multipartPayload struct {
	body        *bytes.Buffer
	contentType string
}

func multipartBody(t *testing.T, field, filename string, data []byte) multipartPayload {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 0 {
		if _, err := fw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return multipartPayload{body: &buf, contentType: mw.FormDataContentType()}
}

func doMultipart(t *testing.T, h http.Handler, target, remoteAddr string, payload multipartPayload) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, payload.body)
	req.RemoteAddr = remoteAddr
	req.Header.Set("Content-Type", payload.contentType)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}
