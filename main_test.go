package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/pyed/transmission-telegram/v2/internal/config"
)

const testToken = "123456:TEST-SECRET"

// fakeTransmission answers session-get with version 4.0.6.
func fakeTransmission(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"success","arguments":{"version":"4.0.6","rpc-version":17}}`))
	}))
	t.Cleanup(server.Close)
	return server
}

// refusingTransmission answers as Transmission does a wrong password.
func refusingTransmission(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("<h1>401: Unauthorized</h1><p>Unauthorized User</p>"))
	}))
	t.Cleanup(server.Close)
	return server
}

// fakeTelegram answers getMe as @MyBot, or, with refuse, as Telegram does a
// revoked token.
func fakeTelegram(t *testing.T, refuse bool) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if refuse {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"id":123456,"is_bot":true,"first_name":"Bot","username":"MyBot"}}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestRunPrintsTheVersion(t *testing.T) {
	var out bytes.Buffer
	if err := run(context.Background(), &config.Config{ShowVersion: true}, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "transmission-telegram "+config.Version+"\n" {
		t.Fatalf("output = %q", got)
	}
}

// A damaged state file stops the bot with an error, rather than letting it
// start afresh and lose what it remembered.
func TestRunStopsOnADamagedStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{BotToken: testToken, Masters: config.MasterSlice{"7"},
		RPCURL: fakeTransmission(t).URL + "/transmission/rpc", StateFile: path}
	err := run(context.Background(), cfg, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "is damaged") {
		t.Fatalf("run = %v", err)
	}
}

// The log says why Transmission cannot be used, without the password, and
// the bot goes on: here to the state file, whose damage ends the test.
func TestRunSaysWhyTransmissionCannotBeUsed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{BotToken: testToken, Masters: config.MasterSlice{"7"}, StateFile: path,
		RPCURL: refusingTransmission(t).URL + "/transmission/rpc", Username: "user", Password: "hunter2"}
	var out bytes.Buffer
	if err := run(context.Background(), cfg, &out); err == nil || !strings.Contains(err.Error(), "is damaged") {
		t.Fatalf("run = %v", err)
	}
	if log := out.String(); !strings.Contains(log, "Transmission refused the username or password") || strings.Contains(log, "hunter2") {
		t.Fatalf("log = %s", log)
	}
}

// -install checks that Telegram takes the token and Transmission answers,
// and says so without the token.
func TestCheckConnections(t *testing.T) {
	ctx := context.Background()
	transmissionURL := fakeTransmission(t).URL + "/transmission/rpc"
	cfg := &config.Config{BotToken: testToken, RPCURL: transmissionURL}
	var out bytes.Buffer
	if err := checkConnections(ctx, cfg, &out, tgbot.WithServerURL(fakeTelegram(t, false).URL)); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "Checked: Telegram bot @MyBot, Transmission 4.0.6 at "+transmissionURL+"\n" {
		t.Fatalf("output = %q", got)
	}

	err := checkConnections(ctx, cfg, &out, tgbot.WithServerURL(fakeTelegram(t, true).URL))
	if err == nil || !strings.HasPrefix(err.Error(), "telegram, with the bot token: ") || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("a refused token: %v", err)
	}

	cfg.RPCURL = "http://user:hunter2@127.0.0.1:1/transmission/rpc"
	err = checkConnections(ctx, cfg, &out, tgbot.WithServerURL(fakeTelegram(t, false).URL))
	if err == nil || !strings.Contains(err.Error(), "start it, or correct the settings") || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("Transmission down: %v", err)
	}

	cfg.RPCURL, cfg.Username, cfg.Password = refusingTransmission(t).URL+"/transmission/rpc", "user", "hunter2"
	err = checkConnections(ctx, cfg, &out, tgbot.WithServerURL(fakeTelegram(t, false).URL))
	if err == nil || !strings.Contains(err.Error(), "Transmission refused the username or password") || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("a refused password: %v", err)
	}
}

// An explicit Telegram proxy overrides NO_PROXY for Telegram only. The RPC
// still uses HTTP_PROXY. Start a fresh process because net/http caches the
// environment the first time it chooses a proxy.
func TestTelegramProxyPreservesRPCEnvironment(t *testing.T) {
	const child = "TT_TEST_RPC_PROXY_CHILD"
	if os.Getenv(child) == "" {
		exe, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(exe, "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), child+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, output)
		}
		return
	}

	// Each fake answers only its own protocol. Neither .invalid name
	// resolves, so bypassing a proxy or swapping the two fails the check.
	telegramProxy, err := url.Parse(fakeTelegram(t, false).URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HTTP_PROXY", fakeTransmission(t).URL)
	t.Setenv("NO_PROXY", "telegram.invalid")
	t.Setenv("REQUEST_METHOD", "")
	cfg := &config.Config{BotToken: testToken, Proxy: telegramProxy,
		RPCURL: "http://transmission.invalid:9091/transmission/rpc"}
	var out bytes.Buffer
	if err := checkConnections(t.Context(), cfg, &out, tgbot.WithServerURL("http://telegram.invalid")); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, "@MyBot, Transmission 4.0.6") {
		t.Fatalf("unexpected connection check: %q", got)
	}
}

// logUntil is a log that calls found once it has text.
type logUntil struct {
	bytes.Buffer
	text  string
	found func()
}

func (l *logUntil) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte(l.text)) {
		l.found()
	}
	return l.Buffer.Write(line)
}

// Both -install's check and the bot reach Telegram through the proxy, and
// Transmission directly. The log names the proxy, but never its login, also
// when the proxy refuses it.
func TestOnlyTelegramIsReachedThroughTheProxy(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	takeAsked := func() []string {
		mu.Lock()
		defer mu.Unlock()
		hosts := slices.Compact(asked)
		asked = nil
		return hosts
	}
	// The proxy answers for Telegram over HTTP, and refuses the login when it
	// is to connect over HTTPS, to the real one.
	telegram := fakeTelegram(t, false).Config.Handler
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Host)
		mu.Unlock()
		if r.Method == http.MethodConnect {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		telegram.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	proxyURL, err := url.Parse(proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxyURL.User = url.UserPassword("alice", "hunter2")
	cfg := &config.Config{BotToken: testToken, Masters: config.MasterSlice{"7"}, Proxy: proxyURL,
		RPCURL: fakeTransmission(t).URL + "/transmission/rpc", StateFile: filepath.Join(t.TempDir(), "state.json")}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var out bytes.Buffer
	if err := checkConnections(ctx, cfg, &out, tgbot.WithServerURL("http://telegram.invalid")); err != nil {
		t.Fatal(err)
	}
	if hosts := takeAsked(); !slices.Equal(hosts, []string{"telegram.invalid"}) {
		t.Errorf("-install asked the proxy for %q", hosts)
	}

	log := &logUntil{text: "(HTTP 407)", found: cancel}
	if err := run(ctx, cfg, log); err == nil || ctx.Err() != context.Canceled {
		t.Errorf("run = %v, without the proxy's refusal", err)
	}
	if hosts := takeAsked(); !slices.Equal(hosts, []string{"api.telegram.org:443"}) {
		t.Errorf("the bot asked the proxy for %q", hosts)
	}
	if text := log.String(); !strings.Contains(text, " proxy="+proxy.URL+"\n") || strings.Contains(text, "Transmission cannot be used") {
		t.Errorf("the log does not name the proxy, or Transmission was not reached:\n%s", text)
	}
	for _, login := range []string{"alice", "hunter2", base64.StdEncoding.EncodeToString([]byte("alice:hunter2"))} {
		if strings.Contains(out.String()+log.String(), login) {
			t.Errorf("the output shows the proxy's login:\n%s%s", out.String(), log.String())
		}
	}
}
