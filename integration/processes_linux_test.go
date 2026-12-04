//go:build integration && linux

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

type processInfo struct {
	pid   int
	ppid  int
	state string
	comm  string
	args  string
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type serverProcess struct {
	cmd     *exec.Cmd
	logs    *syncBuffer
	done    chan error
	baseURL string
}

func TestProcessLifecycle(t *testing.T) {
	if os.Getenv("GOPDF_PROCESS_TEST") != "1" {
		t.Skip("run in an isolated Docker container with GOPDF_PROCESS_TEST=1")
	}
	if _, err := exec.LookPath("chromium"); err != nil {
		t.Fatalf("chromium is required: %v", err)
	}

	before := browserProcesses(t)
	t.Logf("processes before scenarios: %s", formatProcesses(before))
	if len(before) != 0 {
		t.Fatalf("test container is not isolated: %s", formatProcesses(before))
	}
	profilesBefore := chromeProfiles(t)

	content := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" && r.Method != http.MethodHead {
			select {
			case <-time.After(30 * time.Second):
			case <-r.Context().Done():
			}
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<!doctype html><html><head><title>process test</title></head><body><h1>process test</h1><p>content</p></body></html>`)
	}))
	defer content.Close()

	binary := filepath.Join(t.TempDir(), "gopdf")
	build := exec.Command("go", "build", "-o", binary, "../server")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build server: %v\n%s", err, output)
	}
	configPath := writeConfig(t)

	server := startServer(t, binary, configPath)
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		body, status, err := requestPDF(ctx, server.baseURL, content.URL+"/ok")
		cancel()
		assertPDF(t, body, status, err)
		waitForNoBrowserProcesses(t, 10*time.Second)
	}

	var wg sync.WaitGroup
	errors := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			body, status, err := requestPDF(ctx, server.baseURL, fmt.Sprintf("%s/ok?request=%d", content.URL, i))
			if err != nil {
				errors <- err
				return
			}
			if status != http.StatusOK || !bytes.HasPrefix(body, []byte("%PDF-")) {
				errors <- fmt.Errorf("concurrent request %d: status %d, response %q", i, status, body)
			}
		}(i)
	}
	wg.Wait()
	close(errors)
	if len(errors) > 0 {
		t.Logf("server logs after concurrent requests:\n%s", server.logs.String())
	}
	for err := range errors {
		if err != nil {
			t.Errorf("concurrent PDF: %v", err)
		}
	}
	waitForNoBrowserProcesses(t, 10*time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	_, status, err := requestPDF(ctx, server.baseURL, content.URL+"/slow")
	cancel()
	if err != nil || status != http.StatusInternalServerError {
		t.Errorf("timeout request: status %d, error %v", status, err)
	}
	waitForNoBrowserProcesses(t, 10*time.Second)

	cancelCtx, cancelRequest := context.WithCancel(context.Background())
	go func() {
		time.Sleep(500 * time.Millisecond)
		cancelRequest()
	}()
	_, _, err = requestPDF(cancelCtx, server.baseURL, content.URL+"/slow")
	cancelRequest()
	if err == nil {
		t.Error("client cancellation unexpectedly returned no error")
	}
	waitForNoBrowserProcesses(t, 10*time.Second)

	crashCtx, crashCancel := context.WithTimeout(context.Background(), 20*time.Second)
	crashResult := make(chan error, 1)
	go func() {
		_, _, err := requestPDF(crashCtx, server.baseURL, content.URL+"/slow")
		crashResult <- err
	}()
	rootPID := waitForBrowserRoot(t, server.cmd.Process.Pid, 10*time.Second)
	t.Logf("killing browser root PID %d to simulate a crash", rootPID)
	if err := syscall.Kill(rootPID, syscall.SIGKILL); err != nil {
		t.Fatalf("kill browser root: %v", err)
	}
	select {
	case <-crashResult:
	case <-crashCtx.Done():
		t.Error("request did not finish after browser crash")
	}
	crashCancel()
	waitForNoBrowserProcesses(t, 15*time.Second)

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 60*time.Second)
	shutdownResult := make(chan error, 1)
	go func() {
		_, _, err := requestPDF(shutdownCtx, server.baseURL, content.URL+"/slow")
		shutdownResult <- err
	}()
	waitForBrowserRoot(t, server.cmd.Process.Pid, 10*time.Second)
	stopServer(t, server, syscall.SIGTERM)
	select {
	case <-shutdownResult:
	case <-shutdownCtx.Done():
		t.Error("active request did not finish during graceful shutdown")
	}
	shutdownCancel()
	waitForNoBrowserProcesses(t, 5*time.Second)
	server = startServer(t, binary, configPath)
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Second)
	body, status, err := requestPDF(ctx, server.baseURL, content.URL+"/ok")
	cancel()
	assertPDF(t, body, status, err)
	stopServer(t, server, syscall.SIGINT)
	waitForNoBrowserProcesses(t, 5*time.Second)

	after := browserProcesses(t)
	t.Logf("processes after scenarios: %s", formatProcesses(after))
	if len(after) != 0 {
		t.Fatalf("browser or zombie processes accumulated: %s", formatProcesses(after))
	}
	profilesAfter := chromeProfiles(t)
	if len(profilesAfter) != len(profilesBefore) {
		t.Fatalf("temporary profiles leaked: before %v, after %v", profilesBefore, profilesAfter)
	}
}

func writeConfig(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	templates, err := filepath.Abs("../templates")
	if err != nil {
		t.Fatal(err)
	}
	face, err := filepath.Abs("../face/index.html")
	if err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`environment: docker
limit: 4
chrome-timeout: 45s
urls-limit: 10
face:
  enable: false
  path: %q
core:
  pdf:
    selector: body
    title-selector: h1
    service-pages:
      templates:
        title-page: %q
        toc-page: %q
http-server:
  address: %q
  timeout: 90s
  idleTimeout: 5s
  shutdownTimeout: 10s
`, face, filepath.Join(templates, "title-page.html"), filepath.Join(templates, "toc-page.html"), address)
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func startServer(t *testing.T, binary, configPath string) *serverProcess {
	t.Helper()
	logs := &syncBuffer{}
	cmd := exec.Command(binary)
	cmd.Env = append(os.Environ(), "CONFIG_PATH="+configPath)
	cmd.Stdout = logs
	cmd.Stderr = logs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	server := &serverProcess{
		cmd: cmd, logs: logs, done: make(chan error, 1),
		baseURL: "http://" + readAddress(t, configPath),
	}
	go func() {
		server.done <- cmd.Wait()
	}()
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			select {
			case <-server.done:
			case <-time.After(15 * time.Second):
				t.Errorf("server did not stop during cleanup; logs:\n%s", logs.String())
			}
		}
	})

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		response, err := http.Get(server.baseURL + "/healthz")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return server
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("server did not become healthy; logs:\n%s", logs.String())
	return nil
}

func readAddress(t *testing.T, path string) string {
	t.Helper()
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(contents), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "address:") {
			return strings.Trim(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "address:")), `"`)
		}
	}
	t.Fatal("server address is missing")
	return ""
}

