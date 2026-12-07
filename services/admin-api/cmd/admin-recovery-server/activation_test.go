package main

import (
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestActivationIsInitialOnlyAndRetryable(t *testing.T) {
	token := randomToken()
	want := sha256.Sum256([]byte(token))
	held := false
	normal := true
	s := &testStore{}
	h := &handler{store: s, readNormal: func() (io.Closer, error) {
		if !normal {
			return nil, errors.New("locked")
		}
		held = true
		return closeFunc(func() error { held = false; return nil }), nil
	}, current: func() (string, error) {
		if !held {
			t.Fatal("host checked outside transition lock")
		}
		if !normal {
			return "", errors.New("changed")
		}
		return "", nil
	}}
	request := func() *http.Request {
		r := httptest.NewRequest("POST", origin+"/enrollment/activate", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", origin)
		r.Header.Set("Authorization", "Bearer "+token)
		return r
	}
	for _, tc := range []struct {
		name   string
		change func(*http.Request)
		status int
	}{
		{"missing origin", func(r *http.Request) { r.Header.Del("Origin") }, 403},
		{"foreign origin", func(r *http.Request) { r.Header.Set("Origin", "https://other.localhost") }, 403},
		{"duplicate origin", func(r *http.Request) { r.Header.Add("Origin", origin) }, 403},
		{"duplicate bearer", func(r *http.Request) { r.Header.Add("Authorization", "Bearer "+token) }, 403},
		{"missing bearer", func(r *http.Request) { r.Header.Del("Authorization") }, 403},
		{"body", func(r *http.Request) { r.ContentLength = 1 }, 400},
		{"chunked", func(r *http.Request) { r.TransferEncoding = []string{"chunked"} }, 400},
		{"wrong method", func(r *http.Request) { r.Method = "GET" }, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := request()
			tc.change(r)
			if w := call(h, r); w.Code != tc.status || held {
				t.Fatalf("status %d guard %v", w.Code, held)
			}
		})
	}
	recovery := &handler{store: s, current: func() (string, error) { return "case", nil }}
	if w := call(recovery, request()); w.Code != 404 {
		t.Fatal("recovery accepted enrollment activation")
	}
	normal = false
	if w := call(h, request()); w.Code != 503 {
		t.Fatal("locked host permitted activation")
	}
	normal = true
	attempts := 0
	s.activate = func(digest [32]byte) (bool, error) {
		if !held || digest != want {
			t.Fatal("unverified activation")
		}
		attempts++
		switch attempts {
		case 1:
			return false, nil
		case 2:
			return false, errors.New("database outcome unknown")
		case 3:
			normal = false
		}
		return true, nil
	}
	// No live enrollment session is required for receipt-based retries.
	for _, status := range []int{403, 503, 503, 204, 204} {
		normal = true
		w := call(h, request())
		if w.Code != status || held || w.Header().Get("Set-Cookie") != "" || status == 204 && w.Body.Len() != 0 {
			t.Fatalf("unexpected activation response %d, guard %v", w.Code, held)
		}
	}
}
