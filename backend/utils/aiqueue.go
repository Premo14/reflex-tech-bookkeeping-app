package utils

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"reflex-tech-bookkeeping-app-api/events"
)

// ---------------------------------------------------------------------------
// Local AI readiness tracking, model download progress & receipt queue.
//
// The Ollama container downloads several GB of models on first start. Until they
// are present the AI cannot read receipts, so:
//   - a background monitor polls Ollama, drives the model pulls through Ollama's
//     /api/pull stream and records per-model download progress;
//   - receipts that arrive while the AI is not ready are held in a queue (the file
//     simply stays in the inbox) and are drained automatically once it is ready.
//
// The monitor is opt-in (StartAIMonitor). Until it is started the gate is inactive
// and receipts are processed immediately, which keeps unit tests and any embedding
// of this package unaffected.
// ---------------------------------------------------------------------------

// ErrQueuedForAI is returned by processFile when a receipt was deferred because the
// local AI is not ready yet. It is not a failure; the file is waiting in the queue.
var ErrQueuedForAI = errors.New("receipt queued until the local AI is ready")

const (
	// AIEventStatus is the SSE event carrying an AIStatusSnapshot payload.
	AIEventStatus = "AI_STATUS"

	defaultVisionModel = "qwen2.5vl:7b"
	defaultTextModel   = "llama3.1:8b"
)

var (
	aiPollNotReady     = 3 * time.Second
	aiPollReady        = 15 * time.Second
	aiPullRetryBackoff = 15 * time.Second
	aiTagsTimeout      = 3 * time.Second
	// aiNotifyInterval throttles progress broadcasts while a model is downloading.
	aiNotifyInterval = 750 * time.Millisecond
	// aiFailuresBeforeNotReady avoids flapping to "not ready" on one slow /api/tags call.
	aiFailuresBeforeNotReady = 2
)

// AIModelState is the download/installation state of one required model.
type AIModelState struct {
	Name      string  `json:"name"`
	Role      string  `json:"role"` // "vision" or "text"
	Installed bool    `json:"installed"`
	Pulling   bool    `json:"pulling"`
	Percent   float64 `json:"percent"` // 0-100
	Status    string  `json:"status,omitempty"`
	Total     int64   `json:"total"`
	Completed int64   `json:"completed"`
}

// AIQueuedFile describes one receipt waiting for the AI.
type AIQueuedFile struct {
	Name     string    `json:"name"`
	QueuedAt time.Time `json:"queuedAt"`
}

// AIExtractingFile describes one receipt currently undergoing OCR / AI extraction.
type AIExtractingFile struct {
	Name      string    `json:"name"`
	StartedAt time.Time `json:"startedAt"`
}

// AIExtractionResult records the outcome of a recently finished receipt extraction.
type AIExtractionResult struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Status     string    `json:"status"` // "success", "fallback", "duplicate", "error"
	Message    string    `json:"message"`
	FinishedAt time.Time `json:"finishedAt"`
}

// AIStatusSnapshot is the API/SSE view of the local AI, active extractions, and the receipt queue.
type AIStatusSnapshot struct {
	// Phase is one of: "connecting" (Ollama unreachable), "downloading" (models missing),
	// "error" (download failing, will retry), "ready".
	Phase           string               `json:"phase"`
	Ready           bool                 `json:"ready"`
	Percent         float64              `json:"percent"` // overall model download progress, 0-100
	CurrentModel    string               `json:"currentModel,omitempty"`
	Error           string               `json:"error,omitempty"`
	Models          []AIModelState       `json:"models"`
	Queued          int                  `json:"queued"`
	QueuedFiles     []AIQueuedFile       `json:"queuedFiles"`
	Extracting      int                  `json:"extracting"`
	ExtractingFiles []AIExtractingFile   `json:"extractingFiles"`
	RecentResults   []AIExtractionResult `json:"recentResults"`
	// Draining is true while queued receipts are being processed after the AI became ready.
	Draining bool `json:"draining"`
}

type aiQueueEntry struct {
	path     string
	name     string
	queuedAt time.Time
}

type aiExtractEntry struct {
	path      string
	name      string
	startedAt time.Time
}

const maxRecentExtractionResults = 50

type aiModelEntry struct {
	state  AIModelState
	layers map[string]*aiLayer // digest -> progress
}

