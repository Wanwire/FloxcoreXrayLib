package libxraygo

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fakeResolver map[string]string

func (r fakeResolver) ResolveDirect(host string) string {
	return r[host]
}

func TestDefaultTransportResolvesWithDirectResolver(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())

	// The server listens on 127.0.0.1 only, so ::1 refuses the connection.
	// 192.0.2.1 (TEST-NET-1) does not answer, so its dial must not use all the time.
	RegisterDirectResolver(fakeResolver{
		"connectivity.test": "::1,127.0.0.1",
		"slow.test":         "192.0.2.1,127.0.0.1",
	})
	defer RegisterDirectResolver(nil)

	for _, host := range []string{"connectivity.test", "slow.test"} {
		start := time.Now()
		response, err := (&http.Client{Timeout: 4 * time.Second}).Get("http://" + host + ":" + port + "/")
		if err != nil {
			t.Fatalf("request to %s failed: %v", host, err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			t.Fatalf("status %d from %s", response.StatusCode, host)
		}
		t.Logf("%s answered after %v", host, time.Since(start))
	}

	_, err := (&http.Client{}).Get("http://unknown.test:" + port + "/")
	var dnsError *net.DNSError
	if !errors.As(err, &dnsError) || !dnsError.IsNotFound {
		t.Fatalf("expected a not-found DNS error, got %v", err)
	}
}
