// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// waitLimit bounds every wait of a test.
const waitLimit = 30 * time.Second

var binary string

func TestMain(m *testing.M) {
	os.Exit(buildAndRun(m))
}

// buildAndRun builds the program once, so the tests start the real process.
func buildAndRun(m *testing.M) int {
	dir, err := os.MkdirTemp("", "cvd-test")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(dir) }()
	binary = filepath.Join(dir, "cvd")
	out, err := exec.CommandContext(context.Background(), "go", "build", "-o", binary, ".").CombinedOutput() //nolint:gosec // A fixed command of the test.
	if err != nil {
		fmt.Fprintf(os.Stderr, "go build: %v\n%s", err, out)
		return 1
	}
	return m.Run()
}

// Both ports are zero so the child binds them directly. The config requires
// different address strings, so spell the second port as 00.
const (
	apiSetting     = "CVD_LISTEN_ADDR=127.0.0.1:0"
	metricsSetting = "CVD_METRICS_ADDR=127.0.0.1:00"
)

// process is a running cvd.
type process struct {
	cmd     *exec.Cmd
	stdout  *syncBuffer
	done    chan struct{}
	waitErr error
	api     string
	ops     string
}

func start(t *testing.T, env ...string) *process {
	t.Helper()
	p := &process{stdout: &syncBuffer{}, done: make(chan struct{})}
	p.cmd = exec.CommandContext(context.Background(), binary, "serve")
	path := filepath.Join(t.TempDir(), "readers")
	if err := os.WriteFile(path, fmt.Appendf(nil, "test cv:read 2099-01-01T00:00:00Z %x", sha256.Sum256([]byte("fixture"))), 0o600); err != nil {
		t.Fatal(err)
	}
	p.cmd.Env = append(
		// The tests stay offline: a test that wants GitHub on says so after these.
		[]string{"CVD_API_TOKENS_FILE=" + path, "CVD_DATA_DIR=" + filepath.Join("..", "..", "data"), apiSetting, metricsSetting, "CVD_GITHUB_ENABLED=false"},
		env...,
	)
	p.cmd.Stdout = p.stdout
	p.cmd.Stderr = p.stdout
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		p.waitErr = p.cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = p.cmd.Process.Kill()
		_ = p.wait(t)
	})
	p.waitForListeners(t)
	return p
}

func (p *process) waitForListeners(t *testing.T) {
	t.Helper()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	timeout := time.After(waitLimit)
	offset := 0
	for {
		select {
		case <-p.done:
			t.Fatalf("cvd exited during startup: %v\n%s", p.waitErr, p.stdout)
		case <-timeout:
			t.Fatalf("timed out waiting for both listeners\n%s", p.stdout)
		case <-poll.C:
			offset += p.readListeners(t, p.stdout.String()[offset:])
			if p.ops != "" {
				return
			}
		}
	}
}

// readListeners consumes complete lines only. Run logs the services in the
// order cvd passes them, first the API and then metrics.
func (p *process) readListeners(t *testing.T, text string) int {
	t.Helper()
	consumed := 0
	for {
		line, rest, ok := strings.Cut(text, "\n")
		if !ok {
			return consumed
		}
		consumed += len(line) + 1
		text = rest
		var record struct {
			Msg  string `json:"msg"`
			Addr string `json:"addr"`
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("invalid log record: %v\n%s", err, p.stdout)
		}
		if record.Msg != "listening" {
			continue
		}
		addr, err := netip.ParseAddrPort(record.Addr)
		if err != nil || !addr.Addr().IsLoopback() || addr.Port() == 0 || addr.String() == p.api {
			t.Fatalf("invalid or duplicate listener %q\n%s", record.Addr, p.stdout)
		}
		if p.api == "" {
			p.api = addr.String()
			continue
		}
		p.ops = addr.String()
		return consumed
	}
}

func TestListenerDiscoveryWaitsForCompleteLines(t *testing.T) {
	t.Parallel()
	const first = `{"msg":"starting"}` + "\n" + `{"msg":"listening","addr":"127.0.0.1:1234"}` + "\n"
	const second = `{"msg":"listening","addr":"127.0.0.1:5678"}`
	p := &process{}
	n := p.readListeners(t, first+second)
	if n != len(first) || p.api != "127.0.0.1:1234" || p.ops != "" {
		t.Fatalf("consumed %d bytes, API %q, metrics %q", n, p.api, p.ops)
	}
	p.readListeners(t, (first + second + "\n")[n:])
	if p.ops != "127.0.0.1:5678" {
		t.Errorf("metrics address = %q", p.ops)
	}
}