type aiLayer struct{ total, completed int64 }

type aiTracker struct {
	mu sync.Mutex

	gateActive bool // set by StartAIMonitor; receipts are only deferred when true
	ready      bool
	reachable  bool
	failures   int
	pulling    bool
	lastError  string
	nextPullAt time.Time
	models     []*aiModelEntry

	queue         []aiQueueEntry
	extracting    []aiExtractEntry
	recentResults []AIExtractionResult
	recentSeq     uint64
	uploadNames   map[string]string // stored path -> original upload filename
	draining      bool
	lastBroadcast time.Time
}

var aiState = newAITracker()

func newAITracker() *aiTracker {
	return &aiTracker{uploadNames: make(map[string]string)}
}

// reset returns the tracker to its pristine, gate-inactive state (used by tests).
func (t *aiTracker) reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.gateActive, t.ready, t.reachable, t.pulling, t.draining = false, false, false, false, false
	t.failures = 0
	t.lastError = ""
	t.nextPullAt = time.Time{}
	t.models = nil
	t.queue = nil
	t.extracting = nil
	t.recentResults = nil
	t.recentSeq = 0
	t.uploadNames = make(map[string]string)
	t.lastBroadcast = time.Time{}
}

// ---------------------------------------------------------------------------
// Configuration helpers
// ---------------------------------------------------------------------------

func aiRequiredModels() []AIModelState {
	vision := strings.TrimSpace(os.Getenv("VISION_MODEL"))
	if vision == "" {
		vision = defaultVisionModel
	}
	text := strings.TrimSpace(os.Getenv("TEXT_MODEL"))
	if text == "" {
		text = defaultTextModel
	}
	// Text model first: it matches the pull order of ollama/entrypoint.sh.
	return []AIModelState{
		{Name: text, Role: "text"},
		{Name: vision, Role: "vision"},
	}
}

func ollamaBaseURL() string {
	host := strings.TrimSpace(os.Getenv("OLLAMA_HOST"))
	if host == "" {
		host = "ollama:11434"
	}
	if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		host = "http://" + host
	}
	return strings.TrimRight(host, "/")
}

