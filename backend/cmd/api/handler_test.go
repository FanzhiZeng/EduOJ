package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewHandler_HealthCheckStates(t *testing.T) {
	t.Run("returns 200 ok when dependency check passes", func(t *testing.T) {
		h := newHandler("vm2", func(ctx context.Context) error {
			deadline, ok := ctx.Deadline()
			if !ok {
				t.Error("expected check context to carry a deadline")
			} else if remaining := time.Until(deadline); remaining <= 0 || remaining > time.Second {
				t.Errorf("unexpected check deadline remaining: %v", remaining)
			}
			return nil
		})

		req := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q, want %q", got, "no-store")
		}
		var payload struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    struct {
				Service string `json:"service"`
				Node    string `json:"node"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if payload.Code != 0 || payload.Message != "ok" || payload.Data.Service != "eduoj-api" || payload.Data.Node != "vm2" {
			t.Errorf("unexpected payload: %+v", payload)
		}
	})

	t.Run("returns 503 with no-store when dependency check fails", func(t *testing.T) {
		h := newHandler("vm3", func(ctx context.Context) error {
			return errors.New("Redis unavailable")
		})

		req := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q, want %q", got, "no-store")
		}
		var payload struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    struct {
				Service string `json:"service"`
				Node    string `json:"node"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if payload.Code != 1 || payload.Message != "Redis unavailable" || payload.Data.Service != "eduoj-api" || payload.Data.Node != "vm3" {
			t.Errorf("unexpected payload: %+v", payload)
		}
	})
}
