package bot

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// telegramTimeout bounds a request to Telegram, from connecting to the end
// of the answer, as the Telegram library's default client does.
const telegramTimeout = time.Minute

// TelegramClient returns the client for requests to Telegram, which all go
// through proxy or, when it is nil, through the one in HTTPS_PROXY, if any.
// Requests to Transmission must not use this client.
func TelegramClient(proxy *url.URL) *http.Client {
	// A copy: the default transport itself also carries the requests to
	// Transmission.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != nil {
		transport.Proxy = http.ProxyURL(proxy)
	}
	transport.OnProxyConnectResponse = checkProxyAnswer
	return &http.Client{Timeout: telegramTimeout, Transport: transport}
}

// pollTimeout is how long a request for updates waits for one, plus a second,
// as the library counts it. The library's default equals telegramTimeout,
// which leaves that second for the way to Telegram and back. Through a slow
// proxy that is too little: each request would time out just before its
// answer came. So through a proxy, they wait ten seconds less.
func pollTimeout(proxy *url.URL) time.Duration {
	if proxy != nil {
		return telegramTimeout - 10*time.Second
	}
	return telegramTimeout
}

// checkProxyAnswer turns an HTTP proxy's refusal to connect to Telegram into
// an error that says it is the proxy's. The error would otherwise be the text
// of its answer alone, such as Forbidden, which seems to come from Telegram,
// and which could repeat the login the proxy was sent.
func checkProxyAnswer(_ context.Context, _ *url.URL, _ *http.Request, answer *http.Response) error {
	switch answer.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusProxyAuthRequired:
		return errors.New("the proxy asks for a username and password, or refused those given (HTTP 407); " +
			"give the right ones in its URL (-proxy, TT_PROXY, or HTTPS_PROXY)")
	}
	return fmt.Errorf("the proxy answered HTTP %d %s instead of connecting to Telegram", answer.StatusCode, http.StatusText(answer.StatusCode))
}