// modelInstalled reports whether want (e.g. "llama3.1:8b" or "llama3.1") is among the
// installed model names reported by Ollama.
func modelInstalled(installed []string, want string) bool {
	want = strings.TrimSpace(want)
	if want == "" {
		return true
	}
	for _, n := range installed {
		if n == want {
			return true
		}
		if !strings.Contains(want, ":") && n == want+":latest" {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Snapshot
// ---------------------------------------------------------------------------

func (t *aiTracker) snapshotLocked() AIStatusSnapshot {
	snap := AIStatusSnapshot{
		Ready:           t.ready,
		Models:          make([]AIModelState, 0, len(t.models)),
		Queued:          len(t.queue),
		QueuedFiles:     make([]AIQueuedFile, 0, len(t.queue)),
		Extracting:      len(t.extracting),
		ExtractingFiles: make([]AIExtractingFile, 0, len(t.extracting)),
		RecentResults:   make([]AIExtractionResult, 0, len(t.recentResults)),
		Draining:        t.draining,
	}
	var pctSum float64
	for _, m := range t.models {
		s := m.state
		if s.Installed {
			s.Percent = 100
		}
		pctSum += s.Percent
		snap.Models = append(snap.Models, s)
		if s.Pulling && snap.CurrentModel == "" {
			snap.CurrentModel = s.Name
		}
	}
	if len(t.models) > 0 {
		snap.Percent = pctSum / float64(len(t.models))
	}
	for _, q := range t.queue {
		snap.QueuedFiles = append(snap.QueuedFiles, AIQueuedFile{Name: q.name, QueuedAt: q.queuedAt})
	}
	for _, ex := range t.extracting {
		snap.ExtractingFiles = append(snap.ExtractingFiles, AIExtractingFile{Name: ex.name, StartedAt: ex.startedAt})
	}
	snap.RecentResults = append(snap.RecentResults, t.recentResults...)

	switch {
	case t.ready:
		snap.Phase = "ready"
		snap.Percent = 100
		snap.CurrentModel = ""
	case !t.reachable:
		snap.Phase = "connecting"
	case t.lastError != "" && !t.pulling:
		snap.Phase = "error"
		snap.Error = t.lastError
	default:
		snap.Phase = "downloading"
	}
	return snap
}

// GetAIStatus returns the current AI readiness, download progress and queue.
func GetAIStatus() AIStatusSnapshot {
	aiState.mu.Lock()
	defer aiState.mu.Unlock()
	return aiState.snapshotLocked()
}

// notify broadcasts the current snapshot over SSE. Non-forced calls are throttled.
func (t *aiTracker) notify(force bool) {
	t.mu.Lock()
	if !force && time.Since(t.lastBroadcast) < aiNotifyInterval {
		t.mu.Unlock()
		return
	}
	t.lastBroadcast = time.Now()
	snap := t.snapshotLocked()
	t.mu.Unlock()
	events.Broadcast(AIEventStatus, snap)
}

// ---------------------------------------------------------------------------
// Queue
// ---------------------------------------------------------------------------

// ShouldQueueForAI reports whether receipts must currently wait for the AI.
func ShouldQueueForAI() bool {
	aiState.mu.Lock()
	defer aiState.mu.Unlock()
	return aiState.gateActive && !aiState.ready
}

// RegisterUploadName remembers the user's original filename for a stored upload so the
// queue can show something friendlier than a nanosecond timestamp.
func RegisterUploadName(storedPath, originalName string) {
	originalName = strings.TrimSpace(filepath.Base(originalName))
	if storedPath == "" || originalName == "" || originalName == "." {
		return
	}
	aiState.mu.Lock()
	aiState.uploadNames[storedPath] = originalName
	aiState.mu.Unlock()
}

// EnqueueForAI holds a receipt until the AI is ready or its turn in the queue arrives. Re-enqueueing is a no-op.
func EnqueueForAI(path string) {
	aiState.mu.Lock()
	for _, q := range aiState.queue {
		if q.path == path {
			aiState.mu.Unlock()
			return
		}
	}
	name := aiState.uploadNames[path]
	if name == "" {
		name = filepath.Base(path)
	}
	aiState.queue = append(aiState.queue, aiQueueEntry{path: path, name: name, queuedAt: time.Now()})
	aiState.mu.Unlock()
	log.Printf("🕒 Queued receipt %q (%d waiting).", name, GetAIStatus().Queued)
	aiState.notify(true)
}

// IsQueuedForAI reports whether path is currently waiting in the AI processing queue.
func IsQueuedForAI(path string) bool {
	aiState.mu.Lock()
	defer aiState.mu.Unlock()
	for _, q := range aiState.queue {
		if q.path == path {
			return true
		}
	}
	return false
}

// IsExtractingPath reports whether path is currently marked as actively extracting.
func IsExtractingPath(path string) bool {
	aiState.mu.Lock()
	defer aiState.mu.Unlock()
	for _, ex := range aiState.extracting {
		if ex.path == path {
			return true
		}
	}
	return false
}

// HasQueuedForAI reports whether any receipts are currently waiting in the AI queue.
func HasQueuedForAI() bool {
	aiState.mu.Lock()
	defer aiState.mu.Unlock()
	return len(aiState.queue) > 0
}

// TriggerAIQueueDrain starts draining the AI receipt queue in the background if the AI is ready.
func TriggerAIQueueDrain() {
	if !ShouldQueueForAI() && HasQueuedForAI() {
		go drainAIQueue()
	}
}

// runSingleAndDrain processes the initial receipt when the AI was idle and then drains
// any receipts that were queued while it was running.
func runSingleAndDrain(firstPath string) {
	if acquireInFlight(firstPath) {
		ocrWorkerSem <- struct{}{}
		err := processFile(firstPath)
		<-ocrWorkerSem
		releaseInFlight(firstPath)
		if err != nil && !errors.Is(err, ErrQueuedForAI) {
			log.Println("Error processing uploaded receipt:", err)
		} else if err == nil {
			broadcastDataUpdated()
		}
	}
	TriggerAIQueueDrain()
}

// EnqueueOrMarkExtracting coordinates sequential receipt processing for single and bulk uploads.
// If the local AI is not ready yet, or if another receipt is already extracting or queued,
// the receipt is appended to the FIFO queue and queued=true is returned.
// Otherwise (AI is ready and idle), this first receipt is marked as actively extracting
// and queued=false is returned.
func EnqueueOrMarkExtracting(path, originalName string) bool {
	if originalName != "" {
		RegisterUploadName(path, originalName)
	}
	aiState.mu.Lock()
	for _, q := range aiState.queue {
		if q.path == path {
			aiState.mu.Unlock()
			return true
		}
	}
	for _, ex := range aiState.extracting {
		if ex.path == path {
			aiState.mu.Unlock()
			return false
		}
	}
	notReady := aiState.gateActive && !aiState.ready
	busy := len(aiState.extracting) > 0 || len(aiState.queue) > 0 || aiState.draining
	liveGateReady := aiState.gateActive && aiState.ready
	aiState.mu.Unlock()

	if notReady || busy {
		EnqueueForAI(path)
		if !notReady {
			TriggerAIQueueDrain()
		}
		return true
	}

	MarkExtracting(path, originalName)
	if liveGateReady {
		go runSingleAndDrain(path)
	}
	return false
}

// dequeueFromAI removes a path from the queue (processed, failed, or gone).
func dequeueFromAI(path string) {
	aiState.mu.Lock()
	removed := false
	for i, q := range aiState.queue {
		if q.path == path {
			aiState.queue = append(aiState.queue[:i], aiState.queue[i+1:]...)
			removed = true
			break
		}
	}
	aiState.mu.Unlock()
	if removed {
		aiState.notify(true)
	}
}

// MarkExtracting records that a receipt is actively being processed by OCR / AI.
// Safe to call both on upload and when processFile begins; repeated calls for the
// same path are idempotent and preserve the friendly upload filename.
func MarkExtracting(path, originalName string) {
	if originalName != "" {
		RegisterUploadName(path, originalName)
	}
	aiState.mu.Lock()
	for _, ex := range aiState.extracting {
		if ex.path == path {
			aiState.mu.Unlock()
			return
		}
	}
	name := aiState.uploadNames[path]
	if name == "" {
		name = filepath.Base(path)
	}
	aiState.extracting = append(aiState.extracting, aiExtractEntry{
		path:      path,
		name:      name,
		startedAt: time.Now(),
	})
	aiState.mu.Unlock()
	aiState.notify(true)
}

// FinishExtracting removes path from active extractions and records the final outcome
// (unless status is empty, which simply cancels tracking without adding a result entry).
func FinishExtracting(path, status, message string) {
	aiState.mu.Lock()
	name := aiState.uploadNames[path]
	changed := false
	for i, ex := range aiState.extracting {
		if ex.path == path {
			if name == "" {
				name = ex.name
			}
			aiState.extracting = append(aiState.extracting[:i], aiState.extracting[i+1:]...)
			changed = true
			break
		}
	}
	delete(aiState.uploadNames, path)
	if status != "" {
		if name == "" {
			name = filepath.Base(path)
		}
		aiState.recentSeq++
		res := AIExtractionResult{
			ID:         fmt.Sprintf("%d-%d", time.Now().UnixMilli(), aiState.recentSeq),
			Name:       name,
			Status:     status,
			Message:    message,
			FinishedAt: time.Now(),
		}
		aiState.recentResults = append([]AIExtractionResult{res}, aiState.recentResults...)
		if len(aiState.recentResults) > maxRecentExtractionResults {
			aiState.recentResults = aiState.recentResults[:maxRecentExtractionResults]
		}
		changed = true
	}
	shouldDrain := len(aiState.queue) > 0 && (!aiState.gateActive || aiState.ready) && !aiState.draining
	aiState.mu.Unlock()
	if changed {
		aiState.notify(true)
	}
	if shouldDrain {
		go drainAIQueue()
	}
}

// cancelExtractingOnly removes path from active extractions without deleting uploadNames
// (used when a file is deferred back into the queue).
func cancelExtractingOnly(path string) {
	aiState.mu.Lock()
	changed := false
	for i, ex := range aiState.extracting {
		if ex.path == path {
			aiState.extracting = append(aiState.extracting[:i], aiState.extracting[i+1:]...)
			changed = true
			break
		}
	}
	aiState.mu.Unlock()
	if changed {
		aiState.notify(true)
	}
}

// ClearRecentExtractions clears recent extraction outcomes and notifies SSE listeners.
func ClearRecentExtractions() {
	aiState.mu.Lock()
	had := len(aiState.recentResults) > 0
	aiState.recentResults = nil
	aiState.mu.Unlock()
	if had {
		aiState.notify(true)
	}
}

func (t *aiTracker) queuedPaths() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	paths := make([]string, 0, len(t.queue))
	for _, q := range t.queue {
		paths = append(paths, q.path)
	}
	return paths
}

// drainAIQueue processes every queued receipt, oldest first, one at a time (local
// inference is slow and CPU/GPU-bound). It exits early if the AI goes away again.
func drainAIQueue() {
	t := aiState
	t.mu.Lock()
	if t.draining {
		t.mu.Unlock()
		return
	}
	t.draining = true
	t.mu.Unlock()
	t.notify(true)

	defer func() {
		t.mu.Lock()
		t.draining = false
		t.mu.Unlock()
		t.notify(true)
	}()

	for {
		progressed := false
		for _, path := range t.queuedPaths() {
			if ShouldQueueForAI() {
				return // AI dropped out again; stay queued
			}
			if _, err := os.Stat(path); err != nil {
				dequeueFromAI(path) // removed or moved (e.g. dropbox location changed)
				FinishExtracting(path, "", "")
				continue
			}
			if !acquireInFlight(path) {
				continue // a watcher goroutine is already handling it
			}
			ocrWorkerSem <- struct{}{}
			err := processFile(path) // dequeues the path itself
			<-ocrWorkerSem
			releaseInFlight(path)
			progressed = true
			if err != nil && !errors.Is(err, ErrQueuedForAI) {
				log.Printf("Error processing queued file %s: %v", path, err)
				dequeueFromAI(path)
				continue
			}
			broadcastDataUpdated()
			break // Re-evaluate t.queuedPaths() from the front after each finished receipt
		}
		if !progressed {
			return
		}
	}
}

func broadcastDataUpdated() {
	events.Broadcast("TRANSACTIONS_UPDATED", nil)
	events.Broadcast("EXPENSES_UPDATED", nil)
	events.Broadcast("QUEUE_UPDATED", nil)
	events.Broadcast("ACCOUNTS_UPDATED", nil)
}

// ---------------------------------------------------------------------------
// Monitor: readiness polling + model pulls
// ---------------------------------------------------------------------------

// StartAIMonitor activates the receipt gate and starts the readiness/download monitor.
// It performs one synchronous check first so that files already waiting in the inbox at
// startup are queued (rather than sent to an AI that is not up yet).
func StartAIMonitor(stop <-chan struct{}) {
	t := aiState
	t.mu.Lock()
	t.gateActive = true
	if len(t.models) == 0 {
		for _, m := range aiRequiredModels() {
			m := m
			t.models = append(t.models, &aiModelEntry{state: m, layers: map[string]*aiLayer{}})
		}
	}
	t.mu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-stop
		cancel()
		// A stopped monitor can no longer tell when the AI becomes ready, so stop gating.
		t.mu.Lock()
		t.gateActive = false
		t.mu.Unlock()
	}()

	pollNotReady, pollReady := aiPollNotReady, aiPollReady // captured once; tests may override later
	t.poll(ctx)
	go func() {
		for {
			t.mu.Lock()
			wait := pollNotReady
			if t.ready {
				wait = pollReady
			}
			t.mu.Unlock()
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
				t.poll(ctx)
			}
		}
	}()
}