// get calls the address until it answers, within the limit.
func (p *process) get(t *testing.T, addr, path string) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), waitLimit)
	t.Cleanup(cancel)
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer fixture")
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			return resp
		}
		select {
		case <-p.done:
			t.Fatalf("the process ended before it answered: %v\n%s", p.waitErr, p.stdout)
		case <-ctx.Done():
			t.Fatalf("no answer from %s%s: %v\n%s", addr, path, err, p.stdout)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (p *process) wait(t *testing.T) error {
	t.Helper()
	select {
	case <-p.done:
		return p.waitErr
	case <-time.After(waitLimit):
		t.Fatalf("the process did not end\n%s", p.stdout)
		return nil
	}
}

func TestStartServeAndShutDown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM is not sent on Windows")
	}
	t.Parallel()
	p := start(t)

	for _, path := range []string{"/healthz", "/readyz"} {
		for _, addr := range []string{p.api, p.ops} {
			resp := p.get(t, addr, path)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s%s = %d", addr, path, resp.StatusCode)
			}
		}
	}

	resp := p.get(t, p.api, "/v1/cv?lang=en")
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte(`"language": "en"`)) {
		t.Errorf("GET /v1/cv?lang=en = %d %.100s", resp.StatusCode, body)
	}

	resp = p.get(t, p.ops, "/metrics")
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !bytes.Contains(body, []byte(`cvd_document_requests_total{lang="en",result="ok"} 1`)) {
		t.Errorf("the metrics do not count the request:\n%s", body)
	}

	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := p.wait(t); err != nil {
		t.Fatalf("exit after SIGTERM: %v\n%s", err, p.stdout)
	}
	if code := p.cmd.ProcessState.ExitCode(); code != 0 {
		t.Errorf("exit code = %d, want 0", code)
	}

	lines := logLines(t, p.stdout.String())
	if !hasMessage(lines, "starting") || !hasMessage(lines, "shutting down") {
		t.Errorf("the log lacks the start or the shutdown: %s", p.stdout)
	}
	for _, l := range lines {
		if l["msg"] == "request" && l["request_id"] == nil {
			t.Errorf("a request line without a request ID: %v", l)
		}
	}
}

func TestHealthcheck(t *testing.T) {
	t.Parallel()
	p := start(t)
	resp := p.get(t, p.api, "/healthz")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /healthz = %d", resp.StatusCode)
	}

	cmd := exec.CommandContext(context.Background(), binary, "healthcheck")
	cmd.Env = []string{"CVD_LISTEN_ADDR=" + p.api}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("healthcheck against a running server: %v\n%s", err, out)
	}

	// Hold the port through child exit and drop every connection before HTTP.
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			conn, err := ln.Accept()
			if err != nil {
				if !errors.Is(err, net.ErrClosed) {
					t.Errorf("accept: %v", err)
				}
				return
			}
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		<-stopped
	})
	cmd = exec.CommandContext(context.Background(), binary, "healthcheck")
	cmd.Env = []string{"CVD_LISTEN_ADDR=" + ln.Addr().String()}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !bytes.Contains(out, []byte("call healthz")) {
		t.Errorf("healthcheck after dropped connection: %v, want exit code 1 and call healthz\n%s", err, out)
	}
}

func TestInvalidDataStopsTheStart(t *testing.T) {
	t.Parallel()

	const canary = "CANARY-AMPERSAND-TEXT"
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../data")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cv.de.yaml", "cv.en.yaml"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "data", name)) //nolint:gosec // A file of the test.
		if err != nil {
			t.Fatal(err)
		}
		data = bytes.Replace(data, []byte("level: "), []byte("level: "+canary+"\n    note: "), 1)
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil { //nolint:gosec // A temporary directory.
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(context.Background(), binary, "serve")
	cmd.Env = []string{"CVD_DATA_DIR=" + dir, apiSetting, metricsSetting}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("serve with invalid data: %v, want exit code 1\n%s", err, out)
	}
	if bytes.Contains(out, []byte(canary)) {
		t.Errorf("the log quotes the data:\n%s", out)
	}
	if !bytes.Contains(out, []byte("invalid data")) || !bytes.Contains(out, []byte("(id=")) {
		t.Errorf("the log names no position and id:\n%s", out)
	}
}

// runServe runs `cvd serve` with env until it ends, and returns its output and exit code.
func runServe(t *testing.T, env ...string) (string, int) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), binary, "serve")
	cmd.Env = append([]string{
		"CVD_DATA_DIR=" + filepath.Join("..", "..", "data"),
		apiSetting, metricsSetting,
	}, env...)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &exit):
		return string(out), exit.ExitCode()
	default:
		t.Fatal(err)
		return "", -1
	}
}

