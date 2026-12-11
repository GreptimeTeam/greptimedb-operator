// Copyright 2026 Greptime Team
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package common

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testProcedureID = "proc-1"

func TestMain(m *testing.M) {
	// The production retry delay is 1s; tests exercise up to 30 retry attempts
	// and would otherwise take ~30s per test. Zero the delay for tests.
	metaHTTPRetryDelay = 0
	os.Exit(m.Run())
}

func TestSubmitDatanodeDrain(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != datanodeDrainEndpoint {
				t.Fatalf("unexpected path: %s", r.URL.Path)
			}
			var req drainDatanodeRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatalf("failed to decode request: %v", err)
			}
			if req.NodeID != 7 {
				t.Fatalf("node_id = %d, want 7", req.NodeID)
			}
			_ = json.NewEncoder(w).Encode(drainDatanodeResponse{ProcedureID: testProcedureID})
		}))
		defer srv.Close()

		id, err := SubmitDatanodeDrain(context.Background(), srv.URL, 7, nil)
		if err != nil {
			t.Fatalf("SubmitDatanodeDrain() error: %v", err)
		}
		if id != testProcedureID {
			t.Fatalf("SubmitDatanodeDrain() = %q, want %q", id, testProcedureID)
		}
	})

	t.Run("unsupported", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		}))
		defer srv.Close()

		_, err := SubmitDatanodeDrain(context.Background(), srv.URL, 7, nil)
		if !errors.Is(err, ErrDatanodeDrainUnsupported) {
			t.Fatalf("SubmitDatanodeDrain() error = %v, want ErrDatanodeDrainUnsupported", err)
		}
	})

	t.Run("already running", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(greptimeDBErrCodeHeader, greptimeDBErrCodeIllegalState)
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(metasrvErrorBody{Code: 1006, Error: "drain is running"})
		}))
		defer srv.Close()

		_, err := SubmitDatanodeDrain(context.Background(), srv.URL, 7, nil)
		if !errors.Is(err, ErrDatanodeDrainRunning) {
			t.Fatalf("SubmitDatanodeDrain() error = %v, want ErrDatanodeDrainRunning", err)
		}
	})
}

func TestProcedureStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("procedure_id") != testProcedureID {
			t.Fatalf("unexpected procedure_id: %s", r.URL.Query().Get("procedure_id"))
		}
		_ = json.NewEncoder(w).Encode(procedureStatusResponse{ProcedureID: testProcedureID, Status: ProcedureStateDone})
	}))
	defer srv.Close()

	status, procErr, err := ProcedureStatus(context.Background(), srv.URL, testProcedureID)
	if err != nil {
		t.Fatalf("ProcedureStatus() error: %v", err)
	}
	if status != ProcedureStateDone {
		t.Fatalf("ProcedureStatus() = %q, want %q", status, ProcedureStateDone)
	}
	if procErr != "" {
		t.Fatalf("ProcedureStatus() error = %q, want empty", procErr)
	}
}

func TestProcedureStatusNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(metasrvErrorBody{Code: greptimeDBErrCodeInvalidArguments, Error: "Procedure not found: " + testProcedureID})
	}))
	defer srv.Close()

	_, _, err := ProcedureStatus(context.Background(), srv.URL, testProcedureID)
	if !errors.Is(err, ErrDatanodeDrainProcedureNotFound) {
		t.Fatalf("ProcedureStatus() error = %v, want ErrDatanodeDrainProcedureNotFound", err)
	}
}

func TestMarkDatanodeSchedulable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != datanodeMarkSchedulable {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(datanodeSchedulingResponse{NodeID: 7, Schedulable: true})
	}))
	defer srv.Close()

	if err := MarkDatanodeSchedulable(context.Background(), srv.URL, 7); err != nil {
		t.Fatalf("MarkDatanodeSchedulable() error: %v", err)
	}
}

func TestSubmitDatanodeDrainRetriesNotLeader(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(metasrvErrorBody{Error: "not leader"})
			return
		}
		_ = json.NewEncoder(w).Encode(drainDatanodeResponse{ProcedureID: testProcedureID})
	}))
	defer srv.Close()

	id, err := SubmitDatanodeDrain(context.Background(), srv.URL, 7, nil)
	if err != nil {
		t.Fatalf("SubmitDatanodeDrain() error: %v", err)
	}
	if id != testProcedureID {
		t.Fatalf("SubmitDatanodeDrain() = %q, want %q", id, testProcedureID)
	}
	if calls < 3 {
		t.Fatalf("expected at least 3 attempts, got %d", calls)
	}
}

func TestSubmitDatanodeDrainRetriesAcrossConnections(t *testing.T) {
	// The meta Service routes per TCP connection, not per request. Model that
	// routing rule: the first connection lands on a follower and returns
	// "not leader", the second lands on the leader. With keep-alives disabled
	// each retry uses a fresh connection, so the second attempt succeeds.
	var conns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conns.Load() == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(metasrvErrorBody{Code: 1006, Error: "not leader"})
			return
		}
		_ = json.NewEncoder(w).Encode(drainDatanodeResponse{ProcedureID: testProcedureID})
	}))
	srv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	defer srv.Close()

	id, err := SubmitDatanodeDrain(context.Background(), srv.URL, 7, nil)
	if err != nil {
		t.Fatalf("SubmitDatanodeDrain() error: %v", err)
	}
	if id != testProcedureID {
		t.Fatalf("SubmitDatanodeDrain() = %q, want %q", id, testProcedureID)
	}
	if conns.Load() < 2 {
		t.Fatalf("expected at least 2 connections, got %d", conns.Load())
	}
}

