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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/avast/retry-go"
)

const (
	datanodeDrainEndpoint    = "/admin/datanode/drain"
	datanodeMarkSchedulable  = "/admin/datanode/mark-schedulable"
	datanodeSchedulingStatus = "/admin/datanode/scheduling/status"
	procedureStatusEndpoint  = "/admin/procedure/status"

	// greptimeDBErrCodeHeader is set by metasrv on every admin API error response.
	greptimeDBErrCodeHeader = "x-greptime-err-code"

	// greptimeDBErrCodeIllegalState matches common_error::StatusCode::IllegalState (1006),
	// which metasrv returns when a datanode migrate is already running.
	greptimeDBErrCodeIllegalState uint32 = 1006

	// greptimeDBErrCodeInvalidArguments is metasrv's StatusCode::InvalidArguments
	// (1004). Before ResourceNotFound existed, the procedure status endpoint used
	// it to report a procedure that no longer exists (it was garbage-collected
	// after finishing or failing).
	greptimeDBErrCodeInvalidArguments uint32 = 1004

	// greptimeDBErrCodeNotLeader matches common_error::StatusCode::NotLeader (1012),
	// which metasrv returns when an HA metasrv follower rejects an admin write.
	greptimeDBErrCodeNotLeader uint32 = 1012

	// greptimeDBErrCodeResourceNotFound matches common_error::StatusCode::ResourceNotFound (1013),
	// which metasrv returns when a procedure no longer exists.
	greptimeDBErrCodeResourceNotFound uint32 = 1013

	// greptimeDBErrRetryHintHeader carries the per-instance retry policy on metasrv
	// admin error responses, mirroring the gRPC x-greptime-err-retry-hint metadata.
	// It is the single retry-policy signal: the status code only describes the
	// error category.
	greptimeDBErrRetryHintHeader = "x-greptime-err-retry-hint"

	// Retry hint values emitted by metasrv.
	retryHintRetryable              = "retryable"
	retryHintRetryAfterRouteRefresh = "retry_after_route_refresh"
	retryHintNonRetryable           = "non_retryable"

	// metaHTTPServiceTimeout bounds each metasrv admin HTTP request. Migrates can
	// run for minutes, but a single HTTP call must not hang forever.
	metaHTTPServiceTimeout = 30 * time.Second

	// metaHTTPRetryBudget bounds the whole retry loop (requests plus sleeps) so
	// a stuck metasrv cannot hold a reconcile worker for the worst-case
	// 30 * metaHTTPServiceTimeout + 29 * metaHTTPRetryDelay.
	metaHTTPRetryBudget = 60 * time.Second
)

// Procedure states returned by the metasrv procedure status API.
const (
	ProcedureStateRunning = "Running"
	ProcedureStateDone    = "Done"
	ProcedureStateFailed  = "Failed"
	// ProcedureStatePoisoned is returned when a procedure cannot proceed anymore.
	ProcedureStatePoisoned = "Poisoned"
)

var (
	// ErrDatanodeMigrateRunning indicates metasrv rejected the submission because a
	// migrate for the same datanode is already running.
	ErrDatanodeMigrateRunning = errors.New("datanode migrate is already running")

	// ErrDatanodeMigrateUnsupported indicates the metasrv does not expose the migrate API,
	// e.g. on GreptimeDB versions older than v1.4.0.
	ErrDatanodeMigrateUnsupported = errors.New("metasrv does not support datanode migrate")

	// ErrDatanodeMigrateFailed indicates the metasrv migrate procedure ended in a
	// terminal failure state (Failed or Poisoned) and must be resubmitted.
	ErrDatanodeMigrateFailed = errors.New("datanode migrate procedure failed")

	// ErrDatanodeMigrateRejected indicates metasrv rejected the request with a
	// permanent 4xx error (e.g. 400 bad request, 403 forbidden). Retrying will
	// not help, so the error is surfaced instead of being classified as a
	// transient failure.
	ErrDatanodeMigrateRejected = errors.New("metasrv rejected the migrate request")

	// ErrDatanodeMigrateProcedureNotFound indicates metasrv no longer knows the
	// procedure being polled (it was garbage-collected after it finished or
	// failed). The caller must drop the tracked procedure and resubmit a fresh
	// migrate instead of polling a dead procedure forever.
	ErrDatanodeMigrateProcedureNotFound = errors.New("datanode migrate procedure not found")

	// metaHTTPClient is shared by every metasrv admin API call. It carries a
	// timeout so a stuck request cannot block a reconcile forever.
	//
	// Keep-alives are disabled on its transport: the meta Service is a ClusterIP
	// that routes per TCP connection, so with keep-alives every retry could reuse
	// one connection pinned to a follower and never reach the leader. A fresh
	// connection per attempt gives the Service a fresh chance to pick the leader.
	metaHTTPClient = func() *http.Client {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.DisableKeepAlives = true
		return &http.Client{Transport: transport, Timeout: metaHTTPServiceTimeout}
	}()

	// metaHTTPRetryDelay is the fixed delay between metasrv admin HTTP retries.
	// It is a variable (not a const) so tests can set it to zero and avoid the
	// 1s-per-attempt delay that would otherwise make retry-heavy tests slow.
	metaHTTPRetryDelay = time.Second
)

