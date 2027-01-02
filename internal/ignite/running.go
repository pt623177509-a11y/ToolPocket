package ignite

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// runningRecord remembers one service process started by Ignite so a later
// launch can find and adopt it after Ignite exits while keeping services alive.
type runningRecord struct {
	ID        string    `json:"id"`
	PID       int       `json:"pid"`
	Token     string    `json:"token,omitempty"`
	StartedAt time.Time `json:"started_at,omitempty"`
}

type runningFile struct {
	Services map[string]runningRecord `json:"services"`
}

func (e *Engine) runningPath() string {
	return filepath.Join(e.dataDir, "running.json")
}

func (e *Engine) loadRunningRecords() map[string]runningRecord {
	out := map[string]runningRecord{}
	if e == nil || e.dataDir == "" {
		return out
	}
	raw, err := os.ReadFile(e.runningPath())
	if err != nil {
		return out
	}
	var rf runningFile
	if json.Unmarshal(raw, &rf) != nil || rf.Services == nil {
		return out
	}
	return rf.Services
}

// saveRunningLocked writes the running records atomically. e.runMu is held.
func (e *Engine) saveRunningLocked() {
	if e == nil || e.dataDir == "" {
		return
	}
	if e.running == nil {
		e.running = map[string]runningRecord{}
	}
	raw, err := json.MarshalIndent(runningFile{Services: e.running}, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(e.dataDir, 0o755)
	tmp := e.runningPath() + ".tmp"
	if os.WriteFile(tmp, raw, 0o644) == nil {
		_ = os.Rename(tmp, e.runningPath())
	}
}

func (e *Engine) recordRunning(id string, pid int, token string) {
	if e == nil || e.dataDir == "" || pid <= 0 {
		return
	}
	e.runMu.Lock()
	defer e.runMu.Unlock()
	if e.running == nil {
		e.running = map[string]runningRecord{}
	}
	e.running[id] = runningRecord{ID: id, PID: pid, Token: token, StartedAt: time.Now()}
	e.saveRunningLocked()
}

func (e *Engine) clearRunning(id string) {
	if e == nil || e.dataDir == "" {
		return
	}
	e.runMu.Lock()
	defer e.runMu.Unlock()
	if e.running == nil {
		return
	}
	if _, ok := e.running[id]; !ok {
		return
	}
	delete(e.running, id)
	e.saveRunningLocked()
}

func (e *Engine) clearAllRunning() {
	if e == nil || e.dataDir == "" {
		return
	}
	e.runMu.Lock()
	defer e.runMu.Unlock()
	e.running = map[string]runningRecord{}
	e.saveRunningLocked()
}

// restoreRunning adopts service processes that were still alive when Ignite
// last exited. Dead or mismatched records (PID reuse, removed services) are
// dropped.
func (e *Engine) restoreRunning() {
	recs := e.loadRunningRecords()
	e.runMu.Lock()
	e.running = map[string]runningRecord{}
	for id, rec := range recs {
		svc, ok := e.Service(id)
		if !ok || rec.PID <= 0 || !processMatches(rec.PID, rec.Token) {
			continue
		}
		e.running[id] = rec
		e.adoptRuntime(svc, rec)
	}
	e.saveRunningLocked()
	e.runMu.Unlock()
}

func (e *Engine) adoptRuntime(svc Service, rec runningRecord) {
	rt := e.Runtime(svc.ID)
	path := e.LogPath(svc.ID)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	lines, pending, offset := readLogSnapshot(path, 2*1024*1024)
	logFile, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		logFile = nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	rt.mu.Lock()
	if rt.logFile != nil {
		_ = rt.logFile.Close()
	}
	rt.status = StatusRunning
	rt.detail = ""
	rt.lines = nil
	rt.sqls = nil
	rt.pendingSQL = nil
	rt.lastSQL = -1
	rt.rev++
	rt.sqlRev++
	rt.nacosName = ""
	rt.nacosAddr = ""
	rt.health = HealthState{}
	rt.errSummary = ""
	rt.cmd = nil
	rt.pid = rec.PID
	rt.startToken = rec.Token
	rt.cancel = cancel
	rt.ports = nil
	rt.classpath = ""
	rt.logEpoch++
	rt.logFile = logFile
	rt.mu.Unlock()
	for _, line := range lines {
		rt.ingest(line)
	}
	e.startLogTail(rt, path, offset, pending)
	e.invalidate()
	go e.watchPorts(ctx, rt, svc.ID, rec.PID)
	go e.watchHealth(ctx, rt, svc, rec.PID)
	go e.monitorAdopted(ctx, rt, svc, rec.PID)
}

// monitorAdopted notices when an adopted process exits. Owned processes use
// cmd.Wait instead.
func (e *Engine) monitorAdopted(ctx context.Context, rt *Runtime, svc Service, pid int) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		rt.mu.Lock()
		current := rt.pid == pid
		rt.mu.Unlock()
		if !current {
			return
		}
		if pidAlive(pid) {
			continue
		}
		e.stopLogTail(rt)
		rt.flushPendingSQL()
		rt.mu.Lock()
		if rt.pid != pid {
			rt.mu.Unlock()
			return
		}
		st := rt.status
		cancel := rt.cancel
		rt.pid = 0
		rt.cmd = nil
		rt.cancel = nil
		rt.startToken = ""
		rt.ports = nil
		rt.nacosName = ""
		rt.nacosAddr = ""
		rt.health = HealthState{}
		rt.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if st == StatusStopping {
			e.closeRuntimeLog(rt)
			e.clearRunning(svc.ID)
			e.finishStopped(rt, "")
			return
		}
		detail := "进程已退出"
		rt.append(">>> " + detail)
		e.closeRuntimeLog(rt)
		e.clearRunning(svc.ID)
		rt.setFailed(detail)
		e.invalidate()
		if st == StatusRunning {
			e.sendNotify("服务已退出", svc.Name)
		} else {
			e.sendNotify("服务启动失败", svc.Name)
		}
		return
	}
}