func TestSubmitDatanodeDrainContextCancelledDuringRetryDelay(t *testing.T) {
	old := metaHTTPRetryDelay
	metaHTTPRetryDelay = time.Second
	defer func() { metaHTTPRetryDelay = old }()

	firstResponseSent := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(firstResponseSent)
		}
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(metasrvErrorBody{Code: 1006, Error: "not leader"})
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		<-firstResponseSent
		cancel()
	}()

	_, err := SubmitDatanodeDrain(ctx, srv.URL, 7, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SubmitDatanodeDrain() error = %v, want context.Canceled", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 request, got %d", calls.Load())
	}
}

func TestMetasrvErrorFromResponseIllegalStateBody(t *testing.T) {
	resp := &httpResponse{
		statusCode: http.StatusInternalServerError,
		body:       []byte(`{"code":1006,"error":"drain is running"}`),
	}
	if err := metasrvErrorFromResponse(resp, "drain datanode"); !errors.Is(err, ErrDatanodeDrainRunning) {
		t.Fatalf("metasrvErrorFromResponse() error = %v, want ErrDatanodeDrainRunning", err)
	}
}

func TestMetasrvErrorFromResponseNotLeaderIsNotDrainRunning(t *testing.T) {
	// An HA metasrv follower returns HTTP 500 + IllegalState (1006) with a
	// "not leader" message. It must not be classified as "drain already running".
	resp := &httpResponse{
		statusCode: http.StatusInternalServerError,
		body:       []byte(`{"code":1006,"error":"The requested meta node is not leader, node addr: 10.244.3.102:3002"}`),
	}
	if err := metasrvErrorFromResponse(resp, "drain datanode"); errors.Is(err, ErrDatanodeDrainRunning) {
		t.Fatalf("metasrvErrorFromResponse() error = %v, want NOT ErrDatanodeDrainRunning", err)
	}
}

func TestIsRetryableMetasrvErrorNotLeader(t *testing.T) {
	resp := httpResponse{
		statusCode: http.StatusInternalServerError,
		body:       []byte(`{"code":1006,"error":"The requested meta node is not leader"}`),
	}
	if !isRetryableMetasrvError(resp) {
		t.Fatal("isRetryableMetasrvError() = false for not-leader 1006, want true")
	}

	resp = httpResponse{
		statusCode: http.StatusInternalServerError,
		body:       []byte(`{"code":1006,"error":"Another drain procedure is running for datanode: 2"}`),
	}
	if isRetryableMetasrvError(resp) {
		t.Fatal("isRetryableMetasrvError() = true for drain-running 1006, want false")
	}
}

func TestSubmitDatanodeDrainTransportErrorAfterNotLeader(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(metasrvErrorBody{Error: "not leader"})
			return
		}
		// Simulate a connection reset for every subsequent attempt: the client
		// gets a transport error instead of an HTTP response.
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()

	_, err := SubmitDatanodeDrain(context.Background(), srv.URL, 7, nil)
	if err == nil {
		t.Fatal("SubmitDatanodeDrain() error = nil, want a transport error")
	}
	if strings.Contains(err.Error(), "not leader") {
		t.Fatalf("SubmitDatanodeDrain() returned a stale metasrv error: %v", err)
	}
}

func TestClassifyDrainError(t *testing.T) {
	tests := []struct {
		name  string
		err   error
		class DrainErrorClass
	}{
		{name: "nil", err: nil, class: DrainErrorNone},
		{name: "transient", err: errors.New("connection reset"), class: DrainErrorTransient},
		{name: "failed", err: ErrDatanodeDrainFailed, class: DrainErrorFailed},
		{name: "running", err: ErrDatanodeDrainRunning, class: DrainErrorRunning},
		{name: "unsupported", err: ErrDatanodeDrainUnsupported, class: DrainErrorUnsupported},
		{name: "rejected", err: ErrDatanodeDrainRejected, class: DrainErrorRejected},
		{name: "wrapped failed", err: fmt.Errorf("wrapped: %w", ErrDatanodeDrainFailed), class: DrainErrorFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ClassifyDrainError(tt.err); got != tt.class {
				t.Fatalf("ClassifyDrainError() = %v, want %v", got, tt.class)
			}
		})
	}
}

func TestMetasrvErrorFromResponseRejected(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusForbidden} {
		resp := &httpResponse{
			statusCode: code,
			body:       []byte(`{"code":1003,"error":"bad request"}`),
		}
		if err := metasrvErrorFromResponse(resp, "drain datanode"); !errors.Is(err, ErrDatanodeDrainRejected) {
			t.Fatalf("metasrvErrorFromResponse() for status %d = %v, want ErrDatanodeDrainRejected", code, err)
		}
	}
}

func TestMetasrvErrorFromResponseRetryable4xx(t *testing.T) {
	for _, code := range []int{http.StatusRequestTimeout, http.StatusTooManyRequests} {
		resp := &httpResponse{
			statusCode: code,
			body:       []byte(`{"error":"retry later"}`),
		}
		err := metasrvErrorFromResponse(resp, "drain datanode")
		if errors.Is(err, ErrDatanodeDrainRejected) {
			t.Fatalf("metasrvErrorFromResponse() for status %d = %v, want not ErrDatanodeDrainRejected", code, err)
		}
		if ClassifyDrainError(err) != DrainErrorTransient {
			t.Fatalf("ClassifyDrainError() for status %d = %v, want DrainErrorTransient", code, ClassifyDrainError(err))
		}
	}
}