func fetchOllamaModelNames(ctx context.Context, base string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, aiTagsTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama /api/tags returned %d", resp.StatusCode)
	}
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(body.Models))
	for _, m := range body.Models {
		names = append(names, m.Name)
	}
	return names, nil
}

// poll checks Ollama once, updates readiness, starts pulls when models are missing and
// drains the queue on a not-ready -> ready transition.
func (t *aiTracker) poll(ctx context.Context) {
	base := ollamaBaseURL()
	names, err := fetchOllamaModelNames(ctx, base)

	t.mu.Lock()
	wasReady := t.ready
	if err != nil {
		t.failures++
		if t.ready && t.failures < aiFailuresBeforeNotReady {
			t.mu.Unlock()
			return
		}
		t.reachable = false
		t.ready = false
		changed := wasReady || t.lastError != ""
		t.lastError = ""
		t.mu.Unlock()
		if changed {
			t.notify(true)
		}
		return
	}
	t.failures = 0
	t.reachable = true

	allInstalled := true
	for _, m := range t.models {
		installed := modelInstalled(names, m.state.Name)
		m.state.Installed = installed
		if installed {
			m.state.Pulling = false
			m.state.Percent = 100
		} else {
			allInstalled = false
		}
	}
	t.ready = allInstalled
	if allInstalled {
		t.lastError = ""
	}
	startPull := !allInstalled && !t.pulling && time.Now().After(t.nextPullAt)
	if startPull {
		t.pulling = true
	}
	becameReady := allInstalled && !wasReady
	t.mu.Unlock()

	if startPull {
		go t.pullMissing(ctx, base)
	}
	if becameReady {
		log.Println("✅ Local AI is ready; processing queued receipts.")
		t.notify(true)
		go drainAIQueue()
		return
	}
	if !allInstalled {
		t.notify(false)
	}
}

