package bench

import "time"

// Task describes one self-contained coding benchmark task executed inside an
// isolated temporary git repository.
type Task struct {
	ID            string            `json:"id"`
	Category      string            `json:"category"` // bugfix | refactor | feature | multi-file | hard-* | brutal-*
	Summary       string            `json:"summary"`
	Prompt        string            `json:"prompt"`
	VerifyCmd     string            `json:"verify_cmd"`
	VerifyTimeout time.Duration     `json:"-"`
	ExpectedFiles []string          `json:"expected_files"`
	Files         map[string]string `json:"-"`
	// HiddenFiles are NOT written into the agent's workspace during execution.
	// They are injected only during final grading right before VerifyCmd runs,
	// preventing agents from overfitting or cheating visible tests.
	HiddenFiles map[string]string `json:"-"`
}

// DefaultTasks returns the 10-task regression benchmark suite spanning bug fixes,
// small refactors, new features with unit tests, and multi-file edits.
func DefaultTasks() []Task {
	return []Task{
		{
			ID:            "bugfix-off-by-one",
			Category:      "bugfix",
			Summary:       "Fix 1-indexed pagination slice off-by-one bug",
			Prompt:        "Fix the off-by-one pagination bug in paginate.go so all tests in paginate_test.go pass. Pages are 1-indexed (page 1 starts at index 0).",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"paginate.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/paginate\n\ngo 1.22\n",
				"paginate.go": `package paginate

// Page returns the 1-indexed page of items with size pageSize.
func Page(items []string, page, pageSize int) []string {
	if page < 1 || pageSize < 1 || len(items) == 0 {
		return nil
	}
	start := page * pageSize
	if start >= len(items) {
		return nil
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}
`,
				"paginate_test.go": `package paginate

import (
	"reflect"
	"testing"
)

func TestPage(t *testing.T) {
	items := []string{"a", "b", "c", "d", "e"}
	if got := Page(items, 1, 2); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("page 1 = %v, want [a b]", got)
	}
	if got := Page(items, 2, 2); !reflect.DeepEqual(got, []string{"c", "d"}) {
		t.Fatalf("page 2 = %v, want [c d]", got)
	}
	if got := Page(items, 3, 2); !reflect.DeepEqual(got, []string{"e"}) {
		t.Fatalf("page 3 = %v, want [e]", got)
	}
	if got := Page(items, 4, 2); got != nil {
		t.Fatalf("page 4 = %v, want nil", got)
	}
}
`,
			},
		},
		{
			ID:            "bugfix-nil-deref",
			Category:      "bugfix",
			Summary:       "Fix nil pointer dereference in config merge",
			Prompt:        "Fix the nil pointer panic in merge.go when base or override is nil so all tests in merge_test.go pass.",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"merge.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/merge\n\ngo 1.22\n",
				"merge.go": `package merge

type Config struct {
	Host    string
	Port    int
	Timeout int
}

// Merge returns a merged copy of base and override without panicking on nil inputs.
func Merge(base, override *Config) Config {
	out := *base
	if override.Host != "" {
		out.Host = override.Host
	}
	if override.Port != 0 {
		out.Port = override.Port
	}
	if override.Timeout != 0 {
		out.Timeout = override.Timeout
	}
	return out
}
`,
				"merge_test.go": `package merge

import "testing"

func TestMergeNilSafety(t *testing.T) {
	got := Merge(nil, &Config{Host: "127.0.0.1", Port: 8080})
	if got.Host != "127.0.0.1" || got.Port != 8080 {
		t.Fatalf("Merge(nil, override) = %+v", got)
	}
	got = Merge(&Config{Host: "localhost", Port: 9000}, nil)
	if got.Host != "localhost" || got.Port != 9000 {
		t.Fatalf("Merge(base, nil) = %+v", got)
	}
	got = Merge(nil, nil)
	if got != (Config{}) {
		t.Fatalf("Merge(nil, nil) = %+v, want zero Config", got)
	}
}
`,
			},
		},
		{
			ID:            "bugfix-race-map",
			Category:      "bugfix",
			Summary:       "Fix concurrent map read/write data race",
			Prompt:        "Fix the concurrent map access data race in store.go so `go test -race ./...` passes cleanly.",
			VerifyCmd:     "go test -race -v ./...",
			ExpectedFiles: []string{"store.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/store\n\ngo 1.22\n",
				"store.go": `package store

type Store struct {
	data map[string]int
}

func New() *Store {
	return &Store{data: make(map[string]int)}
}

func (s *Store) Inc(key string) {
	s.data[key]++
}

func (s *Store) Get(key string) int {
	return s.data[key]
}
`,
				"store_test.go": `package store

import (
	"sync"
	"testing"
)

func TestStoreConcurrent(t *testing.T) {
	s := New()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				s.Inc("hits")
				_ = s.Get("hits")
			}
		}()
	}
	wg.Wait()
	if got := s.Get("hits"); got != 3200 {
		t.Fatalf("hits = %d, want 3200", got)
	}
}
`,
			},
		},
		{
			ID:            "bugfix-error-wrap",
			Category:      "bugfix",
			Summary:       "Preserve sentinel error wrapping with %w",
			Prompt:        "Fix loader.go so callers can match ErrNotFound with errors.Is while preserving contextual error messages. Ensure all tests pass.",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"loader.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/loader\n\ngo 1.22\n",
				"loader.go": `package loader

import (
	"errors"
	"fmt"
)

var ErrNotFound = errors.New("item not found")

func Lookup(items map[string]string, key string) (string, error) {
	v, ok := items[key]
	if !ok {
		return "", fmt.Errorf("lookup %q: %v", key, ErrNotFound)
	}
	return v, nil
}
`,
				"loader_test.go": `package loader

import (
	"errors"
	"strings"
	"testing"
)

func TestLookupWrapsSentinel(t *testing.T) {
	_, err := Lookup(map[string]string{"a": "1"}, "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected errors.Is(err, ErrNotFound), got %v", err)
	}
	if !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected key in error message, got %q", err.Error())
	}
}
`,
			},
		},
		{
			ID:            "refactor-extract-helper",
			Category:      "refactor",
			Summary:       "Fix and unify email/username normalization helper",
			Prompt:        "Refactor normalize.go to normalize whitespace and case consistently for both NormalizeEmail and NormalizeHandle (trim spaces, lowercase, and strip leading '@' for handles) so all tests pass.",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"normalize.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/normalize\n\ngo 1.22\n",
				"normalize.go": `package normalize

import "strings"

func NormalizeEmail(raw string) string {
	return strings.TrimSpace(raw)
}

func NormalizeHandle(raw string) string {
	return strings.TrimSpace(raw)
}
`,
				"normalize_test.go": `package normalize

import "testing"

func TestNormalize(t *testing.T) {
	if got := NormalizeEmail("  Alice@Example.COM \n"); got != "alice@example.com" {
		t.Fatalf("NormalizeEmail = %q", got)
	}
	if got := NormalizeHandle("  @@Bob_Dev  "); got != "bob_dev" {
		t.Fatalf("NormalizeHandle = %q", got)
	}
}
`,
			},
		},
		{
			ID:            "refactor-kv-parser",
			Category:      "refactor",
			Summary:       "Fix key=value parser for comments, spaces, and values containing '='",
			Prompt:        "Fix ParseKV in kv.go so it skips blank lines and '#' comments, trims whitespace around keys and values, and preserves '=' characters inside values (e.g. token=abc=def). All tests must pass.",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"kv.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/kv\n\ngo 1.22\n",
				"kv.go": `package kv

import "strings"

func ParseKV(input string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(input, "\n") {
		parts := strings.Split(line, "=")
		if len(parts) == 2 {
			out[parts[0]] = parts[1]
		}
	}
	return out
}
`,
				"kv_test.go": `package kv

import (
	"reflect"
	"testing"
)

func TestParseKV(t *testing.T) {
	raw := "# comment\n\n host = localhost \ntoken=abc=def==\n# another=ignored\nport=8080\n"
	got := ParseKV(raw)
	want := map[string]string{
		"host":  "localhost",
		"token": "abc=def==",
		"port":  "8080",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseKV = %#v, want %#v", got, want)
	}
}
`,
			},
		},
		{
			ID:            "feature-lru-cache",
			Category:      "feature",
			Summary:       "Implement bounded LRU cache eviction",
			Prompt:        "Implement the bounded LRU cache in lru.go (Get refreshes recency, Put updates existing keys or evicts the least-recently-used key when capacity is exceeded) so all tests in lru_test.go pass.",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"lru.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/lru\n\ngo 1.22\n",
				"lru.go": `package lru

// Cache is a bounded least-recently-used key-value cache.
type Cache struct {
	cap   int
	items map[string]string
}

func New(capacity int) *Cache {
	return &Cache{
		cap:   capacity,
		items: make(map[string]string),
	}
}

func (c *Cache) Get(key string) (string, bool) {
	v, ok := c.items[key]
	return v, ok
}

func (c *Cache) Put(key, value string) {
	c.items[key] = value
}

func (c *Cache) Len() int {
	return len(c.items)
}
`,
				"lru_test.go": `package lru

import "testing"

func TestLRUEviction(t *testing.T) {
	c := New(2)
	c.Put("a", "1")
	c.Put("b", "2")
	if v, ok := c.Get("a"); !ok || v != "1" {
		t.Fatalf("expected a=1, got %q %v", v, ok)
	}
	// 'b' is now least recently used; inserting 'c' should evict 'b'.
	c.Put("c", "3")
	if c.Len() != 2 {
		t.Fatalf("len = %d, want 2", c.Len())
	}
	if _, ok := c.Get("b"); ok {
		t.Fatalf("expected b to be evicted")
	}
	if v, ok := c.Get("a"); !ok || v != "1" {
		t.Fatalf("expected a to remain, got %q %v", v, ok)
	}
	if v, ok := c.Get("c"); !ok || v != "3" {
		t.Fatalf("expected c=3, got %q %v", v, ok)
	}
	// Updating existing key should not evict.
	c.Put("c", "33")
	if v, ok := c.Get("c"); !ok || v != "33" || c.Len() != 2 {
		t.Fatalf("update failed: v=%q ok=%v len=%d", v, ok, c.Len())
	}
}
`,
			},
		},
		{
			ID:            "feature-retry-context",
			Category:      "feature",
			Summary:       "Implement context-aware retry helper",
			Prompt:        "Implement Do in retry.go so it retries fn up to maxAttempts times while respecting ctx cancellation between attempts and returning the last error if all attempts fail. All tests in retry_test.go must pass.",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"retry.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/retry\n\ngo 1.22\n",
				"retry.go": `package retry

import (
	"context"
	"time"
)

// Do runs fn up to maxAttempts times, waiting delay between failed attempts,
// and stops immediately if ctx is cancelled.
func Do(ctx context.Context, maxAttempts int, delay time.Duration, fn func() error) error {
	return fn()
}
`,
				"retry_test.go": `package retry

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDoSucceedsOnThirdAttempt(t *testing.T) {
	attempts := 0
	err := Do(context.Background(), 4, 2*time.Millisecond, func() error {
		attempts++
		if attempts < 3 {
			return errors.New("transient")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("attempts = %d, want 3", attempts)
	}
}

func TestDoStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	err := Do(ctx, 5, 50*time.Millisecond, func() error {
		attempts++
		cancel()
		return errors.New("boom")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if attempts != 1 {
		t.Fatalf("expected 1 attempt before cancel, got %d", attempts)
	}
}
`,
			},
		},
		{
			ID:            "feature-cli-flag-parse",
			Category:      "feature",
			Summary:       "Add CSV tag deduplication and sorting",
			Prompt:        "Implement ParseTags in tags.go: split comma-separated tags, trim spaces, lowercase, drop empty entries, deduplicate, and return them sorted alphabetically. Ensure all tests pass.",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"tags.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/tags\n\ngo 1.22\n",
				"tags.go": `package tags

// ParseTags parses a comma-separated tag list into unique sorted lowercase tags.
func ParseTags(raw string) []string {
	return nil
}
`,
				"tags_test.go": `package tags

import (
	"reflect"
	"testing"
)

func TestParseTags(t *testing.T) {
	got := ParseTags(" Go,  cli , go, , TUI,cli ")
	want := []string{"cli", "go", "tui"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseTags = %v, want %v", got, want)
	}
	if got := ParseTags(" , , "); len(got) != 0 {
		t.Fatalf("empty input = %v, want empty", got)
	}
}
`,
			},
		},
		{
			ID:            "multi-file-interface-update",
			Category:      "multi-file",
			Summary:       "Add Name() method across Formatter interface and two implementations",
			Prompt:        "Update formatter.go, json_fmt.go, and text_fmt.go so the Formatter interface includes `Name() string` (returning \"json\" for JSONFormatter and \"text\" for TextFormatter) and Describe(f Formatter, v string) returns `<name>: <formatted>`. All tests must pass.",
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"formatter.go", "json_fmt.go", "text_fmt.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/fmtmulti\n\ngo 1.22\n",
				"formatter.go": `package fmtmulti

type Formatter interface {
	Format(v string) string
}

func Describe(f Formatter, v string) string {
	return f.Format(v)
}
`,
				"json_fmt.go": `package fmtmulti

import "fmt"

type JSONFormatter struct{}

func (JSONFormatter) Format(v string) string {
	return fmt.Sprintf("%q", v)
}
`,
				"text_fmt.go": `package fmtmulti

type TextFormatter struct{}

func (TextFormatter) Format(v string) string {
	return v
}
`,
				"formatter_test.go": `package fmtmulti

import "testing"

func TestDescribeFormatters(t *testing.T) {
	var jf Formatter = JSONFormatter{}
	var tf Formatter = TextFormatter{}

	if got := Describe(jf, "hi"); got != "json: \"hi\"" {
		t.Fatalf("Describe(json) = %q, want %q", got, "json: \"hi\"")
	}
	if got := Describe(tf, "hi"); got != "text: hi" {
		t.Fatalf("Describe(text) = %q, want %q", got, "text: hi")
	}
}
`,
			},
		},
	}
}