func TestTokenFileThatCannotBeReadStopsTheStart(t *testing.T) {
	t.Parallel()

	empty := filepath.Join(t.TempDir(), "very-secret-dir-name")
	if err := os.WriteFile(empty, []byte(" \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"missing": filepath.Join(t.TempDir(), "very-secret-dir-name", "token"),
		"empty":   empty,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, code := runServe(t, "CVD_GITHUB_TOKEN_FILE="+path)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1\n%s", code, out)
			}
			if !strings.Contains(out, "CVD_GITHUB_TOKEN_FILE") {
				t.Errorf("the log does not name the setting:\n%s", out)
			}
			if strings.Contains(out, "very-secret-dir-name") || strings.Contains(out, path) {
				t.Errorf("the log names the path:\n%s", out)
			}
			if strings.Contains(out, "listening") {
				t.Errorf("the process listened before it read the token:\n%s", out)
			}
		})
	}
}

// TestGitHubOffRunsNoGitHubCode starts the process with GitHub off and a token file that would
// stop the start if it were read, then checks that no lookup happened and no refresh ran.
func TestGitHubOffRunsNoGitHubCode(t *testing.T) {
	t.Parallel()

	p := start(t, "CVD_GITHUB_ENABLED=false", "CVD_GITHUB_TOKEN_FILE=/nonexistent/token")
	resp := p.get(t, p.ops, "/readyz")
	_ = resp.Body.Close()

	doc := p.get(t, p.api, "/v1/cv?lang=en")
	body, err := io.ReadAll(doc.Body)
	_ = doc.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(body, []byte(`"latest_release"`)) || bytes.Contains(body, []byte(`"bytes"`)) {
		t.Error("expected pinned releases without live language data")
	}

	m := p.get(t, p.ops, "/metrics")
	text, err := io.ReadAll(m.Body)
	_ = m.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`cvd_github_lookups_total{result="ok"} 0`, `cvd_github_lookups_total{result="error"} 0`} {
		if !strings.Contains(string(text), want) {
			t.Errorf("metrics lack %q", want)
		}
	}
	if hasMessage(logLines(t, p.stdout.String()), "github data refreshed") {
		t.Error("a refresh ran with GitHub off")
	}
}

func TestMissingDataStopsTheStart(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(context.Background(), binary, "serve")
	cmd.Env = []string{"CVD_DATA_DIR=" + t.TempDir()}
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("serve without data: %v, want exit code 1", err)
	}
}

func TestInvalidConfigStopsTheStart(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(context.Background(), binary, "serve")
	cmd.Env = []string{"CVD_LISTEN_ADDR=nope", "CVD_LOG_LEVEL=loud"}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("serve with a bad config: %v\n%s", err, out)
	}
	for _, name := range []string{"CVD_LISTEN_ADDR", "CVD_LOG_LEVEL"} {
		if !bytes.Contains(out, []byte(name)) {
			t.Errorf("the log does not name %s:\n%s", name, out)
		}
	}
}

func TestVersionAndUsage(t *testing.T) {
	t.Parallel()

	for _, arg := range []string{"version", "--version"} {
		out, err := exec.CommandContext(context.Background(), binary, arg).Output() //nolint:gosec // The binary the test built.
		if err != nil {
			t.Fatalf("%s: %v", arg, err)
		}
		if got, want := string(out), "cvd dev (unknown)\n"; got != want {
			t.Errorf("%s printed %q, want %q", arg, got, want)
		}
	}
	for _, args := range [][]string{nil, {"bogus"}, {"serve", "extra"}} {
		err := exec.CommandContext(context.Background(), binary, args...).Run() //nolint:gosec // The binary the test built.
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 {
			t.Errorf("cvd %v: %v, want exit code 2", args, err)
		}
	}
}

func logLines(t *testing.T, text string) []map[string]any {
	t.Helper()
	var out []map[string]any
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("log line is not JSON: %q", sc.Text())
		}
		out = append(out, m)
	}
	return out
}

func hasMessage(lines []map[string]any, msg string) bool {
	for _, l := range lines {
		if l["msg"] == msg {
			return true
		}
	}
	return false
}

// syncBuffer is a buffer that the process and the test may use at the same time.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// writePDFDir writes the files into a new directory and returns it.
func writePDFDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil { //nolint:gosec // A temporary directory.
			t.Fatal(err)
		}
	}
	return dir
}