func (e *Engine) closeRuntimeLog(rt *Runtime) {
	rt.mu.Lock()
	f := rt.logFile
	rt.logFile = nil
	rt.mu.Unlock()
	if f != nil {
		_ = f.Close()
	}
}

// logTarget returns the log file and the current end offset just before a
// service process starts.
func (r *Runtime) logTarget() (*os.File, int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.logFile == nil {
		return nil, 0
	}
	if st, err := r.logFile.Stat(); err == nil {
		return r.logFile, st.Size()
	}
	return r.logFile, 0
}

func (e *Engine) startLogTail(rt *Runtime, path string, offset int64, pending string) {
	stop := make(chan struct{})
	done := make(chan struct{})
	rt.mu.Lock()
	rt.tailStop = stop
	rt.tailDone = done
	epoch := rt.logEpoch
	rt.mu.Unlock()
	go func() {
		defer close(done)
		e.followLog(rt, path, offset, pending, stop, epoch)
	}()
}

func (e *Engine) stopLogTail(rt *Runtime) {
	rt.mu.Lock()
	stop := rt.tailStop
	done := rt.tailDone
	rt.tailStop = nil
	rt.tailDone = nil
	rt.mu.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}
}

// followLog reads lines appended to path (written by the service process
// directly) into the runtime's in-memory log until stop is closed.
func (e *Engine) followLog(rt *Runtime, path string, offset int64, pending string, stop <-chan struct{}, epoch uint64) {
	read := func() {
		rt.mu.Lock()
		curEpoch := rt.logEpoch
		rt.mu.Unlock()
		if curEpoch != epoch {
			epoch = curEpoch
			offset = 0
			pending = ""
		}
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return
		}
		size := st.Size()
		if size < offset {
			offset = 0
			pending = ""
		}
		if size == offset {
			return
		}
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return
		}
		data, err := io.ReadAll(f)
		if err != nil || len(data) == 0 {
			return
		}
		rt.mu.Lock()
		after := rt.logEpoch
		rt.mu.Unlock()
		if after != epoch {
			// The log was cleared while reading: restart from the top next tick.
			return
		}
		offset += int64(len(data))
		text := pending + string(data)
		parts := strings.Split(text, "\n")
		pending = parts[len(parts)-1]
		if len(parts) == 1 {
			return
		}
		for _, line := range parts[:len(parts)-1] {
			rt.ingest(strings.TrimSuffix(line, "\r"))
		}
		e.invalidate()
	}
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			read()
			if pending != "" {
				rt.ingest(pending)
				pending = ""
				e.invalidate()
			}
			return
		case <-ticker.C:
			read()
		}
	}
}

// readLogSnapshot loads at most the last maxBytes of the log file and returns
// the complete lines, the trailing partial line, and the next read offset.
func readLogSnapshot(path string, maxBytes int64) (lines []string, pending string, offset int64) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", 0
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, "", 0
	}
	size := st.Size()
	start := int64(0)
	if maxBytes > 0 && size > maxBytes {
		start = size - maxBytes
	}
	if start > 0 {
		if _, err := f.Seek(start, io.SeekStart); err != nil {
			return nil, "", size
		}
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return nil, "", size
	}
	offset = start + int64(len(raw))
	data := raw
	if start > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			data = nil
		}
	}
	parts := strings.Split(string(data), "\n")
	pending = parts[len(parts)-1]
	for _, line := range parts[:len(parts)-1] {
		lines = append(lines, strings.TrimSuffix(line, "\r"))
	}
	return lines, pending, offset
}
