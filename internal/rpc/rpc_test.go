package rpc

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// serve starts a server that answers every request with status, contentType,
// and body.
func serve(t *testing.T, status int, contentType, body string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// What Transmission, or something at a wrong address, answers instead of the
// RPC is told in words that say what to put right, never as the page that
// came with it, nor with the password.
func TestErrorsSayWhatToPutRight(t *testing.T) {
	const page = "text/html; charset=ISO-8859-1"
	for _, test := range []struct {
		name, want        string
		status            int
		contentType, body string
	}{
		{"wrong password", "refused the username or password (HTTP 401)", 401, page, "<h1>401: Unauthorized</h1><p>Unauthorized User</p>"},
		{"address not in rpc-whitelist", "rpc-whitelist", 403, page, "<h1>403: Forbidden</h1><p>Unauthorized IP Address.</p>"},
		{"host name not in rpc-host-whitelist", "rpc-host-whitelist", 421, page, "<h1>421: </h1><p>Transmission received your request, but the hostname was unrecognized.</p>"},
		{"no such path", "usually ends in /transmission/rpc", 404, page, "<h1>404: Not Found</h1>/rpc"},
		{"the web interface", "usually ends in /transmission/rpc", 200, "text/html", "<!doctype html><title>Transmission</title>"},
		{"a proxy without Transmission", "HTTP 502 Bad Gateway", 502, page, "<html><center>nginx</center></html>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			url := strings.Replace(serve(t, test.status, test.contentType, test.body), "://", "://user:hunter2@", 1)
			client, err := New(url, "user", "hunter2")
			if client == nil || err == nil {
				t.Fatalf("New = %v, %v; want a client and an error", client, err)
			}
			if got := err.Error(); !strings.Contains(got, test.want) || strings.ContainsAny(got, "<>") || strings.Contains(got, "hunter2") {
				t.Fatalf("error = %q, want one with %q", got, test.want)
			}
		})
	}
}

// The URL without its path leads to the web interface, and an http:// one may
// lead to https://: both redirects end where the RPC cannot answer.
func TestRedirectsAwayFromTheRPCAreExplained(t *testing.T) {
	for _, test := range []struct{ name, want string }{
		{"to the web interface", "usually ends in /transmission/rpc"},
		{"to the RPC", "leads to another address (HTTP 405)"},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/transmission/web/":
					w.Header().Set("Content-Type", "text/html")
					_, _ = io.WriteString(w, "<!doctype html>")
				case r.URL.Path == "/moved/rpc" && r.Method != http.MethodPost:
					w.WriteHeader(http.StatusMethodNotAllowed)
				case test.name == "to the RPC":
					http.Redirect(w, r, "/moved/rpc", http.StatusMovedPermanently)
				default:
					http.Redirect(w, r, "/transmission/web/", http.StatusMovedPermanently)
				}
			}))
			t.Cleanup(server.Close)
			if _, err := New(server.URL, "", ""); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want one with %q", err, test.want)
			}
		})
	}
}

// The RPC itself is left alone: its 409 gives the session ID to send, and
// its own errors come as they are.
func TestTheRPCsAnswersPassThrough(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Transmission-Session-Id") != "abc" {
			w.Header().Set("X-Transmission-Session-Id", "abc")
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, "<h1>409: Conflict</h1>")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		request, _ := io.ReadAll(r.Body)
		if strings.Contains(string(request), "session-get") {
			_, _ = io.WriteString(w, `{"result":"success","arguments":{"version":"4.1.3"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"result":"no such method"}`)
	}))
	t.Cleanup(server.Close)
	client, err := New(server.URL+"/transmission/rpc", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if session, err := client.GetSession(context.Background()); err != nil || session.Version != "4.1.3" {
		t.Fatalf("GetSession = %+v, %v", session, err)
	}
	if err := client.Execute(context.Background(), "nonsense", nil, nil); err == nil || err.Error() != "no such method" {
		t.Fatalf("the RPC's own error = %v", err)
	}
}

// An invalid URL gives no client, as main expects.
func TestInvalidURL(t *testing.T) {
	if client, err := New("http://[::1", "", ""); client != nil || err == nil {
		t.Fatalf("New = %v, %v", client, err)
	}
}