// pullMissing downloads every model that is not installed, in order.
func (t *aiTracker) pullMissing(ctx context.Context, base string) {
	succeeded := false
	defer func() {
		t.mu.Lock()
		t.pulling = false
		for _, m := range t.models {
			m.state.Pulling = false
		}
		t.mu.Unlock()
		if succeeded && ctx.Err() == nil {
			t.poll(ctx)
			return
		}
		t.notify(true)
	}()

	t.mu.Lock()
	var todo []*aiModelEntry
	for _, m := range t.models {
		if !m.state.Installed {
			todo = append(todo, m)
		}
	}
	t.mu.Unlock()

	for _, m := range todo {
		if err := t.pullModel(ctx, base, m); err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("⚠️ Pulling model %s failed: %v (will retry)", m.state.Name, err)
			t.mu.Lock()
			t.lastError = fmt.Sprintf("Downloading %s failed: %v", m.state.Name, err)
			t.nextPullAt = time.Now().Add(aiPullRetryBackoff)
			t.mu.Unlock()
			return
		}
	}
	succeeded = true
}

type ollamaPullLine struct {
	Status    string `json:"status"`
	Digest    string `json:"digest"`
	Total     int64  `json:"total"`
	Completed int64  `json:"completed"`
	Error     string `json:"error"`
}

