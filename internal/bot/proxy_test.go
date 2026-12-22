package bot

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/pyed/transmission"
	"github.com/pyed/transmission-telegram/v2/internal/config"
)

// telegramName is the fake Telegram's name behind a testProxy. It never
// resolves, so requests that do not go through the proxy fail.
const telegramName = "telegram.invalid"

// proxyLogin is the login a testProxy asks for, with characters that a URL
// must percent-encode.
var proxyLogin = url.UserPassword("alice", "hunter2/#@:%")

// showsLogin reports whether text has any part of proxyLogin, also as HTTP
// proxies are sent it.
func showsLogin(text string) bool {
	password, _ := proxyLogin.Password()
	sent := base64.StdEncoding.EncodeToString([]byte(proxyLogin.Username() + ":" + password))
	return strings.Contains(text, "alice") || strings.Contains(text, "hunter2") || strings.Contains(text, sent)
}

// testProxy is a proxy that runs inside the test, over HTTP or SOCKS5, asks
// for proxyLogin, and connects to telegramName only.
type testProxy struct {
	url  *url.URL // with proxyLogin
	stop func()

	mu       sync.Mutex
	telegram string   // the address telegramName leads to; none when empty
	refusals int      // how many logins to refuse, right or not
	targets  []string // what it was asked to connect to, in order
}

// newTestProxy starts a proxy of a kind, http, https, socks5, or socks5h,
// that leads to telegram.
func newTestProxy(t *testing.T, kind, telegram string) *testProxy {
	t.Helper()
	p := &testProxy{telegram: telegram}
	var address string
	if strings.HasPrefix(kind, "http") {
		server := httptest.NewUnstartedServer(p)
		if kind == "https" {
			server.StartTLS()
		} else {
			server.Start()
		}
		address, p.stop = server.Listener.Addr().String(), server.Close
	} else {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address, p.stop = listener.Addr().String(), func() { _ = listener.Close() }
		go func() {
			for {
				client, err := listener.Accept()
				if err != nil {
					return
				}
				go p.serveSOCKS(client)
			}
		}()
	}
	t.Cleanup(p.stop)
	p.url = &url.URL{Scheme: kind, User: proxyLogin, Host: address}
	return p
}

// set changes how the proxy answers.
func (p *testProxy) set(change func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	change()
}

// asked returns what the proxy was asked to connect to, each once.
func (p *testProxy) asked() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Compact(slices.Sorted(slices.Values(p.targets)))
}

func (p *testProxy) admits(username, password string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refusals > 0 {
		p.refusals--
		return false
	}
	right, _ := proxyLogin.Password()
	return username == proxyLogin.Username() && password == right
}

func (p *testProxy) connect(target string) (net.Conn, error) {
	p.mu.Lock()
	p.targets = append(p.targets, target)
	telegram := p.telegram
	p.mu.Unlock()
	if host, _, _ := net.SplitHostPort(target); host != telegramName || telegram == "" {
		return nil, fmt.Errorf("no way to %s", target)
	}
	return net.Dial("tcp", telegram)
}

// ServeHTTP is the proxy over HTTP, for https:// URLs only.
func (p *testProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Header.Set("Authorization", r.Header.Get("Proxy-Authorization"))
	username, password, _ := r.BasicAuth()
	client, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	if !p.admits(username, password) {
		// The least careful answer a proxy could give.
		_, _ = fmt.Fprintf(client, "HTTP/1.1 407 No access for %s:%s\r\n\r\n", username, password)
		return
	}
	telegram, err := p.connect(r.Host)
	if err != nil {
		_, _ = io.WriteString(client, "HTTP/1.1 403 Forbidden\r\n\r\n")
		return
	}
	_, _ = io.WriteString(client, "HTTP/1.1 200 Connected\r\n\r\n")
	passOn(client, telegram)
}

// serveSOCKS is the proxy over SOCKS5, as far as net/http uses it: RFC 1928
// to connect to a host by name, with the login of RFC 1929.
func (p *testProxy) serveSOCKS(client net.Conn) {
	defer client.Close()
	next := func(n byte) []byte {
		field := make([]byte, n)
		_, _ = io.ReadFull(client, field) // zeros once the client is gone
		return field
	}
	text := func() string { return string(next(next(1)[0])) } // after its length
	answer := func(code byte) { _, _ = client.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0}) }

	next(1) // the version
	if methods := text(); !strings.Contains(methods, "\x02") {
		_, _ = client.Write([]byte{5, 0xff}) // it offers no login
		return
	}
	_, _ = client.Write([]byte{5, 2})
	next(1) // the version
	username := text()
	if !p.admits(username, text()) {
		_, _ = client.Write([]byte{1, 1})
		return
	}
	_, _ = client.Write([]byte{1, 0})
	if request := next(4); request[3] != 3 {
		answer(8) // not a name
		return
	}
	host := text()
	telegram, err := p.connect(net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(next(2))))))
	if err != nil {
		answer(2)
		return
	}
	answer(0)
	passOn(client, telegram)
}

