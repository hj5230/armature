package supervisor

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hj5230/armature/internal/config"
)

const logRingCapacity = 500

// ServiceState describes the live runtime state of one managed RPC service.
type ServiceState struct {
	Name        string `json:"name"`
	Lang        string `json:"lang,omitempty"`
	Port        int    `json:"port"`
	Lifecycle   string `json:"lifecycle"`
	State       string `json:"state"` // running | stopped | sleeping | starting | error
	PID         int    `json:"pid,omitempty"`
	Healthy     bool   `json:"healthy"`
	StartedAt   string `json:"started_at,omitempty"`
	LastActive  string `json:"last_active,omitempty"`
	LastError   string `json:"last_error,omitempty"`
	RestartCnt  int    `json:"restarts"`
}

type managedProc struct {
	svc        *config.Service
	mu         sync.Mutex
	cmd        *exec.Cmd
	state      string
	pid        int
	startedAt  time.Time
	lastActive time.Time
	lastError  string
	restarts   int
	doneCh     chan struct{}
	wakingCh   chan struct{}

	logMu   sync.Mutex
	logs    []string
	logSubs map[chan string]struct{}
}

func (p *managedProc) appendLog(line string) {
	p.logMu.Lock()
	if len(p.logs) >= logRingCapacity {
		p.logs = append(p.logs[1:], line)
	} else {
		p.logs = append(p.logs, line)
	}
	for ch := range p.logSubs {
		select {
		case ch <- line:
		default:
		}
	}
	p.logMu.Unlock()
}

// Supervisor manages loopback microservice processes, health probes, and live log streams.
type Supervisor struct {
	cfg        *config.Config
	procs      map[string]*managedProc
	httpClient *http.Client
	mu         sync.RWMutex
}

// New creates a Supervisor for all RPC services declared in cfg.
func New(cfg *config.Config) *Supervisor {
	procs := make(map[string]*managedProc)
	for _, svc := range cfg.RPCServices() {
		initial := "stopped"
		if svc.Lifecycle == "on-demand" {
			initial = "sleeping"
		}
		procs[svc.Name] = &managedProc{
			svc:     svc,
			state:   initial,
			logSubs: map[chan string]struct{}{},
		}
	}
	return &Supervisor{
		cfg:        cfg,
		procs:      procs,
		httpClient: &http.Client{Timeout: 800 * time.Millisecond},
	}
}

// StartAlways starts every service configured with lifecycle == "always" that has a command.
func (s *Supervisor) StartAlways(ctx context.Context) error {
	for _, svc := range s.cfg.RPCServices() {
		if svc.Lifecycle != "always" || strings.TrimSpace(svc.Command) == "" {
			continue
		}
		if err := s.Start(ctx, svc.Name); err != nil {
			return fmt.Errorf("start %s: %w", svc.Name, err)
		}
	}
	return nil
}

// Start launches the named service and waits until its /healthz endpoint responds 2xx.
func (s *Supervisor) Start(ctx context.Context, name string) error {
	p, ok := s.proc(name)
	if !ok {
		return fmt.Errorf("unknown service %q", name)
	}
	if strings.TrimSpace(p.svc.Command) == "" {
		return nil // externally managed service
	}

	p.mu.Lock()
	if p.state == "running" && p.cmd != nil && p.cmd.Process != nil {
		p.mu.Unlock()
		return nil
	}
	p.state = "starting"
	p.lastError = ""
	cmd := exec.Command("sh", "-c", p.svc.Command)
	if p.svc.Dir != "" && s.cfg.RootDir != "" {
		cmd.Dir = filepath.Join(s.cfg.RootDir, p.svc.Dir)
	}
	cmd.Env = append(os.Environ(),
		"PORT="+strconv.Itoa(p.svc.Port),
		"HOST=127.0.0.1",
		"ARMATURE_SERVICE="+p.svc.Name,
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		p.state = "error"
		p.lastError = err.Error()
		p.mu.Unlock()
		return err
	}
	p.cmd = cmd
	p.pid = cmd.Process.Pid
	p.startedAt = time.Now().UTC()
	p.lastActive = p.startedAt
	p.restarts++
	done := make(chan struct{})
	p.doneCh = done
	p.mu.Unlock()

	go p.pumpStream(stdout, "stdout")
	go p.pumpStream(stderr, "stderr")
	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		if p.cmd == cmd {
			p.cmd = nil
			p.pid = 0
			if p.state != "stopped" && p.state != "sleeping" {
				if err != nil {
					p.state = "error"
					p.lastError = err.Error()
				} else {
					p.state = "stopped"
				}
			}
		}
		p.mu.Unlock()
		close(done)
	}()

	if err := s.waitHealthy(ctx, p.svc.Addr(), p.svc.StartupDuration, done); err != nil {
		_ = s.Stop(name)
		p.mu.Lock()
		p.state = "error"
		p.lastError = err.Error()
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	if p.cmd == cmd {
		p.state = "running"
		p.lastActive = time.Now().UTC()
	}
	p.mu.Unlock()
	return nil
}