// MigrateErrorClass classifies a migrate error so callers can choose a retry policy.
type MigrateErrorClass int

const (
	// MigrateErrorNone means the error is not a migrate error.
	MigrateErrorNone MigrateErrorClass = iota
	// MigrateErrorTransient is a transport error or a transient metasrv rejection
	// (e.g. the not-leader 500); it is safe to retry soon.
	MigrateErrorTransient
	// MigrateErrorFailed is a terminal procedure failure (Failed/Poisoned); the
	// migrate must be resubmitted and should back off longer.
	MigrateErrorFailed
	// MigrateErrorRunning means a migrate is already in flight for the same node.
	MigrateErrorRunning
	// MigrateErrorUnsupported means the metasrv does not expose the migrate API.
	MigrateErrorUnsupported
	// MigrateErrorRejected is a permanent metasrv rejection (a 4xx response other
	// than 404/1006); it should be surfaced rather than retried.
	MigrateErrorRejected
)

// ClassifyMigrateError reports the class of a migrate error. Errors that do not
// match a migrate sentinel are treated as transient, which is safe at the metasrv
// interaction points where this helper is used (the only non-sentinel errors
// there are transport failures and residual metasrv 5xx responses).
func ClassifyMigrateError(err error) MigrateErrorClass {
	switch {
	case err == nil:
		return MigrateErrorNone
	case errors.Is(err, ErrDatanodeMigrateUnsupported):
		return MigrateErrorUnsupported
	case errors.Is(err, ErrDatanodeMigrateRunning):
		return MigrateErrorRunning
	case errors.Is(err, ErrDatanodeMigrateFailed):
		return MigrateErrorFailed
	case errors.Is(err, ErrDatanodeMigrateRejected):
		return MigrateErrorRejected
	default:
		return MigrateErrorTransient
	}
}

// Base delays and caps for the two migrate retry policies. Transient errors (a
// network blip or a residual not-leader 5xx) recover quickly and get a short
// backoff; a terminal procedure failure is likely to repeat on resubmit, so it
// starts at 30s and grows to 5m to avoid hammering metasrv.
const (
	MigrateRetryTransientBase = time.Second
	MigrateRetryTransientCap  = 30 * time.Second
	MigrateRetryFailedBase    = 30 * time.Second
	MigrateRetryFailedCap     = 5 * time.Minute
)

// MigrateRetryDelay computes the exponential backoff delay for a migrate failure
// class given the number of consecutive failures. failures is 1-based: one
// failure yields the base delay, two yields 2x, and so on up to the cap.
func MigrateRetryDelay(failures int32, class MigrateErrorClass) time.Duration {
	base, cap := MigrateRetryTransientBase, MigrateRetryTransientCap
	if class == MigrateErrorFailed {
		base, cap = MigrateRetryFailedBase, MigrateRetryFailedCap
	}

	if failures < 1 {
		failures = 1
	}

	delay := base
	for i := int32(1); i < failures; i++ {
		delay *= 2
		if delay >= cap {
			return cap
		}
	}
	return delay
}

// DatanodeNodeID computes the GreptimeDB datanode node ID assigned by the
// initializer for a StatefulSet pod ordinal. It mirrors
// cmd/initializer/internal.ConfigGenerator.allocateNodeID:
//
//   - single datanode (groupID < 0): startNodeID + ordinal
//   - datanode group (groupID >= 0): startNodeID + (groupID<<32 | ordinal)
func DatanodeNodeID(ordinal, groupID, startNodeID int32) uint64 {
	if groupID >= 0 {
		return uint64(startNodeID) + (uint64(groupID)<<32 | uint64(ordinal))
	}
	return uint64(startNodeID) + uint64(ordinal)
}

