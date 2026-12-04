package traffic

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	mproxy "github.com/lqqyt2423/go-mitmproxy/proxy"
)

type sseCleanupProbe struct {
	mproxy.BaseAddon
	started chan *mproxy.Flow
	message chan struct{}
}

func (p *sseCleanupProbe) SSEStart(f *mproxy.Flow) { p.started <- f }
func (p *sseCleanupProbe) SSEMessage(f *mproxy.Flow) {
	select {
	case p.message <- struct{}{}:
	default:
	}
}

func TestCompletedSSEFlowReleased(t *testing.T) {
	for _, body := range []string{"", "data: fixture\n\n"} {
		name := "empty"
		if body != "" {
			name = "normal-event"
		}
		t.Run(name, func(t *testing.T) {
			probe := &sseCleanupProbe{started: make(chan *mproxy.Flow, 1), message: make(chan struct{}, 1)}
			tr, s, proxyURL := startProxy(t, probe)
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(200)
				w.(http.Flusher).Flush()
				if body != "" {
					_, _ = io.WriteString(w, body)
					w.(http.Flusher).Flush()
					// Ensure a successful read before EOF for the normal-end control.
					select {
					case <-probe.message:
					case <-r.Context().Done():
					}
				}
			}))
			defer srv.Close()
			client := proxyClient(t, tr, proxyURL)
			client.Timeout = 2 * time.Second
			defer client.CloseIdleConnections()
			resp, err := client.Get(localhostURL(srv.URL) + "/events")
			if err != nil {
				t.Fatal(err)
			}
			_, err = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			var flow *mproxy.Flow
			select {
			case flow = <-probe.started:
			case <-time.After(time.Second):
				t.Fatal("no SSE start")
			}
			select {
			case <-flow.Done():
			case <-time.After(time.Second):
				t.Fatal("response handler did not finish")
			}
			waitFor(t, "completed SSE removal", func() bool {
				_, retained := s.streams.Load(flow)
				return !retained
			})
		})
	}
}

func TestSSEWatcherStopsOnRecorderClose(t *testing.T) {
	tr, err := Open(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tr.Close() })
	s := tr.proxy.Addons[0].(*sink)
	flow := &mproxy.Flow{} // No Done signal or recordable request.
	s.SSEStart(flow)
	if err := tr.Close(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "shutdown SSE removal", func() bool {
		_, retained := s.streams.Load(flow)
		return !retained
	})
}
