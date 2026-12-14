// Package monitor records one observation per minute per application node.
// Missing observations (including collector downtime) have no success value.
package monitor

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const minutes = 24 * 60
const components = 4

type Sample struct {
	At int64
	OK [components]bool
}
type Node struct {
	Name     string `json:"name"`
	Last     int64  `json:"last"`
	API      string `json:"api"`
	Database string `json:"database"`
	Cache    string `json:"cache"`
	Sandbox  string `json:"sandbox"`
}
type Snapshot struct {
	At    int64  `json:"at"`
	Nodes []Node `json:"nodes"`
}
type Monitor struct {
	DB    *sql.DB
	Cache *redis.Client
	Local string
	Nodes []string
}

func New(db *sql.DB, cache *redis.Client, local, list string) *Monitor {
	m := &Monitor{DB: db, Cache: cache, Local: local}
	seen := map[string]bool{}
	for _, name := range strings.Split(list+","+local, ",") {
		name = strings.TrimSpace(name)
		if name != "" && !seen[name] {
			seen[name] = true
			m.Nodes = append(m.Nodes, name)
		}
	}
	return m
}

var client = http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (m *Monitor) probe(ctx context.Context) Sample {
	var s Sample
	dbCtx, cancel := context.WithTimeout(ctx, time.Second)
	s.OK[1] = m.DB.PingContext(dbCtx) == nil
	cancel()
	cacheCtx, cancelCache := context.WithTimeout(ctx, time.Second)
	s.OK[2] = m.Cache.Ping(cacheCtx).Err() == nil
	cancelCache()
	dialer := net.Dialer{Timeout: time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", "127.0.0.1:5050")
	if err == nil {
		s.OK[3] = true
		conn.Close()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1/healthz", nil)
	if err == nil {
		resp, err := client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			var result struct {
				Data struct{ Node, Service string }
				Code *int
			}
			s.OK[0] = resp.StatusCode == 200 && json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result) == nil &&
				result.Code != nil && *result.Code == 0 && result.Data.Service == "eduoj-api" && result.Data.Node == m.Local
		}
	}
	s.At = time.Now().Unix()
	return s
}

func key(node string) string { return "eduoj:status:v1:" + node }

// Minute slots wrap after 24 hours. Expire retired nodes independently.
// Preserve a bounded backlog if Redis itself is temporarily unavailable.
func (m *Monitor) save(ctx context.Context, pending []Sample) error {
	fields := make(map[string]any, len(pending))
	for _, s := range pending {
		raw, err := json.Marshal(s)
		if err != nil {
			return err
		}
		fields[strconv.FormatInt(s.At/60%minutes, 10)] = string(raw)
	}
	_, err := m.Cache.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.HSet(ctx, key(m.Local), fields)
		p.Expire(ctx, key(m.Local), 48*time.Hour)
		return nil
	})
	return err
}

func (m *Monitor) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	var pending []Sample
	for {
		probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		pending = append(pending, m.probe(probeCtx))
		cancel()
		if len(pending) > minutes {
			pending = pending[len(pending)-minutes:]
		}
		saveCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		if m.save(saveCtx, pending) == nil {
			pending = nil
		}
		stop()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func timeline(node string, values []string, now int64) Node {
	n := Node{Name: node}
	var series [components][]byte
	for i := range series {
		series[i] = []byte(strings.Repeat("-", minutes))
	}
	for _, v := range values {
		var s Sample
		if json.Unmarshal([]byte(v), &s) != nil || s.At <= 0 || s.At > now+5 {
			continue
		}
		// A clock up to five seconds ahead may have crossed into the next
		// minute. Merge it into the latest slot, keeping the newer sample
		// regardless of the order of Redis HVALS.
		index := minutes - 1 - (now/60 - min(s.At, now)/60)
		if index < 0 || (index == minutes-1 && s.At < n.Last) {
			continue
		}
		if s.At > n.Last {
			n.Last = s.At
		}
		for i, ok := range s.OK {
			if ok {
				series[i][index] = '1'
			} else {
				series[i][index] = '0'
			}
		}
	}
	n.API = string(series[0])
	n.Database = string(series[1])
	n.Cache = string(series[2])
	n.Sandbox = string(series[3])
	return n
}

func (m *Monitor) Read(ctx context.Context) (Snapshot, error) {
	var snapshot Snapshot
	pipe := m.Cache.Pipeline()
	results := make([]*redis.StringSliceCmd, len(m.Nodes))
	for i, node := range m.Nodes {
		results[i] = pipe.HVals(ctx, key(node))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return snapshot, fmt.Errorf("read status: %w", err)
	}
	snapshot.At = time.Now().Unix()
	for i, node := range m.Nodes {
		snapshot.Nodes = append(snapshot.Nodes, timeline(node, results[i].Val(), snapshot.At))
	}
	return snapshot, nil
}