type migrateDatanodeRequest struct {
	NodeID       uint64  `json:"node_id"`
	TargetNodeID *uint64 `json:"target_node_id,omitempty"`
	Parallelism  *int    `json:"parallelism,omitempty"`
	Strategy     string  `json:"strategy,omitempty"`
}

type migrateDatanodeResponse struct {
	ProcedureID string `json:"procedure_id"`
}

type datanodeRequest struct {
	NodeID uint64 `json:"node_id"`
}

type datanodeSchedulingResponse struct {
	NodeID      uint64 `json:"node_id"`
	Schedulable bool   `json:"schedulable"`
}

type procedureStatusResponse struct {
	ProcedureID string `json:"procedure_id"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
}

type metasrvErrorBody struct {
	Code  uint32 `json:"code"`
	Error string `json:"error"`
}

// httpResponse is the parts of an HTTP response the migrate client needs after the
// body has been fully read and closed.
type httpResponse struct {
	statusCode int
	header     http.Header
	body       []byte
}

// hasErrorCode reports whether the response carries the given metasrv error code,
// either as the x-greptime-err-code header or in the JSON body. The header value
// is the decimal string form of the numeric code.
func hasErrorCode(resp httpResponse, code uint32) bool {
	if resp.header.Get(greptimeDBErrCodeHeader) == fmt.Sprint(code) {
		return true
	}
	var body metasrvErrorBody
	return json.Unmarshal(resp.body, &body) == nil && body.Code == code
}

// hasIllegalStateCode reports whether the response carries metasrv's IllegalState
// (1006) code.
func hasIllegalStateCode(resp httpResponse) bool {
	return hasErrorCode(resp, greptimeDBErrCodeIllegalState)
}

// hasNotLeaderCode reports whether the response carries metasrv's NotLeader
// (1012) code.
func hasNotLeaderCode(resp httpResponse) bool {
	return hasErrorCode(resp, greptimeDBErrCodeNotLeader)
}

// hasResourceNotFoundCode reports whether the response carries metasrv's
// ResourceNotFound (1013) code.
func hasResourceNotFoundCode(resp httpResponse) bool {
	return hasErrorCode(resp, greptimeDBErrCodeResourceNotFound)
}

// isRetryableHint reports whether the response carries a retry hint that says
// another attempt may succeed. It returns false when the header is absent, so
// callers can fall back to the status-code classification for older metasrv
// versions that do not emit the hint.
func isRetryableHint(resp httpResponse) bool {
	switch resp.header.Get(greptimeDBErrRetryHintHeader) {
	case retryHintRetryable, retryHintRetryAfterRouteRefresh:
		return true
	default:
		return false
	}
}

// SubmitDatanodeMigrate submits an asynchronous migrate for the datanode identified by
// nodeID and returns the procedure ID to poll. The migrate fences the datanode and
// migrates every leader region off it. If targetNodeID is non-nil, metasrv pins
// the migrated leader regions to that datanode instead of scattering them.
func SubmitDatanodeMigrate(ctx context.Context, metaHTTPServiceURL string, nodeID uint64, targetNodeID *uint64) (string, error) {
	resp, err := postJSON(ctx, metaHTTPServiceURL, datanodeDrainEndpoint, migrateDatanodeRequest{NodeID: nodeID, TargetNodeID: targetNodeID})
	if err != nil {
		return "", err
	}

	if resp.statusCode != http.StatusOK {
		return "", metasrvErrorFromResponse(resp, "migrate datanode")
	}

	var result migrateDatanodeResponse
	if err := json.Unmarshal(resp.body, &result); err != nil {
		return "", err
	}
	return result.ProcedureID, nil
}

// ProcedureStatus returns the state of a submitted procedure and, for failed
// procedures, the error message reported by metasrv.
func ProcedureStatus(ctx context.Context, metaHTTPServiceURL, procedureID string) (status, procError string, err error) {
	query := url.Values{"procedure_id": []string{procedureID}}.Encode()
	resp, err := httpGet(ctx, metaHTTPServiceURL+procedureStatusEndpoint+"?"+query)
	if err != nil {
		return "", "", err
	}

	if resp.statusCode != http.StatusOK {
		if isProcedureNotFound(resp) {
			return "", "", fmt.Errorf("%w: %s", ErrDatanodeMigrateProcedureNotFound, procedureID)
		}
		return "", "", metasrvErrorFromResponse(resp, "query procedure status")
	}

	var result procedureStatusResponse
	if err := json.Unmarshal(resp.body, &result); err != nil {
		return "", "", err
	}
	return result.Status, result.Error, nil
}

// isProcedureNotFound reports whether a non-OK procedure status response means
// the procedure no longer exists (metasrv garbage-collected it). Newer metasrv
// returns ResourceNotFound (1013); older versions reused InvalidArguments (1004).
func isProcedureNotFound(resp *httpResponse) bool {
	if hasResourceNotFoundCode(*resp) {
		return true
	}
	var body metasrvErrorBody
	return json.Unmarshal(resp.body, &body) == nil && body.Code == greptimeDBErrCodeInvalidArguments
}

// MarkDatanodeSchedulable restores scheduling for the datanode identified by nodeID,
// removing the fence written by a previous migrate.
func MarkDatanodeSchedulable(ctx context.Context, metaHTTPServiceURL string, nodeID uint64) error {
	resp, err := postJSON(ctx, metaHTTPServiceURL, datanodeMarkSchedulable, datanodeRequest{NodeID: nodeID})
	if err != nil {
		return err
	}

	if resp.statusCode != http.StatusOK {
		return metasrvErrorFromResponse(resp, "mark datanode schedulable")
	}
	return nil
}

// DatanodeSchedulingStatus reports whether the datanode may receive new regions.
func DatanodeSchedulingStatus(ctx context.Context, metaHTTPServiceURL string, nodeID uint64) (bool, error) {
	query := url.Values{"node_id": []string{fmt.Sprintf("%d", nodeID)}}.Encode()
	resp, err := httpGet(ctx, metaHTTPServiceURL+datanodeSchedulingStatus+"?"+query)
	if err != nil {
		return false, err
	}

	if resp.statusCode != http.StatusOK {
		return false, metasrvErrorFromResponse(resp, "query datanode scheduling status")
	}

	var result datanodeSchedulingResponse
	if err := json.Unmarshal(resp.body, &result); err != nil {
		return false, err
	}
	return result.Schedulable, nil
}

// postJSON posts the JSON-encoded payload to the endpoint and returns the
// response body. It retries transient network errors and transient metasrv
// rejections (e.g. the not-leader 500 from an HA metasrv), while business
// rejections are returned as-is.
func postJSON(ctx context.Context, metaHTTPServiceURL, endpoint string, payload any) (*httpResponse, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return doHTTP(ctx, http.MethodPost, metaHTTPServiceURL+endpoint, func() io.Reader {
		return bytes.NewReader(body)
	}, "application/json")
}

// httpGet fetches the given URL and returns the response body. It retries
// transient network errors and transient metasrv rejections.
func httpGet(ctx context.Context, requestURL string) (*httpResponse, error) {
	return doHTTP(ctx, http.MethodGet, requestURL, nil, "")
}

// doHTTP performs a single HTTP request with retries, shared by postJSON and
// httpGet. Each attempt builds a fresh request so a POST body can be re-read.
// The response body is fully read and closed before returning.
//
// Transient 5xx responses (e.g. the not-leader 500 from an HA metasrv) are
// retried in place. With 30 attempts the residual not-leader failure rate is
// (2/3)^30 ~ 5e-6 for meta.replicas=3 and (4/5)^30 ~ 0.1% for meta.replicas=5,
// because each attempt is balanced independently across the meta pods. Each
// residual miss surfaces as a reconcile error + backoff; resolving the leader
// (or retrying until a request lands on it) would close that gap.
func doHTTP(ctx context.Context, method, requestURL string, newBody func() io.Reader, contentType string) (*httpResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, metaHTTPRetryBudget)
	defer cancel()

	var (
		resp           httpResponse
		lastErrMetasrv bool
	)
	err := retry.Do(
		func() error {
			resp = httpResponse{} // Reset so a stale body from a previous attempt is never returned.
			lastErrMetasrv = false

			var body io.Reader
			if newBody != nil {
				body = newBody()
			}

			req, err := http.NewRequestWithContext(ctx, method, requestURL, body)
			if err != nil {
				return err
			}
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}

			rsp, err := metaHTTPClient.Do(req)
			if err != nil {
				return err
			}
			defer rsp.Body.Close()

			resp.statusCode = rsp.StatusCode
			resp.header = rsp.Header
			if resp.body, err = io.ReadAll(rsp.Body); err != nil {
				return err
			}

			if isRetryableMetasrvError(resp) {
				lastErrMetasrv = true
				return fmt.Errorf("transient metasrv error: status %d", resp.statusCode)
			}
			return nil
		},
		retry.Context(ctx),
		retry.Attempts(30),
		retry.Delay(metaHTTPRetryDelay),
		retry.DelayType(retry.FixedDelay),
	)
	if err != nil {
		// A deadline or cancellation surfaces as the context error rather than
		// the last metasrv response or transport error.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		if lastErrMetasrv {
			// The last attempt got a real metasrv response; hand it back so the
			// caller can produce a proper metasrv error from the body/status.
			return &resp, nil
		}
		// The last failure was a transport error (no HTTP response), so there is
		// nothing useful to inspect.
		return nil, err
	}
	return &resp, nil
}

// isRetryableMetasrvError reports whether a non-2xx response is a transient
// metasrv failure worth retrying. With HA metasrv (meta.replicas > 1), every
// admin handler first ensures the request is served by the leader and returns
// NotLeader (1012, HTTP 503) otherwise, so a call to the meta ClusterIP service
// fails until it lands on the leader. Business rejections (404 unsupported, 1006
// migrate already running) are not retried.
func isRetryableMetasrvError(resp httpResponse) bool {
	// The retry hint is the single retry-policy signal. Prefer it when the metasrv
	// emits it; otherwise fall back to the status code for older versions.
	if hint := resp.header.Get(greptimeDBErrRetryHintHeader); hint != "" {
		return hint == retryHintRetryable || hint == retryHintRetryAfterRouteRefresh
	}

	// NotLeader (1012) is a transient rejection from an HA metasrv follower and
	// is always worth retrying, regardless of the HTTP status.
	if hasNotLeaderCode(resp) {
		return true
	}

	if resp.statusCode < 500 || resp.statusCode > 599 {
		return false
	}

	// IllegalState (1006) is "migrate already running", a business rejection.
	if hasIllegalStateCode(resp) {
		return false
	}
	return true
}

func metasrvErrorFromResponse(resp *httpResponse, action string) error {
	// The migrate endpoints do not exist before GreptimeDB v1.4.0.
	if resp.statusCode == http.StatusNotFound {
		return fmt.Errorf("%w: %s (status %d)", ErrDatanodeMigrateUnsupported, action, resp.statusCode)
	}

	var body metasrvErrorBody
	hasBody := json.Unmarshal(resp.body, &body) == nil

	// metasrv returns IllegalState (1006) when a migrate is already running. The
	// code may arrive as a header or in the JSON body. The transient "retry later"
	// rejection also uses 1006 but carries a retryable hint, so only a
	// non-retryable 1006 is classified as "migrate already running".
	if hasIllegalStateCode(*resp) && !isRetryableHint(*resp) {
		return fmt.Errorf("%w: %s", ErrDatanodeMigrateRunning, action)
	}

	msg := ""
	if hasBody && body.Error != "" {
		msg = body.Error
	} else {
		msg = strings.TrimSpace(string(resp.body))
	}
	if msg == "" {
		msg = http.StatusText(resp.statusCode)
	}

	// A 4xx response (other than the 404 already handled above) is a permanent
	// client error such as 400 bad request or 403 forbidden. Retrying will not
	// help, so wrap it with a sentinel that the caller surfaces instead of
	// treating it as a transient failure. 408 Request Timeout and 429 Too Many
	// Requests are retryable and stay on the transient path below.
	if resp.statusCode >= http.StatusBadRequest && resp.statusCode < http.StatusInternalServerError &&
		resp.statusCode != http.StatusRequestTimeout && resp.statusCode != http.StatusTooManyRequests {
		return fmt.Errorf("%w: %s failed with status %d: %s", ErrDatanodeMigrateRejected, action, resp.statusCode, msg)
	}

	return fmt.Errorf("%s failed with status %d: %s", action, resp.statusCode, msg)
}
