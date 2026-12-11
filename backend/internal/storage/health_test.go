package storage

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestOpenHealth_LocalDevModeWhenUnset(t *testing.T) {
	t.Setenv("EDUOJ_DATABASE_URL", "")
	t.Setenv("EDUOJ_REDIS_ADDR", "")
	t.Setenv("EDUOJ_REDIS_PASSWORD", "")

	h, err := OpenHealth()
	if err != nil {
		t.Fatalf("OpenHealth() unexpected error: %v", err)
	}
	if h != nil {
		t.Fatalf("OpenHealth() = %v, want nil in local dev mode", h)
	}
	if err := h.Check(context.Background()); err != nil {
		t.Fatalf("nil Health.Check() = %v, want nil", err)
	}
	// Must not panic on nil receiver.
	h.Close()
}

func TestOpenHealth_PartialConfigFailsClosed(t *testing.T) {
	const secret = "super-secret-token-value-123456"
	cases := []struct {
		name     string
		dsn      string
		addr     string
		password string
	}{
		{name: "dsn only", dsn: "postgres://eduoj:" + secret + "@127.0.0.1:5432/eduoj"},
		{name: "redis addr only", addr: "127.0.0.1:6379"},
		{name: "dsn and redis addr without password", dsn: "postgres://eduoj:" + secret + "@127.0.0.1:5432/eduoj", addr: "127.0.0.1:6379"},
		{name: "dsn and password without redis addr", dsn: "postgres://eduoj:" + secret + "@127.0.0.1:5432/eduoj", password: secret},
		{name: "redis addr and password without dsn", addr: "127.0.0.1:6379", password: secret},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("EDUOJ_DATABASE_URL", tc.dsn)
			t.Setenv("EDUOJ_REDIS_ADDR", tc.addr)
			t.Setenv("EDUOJ_REDIS_PASSWORD", tc.password)

			h, err := OpenHealth()
			if err == nil {
				if h != nil {
					h.Close()
				}
				t.Fatalf("OpenHealth() succeeded, want error for partial config")
			}
			if h != nil {
				h.Close()
				t.Errorf("OpenHealth() returned non-nil Health on error")
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error message leaked secret credential: %q", err.Error())
			}
		})
	}
}

func closedLocalAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("allocate port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func TestHealthCheck_SanitizesDatabaseError(t *testing.T) {
	const secret = "pg-secret-password-xyz"
	pgAddr := closedLocalAddr(t)
	redisAddr := closedLocalAddr(t)

	t.Setenv("EDUOJ_DATABASE_URL", "postgres://eduoj:"+secret+"@"+pgAddr+"/eduoj?sslmode=disable")
	t.Setenv("EDUOJ_REDIS_ADDR", redisAddr)
	t.Setenv("EDUOJ_REDIS_PASSWORD", "redis-secret-xyz")

	h, err := OpenHealth()
	if err != nil {
		t.Fatalf("OpenHealth() unexpected error: %v", err)
	}
	defer h.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	err = h.Check(ctx)
	if err == nil {
		t.Fatalf("Check() succeeded against closed port, want error")
	}
	if err.Error() != "PostgreSQL unavailable" {
		t.Errorf("Check() error = %q, want %q", err.Error(), "PostgreSQL unavailable")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("Check() error leaked database password: %q", err.Error())
	}
}
