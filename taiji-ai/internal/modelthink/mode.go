package modelthink

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ActiveMode is the label painted beside a model name.
// A chat template that names a mode wins. Otherwise card reports the model's own default.
func ActiveMode(modelsDir, name string, card func(model string) string) string {
	if mode := ModeForName(modelsDir, name); mode != "" {
		return mode
	}
	if card == nil {
		return ""
	}
	tag := OllamaModel(modelsDir, name)
	if tag == "" {
		return ""
	}
	return strings.TrimSpace(card(tag))
}

// ThinkingValues is the ordered list of thinking steps a model declares.
// A chat template that names steps wins. Otherwise card reports the model's own values.
func ThinkingValues(modelsDir, name string, card func(model string) []string) []string {
	if values := valuesForName(modelsDir, name); len(values) > 0 {
		return values
	}
	if card == nil {
		return nil
	}
	tag := OllamaModel(modelsDir, name)
	if tag == "" {
		return nil
	}
	return append([]string(nil), card(tag)...)
}

func valuesForName(modelsDir, name string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	path, err := resolveGGUF(modelsDir, name)
	if err != nil || path == "" {
		return nil
	}
	parsed, err := readGGUF(path)
	if err != nil || !parsed.known || len(parsed.values) == 0 {
		return nil
	}
	return append([]string(nil), parsed.values...)
}

// OllamaModel maps a display name to the tag stored beside the GGUF.
func OllamaModel(modelsDir, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if tag := manifestTag(modelsDir, name); tag != "" {
		return tag
	}
	if strings.Contains(name, ":") {
		return name
	}
	return ""
}

func manifestTag(modelsDir, name string) string {
	if strings.TrimSpace(modelsDir) == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(modelsDir, "ollama", "manifest.json"))
	if err != nil {
		return ""
	}
	var manifest map[string]string
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return ""
	}
	keys := []string{name, "ollama/" + name, "ollama/" + name + ".gguf"}
	for _, key := range keys {
		if tag := strings.TrimSpace(manifest[key]); tag != "" {
			return tag
		}
	}
	return ""
}

// FetchThinkingLabel reads the active thinking level from a local model card.
func FetchThinkingLabel(baseURL, model string) string {
	payload := fetchThinkingPayload(baseURL, model)
	if payload == nil {
		return ""
	}
	return labelFromThinking(payload)
}

// FetchThinkingValues reads thinking.values from a local model card.
// JSON booleans use the same labels as the active mode: false is "off", true is "on".
// String steps are kept as the model wrote them, in the model's order.
func FetchThinkingValues(baseURL, model string) []string {
	payload := fetchThinkingPayload(baseURL, model)
	if payload == nil {
		return nil
	}
	return valuesFromThinking(payload)
}

func fetchThinkingPayload(baseURL, model string) []byte {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	model = strings.TrimSpace(model)
	if baseURL == "" || model == "" {
		return nil
	}
	body, err := json.Marshal(map[string]string{"model": model})
	if err != nil {
		return nil
	}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/show", bytes.NewReader(body))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil
	}
	return payload
}

func labelFromThinking(payload []byte) string {
	var body struct {
		Thinking json.RawMessage `json:"thinking"`
	}
	if err := json.Unmarshal(payload, &body); err != nil || len(body.Thinking) == 0 || string(body.Thinking) == "null" {
		return ""
	}
	var card struct {
		Default json.RawMessage `json:"default"`
	}
	if err := json.Unmarshal(body.Thinking, &card); err != nil || len(card.Default) == 0 || string(card.Default) == "null" {
		return ""
	}
	var flag bool
	if err := json.Unmarshal(card.Default, &flag); err == nil {
		if flag {
			return "on"
		}
		return "off"
	}
	var text string
	if err := json.Unmarshal(card.Default, &text); err == nil {
		return strings.TrimSpace(text)
	}
	return ""
}

func valuesFromThinking(payload []byte) []string {
	var body struct {
		Thinking json.RawMessage `json:"thinking"`
	}
	if err := json.Unmarshal(payload, &body); err != nil || len(body.Thinking) == 0 || string(body.Thinking) == "null" {
		return nil
	}
	var card struct {
		Values []json.RawMessage `json:"values"`
	}
	if err := json.Unmarshal(body.Thinking, &card); err != nil {
		return nil
	}
	var out []string
	for _, raw := range card.Values {
		label, ok := thinkingLevelLabel(raw)
		if !ok {
			continue
		}
		out = append(out, label)
	}
	return out
}

