// SPDX-License-Identifier: Apache-2.0

// Package api calls the Krishiv platform's public API.
package api

//go:generate go run -C ../.. ./gen

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client calls the API of one installation with one token.
type Client struct {
	base, token string
	http        *http.Client
	// WaitLimit is the longest Wait watches one operation.
	WaitLimit time.Duration
	// retryStep is the pause, times the attempt, before a POST that still runs is asked
	// again, and retryFor the longest it is asked for.
	retryStep, retryFor time.Duration
}

// New returns a client for the installation at base.
func New(base, token string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("the endpoint %q is not an http or https URL", base)
	}
	return &Client{
		base:      strings.TrimRight(base, "/"),
		token:     token,
		WaitLimit: 30 * time.Minute,
		retryStep: time.Second,
		retryFor:  2 * time.Minute,
		// Following a redirect would send the token to wherever it points.
		http: &http.Client{
			Timeout:       90 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Error is an answer with an error status.
type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("the API answered %d %s: %s", e.Status, e.Code, e.Message)
}

// NotFound reports whether err says the object does not exist.
func NotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// Fill puts values into the `{name}` segments of a path, in order.
func Fill(path string, values ...string) (string, error) {
	segments := strings.Split(path, "/")
	for i, s := range segments {
		if !strings.HasPrefix(s, "{") {
			continue
		}
		if len(values) == 0 || values[0] == "" || values[0] == "." || values[0] == ".." {
			return "", fmt.Errorf("no value for %s in %s", s, path)
		}
		segments[i], values = url.PathEscape(values[0]), values[1:]
	}
	return strings.Join(segments, "/"), nil
}

// Do calls one operation and reads the answer into out, which may be nil. It returns
// the answer's ETag, for the If-Match of a later change. A POST carries an
// Idempotency-Key, the same one on each of its attempts. A GET or POST whose answer is
// lost is sent again; a PATCH or DELETE is not, as its If-Match may no longer hold.
func (c *Client) Do(ctx context.Context, method, path, ifMatch string, in, out any) (string, error) {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return "", err
		}
	}
	key := rand.Text()
	// Lost answers, 429s and running attempts are counted apart, so that none uses up
	// another's tries or lengthens its pauses.
	lost, limited, running := 0, 0, 0
	var runningSince time.Time
	for {
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if method == http.MethodPost {
			req.Header.Set("Idempotency-Key", key)
		}
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		res, err := c.http.Do(req)
		var data []byte
		if err == nil {
			data, err = io.ReadAll(res.Body)
			res.Body.Close()
		}
		if err != nil {
			again := method == http.MethodGet || method == http.MethodPost
			lost++
			if !again || lost >= 3 || ctx.Err() != nil {
				return "", err
			}
			if err := sleep(ctx, time.Duration(lost)*time.Second); err != nil {
				return "", err
			}
			continue
		}
		// 429 says the request was not run, so it is safe to send again.
		if res.StatusCode == http.StatusTooManyRequests && limited < 4 {
			limited++
			seconds, err := strconv.Atoi(res.Header.Get("Retry-After"))
			if err != nil {
				seconds = limited
			}
			if err := sleep(ctx, time.Duration(min(seconds, 60))*time.Second); err != nil {
				return "", err
			}
			continue
		}
		if res.StatusCode >= 300 {
			var wrapped struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			_ = json.Unmarshal(data, &wrapped) // a proxy's page leaves both empty
			// The first attempt of this POST still runs. A name conflict is also a 409, so
			// only the answer that names the key is waited out.
			if res.StatusCode == http.StatusConflict && method == http.MethodPost &&
				strings.Contains(wrapped.Error.Message, "Idempotency-Key") {
				if runningSince.IsZero() {
					runningSince = time.Now()
				}
				if time.Since(runningSince) < c.retryFor {
					running++
					if err := sleep(ctx, min(c.retryStep*time.Duration(running), 10*time.Second)); err != nil {
						return "", err
					}
					continue
				}
			}
			return "", &Error{res.StatusCode, wrapped.Error.Code, wrapped.Error.Message}
		}
		if out != nil {
			if err := json.Unmarshal(data, out); err != nil {
				return "", fmt.Errorf("reading the answer of %s %s: %w", method, path, err)
			}
		}
		return res.Header.Get("ETag"), nil
	}
}

// Wait waits for an operation of the organization to end, for WaitLimit at most.
func (c *Client) Wait(ctx context.Context, op Operation) error {
	ctx, cancel := context.WithTimeout(ctx, c.WaitLimit)
	defer cancel()
	for {
		switch op.State {
		case "succeeded":
			return nil
		case "failed", "cancelled":
			var why struct{ Code, Message string }
			_ = json.Unmarshal(op.Error, &why) // absent, or of another shape, leaves both empty
			if why.Code == "" && why.Message == "" {
				return fmt.Errorf("operation %s %s", op.ID, op.State)
			}
			return fmt.Errorf("operation %s %s: %s: %s", op.ID, op.State, why.Code, why.Message)
		}
		path, err := Fill(PathOperationsItem, op.ID)
		if err != nil {
			return err
		}
		asked := time.Now()
		// The server holds the answer until the operation ends or the seconds pass.
		if _, err := c.Do(ctx, http.MethodGet, path+"?wait_seconds=30", "", nil, &op); err != nil {
			return fmt.Errorf("waiting for operation %s, last seen %s: %w", op.ID, op.State, err)
		}
		// A server that answers at once must not be asked in a tight loop.
		ended := op.State == "succeeded" || op.State == "failed" || op.State == "cancelled"
		if !ended && time.Since(asked) < time.Second {
			if err := sleep(ctx, time.Second); err != nil {
				return fmt.Errorf("waiting for operation %s, last seen %s: %w", op.ID, op.State, err)
			}
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