// Stop gracefully terminates the named service process group.
func (s *Supervisor) Stop(name string) error {
	p, ok := s.proc(name)
	if !ok {
		return fmt.Errorf("unknown service %q", name)
	}
	return s.stopProc(p, "stopped")
}

// Restart stops and starts the named service.
func (s *Supervisor) Restart(ctx context.Context, name string) error {
	_ = s.Stop(name)
	return s.Start(ctx, name)
}

// Shutdown stops all managed child processes cleanly.
func (s *Supervisor) Shutdown(_ context.Context) {
	s.mu.RLock()
	list := make([]*managedProc, 0, len(s.procs))
	for _, p := range s.procs {
		list = append(list, p)
	}
	s.mu.RUnlock()
	for _, p := range list {
		_ = s.stopProc(p, "stopped")
	}
}

// Resolve implements gateway.Resolver. For on-demand services that are sleeping,
// Resolve wakes the process once (coalescing concurrent callers) and waits until
// /healthz reports ready before returning the loopback address.
func (s *Supervisor) Resolve(ctx context.Context, service string) (string, *config.Service, error) {
	p, ok := s.proc(service)
	if !ok {
		return "", nil, fmt.Errorf("unknown service %q", service)
	}
	if p.svc.Lifecycle == "on-demand" && strings.TrimSpace(p.svc.Command) != "" {
		if err := s.ensureAwake(ctx, p); err != nil {
			return "", nil, fmt.Errorf("wake on-demand service %q: %w", service, err)
		}
	}
	p.mu.Lock()
	p.lastActive = time.Now().UTC()
	p.mu.Unlock()
	return p.svc.Addr(), p.svc, nil
}

// Wake explicitly starts a sleeping on-demand service.
func (s *Supervisor) Wake(ctx context.Context, name string) error {
	p, ok := s.proc(name)
	if !ok {
		return fmt.Errorf("unknown service %q", name)
	}
	return s.ensureAwake(ctx, p)
}

// Sleep gracefully stops a running service and marks it sleeping.
func (s *Supervisor) Sleep(name string) error {
	p, ok := s.proc(name)
	if !ok {
		return fmt.Errorf("unknown service %q", name)
	}
	return s.stopProc(p, "sleeping")
}

// StartReaper periodically checks on-demand services and puts idle ones back to sleep.
func (s *Supervisor) StartReaper(ctx context.Context, checkInterval time.Duration) {
	if checkInterval <= 0 {
		checkInterval = 15 * time.Second
	}
	go func() {
		tk := time.NewTicker(checkInterval)
		defer tk.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				s.reapIdleOnce()
			}
		}
	}()
}

func (s *Supervisor) reapIdleOnce() {
	s.mu.RLock()
	list := make([]*managedProc, 0, len(s.procs))
	for _, p := range s.procs {
		list = append(list, p)
	}
	s.mu.RUnlock()

	now := time.Now().UTC()
	for _, p := range list {
		if p.svc.Lifecycle != "on-demand" {
			continue
		}
		p.mu.Lock()
		shouldReap := p.state == "running" && p.cmd != nil && now.Sub(p.lastActive) >= p.svc.IdleDuration
		p.mu.Unlock()
		if shouldReap {
			p.appendLog(fmt.Sprintf("%s [armature] idle for %s; scaling to zero", now.Format("15:04:05"), p.svc.IdleDuration))
			_ = s.stopProc(p, "sleeping")
		}
	}
}