func thinkingLevelLabel(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	var flag bool
	if err := json.Unmarshal(raw, &flag); err == nil {
		if flag {
			return "on", true
		}
		return "off", true
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		text = strings.TrimSpace(text)
		if text == "" {
			return "", false
		}
		return text, true
	}
	return "", false
}

// ModeForName reports the thinking mode stored in a local GGUF chat template.
// The result is "off", "on", or empty when the file does not name a mode.
func ModeForName(modelsDir, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	path, err := resolveGGUF(modelsDir, name)
	if err != nil || path == "" {
		return ""
	}
	levels, err := readGGUF(path)
	if err != nil {
		return ""
	}
	return levels.mode()
}

type levels struct {
	values []string
	def    string
	known  bool
}

func (l levels) mode() string {
	if !l.known {
		return ""
	}
	if l.def == "off" || l.def == "on" {
		return l.def
	}
	if len(l.values) == 1 && l.values[0] == "on" {
		return "on"
	}
	return ""
}

func inspectTemplate(template string) levels {
	low := strings.ToLower(template)
	if strings.Contains(low, "enable_thinking") {
		return levels{values: []string{"off", "on"}, def: thinkingDefault(low), known: true}
	}
	if templateForcesThinking(low) {
		return levels{values: []string{"on"}, def: "on", known: true}
	}
	return levels{}
}

func thinkingDefault(low string) string {
	rest := low
	for {
		i := strings.Index(rest, "enable_thinking")
		if i < 0 {
			return ""
		}
		window := rest[i:]
		if len(window) > 160 {
			window = window[:160]
		}
		if def := defaultInWindow(compactTemplate(window)); def != "" {
			return def
		}
		rest = rest[i+len("enable_thinking"):]
	}
}

func compactTemplate(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\n', '\t', '\r':
			return -1
		default:
			return r
		}
	}, s)
}

func defaultInWindow(compact string) string {
	type hit struct {
		at  int
		val string
	}
	var hits []hit
	for _, spec := range []struct {
		needle string
		val    string
	}{
		{"default(false)", "off"},
		{"=false", "off"},
		{"elsefalse", "off"},
		{"default(true)", "on"},
		{"=true", "on"},
		{"elsetrue", "on"},
	} {
		if i := strings.Index(compact, spec.needle); i >= 0 {
			hits = append(hits, hit{at: i, val: spec.val})
		}
	}
	if len(hits) == 0 {
		return ""
	}
	best := hits[0]
	for _, h := range hits[1:] {
		if h.at < best.at {
			best = h
		}
	}
	return best.val
}

func templateForcesThinking(low string) bool {
	for _, marker := range []string{"<think>", "<|think|>", "<|start_thinking|>", "<|content_thinking|>"} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

func resolveGGUF(modelsDir, query string) (string, error) {
	if info, err := os.Stat(query); err == nil && info.Mode().IsRegular() {
		return query, nil
	}
	if strings.TrimSpace(modelsDir) == "" {
		return "", nil
	}
	if _, err := os.Stat(modelsDir); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	var matches []string
	err := filepath.WalkDir(modelsDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".gguf") {
			return nil
		}
		rel, relErr := filepath.Rel(modelsDir, path)
		if relErr != nil {
			return nil
		}
		if modelNameMatch(filepath.ToSlash(rel), query) {
			matches = append(matches, path)
		}
		return nil
	})
	if err != nil || len(matches) != 1 {
		return "", err
	}
	return matches[0], nil
}

func modelNameMatch(rel, query string) bool {
	rel = filepath.ToSlash(rel)
	query = filepath.ToSlash(strings.TrimSpace(query))
	base := filepath.Base(rel)
	trimmed := strings.TrimPrefix(rel, "ollama/")
	for _, candidate := range []string{
		rel,
		base,
		strings.TrimSuffix(base, ".gguf"),
		strings.TrimSuffix(strings.ToLower(base), ".gguf"),
		trimmed,
		strings.TrimSuffix(trimmed, ".gguf"),
	} {
		if candidate == query {
			return true
		}
	}
	return false
}

func readGGUF(path string) (levels, error) {
	f, err := os.Open(path)
	if err != nil {
		return levels{}, err
	}
	defer f.Close()
	template, err := readChatTemplate(f)
	if err != nil {
		return levels{}, fmt.Errorf("read gguf %s: %w", path, err)
	}
	return inspectTemplate(template), nil
}