// passOn passes on what either connection sends, until one ends.
func passOn(a, b net.Conn) {
	ended := make(chan struct{}, 2)
	for _, way := range [][2]net.Conn{{a, b}, {b, a}} {
		go func() {
			_, _ = io.Copy(way[0], way[1])
			ended <- struct{}{}
		}()
	}
	<-ended
	_ = a.Close()
	_ = b.Close()
}

// botBehindProxy is a bot that has only the proxy to reach ft, which answers
// over HTTPS, as Telegram does.
func botBehindProxy(t *testing.T, kind string, ft *fakeTelegram) (*Bot, *testProxy) {
	t.Helper()
	server := httptest.NewUnstartedServer(ft.Config.Handler)
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	proxy := newTestProxy(t, kind, server.Listener.Addr().String())

	client := TelegramClient(proxy.url)
	t.Cleanup(client.CloseIdleConnections)
	// Telegram's certificate and the proxy's are httptest's, for example.com.
	transport := client.Transport.(*http.Transport)
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{}
	}
	transport.TLSClientConfig.RootCAs = x509.NewCertPool()
	transport.TLSClientConfig.RootCAs.AddCert(server.Certificate())
	transport.TLSClientConfig.ServerName = "example.com"

	api, err := tgbot.New(testBotToken, tgbot.WithServerURL("https://"+telegramName), tgbot.WithSkipGetMe(),
		tgbot.WithHTTPClient(pollTimeout(proxy.url), client))
	if err != nil {
		t.Fatal(err)
	}
	b := newTestBot(t, api, nil)
	b.telegram = client
	return b, proxy
}

// upload is a .torrent file sent to the bot in chat 42.
func upload() *request {
	return &request{chatID: 42, message: &models.Message{
		Chat:     models.Chat{ID: 42},
		Document: &models.Document{FileID: "test-file-id", FileName: "upload.torrent"},
	}}
}

// Every kind of proxy the setting takes leads to Telegram over HTTPS, for
// messages and downloads, with the login, and looks up Telegram's name
// itself, which may not resolve where Telegram is blocked.
func TestTelegramThroughEachKindOfProxy(t *testing.T) {
	for _, kind := range []string{"http", "https", "socks5", "socks5h"} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			ft := newFakeTelegram(t)
			ft.fileBytes = fakeTorrent
			b, proxy := botBehindProxy(t, kind, ft)

			b.reply(ctx, req(), "hello")
			if texts := ft.sentTexts(); !slices.Equal(texts, []string{"hello"}) {
				t.Errorf("sent %q", texts)
			}
			data, err := downloadTelegramFile(ctx, b.telegram, b.API.FileDownloadLink(&models.File{FilePath: "upload.torrent"}))
			if err != nil || !bytes.Equal(data, fakeTorrent) {
				t.Errorf("downloaded %q, %v", data, err)
			}
			if asked := proxy.asked(); !slices.Equal(asked, []string{telegramName + ":443"}) {
				t.Errorf("the proxy was asked for %q", asked)
			}
		})
	}
}

