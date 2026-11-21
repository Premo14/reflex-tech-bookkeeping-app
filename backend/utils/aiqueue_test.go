package utils

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"reflex-tech-bookkeeping-app-api/constants"
	"reflex-tech-bookkeeping-app-api/models"
)

// resetAIState clears the global tracker before and after a test. State is reset in place
// (rather than swapping the pointer) so late background goroutines never race a reassignment.
func resetAIState(t *testing.T) {
	t.Helper()
	aiState.reset()
	t.Cleanup(func() {
		time.Sleep(50 * time.Millisecond) // let stopped monitor goroutines wind down
		aiState.reset()
	})
}

func TestModelInstalled(t *testing.T) {
	installed := []string{"llama3.1:8b", "qwen2.5vl:7b", "foo:latest"}
	cases := []struct {
		want string
		ok   bool
	}{
		{"llama3.1:8b", true},
		{"qwen2.5vl:7b", true},
		{"qwen2.5vl:3b", false}, // different tag is a different model
		{"foo", true},           // bare name resolves to :latest
		{"bar", false},
		{"", true},
	}
	for _, c := range cases {
		if got := modelInstalled(installed, c.want); got != c.ok {
			t.Errorf("modelInstalled(%q) = %v, want %v", c.want, got, c.ok)
		}
	}
}

func TestAIRequiredModels_EnvOverride(t *testing.T) {
	t.Setenv("VISION_MODEL", "qwen2.5vl:3b")
	t.Setenv("TEXT_MODEL", "")
	models := aiRequiredModels()
	if len(models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(models))
	}
	got := map[string]string{}
	for _, m := range models {
		got[m.Role] = m.Name
	}
	if got["vision"] != "qwen2.5vl:3b" || got["text"] != defaultTextModel {
		t.Errorf("unexpected models: %v", got)
	}
}

func TestApplyPullLine_PercentIsMonotonicAndCappedBelow100(t *testing.T) {
	tr := newAITracker()
	m := &aiModelEntry{state: AIModelState{Name: "x"}, layers: map[string]*aiLayer{}}

	tr.applyPullLine(m, ollamaPullLine{Status: "pulling manifest"})
	if m.state.Percent != 0 {
		t.Errorf("manifest line should not move progress, got %v", m.state.Percent)
	}
	tr.applyPullLine(m, ollamaPullLine{Status: "pulling aaa", Digest: "aaa", Total: 1000, Completed: 250})
	if m.state.Percent != 25 {
		t.Errorf("expected 25%%, got %v", m.state.Percent)
	}
	// A new small layer appearing must not make the bar go backwards.
	tr.applyPullLine(m, ollamaPullLine{Status: "pulling bbb", Digest: "bbb", Total: 1000, Completed: 0})
	if m.state.Percent != 25 {
		t.Errorf("progress must not regress, got %v", m.state.Percent)
	}
	tr.applyPullLine(m, ollamaPullLine{Status: "pulling aaa", Digest: "aaa", Total: 1000, Completed: 1000})
	tr.applyPullLine(m, ollamaPullLine{Status: "pulling bbb", Digest: "bbb", Total: 1000, Completed: 1000})
	if m.state.Percent >= 100 {
		t.Errorf("must stay below 100 until the model is installed, got %v", m.state.Percent)
	}
}

func TestAIQueue_EnqueueDedupeNamesAndDequeue(t *testing.T) {
	resetAIState(t)

	if ShouldQueueForAI() {
		t.Fatal("gate must be inactive until StartAIMonitor runs")
	}

	RegisterUploadName("/inbox/123.png", "lunch receipt.png")
	EnqueueForAI("/inbox/123.png")
	EnqueueForAI("/inbox/123.png") // duplicate is ignored
	EnqueueForAI("/inbox/456.pdf") // no original name registered

	snap := GetAIStatus()
	if snap.Queued != 2 || len(snap.QueuedFiles) != 2 {
		t.Fatalf("expected 2 queued, got %+v", snap)
	}
	if snap.QueuedFiles[0].Name != "lunch receipt.png" || snap.QueuedFiles[1].Name != "456.pdf" {
		t.Errorf("unexpected names/order: %+v", snap.QueuedFiles)
	}

	dequeueFromAI("/inbox/123.png")
	if got := GetAIStatus().Queued; got != 1 {
		t.Errorf("expected 1 queued after dequeue, got %d", got)
	}
}

