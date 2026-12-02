package index

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/memries/memries/internal/db"
)

type fakeRunner struct {
	mu      sync.Mutex
	calls   []Options
	block   chan struct{}
	started chan struct{}
	err     error
	result  Result
}

func (f *fakeRunner) Run(ctx context.Context, opts Options) (Result, error) {
	f.mu.Lock()
	f.calls = append(f.calls, opts)
	f.mu.Unlock()
	if opts.OnProgress != nil && (f.result != Result{}) {
		opts.OnProgress(f.result)
	}
	if f.started != nil {
		select {
		case <-f.started:
		default:
			close(f.started)
		}
	}
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return f.result, ctx.Err()
		}
	}
	return f.result, f.err
}

func (f *fakeRunner) nCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeRunner) last() Options {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[len(f.calls)-1]
}

type memStore struct {
	mu   sync.Mutex
	runs map[string]*db.IndexRun
}

func newMemStore() *memStore {
	return &memStore{runs: map[string]*db.IndexRun{}}
}

func (m *memStore) GetIndexRun(_ context.Context) (*db.IndexRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.runs[db.IndexRunKey]
	if r == nil {
		return nil, nil
	}
	cp := *r
	return &cp, nil
}

func (m *memStore) UpsertIndexRun(_ context.Context, run *db.IndexRun) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *run
	m.runs[run.Key] = &cp
	return nil
}

func (m *memStore) ListIndexRunsByStatus(_ context.Context, status string) ([]db.IndexRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []db.IndexRun
	for _, r := range m.runs {
		if r.Status == status {
			out = append(out, *r)
		}
	}
	return out, nil
}

type memCounter struct {
	n int64
}

