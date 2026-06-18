package scheduler

import (
	"context"
	"errors"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gitlab.ecoex.ir/a.biklari/dbctl/internal/store"
	"gitlab.ecoex.ir/a.biklari/dbctl/pkg/core/logger"
)

// fakeRepo is an in-memory scheduler.Repo for unit tests.
type fakeRepo struct {
	mu        sync.Mutex
	defs      map[string]*store.ScheduledTaskDefinition
	runs      []*store.ScheduledRun
	seq       int64
	triggered []string
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{defs: map[string]*store.ScheduledTaskDefinition{}}
}

func (f *fakeRepo) List(context.Context) ([]*store.ClusterSummary, error) { return nil, nil }
func (f *fakeRepo) Get(context.Context, string) (*store.Cluster, error) {
	return nil, store.ErrNotFound
}

func (f *fakeRepo) StartScheduledRun(_ context.Context, key string, at time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
	f.runs = append(f.runs, &store.ScheduledRun{ID: f.seq, ProbeKey: key, StartedAt: at, Status: "running"})
	return f.seq, nil
}

func (f *fakeRepo) FinishScheduledRun(_ context.Context, id int64, status string, fin time.Time, _, _ int, rows int64, emsg, logOutput string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.runs {
		if r.ID == id {
			r.Status = status
			r.FinishedAt = &fin
			r.RowsWritten = rows
			if emsg != "" {
				r.ErrorMsg = &emsg
			}
			if logOutput != "" {
				r.LogOutput = &logOutput
			}
		}
	}
	return nil
}

func (f *fakeRepo) ListScheduledRuns(_ context.Context, limit int) ([]*store.ScheduledRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*store.ScheduledRun, len(f.runs))
	copy(out, f.runs)
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeRepo) ListLatestScheduledRunsPerTask(_ context.Context) ([]*store.ScheduledRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	latest := map[string]*store.ScheduledRun{}
	for _, r := range f.runs {
		if existing, seen := latest[r.ProbeKey]; !seen || r.StartedAt.After(existing.StartedAt) {
			latest[r.ProbeKey] = r
		}
	}
	out := make([]*store.ScheduledRun, 0, len(latest))
	for _, r := range latest {
		out = append(out, r)
	}
	return out, nil
}

func (f *fakeRepo) ListTaskDefinitions(context.Context) ([]*store.ScheduledTaskDefinition, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]*store.ScheduledTaskDefinition, 0, len(f.defs))
	for _, d := range f.defs {
		cp := *d
		out = append(out, &cp)
	}
	return out, nil
}

func (f *fakeRepo) GetTaskDefinition(_ context.Context, key string) (*store.ScheduledTaskDefinition, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d, ok := f.defs[key]; ok {
		cp := *d
		return &cp, nil
	}
	return nil, store.ErrNotFound
}

func (f *fakeRepo) SeedTaskDefinition(_ context.Context, def *store.ScheduledTaskDefinition) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.defs[def.ProbeKey]; ok {
		return nil // ON CONFLICT DO NOTHING
	}
	cp := *def
	f.defs[def.ProbeKey] = &cp
	return nil
}

func (f *fakeRepo) UpdateTaskDefinition(_ context.Context, key string, enabled *bool, interval *int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.defs[key]
	if !ok {
		return store.ErrNotFound
	}
	if enabled != nil {
		d.Enabled = *enabled
	}
	if interval != nil {
		d.IntervalSeconds = *interval
	}
	return nil
}

func (f *fakeRepo) ClaimTriggeredTasks(_ context.Context) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.triggered
	f.triggered = nil
	return out, nil
}

func (f *fakeRepo) RequestTaskTrigger(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.defs[key]; !ok {
		return store.ErrNotFound
	}
	f.triggered = append(f.triggered, key)
	return nil
}

func testLogger(t *testing.T) *logger.Logger {
	t.Helper()
	l, err := logger.New("error", "json", "")
	if err != nil {
		t.Fatalf("logger: %v", err)
	}
	return l
}

// fakeMaint is a controllable Maintenance task for guard/seed tests.
type fakeMaint struct {
	key      string
	interval time.Duration
	ran      int32
	started  chan struct{}
	release  chan struct{}
}

func (f *fakeMaint) Key() string                    { return f.key }
func (f *fakeMaint) DisplayName() string            { return f.key }
func (f *fakeMaint) Description() string            { return "" }
func (f *fakeMaint) Type() string                   { return TypeCleanup }
func (f *fakeMaint) DefaultInterval() time.Duration { return f.interval }
func (f *fakeMaint) Run(context.Context, *Run) error {
	atomic.AddInt32(&f.ran, 1)
	if f.started != nil {
		f.started <- struct{}{}
	}
	if f.release != nil {
		<-f.release
	}
	return nil
}

