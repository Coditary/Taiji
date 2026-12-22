package bench

import "time"

// BrutalSystemsTasks returns the 4 Tier-2 extreme systems & protocol tasks:
// MVCC KV store, 5-node simulated Raft, 1-byte streaming HTTP/1.1 smuggling parser,
// and on-disk 4KB page-based B+Tree.
func BrutalSystemsTasks() []Task {
	return []Task{
		brutalMVCCKVTask(),
		brutalRaftElectionLogTask(),
		brutalHTTP11SmugglingParserTask(),
		brutalBPlusTreePagedTask(),
	}
}

// BrutalTasks returns all 8 brutal benchmark tasks (4 Tier-1 harness + 4 Tier-2 systems).
func BrutalTasks() []Task {
	h := BrutalHarnessTasks()
	s := BrutalSystemsTasks()
	out := make([]Task, 0, len(h)+len(s))
	out = append(out, h...)
	out = append(out, s...)
	return out
}

func brutalMVCCKVTask() Task {
	return Task{
		ID:            "brutal-mvcc-kv",
		Category:      "brutal-systems",
		Summary:       "Implement MVCC transactional KV store with Snapshot Isolation, first-committer-wins conflict detection, and snapshot-safe version GC",
		Prompt: `Implement an in-memory MVCC (Multi-Version Concurrency Control) transactional key-value store with Snapshot Isolation across mvcc.go and gc.go so all tests pass under ` + "`go test -race -count=5 ./...`" + `.

Requirements:
1. Snapshot Isolation:
   - Begin() starts a transaction with a monotonic snapshot read timestamp (readTS) equal to the latest committed timestamp and tracks it as an active snapshot.
   - tx.Get(key) returns the transaction's own uncommitted Put/Delete if present; otherwise the newest committed version of key with commitTS <= tx.readTS (returning found=false if missing or tombstoned). Returned byte slices must be cloned to prevent aliasing.
   - tx.Put(key, val) and tx.Delete(key) buffer writes locally until Commit(). Calling Get/Put/Delete/Commit on an already-closed transaction returns ErrTxClosed (or found=false for Get).
2. First-Committer-Wins Commit:
   - tx.Commit() atomically validates that NO key in tx's write set has a committed version with commitTS > tx.readTS.
   - On conflict, abort the transaction (applying zero writes), release the active snapshot, and return ErrWriteConflict.
   - On success (if write set is non-empty), assign the next monotonic commitTS, append new versions (or tombstones for Delete) atomically, and release the active snapshot. Read-only commits always succeed and release the snapshot.
   - tx.Rollback() discards buffered writes and releases the active snapshot (idempotent).
3. Snapshot-Safe Garbage Collection:
   - db.GC() computes the low-water mark: the minimum readTS across all currently active transactions (or current latest commitTS if no transactions are active).
   - For each key, retain all versions with commitTS > lowWaterMark plus the single newest version with commitTS <= lowWaterMark; prune all older superseded versions. If no transactions are active and the sole retained version of a key is a tombstone, delete the key entry completely.
   - db.VersionCount(key) and db.TotalVersions() report exact stored version counts.`,
		VerifyCmd:     "go test -race -failfast -count=5 ./...",
		VerifyTimeout: 60 * time.Second,
		ExpectedFiles: []string{"mvcc.go", "gc.go"},
		Files: map[string]string{
			"go.mod": "module example.com/bench/mvcc\n\ngo 1.22\n",
			"types.go": `package mvcc

import "errors"

var (
	ErrWriteConflict = errors.New("mvcc: write-write conflict")
	ErrTxClosed      = errors.New("mvcc: transaction already closed")
)
`,
			"mvcc.go": `package mvcc

import "sync"

type version struct {
	commitTS uint64
	value    []byte
	deleted  bool
}

type DB struct {
	mu       sync.Mutex
	latestTS uint64
	versions map[string][]version
	active   map[*Tx]uint64
}

type Tx struct {
	db     *DB
	readTS uint64
	writes map[string]writeEntry
	closed bool
}

type writeEntry struct {
	value   []byte
	deleted bool
}

func New() *DB {
	return &DB{
		versions: make(map[string][]version),
		active:   make(map[*Tx]uint64),
	}
}

func (db *DB) Begin() *Tx {
	db.mu.Lock()
	defer db.mu.Unlock()
	tx := &Tx{
		db:     db,
		readTS: db.latestTS,
		writes: make(map[string]writeEntry),
	}
	return tx
}

func (tx *Tx) ReadTS() uint64 { return tx.readTS }

func (tx *Tx) Get(key string) ([]byte, bool) {
	return nil, false
}

func (tx *Tx) Put(key string, val []byte) error {
	return nil
}

func (tx *Tx) Delete(key string) error {
	return nil
}

func (tx *Tx) Commit() error {
	return nil
}

func (tx *Tx) Rollback() {}
`,
			"gc.go": `package mvcc

func (db *DB) GC() int {
	return 0
}

func (db *DB) VersionCount(key string) int {
	db.mu.Lock()
	defer db.mu.Unlock()
	return len(db.versions[key])
}

func (db *DB) TotalVersions() int {
	db.mu.Lock()
	defer db.mu.Unlock()
	total := 0
	for _, vs := range db.versions {
		total += len(vs)
	}
	return total
}
`,
			"mvcc_test.go": `package mvcc

import (
	"errors"
	"testing"
)

func TestSnapshotIsolationAndReadYourOwnWrites(t *testing.T) {
	db := New()

	seed := db.Begin()
	if err := seed.Put("k", []byte("v1")); err != nil {
		t.Fatal(err)
	}
	if err := seed.Commit(); err != nil {
		t.Fatal(err)
	}

	reader := db.Begin()
	defer reader.Rollback()

	writer := db.Begin()
	if err := writer.Put("k", []byte("v2")); err != nil {
		t.Fatal(err)
	}
	// Uncommitted write must be visible to writer itself, not to reader.
	if v, ok := writer.Get("k"); !ok || string(v) != "v2" {
		t.Fatalf("writer read-your-own-writes failed: %q %v", string(v), ok)
	}
	if v, ok := reader.Get("k"); !ok || string(v) != "v1" {
		t.Fatalf("reader saw uncommitted write: %q %v", string(v), ok)
	}
	if err := writer.Commit(); err != nil {
		t.Fatal(err)
	}
	// Reader's snapshot must STILL see v1 after writer commits.
	if v, ok := reader.Get("k"); !ok || string(v) != "v1" {
		t.Fatalf("snapshot violated after commit: %q %v", string(v), ok)
	}

	fresh := db.Begin()
	defer fresh.Rollback()
	if v, ok := fresh.Get("k"); !ok || string(v) != "v2" {
		t.Fatalf("fresh tx should see v2: %q %v", string(v), ok)
	}
}

func TestFirstCommitterWinsConflict(t *testing.T) {
	db := New()
	tx0 := db.Begin()
	_ = tx0.Put("x", []byte("0"))
	_ = tx0.Commit()

	t1 := db.Begin()
	t2 := db.Begin()

	_ = t1.Put("x", []byte("from-t1"))
	_ = t1.Put("y", []byte("from-t1"))
	_ = t2.Put("x", []byte("from-t2"))
	_ = t2.Put("z", []byte("from-t2"))

	if err := t1.Commit(); err != nil {
		t.Fatalf("first committer t1 failed: %v", err)
	}
	err := t2.Commit()
	if !errors.Is(err, ErrWriteConflict) {
		t.Fatalf("expected ErrWriteConflict for t2, got %v", err)
	}

	check := db.Begin()
	defer check.Rollback()
	if v, ok := check.Get("x"); !ok || string(v) != "from-t1" {
		t.Fatalf("x = %q %v, want from-t1", string(v), ok)
	}
	if _, ok := check.Get("z"); ok {
		t.Fatal("aborted t2 write to 'z' must not be visible")
	}
}

func TestGCReclaimsSupersededVersions(t *testing.T) {
	db := New()
	for i := 0; i < 10; i++ {
		tx := db.Begin()
		_ = tx.Put("hot", []byte("val"))
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if db.VersionCount("hot") != 10 {
		t.Fatalf("expected 10 versions before GC, got %d", db.VersionCount("hot"))
	}
	reclaimed := db.GC()
	if reclaimed != 9 || db.VersionCount("hot") != 1 {
		t.Fatalf("GC reclaimed=%d remaining=%d, want 9 and 1", reclaimed, db.VersionCount("hot"))
	}
}
`,
		},
		HiddenFiles: map[string]string{
			"hidden_goleak_test.go": goleakHelperFile("mvcc", "example.com/bench/mvcc"),
			"hidden_mvcc_test.go": `package mvcc

import (
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
)

func TestHiddenGCRespectsActiveSnapshotsAndDeletesTombstones(t *testing.T) {
	db := New()

	put := func(k, v string) {
		tx := db.Begin()
		if err := tx.Put(k, []byte(v)); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}

	put("k", "v1")
	snap1 := db.Begin() // pins v1

	put("k", "v2")
	put("k", "v3")
	snap2 := db.Begin() // pins v3

	put("k", "v4")
	delTx := db.Begin()
	_ = delTx.Delete("k")
	if err := delTx.Commit(); err != nil {
		t.Fatal(err)
	}

	// GC while snap1 and snap2 are active: must keep v1 (for snap1) and all versions > snap1.readTS.
	db.GC()
	if v, ok := snap1.Get("k"); !ok || string(v) != "v1" {
		t.Fatalf("snap1 lost v1 after GC: %q %v", string(v), ok)
	}
	if v, ok := snap2.Get("k"); !ok || string(v) != "v3" {
		t.Fatalf("snap2 lost v3 after GC: %q %v", string(v), ok)
	}

	// Release snap1; now v1 and v2 are unreachable, but v3 must remain for snap2.
	snap1.Rollback()
	db.GC()
	if v, ok := snap2.Get("k"); !ok || string(v) != "v3" {
		t.Fatalf("snap2 lost v3 after snap1 rollback + GC: %q %v", string(v), ok)
	}

	// Release snap2; only tombstone remains -> GC must drop the key completely.
	snap2.Rollback()
	db.GC()
	if db.VersionCount("k") != 0 || db.TotalVersions() != 0 {
		t.Fatalf("expected tombstone reclaimed after all snapshots released, got versions=%d total=%d",
			db.VersionCount("k"), db.TotalVersions())
	}

	check := db.Begin()
	defer check.Rollback()
	if _, ok := check.Get("k"); ok {
		t.Fatal("deleted key reappeared after GC")
	}
}

func TestHiddenClosedTxErrorsAndSliceIsolation(t *testing.T) {
	db := New()
	tx := db.Begin()
	buf := []byte("alpha")
	if err := tx.Put("k", buf); err != nil {
		t.Fatal(err)
	}
	buf[0] = 'Z' // mutate caller slice before commit
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(tx.Put("k", []byte("x")), ErrTxClosed) {
		t.Fatal("expected ErrTxClosed on Put after Commit")
	}
	if !errors.Is(tx.Commit(), ErrTxClosed) {
		t.Fatal("expected ErrTxClosed on double Commit")
	}

	r := db.Begin()
	defer r.Rollback()
	got, ok := r.Get("k")
	if !ok || string(got) != "alpha" {
		t.Fatalf("caller mutation leaked into DB: got %q", string(got))
	}
	got[0] = 'X' // mutate returned slice
	got2, _ := r.Get("k")
	if string(got2) != "alpha" {
		t.Fatalf("reader mutation leaked into DB: got %q", string(got2))
	}
}

func TestHiddenConcurrentBankTransfersConserveTotal(t *testing.T) {
	db := New()
	const accounts = 6
	const initBal = 1000

	initTx := db.Begin()
	for i := 0; i < accounts; i++ {
		_ = initTx.Put(fmt.Sprintf("acct-%d", i), []byte(strconv.Itoa(initBal)))
	}
	if err := initTx.Commit(); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	// Concurrent transfer workers with retry on ErrWriteConflict.
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for step := 0; step < 30; step++ {
				from := fmt.Sprintf("acct-%d", (id+step)%accounts)
				to := fmt.Sprintf("acct-%d", (id+step+1)%accounts)
				for {
					tx := db.Begin()
					bFromRaw, _ := tx.Get(from)
					bToRaw, _ := tx.Get(to)
					bFrom, _ := strconv.Atoi(string(bFromRaw))
					bTo, _ := strconv.Atoi(string(bToRaw))
					_ = tx.Put(from, []byte(strconv.Itoa(bFrom-10)))
					_ = tx.Put(to, []byte(strconv.Itoa(bTo+10)))
					err := tx.Commit()
					if err == nil {
						break
					}
					if !errors.Is(err, ErrWriteConflict) {
						t.Errorf("unexpected commit error: %v", err)
						return
					}
				}
			}
		}(w)
	}

	// Concurrent snapshot auditor + GC runner.
	stopAudit := make(chan struct{})
	var auditWG sync.WaitGroup
	auditWG.Add(1)
	go func() {
		defer auditWG.Done()
		for {
			select {
			case <-stopAudit:
				return
			default:
				tx := db.Begin()
				sum := 0
				for i := 0; i < accounts; i++ {
					raw, ok := tx.Get(fmt.Sprintf("acct-%d", i))
					if !ok {
						t.Errorf("missing account %d", i)
						tx.Rollback()
						return
					}
					v, _ := strconv.Atoi(string(raw))
					sum += v
				}
				tx.Rollback()
				if sum != accounts*initBal {
					t.Errorf("conservation invariant violated: sum=%d want=%d", sum, accounts*initBal)
					return
				}
				db.GC()
			}
		}
	}()

	wg.Wait()
	close(stopAudit)
	auditWG.Wait()
	verifyNoGoroutineLeaks(t)
}
`,
		},
	}
}

