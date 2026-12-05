package pengutunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var healthClient = &http.Client{
	Timeout: 750 * time.Millisecond,
	Transport: &http.Transport{
		DialContext:       (&net.Dialer{Timeout: 500 * time.Millisecond}).DialContext,
		DisableKeepAlives: true,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Health is the connection state published by the local PenguTunnel process.
type Health struct {
	Alive     *bool  `json:"alive"`
	Peers     int    `json:"peers"`
	Transport string `json:"transport"`
}

func (h Health) Connected() bool { return h.Alive != nil && *h.Alive && h.Peers > 0 }

// ReadHealth uses the same loopback endpoint as the publisher's Status menu.
// The configured forwarding and tunnel ports are never probed here.
func ReadHealth(ctx context.Context, port uint16, mode string) (Health, error) {
	carrier, ok := Find(mode)
	if port == 0 || !ok {
		return Health{}, errors.New("PenguTunnel health endpoint is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(int(port))+"/health", nil)
	if err != nil {
		return Health{}, err
	}
	res, err := healthClient.Do(req)
	if err != nil {
		return Health{}, err
	}
	defer res.Body.Close()
	// The publisher returns 503 with a valid health body while the
	// carrier has no peer. That is an observed disconnect.
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusServiceUnavailable {
		return Health{}, fmt.Errorf("PenguTunnel health endpoint returned HTTP %d", res.StatusCode)
	}
	const limit = 8192
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return Health{}, err
	}
	var health Health
	if len(data) > limit || json.Unmarshal(data, &health) != nil || health.Alive == nil || health.Peers < 0 ||
		(!strings.EqualFold(health.Transport, carrier.Carrier) && !strings.EqualFold(health.Transport, carrier.ID)) {
		return Health{}, errors.New("invalid PenguTunnel health response")
	}
	if res.StatusCode == http.StatusServiceUnavailable && *health.Alive {
		return Health{}, errors.New("inconsistent PenguTunnel health response")
	}
	return health, nil
}
