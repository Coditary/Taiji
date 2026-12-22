package bench

// HardTasks returns a 6-task suite of harder multi-file coding challenges designed
// to stress-test agent planning, multi-file navigation, concurrency, error handling,
// and iterative debugging across both local 16GB and frontier models.
func HardTasks() []Task {
	return []Task{
		{
			ID:       "hard-dag-scheduler",
			Category: "hard-concurrency",
			Summary:  "Fix concurrent DAG scheduler with bounded workers, cycle detection, and fail-fast cancellation",
			Prompt: `Fix the DAG task scheduler in graph.go and scheduler.go so all tests in scheduler_test.go pass with -race.
Requirements:
1. Validate all dependencies up front: return ErrUnknownDep if any node references a missing dependency, and ErrCycle if the graph contains a cycle.
2. Execute independent nodes concurrently up to maxConcurrency workers (if maxConcurrency <= 0, default to 1), never exceeding maxConcurrency running tasks at once, while strictly respecting dependency order (all deps finish before a node starts).
3. On the first node error (or parent ctx cancellation), cancel a derived context passed to all running tasks (fail-fast) and return that error without leaking goroutines or racing.`,
			VerifyCmd:     "go test -race -v ./...",
			ExpectedFiles: []string{"graph.go", "scheduler.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/dag\n\ngo 1.22\n",
				"graph.go": `package dag

import (
	"context"
	"errors"
)

var (
	ErrCycle      = errors.New("dependency cycle detected")
	ErrUnknownDep = errors.New("unknown dependency")
)

type Node struct {
	ID   string
	Deps []string
	Run  func(ctx context.Context) error
}
`,
				"scheduler.go": `package dag

import "context"

// Execute runs all nodes in topological order with at most maxConcurrency running in parallel.
func Execute(ctx context.Context, nodes []Node, maxConcurrency int) error {
	for _, n := range nodes {
		if n.Run != nil {
			if err := n.Run(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}
`,
				"scheduler_test.go": `package dag

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDiamondOrderAndConcurrencyBound(t *testing.T) {
	var mu sync.Mutex
	done := map[string]bool{}
	var running atomic.Int32
	var peak atomic.Int32

	track := func(id string, deps []string, sleep time.Duration) Node {
		return Node{
			ID:   id,
			Deps: deps,
			Run: func(ctx context.Context) error {
				mu.Lock()
				for _, d := range deps {
					if !done[d] {
						mu.Unlock()
						return errors.New("dependency not done: " + d)
					}
				}
				mu.Unlock()

				cur := running.Add(1)
				for {
					prev := peak.Load()
					if cur <= prev || peak.CompareAndSwap(prev, cur) {
						break
					}
				}
				time.Sleep(sleep)
				running.Add(-1)

				mu.Lock()
				done[id] = true
				mu.Unlock()
				return nil
			},
		}
	}

	// Intentionally unordered input: D before B/C before A.
	nodes := []Node{
		track("D", []string{"B", "C", "E"}, 10*time.Millisecond),
		track("B", []string{"A"}, 35*time.Millisecond),
		track("C", []string{"A"}, 35*time.Millisecond),
		track("E", []string{"A"}, 35*time.Millisecond),
		track("A", nil, 10*time.Millisecond),
	}

	if err := Execute(context.Background(), nodes, 2); err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if p := peak.Load(); p != 2 {
		t.Fatalf("expected peak concurrency == 2, got %d", p)
	}
	if len(done) != 5 {
		t.Fatalf("expected all 5 nodes done, got %d", len(done))
	}
}

func TestCycleDetection(t *testing.T) {
	nodes := []Node{
		{ID: "A", Deps: []string{"C"}},
		{ID: "B", Deps: []string{"A"}},
		{ID: "C", Deps: []string{"B"}},
	}
	err := Execute(context.Background(), nodes, 2)
	if !errors.Is(err, ErrCycle) {
		t.Fatalf("expected ErrCycle, got %v", err)
	}
}

func TestUnknownDependency(t *testing.T) {
	nodes := []Node{
		{ID: "A", Deps: []string{"missing"}},
	}
	err := Execute(context.Background(), nodes, 2)
	if !errors.Is(err, ErrUnknownDep) {
		t.Fatalf("expected ErrUnknownDep, got %v", err)
	}
}

func TestFailFastCancelsSiblings(t *testing.T) {
	sentinel := errors.New("boom")
	var cancelled atomic.Bool
	var downstreamRan atomic.Bool

	nodes := []Node{
		{
			ID: "fail",
			Run: func(ctx context.Context) error {
				time.Sleep(15 * time.Millisecond)
				return sentinel
			},
		},
		{
			ID: "slow",
			Run: func(ctx context.Context) error {
				select {
				case <-ctx.Done():
					cancelled.Store(true)
					return ctx.Err()
				case <-time.After(2 * time.Second):
					return nil
				}
			},
		},
		{
			ID:   "after",
			Deps: []string{"fail"},
			Run: func(ctx context.Context) error {
				downstreamRan.Store(true)
				return nil
			},
		},
	}

	start := time.Now()
	err := Execute(context.Background(), nodes, 2)
	elapsed := time.Since(start)
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	if !cancelled.Load() {
		t.Fatal("expected sibling task context to be cancelled on failure")
	}
	if downstreamRan.Load() {
		t.Fatal("downstream task must not run after failed dependency")
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("fail-fast took too long: %v", elapsed)
	}
}
`,
			},
		},
		{
			ID:       "hard-wal-recovery",
			Category: "hard-storage",
			Summary:  "Fix framed WAL KV store: torn-tail recovery, mid-file corruption detection, tombstones, and atomic compaction",
			Prompt: `Fix the write-ahead log KV store across codec.go, wal.go, and store.go so all tests in store_test.go pass.
Requirements:
1. Record wire format in codec.go: [4-byte big-endian CRC32 IEEE over op+keyLen+valLen+key+val][1-byte op: OpSet=1, OpDel=2][4-byte keyLen][4-byte valLen][key][val].
2. On Open/recovery in wal.go:
   - Replay all valid records in order.
   - If EOF is reached mid-record (a torn write at the tail of the file), truncate the WAL file to the last valid record offset and succeed with all prior records intact.
   - If a complete record has an invalid CRC32 checksum, return ErrCorruptWAL (do NOT silently drop corrupted complete records).
3. In store.go:
   - Delete(key) must append an OpDel tombstone record to the WAL so deleted keys stay deleted after Close+Open.
   - Compact() must rewrite a clean WAL containing only live keys atomically (via temp file + rename) and reopen the active WAL handle so subsequent writes continue working and the file shrinks.`,
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"codec.go", "wal.go", "store.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/walstore\n\ngo 1.22\n",
				"codec.go": `package walstore

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
)

const (
	OpSet byte = 1
	OpDel byte = 2
)

var ErrCorruptWAL = errors.New("corrupt WAL record")

type Record struct {
	Op    byte
	Key   string
	Value []byte
}

func EncodeRecord(r Record) []byte {
	payload := make([]byte, 1+4+4+len(r.Key)+len(r.Value))
	payload[0] = r.Op
	binary.BigEndian.PutUint32(payload[1:5], uint32(len(r.Key)))
	binary.BigEndian.PutUint32(payload[5:9], uint32(len(r.Value)))
	copy(payload[9:9+len(r.Key)], r.Key)
	copy(payload[9+len(r.Key):], r.Value)

	frame := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(frame[0:4], crc32.ChecksumIEEE(payload))
	copy(frame[4:], payload)
	return frame
}

func DecodeRecord(r io.Reader) (Record, int64, error) {
	var hdr [13]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Record{}, 0, err
	}
	wantCRC := binary.BigEndian.Uint32(hdr[0:4])
	op := hdr[4]
	kLen := binary.BigEndian.Uint32(hdr[5:9])
	vLen := binary.BigEndian.Uint32(hdr[9:13])

	body := make([]byte, int(kLen)+int(vLen))
	if _, err := io.ReadFull(r, body); err != nil {
		return Record{}, 0, err
	}
	// Bug: does not verify CRC32 checksum!
	_ = wantCRC
	return Record{
		Op:    op,
		Key:   string(body[:kLen]),
		Value: body[kLen:],
	}, int64(13 + len(body)), nil
}
`,
				"wal.go": `package walstore

import (
	"errors"
	"io"
	"os"
)

type WAL struct {
	path string
	f    *os.File
}

func OpenWAL(path string) (*WAL, []Record, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, nil, err
	}
	var records []Record
	for {
		rec, _, err := DecodeRecord(f)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			_ = f.Close()
			return nil, nil, err
		}
		records = append(records, rec)
	}
	return &WAL{path: path, f: f}, records, nil
}

func (w *WAL) Append(r Record) error {
	_, err := w.f.Write(EncodeRecord(r))
	return err
}

func (w *WAL) Close() error {
	if w.f == nil {
		return nil
	}
	return w.f.Close()
}
`,
				"store.go": `package walstore

import "sync"

type Store struct {
	mu   sync.Mutex
	path string
	wal  *WAL
	data map[string][]byte
}

func Open(path string) (*Store, error) {
	w, records, err := OpenWAL(path)
	if err != nil {
		return nil, err
	}
	data := make(map[string][]byte)
	for _, r := range records {
		if r.Op == OpSet {
			data[r.Key] = append([]byte(nil), r.Value...)
		}
	}
	return &Store{path: path, wal: w, data: data}, nil
}

func (s *Store) Put(key string, val []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.wal.Append(Record{Op: OpSet, Key: key, Value: val}); err != nil {
		return err
	}
	s.data[key] = append([]byte(nil), val...)
	return nil
}

func (s *Store) Get(key string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[key]
	if !ok {
		return nil, false
	}
	return append([]byte(nil), v...), true
}

func (s *Store) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

func (s *Store) Compact() error {
	return nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wal.Close()
}
`,
				"store_test.go": `package walstore

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPutDeleteReopen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "data.wal")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("a", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := s.Put("b", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	s2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()

	if _, ok := s2.Get("a"); ok {
		t.Fatal("expected deleted key 'a' to stay deleted after reopen")
	}
	if v, ok := s2.Get("b"); !ok || string(v) != "two" {
		t.Fatalf("expected b=two, got %q ok=%v", string(v), ok)
	}
}

func TestTornTailRecoveryAndSubsequentWrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "torn.wal")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Put("k1", []byte("v1"))
	_ = s.Put("k2", []byte("v2"))
	_ = s.Close()

	// Append a truncated record at EOF simulating crash mid-write.
	raw := EncodeRecord(Record{Op: OpSet, Key: "k3", Value: []byte("partial-value")})
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(raw[:len(raw)-5]); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	s2, err := Open(p)
	if err != nil {
		t.Fatalf("expected torn tail to recover cleanly, got err: %v", err)
	}
	if v, ok := s2.Get("k1"); !ok || string(v) != "v1" {
		t.Fatalf("missing k1: %q %v", string(v), ok)
	}
	if v, ok := s2.Get("k2"); !ok || string(v) != "v2" {
		t.Fatalf("missing k2: %q %v", string(v), ok)
	}
	if _, ok := s2.Get("k3"); ok {
		t.Fatal("torn record k3 should not be present")
	}
	// Subsequent write after truncation must succeed and survive another reopen.
	if err := s2.Put("k4", []byte("v4")); err != nil {
		t.Fatal(err)
	}
	_ = s2.Close()

	s3, err := Open(p)
	if err != nil {
		t.Fatalf("reopen after post-recovery write failed: %v", err)
	}
	defer s3.Close()
	if v, ok := s3.Get("k4"); !ok || string(v) != "v4" {
		t.Fatalf("expected k4=v4, got %q %v", string(v), ok)
	}
}

func TestMidFileCorruptionFails(t *testing.T) {
	p := filepath.Join(t.TempDir(), "corrupt.wal")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Put("k1", []byte("hello"))
	_ = s.Put("k2", []byte("world"))
	_ = s.Close()

	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	// Flip a byte inside the first record's value.
	data[14] ^= 0xff
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}

	_, err = Open(p)
	if !errors.Is(err, ErrCorruptWAL) {
		t.Fatalf("expected ErrCorruptWAL, got %v", err)
	}
}

func TestCompactionShrinksAndPreservesState(t *testing.T) {
	p := filepath.Join(t.TempDir(), "compact.wal")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("x"), 256)
	for i := 0; i < 30; i++ {
		if err := s.Put("hot", big); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Put("temp", big)
	_ = s.Delete("temp")
	_ = s.Put("keep", []byte("final"))

	beforeInfo, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Compact(); err != nil {
		t.Fatalf("Compact failed: %v", err)
	}
	afterInfo, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if afterInfo.Size() >= beforeInfo.Size()/2 {
		t.Fatalf("expected compacted WAL to shrink significantly: before=%d after=%d", beforeInfo.Size(), afterInfo.Size())
	}
	if err := s.Put("post", []byte("ok")); err != nil {
		t.Fatalf("Put after Compact failed: %v", err)
	}
	_ = s.Close()

	s2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if _, ok := s2.Get("temp"); ok {
		t.Fatal("deleted key returned after compaction")
	}
	if v, ok := s2.Get("keep"); !ok || string(v) != "final" {
		t.Fatalf("keep mismatch: %q %v", string(v), ok)
	}
	if v, ok := s2.Get("post"); !ok || string(v) != "ok" {
		t.Fatalf("post mismatch: %q %v", string(v), ok)
	}
}
`,
			},
		},
		{
			ID:       "hard-expr-parser",
			Category: "hard-parser",
			Summary:  "Fix operator precedence/associativity and add built-in function calls across lexer, parser, and evaluator",
			Prompt: `Fix the arithmetic expression engine across token.go, lexer.go, parser.go, and eval.go so all tests in eval_test.go pass.
Requirements:
1. Operator precedence (highest to lowest): parentheses/calls/literals > power '^' (right-associative: 2^3^2 == 512) > unary '-' (so -2^2 == -4, (-2)^2 == 4, 2^-3 == 0.125, --5 == 5) > '*' '/' > '+' '-'.
2. Support built-in functions with comma-separated expression arguments: abs(x) (1 arg), min(a, b, ...) (>=1 arg), max(a, b, ...) (>=1 arg). Unknown functions or wrong arity must return an error.
3. Return ErrDivByZero on division by zero and ErrUndefinedVar on unknown variables.`,
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"token.go", "lexer.go", "parser.go", "eval.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/expr\n\ngo 1.22\n",
				"token.go": `package expr

type TokenKind int

const (
	TokEOF TokenKind = iota
	TokNumber
	TokIdent
	TokPlus
	TokMinus
	TokStar
	TokSlash
	TokCaret
	TokLParen
	TokRParen
	TokComma
)

type Token struct {
	Kind TokenKind
	Text string
}
`,
				"lexer.go": `package expr

import (
	"fmt"
	"unicode"
)

func Lex(src string) ([]Token, error) {
	var out []Token
	i := 0
	for i < len(src) {
		ch := src[i]
		if unicode.IsSpace(rune(ch)) {
			i++
			continue
		}
		switch ch {
		case '+':
			out = append(out, Token{Kind: TokPlus, Text: "+"})
			i++
		case '-':
			out = append(out, Token{Kind: TokMinus, Text: "-"})
			i++
		case '*':
			out = append(out, Token{Kind: TokStar, Text: "*"})
			i++
		case '/':
			out = append(out, Token{Kind: TokSlash, Text: "/"})
			i++
		case '^':
			out = append(out, Token{Kind: TokCaret, Text: "^"})
			i++
		case '(':
			out = append(out, Token{Kind: TokLParen, Text: "("})
			i++
		case ')':
			out = append(out, Token{Kind: TokRParen, Text: ")"})
			i++
		default:
			if unicode.IsDigit(rune(ch)) || ch == '.' {
				start := i
				for i < len(src) && (unicode.IsDigit(rune(src[i])) || src[i] == '.') {
					i++
				}
				out = append(out, Token{Kind: TokNumber, Text: src[start:i]})
				continue
			}
			if unicode.IsLetter(rune(ch)) || ch == '_' {
				start := i
				for i < len(src) && (unicode.IsLetter(rune(src[i])) || unicode.IsDigit(rune(src[i])) || src[i] == '_') {
					i++
				}
				out = append(out, Token{Kind: TokIdent, Text: src[start:i]})
				continue
			}
			return nil, fmt.Errorf("unexpected character %q", ch)
		}
	}
	out = append(out, Token{Kind: TokEOF})
	return out, nil
}
`,
				"parser.go": `package expr

import (
	"fmt"
	"strconv"
)

type Node interface{ isNode() }

type NumberNode struct{ Value float64 }
type VarNode struct{ Name string }
type UnaryNode struct {
	Op   TokenKind
	Expr Node
}
type BinaryNode struct {
	Op          TokenKind
	Left, Right Node
}

func (NumberNode) isNode() {}
func (VarNode) isNode()    {}
func (UnaryNode) isNode()  {}
func (BinaryNode) isNode() {}

type parser struct {
	tokens []Token
	pos    int
}

func Parse(src string) (Node, error) {
	toks, err := Lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: toks}
	node, err := p.parseAdd()
	if err != nil {
		return nil, err
	}
	if p.peek().Kind != TokEOF {
		return nil, fmt.Errorf("unexpected trailing token %q", p.peek().Text)
	}
	return node, nil
}

func (p *parser) peek() Token { return p.tokens[p.pos] }
func (p *parser) next() Token { t := p.tokens[p.pos]; p.pos++; return t }

func (p *parser) parseAdd() (Node, error) {
	left, err := p.parseMul()
	if err != nil {
		return nil, err
	}
	for p.peek().Kind == TokPlus || p.peek().Kind == TokMinus {
		op := p.next().Kind
		right, err := p.parseMul()
		if err != nil {
			return nil, err
		}
		left = BinaryNode{Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseMul() (Node, error) {
	left, err := p.parsePow()
	if err != nil {
		return nil, err
	}
	for p.peek().Kind == TokStar || p.peek().Kind == TokSlash {
		op := p.next().Kind
		right, err := p.parsePow()
		if err != nil {
			return nil, err
		}
		left = BinaryNode{Op: op, Left: left, Right: right}
	}
	return left, nil
}

// Bug: parses '^' left-associatively and binds unary tighter than '^'.
func (p *parser) parsePow() (Node, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.peek().Kind == TokCaret {
		op := p.next().Kind
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = BinaryNode{Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseUnary() (Node, error) {
	if p.peek().Kind == TokMinus {
		op := p.next().Kind
		sub, err := p.parsePrimary()
		if err != nil {
			return nil, err
		}
		return UnaryNode{Op: op, Expr: sub}, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (Node, error) {
	t := p.next()
	switch t.Kind {
	case TokNumber:
		v, err := strconv.ParseFloat(t.Text, 64)
		if err != nil {
			return nil, err
		}
		return NumberNode{Value: v}, nil
	case TokIdent:
		return VarNode{Name: t.Text}, nil
	case TokLParen:
		n, err := p.parseAdd()
		if err != nil {
			return nil, err
		}
		if p.next().Kind != TokRParen {
			return nil, fmt.Errorf("missing closing parenthesis")
		}
		return n, nil
	default:
		return nil, fmt.Errorf("unexpected token %q", t.Text)
	}
}
`,
				"eval.go": `package expr

import (
	"errors"
	"fmt"
	"math"
)

var (
	ErrDivByZero    = errors.New("division by zero")
	ErrUndefinedVar = errors.New("undefined variable")
)

func Eval(src string, vars map[string]float64) (float64, error) {
	node, err := Parse(src)
	if err != nil {
		return 0, err
	}
	return evalNode(node, vars)
}

func evalNode(n Node, vars map[string]float64) (float64, error) {
	switch v := n.(type) {
	case NumberNode:
		return v.Value, nil
	case VarNode:
		val, ok := vars[v.Name]
		if !ok {
			return 0, fmt.Errorf("%w: %s", ErrUndefinedVar, v.Name)
		}
		return val, nil
	case UnaryNode:
		sub, err := evalNode(v.Expr, vars)
		if err != nil {
			return 0, err
		}
		if v.Op == TokMinus {
			return -sub, nil
		}
		return sub, nil
	case BinaryNode:
		l, err := evalNode(v.Left, vars)
		if err != nil {
			return 0, err
		}
		r, err := evalNode(v.Right, vars)
		if err != nil {
			return 0, err
		}
		switch v.Op {
		case TokPlus:
			return l + r, nil
		case TokMinus:
			return l - r, nil
		case TokStar:
			return l * r, nil
		case TokSlash:
			if r == 0 {
				return 0, ErrDivByZero
			}
			return l / r, nil
		case TokCaret:
			return math.Pow(l, r), nil
		}
	}
	return 0, fmt.Errorf("unsupported node %T", n)
}
`,
				"eval_test.go": `package expr

import (
	"errors"
	"math"
	"testing"
)

func assertClose(t *testing.T, expr string, vars map[string]float64, want float64) {
	t.Helper()
	got, err := Eval(expr, vars)
	if err != nil {
		t.Fatalf("Eval(%q) error: %v", expr, err)
	}
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("Eval(%q) = %v, want %v", expr, got, want)
	}
}

func TestPrecedenceAndAssociativity(t *testing.T) {
	assertClose(t, "2^3^2", nil, 512)
	assertClose(t, "-2^2", nil, -4)
	assertClose(t, "(-2)^2", nil, 4)
	assertClose(t, "2^-3", nil, 0.125)
	assertClose(t, "--5", nil, 5)
	assertClose(t, "-2^3^2", nil, -512)
	assertClose(t, "10 - 2^3 + 4/2", nil, 4)
}

func TestBuiltinFunctions(t *testing.T) {
	vars := map[string]float64{"x": -7, "y": 3}
	assertClose(t, "abs(x)", vars, 7)
	assertClose(t, "min(10, 3, -2, 8)", nil, -2)
	assertClose(t, "max(2^3, abs(-10), 1+y*2)", vars, 10)
	assertClose(t, "-abs(-4) + max(1, 2^2)", nil, 0)

	if _, err := Eval("abs(1, 2)", nil); err == nil {
		t.Fatal("expected arity error for abs(1, 2)")
	}
	if _, err := Eval("min()", nil); err == nil {
		t.Fatal("expected arity error for min()")
	}
	if _, err := Eval("unknown(1)", nil); err == nil {
		t.Fatal("expected error for unknown function")
	}
}

func TestErrors(t *testing.T) {
	if _, err := Eval("10 / (3 - 3)", nil); !errors.Is(err, ErrDivByZero) {
		t.Fatalf("expected ErrDivByZero, got %v", err)
	}
	if _, err := Eval("x + 1", nil); !errors.Is(err, ErrUndefinedVar) {
		t.Fatalf("expected ErrUndefinedVar, got %v", err)
	}
}
`,
			},
		},
		{
			ID:       "hard-http-middleware",
			Category: "hard-http",
			Summary:  "Fix HTTP middleware chain order, StatusRecorder Flusher/header guards, panic recovery, and race-free IP rate limiter",
			Prompt: `Fix the HTTP middleware package across response.go, ratelimit.go, and middleware.go so all tests in middleware_test.go pass with -race.
Requirements:
1. response.go: StatusRecorder must default Status to http.StatusOK (200) on Write if WriteHeader wasn't called, ignore subsequent WriteHeader calls after the first, and implement http.Flusher forwarding to the underlying writer when supported.
2. ratelimit.go: TokenBucketLimiter must be thread-safe (no data races), extract client IP without port from r.RemoteAddr (net.SplitHostPort fallback to RemoteAddr), track independent buckets per IP with refill rate (tokens/sec) capped at Burst, using the injected clock.
3. middleware.go:
   - Chain(h, m1, m2) must execute m1 outermost -> m2 -> h (NOT reversed).
   - RequestID must preserve an existing non-empty X-Request-ID header from the request (and echo it on the response), generating a new ID only when absent.
   - Recover must catch panics, write HTTP 500, and prevent crashing the request.`,
			VerifyCmd:     "go test -race -v ./...",
			ExpectedFiles: []string{"response.go", "ratelimit.go", "middleware.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/httpmw\n\ngo 1.22\n",
				"response.go": `package httpmw

import "net/http"

type StatusRecorder struct {
	http.ResponseWriter
	Status int
}

func NewStatusRecorder(w http.ResponseWriter) *StatusRecorder {
	return &StatusRecorder{ResponseWriter: w}
}

func (sr *StatusRecorder) WriteHeader(code int) {
	sr.Status = code
	sr.ResponseWriter.WriteHeader(code)
}
`,
				"ratelimit.go": `package httpmw

import (
	"net/http"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

type TokenBucketLimiter struct {
	rate    float64
	burst   float64
	now     func() time.Time
	buckets map[string]*bucket
}

func NewTokenBucketLimiter(ratePerSec float64, burst int, now func() time.Time) *TokenBucketLimiter {
	if now == nil {
		now = time.Now
	}
	return &TokenBucketLimiter{
		rate:    ratePerSec,
		burst:   float64(burst),
		now:     now,
		buckets: make(map[string]*bucket),
	}
}

func (l *TokenBucketLimiter) Allow(remoteAddr string) bool {
	b, ok := l.buckets[remoteAddr]
	if !ok {
		b = &bucket{tokens: l.burst, last: l.now()}
		l.buckets[remoteAddr] = b
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (l *TokenBucketLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.Allow(r.RemoteAddr) {
			http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}
`,
				"middleware.go": `package httpmw

import (
	"fmt"
	"net/http"
	"sync/atomic"
)

type Middleware func(http.Handler) http.Handler

func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for _, mw := range mws {
		h = mw(h)
	}
	return h
}

var reqSeq atomic.Uint64

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := fmt.Sprintf("req-%d", reqSeq.Add(1))
		r.Header.Set("X-Request-ID", id)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r)
	})
}

func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}
`,
				"middleware_test.go": `package httpmw

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestChainOrder(t *testing.T) {
	var order []string
	mw := func(name string) Middleware {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				order = append(order, name+":before")
				next.ServeHTTP(w, r)
				order = append(order, name+":after")
			})
		}
	}
	h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		order = append(order, "handler")
	}), mw("m1"), mw("m2"))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	want := []string{"m1:before", "m2:before", "handler", "m2:after", "m1:after"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestStatusRecorder(t *testing.T) {
	rec := httptest.NewRecorder()
	sr := NewStatusRecorder(rec)
	_, _ = sr.Write([]byte("hello"))
	sr.WriteHeader(http.StatusInternalServerError) // must be ignored
	if sr.Status != http.StatusOK {
		t.Fatalf("Status = %d, want 200", sr.Status)
	}
	f, ok := any(sr).(http.Flusher)
	if !ok {
		t.Fatal("StatusRecorder must implement http.Flusher")
	}
	f.Flush()
	if !rec.Flushed {
		t.Fatal("Flush did not forward to underlying ResponseWriter")
	}
}

func TestRequestIDAndRecover(t *testing.T) {
	h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/panic" {
			panic("kaboom")
		}
		_, _ = w.Write([]byte(r.Header.Get("X-Request-ID")))
	}), RequestID, Recover)

	req := httptest.NewRequest("GET", "/ok", nil)
	req.Header.Set("X-Request-ID", "client-123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("X-Request-ID") != "client-123" || rec.Body.String() != "client-123" {
		t.Fatalf("did not preserve X-Request-ID: hdr=%q body=%q", rec.Header().Get("X-Request-ID"), rec.Body.String())
	}

	req2 := httptest.NewRequest("GET", "/panic", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on panic, got %d", rec2.Code)
	}
	if rec2.Header().Get("X-Request-ID") == "" {
		t.Fatal("expected generated X-Request-ID on panic response")
	}
}

func TestTokenBucketLimiterRefillIsolationAndRace(t *testing.T) {
	var mu sync.Mutex
	cur := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}
	advance := func(d time.Duration) {
		mu.Lock()
		cur = cur.Add(d)
		mu.Unlock()
	}

	lim := NewTokenBucketLimiter(2, 2, now)
	// Same IP across different ephemeral ports must share one bucket.
	if !lim.Allow("10.0.0.1:10001") || !lim.Allow("10.0.0.1:10002") {
		t.Fatal("first 2 requests should be allowed within burst")
	}
	if lim.Allow("10.0.0.1:10003") {
		t.Fatal("3rd request from same IP should be rate-limited")
	}
	// Different IP has its own bucket.
	if !lim.Allow("10.0.0.2:10001") {
		t.Fatal("different IP should be allowed")
	}
	// Advance 500ms at 2 req/s -> +1 token.
	advance(500 * time.Millisecond)
	if !lim.Allow("10.0.0.1:10004") {
		t.Fatal("expected 1 refilled token after 500ms")
	}
	if lim.Allow("10.0.0.1:10005") {
		t.Fatal("expected bucket empty again")
	}
	// Advance 10s -> capped at burst (2).
	advance(10 * time.Second)
	if !lim.Allow("10.0.0.1:1") || !lim.Allow("10.0.0.1:2") || lim.Allow("10.0.0.1:3") {
		t.Fatal("refill must be capped at burst=2")
	}

	// Concurrent stress test under -race.
	lim2 := NewTokenBucketLimiter(1, 5, now)
	var allowed atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if lim2.Allow("192.168.1.5:9999") {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != 5 {
		t.Fatalf("expected exactly 5 concurrent requests allowed, got %d", allowed.Load())
	}
}
`,
			},
		},
		{
			ID:       "hard-diff-patch",
			Category: "hard-algo",
			Summary:  "Implement atomic unified-diff multi-hunk patch applier with line drift search and CRLF preservation",
			Prompt: `Fix the unified diff parser and patch applier in parser.go and apply.go so all tests in patch_test.go pass.
Requirements:
1. parser.go: Parse unified diff hunks '@@ -oldStart[,oldCount] +newStart[,newCount] @@' (omitted count defaults to 1), collecting ' ' (context), '-' (delete), '+' (add) lines. Ignore '---'/'+++' file headers.
2. apply.go: Apply all hunks atomically to input content:
   - Track cumulative line-count deltas from earlier hunks.
   - If the expected old/context lines do not match at the exact computed start line, search nearby offsets (up to ±10 lines, closest offset first) for an exact match.
   - If ANY hunk cannot be matched, return original content unchanged and ErrHunkMismatch (never partially apply).
   - Preserve CRLF (\r\n) vs LF (\n) line endings and whether the input ended with a trailing newline.`,
			VerifyCmd:     "go test -v ./...",
			ExpectedFiles: []string{"parser.go", "apply.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/upatch\n\ngo 1.22\n",
				"parser.go": `package upatch

import (
	"errors"
	"strings"
)

var (
	ErrInvalidDiff  = errors.New("invalid unified diff")
	ErrHunkMismatch = errors.New("hunk context mismatch")
)

type HunkLine struct {
	Op   byte // ' ', '-', '+'
	Text string
}

type Hunk struct {
	OldStart int
	OldCount int
	NewStart int
	NewCount int
	Lines    []HunkLine
}

func ParseDiff(diffText string) ([]Hunk, error) {
	_ = strings.Split(diffText, "\n")
	return nil, ErrInvalidDiff
}
`,
				"apply.go": `package upatch

func Apply(original, diffText string) (string, error) {
	_, err := ParseDiff(diffText)
	if err != nil {
		return original, err
	}
	return original, nil
}
`,
				"patch_test.go": `package upatch

import (
	"errors"
	"testing"
)

func TestMultiHunkWithLineDelta(t *testing.T) {
	orig := "line1\nline2\nline3\nline4\nline5\nline6\nline7\nline8\n"
	diff := ` + "`" + `--- a/file.txt
+++ b/file.txt
@@ -2,2 +2,4 @@
 line2
+insertedA
+insertedB
 line3
@@ -6,3 +8,2 @@
 line6
-line7
 line8
` + "`" + `
	got, err := Apply(orig, diff)
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	want := "line1\nline2\ninsertedA\ninsertedB\nline3\nline4\nline5\nline6\nline8\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestDriftSearchAndOmittedCount(t *testing.T) {
	// Target block shifted down by +3 lines compared to hunk header.
	orig := "hdr1\nhdr2\nhdr3\na\nb\ntarget\nc\n"
	diff := ` + "`" + `@@ -3 +3,2 @@
-target
+replaced1
+replaced2
` + "`" + `
	got, err := Apply(orig, diff)
	if err != nil {
		t.Fatalf("Apply with drift failed: %v", err)
	}
	want := "hdr1\nhdr2\nhdr3\na\nb\nreplaced1\nreplaced2\nc\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestAtomicFailureDoesNotPartiallyApply(t *testing.T) {
	orig := "a\nb\nc\nd\n"
	diff := ` + "`" + `@@ -1,2 +1,2 @@
-a
+A
 b
@@ -3,2 +3,2 @@
-WRONG
+C
 d
` + "`" + `
	got, err := Apply(orig, diff)
	if !errors.Is(err, ErrHunkMismatch) {
		t.Fatalf("expected ErrHunkMismatch, got %v", err)
	}
	if got != orig {
		t.Fatalf("expected original content unchanged on failure, got %q", got)
	}
}

func TestPreserveCRLFAndNoTrailingNewline(t *testing.T) {
	orig := "one\r\ntwo\r\nthree"
	diff := ` + "`" + `@@ -1,3 +1,3 @@
 one
-two
+TWO
 three
` + "`" + `
	got, err := Apply(orig, diff)
	if err != nil {
		t.Fatalf("Apply CRLF failed: %v", err)
	}
	want := "one\r\nTWO\r\nthree"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
`,
			},
		},
		{
			ID:       "hard-pubsub-broker",
			Category: "hard-concurrency",
			Summary:  "Fix MQTT-style wildcard pub/sub broker with non-blocking drop-oldest ring buffer and race-free close",
			Prompt: `Fix the pub/sub broker across topic.go and broker.go so all tests in broker_test.go pass with -race.
Requirements:
1. topic.go: MatchTopic(pattern, topic string) bool for '/'-separated segments:
   - '+' matches exactly one segment.
   - '#' is only valid as the last segment of pattern (ValidatePattern returns ErrInvalidPattern otherwise) and matches zero or more remaining segments (so "sensors/#" matches "sensors", "sensors/t1", and "sensors/r1/t1").
2. broker.go:
   - Subscribe(pattern string, bufSize int) (*Subscription, error): validates pattern, defaults bufSize <= 0 to 1.
   - Publish(topic string, payload []byte) int: delivers a copy of payload to every matching active subscriber without EVER blocking; returns number of matching subscribers.
   - Slow-consumer drop-oldest policy: when a subscriber's buffer of size bufSize is full, drop the OLDEST unread message, increment sub.Dropped(), and append the new message so Recv always reads the latest bufSize messages in FIFO order.
   - Recv(ctx context.Context) (Message, bool): blocks until a message arrives, ctx cancels, or the subscription/broker is closed (returning ok=false on close/cancel; drain remaining buffered messages only while open, or immediately return false once closed/unsubscribed).
   - Unsubscribe and Close must be idempotent and safe under concurrent Publish/Recv/Unsubscribe with -race.`,
			VerifyCmd:     "go test -race -v ./...",
			ExpectedFiles: []string{"topic.go", "broker.go"},
			Files: map[string]string{
				"go.mod": "module example.com/bench/pubsub\n\ngo 1.22\n",
				"topic.go": `package pubsub

import "errors"

var ErrInvalidPattern = errors.New("invalid topic pattern")

func ValidatePattern(pattern string) error {
	if pattern == "" {
		return ErrInvalidPattern
	}
	return nil
}

func MatchTopic(pattern, topic string) bool {
	return pattern == topic
}
`,
				"broker.go": `package pubsub

import (
	"context"
	"sync"
)

type Message struct {
	Topic   string
	Payload []byte
}

type Subscription struct {
	pattern string
	ch      chan Message
}

func (s *Subscription) Recv(ctx context.Context) (Message, bool) {
	select {
	case <-ctx.Done():
		return Message{}, false
	case m, ok := <-s.ch:
		return m, ok
	}
}

func (s *Subscription) Dropped() uint64 { return 0 }

type Broker struct {
	mu   sync.Mutex
	subs []*Subscription
}

func NewBroker() *Broker { return &Broker{} }

func (b *Broker) Subscribe(pattern string, bufSize int) (*Subscription, error) {
	if err := ValidatePattern(pattern); err != nil {
		return nil, err
	}
	if bufSize <= 0 {
		bufSize = 1
	}
	sub := &Subscription{pattern: pattern, ch: make(chan Message, bufSize)}
	b.mu.Lock()
	b.subs = append(b.subs, sub)
	b.mu.Unlock()
	return sub, nil
}

func (b *Broker) Publish(topic string, payload []byte) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := 0
	for _, s := range b.subs {
		if MatchTopic(s.pattern, topic) {
			s.ch <- Message{Topic: topic, Payload: payload}
			n++
		}
	}
	return n
}

func (b *Broker) Unsubscribe(sub *Subscription) {}

func (b *Broker) Close() {}
`,
				"broker_test.go": `package pubsub

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestWildcardMatching(t *testing.T) {
	cases := []struct {
		pattern, topic string
		want           bool
	}{
		{"sensors/temp", "sensors/temp", true},
		{"sensors/+/temp", "sensors/room1/temp", true},
		{"sensors/+/temp", "sensors/temp", false},
		{"sensors/+/temp", "sensors/a/b/temp", false},
		{"sensors/#", "sensors", true},
		{"sensors/#", "sensors/temp", true},
		{"sensors/#", "sensors/room1/temp/c", true},
		{"#", "a/b/c", true},
		{"a/+/c/#", "a/b/c", true},
		{"a/+/c/#", "a/b/c/d/e", true},
		{"a/+/c/#", "a/b/x/d", false},
	}
	for _, tc := range cases {
		if got := MatchTopic(tc.pattern, tc.topic); got != tc.want {
			t.Fatalf("MatchTopic(%q, %q) = %v, want %v", tc.pattern, tc.topic, got, tc.want)
		}
	}
	if err := ValidatePattern("sensors/#/temp"); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("expected ErrInvalidPattern for mid-pattern #, got %v", err)
	}
	if err := ValidatePattern(""); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("expected ErrInvalidPattern for empty pattern, got %v", err)
	}
}

func TestDropOldestBackpressure(t *testing.T) {
	b := NewBroker()
	defer b.Close()

	sub, err := b.Subscribe("events/+", 3)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 5; i++ {
		n := b.Publish("events/log", []byte(fmt.Sprintf("msg-%d", i)))
		if n != 1 {
			t.Fatalf("expected 1 match, got %d", n)
		}
	}
	if sub.Dropped() != 2 {
		t.Fatalf("expected 2 dropped messages, got %d", sub.Dropped())
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, want := range []string{"msg-3", "msg-4", "msg-5"} {
		m, ok := sub.Recv(ctx)
		if !ok || string(m.Payload) != want {
			t.Fatalf("got (%q, %v), want (%q, true)", string(m.Payload), ok, want)
		}
	}
}

func TestConcurrentPublishUnsubscribeCloseRace(t *testing.T) {
	b := NewBroker()
	var subs []*Subscription
	for i := 0; i < 6; i++ {
		s, err := b.Subscribe("work/#", 4)
		if err != nil {
			t.Fatal(err)
		}
		subs = append(subs, s)
	}

	var wg sync.WaitGroup
	// Publishers
	for p := 0; p < 4; p++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				b.Publish(fmt.Sprintf("work/%d/%d", id, i), []byte("payload"))
			}
		}(p)
	}
	// Subscribers reading until closed
	for _, s := range subs {
		wg.Add(1)
		go func(sub *Subscription) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			for {
				if _, ok := sub.Recv(ctx); !ok {
					return
				}
			}
		}(s)
	}

	time.Sleep(15 * time.Millisecond)
	b.Unsubscribe(subs[0])
	b.Unsubscribe(subs[0]) // idempotent
	b.Close()
	b.Close() // idempotent

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("deadlock waiting for subscribers/publishers after Close")
	}
}
`,
			},
		},
	}
}

// AllTasks returns the 10 default tasks, 6 hard tasks, and 8 brutal tasks (24 total).
func AllTasks() []Task {
	def := DefaultTasks()
	hard := HardTasks()
	brutal := BrutalTasks()
	out := make([]Task, 0, len(def)+len(hard)+len(brutal))
	out = append(out, def...)
	out = append(out, hard...)
	out = append(out, brutal...)
	return out
}
