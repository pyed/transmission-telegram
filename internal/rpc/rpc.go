// Package rpc connects to Transmission's RPC with errors that say what to
// put right when something else answers: Transmission refusing the password,
// this computer, or the host name in the URL, or a web page at a wrong URL.
package rpc

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"time"

	"github.com/pyed/transmission"
)

// timeout bounds a request, as the client's own default does.
const timeout = 30 * time.Second

// New is transmission.New with errors that say what to put right. As there,
// the client is nil only when the URL is invalid; with any other error, it
// works once the cause is gone.
func New(rawURL, username, password string) (*transmission.Client, error) {
	return transmission.New(rawURL, username, password, transmission.WithHTTPClient(&http.Client{
		Timeout:   timeout,
		Transport: explaining{http.DefaultTransport},
	}))
}

// explaining turns answers that are not the RPC's into errors. The client
// would otherwise show the page that came with them, or fail to read it as
// JSON.
type explaining struct {
	next http.RoundTripper
}

func (e explaining) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := e.next.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	if problem := explain(response); problem != "" {
		response.Body.Close()
		return nil, errors.New(problem)
	}
	return response, nil
}

// explain says why response is not the RPC's, and what to put right; it is
// empty for the RPC's own answers, which include 409, with the session ID to
// send, and for redirects, which are followed.
func explain(response *http.Response) string {
	code := response.StatusCode
	switch {
	case code == http.StatusConflict, code >= 300 && code < 400:
		return ""
	case code == http.StatusUnauthorized:
		return "Transmission refused the username or password (HTTP 401); correct -username and -password, or TR_AUTH"
	case code == http.StatusForbidden:
		return "Transmission refused this computer (HTTP 403); add its address to Transmission's rpc-whitelist, " +
			"or, after many wrong passwords, correct the password and restart Transmission"
	case code == http.StatusMisdirectedRequest:
		return "Transmission does not accept the host name in the URL (HTTP 421); add it to Transmission's rpc-host-whitelist, " +
			"have Transmission ask for a password, or use an IP address in the URL"
	case code == http.StatusNotFound || code == http.StatusOK && isWebPage(response):
		return fmt.Sprintf("a web page answered instead of Transmission's RPC (HTTP %d); "+
			"the URL (-url or TR_URL) usually ends in /transmission/rpc", code)
	case code == http.StatusMethodNotAllowed:
		return "the URL (-url or TR_URL) leads to another address (HTTP 405); give that one, such as https:// instead of http://"
	case code != http.StatusOK:
		return fmt.Sprintf("HTTP %d %s instead of an answer from Transmission's RPC", code, http.StatusText(code))
	}
	return ""
}

func isWebPage(response *http.Response) bool {
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	return mediaType == "text/html"
}
