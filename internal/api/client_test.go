// SPDX-License-Identifier: Apache-2.0

package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KrishivAI/terraform-provider-krishiv/internal/api"
)

func client(t *testing.T, handler http.HandlerFunc) *api.Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := api.New(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPostIsSentAgainAfter429(t *testing.T) {
	var keys []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if len(keys) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	if _, err := c.Do(context.Background(), http.MethodPost, "/x", "", api.Named{Name: "a"}, nil); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
		t.Fatalf("want one key on two attempts, got %q", keys)
	}
}

func TestPostWaitsForItsFirstAttempt(t *testing.T) {
	var keys []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if len(keys) <= 12 {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"A request with this Idempotency-Key is still running."}}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	api.NoRetryPause(c)
	if _, err := c.Do(context.Background(), http.MethodPost, "/x", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 13 || keys[0] != keys[12] {
		t.Fatalf("want one key on 13 attempts, got %q", keys)
	}
}

func TestPostStopsWaitingForItsFirstAttempt(t *testing.T) {
	var keys []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"A request with this Idempotency-Key is still running."}}`))
	})
	api.NoRetryPause(c)
	api.RetryFor(c, 50*time.Millisecond)
	_, err := c.Do(context.Background(), http.MethodPost, "/x", "", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("want the 409, got %v", err)
	}
	// Time is the bound, not a count of attempts.
	if len(keys) <= 10 || keys[0] != keys[len(keys)-1] {
		t.Fatalf("want one key on more than 10 attempts, got %d", len(keys))
	}
}

func TestPostDoesNotRepeatAnotherConflict(t *testing.T) {
	attempts := 0
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"The name is taken."}}`))
	})
	if _, err := c.Do(context.Background(), http.MethodPost, "/x", "", nil, nil); err == nil || attempts != 1 {
		t.Fatalf("want an error after 1 attempt, got %v after %d", err, attempts)
	}
}

func TestPostGivesUpAfterFiveAttempts(t *testing.T) {
	attempts := 0
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		attempts++
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err := c.Do(context.Background(), http.MethodPost, "/x", "", nil, nil)
	if err == nil || attempts != 5 {
		t.Fatalf("want an error after 5 attempts, got %v after %d", err, attempts)
	}
}

func TestWaitReportsAFailedOperation(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"op_1","state":"failed"}`))
	})
	err := c.Wait(context.Background(), api.Operation{ID: "op_1", State: "running"})
	if err == nil || !strings.Contains(err.Error(), "op_1 failed") {
		t.Fatalf("want the failed operation, got %v", err)
	}
}

func TestPostWithALostAnswerIsSentAgain(t *testing.T) {
	var keys []string
	c := client(t, func(w http.ResponseWriter, r *http.Request) {
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		if len(keys) == 1 {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusCreated)
	})
	if _, err := c.Do(context.Background(), http.MethodPost, "/x", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0] != keys[1] {
		t.Fatalf("want one key on two attempts, got %q", keys)
	}
}

func TestPatchWithALostAnswerIsNotSentAgain(t *testing.T) {
	attempts := 0
	c := client(t, func(http.ResponseWriter, *http.Request) {
		attempts++
		panic(http.ErrAbortHandler)
	})
	if _, err := c.Do(context.Background(), http.MethodPatch, "/x", `"1"`, nil, nil); err == nil || attempts != 1 {
		t.Fatalf("want an error after 1 attempt, got %v after %d", err, attempts)
	}
}

func TestWaitGivesTheReasonOfAFailure(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"op_1","state":"failed","error":{"code":"quota","message":"no room"}}`))
	})
	err := c.Wait(context.Background(), api.Operation{ID: "op_1", State: "running"})
	if err == nil || !strings.Contains(err.Error(), "quota: no room") {
		t.Fatalf("want the reason, got %v", err)
	}
}

func TestWaitStopsAtItsLimit(t *testing.T) {
	c := client(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"id":"op_1","state":"running"}`))
	})
	c.WaitLimit = 50 * time.Millisecond
	err := c.Wait(context.Background(), api.Operation{ID: "op_1", State: "running"})
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "op_1, last seen running") {
		t.Fatalf("want the deadline, got %v", err)
	}
}