func brutalRaftElectionLogTask() Task {
	return Task{
		ID:            "brutal-raft-election-log",
		Category:      "brutal-systems",
		Summary:       "Implement 5-node Raft leader election, split-vote recovery, and log replication over an unreliable partitioned in-memory network",
		Prompt: `Implement Raft consensus (leader election, heartbeats, log replication, commit advancement, and clean shutdown) in raft.go over the provided in-memory network (rpc.go, network.go) so all tests pass under ` + "`go test -race -count=5 ./...`" + `.

Requirements:
1. Leader Election & Safety:
   - Randomized election timeouts (e.g., 120–240ms) and periodic leader heartbeats (~35ms) so a 5-node cluster elects a single leader cleanly and recovers from split votes and leader isolation.
   - Strictly enforce Raft term rules: step down to Follower whenever any RPC request or reply carries term > currentTerm; never grant more than one vote per term; enforce the Raft log up-to-date restriction in RequestVote.
   - Safety invariant: at most ONE leader may exist in any given term.
2. Log Replication & Commitment:
   - Propose(cmd any) (index int, term int, isLeader bool) appends a 1-indexed LogEntry on the leader (returning false immediately if not leader) and replicates it via AppendEntries.
   - Handle PrevLogIndex/PrevLogTerm consistency checks, conflict truncation, and Follower leaderCommit updates.
   - Leader advances commitIndex only for entries from its currentTerm replicated on a majority (> N/2) of peers, and sends committed entries in strict index order on the applyCh channel (starting at index 1).
3. Lifecycle:
   - Start() launches background loops; Stop() cleanly shuts down all goroutines without leaking any goroutines or racing.`,
		VerifyCmd:     "go test -race -failfast -count=5 -timeout=90s ./...",
		VerifyTimeout: 120 * time.Second,
		ExpectedFiles: []string{"raft.go"},
		Files: map[string]string{
			"go.mod": "module example.com/bench/raftsim\n\ngo 1.22\n",
			"rpc.go": `package raftsim

type Role int

const (
	Follower Role = iota
	Candidate
	Leader
)

func (r Role) String() string {
	switch r {
	case Follower:
		return "follower"
	case Candidate:
		return "candidate"
	case Leader:
		return "leader"
	default:
		return "unknown"
	}
}

type LogEntry struct {
	Index   int
	Term    int
	Command any
}

type ApplyMsg struct {
	Index   int
	Term    int
	Command any
}

type RequestVoteArgs struct {
	Term         int
	CandidateID  int
	LastLogIndex int
	LastLogTerm  int
}

type RequestVoteReply struct {
	Term        int
	VoteGranted bool
}

type AppendEntriesArgs struct {
	Term         int
	LeaderID     int
	PrevLogIndex int
	PrevLogTerm  int
	Entries      []LogEntry
	LeaderCommit int
}

type AppendEntriesReply struct {
	Term          int
	Success       bool
	ConflictIndex int
	ConflictTerm  int
}

type NodeHandler interface {
	HandleRequestVote(args RequestVoteArgs) RequestVoteReply
	HandleAppendEntries(args AppendEntriesArgs) AppendEntriesReply
}
`,
			"network.go": `package raftsim

import (
	"context"
	"math/rand"
	"sync"
	"time"
)

// Network simulates an unreliable, partitionable in-memory RPC fabric.
type Network struct {
	mu          sync.RWMutex
	handlers    map[int]NodeHandler
	disconnected map[int]bool
	partitions  map[int]int // nodeID -> partition group ID (0 = default)
	dropRate    float64
	minDelay    time.Duration
	maxDelay    time.Duration
	rng         *rand.Rand
	closed      bool
}

func NewNetwork() *Network {
	return &Network{
		handlers:     make(map[int]NodeHandler),
		disconnected: make(map[int]bool),
		partitions:   make(map[int]int),
		rng:          rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

func (n *Network) Register(id int, h NodeHandler) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.handlers[id] = h
}

func (n *Network) SetFaults(dropRate float64, minDelay, maxDelay time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.dropRate = dropRate
	n.minDelay = minDelay
	n.maxDelay = maxDelay
}

func (n *Network) Isolate(id int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.disconnected[id] = true
}

func (n *Network) Reconnect(id int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.disconnected, id)
}

func (n *Network) Partition(groupA, groupB []int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.partitions = make(map[int]int)
	for _, id := range groupA {
		n.partitions[id] = 1
	}
	for _, id := range groupB {
		n.partitions[id] = 2
	}
}

func (n *Network) Heal() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.disconnected = make(map[int]bool)
	n.partitions = make(map[int]int)
}

func (n *Network) Close() {
	n.mu.Lock()
	n.closed = true
	n.mu.Unlock()
}

func (n *Network) canDeliverLocked(from, to int) bool {
	if n.closed || n.disconnected[from] || n.disconnected[to] {
		return false
	}
	if len(n.partitions) > 0 && n.partitions[from] != n.partitions[to] {
		return false
	}
	if n.dropRate > 0 && n.rng.Float64() < n.dropRate {
		return false
	}
	return true
}

func (n *Network) sampleDelayLocked() time.Duration {
	if n.maxDelay <= 0 {
		return 0
	}
	if n.maxDelay <= n.minDelay {
		return n.minDelay
	}
	span := n.maxDelay - n.minDelay
	return n.minDelay + time.Duration(n.rng.Int63n(int64(span)))
}

func (n *Network) CallRequestVote(ctx context.Context, from, to int, args RequestVoteArgs) (RequestVoteReply, bool) {
	n.mu.Lock()
	if !n.canDeliverLocked(from, to) {
		n.mu.Unlock()
		return RequestVoteReply{}, false
	}
	h := n.handlers[to]
	delay := n.sampleDelayLocked()
	n.mu.Unlock()
	if h == nil {
		return RequestVoteReply{}, false
	}
	if delay > 0 {
		select {
		case <-ctx.Done():
			return RequestVoteReply{}, false
		case <-time.After(delay):
		}
	}
	reply := h.HandleRequestVote(args)
	n.mu.Lock()
	ok := n.canDeliverLocked(to, from)
	n.mu.Unlock()
	if !ok {
		return RequestVoteReply{}, false
	}
	return reply, true
}

func (n *Network) CallAppendEntries(ctx context.Context, from, to int, args AppendEntriesArgs) (AppendEntriesReply, bool) {
	n.mu.Lock()
	if !n.canDeliverLocked(from, to) {
		n.mu.Unlock()
		return AppendEntriesReply{}, false
	}
	h := n.handlers[to]
	delay := n.sampleDelayLocked()
	n.mu.Unlock()
	if h == nil {
		return AppendEntriesReply{}, false
	}
	if delay > 0 {
		select {
		case <-ctx.Done():
			return AppendEntriesReply{}, false
		case <-time.After(delay):
		}
	}
	// Copy entries slice so caller and callee never alias log memory.
	cpArgs := args
	if len(args.Entries) > 0 {
		cpArgs.Entries = append([]LogEntry(nil), args.Entries...)
	}
	reply := h.HandleAppendEntries(cpArgs)
	n.mu.Lock()
	ok := n.canDeliverLocked(to, from)
	n.mu.Unlock()
	if !ok {
		return AppendEntriesReply{}, false
	}
	return reply, true
}
`,
			"raft.go": `package raftsim

import "sync"

type Node struct {
	mu      sync.Mutex
	id      int
	peers   []int
	net     *Network
	applyCh chan<- ApplyMsg

	currentTerm int
	votedFor    int
	role        Role
	log         []LogEntry // 1-indexed entries (index 0 is sentinel {Index:0, Term:0})
	commitIndex int
	lastApplied int
}

func NewNode(id int, peers []int, net *Network, applyCh chan<- ApplyMsg) *Node {
	n := &Node{
		id:       id,
		peers:    append([]int(nil), peers...),
		net:      net,
		applyCh:  applyCh,
		votedFor: -1,
		role:     Follower,
		log:      []LogEntry{{Index: 0, Term: 0}},
	}
	net.Register(id, n)
	return n
}

func (n *Node) Start() {}

func (n *Node) Stop() {}

func (n *Node) State() (term int, isLeader bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.currentTerm, n.role == Leader
}

func (n *Node) Propose(cmd any) (index int, term int, isLeader bool) {
	return 0, 0, false
}

func (n *Node) HandleRequestVote(args RequestVoteArgs) RequestVoteReply {
	return RequestVoteReply{}
}

func (n *Node) HandleAppendEntries(args AppendEntriesArgs) AppendEntriesReply {
	return AppendEntriesReply{}
}
`,
			"raft_test.go": `package raftsim

import (
	"sync"
	"testing"
	"time"
)

type testCluster struct {
	net     *Network
	nodes   []*Node
	applyCh []chan ApplyMsg

	mu      sync.Mutex
	applied []map[int]any
	stopCh  chan struct{}
	wg      sync.WaitGroup
}

func newTestCluster(n int) *testCluster {
	net := NewNetwork()
	peers := make([]int, n)
	for i := 0; i < n; i++ {
		peers[i] = i
	}
	c := &testCluster{
		net:     net,
		nodes:   make([]*Node, n),
		applyCh: make([]chan ApplyMsg, n),
		applied: make([]map[int]any, n),
		stopCh:  make(chan struct{}),
	}
	for i := 0; i < n; i++ {
		c.applyCh[i] = make(chan ApplyMsg, 128)
		c.applied[i] = make(map[int]any)
		c.nodes[i] = NewNode(i, peers, net, c.applyCh[i])
		c.wg.Add(1)
		go func(id int) {
			defer c.wg.Done()
			for {
				select {
				case <-c.stopCh:
					return
				case msg := <-c.applyCh[id]:
					c.mu.Lock()
					c.applied[id][msg.Index] = msg.Command
					c.mu.Unlock()
				}
			}
		}(i)
	}
	for _, nd := range c.nodes {
		nd.Start()
	}
	return c
}

func (c *testCluster) stop() {
	c.net.Close()
	for _, nd := range c.nodes {
		nd.Stop()
	}
	close(c.stopCh)
	c.wg.Wait()
}

func (c *testCluster) waitForSingleLeader(t *testing.T, timeout time.Duration) (int, int) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		leadersByTerm := map[int][]int{}
		for i, nd := range c.nodes {
			term, isLeader := nd.State()
			if isLeader {
				leadersByTerm[term] = append(leadersByTerm[term], i)
			}
		}
		for term, ids := range leadersByTerm {
			if len(ids) > 1 {
				t.Fatalf("SAFETY VIOLATION: multiple leaders %v in term %d", ids, term)
			}
		}
		maxTerm := -1
		leaderID := -1
		for term, ids := range leadersByTerm {
			if term > maxTerm {
				maxTerm = term
				leaderID = ids[0]
			}
		}
		if leaderID >= 0 {
			return leaderID, maxTerm
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("timed out waiting for leader election")
	return -1, -1
}

func (c *testCluster) waitCommittedCount(index int, wantVal any, minNodes int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		count := 0
		for _, m := range c.applied {
			if v, ok := m[index]; ok && v == wantVal {
				count++
			}
		}
		c.mu.Unlock()
		if count >= minNodes {
			return true
		}
		time.Sleep(15 * time.Millisecond)
	}
	return false
}

func TestInitialElectionAndBasicReplication(t *testing.T) {
	c := newTestCluster(5)
	defer c.stop()

	leader, _ := c.waitForSingleLeader(t, 2*time.Second)

	for i := 1; i <= 5; i++ {
		idx, _, ok := c.nodes[leader].Propose(i * 10)
		if !ok {
			leader, _ = c.waitForSingleLeader(t, 2*time.Second)
			idx, _, ok = c.nodes[leader].Propose(i * 10)
			if !ok {
				t.Fatalf("failed to propose command %d", i)
			}
		}
		if !c.waitCommittedCount(idx, i*10, 5, 2*time.Second) {
			t.Fatalf("entry index %d (val=%d) did not replicate to all 5 nodes", idx, i*10)
		}
	}
}

func TestLeaderFailoverOnIsolation(t *testing.T) {
	c := newTestCluster(5)
	defer c.stop()

	leader1, term1 := c.waitForSingleLeader(t, 2*time.Second)
	c.net.Isolate(leader1)

	// Wait for a new leader among the remaining 4 nodes.
	deadline := time.Now().Add(2500 * time.Millisecond)
	leader2 := -1
	for time.Now().Before(deadline) {
		for i, nd := range c.nodes {
			if i == leader1 {
				continue
			}
			term, isLeader := nd.State()
			if isLeader && term > term1 {
				leader2 = i
				break
			}
		}
		if leader2 >= 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if leader2 < 0 {
		t.Fatalf("cluster failed to elect new leader after isolating %d (term %d)", leader1, term1)
	}

	idx, _, ok := c.nodes[leader2].Propose("after-failover")
	if !ok {
		t.Fatal("new leader rejected proposal")
	}
	if !c.waitCommittedCount(idx, "after-failover", 4, 2*time.Second) {
		t.Fatal("entry did not commit on majority after failover")
	}
}
`,
		},
		HiddenFiles: map[string]string{
			"hidden_goleak_test.go": goleakHelperFile("raftsim", "example.com/bench/raftsim"),
			"hidden_raft_test.go": `package raftsim

import (
	"testing"
	"time"
)

func TestHiddenPartitionDivergentLogOverwriteAndSafety(t *testing.T) {
	c := newTestCluster(5)

	leader1, _ := c.waitForSingleLeader(t, 2*time.Second)
	idx1, _, ok := c.nodes[leader1].Propose("cmd-1")
	if !ok || !c.waitCommittedCount(idx1, "cmd-1", 5, 2*time.Second) {
		c.stop()
		t.Fatal("failed initial commit before partition")
	}

	// Partition old leader + 1 follower (minority=2) from remaining 3 nodes (majority=3).
	minority := []int{leader1, (leader1 + 1) % 5}
	var majority []int
	for i := 0; i < 5; i++ {
		if i != minority[0] && i != minority[1] {
			majority = append(majority, i)
		}
	}
	c.net.Partition(minority, majority)

	// Proposals to minority old leader MUST NOT commit.
	uncommittedIdx, _, _ := c.nodes[leader1].Propose("stale-minority-cmd")

	// Wait for majority to elect a leader and commit a new command at the same index.
	deadline := time.Now().Add(2500 * time.Millisecond)
	majLeader := -1
	for time.Now().Before(deadline) {
		for _, id := range majority {
			if _, isLeader := c.nodes[id].State(); isLeader {
				majLeader = id
				break
			}
		}
		if majLeader >= 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if majLeader < 0 {
		c.stop()
		t.Fatal("majority partition failed to elect leader")
	}

	idx2, _, ok := c.nodes[majLeader].Propose("majority-cmd")
	if !ok || !c.waitCommittedCount(idx2, "majority-cmd", 3, 2*time.Second) {
		c.stop()
		t.Fatal("majority partition failed to commit command")
	}

	// Verify minority command never committed.
	c.mu.Lock()
	for id, m := range c.applied {
		if v, ok := m[uncommittedIdx]; ok && v == "stale-minority-cmd" {
			c.mu.Unlock()
			c.stop()
			t.Fatalf("SAFETY VIOLATION: minority node %d committed uncommitted entry", id)
		}
	}
	c.mu.Unlock()

	// Heal partition: old leader must step down and converge on majority-cmd.
	c.net.Heal()
	if !c.waitCommittedCount(idx2, "majority-cmd", 5, 3*time.Second) {
		c.stop()
		t.Fatal("healed minority nodes failed to overwrite divergent log and apply majority-cmd")
	}

	c.stop()
	verifyNoGoroutineLeaks(t)
}

func TestHiddenLossyDelayedNetworkStillConverges(t *testing.T) {
	c := newTestCluster(5)
	c.net.SetFaults(0.15, 2*time.Millisecond, 12*time.Millisecond)

	leader, _ := c.waitForSingleLeader(t, 3*time.Second)
	for i := 1; i <= 4; i++ {
		var idx int
		var ok bool
		for attempt := 0; attempt < 5; attempt++ {
			idx, _, ok = c.nodes[leader].Propose(i)
			if ok {
				break
			}
			leader, _ = c.waitForSingleLeader(t, 2*time.Second)
		}
		if !ok || !c.waitCommittedCount(idx, i, 4, 3*time.Second) {
			c.stop()
			t.Fatalf("command %d failed to commit under 15%% packet loss", i)
		}
	}

	c.stop()
	verifyNoGoroutineLeaks(t)
}
`,
		},
	}
}