// New has everything the bot asks of Telegram go through the proxy in its
// settings, downloads included, and what it asks of Transmission directly.
// Its requests for updates leave the proxy time to pass on the answer
// before they time out; without a proxy, they last as long as ever.
func TestNewReachesOnlyTelegramThroughTheProxy(t *testing.T) {
	for _, test := range []struct {
		name    string
		proxied bool
		poll    string // the seconds Telegram is asked to wait
	}{
		{"with a proxy", true, "49"},
		{"without", false, "59"},
	} {
		t.Run(test.name, func(t *testing.T) {
			shortenStartupDelay(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			ft, fts := newFakeTelegram(t), newFakeTransmission(t)
			ft.fileBytes = fakeTorrent
			client, err := transmission.New(fts.URL+"/transmission/rpc", "", "")
			if err != nil {
				t.Fatal(err)
			}
			cfg, serverURL := &config.Config{BotToken: testBotToken}, ft.URL
			proxy := newTestProxy(t, "socks5", ft.Listener.Addr().String())
			var want []string
			if test.proxied {
				cfg.Proxy, serverURL, want = proxy.url, "http://"+telegramName, []string{telegramName + ":80"}
			}
			b, err := New(ctx, cfg, client, memoryState(t), slog.New(slog.NewTextHandler(io.Discard, nil)), tgbot.WithServerURL(serverURL))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(b.telegram.CloseIdleConnections)
			if b.telegram.Timeout != time.Minute {
				t.Errorf("a request to Telegram may take %v", b.telegram.Timeout)
			}

			b.receiveTorrent(ctx, upload())
			if texts := ft.sentTexts(); len(texts) != 1 || !strings.Contains(texts[0], "<b>Added:</b>") {
				t.Errorf("sent %q", texts)
			}
			if adds := fts.addRequests(); len(adds) != 1 {
				t.Errorf("Transmission got %d torrents", len(adds))
			}

			var poll string
			ft.onUpdates = func(timeout string) {
				poll = timeout
				cancel()
			}
			b.Start(ctx)
			if poll != test.poll {
				t.Errorf("asked Telegram to wait %q seconds for updates, want %s", poll, test.poll)
			}
			if asked := proxy.asked(); !slices.Equal(asked, want) {
				t.Errorf("the proxy was asked for %q, want %q", asked, want)
			}
		})
	}
}

// Whatever goes wrong with a proxy, the log and the error say so, and that
// it is the proxy's, but never show its login.
func TestProxyFailuresAreLoggedWithoutTheLogin(t *testing.T) {
	refuse := func(p *testProxy) { p.set(func() { p.refusals = 1 }) }
	down := func(p *testProxy) { p.stop() }
	for _, test := range []struct {
		name, kind string
		fail       func(*testProxy)
		want       string
	}{
		{"HTTP, down", "http", down, "proxyconnect tcp: dial tcp 127.0.0.1:"},
		{"HTTPS, down", "https", down, "proxyconnect tcp: dial tcp 127.0.0.1:"},
		{"SOCKS5, down", "socks5", down, "proxyconnect tcp: dial tcp 127.0.0.1:"},
		{"HTTP, refusing the login", "http", refuse, "the proxy asks for a username and password, or refused those given (HTTP 407)"},
		{"SOCKS5, refusing the login", "socks5", refuse, "username/password authentication failed"},
		{"HTTP, refusing to connect", "http", func(*testProxy) {}, "the proxy answered HTTP 403 Forbidden instead of connecting to Telegram"},
		{"SOCKS5, refusing to connect", "socks5", func(*testProxy) {}, "connection not allowed by ruleset"},
	} {
		t.Run(test.name, func(t *testing.T) {
			proxy := newTestProxy(t, test.kind, "")
			test.fail(proxy)
			logs, err := startOnce(t, &config.Config{BotToken: testBotToken, Proxy: proxy.url})
			if !strings.Contains(logs, test.want) {
				t.Errorf("the log does not say %q:\n%s", test.want, logs)
			}
			if err == nil || showsLogin(logs+err.Error()) {
				t.Errorf("New = %v, and the log or the error shows the login:\n%s", err, logs)
			}
		})
	}
}

// startOnce has New try once to reach Telegram, at https://telegram.invalid,
// and returns what it logged and its error.
func startOnce(t *testing.T, cfg *config.Config) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	restore := startupDelay
	startupDelay = func(int) time.Duration {
		cancel()
		return time.Hour
	}
	defer func() { startupDelay = restore }()
	var logs strings.Builder
	_, err := New(ctx, cfg, nil, memoryState(t), slog.New(slog.NewTextHandler(&logs, nil)), tgbot.WithServerURL("https://"+telegramName))
	return logs.String(), err
}

// When a proxy fails a command and then works again, the chat is told why
// the command failed, but not the proxy's login.
func TestProxyFailuresAreToldInTheChatWithoutTheLogin(t *testing.T) {
	for kind, want := range map[string]string{
		"http":   "(HTTP 407)",
		"socks5": "username/password authentication failed",
	} {
		t.Run(kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			ft := newFakeTelegram(t)
			b, proxy := botBehindProxy(t, kind, ft)
			proxy.set(func() { proxy.refusals = 1 })
			b.receiveTorrent(ctx, upload())
			if texts := ft.sentTexts(); len(texts) != 1 || !strings.Contains(texts[0], want) || showsLogin(texts[0]) {
				t.Fatalf("the chat was told %q, want %q without the login", texts, want)
			}
		})
	}
}

// Without the setting, the proxy in HTTPS_PROXY still applies, login and
// all, and the login is not shown either. net/http reads the variable once
// in a process, so the bot starts in another one here: twice, as the proxy
// refuses the login first, and then takes it but does not connect.
func TestHTTPSProxyAppliesWithoutTheSetting(t *testing.T) {
	const child = "TT_TEST_HTTPS_PROXY_CHILD"
	if os.Getenv(child) != "" {
		for range 2 {
			fmt.Println(startOnce(t, &config.Config{BotToken: testBotToken}))
		}
		return
	}
	proxy := newTestProxy(t, "http", "")
	proxy.set(func() { proxy.refusals = 1 })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(exe, "-test.run=^"+t.Name()+"$")
	command.Env = append(os.Environ(), child+"=1", "HTTPS_PROXY="+proxy.url.String(), "NO_PROXY=", "no_proxy=")
	output, err := command.CombinedOutput()
	if asked := proxy.asked(); err != nil || !slices.Equal(asked, []string{telegramName + ":443"}) {
		t.Errorf("the proxy was asked for %q; %v", asked, err)
	}
	if log := string(output); !strings.Contains(log, "(HTTP 407)") || !strings.Contains(log, "HTTP 403 Forbidden") || showsLogin(log) {
		t.Errorf("the log lacks one of the proxy's answers, or shows the login:\n%s", log)
	}
}
