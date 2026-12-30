package main_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func selectProvider(t *testing.T, cli, root, source string) *providerState {
	t.Helper()
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	manifest(t, root, pinProvider(t, root, string(data)))
	commitConsumer(t, root)
	out, _ := invoke(t, cli, root, 0, "bootstrap", "--from", source, "--format=json")
	state := decode(t, out).Provider
	if state == nil || state.Path == "" || state.Pin.SHA256 != providerDigest(string(data)) || state.SHA256 != state.Pin.SHA256 {
		t.Fatal(out)
	}
	return state
}

func TestIntegration(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	root := fixture(t, "ui")
	binary := filepath.Join(t.TempDir(), "provider")
	build := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-o", binary, ".")
	build.Dir = fixture(t, "platform")
	build.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build provider: %v %s", err, out)
	}
	selected := selectProvider(t, cli, root, binary)
	t.Setenv("VRAMLOT_PROVIDER", "/wrong")
	t.Setenv("VRAMLOT_PROVIDER_SHA256", strings.Repeat("0", 64))
	t.Setenv("VRAMLOT_ENDPOINT", "http://127.0.0.1:1")
	t.Run("I01 both orders", func(t *testing.T) {
		out, _ := invoke(t, cli, root, 0, "verify", "--format=json")
		r := decode(t, out)
		if r.Summary.Passed != 3 || r.Inputs.Provider.Path != selected.Path || r.Inputs.Provider.SHA256 != selected.Pin.SHA256 || r.Checks[2].Tests == nil || r.Checks[2].Tests.Passed != 1 || r.Checks[2].Tests.Results[0].Name != "both provider input orders preserve availability" {
			t.Fatal(out)
		}
	})
}

func providerDouble(t *testing.T, mode string) string {
	t.Helper()
	data := readFixture(t, "../../testdata/consumer", "provider.cjs")
	source := filepath.Join(t.TempDir(), "provider")
	if err := os.WriteFile(source, []byte(strings.Replace(data, "const mode = 'compatible'", "const mode = '"+mode+"'", 1)), 0700); err != nil {
		t.Fatal(err)
	}
	return source
}

func listener(t *testing.T, state string) (int, int, string) {
	t.Helper()
	var client, provider int
	var addr string
	if _, err := fmt.Sscan(readFixture(t, state, "listener"), &client, &provider, &addr); err != nil {
		t.Fatal(err)
	}
	return client, provider, addr
}

func checkReleased(t *testing.T, state string) {
	t.Helper()
	client, provider, addr := listener(t, state)
	pids := []int{client, provider}
	if data, err := os.ReadFile(filepath.Join(state, "client")); err == nil {
		var parent int
		if _, err := fmt.Sscan(string(data), &parent); err != nil {
			t.Fatal(err)
		}
		pids = append(pids, parent)
	}
	assertReleased(t, addr, pids...)
}

func integrationCommand(ctx context.Context, selected *providerState, state string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "node", "--test-reporter=tap", "integration.test.mjs")
	cmd.Env = append(os.Environ(), "VRAMLOT_PROVIDER="+selected.Path, "VRAMLOT_PROVIDER_SHA256="+selected.Pin.SHA256, "VRAMLOT_TEST_STATE="+state)
	return cmd
}

func nativeIntegration(t *testing.T, root string, selected *providerState, state string, exit int) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Second)
	defer cancel()
	cmd := integrationCommand(ctx, selected, state)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != exit || ctx.Err() != nil {
		t.Fatalf("native integration: want exit %d, got %v\n%s", exit, err, out)
	}
	return string(out)
}