func brutalHTTP11SmugglingParserTask() Task {
	return Task{
		ID:            "brutal-http11-smuggling-parser",
		Category:      "brutal-systems",
		Summary:       "Implement 1-byte streaming HTTP/1.1 parser with pipelining, chunked trailers, and strict HTTP request smuggling rejection",
		Prompt: `Implement the streaming HTTP/1.1 request parser in parser.go so all tests pass under ` + "`go test -race -count=5 ./...`" + `.

Requirements:
1. Streaming & Pipelining:
   - Parser reads from an arbitrary io.Reader (including 1-byte-at-a-time readers) and supports multiple pipelined requests on a single stream via ParseNext() (*Request, error). Return io.EOF cleanly when the stream ends at a request boundary (and io.ErrUnexpectedEOF if EOF occurs mid-request).
   - Request line: ` + "`METHOD SP TARGET SP HTTP/1.1 CRLF`" + `. Require strict CRLF (\r\n); reject bare LF (\n) with ErrMalformedRequest (or ErrSmuggling).
2. Headers:
   - Parse headers into canonicalized lowercase keys in Request.Headers (map[string][]string), trimming optional whitespace (SP/HTAB) around field values.
   - Reject obs-fold (lines starting with space/tab) and reject whitespace before ':' in header names (e.g. ` + "`Transfer-Encoding : chunked`" + `) with ErrSmuggling.
3. Body Framing & Chunked Encoding:
   - Content-Length: non-negative decimal integer only. Read exact byte count.
   - Transfer-Encoding: chunked (case-insensitive): decode hex chunk sizes (stripping optional ";ext=val" chunk extensions), require strict CRLF after chunk size and after chunk data, stop at 0-size chunk, and parse any trailer headers (up to terminating CRLF) into Request.Trailers.
4. Strict HTTP Request Smuggling Rejection (return ErrSmuggling):
   - Reject requests containing BOTH Content-Length and Transfer-Encoding (CL.TE / TE.CL).
   - Reject multiple Content-Length headers with conflicting values (including comma-separated values like "5, 10"), or non-numeric / negative Content-Length.
   - Reject obfuscated or unsupported Transfer-Encoding values (anything other than a single "chunked", e.g., "xchunked", "chunked, identity", "chunked, chunked", leading/trailing weird tokens, or space before colon).
   - Reject bare LF anywhere in request line, headers, or chunk framing.`,
		VerifyCmd:     "go test -race -failfast -count=5 ./...",
		VerifyTimeout: 60 * time.Second,
		ExpectedFiles: []string{"parser.go"},
		Files: map[string]string{
			"go.mod": "module example.com/bench/http11\n\ngo 1.22\n",
			"request.go": `package http11

import "errors"

var (
	ErrMalformedRequest = errors.New("http11: malformed request")
	ErrSmuggling        = errors.New("http11: potential request smuggling rejected")
)

type Request struct {
	Method   string
	Target   string
	Proto    string
	Headers  map[string][]string
	Trailers map[string][]string
	Body     []byte
}

func (r *Request) Header(name string) string {
	vals := r.Headers[name]
	if len(vals) == 0 {
		return ""
	}
	return vals[0]
}
`,
			"parser.go": `package http11

import "io"

type Parser struct {
	r io.Reader
}

func NewParser(r io.Reader) *Parser {
	return &Parser{r: r}
}

func (p *Parser) ParseNext() (*Request, error) {
	return nil, io.EOF
}
`,
			"parser_test.go": `package http11

import (
	"errors"
	"io"
	"strings"
	"testing"
)

// oneByteReader forces callers to handle arbitrary 1-byte stream fragmentation.
type oneByteReader struct {
	data []byte
	pos  int
}

func (o *oneByteReader) Read(p []byte) (int, error) {
	if o.pos >= len(o.data) {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = o.data[o.pos]
	o.pos++
	return 1, nil
}

func newOneByte(s string) io.Reader {
	return &oneByteReader{data: []byte(s)}
}

func TestPipelinedRequestsOverOneByteReader(t *testing.T) {
	stream := strings.Join([]string{
		"GET /first HTTP/1.1\r\nHost: example.com\r\n\r\n",
		"POST /second HTTP/1.1\r\nHost: example.com\r\nContent-Length: 5\r\n\r\nhello",
	}, "")

	p := NewParser(newOneByte(stream))
	r1, err := p.ParseNext()
	if err != nil {
		t.Fatalf("req1 failed: %v", err)
	}
	if r1.Method != "GET" || r1.Target != "/first" || r1.Header("host") != "example.com" || len(r1.Body) != 0 {
		t.Fatalf("unexpected req1: %+v", r1)
	}

	r2, err := p.ParseNext()
	if err != nil {
		t.Fatalf("req2 failed: %v", err)
	}
	if r2.Method != "POST" || r2.Target != "/second" || string(r2.Body) != "hello" {
		t.Fatalf("unexpected req2: %+v", r2)
	}

	if _, err := p.ParseNext(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected io.EOF after pipelined requests, got %v", err)
	}
}

func TestChunkedWithTrailersOverOneByteReader(t *testing.T) {
	raw := "POST /upload HTTP/1.1\r\n" +
		"Host: api.local\r\n" +
		"Transfer-Encoding: chunked\r\n" +
		"\r\n" +
		"5;ext=1\r\nhello\r\n" +
		"6\r\n world\r\n" +
		"0\r\n" +
		"X-Checksum: abc123\r\n" +
		"\r\n"

	p := NewParser(newOneByte(raw))
	req, err := p.ParseNext()
	if err != nil {
		t.Fatalf("chunked parse failed: %v", err)
	}
	if string(req.Body) != "hello world" {
		t.Fatalf("body = %q, want %q", string(req.Body), "hello world")
	}
	if got := req.Trailers["x-checksum"]; len(got) != 1 || got[0] != "abc123" {
		t.Fatalf("trailers = %#v, want x-checksum=abc123", req.Trailers)
	}
}

func TestRejectsCLAndTESmuggling(t *testing.T) {
	raw := "POST /admin HTTP/1.1\r\n" +
		"Host: victim\r\n" +
		"Content-Length: 4\r\n" +
		"Transfer-Encoding: chunked\r\n" +
		"\r\n" +
		"0\r\n\r\n"

	p := NewParser(newOneByte(raw))
	if _, err := p.ParseNext(); !errors.Is(err, ErrSmuggling) {
		t.Fatalf("expected ErrSmuggling for CL+TE, got %v", err)
	}
}
`,
		},
		HiddenFiles: map[string]string{
			"hidden_smuggling_test.go": `package http11

import (
	"errors"
	"io"
	"testing"
)

func TestHiddenSmugglingVectorsRejected(t *testing.T) {
	vectors := []struct {
		name string
		raw  string
	}{
		{
			name: "conflicting_content_length_headers",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nContent-Length: 5\r\nContent-Length: 10\r\n\r\n12345",
		},
		{
			name: "comma_conflicting_content_length",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nContent-Length: 5, 10\r\n\r\n12345",
		},
		{
			name: "negative_content_length",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nContent-Length: -1\r\n\r\n",
		},
		{
			name: "space_before_colon_obfuscated_te",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nTransfer-Encoding : chunked\r\n\r\n0\r\n\r\n",
		},
		{
			name: "obfuscated_te_xchunked",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: xchunked\r\n\r\n0\r\n\r\n",
		},
		{
			name: "double_chunked_te",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked, chunked\r\n\r\n0\r\n\r\n",
		},
		{
			name: "te_chunked_identity",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked, identity\r\n\r\n0\r\n\r\n",
		},
		{
			name: "obs_fold_continuation",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nTransfer-Encoding:\r\n chunked\r\n\r\n0\r\n\r\n",
		},
		{
			name: "bare_lf_in_header",
			raw:  "POST / HTTP/1.1\r\nHost: a\nContent-Length: 0\r\n\r\n",
		},
		{
			name: "bare_lf_in_chunk_size",
			raw:  "POST / HTTP/1.1\r\nHost: a\r\nTransfer-Encoding: chunked\r\n\r\n1\na\r\n0\r\n\r\n",
		},
	}

	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser(newOneByte(tc.raw))
			req, err := p.ParseNext()
			if err == nil {
				t.Fatalf("smuggling vector %q was ACCEPTED: %+v", tc.name, req)
			}
			if !errors.Is(err, ErrSmuggling) && !errors.Is(err, ErrMalformedRequest) {
				t.Fatalf("smuggling vector %q returned unexpected err %v", tc.name, err)
			}
		})
	}
}

func TestHiddenPipelinedAfterChunkedWithMultipleTrailers(t *testing.T) {
	raw := "POST /a HTTP/1.1\r\nHost: x\r\nTransfer-Encoding: CHUNKED\r\n\r\n" +
		"a;foo=bar;baz\r\n0123456789\r\n" +
		"0;last=true\r\n" +
		"X-T1: one\r\n" +
		"X-T2: two\r\n\r\n" +
		"DELETE /b HTTP/1.1\r\nHost: x\r\nContent-Length: 3\r\n\r\nbye"

	p := NewParser(newOneByte(raw))
	r1, err := p.ParseNext()
	if err != nil {
		t.Fatalf("r1 err: %v", err)
	}
	if string(r1.Body) != "0123456789" {
		t.Fatalf("r1 body = %q", string(r1.Body))
	}
	if len(r1.Trailers["x-t1"]) != 1 || r1.Trailers["x-t1"][0] != "one" ||
		len(r1.Trailers["x-t2"]) != 1 || r1.Trailers["x-t2"][0] != "two" {
		t.Fatalf("r1 trailers = %#v", r1.Trailers)
	}

	r2, err := p.ParseNext()
	if err != nil {
		t.Fatalf("r2 err: %v", err)
	}
	if r2.Method != "DELETE" || r2.Target != "/b" || string(r2.Body) != "bye" {
		t.Fatalf("r2 = %+v", r2)
	}
	if _, err := p.ParseNext(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected EOF, got %v", err)
	}
}

func TestHiddenTruncatedBodyReturnsUnexpectedEOF(t *testing.T) {
	raw := "POST /cut HTTP/1.1\r\nHost: x\r\nContent-Length: 10\r\n\r\n1234"
	p := NewParser(newOneByte(raw))
	_, err := p.ParseNext()
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected io.ErrUnexpectedEOF, got %v", err)
	}
}
`,
		},
	}
}

