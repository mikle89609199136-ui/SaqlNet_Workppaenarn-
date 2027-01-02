package chat

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"craneapp/backend-v2/internal/platform/config"
)

func hasRelayURL(urls any) bool {
	switch v := urls.(type) {
	case string:
		return strings.HasPrefix(v, "turn:") || strings.HasPrefix(v, "turns:")
	case []any:
		for _, u := range v {
			if hasRelayURL(u) {
				return true
			}
		}
	case []string:
		for _, u := range v {
			if hasRelayURL(u) {
				return true
			}
		}
	}
	return false
}

var cloudflareRelayURL = regexp.MustCompile(`^turns?:turn\.cloudflare\.com:(3478|443|5349|80)\?transport=(tcp|udp)$`)

// Долгосрочный ключ используется только для запроса временных данных.
// При отказе провайдера остаются обычные STUN и резервный TURN.
func cloudflareRelays(ctx context.Context, client *http.Client) []IceServer {
	id, token := config.Value("TURN_KEY_ID", ""), config.Value("TURN_KEY_API_TOKEN", "")
	if id == "" || token == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	endpoint := "https://rtc.live.cloudflare.com/v1/turn/keys/" + url.PathEscape(id) + "/credentials/generate-ice-servers"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(`{"ttl":7200}`))
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != context.Canceled {
			slog.Warn("Cloudflare TURN request failed")
		}
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		slog.Warn("Cloudflare TURN request failed", "status", resp.StatusCode)
		return nil
	}
	var result struct {
		Servers []struct {
			URLs       []string `json:"urls"`
			Username   string   `json:"username"`
			Credential string   `json:"credential"`
		} `json:"iceServers"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result) != nil {
		return nil
	}
	var relays []IceServer
	for _, s := range result.Servers {
		if s.Username == "" || s.Credential == "" {
			continue
		}
		var urls []string
		for _, u := range s.URLs {
			if cloudflareRelayURL.MatchString(u) {
				urls = append(urls, u)
			}
		}
		if len(urls) > 0 {
			relays = append(relays, IceServer{URLs: urls, Username: s.Username, Credential: s.Credential})
		}
	}
	return relays
}

// Разные пользователи не получают общие учётные данные.
// Блокировку держим только при обращении к карте, не во время запроса к провайдеру.
type relayCache struct {
	mu      sync.Mutex
	entries map[string]relayEntry
}

type relayEntry struct {
	servers []IceServer
	until   time.Time
}

func (c *relayCache) get(ctx context.Context, userID string, ttl time.Duration, load func() []IceServer) []IceServer {
	if userID == "" {
		return load()
	}
	c.mu.Lock()
	entry, ok := c.entries[userID]
	c.mu.Unlock()
	if ok && time.Now().Before(entry.until) {
		return entry.servers
	}
	servers := load()
	if ctx.Err() != nil {
		return servers
	}
	if len(servers) == 0 {
		ttl = 15 * time.Second
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]relayEntry)
	}
	if len(c.entries) >= 1024 {
		for key := range c.entries {
			delete(c.entries, key)
			break
		}
	}
	c.entries[userID] = relayEntry{servers: servers, until: time.Now().Add(ttl)}
	return servers
}