func TestIntegrationLifecycle(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	// An inherited endpoint must never rescue an incompatible or stalled provider.
	fallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("client used an inherited endpoint")
		const first = `{"id":"resource-001","available":true}`
		const second = `{"id":"resource-002","available":false}`
		a, b := first, second
		if r.URL.Query().Get("order") == "reverse" {
			a, b = b, a
		}
		fmt.Fprintf(w, `{"resources":[%s,%s]}`, a, b)
	}))
	defer fallback.Close()
	t.Setenv("VRAMLOT_ENDPOINT", fallback.URL)
	t.Setenv("VRAMLOT_PROVIDER_URL", fallback.URL)
	for _, tc := range []struct {
		name, mode, diagnostic string
		code                   int
	}{
		{"I01 compatible", "compatible", "# pass 1", 0},
		{"I02 missing collection", "incompatible", "Expected resources array", 1},
		{"I03 silent startup", "silent", "provider readiness timed out", 3},
		{"I03 malformed startup", "invalid", "invalid provider address", 3},
		{"I04 exit during request", "exit", "provider exited prematurely (23)", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := fixture(t, "ui")
			source := providerDouble(t, tc.mode)
			selected := selectProvider(t, cli, root, source)
			nativeCode := min(tc.code, 1)
			state := t.TempDir()
			tap := nativeIntegration(t, root, selected, state, nativeCode)
			if !strings.Contains(tap, tc.diagnostic) || strings.Contains(tap, "private-invalid-address") {
				t.Fatal(tap)
			}
			checkReleased(t, state)
			state = t.TempDir()
			t.Setenv("VRAMLOT_TEST_STATE", state)
			out, _ := invoke(t, cli, root, tc.code, "check", "integration", "--format=json")
			r := decode(t, out)
			if len(r.Checks) != 1 || r.Checks[0].ExitCode == nil || *r.Checks[0].ExitCode != nativeCode ||
				tc.code == 3 && r.Summary.Incomplete != 1 || tc.code == 1 && r.Summary.Failed != 1 || tc.code == 0 && r.Summary.Passed != 1 {
				t.Fatal(out)
			}
			checkReleased(t, state)
		})
	}

	t.Run("I06 same path replacement", func(t *testing.T) {
		root := fixture(t, "ui")
		selected := selectProvider(t, cli, root, providerDouble(t, "compatible"))
		state := t.TempDir()
		t.Setenv("VRAMLOT_TEST_STATE", state)
		invoke(t, cli, root, 0, "check", "integration")
		checkReleased(t, state)
		replacement := providerDouble(t, "incompatible")
		data := readFixture(t, filepath.Dir(replacement), "provider")
		if err := os.WriteFile(selected.Path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
		state = t.TempDir()
		t.Setenv("VRAMLOT_TEST_STATE", state)
		out, _ := invoke(t, cli, root, 3, "check", "integration", "--format=json")
		if decode(t, out).Summary.Blocked != 1 {
			t.Fatal(out)
		}
		if tap := nativeIntegration(t, root, selected, state, 1); !strings.Contains(tap, "selection is missing or changed") {
			t.Fatal(tap)
		}
		if _, err := os.Stat(filepath.Join(state, "listener")); !os.IsNotExist(err) {
			t.Fatal("replacement launched with stale selection")
		}
		if current := selectProvider(t, cli, root, replacement); current.Path != selected.Path {
			t.Fatal("changed activation path")
		}
		out, _ = invoke(t, cli, root, 1, "check", "integration", "--format=json")
		r := decode(t, out)
		if r.Summary.Failed != 1 || r.Inputs.Provider.SHA256 != providerDigest(data) {
			t.Fatal(out)
		}
		checkReleased(t, state)
	})
}

func TestIntegrationInFlight(t *testing.T) {
	isolateGit(t)
	cli := installCLI(t)
	root := fixture(t, "ui")
	selected := selectProvider(t, cli, root, providerDouble(t, "hold"))
	type run struct {
		state  string
		cmd    *exec.Cmd
		output bytes.Buffer
	}
	start := func(t *testing.T, native bool) *run {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		t.Cleanup(cancel)
		r := &run{state: t.TempDir()}
		var cmd *exec.Cmd
		if native {
			cmd = integrationCommand(ctx, selected, r.state)
		} else {
			cmd = exec.CommandContext(ctx, cli, "check", "integration", "--format=json")
			cmd.Env = append(os.Environ(), "VRAMLOT_TEST_STATE="+r.state)
		}
		r.cmd = cmd
		cmd.Dir = root
		cmd.Stdout = &r.output
		cmd.WaitDelay = time.Second
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cmd.ProcessState == nil {
				cmd.Process.Signal(os.Interrupt)
				cmd.Wait()
			}
		})
		// The provider creates this marker only while handling the second real
		// request, after the first response has reached the client.
		for {
			data, err := os.ReadFile(filepath.Join(r.state, "request"))
			if err == nil && string(data) == "/resources?order=reverse" {
				return r
			}
			if ctx.Err() != nil {
				t.Fatalf("did not reach second request: %v", cmd.Wait())
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("I05 interrupt native=%t", native), func(t *testing.T) {
			r := start(t, native)
			if err := r.cmd.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			err := r.cmd.Wait()
			checkReleased(t, r.state)
			if r.cmd.ProcessState.ExitCode() != 130 {
				t.Fatalf("interrupt: %v %s", err, r.output.String())
			}
			if !native && decode(t, r.output.String()).Summary.Interrupted != 1 {
				t.Fatal(r.output.String())
			}
		})
	}
	t.Run("I07 concurrent", func(t *testing.T) {
		first, second := start(t, false), start(t, false)
		_, pid1, addr1 := listener(t, first.state)
		_, pid2, addr2 := listener(t, second.state)
		if pid1 == pid2 || addr1 == addr2 {
			t.Fatal("shared provider or port")
		}
		for _, r := range []*run{first, second} {
			if err := os.WriteFile(filepath.Join(r.state, "release"), nil, 0600); err != nil {
				t.Fatal(err)
			}
			err := r.cmd.Wait()
			checkReleased(t, r.state)
			if err != nil || decode(t, r.output.String()).Summary.Passed != 1 {
				t.Fatalf("concurrent: %v %s", err, r.output.String())
			}
		}
	})
}