// pullModel streams POST /api/pull and records progress. Concurrent pulls of the same model
// (e.g. ollama/entrypoint.sh doing the same work) share the underlying download in Ollama.
func (t *aiTracker) pullModel(ctx context.Context, base string, m *aiModelEntry) error {
	t.mu.Lock()
	name := m.state.Name
	m.state.Pulling = true
	m.state.Status = "starting"
	m.layers = map[string]*aiLayer{}
	t.lastError = ""
	t.mu.Unlock()
	t.notify(true)

	payload, _ := json.Marshal(map[string]any{"model": name, "stream": true})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/pull", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req) // no overall timeout: pulls take minutes
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ollama /api/pull returned %d", resp.StatusCode)
	}

	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	sawSuccess := false
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg ollamaPullLine
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		if msg.Error != "" {
			return errors.New(msg.Error)
		}
		t.applyPullLine(m, msg)
		if msg.Status == "success" {
			sawSuccess = true
		}
		t.notify(false)
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if !sawSuccess {
		return errors.New("download stream ended before completion")
	}

	t.mu.Lock()
	m.state.Installed = true
	m.state.Pulling = false
	m.state.Percent = 100
	m.state.Status = "success"
	t.mu.Unlock()
	t.notify(true)
	return nil
}

// applyPullLine folds one Ollama pull progress line into the model's layer totals.
func (t *aiTracker) applyPullLine(m *aiModelEntry, msg ollamaPullLine) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if msg.Status != "" {
		m.state.Status = msg.Status
	}
	if msg.Digest != "" && msg.Total > 0 {
		l := m.layers[msg.Digest]
		if l == nil {
			l = &aiLayer{}
			m.layers[msg.Digest] = l
		}
		l.total = msg.Total
		if msg.Completed > l.completed {
			l.completed = msg.Completed
		}
	}
	var total, completed int64
	for _, l := range m.layers {
		total += l.total
		completed += l.completed
	}
	m.state.Total, m.state.Completed = total, completed
	if total > 0 {
		pct := float64(completed) / float64(total) * 100
		if pct > 99.9 && msg.Status != "success" {
			pct = 99.9 // reserve 100% for "installed" (verification/manifest still pending)
		}
		if pct > m.state.Percent {
			m.state.Percent = pct
		}
	}
}