func (m memCounter) CountPhotos(context.Context) (int64, error) {
	return m.n, nil
}
func waitStatus(t *testing.T, c *Coordinator, want string) Status {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var last Status
	for time.Now().Before(deadline) {
		s, err := c.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		last = s
		if s.Status == want {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("status still %q, want %q", last.Status, want)
	return last
}

func TestCoordinatorDedupesDuplicateStart(t *testing.T) {
	runner := &fakeRunner{started: make(chan struct{}), block: make(chan struct{})}
	c := NewCoordinator(context.Background(), runner, newMemStore(), memCounter{}, nil).WithScopes(fixedScopes{{Prefix: "src-1"}})
	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-runner.started
	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if runner.nCalls() != 1 {
		t.Fatalf("calls = %d", runner.nCalls())
	}
	close(runner.block)
	waitStatus(t, c, StatusComplete)
}
func TestCoordinatorStatusInfersCompleteFromExistingPhotos(t *testing.T) {
	c := NewCoordinator(context.Background(), &fakeRunner{}, newMemStore(), memCounter{n: 4}, nil).WithScopes(fixedScopes{{Prefix: "src-1"}})
	s, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != StatusComplete {
		t.Fatalf("got %q", s.Status)
	}
	if s.Prefix != "src-1" {
		t.Fatalf("prefix = %q", s.Prefix)
	}
}

func TestCoordinatorPersistsEmptyComplete(t *testing.T) {
	store := newMemStore()
	c := NewCoordinator(context.Background(), &fakeRunner{}, store, memCounter{}, nil).WithScopes(fixedScopes{{Prefix: "src-1"}})
	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, c, StatusComplete)

	fresh := NewCoordinator(context.Background(), &fakeRunner{}, store, memCounter{}, nil).WithScopes(fixedScopes{{Prefix: "src-1"}})
	s, err := fresh.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != StatusComplete {
		t.Fatalf("restart status = %q", s.Status)
	}
}

func TestCoordinatorReportsProgress(t *testing.T) {
	runner := &fakeRunner{
		started: make(chan struct{}),
		block:   make(chan struct{}),
		result:  Result{Discovered: 12, Processed: 4, Indexed: 3, Skipped: 1},
	}
	c := NewCoordinator(context.Background(), runner, newMemStore(), memCounter{}, nil).WithScopes(fixedScopes{{Prefix: "src-1"}})
	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-runner.started
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s, err := c.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if s.Discovered == 12 && s.Processed == 4 && s.Indexed == 3 && s.Skipped == 1 {
			close(runner.block)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("progress never appeared")
}

func TestCoordinatorCompleteWithErrors(t *testing.T) {
	runner := &fakeRunner{result: Result{Discovered: 2, Processed: 2, Indexed: 1, Failed: 1}}
	c := NewCoordinator(context.Background(), runner, newMemStore(), memCounter{}, nil).WithScopes(fixedScopes{{Prefix: "src-1"}})
	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := waitStatus(t, c, StatusCompleteWithErrors)
	if s.Failed != 1 {
		t.Fatalf("failed = %d", s.Failed)
	}
}

// completeRun is a store holding one finished run: the baseline a status read
// reports from, and the only thing it compares the Source set against.
func completeRun(t *testing.T, prefix string, discovered int) RunStore {
	t.Helper()
	store := newMemStore()
	now := time.Now().UTC()
	if err := store.UpsertIndexRun(context.Background(), &db.IndexRun{
		Key:        db.IndexRunKey,
		Prefix:     prefix,
		Status:     StatusComplete,
		Discovered: discovered,
		Processed:  discovered,
		FinishedAt: &now,
		UpdatedAt:  now,
	}); err != nil {
		t.Fatal(err)
	}
	return store
}

// fixedScopes stands in for the Sources registry. The Coordinator has no
// default resolver any more: Sources are the only place the library lives
// (ADR 0020).
type fixedScopes []Scope

func (f fixedScopes) Scopes(context.Context) ([]Scope, error) { return f, nil }

func TestCoordinatorWalksEverySourceScope(t *testing.T) {
	runner := &fakeRunner{}
	c := NewCoordinator(context.Background(), runner, newMemStore(), memCounter{}, nil).WithScopes(fixedScopes{{Prefix: "101"}, {Prefix: "202", Remote: true}})
	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := waitStatus(t, c, StatusComplete)
	if s.Sources != 2 {
		t.Fatalf("sources = %d", s.Sources)
	}
	if got := runner.last().Prefixes; len(got) != 2 || got[0] != "101" || got[1] != "202" {
		t.Fatalf("prefixes = %v", got)
	}
}
func TestCoordinatorRescanQueuesFollowUpRun(t *testing.T) {
	runner := &fakeRunner{started: make(chan struct{}), block: make(chan struct{})}
	c := NewCoordinator(context.Background(), runner, newMemStore(), memCounter{}, nil).WithScopes(fixedScopes{{Prefix: "src-1"}})
	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-runner.started
	if _, err := c.Rescan(context.Background()); err != nil {
		t.Fatal(err)
	}
	close(runner.block)
	waitStatus(t, c, StatusComplete)
	if runner.nCalls() != 2 {
		t.Fatalf("calls = %d, want follow-up run after Rescan", runner.nCalls())
	}
}

// A run an admin stops is not a failure. The photos it reached are in the
// catalog, so the row says `stopped` and the splash lets the reader past it
// (ADR 0004).
func TestCoordinatorStopEndsTheRunWithoutFailingIt(t *testing.T) {
	runner := &fakeRunner{
		block:   make(chan struct{}),
		started: make(chan struct{}),
		result:  Result{Discovered: 10, Processed: 4},
	}
	c := NewCoordinator(context.Background(), runner, newMemStore(), memCounter{}, nil).
		WithScopes(fixedScopes{{Prefix: "src-1"}})

	if _, err := c.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-runner.started

	if _, err := c.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		s, err := c.Status(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if s.Status == StatusStopped {
			// What it got through is kept: stopping is not undoing.
			if s.Processed != 4 {
				t.Errorf("processed %d, want the 4 it reached before stopping", s.Processed)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("status settled on %q, want %q", s.Status, StatusStopped)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Stopping when nothing is running is a no-op, not an error: an admin may
// press it twice, and the second press has nothing to cancel.
func TestCoordinatorStopIsHarmlessWhenIdle(t *testing.T) {
	c := NewCoordinator(context.Background(), &fakeRunner{}, newMemStore(), memCounter{}, nil).
		WithScopes(fixedScopes{{Prefix: "src-1"}})
	s, err := c.Stop(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != StatusNotStarted {
		t.Errorf("status %q, want %q", s.Status, StatusNotStarted)
	}
}

// A status read is row lookups. It used to walk every Source counting media
// files on disk, on every poll of the splash — which is exactly the moment a
// reader is waiting for an answer (ADR 0004).
func TestCoordinatorStatusReportsTheRunItHas(t *testing.T) {
	c := NewCoordinator(context.Background(), &fakeRunner{}, completeRun(t, "src-1", 3165), memCounter{n: 3154}, nil).
		WithScopes(fixedScopes{{Prefix: "src-1"}})
	s, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// 3,165 files walked against 3,154 rows: duplicates and failed imports,
	// which are permanent and none of the status's business.
	if s.Status != StatusComplete {
		t.Fatalf("got %q, want %q", s.Status, StatusComplete)
	}
}

// A Source added or removed since the last run is the one thing that makes the
// row stop describing this library, and it is a row lookup to notice.
func TestCoordinatorStatusNotStartedWhenTheSourceSetChanged(t *testing.T) {
	c := NewCoordinator(context.Background(), &fakeRunner{}, completeRun(t, "src-1", 3165), memCounter{n: 3154}, nil).
		WithScopes(fixedScopes{{Prefix: "src-1"}, {Prefix: "src-2"}})
	s, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.Status != StatusNotStarted {
		t.Fatalf("got %q, want %q", s.Status, StatusNotStarted)
	}
}

// A job is the Coordinator's state, so every read of it belongs under `c.mu`.
// `start` used to take its return snapshot after releasing the lock and after
// launching the goroutine that runs the job, so the status handed back to the
// caller was read while the run was already writing to it.
//
// Nothing here may touch `c.mu` between Start and the run getting going: a
// second lock would order the two accesses and hide exactly what this is for.
// So Start, then wait on the runner, which the run reaches only after it has
// written the job's status. Run with `-race`; without it this test passes
// either way.
func TestCoordinatorStartDoesNotReadTheJobItHandedToTheRun(t *testing.T) {
	runner := &fakeRunner{started: make(chan struct{}), block: make(chan struct{})}
	c := NewCoordinator(context.Background(), runner, newMemStore(), memCounter{}, nil).
		WithScopes(fixedScopes{{Prefix: "src-1"}})

	queued, err := c.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if queued.Status != StatusQueued {
		t.Errorf("Start returned %q, want %q", queued.Status, StatusQueued)
	}

	// The run has written the job by the time it calls the runner.
	<-runner.started
	close(runner.block)
	waitStatus(t, c, StatusComplete)
}
