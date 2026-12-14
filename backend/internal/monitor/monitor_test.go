package monitor

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestTimelineGapsFailuresAndStaleSlots(t *testing.T) {
	now := int64(2000000000)
	sample := func(at int64) string {
		raw, _ := json.Marshal(Sample{At: at, OK: [4]bool{true, false, true, false}})
		return string(raw)
	}
	n := timeline("vm2", []string{sample(now - 3*60), sample(now - 86400), sample(now), sample(now + 120), "bad"}, now)
	if n.Last != now || len(n.API) != minutes || !strings.HasSuffix(n.API, "1--1") || !strings.HasSuffix(n.Database, "0--0") || n.Cache != n.API || n.Sandbox != n.Database || strings.Count(n.API, "1") != 2 {
		t.Fatal("bad time buckets")
	}
	if timeline("vm3", nil, now).Last != 0 {
		t.Fatal("no observation")
	}
}

func TestMinuteStorage(t *testing.T) {
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("requires disposable redis")
	}
	ctx := context.Background()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 13})
	defer cache.Close()
	m := New(nil, cache, "vm2", "vm2,vm3,vm2")
	now := time.Now().Unix()
	if err := m.save(ctx, []Sample{{At: now - 86400}, {At: now - 60}, {At: now, OK: [4]bool{true, true, true, true}}}); err != nil {
		t.Fatal(err)
	}
	s, err := m.Read(ctx)
	if err != nil || len(s.Nodes) != 2 || s.Nodes[1].Last != 0 || s.Nodes[0].Last != now || !strings.Contains(s.Nodes[0].API, "01") {
		t.Fatalf("unexpected snapshot: %v", err)
	}
	if cache.HLen(ctx, key("vm2")).Val() != 2 || cache.TTL(ctx, key("vm2")).Val() <= 0 {
		t.Fatal("unbounded history")
	}
}

func TestTimelineToleratesMinuteBoundarySkew(t *testing.T) {
	const now int64 = 1700000039
	encode := func(at int64, ok bool) string {
		raw, _ := json.Marshal(Sample{At: at, OK: [4]bool{ok, ok, ok, ok}})
		return string(raw)
	}
	for _, offset := range []int64{1, 5} {
		newer, older := encode(now+offset, false), encode(now-40, true)
		for _, values := range [][]string{{newer, older}, {older, newer}} {
			n := timeline("vm2", values, now)
			if n.Last != now+offset || n.API[minutes-1] != '0' || strings.Count(n.API, "-") != minutes-1 {
				t.Fatal("latest tolerated observation lost")
			}
		}
	}
	if timeline("vm2", []string{encode(now+6, true)}, now).Last != 0 {
		t.Fatal("excessive skew accepted")
	}
}
