package supervisor

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/hj5230/armature/internal/config"
)

// TestHelperProcess acts as a tiny loopback microservice subprocess when invoked
// with ARMATURE_TEST_HELPER=1, avoiding external binary dependencies in unit tests.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("ARMATURE_TEST_HELPER") != "1" {
		return
	}
	port := os.Getenv("PORT")
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/Ping", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"pong":true}`))
	})
	srv := &http.Server{Addr: "127.0.0.1:" + port, Handler: mux}
	fmt.Println("helper-started port=" + port)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, os.Interrupt)
	go func() {
		<-sigCh
		_ = srv.Close()
		os.Exit(0)
	}()
	_ = srv.ListenAndServe()
	os.Exit(0)
}

func helperCommand(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("ARMATURE_TEST_HELPER=1 %q -test.run=^TestHelperProcess$", os.Args[0])
}

func TestSupervisorStartLogsAndStop(t *testing.T) {
	cfg, err := config.Parse([]byte(fmt.Sprintf(`
project: sup-test
services:
  helper:
    port: 18421
    command: %q
    startup_timeout: 5s
`, helperCommand(t))))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	sup := New(cfg)
	defer sup.Shutdown(context.Background())

	if err := sup.StartAlways(context.Background()); err != nil {
		t.Fatalf("StartAlways: %v", err)
	}
	states := sup.Status()
	if len(states) != 1 || states[0].State != "running" || states[0].PID == 0 {
		t.Fatalf("unexpected state: %+v", states)
	}

	resp, err := http.Get("http://127.0.0.1:18421/Ping")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /Ping failed: resp=%v err=%v", resp, err)
	}
	resp.Body.Close()

	logs, err := sup.ReadLogs("helper", 20, "helper-started")
	if err != nil || len(logs) == 0 {
		t.Fatalf("expected captured startup log, got %+v err=%v", logs, err)
	}

	if err := sup.Stop("helper"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if sup.Status()[0].State != "stopped" {
		t.Fatalf("expected stopped state, got %+v", sup.Status()[0])
	}
}

func TestScaleToZeroWakeAndIdleReap(t *testing.T) {
	cfg, err := config.Parse([]byte(fmt.Sprintf(`
project: s2z-test
services:
  lazy:
    port: 18422
    lifecycle: on-demand
    idle_timeout: 150ms
    startup_timeout: 5s
    command: %q
`, helperCommand(t))))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	sup := New(cfg)
	defer sup.Shutdown(context.Background())

	// On-demand service must NOT start at boot (0 MB RAM while idle).
	if err := sup.StartAlways(context.Background()); err != nil {
		t.Fatalf("StartAlways: %v", err)
	}
	if st := sup.Status()[0]; st.State != "sleeping" || st.PID != 0 {
		t.Fatalf("expected sleeping with PID 0 before traffic, got %+v", st)
	}

	reapCtx, cancelReap := context.WithCancel(context.Background())
	defer cancelReap()
	sup.StartReaper(reapCtx, 40*time.Millisecond)

	// 5 concurrent Resolve calls must coalesce into a single process spawn.
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			addr, _, err := sup.Resolve(context.Background(), "lazy")
			if err != nil {
				errs <- err
				return
			}
			resp, err := http.Get("http://" + addr + "/Ping")
			if err != nil {
				errs <- err
				return
			}
			resp.Body.Close()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Resolve/Ping error: %v", err)
	}

	st := sup.Status()[0]
	if st.State != "running" || st.RestartCnt != 1 {
		t.Fatalf("expected 1 coalesced spawn in running state, got %+v", st)
	}

	// Wait for idle reaper to scale the process back to zero.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if sup.Status()[0].State == "sleeping" {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("expected service to scale back to zero, still %+v", sup.Status()[0])
}
