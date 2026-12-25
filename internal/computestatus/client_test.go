package computestatus

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fixtureToken = "synthetic-reader-token-for-tests-only"

var observed = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

func payload(change map[string]any) string {
	fields := map[string]any{"workers_available": 0, "jobs_active": 0, "tiles_queued": 0, "tiles_running": 0, "observed_at": observed.Format(time.RFC3339)}
	for key, value := range change {
		fields[key] = value
	}
	data, _ := json.Marshal(fields)
	return string(data)
}

func clientFixture(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server, string, string) {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	dir := t.TempDir()
	token, ca := filepath.Join(dir, "reader.token"), filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(token, []byte(fixtureToken), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	client, err := New(server.URL, token, ca)
	if err != nil {
		t.Fatal(err)
	}
	client.now = func() time.Time { return observed }
	t.Cleanup(func() { client.http.CloseIdleConnections() })
	return client, server, token, ca
}

func TestReaderStatusAcceptsZeroAndNonzeroCounts(t *testing.T) {
	for _, count := range []int{0, 3} {
		client, _, _, _ := clientFixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != "/v1/metrics" || r.Header.Get("Authorization") != "Bearer "+fixtureToken {
				t.Errorf("unexpected reader request: %s %s", r.Method, r.URL.Path)
			}
			fmt.Fprint(w, payload(map[string]any{"workers_available": count, "jobs_active": count}))
		})
		want := fmt.Sprintf("Compute: %d available workers; %d active jobs; 0 queued tiles; 0 running tiles. Observed 2026-12-20T12:00:00Z.", count, count)
		if got := client.Status(t.Context()); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

func TestReaderStatusRejectsInvalidAndUnavailableObservations(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
	}{
		{"revoked", `{"error":"secret fixture error"}`, 401},
		{"scope", `{"error":"secret fixture error"}`, 403},
		{"datastore", `{"error":"secret fixture error"}`, 503},
		{"redirect", payload(nil), 302},
		{"malformed", "not JSON", 200}, {"missing", "{}", 200},
		{"null count", payload(map[string]any{"jobs_active": nil}), 200},
		{"null time", payload(map[string]any{"observed_at": nil}), 200},
		{"negative", payload(map[string]any{"tiles_running": -1}), 200},
		{"fraction", payload(map[string]any{"tiles_running": 1.5}), 200},
		{"boolean", payload(map[string]any{"tiles_running": true}), 200},
		{"stale", payload(map[string]any{"observed_at": observed.Add(-31 * time.Second).Format(time.RFC3339)}), 200},
		{"future", payload(map[string]any{"observed_at": observed.Add(6 * time.Second).Format(time.RFC3339)}), 200},
		{"private field", payload(map[string]any{"nodes": []string{"private-fixture"}}), 200},
		{"trailing", payload(nil) + ` {}`, 200},
		{"oversize", payload(nil) + strings.Repeat(" ", 4096), 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _, _, _ := clientFixture(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); fmt.Fprint(w, tc.body) })
			if got := client.Status(t.Context()); got != Unavailable {
				t.Fatalf("unsafe success response: %q", got)
			}
		})
	}
}

func TestReaderStatusDoesNotFollowRedirectOrCacheHealth(t *testing.T) {
	redirected := false
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected = true; t.Error("followed redirect") }))
	defer target.Close()
	calls := 0
	client, _, _, _ := clientFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, payload(nil))
			return
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	if client.Status(t.Context()) == Unavailable {
		t.Fatal("healthy source unavailable")
	}
	if client.Status(t.Context()) != Unavailable || redirected {
		t.Fatal("reused health or followed redirect")
	}
}

func TestReaderStatusCancellationAndTLSFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	client, server, token, _ := clientFixture(t, func(w http.ResponseWriter, r *http.Request) { cancel(); <-r.Context().Done() })
	if client.Status(ctx) != Unavailable {
		t.Fatal("cancelled request reported healthy")
	}
	untrusted, err := New(server.URL, token, "")
	if err != nil {
		t.Fatal(err)
	}
	defer untrusted.http.CloseIdleConnections()
	if untrusted.Status(t.Context()) != Unavailable {
		t.Fatal("accepted untrusted certificate")
	}
}

func TestReaderConfigurationRejectsUnsafeOrigins(t *testing.T) {
	for _, origin := range []string{"http://localhost", "https://user:password@example.test", "https://example.test/path", "https://example.test?secret=x", "https://example.test?", "https://example.test/#fragment"} {
		if _, err := New(origin, "/does-not-exist", ""); err == nil || !strings.Contains(err.Error(), "HTTPS origin") {
			t.Errorf("%s: %v", origin, err)
		}
	}
}
