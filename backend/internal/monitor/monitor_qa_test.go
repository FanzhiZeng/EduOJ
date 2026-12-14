package monitor

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestMonitorNewDedupAndRedisRecoveryBacklogQA(t *testing.T) {
	// Verify New trims whitespace, drops empty items, deduplicates, and always includes local.
	m := New(nil, nil, "vm2", " vm3 , , vm2 , vm3 ")
	if strings.Join(m.Nodes, ",") != "vm3,vm2" {
		t.Fatalf("unexpected normalized nodes: %v", m.Nodes)
	}
	mOnlyLocal := New(nil, nil, "vm2", "   ")
	if strings.Join(mOnlyLocal.Nodes, ",") != "vm2" {
		t.Fatalf("expected local node fallback, got %v", mOnlyLocal.Nodes)
	}

	// Verify Redis recovery backlog save: multiple buffered samples (including an older slot
	// overwritten by a newer sample 24h later at the same modulo slot) persist atomically with TTL.
	dir := os.Getenv("EDUOJ_TEST_SOCKET_DIR")
	if dir == "" {
		t.Skip("requires disposable redis")
	}
	ctx := context.Background()
	cache := redis.NewClient(&redis.Options{Network: "unix", Addr: dir + "/redis.sock", DB: 12})
	t.Cleanup(func() { _ = cache.Close() })
	if err := cache.FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cache.FlushDB(context.Background()).Err() })

	mon := New(nil, cache, "vm2", "vm2,vm3")
	now := time.Now().Unix()
	backlog := []Sample{
		{At: now - 86400, OK: [4]bool{false, false, false, false}}, // 24h ago, same modulo slot as now -> overwritten
		{At: now - 120, OK: [4]bool{true, true, false, true}},      // 2m ago (Redis was down)
		{At: now - 60, OK: [4]bool{true, true, false, true}},       // 1m ago
		{At: now, OK: [4]bool{true, true, true, true}},             // recovered now
	}
	if err := mon.save(ctx, backlog); err != nil {
		t.Fatalf("save backlog failed: %v", err)
	}
	snap, err := mon.Read(ctx)
	if err != nil {
		t.Fatalf("Read failed: %v", err)
	}
	if len(snap.Nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(snap.Nodes))
	}
	vm2, vm3 := snap.Nodes[0], snap.Nodes[1]
	if vm2.Name != "vm2" || vm3.Name != "vm3" || vm3.Last != 0 {
		t.Fatalf("unexpected node metadata: %+v %+v", vm2, vm3)
	}
	if !strings.Contains(vm2.Cache, "001") || !strings.Contains(vm2.API, "111") {
		t.Fatalf("expected recovered cache sequence ...001 and api ...111, got cache=%s api=%s",
			vm2.Cache[len(vm2.Cache)-5:], vm2.API[len(vm2.API)-5:])
	}
	// Modulo wrap guarantees bounded hash cardinality (3 distinct minute slots, not 4).
	if n := cache.HLen(ctx, key("vm2")).Val(); n != 3 {
		t.Fatalf("expected 3 wrapped minute fields, got %d", n)
	}
	ttl := cache.TTL(ctx, key("vm2")).Val()
	if ttl < 47*time.Hour || ttl > 48*time.Hour {
		t.Fatalf("expected ~48h TTL, got %v", ttl)
	}
}