func TestServesThePDFs(t *testing.T) {
	t.Parallel()
	dir := writePDFDir(t, map[string]string{"cv.de.pdf": "%PDF-1.7 de", "cv.en.pdf": "%PDF-1.7 en"})
	p := start(t, "CVD_PDF_DIR="+dir)

	resp := p.get(t, p.api, "/v1/cv.pdf?lang=en")
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "%PDF-1.7 en" || resp.Header.Get("Content-Type") != "application/pdf" {
		t.Errorf("GET /v1/cv.pdf?lang=en = %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
	if lines := logLines(t, p.stdout.String()); hasMessage(lines, "pdf missing, its route answers 503") {
		t.Errorf("the log warns about a missing PDF although both exist: %s", p.stdout)
	}
}

func TestSkillLevelsSettingPicksThePDFs(t *testing.T) {
	t.Parallel()
	dir := writePDFDir(t, map[string]string{
		"cv.de.pdf": "%PDF-1.7 de", "cv.en.pdf": "%PDF-1.7 en",
		"no-contact/cv.en.pdf":              "%PDF-1.7 safe",
		"no-contact/skill-levels/cv.en.pdf": "%PDF-1.7 safe levels",
		"skill-levels/cv.de.pdf":            "%PDF-1.7 de levels", "skill-levels/cv.en.pdf": "%PDF-1.7 en levels",
	})

	tests := map[string]struct {
		env  []string
		want string
	}{
		"unset": {want: "%PDF-1.7 en"},
		"false": {env: []string{"CVD_SHOW_SKILL_LEVELS=false"}, want: "%PDF-1.7 en"},
		"true":  {env: []string{"CVD_SHOW_SKILL_LEVELS=true"}, want: "%PDF-1.7 en levels"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			p := start(t, append(tc.env, "CVD_PDF_DIR="+dir)...)

			resp := p.get(t, p.api, "/v1/cv.pdf?lang=en")
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if string(body) != tc.want {
				t.Errorf("GET /v1/cv.pdf?lang=en = %d %q, want %q", resp.StatusCode, body, tc.want)
			}
			for query, want := range map[string]string{
				"contact=false&skill_levels=false": "%PDF-1.7 safe",
				"contact=false&skill_levels=true":  "%PDF-1.7 safe levels",
				"contact=true&skill_levels=false":  "%PDF-1.7 en",
				"contact=true&skill_levels=true":   "%PDF-1.7 en levels",
			} {
				resp = p.get(t, p.api, "/v1/cv.pdf?lang=en&"+query)
				body, _ = io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if string(body) != want {
					t.Errorf("%s returned %d, want %q", query, resp.StatusCode, want)
				}
			}
			resp = p.get(t, p.api, "/v1/cv.pdf?lang=de&contact=false")
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusServiceUnavailable {
				t.Errorf("missing variant returned %d", resp.StatusCode)
			}
			// The setting changes the PDF only.
			resp = p.get(t, p.api, "/v1/cv?lang=en")
			body, _ = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if !bytes.Contains(body, []byte(`"level": "`)) {
				t.Errorf("GET /v1/cv?lang=en carries no level: %.200s", body)
			}
		})
	}
}

func TestStartsWithoutPDFs(t *testing.T) {
	t.Parallel()
	p := start(t, "CVD_PDF_DIR="+t.TempDir())

	resp := p.get(t, p.api, "/v1/cv.pdf")
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || !bytes.Contains(body, []byte(`"code":"pdf_unavailable"`)) {
		t.Errorf("GET /v1/cv.pdf = %d %s, want 503 and pdf_unavailable", resp.StatusCode, body)
	}
	resp = p.get(t, p.api, "/v1/cv?lang=de")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /v1/cv = %d, want 200", resp.StatusCode)
	}
	resp = p.get(t, p.api, "/readyz")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /readyz = %d, want 200", resp.StatusCode)
	}
	warnings := 0
	for _, l := range logLines(t, p.stdout.String()) {
		if l["msg"] == "pdf missing, its route answers 503" && l["level"] == "WARN" {
			warnings++
		}
	}
	if warnings != 2 {
		t.Errorf("%d warnings about missing PDFs, want 2\n%s", warnings, p.stdout)
	}
}

func TestAFileThatIsNotAPDFStopsTheStart(t *testing.T) {
	t.Parallel()
	dir := writePDFDir(t, map[string]string{"cv.de.pdf": "<html>not a pdf</html>"})
	cmd := exec.CommandContext(context.Background(), binary, "serve")
	cmd.Env = []string{
		"CVD_DATA_DIR=" + filepath.Join("..", "..", "data"), "CVD_PDF_DIR=" + dir,
		apiSetting, metricsSetting,
	}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("serve with a bad PDF: %v, want exit code 1\n%s", err, out)
	}
	if !bytes.Contains(out, []byte("cv.de.pdf is not a PDF")) {
		t.Errorf("the log does not name the file:\n%s", out)
	}
}

func TestMissingLogoStopsStartup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../data")); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "logos"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "logos", files[0].Name())); err != nil {
		t.Fatal(err)
	}
	out, code := runServe(t, "CVD_DATA_DIR="+dir)
	if code != 1 || !strings.Contains(out, "invalid data") || !strings.Contains(out, "logo") {
		t.Fatalf("exit %d: %s", code, out)
	}
}