func readChatTemplate(r io.Reader) (string, error) {
	magic := make([]byte, 4)
	if _, err := io.ReadFull(r, magic); err != nil {
		return "", err
	}
	if string(magic) != "GGUF" {
		return "", fmt.Errorf("not a gguf file")
	}
	version, err := readU32(r)
	if err != nil {
		return "", err
	}
	if version < 2 {
		return "", fmt.Errorf("unsupported gguf version %d", version)
	}
	if _, err = readU64(r); err != nil {
		return "", err
	}
	nKV, err := readU64(r)
	if err != nil {
		return "", err
	}
	const maxKV = 1 << 20
	if nKV > maxKV {
		return "", fmt.Errorf("too many metadata entries")
	}
	var template string
	for i := uint64(0); i < nKV; i++ {
		key, err := readGGUFString(r)
		if err != nil {
			return "", err
		}
		typ, err := readU32(r)
		if err != nil {
			return "", err
		}
		isArray := false
		elem := typ
		var count uint64 = 1
		if typ == ggufTypeArray {
			isArray = true
			elem, err = readU32(r)
			if err != nil {
				return "", err
			}
			count, err = readU64(r)
			if err != nil {
				return "", err
			}
		}
		capture := key == "tokenizer.chat_template" && elem == ggufTypeString
		value, err := readMetaValue(r, elem, isArray, count, capture)
		if err != nil {
			return "", err
		}
		if capture {
			template = value
		}
	}
	return template, nil
}

const (
	ggufTypeString = 8
	ggufTypeArray  = 9
)

func readMetaValue(r io.Reader, elem uint32, isArray bool, count uint64, captureStrings bool) (string, error) {
	if !isArray {
		count = 1
	}
	const maxCount = 1 << 20
	if count > maxCount {
		return "", fmt.Errorf("array too large")
	}
	var parts []string
	for i := uint64(0); i < count; i++ {
		if elem == ggufTypeString && captureStrings {
			s, err := readGGUFString(r)
			if err != nil {
				return "", err
			}
			parts = append(parts, s)
			continue
		}
		if err := skipGGUFValue(r, elem); err != nil {
			return "", err
		}
	}
	return strings.Join(parts, "\n"), nil
}

func skipGGUFValue(r io.Reader, typ uint32) error {
	switch typ {
	case 0, 1, 7:
		_, err := readExactly(r, 1)
		return err
	case 2, 3:
		_, err := readExactly(r, 2)
		return err
	case 4, 5, 6:
		_, err := readExactly(r, 4)
		return err
	case ggufTypeString:
		_, err := readGGUFString(r)
		return err
	case 10, 11, 12:
		_, err := readExactly(r, 8)
		return err
	case ggufTypeArray:
		elem, err := readU32(r)
		if err != nil {
			return err
		}
		n, err := readU64(r)
		if err != nil {
			return err
		}
		const maxCount = 1 << 20
		if n > maxCount {
			return fmt.Errorf("array too large")
		}
		for i := uint64(0); i < n; i++ {
			if err := skipGGUFValue(r, elem); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported gguf type %d", typ)
	}
}

func readGGUFString(r io.Reader) (string, error) {
	n, err := readU64(r)
	if err != nil {
		return "", err
	}
	const maxString = 32 << 20
	if n > maxString {
		return "", fmt.Errorf("string too large")
	}
	buf, err := readExactly(r, int(n))
	if err != nil {
		return "", err
	}
	return string(buf), nil
}

func readU32(r io.Reader) (uint32, error) {
	buf, err := readExactly(r, 4)
	if err != nil {
		return 0, err
	}
	return uint32(buf[0]) | uint32(buf[1])<<8 | uint32(buf[2])<<16 | uint32(buf[3])<<24, nil
}

func readU64(r io.Reader) (uint64, error) {
	buf, err := readExactly(r, 8)
	if err != nil {
		return 0, err
	}
	var v uint64
	for i := 0; i < 8; i++ {
		v |= uint64(buf[i]) << (8 * i)
	}
	return v, nil
}

func readExactly(r io.Reader, n int) ([]byte, error) {
	buf := make([]byte, n)
	_, err := io.ReadFull(r, buf)
	return buf, err
}
