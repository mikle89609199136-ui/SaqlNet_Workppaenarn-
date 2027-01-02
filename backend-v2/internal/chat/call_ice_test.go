package chat

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type iceTransport func(*http.Request) (*http.Response, error)

func (f iceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloudflareRelays(t *testing.T) {
	t.Setenv("TURN_KEY_ID", "test-id")
	t.Setenv("TURN_KEY_API_TOKEN", "test-secret")
	for _, tt := range []struct {
		name   string
		status int
		body   string
		want   int
	}{
		{"udp and tls", 200, `{"iceServers":[{"urls":["stun:stun.cloudflare.com:3478"]},{"username":"tmp","credential":"short","urls":["turn:turn.cloudflare.com:3478?transport=udp","turns:turn.cloudflare.com:443?transport=tcp","turn:other:3478"]}]}`, 1},
		{"created", 201, `{"iceServers":[{"urls":["stun:stun.cloudflare.com:3478"]},{"username":"tmp","credential":"short","urls":["turn:turn.cloudflare.com:3478?transport=udp","turns:turn.cloudflare.com:443?transport=tcp","turn:other:3478"]}]}`, 1},
		{"no credentials", 200, `{"iceServers":[{"urls":["turn:turn.cloudflare.com:3478?transport=udp"]}]}`, 0},
		{"bad json", 200, "{", 0},
		{"unavailable", 503, "{}", 0},
		{"redirect", 307, "", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: iceTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 || r.Method != "POST" || r.URL.String() != "https://rtc.live.cloudflare.com/v1/turn/keys/test-id/credentials/generate-ice-servers" || r.Header.Get("Authorization") != "Bearer test-secret" {
					t.Fatal("unexpected credential request")
				}
				if _, ok := r.Context().Deadline(); !ok {
					t.Fatal("missing deadline")
				}
				var payload struct{ TTL int }
				if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.TTL != 7200 {
					t.Fatal("invalid ttl")
				}
				return &http.Response{StatusCode: tt.status, Body: io.NopCloser(strings.NewReader(tt.body)), Header: http.Header{"Location": {"https://example.org/"}}}, nil
			})}
			got := cloudflareRelays(context.Background(), client)
			if len(got) != tt.want || calls != 1 {
				t.Fatalf("relays=%d requests=%d", len(got), calls)
			}
			if tt.want > 0 {
				b, _ := json.Marshal(got)
				if string(b) != `[{"urls":["turn:turn.cloudflare.com:3478?transport=udp","turns:turn.cloudflare.com:443?transport=tcp"],"username":"tmp","credential":"short"}]` {
					t.Error("wrong relay credentials or urls")
				}
			}
		})
	}
}

func TestIceServersFallback(t *testing.T) {
	t.Setenv("TURN_KEY_ID", "partial")
	t.Setenv("TURN_KEY_API_TOKEN", "")
	t.Setenv("METERED_DOMAIN", "")
	t.Setenv("TURN_URL", "turns:relay.example.org:443")
	w := httptest.NewRecorder()
	new(Handler).IceServers(w, httptest.NewRequest("GET", "/api/v2/calls/ice-servers", nil))
	var body struct {
		HasTurn bool
		Servers []IceServer
	}
	if json.Unmarshal(w.Body.Bytes(), &body) != nil || !body.HasTurn || len(body.Servers) < 2 {
		t.Fatal("missing fallback servers")
	}
	if !hasRelayURL([]any{"stun:a", "turns:b"}) || !hasRelayURL([]string{"turn:c"}) || hasRelayURL([]any{"stun:d"}) {
		t.Error("wrong relay detection")
	}
}

func TestRelayCache(t *testing.T) {
	for _, success := range []bool{false, true} {
		var cache relayCache
		calls := 0
		load := func() []IceServer {
			calls++
			if !success {
				return nil
			}
			return []IceServer{{Username: "temporary"}}
		}
		ctx := context.Background()
		for _, id := range []string{"a", "a", "b"} {
			if (len(cache.get(ctx, id, time.Minute, load)) > 0) != success {
				t.Fatal("unexpected result")
			}
		}
		if calls != 2 {
			t.Fatalf("expected one request per user, got %d", calls)
		}
		if !success && time.Until(cache.entries["a"].until) > 15*time.Second {
			t.Fatal("failure cached for too long")
		}
		cache.entries["a"] = relayEntry{}
		cache.get(ctx, "a", time.Minute, load)
		if calls != 3 {
			t.Fatal("expired entry reused")
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		cache.get(cancelled, "c", time.Minute, load)
		if _, ok := cache.entries["c"]; ok {
			t.Fatal("cancelled request cached")
		}
	}
}