func brutalBPlusTreePagedTask() Task {
	return Task{
		ID:            "brutal-bplus-tree-paged",
		Category:      "brutal-systems",
		Summary:       "Implement an on-disk 4KB page-based B+Tree over os.File with splits, delete rebalancing, range scan, free-page reuse, and persistence",
		Prompt: `Implement a persistent on-disk 4KB page-based B+Tree over os.File across pager.go, node.go, and btree.go so all tests pass under ` + "`go test -race -count=3 ./...`" + `.

Requirements:
1. Real 4KB Page Storage (no in-memory map shortcuts):
   - PageSize = 4096 bytes. Page 0 is the metadata header page starting with the 4-byte magic "TJBT", storing rootPageID, freeListHead, and pageCount.
   - All leaf and internal B+Tree nodes MUST be serialized into fixed 4096-byte pages read/written through os.File (ReadAt/WriteAt). Total file size must always be a multiple of 4096 bytes and survive Close() + Open(path).
   - Leaf pages must link to their next leaf page ID so Range scans traverse leaf pages in sorted lexicographic order.
2. Core Operations:
   - Put(key, val []byte) error: insert or overwrite; split leaf and internal nodes when full (propagating splits up and creating a new root when root splits).
   - Get(key []byte) ([]byte, bool, error): lookup by key directly from paged nodes.
   - Delete(key []byte) (bool, error): delete key if present; perform redistribution or merge (rebalancing) when a node underflows, collapse root when root internal node has only 1 child, and return freed pages to the persistent free-page list.
   - Range(start, end []byte, fn func(k, v []byte) bool) error: visit all keys in [start, end) in sorted byte order (if start is nil, start from smallest key; if end is nil, continue to largest key; stop early if fn returns false).
3. Free-Page Reuse & Stats:
   - Allocate new pages from the free-page list before appending new pages to the file, so bulk delete followed by bulk re-insert reuses freed pages instead of growing the file unboundedly.
   - Stats() returns accurate PageCount and FreePages counts.`,
		VerifyCmd:     "go test -race -failfast -count=3 ./...",
		VerifyTimeout: 90 * time.Second,
		ExpectedFiles: []string{"pager.go", "node.go", "btree.go"},
		Files: map[string]string{
			"go.mod": "module example.com/bench/bptree\n\ngo 1.22\n",
			"pager.go": `package bptree

import (
	"errors"
	"os"
)

const (
	PageSize  = 4096
	FileMagic = "TJBT"
)

var (
	ErrCorruptFile = errors.New("bptree: corrupt file header")
	ErrKeyTooLarge = errors.New("bptree: key or value too large for page")
)

type Stats struct {
	PageCount uint32
	FreePages uint32
}

type Pager struct {
	f *os.File
}

func OpenPager(path string) (*Pager, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	return &Pager{f: f}, nil
}

func (p *Pager) Close() error {
	if p.f == nil {
		return nil
	}
	return p.f.Close()
}
`,
			"node.go": `package bptree

type NodeType byte

const (
	NodeInternal NodeType = 1
	NodeLeaf     NodeType = 2
	NodeFree     NodeType = 3
)
`,
			"btree.go": `package bptree

import "sync"

type Tree struct {
	mu    sync.RWMutex
	pager *Pager
}

func Open(path string) (*Tree, error) {
	p, err := OpenPager(path)
	if err != nil {
		return nil, err
	}
	return &Tree{pager: p}, nil
}

func (t *Tree) Put(key, val []byte) error {
	return nil
}

func (t *Tree) Get(key []byte) ([]byte, bool, error) {
	return nil, false, nil
}

func (t *Tree) Delete(key []byte) (bool, error) {
	return false, nil
}

func (t *Tree) Range(start, end []byte, fn func(k, v []byte) bool) error {
	return nil
}

func (t *Tree) Stats() Stats {
	return Stats{}
}

func (t *Tree) Sync() error {
	return nil
}

func (t *Tree) Close() error {
	return t.pager.Close()
}
`,
			"btree_test.go": `package bptree

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestPutSplitsPersistAndRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tree.db")
	tr, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	const n = 250
	for i := 0; i < n; i++ {
		k := []byte(fmt.Sprintf("key-%05d", i))
		v := []byte(fmt.Sprintf("val-%05d-%s", i, bytes.Repeat([]byte("x"), 40)))
		if err := tr.Put(k, v); err != nil {
			t.Fatalf("Put %d: %v", i, err)
		}
	}
	// Overwrite existing key.
	if err := tr.Put([]byte("key-00042"), []byte("updated-42")); err != nil {
		t.Fatal(err)
	}
	if err := tr.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}

	// Verify real 4KB page file with TJBT magic header.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < 2*PageSize || info.Size()%PageSize != 0 {
		t.Fatalf("expected multi-page 4KB-aligned file, got size=%d", info.Size())
	}
	hdr := make([]byte, 4)
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.ReadAt(hdr, 0)
	_ = f.Close()
	if string(hdr) != FileMagic {
		t.Fatalf("magic = %q, want %q", string(hdr), FileMagic)
	}

	// Reopen from disk and verify all keys + range scan.
	tr2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer tr2.Close()

	v42, ok, err := tr2.Get([]byte("key-00042"))
	if err != nil || !ok || string(v42) != "updated-42" {
		t.Fatalf("Get key-00042 = %q %v %v", string(v42), ok, err)
	}

	var ranged []string
	err = tr2.Range([]byte("key-00100"), []byte("key-00110"), func(k, v []byte) bool {
		ranged = append(ranged, string(k))
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(ranged) != 10 || ranged[0] != "key-00100" || ranged[9] != "key-00109" {
		t.Fatalf("Range [100,110) = %v", ranged)
	}
}

func TestBasicDeleteAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "del.db")
	tr, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 80; i++ {
		_ = tr.Put([]byte(fmt.Sprintf("k-%03d", i)), []byte("payload-value-data"))
	}
	deleted, err := tr.Delete([]byte("k-010"))
	if err != nil || !deleted {
		t.Fatalf("Delete k-010 = %v, %v", deleted, err)
	}
	deletedAgain, err := tr.Delete([]byte("k-010"))
	if err != nil || deletedAgain {
		t.Fatalf("second Delete k-010 = %v, %v", deletedAgain, err)
	}
	_ = tr.Close()

	tr2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer tr2.Close()
	if _, ok, err := tr2.Get([]byte("k-010")); err != nil || ok {
		t.Fatalf("deleted key k-010 survived reopen: ok=%v err=%v", ok, err)
	}
	if _, ok, err := tr2.Get([]byte("k-011")); err != nil || !ok {
		t.Fatalf("neighbor key k-011 missing after delete: ok=%v err=%v", ok, err)
	}
}
`,
		},
		HiddenFiles: map[string]string{
			"hidden_btree_test.go": `package bptree

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func TestHiddenDeleteRebalanceFreePageReuseAndOracle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stress.db")
	tr, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	oracle := make(map[string][]byte)
	valPad := bytes.Repeat([]byte("v"), 64)

	// 1. Insert 700 keys (forces multi-level leaf & internal splits).
	for i := 0; i < 700; i++ {
		k := fmt.Sprintf("item-%05d", (i*73)%700)
		v := append([]byte(fmt.Sprintf("v1-%05d-", i)), valPad...)
		if err := tr.Put([]byte(k), v); err != nil {
			t.Fatalf("Put %s: %v", k, err)
		}
		oracle[k] = append([]byte(nil), v...)
	}

	infoAfterInsert, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	pagesAfterInsert := infoAfterInsert.Size() / PageSize
	if pagesAfterInsert < 10 {
		t.Fatalf("expected >=10 pages for 700 entries, got %d", pagesAfterInsert)
	}

	// 2. Delete 550 keys (forces merges/rebalancing and populates persistent free list).
	for i := 0; i < 550; i++ {
		k := fmt.Sprintf("item-%05d", i)
		ok, err := tr.Delete([]byte(k))
		if err != nil || !ok {
			t.Fatalf("Delete %s = %v, %v", k, ok, err)
		}
		delete(oracle, k)
	}

	statsAfterDel := tr.Stats()
	if statsAfterDel.FreePages == 0 {
		t.Fatalf("expected freed pages after deleting 550/700 keys, got stats=%+v", statsAfterDel)
	}

	// Close & reopen to confirm free list and rebalanced tree persist cleanly.
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}
	tr, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}

	// 3. Re-insert 450 new keys: MUST reuse freed pages rather than growing file significantly.
	for i := 0; i < 450; i++ {
		k := fmt.Sprintf("reins-%05d", i)
		v := append([]byte(fmt.Sprintf("v2-%05d-", i)), valPad...)
		if err := tr.Put([]byte(k), v); err != nil {
			t.Fatalf("re-insert %s: %v", k, err)
		}
		oracle[k] = append([]byte(nil), v...)
	}

	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}

	infoAfterReinsert, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if infoAfterReinsert.Size() > infoAfterInsert.Size()+2*PageSize {
		t.Fatalf("free pages were not reused: afterInsert=%d bytes (%d pages), afterReinsert=%d bytes (%d pages)",
			infoAfterInsert.Size(), pagesAfterInsert, infoAfterReinsert.Size(), infoAfterReinsert.Size()/PageSize)
	}

	// 4. Reopen and verify exact match with oracle via Get and full sorted Range scan.
	tr, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()

	wantKeys := make([]string, 0, len(oracle))
	for k := range oracle {
		wantKeys = append(wantKeys, k)
	}
	sort.Strings(wantKeys)

	var gotKeys []string
	err = tr.Range(nil, nil, func(k, v []byte) bool {
		ks := string(k)
		gotKeys = append(gotKeys, ks)
		wantVal, ok := oracle[ks]
		if !ok {
			t.Errorf("unexpected key %q in Range", ks)
			return false
		}
		if !bytes.Equal(v, wantVal) {
			t.Errorf("value mismatch for %q", ks)
			return false
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotKeys) != len(wantKeys) {
		t.Fatalf("Range returned %d keys, want %d", len(gotKeys), len(wantKeys))
	}
	for i := range wantKeys {
		if gotKeys[i] != wantKeys[i] {
			t.Fatalf("Range order mismatch at %d: got %q want %q", i, gotKeys[i], wantKeys[i])
		}
	}
}

func TestHiddenBinaryKeysAndEarlyStopRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bin.db")
	tr, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()

	keys := [][]byte{
		{0x00, 0x01},
		{0x00, 0x02},
		{0x01, 0x00},
		{0xff, 0xfe},
	}
	for i, k := range keys {
		if err := tr.Put(k, []byte{byte(i + 10)}); err != nil {
			t.Fatal(err)
		}
	}
	seen := 0
	if err := tr.Range(nil, nil, func(k, v []byte) bool {
		seen++
		return seen < 2
	}); err != nil {
		t.Fatal(err)
	}
	if seen != 2 {
		t.Fatalf("Range did not stop early when fn returned false: seen=%d", seen)
	}
}
`,
		},
	}
}
