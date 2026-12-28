//go:build !with_utls

package main

import (
	"net/http"
	"sync"
	"time"
)

var (
	sharedSubNoUTLSOnce sync.Once
	sharedSubNoUTLS     http.RoundTripper
)

func newSubscriptionTransport() http.RoundTripper {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 45 * time.Second,
		TLSHandshakeTimeout:   20 * time.Second,
	}
}

// defaultSubscriptionTransport shares one transport so HTTP keep-alive
// connections are reused across subscription fetches.
func defaultSubscriptionTransport() http.RoundTripper {
	sharedSubNoUTLSOnce.Do(func() { sharedSubNoUTLS = newSubscriptionTransport() })
	return sharedSubNoUTLS
}