func stopServer(t *testing.T, server *serverProcess, signal syscall.Signal) {
	t.Helper()
	if err := server.cmd.Process.Signal(signal); err != nil {
		t.Fatalf("send %s: %v", signal, err)
	}
	select {
	case err := <-server.done:
		if err != nil {
			t.Fatalf("server exited after %s with error: %v\n%s", signal, err, server.logs.String())
		}
	case <-time.After(15 * time.Second):
		t.Fatalf("server did not stop after %s; logs:\n%s", signal, server.logs.String())
	}
}

func requestPDF(ctx context.Context, serverURL, contentURL string) ([]byte, int, error) {
	payload, _ := json.Marshal(map[string]interface{}{
		"urls": []string{contentURL}, "selector": "body", "title-selector": "h1",
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, serverURL+"/pdf", bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return body, response.StatusCode, err
}

func assertPDF(t *testing.T, body []byte, status int, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("PDF request: %v", err)
	}
	if status != http.StatusOK || !bytes.HasPrefix(body, []byte("%PDF-")) {
		t.Fatalf("invalid PDF response: status %d, response %q", status, body)
	}
}

func browserProcesses(t *testing.T) []processInfo {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	var processes []processInfo
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
		if err != nil {
			continue
		}
		open := strings.IndexByte(string(stat), '(')
		close := strings.LastIndexByte(string(stat), ')')
		if open < 0 || close < 0 || close+2 >= len(stat) {
			continue
		}
		fields := strings.Fields(string(stat[close+2:]))
		if len(fields) < 2 {
			continue
		}
		ppid, _ := strconv.Atoi(fields[1])
		cmdline, _ := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		info := processInfo{
			pid: pid, ppid: ppid, state: fields[0], comm: string(stat[open+1 : close]),
			args: strings.ReplaceAll(string(cmdline), "\x00", " "),
		}
		description := strings.ToLower(info.comm + " " + info.args)
		if strings.Contains(description, "chrom") || strings.Contains(description, "headless-shell") {
			processes = append(processes, info)
		}
	}
	return processes
}

func waitForNoBrowserProcesses(t *testing.T, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		processes := browserProcesses(t)
		if len(processes) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("processes did not exit: %s", formatProcesses(processes))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func waitForBrowserRoot(t *testing.T, serverPID int, timeout time.Duration) int {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		for _, process := range browserProcesses(t) {
			if process.ppid == serverPID && process.state != "Z" {
				return process.pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("browser root process was not found")
		}
		time.Sleep(100 * time.Millisecond)
	}
	return 0
}

func formatProcesses(processes []processInfo) string {
	if len(processes) == 0 {
		return "none"
	}
	var result strings.Builder
	for _, process := range processes {
		fmt.Fprintf(&result, "[pid=%d ppid=%d state=%s comm=%s args=%s] ", process.pid, process.ppid, process.state, process.comm, process.args)
	}
	return result.String()
}

func chromeProfiles(t *testing.T) []string {
	t.Helper()
	profiles, err := filepath.Glob("/tmp/gopdf-chrome-*")
	if err != nil {
		t.Fatal(err)
	}
	return profiles
}