func (s *Supervisor) ensureAwake(ctx context.Context, p *managedProc) error {
	for {
		p.mu.Lock()
		if p.state == "running" && p.cmd != nil {
			p.lastActive = time.Now().UTC()
			p.mu.Unlock()
			return nil
		}
		if p.wakingCh != nil {
			wait := p.wakingCh
			p.mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-wait:
				continue
			}
		}
		ch := make(chan struct{})
		p.wakingCh = ch
		p.mu.Unlock()

		err := s.Start(ctx, p.svc.Name)

		p.mu.Lock()
		p.wakingCh = nil
		close(ch)
		p.mu.Unlock()
		return err
	}
}

// Status returns a snapshot of all managed RPC services.
func (s *Supervisor) Status() []ServiceState {
	names := s.cfg.ServiceNames()
	out := make([]ServiceState, 0, len(names))
	for _, name := range names {
		p, ok := s.proc(name)
		if !ok {
			continue
		}
		p.mu.Lock()
		st := ServiceState{
			Name:       p.svc.Name,
			Lang:       p.svc.Lang,
			Port:       p.svc.Port,
			Lifecycle:  p.svc.Lifecycle,
			State:      p.state,
			PID:        p.pid,
			Healthy:    p.state == "running",
			LastError:  p.lastError,
			RestartCnt: p.restarts,
		}
		if !p.startedAt.IsZero() {
			st.StartedAt = p.startedAt.Format(time.RFC3339)
		}
		if !p.lastActive.IsZero() {
			st.LastActive = p.lastActive.Format(time.RFC3339)
		}
		p.mu.Unlock()
		out = append(out, st)
	}
	return out
}

// ReadLogs returns recent log lines captured from the named service ring buffer.
func (s *Supervisor) ReadLogs(name string, limit int, grep string) ([]string, error) {
	p, ok := s.proc(name)
	if !ok {
		return nil, fmt.Errorf("unknown service %q", name)
	}
	if limit <= 0 {
		limit = 100
	}
	q := strings.ToLower(strings.TrimSpace(grep))
	p.logMu.Lock()
	defer p.logMu.Unlock()
	var filtered []string
	for _, l := range p.logs {
		if q == "" || strings.Contains(strings.ToLower(l), q) {
			filtered = append(filtered, l)
		}
	}
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}
	return filtered, nil
}

// SubscribeLogs streams live log lines for the named service until unsub is called.
func (s *Supervisor) SubscribeLogs(name string) (<-chan string, func(), error) {
	p, ok := s.proc(name)
	if !ok {
		return nil, nil, fmt.Errorf("unknown service %q", name)
	}
	ch := make(chan string, 128)
	p.logMu.Lock()
	p.logSubs[ch] = struct{}{}
	p.logMu.Unlock()
	unsub := func() {
		p.logMu.Lock()
		delete(p.logSubs, ch)
		p.logMu.Unlock()
	}
	return ch, unsub, nil
}

func (s *Supervisor) stopProc(p *managedProc, finalState string) error {
	p.mu.Lock()
	cmd := p.cmd
	done := p.doneCh
	p.state = finalState
	p.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		return nil
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-done:
		return nil
	case <-time.After(2 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done
		return nil
	}
}

func (s *Supervisor) waitHealthy(ctx context.Context, addr string, timeout time.Duration, done <-chan struct{}) error {
	if timeout <= 0 {
		timeout = config.DefaultStartupTimeout
	}
	deadline := time.Now().Add(timeout)
	url := "http://" + addr + "/healthz"
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return fmt.Errorf("process exited before becoming healthy")
		default:
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if resp, err := s.httpClient.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 400 {
				return nil
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for %s after %s", url, timeout)
}

func (p *managedProc) pumpStream(r io.Reader, stream string) {
	if r == nil {
		return
	}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 16*1024), 256*1024)
	for sc.Scan() {
		p.appendLog(fmt.Sprintf("%s [%s] %s", time.Now().UTC().Format("15:04:05"), stream, sc.Text()))
	}
}

func (s *Supervisor) proc(name string) (*managedProc, bool) {
	s.mu.RLock()
	p, ok := s.procs[name]
	s.mu.RUnlock()
	return p, ok
}
