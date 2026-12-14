package libxraygo

import (
	"fmt"
	"net"
	"runtime"
	"testing"
)

// freeLoopbackPort returns a port on 127.0.0.1 that nothing listens on now
func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func socksInboundsConfig(ports ...int) string {
	inbounds := ""
	for i, port := range ports {
		if i > 0 {
			inbounds += ","
		}
		inbounds += fmt.Sprintf(`{"tag": "in-%d", "listen": "127.0.0.1", "port": %d, "protocol": "socks", "settings": {"auth": "noauth"}}`, port, port)
	}
	return fmt.Sprintf(`{
		"log": {"loglevel": "none"},
		"inbounds": [%s],
		"outbounds": [{"tag": "direct", "protocol": "freedom"}]
	}`, inbounds)
}

// A start that fails on one inbound must not leave the inbounds that started before it running
func TestFailedStartClosesTheStartedInbounds(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	takenPort := taken.Addr().(*net.TCPAddr).Port
	freePort := freeLoopbackPort(t)

	// xray starts the inbounds in the random order of a map: start often enough
	// that the free inbound starts before the taken one at least once
	for attempt := 0; attempt < 20; attempt++ {
		handler := &fakeCallbackHandler{}
		controller := NewXrayCoreController(handler)
		controller.Start(socksInboundsConfig(freePort, takenPort))
		if controller.IsRunning || handler.startFailure == "" {
			controller.Stop()
			t.Fatalf("attempt %d: xray-core started with a taken port", attempt)
		}
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", freePort))
		if err != nil {
			t.Fatalf("attempt %d: the inbound of the failed start still listens: %v", attempt, err)
		}
		listener.Close()
		if controller.coreInstance != nil {
			t.Fatalf("attempt %d: the controller keeps the instance that failed", attempt)
		}
	}

	// After the failures, a start without the taken port succeeds
	handler := &fakeCallbackHandler{}
	controller := NewXrayCoreController(handler)
	controller.Start(socksInboundsConfig(freePort))
	if !controller.IsRunning {
		t.Fatalf("xray-core did not start: %s", handler.startFailure)
	}
	controller.Stop()
}

// xray-core starts the goroutine of its API server before the inbounds, and the close after
// a failed start clears the server that this goroutine serves. With one P the goroutine runs
// only after the close: it must not panic then, because a panic there ends the process.
func TestFailedStartWithAPIDoesNotPanic(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))

	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()

	handler := &fakeCallbackHandler{}
	controller := NewXrayCoreController(handler)
	controller.Start(fmt.Sprintf(`{
		"log": {"loglevel": "none"},
		"api": {"tag": "api", "services": ["StatsService"]},
		"inbounds": [{"tag": "in", "listen": "127.0.0.1", "port": %d, "protocol": "socks", "settings": {"auth": "noauth"}}],
		"outbounds": [{"tag": "direct", "protocol": "freedom"}]
	}`, taken.Addr().(*net.TCPAddr).Port))
	if controller.IsRunning || handler.startFailure == "" {
		controller.Stop()
		t.Fatal("xray-core started with a taken port")
	}

	// Let the goroutine of the API server run
	runtime.Gosched()
}