func TestSeedIdempotencyPreservesEdits(t *testing.T) {
	repo := newFakeRepo()
	s := New(repo, nil, nil, testLogger(t))
	task := &fakeMaint{key: "cleanup_demo", interval: time.Hour}
	s.Register(task)

	ctx := context.Background()
	s.seed(ctx)

	// Simulate a user disabling + retiming the task.
	off := false
	custom := 99
	if err := repo.UpdateTaskDefinition(ctx, "cleanup_demo", &off, &custom); err != nil {
		t.Fatalf("update: %v", err)
	}

	// Re-seeding (e.g. on restart) must not clobber the edits.
	s.seed(ctx)
	d, err := repo.GetTaskDefinition(ctx, "cleanup_demo")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if d.Enabled {
		t.Errorf("re-seed clobbered enabled flag: want disabled")
	}
	if d.IntervalSeconds != 99 {
		t.Errorf("re-seed clobbered interval: want 99, got %d", d.IntervalSeconds)
	}
}

func TestRegisterDeduplicates(t *testing.T) {
	s := New(newFakeRepo(), nil, nil, testLogger(t))
	s.Register(&fakeMaint{key: "dup", interval: time.Hour})
	s.Register(&fakeMaint{key: "dup", interval: time.Minute})
	if len(s.tasks) != 1 {
		t.Errorf("duplicate key registered: want 1 task, got %d", len(s.tasks))
	}
}

func TestUpdateTaskUnknown(t *testing.T) {
	s := New(newFakeRepo(), nil, nil, testLogger(t))
	if err := s.UpdateTask(context.Background(), "nope", nil, nil); !errors.Is(err, ErrUnknownTask) {
		t.Errorf("want ErrUnknownTask, got %v", err)
	}
}

func TestTriggerNowUnknown(t *testing.T) {
	s := New(newFakeRepo(), nil, nil, testLogger(t))
	if err := s.TriggerNow(context.Background(), "nope"); !errors.Is(err, ErrUnknownTask) {
		t.Errorf("want ErrUnknownTask, got %v", err)
	}
}

func TestTriggerNowRunningGuard(t *testing.T) {
	repo := newFakeRepo()
	s := New(repo, nil, nil, testLogger(t))
	task := &fakeMaint{
		key:      "blocker",
		interval: time.Hour,
		started:  make(chan struct{}, 1),
		release:  make(chan struct{}),
	}
	s.Register(task)
	ctx := context.Background()

	if err := s.TriggerNow(ctx, "blocker"); err != nil {
		t.Fatalf("first trigger: %v", err)
	}
	<-task.started // task is now running and holds the guard

	if err := s.TriggerNow(ctx, "blocker"); !errors.Is(err, ErrTaskRunning) {
		t.Errorf("second trigger: want ErrTaskRunning, got %v", err)
	}

	close(task.release) // let the first run finish and release the guard

	// The guard should clear; a later trigger eventually succeeds.
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := s.TriggerNow(ctx, "blocker")
		if err == nil {
			break
		}
		if !errors.Is(err, ErrTaskRunning) {
			t.Fatalf("unexpected trigger error: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatal("guard never released")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestListTasksEnrichment(t *testing.T) {
	repo := newFakeRepo()
	s := New(repo, nil, nil, testLogger(t))
	ctx := context.Background()

	// Three definitions: disabled, enabled-with-failed-run, enabled-with-ok-run.
	repo.defs["disabled_task"] = &store.ScheduledTaskDefinition{ProbeKey: "disabled_task", TaskType: TypeCleanup, Enabled: false, IntervalSeconds: 60}
	repo.defs["err_task"] = &store.ScheduledTaskDefinition{ProbeKey: "err_task", TaskType: TypeCollection, Enabled: true, IntervalSeconds: 30}
	repo.defs["ok_task"] = &store.ScheduledTaskDefinition{ProbeKey: "ok_task", TaskType: TypeCollection, Enabled: true, IntervalSeconds: 30}

	start := time.Now().Add(-10 * time.Second)
	fin := start.Add(time.Second)
	repo.runs = []*store.ScheduledRun{
		{ID: 1, ProbeKey: "err_task", StartedAt: start, FinishedAt: &fin, Status: "failed"},
		{ID: 2, ProbeKey: "ok_task", StartedAt: start, FinishedAt: &fin, Status: "ok"},
	}

	defs, err := s.ListTasks(ctx)
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	byKey := map[string]*store.ScheduledTaskDefinition{}
	for _, d := range defs {
		byKey[d.ProbeKey] = d
	}

	if got := byKey["disabled_task"].Status; got != StatusDisabled {
		t.Errorf("disabled_task status: want %q, got %q", StatusDisabled, got)
	}
	if byKey["disabled_task"].NextRunAt != nil {
		t.Errorf("disabled_task should have no next run")
	}
	if got := byKey["err_task"].Status; got != StatusError {
		t.Errorf("err_task status: want %q, got %q", StatusError, got)
	}
	if got := byKey["ok_task"].Status; got != StatusWaiting {
		t.Errorf("ok_task status: want %q, got %q", StatusWaiting, got)
	}
	// next_run = last run start + interval (30s).
	if byKey["ok_task"].NextRunAt == nil {
		t.Fatal("ok_task should have a next run")
	}
	wantNext := start.Add(30 * time.Second)
	if !byKey["ok_task"].NextRunAt.Equal(wantNext) {
		t.Errorf("ok_task next run: want %v, got %v", wantNext, *byKey["ok_task"].NextRunAt)
	}
}
