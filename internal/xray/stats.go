package xray

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type Traffic struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type StatsReader struct {
	BinaryPath string
	Server     string
	Timeout    time.Duration
}

type Counter struct {
	Traffic
	UpSeen, DownSeen bool
}

type TrafficSnapshot struct {
	Generation string
	Counters   map[string]Counter
}

func (r *StatsReader) Read(ctx context.Context) (TrafficSnapshot, error) {
	if strings.TrimSpace(r.BinaryPath) == "" {
		return TrafficSnapshot{}, fmt.Errorf("Xray binary path is empty")
	}
	server := strings.TrimSpace(r.Server)
	if server == "" {
		server = "127.0.0.1:10085"
	}
	generation, err := statsGeneration(server)
	if err != nil {
		return TrafficSnapshot{}, err
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, r.BinaryPath, "api", "statsquery", "--server="+server, "--pattern=inbound>>>", "--reset=false").CombinedOutput()
	if ctx.Err() != nil {
		return TrafficSnapshot{}, ctx.Err()
	}
	if err != nil {
		return TrafficSnapshot{}, fmt.Errorf("query Xray stats: %w: %s", err, strings.TrimSpace(string(out)))
	}
	after, err := statsGeneration(server)
	if err != nil {
		return TrafficSnapshot{}, fmt.Errorf("Xray statistics listener changed during sampling: %v", err)
	}
	if after != generation {
		return TrafficSnapshot{}, fmt.Errorf("Xray restarted during traffic sampling")
	}
	counters, err := parseInboundCounters(out)
	if err != nil {
		return TrafficSnapshot{}, err
	}
	return TrafficSnapshot{Generation: generation, Counters: counters}, nil
}

func parseInboundCounters(data []byte) (map[string]Counter, error) {
	var reply struct {
		Stat []struct {
			Name  string          `json:"name"`
			Value json.RawMessage `json:"value"`
		} `json:"stat"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return nil, fmt.Errorf("decode Xray stats: %w", err)
	}
	out := map[string]Counter{}
	for _, item := range reply.Stat {
		parts := strings.Split(item.Name, ">>>")
		if len(parts) != 4 || parts[0] != "inbound" || parts[2] != "traffic" {
			continue
		}
		if parts[3] != "uplink" && parts[3] != "downlink" {
			continue
		}
		value, err := parseStatValue(item.Value)
		if err != nil || value < 0 {
			return nil, fmt.Errorf("invalid Xray counter %q: %q", item.Name, item.Value)
		}
		t := out[parts[1]]
		if parts[3] == "uplink" {
			t.Up, t.UpSeen = value, true
		} else {
			t.Down, t.DownSeen = value, true
		}
		out[parts[1]] = t
	}
	return out, nil
}
func parseStatValue(raw json.RawMessage) (int64, error) {
	// Xray's protobuf JSON response omits value for zero counters.
	// A missing value must not invalidate the entire sample.
	if len(raw) == 0 || string(raw) == "null" {
		return 0, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if s == "" {
			return 0, nil
		}
		return strconv.ParseInt(s, 10, 64)
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, err
	}
	return n, nil
}