func TestGetAIStatus_Phases(t *testing.T) {
	resetAIState(t)
	tr := aiState
	tr.models = []*aiModelEntry{
		{state: AIModelState{Name: "a", Installed: true}},
		{state: AIModelState{Name: "b", Pulling: true, Percent: 50}},
	}

	if p := GetAIStatus().Phase; p != "connecting" {
		t.Errorf("unreachable Ollama should be 'connecting', got %q", p)
	}
	tr.reachable = true
	tr.pulling = true
	snap := GetAIStatus()
	if snap.Phase != "downloading" || snap.CurrentModel != "b" || snap.Percent != 75 {
		t.Errorf("unexpected downloading snapshot: %+v", snap)
	}
	tr.pulling = false
	tr.lastError = "boom"
	if snap := GetAIStatus(); snap.Phase != "error" || snap.Error != "boom" {
		t.Errorf("unexpected error snapshot: %+v", snap)
	}
	tr.ready = true
	if snap := GetAIStatus(); snap.Phase != "ready" || snap.Percent != 100 {
		t.Errorf("unexpected ready snapshot: %+v", snap)
	}
}

// fakeOllama simulates a fresh Ollama: no models until each is pulled.
func fakeOllama(t *testing.T, pulls *int32) *httptest.Server {
	t.Helper()
	installed := map[string]bool{}
	var mu = make(chan struct{}, 1)
	lock := func() { mu <- struct{}{} }
	unlock := func() { <-mu }

	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, r *http.Request) {
		lock()
		defer unlock()
		var out struct {
			Models []map[string]string `json:"models"`
		}
		for name, ok := range installed {
			if ok {
				out.Models = append(out.Models, map[string]string{"name": name})
			}
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/api/pull", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(pulls, 1)
		var req struct {
			Model string `json:"model"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "application/x-ndjson")
		fl := w.(http.Flusher)
		fmt.Fprintln(w, `{"status":"pulling manifest"}`)
		for _, c := range []int{0, 500, 1000} {
			fmt.Fprintf(w, `{"status":"pulling abc","digest":"sha256:abc","total":1000,"completed":%d}`+"\n", c)
			fl.Flush()
		}
		fmt.Fprintln(w, `{"status":"verifying sha256 digest"}`)
		fmt.Fprintln(w, `{"status":"success"}`)
		lock()
		installed[req.Model] = true
		unlock()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestAIMonitor_PullsMissingModelsThenBecomesReady(t *testing.T) {
	resetAIState(t)
	var pulls int32
	srv := fakeOllama(t, &pulls)
	t.Setenv("OLLAMA_HOST", srv.URL)
	t.Setenv("VISION_MODEL", "vision:1b")
	t.Setenv("TEXT_MODEL", "text:1b")

	origNot, origReady := aiPollNotReady, aiPollReady
	aiPollNotReady, aiPollReady = 20*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { aiPollNotReady, aiPollReady = origNot, origReady })

	stop := make(chan struct{})
	defer close(stop)
	StartAIMonitor(stop)

	if !ShouldQueueForAI() {
		t.Fatal("receipts must be queued while models are missing")
	}

	deadline := time.Now().Add(5 * time.Second)
	for !GetAIStatus().Ready {
		if time.Now().After(deadline) {
			t.Fatalf("AI never became ready: %+v", GetAIStatus())
		}
		time.Sleep(20 * time.Millisecond)
	}

	if got := atomic.LoadInt32(&pulls); got != 2 {
		t.Errorf("expected exactly 2 pulls (one per model), got %d", got)
	}
	snap := GetAIStatus()
	if snap.Phase != "ready" || snap.Percent != 100 || ShouldQueueForAI() {
		t.Errorf("unexpected ready snapshot: %+v", snap)
	}
	for _, m := range snap.Models {
		if !m.Installed || m.Percent != 100 {
			t.Errorf("model not fully installed: %+v", m)
		}
	}
}

func TestAIMonitor_UnreachableOllamaKeepsQueueing(t *testing.T) {
	resetAIState(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens any more
	t.Setenv("OLLAMA_HOST", url)

	stop := make(chan struct{})
	defer close(stop)
	StartAIMonitor(stop)

	snap := GetAIStatus()
	if snap.Phase != "connecting" || snap.Ready || !ShouldQueueForAI() {
		t.Errorf("unexpected snapshot for unreachable Ollama: %+v", snap)
	}
}

func TestProcessFile_QueuesUntilAIReadyThenDrains(t *testing.T) {
	resetAIState(t)
	database := setupTestDB(t)
	// :memory: SQLite is per-connection; processFile kicks off an async reconciliation, so pin
	// the pool to one connection and give that goroutine a moment to finish before db.DB is restored.
	if sqlDB, err := database.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	t.Cleanup(func() {
		time.Sleep(50 * time.Millisecond) // let the async `go RunReconciliation()` start...
		reconciliationMutex.Lock()        // ...and wait for it to finish
		reconciliationMutex.Unlock()
	})
	seedExpenseAccounts(database)

	docDir := filepath.Join(t.TempDir(), "document-data")
	if _, err := constants.SetDropboxLocation(docDir); err != nil {
		t.Skipf("cannot prepare document directory: %v", err)
	}

	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"timestamp":"2026-03-04T00:00:00Z","vendor":"Queued Store","description":"Queued receipt","amount":12.34,"taxAmount":1,"currencyCode":"USD","tender":"card","chartAccountId":null}`))
	}))
	defer mock.Close()
	t.Setenv("FILE_PROCESSOR_URL", mock.URL+"/process")

	inbox := constants.GetInboxPath()
	file := filepath.Join(inbox, "1700000000.png")
	if err := os.WriteFile(file, []byte("fake png bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	RegisterUploadName(file, "scan.png")

	// AI is "starting": gate active, not ready.
	aiState.mu.Lock()
	aiState.gateActive = true
	aiState.mu.Unlock()

	if err := processFile(file); err != ErrQueuedForAI {
		t.Fatalf("expected ErrQueuedForAI, got %v", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("queued file must stay in the inbox: %v", err)
	}
	snap := GetAIStatus()
	if snap.Queued != 1 || snap.QueuedFiles[0].Name != "scan.png" {
		t.Fatalf("expected scan.png to be queued, got %+v", snap)
	}
	var expenses int64
	database.Model(&models.Expense{}).Count(&expenses)
	if expenses != 0 {
		t.Fatalf("nothing may be extracted while queued, got %d expenses", expenses)
	}

	// AI becomes ready: the queue drains.
	aiState.mu.Lock()
	aiState.ready = true
	aiState.mu.Unlock()
	drainAIQueue()

	if got := GetAIStatus().Queued; got != 0 {
		t.Errorf("queue should be empty after drain, got %d", got)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("drained file should have left the inbox (err=%v)", err)
	}
	database.Model(&models.Expense{}).Count(&expenses)
	if expenses != 1 {
		t.Errorf("expected 1 expense after drain, got %d", expenses)
	}
	snap = GetAIStatus()
	if snap.Extracting != 0 || len(snap.RecentResults) != 1 {
		t.Fatalf("expected 0 extracting and 1 recent result after drain, got %+v", snap)
	}
	if snap.RecentResults[0].Name != "scan.png" || snap.RecentResults[0].Status != "success" {
		t.Errorf("unexpected recent extraction result: %+v", snap.RecentResults[0])
	}
}

func TestExtractingLifecycleAndFallbackOutcome(t *testing.T) {
	resetAIState(t)
	database := setupTestDB(t)
	if sqlDB, err := database.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	seedExpenseAccounts(database)

	docDir := filepath.Join(t.TempDir(), "document-data")
	if _, err := constants.SetDropboxLocation(docDir); err != nil {
		t.Skipf("cannot prepare document directory: %v", err)
	}

	// Simulate an AI server that blocks briefly so we can observe the active extracting state,
	// then fails with 500 so processFile records a fallback outcome.
	started := make(chan struct{})
	release := make(chan struct{})
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-started:
		default:
			close(started)
		}
		<-release
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer mock.Close()
	t.Setenv("FILE_PROCESSOR_URL", mock.URL+"/process")

	inbox := constants.GetInboxPath()
	file := filepath.Join(inbox, "1700000123.png")
	if err := os.WriteFile(file, []byte("fake png bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	MarkExtracting(file, "dinner.png")

	done := make(chan error, 1)
	go func() {
		done <- processFile(file)
	}()

	<-started
	snap := GetAIStatus()
	if snap.Extracting != 1 || len(snap.ExtractingFiles) != 1 || snap.ExtractingFiles[0].Name != "dinner.png" {
		close(release)
		t.Fatalf("expected dinner.png to be actively extracting, got %+v", snap)
	}
	close(release)

	if err := <-done; err != nil {
		t.Fatalf("expected fallback completion without error, got %v", err)
	}

	snap = GetAIStatus()
	if snap.Extracting != 0 {
		t.Errorf("expected extracting=0 after completion, got %d", snap.Extracting)
	}
	if len(snap.RecentResults) != 1 || snap.RecentResults[0].Status != "fallback" || snap.RecentResults[0].Name != "dinner.png" {
		t.Errorf("expected fallback result for dinner.png, got %+v", snap.RecentResults)
	}

	ClearRecentExtractions()
	if got := len(GetAIStatus().RecentResults); got != 0 {
		t.Errorf("expected recent results cleared, got %d", got)
	}
}
