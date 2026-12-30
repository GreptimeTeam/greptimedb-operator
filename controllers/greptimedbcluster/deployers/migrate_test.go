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

package deployers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/constant"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/deployer"
)

const (
	testDrainEndpoint           = "/admin/datanode/drain"
	testStatusEndpoint          = "/admin/procedure/status"
	testMarkSchedulableEndpoint = "/admin/datanode/mark-schedulable"
	testProcP1                  = "p-1"
	testProcP2                  = "p-2"
	testProcP1Fresh             = "p-1-fresh"
)

func TestMigrateTrackerResetKeepsOnlyCurrentNodes(t *testing.T) {
	persisted := []v1alpha1.DatanodeMigrateStatus{
		{NodeID: 1, ProcedureID: "p1", Status: "Running"},
		{NodeID: 2, ProcedureID: "p2", Status: "Running"},
		{NodeID: 3, ProcedureID: "p3", Status: "Running"},
	}

	tracker := &migrateTracker{proc: map[uint64]migrateProc{
		// A stale entry from a previous operation.
		9: {procedureID: "stale", status: "Running"},
	}}
	tracker.reset(persisted, []uint64{2, 3})

	got := tracker.snapshot()
	want := []v1alpha1.DatanodeMigrateStatus{
		{NodeID: 2, ProcedureID: "p2", Status: "Running"},
		{NodeID: 3, ProcedureID: "p3", Status: "Running"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot() = %#v, want %#v", got, want)
	}
}

func newScaleDownTestDeployer(t *testing.T, replicas int32) (*DatanodeDeployer, *v1alpha1.GreptimeDBCluster) {
	t.Helper()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(replicas)},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled: true,
					Policy:  v1alpha1.MigrateRegionPolicyScatter,
				},
			},
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster).
		Build()
	// The fake client's structured-merge-diff validation does not support the
	// uint64 node IDs in DatanodeMigrateStatus, so status updates are no-ops.
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}
	return d, cluster
}

// On a 3 -> 2 scale-down there is only one departing node, so metasrv's
// per-region placement must be kept: pinning node 2 to node 0 would stall
// forever if node 0 already hosts a follower of one of node 2's regions, even
// though node 1 is eligible.
func TestScaleToZeroSkipsMigration(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	d, cluster := newScaleDownTestDeployer(t, 1)
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
		Namespace: cluster.Namespace,
	}}

	migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 0, 1, srv.URL)
	if err != nil {
		t.Fatalf("migrateScaleDownPodsWithMetaURL() error = %v, want nil", err)
	}
	if !migrated {
		t.Fatal("migrateScaleDownPodsWithMetaURL() migrated = false, want true for scale-to-zero")
	}
	if calls != 0 {
		t.Fatalf("metasrv calls = %d, want 0 for scale-to-zero", calls)
	}

	// Also verify the scale-safety orchestration path used by Apply does not
	// block on a drain when scaling to zero.
	d, cluster = newScaleDownTestDeployer(t, 0)
	cluster.Spec.Meta = &v1alpha1.MetaSpec{HTTPPort: 4000}
	oldSts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: sts.Name, Namespace: sts.Namespace},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr.To(int32(1))},
	}
	newSts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: sts.Name, Namespace: sts.Namespace},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr.To(int32(0))},
	}
	if err := d.ensureDatanodeScaleSafety(context.Background(), cluster, newSts, oldSts); err != nil {
		t.Fatalf("ensureDatanodeScaleSafety() error = %v, want nil for scale-to-zero", err)
	}
}

func TestScaleDownPodsKeepsMetasrvPlacementForSingleDepartingNode(t *testing.T) {
	var (
		mu       sync.Mutex
		requests []struct {
			NodeID       uint64  `json:"node_id"`
			TargetNodeID *uint64 `json:"target_node_id"`
		}
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			var req struct {
				NodeID       uint64  `json:"node_id"`
				TargetNodeID *uint64 `json:"target_node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			requests = append(requests, req)
			mu.Unlock()

			if req.NodeID != 2 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.TargetNodeID != nil && *req.TargetNodeID == 0 {
				// Node 0 already hosts a follower of a region led by node 2, so
				// metasrv rejects the pinned target. Node 1 is eligible, but a
				// pinned drain never tries it and keeps failing.
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": "p-conflict"})
				return
			}
			// Unpinned drain: metasrv selects node 1 for the conflicted region.
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": "p-ok"})
		case testStatusEndpoint:
			switch r.URL.Query().Get("procedure_id") {
			case "p-ok":
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": "p-ok", "status": common.ProcedureStateDone})
			case "p-conflict":
				_ = json.NewEncoder(w).Encode(map[string]string{
					"procedure_id": "p-conflict",
					"status":       common.ProcedureStateFailed,
					"error":        "no migration target: target node already hosts a follower",
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	d, cluster := newScaleDownTestDeployer(t, 2)
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
		Namespace: cluster.Namespace,
	}}

	migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
	if err != nil {
		t.Fatalf("migrateScaleDownPodsWithMetaURL() error = %v, want nil", err)
	}
	if !migrated {
		t.Fatal("migrateScaleDownPodsWithMetaURL() migrated = false, want true")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 1 {
		t.Fatalf("drain requests = %+v, want exactly 1", requests)
	}
	if requests[0].NodeID != 2 || requests[0].TargetNodeID != nil {
		t.Fatalf("drain request = %+v, want node 2 with no pinned target", requests[0])
	}
}

// Multi-node scale-down must serialize drains: the first drain fences its node
// as unschedulable, and only after it finishes is the next departing node
// drained. Starting both drains together lets the next migration pick the
// already-drained departing node as its destination.
func TestScaleDownPodsSerializesMultiNodeDrains(t *testing.T) {
	var (
		mu         sync.Mutex
		submitted  []uint64
		procStatus = map[string]string{}
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			var req struct {
				NodeID       uint64  `json:"node_id"`
				TargetNodeID *uint64 `json:"target_node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req.TargetNodeID != nil {
				t.Errorf("drain for node %d pinned target %d, want unpinned", req.NodeID, *req.TargetNodeID)
			}
			procID := fmt.Sprintf("p-%d", req.NodeID)
			mu.Lock()
			submitted = append(submitted, req.NodeID)
			procStatus[procID] = common.ProcedureStateRunning
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID})
		case testStatusEndpoint:
			procID := r.URL.Query().Get("procedure_id")
			mu.Lock()
			status := procStatus[procID]
			mu.Unlock()
			if status == "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": status})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	d, cluster := newScaleDownTestDeployer(t, 1)
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
		Namespace: cluster.Namespace,
	}}

	// First reconcile submits only node 1.
	migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
	if err != nil {
		t.Fatalf("first call error = %v, want nil", err)
	}
	if migrated {
		t.Fatal("first call migrated = true, want false while node 1 is running")
	}
	mu.Lock()
	if !reflect.DeepEqual(submitted, []uint64{1}) {
		t.Fatalf("submitted = %v, want [1]", submitted)
	}
	procStatus[testProcP1] = common.ProcedureStateRunning
	mu.Unlock()

	// Node 1 still running: node 2 must not be submitted yet.
	_, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
	if err != nil {
		t.Fatalf("second call error = %v, want nil", err)
	}
	mu.Lock()
	if !reflect.DeepEqual(submitted, []uint64{1}) {
		t.Fatalf("submitted while node 1 running = %v, want [1]", submitted)
	}
	procStatus[testProcP1] = common.ProcedureStateDone
	mu.Unlock()

	// Node 1 done: now node 2 is submitted.
	_, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
	if err != nil {
		t.Fatalf("third call error = %v, want nil", err)
	}
	mu.Lock()
	if !reflect.DeepEqual(submitted, []uint64{1, 2}) {
		t.Fatalf("submitted after node 1 done = %v, want [1 2]", submitted)
	}
	procStatus[testProcP2] = common.ProcedureStateDone
	mu.Unlock()

	// Node 2 done: scale-down migration completes.
	migrated, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
	if err != nil {
		t.Fatalf("fourth call error = %v, want nil", err)
	}
	if !migrated {
		t.Fatal("fourth call migrated = false, want true")
	}
}

func TestScaleDownPodsHandlesDesiredReplicaChangeMidDrain(t *testing.T) {
	type mockState struct {
		mu          sync.Mutex
		submitted   []uint64
		schedulable []uint64
		procStatus  map[string]string
	}
	newMock := func(t *testing.T) (*mockState, *httptest.Server) {
		t.Helper()
		state := &mockState{procStatus: map[string]string{}}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case testDrainEndpoint:
				var req struct {
					NodeID       uint64  `json:"node_id"`
					TargetNodeID *uint64 `json:"target_node_id"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if req.TargetNodeID != nil {
					t.Errorf("drain for node %d pinned target %d, want unpinned", req.NodeID, *req.TargetNodeID)
				}
				procID := fmt.Sprintf("p-%d", req.NodeID)
				state.mu.Lock()
				state.submitted = append(state.submitted, req.NodeID)
				state.procStatus[procID] = common.ProcedureStateRunning
				state.mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID})
			case testStatusEndpoint:
				procID := r.URL.Query().Get("procedure_id")
				state.mu.Lock()
				status := state.procStatus[procID]
				state.mu.Unlock()
				if status == "" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": status})
			case testMarkSchedulableEndpoint:
				var req struct {
					NodeID uint64 `json:"node_id"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				state.mu.Lock()
				state.schedulable = append(state.schedulable, req.NodeID)
				state.mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{"node_id": req.NodeID, "schedulable": true})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		return state, srv
	}

	t.Run("target decreases while a higher-ordinal drain is running", func(t *testing.T) {
		state, srv := newMock(t)
		defer srv.Close()

		d, cluster := newScaleDownTestDeployer(t, 1)
		sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
			Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
			Namespace: cluster.Namespace,
		}}

		// Start 3 -> 2: node 2 is draining.
		migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
		if err != nil || migrated {
			t.Fatalf("first call = (%v, %v), want (false, nil)", migrated, err)
		}
		// Now ask for 3 -> 1 while node 2 is still running. Node 1 is a newly
		// departing node, but it must not be submitted concurrently with node 2.
		migrated, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
		if err != nil || migrated {
			t.Fatalf("second call = (%v, %v), want (false, nil)", migrated, err)
		}
		state.mu.Lock()
		if !reflect.DeepEqual(state.submitted, []uint64{2}) {
			state.mu.Unlock()
			t.Fatalf("submitted while node 2 is running = %v, want [2]", state.submitted)
		}
		state.procStatus[testProcP2] = common.ProcedureStateDone
		state.mu.Unlock()

		// Once node 2 is done, node 1 can be submitted.
		migrated, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
		if err != nil || migrated {
			t.Fatalf("third call = (%v, %v), want (false, nil)", migrated, err)
		}
		state.mu.Lock()
		if !reflect.DeepEqual(state.submitted, []uint64{2, 1}) {
			state.mu.Unlock()
			t.Fatalf("submitted after node 2 done = %v, want [2 1]", state.submitted)
		}
		state.procStatus[testProcP1] = common.ProcedureStateDone
		state.mu.Unlock()

		migrated, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
		if err != nil || !migrated {
			t.Fatalf("fourth call = (%v, %v), want (true, nil)", migrated, err)
		}
	})

	t.Run("target increases and a draining node becomes a survivor", func(t *testing.T) {
		state, srv := newMock(t)
		defer srv.Close()

		d, cluster := newScaleDownTestDeployer(t, 2)
		sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
			Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
			Namespace: cluster.Namespace,
		}}

		// Start 3 -> 1: node 1 is draining.
		migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
		if err != nil || migrated {
			t.Fatalf("first call = (%v, %v), want (false, nil)", migrated, err)
		}
		// Change target to 3 -> 2 while node 1 is still running. Node 1 will now
		// survive, so node 2 must wait for node 1 to finish and node 1 must be
		// restored to schedulable once its drain settles.
		migrated, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
		if err != nil || migrated {
			t.Fatalf("second call = (%v, %v), want (false, nil)", migrated, err)
		}
		state.mu.Lock()
		if !reflect.DeepEqual(state.submitted, []uint64{1}) {
			state.mu.Unlock()
			t.Fatalf("submitted while node 1 is running = %v, want [1]", state.submitted)
		}
		state.procStatus[testProcP1] = common.ProcedureStateDone
		state.mu.Unlock()

		migrated, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
		if err != nil || migrated {
			t.Fatalf("third call = (%v, %v), want (false, nil)", migrated, err)
		}
		state.mu.Lock()
		if !reflect.DeepEqual(state.schedulable, []uint64{1}) {
			state.mu.Unlock()
			t.Fatalf("restored schedulable nodes = %v, want [1]", state.schedulable)
		}
		if !reflect.DeepEqual(state.submitted, []uint64{1, 2}) {
			state.mu.Unlock()
			t.Fatalf("submitted after node 1 done = %v, want [1 2]", state.submitted)
		}
		state.procStatus[testProcP2] = common.ProcedureStateDone
		state.mu.Unlock()

		migrated, err = d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
		if err != nil || !migrated {
			t.Fatalf("fourth call = (%v, %v), want (true, nil)", migrated, err)
		}
	})
}

// A RestorePending marker must survive a retry deadline or failed submission
// when the node becomes departing and then surviving again. Clearing it before
// a replacement drain is accepted would lose the scheduling-restoration
// obligation and could leave the node fenced while scale-down proceeds.
// A failed or garbage-collected drain on a departing node must retain a
// RestorePending marker. If the desired replica count later increases so the
// node survives, the operator must still restore its scheduling eligibility.
func TestScaleDownPodsPreservesRestorePendingOnFailedOrGoneProcedure(t *testing.T) {
	for _, mode := range []string{"failed", "gone"} {
		t.Run(mode, func(t *testing.T) {
			var (
				mu         sync.Mutex
				submitted  []uint64
				markCalls  []uint64
				p1Terminal bool
			)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case testDrainEndpoint:
					var req struct {
						NodeID uint64 `json:"node_id"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					mu.Lock()
					submitted = append(submitted, req.NodeID)
					mu.Unlock()
					_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": fmt.Sprintf("p-%d", req.NodeID)})
				case testStatusEndpoint:
					procID := r.URL.Query().Get("procedure_id")
					mu.Lock()
					terminal := p1Terminal
					mu.Unlock()
					switch procID {
					case testProcP1:
						if !terminal {
							_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
							return
						}
						if mode == "failed" {
							_ = json.NewEncoder(w).Encode(map[string]string{
								"procedure_id": procID,
								"status":       common.ProcedureStateFailed,
								"error":        "boom",
							})
							return
						}
						w.WriteHeader(http.StatusBadRequest)
						_ = json.NewEncoder(w).Encode(map[string]any{"code": 1004, "error": "Procedure not found: p-1"})
					case testProcP2:
						_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
					default:
						w.WriteHeader(http.StatusNotFound)
					}
				case testMarkSchedulableEndpoint:
					var req struct {
						NodeID uint64 `json:"node_id"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					mu.Lock()
					markCalls = append(markCalls, req.NodeID)
					mu.Unlock()
					_ = json.NewEncoder(w).Encode(map[string]any{"node_id": req.NodeID, "schedulable": true})
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer srv.Close()

			d, cluster := newScaleDownTestDeployer(t, 2)
			sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
				Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
				Namespace: cluster.Namespace,
			}}

			// 3 -> 1: node 1 starts draining and is tracked as Running.
			if _, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL); err != nil {
				t.Fatalf("first call error = %v, want nil", err)
			}
			mu.Lock()
			p1Terminal = true
			mu.Unlock()

			// Polling the failed/gone procedure returns a retry error but retains
			// RestorePending.
			if _, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL); err == nil {
				t.Fatal("second call error = nil, want retry error")
			}
			if proc, ok := d.getMigrateTracker(cluster).get(1); !ok || proc.status != migrateStatusRestorePending {
				t.Fatalf("tracker entry for node 1 = %#v (ok=%v), want RestorePending", proc, ok)
			}

			// After backoff, target increases to 2 so node 1 survives. Its
			// scheduling must be restored before node 2 is drained.
			cluster.Status.Datanode.MigrateRetryAt = nil
			cluster.Status.Datanode.MigrateFailures = 0
			if migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL); err != nil || migrated {
				t.Fatalf("third call = (%v, %v), want (false, nil)", migrated, err)
			}
			mu.Lock()
			defer mu.Unlock()
			if !reflect.DeepEqual(markCalls, []uint64{1}) {
				t.Fatalf("mark-schedulable calls = %v, want [1]", markCalls)
			}
			if !reflect.DeepEqual(submitted, []uint64{1, 2}) {
				t.Fatalf("submitted drains = %v, want [1 2]", submitted)
			}
			if _, ok := d.getMigrateTracker(cluster).get(1); ok {
				t.Fatal("node 1 RestorePending marker still present after restore")
			}
		})
	}
}

func TestScaleDownPodsPreservesRestorePendingAcrossRetryDeadline(t *testing.T) {
	var (
		mu        sync.Mutex
		submitted []uint64
		markCalls []uint64
		p1Missing bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			submitted = append(submitted, req.NodeID)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": fmt.Sprintf("p-%d", req.NodeID)})
		case testStatusEndpoint:
			procID := r.URL.Query().Get("procedure_id")
			mu.Lock()
			missing := p1Missing
			mu.Unlock()
			switch procID {
			case testProcP1:
				if missing {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 1004, "error": "Procedure not found: p-1"})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
			case testProcP2:
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case testMarkSchedulableEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			markCalls = append(markCalls, req.NodeID)
			first := len(markCalls) == 1
			mu.Unlock()
			if first {
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "too many requests"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"node_id": req.NodeID, "schedulable": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	d, cluster := newScaleDownTestDeployer(t, 2)
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
		Namespace: cluster.Namespace,
	}}

	// 3 -> 1: node 1 starts draining.
	if _, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL); err != nil {
		t.Fatalf("first call error = %v, want nil", err)
	}

	// Target becomes 2: node 1 is a survivor, procedure disappears, and the
	// scheduling restore fails with 429. RestorePending and a retry deadline are
	// persisted.
	mu.Lock()
	p1Missing = true
	mu.Unlock()
	if _, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL); err == nil {
		t.Fatal("second call error = nil, want scheduling restore error")
	}

	// Before the retry deadline expires, target reverses back to 1. The marker
	// must remain RestorePending even though no new drain can be submitted yet.
	if _, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL); err == nil {
		t.Fatal("third call error = nil, want retry deadline error")
	}
	if proc, ok := d.getMigrateTracker(cluster).get(1); !ok || proc.status != migrateStatusRestorePending {
		t.Fatalf("tracker entry after departing retry deadline = %#v (ok=%v), want RestorePending", proc, ok)
	}
	mu.Lock()
	if !reflect.DeepEqual(submitted, []uint64{1}) {
		mu.Unlock()
		t.Fatalf("submitted while retry deadline active = %v, want [1]", submitted)
	}
	mu.Unlock()

	// Target becomes 2 again while still in backoff: restoration must be retried
	// later, not skipped, and the marker must remain.
	if _, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL); err == nil {
		t.Fatal("fourth call error = nil, want retry deadline error")
	}
	if proc, ok := d.getMigrateTracker(cluster).get(1); !ok || proc.status != migrateStatusRestorePending {
		t.Fatalf("tracker entry after surviving retry deadline = %#v (ok=%v), want RestorePending", proc, ok)
	}
	mu.Lock()
	if !reflect.DeepEqual(markCalls, []uint64{1}) {
		mu.Unlock()
		t.Fatalf("mark-schedulable calls during backoff = %v, want [1]", markCalls)
	}
	mu.Unlock()

	// Once the retry deadline is cleared, node 1 is restored and node 2 is
	// drained normally.
	cluster.Status.Datanode.MigrateRetryAt = nil
	cluster.Status.Datanode.MigrateFailures = 0
	if migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL); err != nil || migrated {
		t.Fatalf("fifth call = (%v, %v), want (false, nil)", migrated, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(markCalls, []uint64{1, 1}) {
		t.Fatalf("mark-schedulable calls = %v, want [1 1]", markCalls)
	}
	if !reflect.DeepEqual(submitted, []uint64{1, 2}) {
		t.Fatalf("submitted drains = %v, want [1 2]", submitted)
	}
	if _, ok := d.getMigrateTracker(cluster).get(1); ok {
		t.Fatal("node 1 RestorePending marker still present after successful restore")
	}
	if proc, ok := d.getMigrateTracker(cluster).get(2); !ok || proc.status != common.ProcedureStateRunning {
		t.Fatalf("tracker entry for node 2 = %#v (ok=%v), want Running", proc, ok)
	}
}

func TestScaleDownPodsPersistsRetainedNodeMarkerRemoval(t *testing.T) {
	var (
		mu        sync.Mutex
		submitted []uint64
		restored  []uint64
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			submitted = append(submitted, req.NodeID)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": fmt.Sprintf("p-%d", req.NodeID)})
		case testStatusEndpoint:
			procID := r.URL.Query().Get("procedure_id")
			if procID == testProcP2 {
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case testMarkSchedulableEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			restored = append(restored, req.NodeID)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"node_id": req.NodeID, "schedulable": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled: true,
					Policy:  v1alpha1.MigrateRegionPolicyScatter,
				},
			},
		},
	}
	cluster.Status.Datanode.Migrating = []v1alpha1.DatanodeMigrateStatus{
		{NodeID: 1, ProcedureID: testProcP1, Status: common.ProcedureStateDone},
		{NodeID: 2, ProcedureID: testProcP2, Status: common.ProcedureStateRunning},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
	recorder := &recordingStatusClient{Client: fakeClient}
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: recorder}}
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
		Namespace: cluster.Namespace,
	}}

	// Desired 2 (old 3): node 1 is now a survivor and must be restored; node 2
	// is still draining.
	migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
	if err != nil {
		t.Fatalf("migrateScaleDownPodsWithMetaURL() error = %v, want nil", err)
	}
	if migrated {
		t.Fatal("migrateScaleDownPodsWithMetaURL() migrated = true, want false while node 2 is running")
	}

	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(restored, []uint64{1}) {
		t.Fatalf("restored schedulable nodes = %v, want [1]", restored)
	}
	if len(submitted) != 0 {
		t.Fatalf("submitted drains = %v, want none (node 2 already has a running procedure)", submitted)
	}

	// The removal of node 1's Done marker must be persisted; otherwise a later
	// scale-down reads the stale marker and skips draining the restored node.
	persisted := recorder.lastMigratingUpdate()
	want := []v1alpha1.DatanodeMigrateStatus{{NodeID: 2, ProcedureID: testProcP2, Status: common.ProcedureStateRunning}}
	if !reflect.DeepEqual(persisted, want) {
		t.Fatalf("persisted migrating status = %#v, want %#v (node 1 marker removed)", persisted, want)
	}
}

func TestScaleDownPodsRetainsRetainedMarkerWhenSchedulingRestoreFails(t *testing.T) {
	var (
		mu         sync.Mutex
		submitted  []uint64
		markCalls  []uint64
		markFailed = true
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			submitted = append(submitted, req.NodeID)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": fmt.Sprintf("p-%d", req.NodeID)})
		case testStatusEndpoint:
			procID := r.URL.Query().Get("procedure_id")
			switch procID {
			case testProcP1:
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 1004, "error": "Procedure not found: p-1"})
			case testProcP2:
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case testMarkSchedulableEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			markCalls = append(markCalls, req.NodeID)
			fail := markFailed
			mu.Unlock()
			if fail {
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "too many requests"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"node_id": req.NodeID, "schedulable": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled: true,
					Policy:  v1alpha1.MigrateRegionPolicyScatter,
				},
			},
		},
	}
	cluster.Status.Datanode.Migrating = []v1alpha1.DatanodeMigrateStatus{
		{NodeID: 1, ProcedureID: testProcP1, Status: common.ProcedureStateRunning},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
	recorder := &recordingStatusClient{Client: fakeClient}
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: recorder}}
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
		Namespace: cluster.Namespace,
	}}

	// Procedure p-1 is gone and mark-schedulable fails with 429. The marker
	// must be retained so the next reconcile retries scheduling restoration.
	_, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
	if err == nil {
		t.Fatal("first call error = nil, want scheduling restore error")
	}
	if proc, ok := d.getMigrateTracker(cluster).get(1); !ok || proc.status != migrateStatusRestorePending {
		t.Fatalf("tracker entry for node 1 = %#v (ok=%v), want retained RestorePending marker", proc, ok)
	}
	if persisted := recorder.lastMigratingUpdate(); len(persisted) != 1 || persisted[0].NodeID != 1 || persisted[0].Status != migrateStatusRestorePending {
		t.Fatalf("persisted migrating status = %#v, want node 1 RestorePending", persisted)
	}
	mu.Lock()
	if len(submitted) != 0 {
		mu.Unlock()
		t.Fatalf("submitted drains = %v, want none before node 1 is restored", submitted)
	}
	if !reflect.DeepEqual(markCalls, []uint64{1}) {
		mu.Unlock()
		t.Fatalf("mark-schedulable calls = %v, want [1]", markCalls)
	}
	markFailed = false
	mu.Unlock()

	// Clear the retry backoff and reconcile again: restoring scheduling must be
	// retried before node 2 is drained.
	cluster.Status.Datanode.MigrateRetryAt = nil
	cluster.Status.Datanode.MigrateFailures = 0

	migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
	if err != nil {
		t.Fatalf("second call error = %v, want nil", err)
	}
	if migrated {
		t.Fatal("second call migrated = true, want false while node 2 is running")
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(markCalls, []uint64{1, 1}) {
		t.Fatalf("mark-schedulable calls = %v, want [1 1]", markCalls)
	}
	if !reflect.DeepEqual(submitted, []uint64{2}) {
		t.Fatalf("submitted drains = %v, want [2] after restoring node 1", submitted)
	}
	if _, ok := d.getMigrateTracker(cluster).get(1); ok {
		t.Fatal("node 1 marker still present after successful scheduling restore")
	}
}

func TestScaleDownPodsRedrainsRestorePendingNodeWhenDepartingAgain(t *testing.T) {
	var (
		mu          sync.Mutex
		submitted   []uint64
		markCalls   []uint64
		node1Drains int
		p1Missing   bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			procID := fmt.Sprintf("p-%d", req.NodeID)
			mu.Lock()
			submitted = append(submitted, req.NodeID)
			if req.NodeID == 1 {
				node1Drains++
				if node1Drains == 2 {
					procID = testProcP1Fresh
				}
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID})
		case testStatusEndpoint:
			procID := r.URL.Query().Get("procedure_id")
			mu.Lock()
			p1Gone := p1Missing
			mu.Unlock()
			switch procID {
			case testProcP1:
				if p1Gone {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 1004, "error": "Procedure not found: p-1"})
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
			case testProcP1Fresh, testProcP2:
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		case testMarkSchedulableEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			markCalls = append(markCalls, req.NodeID)
			mu.Unlock()
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "too many requests"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled: true,
					Policy:  v1alpha1.MigrateRegionPolicyScatter,
				},
			},
		},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
	recorder := &recordingStatusClient{Client: fakeClient}
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: recorder}}
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
		Namespace: cluster.Namespace,
	}}

	// 3 -> 1: node 1 starts draining.
	if _, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL); err != nil {
		t.Fatalf("first call error = %v, want nil", err)
	}

	// Target changes to 2: node 1 becomes a survivor. Its procedure is gone and
	// mark-schedulable fails with 429, so RestorePending is persisted.
	mu.Lock()
	p1Missing = true
	mu.Unlock()
	if _, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL); err == nil {
		t.Fatal("second call error = nil, want scheduling restore error")
	}
	mu.Lock()
	if !reflect.DeepEqual(markCalls, []uint64{1}) {
		mu.Unlock()
		t.Fatalf("mark-schedulable calls = %v, want [1]", markCalls)
	}
	mu.Unlock()

	// Target changes back to 1 while node 1 is still RestorePending. The old
	// marker must not authorize skipping node 1; it must be drained fresh.
	cluster.Status.Datanode.MigrateRetryAt = nil
	cluster.Status.Datanode.MigrateFailures = 0
	migrated, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 1, 3, srv.URL)
	if err != nil {
		t.Fatalf("third call error = %v, want nil", err)
	}
	if migrated {
		t.Fatal("third call migrated = true, want false while node 1 fresh drain is running")
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(submitted, []uint64{1, 1}) {
		t.Fatalf("submitted drains = %v, want [1 1] (fresh drain for node 1)", submitted)
	}
	if proc, ok := d.getMigrateTracker(cluster).get(1); !ok || proc.procedureID != testProcP1Fresh {
		t.Fatalf("tracker entry for node 1 = %#v (ok=%v), want fresh procedure p-1-fresh", proc, ok)
	}
}

func TestScaleDownPodsPersistsRestorePendingBeforeSchedulingRestore(t *testing.T) {
	var mu sync.Mutex
	var restored []uint64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testStatusEndpoint:
			procID := r.URL.Query().Get("procedure_id")
			if procID == testProcP2 {
				_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": procID, "status": common.ProcedureStateRunning})
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case testDrainEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": fmt.Sprintf("p-%d", req.NodeID)})
		case testMarkSchedulableEndpoint:
			var req struct {
				NodeID uint64 `json:"node_id"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			restored = append(restored, req.NodeID)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"node_id": req.NodeID, "schedulable": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled: true,
					Policy:  v1alpha1.MigrateRegionPolicyScatter,
				},
			},
		},
	}
	cluster.Status.Datanode.Migrating = []v1alpha1.DatanodeMigrateStatus{
		{NodeID: 1, ProcedureID: testProcP1, Status: common.ProcedureStateDone},
		{NodeID: 2, ProcedureID: testProcP2, Status: common.ProcedureStateRunning},
	}
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
	recorder := &recordingStatusClient{Client: fakeClient, failUpdateAt: 2}
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: recorder}}
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name:      common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind),
		Namespace: cluster.Namespace,
	}}

	// Restoring node 1 succeeds, but the second status write (marker removal)
	// fails. The first write must already have persisted RestorePending so a
	// later scale-down cannot trust a stale Done marker.
	_, err := d.migrateScaleDownPodsWithMetaURL(context.Background(), cluster, sts, 2, 3, srv.URL)
	if err == nil {
		t.Fatal("call error = nil, want injected status write failure")
	}
	mu.Lock()
	defer mu.Unlock()
	if !reflect.DeepEqual(restored, []uint64{1}) {
		t.Fatalf("restored schedulable nodes = %v, want [1]", restored)
	}
	recorder.mu.Lock()
	updates := append([][]v1alpha1.DatanodeMigrateStatus(nil), recorder.migratingUpdates...)
	recorder.mu.Unlock()
	if len(updates) != 1 {
		t.Fatalf("status updates = %#v, want exactly the RestorePending update before the injected failure", updates)
	}
	if len(updates[0]) != 2 || updates[0][0].NodeID != 1 || updates[0][0].Status != migrateStatusRestorePending {
		t.Fatalf("first persisted update = %#v, want node 1 RestorePending", updates[0])
	}
}

func TestMigrateTrackerSnapshotSortedAndEmptyAfterReset(t *testing.T) {
	tracker := &migrateTracker{proc: map[uint64]migrateProc{}}
	tracker.reset([]v1alpha1.DatanodeMigrateStatus{
		{NodeID: 3, ProcedureID: "p3", Status: "Running"},
		{NodeID: 1, ProcedureID: "p1", Status: "Running"},
	}, []uint64{1, 3})

	got := tracker.snapshot()
	want := []v1alpha1.DatanodeMigrateStatus{
		{NodeID: 1, ProcedureID: "p1", Status: "Running"},
		{NodeID: 3, ProcedureID: "p3", Status: "Running"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("snapshot() = %#v, want %#v", got, want)
	}

	// Clearing the scope drops everything.
	tracker.reset(nil, nil)
	if got := tracker.snapshot(); len(got) != 0 {
		t.Fatalf("snapshot() after reset(nil, nil) = %#v, want empty", got)
	}
}

// Regression test for the scale-safety path in Apply: CreateObjectIfNotExist
// returns the existing object as an *unstructured.Unstructured, so the old
// StatefulSet must be re-fetched as a typed object. Scaling must not fail with
// "old object for statefulset ... is not a statefulset".
func TestApplyScaleUpReFetchesTypedStatefulSet(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))},
			},
		},
	}

	oldSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: `{"replicas":1}`},
		},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(1))},
	}

	newSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: `{"replicas":2}`},
		},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(2))},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster, oldSts).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	err := d.Apply(context.Background(), cluster, []client.Object{newSts})
	if !errors.Is(err, deployer.ErrSyncNotReady) {
		t.Fatalf("Apply() error = %v, want ErrSyncNotReady", err)
	}

	got := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(newSts), got); err != nil {
		t.Fatalf("get statefulset: %v", err)
	}
	if got.Spec.Replicas == nil || *got.Spec.Replicas != 2 {
		t.Fatalf("statefulset replicas = %v, want 2", got.Spec.Replicas)
	}
}

// Regression test for the Rotate rolling upgrade: while waiting for the current
// pod to restart with the new revision, Apply must still patch the StatefulSet
// so the rolling update partition is lowered. Otherwise the partition never
// moves and the pod never restarts.
func TestApplyRotateUpgradePatchesPartition(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled:   true,
					Policy:    v1alpha1.MigrateRegionPolicyRotate,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
				},
			},
		},
	}
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseUpgrade,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	oldSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: `{"replicas":3,"partition":3}`},
		},
		Spec: appsv1.StatefulSetSpec{
			Replicas: ptr.To(int32(3)),
			UpdateStrategy: appsv1.StatefulSetUpdateStrategy{
				Type: appsv1.RollingUpdateStatefulSetStrategyType,
				RollingUpdate: &appsv1.RollingUpdateStatefulSetStrategy{
					Partition: ptr.To(int32(3)),
				},
			},
		},
	}

	newSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: `{"replicas":3,"partition":2}`},
		},
		Spec: appsv1.StatefulSetSpec{
			Replicas: ptr.To(int32(3)),
			UpdateStrategy: appsv1.StatefulSetUpdateStrategy{
				Type: appsv1.RollingUpdateStatefulSetStrategyType,
				RollingUpdate: &appsv1.RollingUpdateStatefulSetStrategy{
					Partition: ptr.To(int32(2)),
				},
			},
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster, oldSts).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	err := d.Apply(context.Background(), cluster, []client.Object{newSts})
	if !errors.Is(err, deployer.ErrSyncNotReady) {
		t.Fatalf("Apply() error = %v, want ErrSyncNotReady", err)
	}

	got := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(newSts), got); err != nil {
		t.Fatalf("get statefulset: %v", err)
	}
	if got.Spec.UpdateStrategy.RollingUpdate == nil || got.Spec.UpdateStrategy.RollingUpdate.Partition == nil || *got.Spec.UpdateStrategy.RollingUpdate.Partition != 2 {
		t.Fatalf("statefulset partition = %v, want 2", got.Spec.UpdateStrategy.RollingUpdate)
	}
}

func TestAutoTempGroupSpec(t *testing.T) {
	withRotate := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled:   true,
					Policy:    v1alpha1.MigrateRegionPolicyRotate,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
				},
			},
		},
	}
	withRotate.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhasePrepareTemp,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	withScatter := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{Enabled: true}},
		},
	}

	temp := autoTempGroupSpec(withRotate)
	if temp == nil {
		t.Fatal("autoTempGroupSpec() = nil, want temp group")
	}
	if temp.GetName() != tempDatanodeGroupName {
		t.Fatalf("temp group name = %q, want temp", temp.GetName())
	}
	if temp.GetReplicas() == nil || *temp.GetReplicas() != 1 {
		t.Fatalf("temp group replicas = %v, want 1", temp.GetReplicas())
	}

	if got := autoTempGroupSpec(withScatter); got != nil {
		t.Fatalf("autoTempGroupSpec(scatter) = %v, want nil", got)
	}

	// Rotate without an in-progress rolling upgrade should not generate the temp
	// group; it is created on demand and deleted after completion.
	withRotate.Status.Datanode.MigrateRegion = nil
	if got := autoTempGroupSpec(withRotate); got != nil {
		t.Fatalf("autoTempGroupSpec(rotate, no rolling upgrade) = %v, want nil", got)
	}
}

func TestMigrateRegionPolicyPreservesInFlightStrategy(t *testing.T) {
	spec := func(policy v1alpha1.MigrateRegionPolicy) *v1alpha1.DatanodeSpec {
		return &v1alpha1.DatanodeSpec{
			MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
				Enabled: true,
				Policy:  policy,
			},
		}
	}

	t.Run("new rollout uses the spec default", func(t *testing.T) {
		if got := migrateRegionPolicy(spec(""), nil); got != v1alpha1.MigrateRegionPolicyRotate {
			t.Fatalf("migrateRegionPolicy() = %q, want rotate", got)
		}
		if got := migrateRegionPolicy(spec(v1alpha1.MigrateRegionPolicyScatter), nil); got != v1alpha1.MigrateRegionPolicyScatter {
			t.Fatalf("migrateRegionPolicy() = %q, want scatter", got)
		}
	})

	t.Run("in-flight rotate rollout stays rotate", func(t *testing.T) {
		ru := &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhaseMigrate, Policy: v1alpha1.MigrateRegionPolicyRotate}
		if got := migrateRegionPolicy(spec(""), ru); got != v1alpha1.MigrateRegionPolicyRotate {
			t.Fatalf("migrateRegionPolicy() = %q, want rotate", got)
		}
	})

	t.Run("in-flight scatter rollout stays scatter", func(t *testing.T) {
		ru := &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhaseMigrate, Policy: v1alpha1.MigrateRegionPolicyScatter}
		if got := migrateRegionPolicy(spec(""), ru); got != v1alpha1.MigrateRegionPolicyScatter {
			t.Fatalf("migrateRegionPolicy() = %q, want scatter", got)
		}
	})

	t.Run("legacy rollout with empty policy is scatter", func(t *testing.T) {
		// Started before DatanodeMigrateRegion.Policy existed under the old
		// Scatter default, with no explicit rotate spec policy.
		ru := &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhaseMigrate}
		if got := migrateRegionPolicy(spec(""), ru); got != v1alpha1.MigrateRegionPolicyScatter {
			t.Fatalf("migrateRegionPolicy() = %q, want scatter", got)
		}
	})

	t.Run("legacy explicit rotate with rotate-only phase stays rotate", func(t *testing.T) {
		// The previous operator supported explicit rotate but wrote no status
		// policy; PrepareTemp is a rotate-only phase.
		ru := &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhasePrepareTemp}
		if got := migrateRegionPolicy(spec(""), ru); got != v1alpha1.MigrateRegionPolicyRotate {
			t.Fatalf("migrateRegionPolicy() = %q, want rotate", got)
		}
	})

	t.Run("legacy explicit rotate with migrate phase honors rotate spec", func(t *testing.T) {
		ru := &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhaseMigrate}
		if got := migrateRegionPolicy(spec(v1alpha1.MigrateRegionPolicyRotate), ru); got != v1alpha1.MigrateRegionPolicyRotate {
			t.Fatalf("migrateRegionPolicy() = %q, want rotate", got)
		}
	})
}

func TestAutoTempGroupSpecLegacyScatterRollout(t *testing.T) {
	// A cluster that never set a policy now defaults to Rotate (via the getter)
	// and has its temp group defaulted, but an in-flight rollout started before
	// the Policy field existed (empty policy) must not generate a temp group.
	cluster := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled:   true,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
				},
			},
		},
	}
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
	}

	if got := autoTempGroupSpec(cluster); got != nil {
		t.Fatalf("autoTempGroupSpec() = %v, want nil for a legacy Scatter rollout", got)
	}
}

func TestAutoTempGroupSpecActiveRotationKeepsTempGroup(t *testing.T) {
	// An in-flight rotation recorded as Rotate must keep its temp target even if
	// the spec policy is changed to Scatter mid-rollout; the new Scatter setting
	// only applies to the next rollout.
	cluster := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled:   true,
					Policy:    v1alpha1.MigrateRegionPolicyScatter,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
				},
			},
		},
	}
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	if got := autoTempGroupSpec(cluster); got == nil {
		t.Fatal("autoTempGroupSpec() = nil, want temp group for the active rotation")
	}
}

func TestAutoTempGroupSpecTemplateOverride(t *testing.T) {
	cluster := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{
					Replicas: ptr.To(int32(3)),
					Template: &v1alpha1.PodTemplateSpec{
						MainContainer: &v1alpha1.MainContainerSpec{
							Image: "greptime/greptimedb:formal",
						},
						Annotations: map[string]string{"app": "datanode", "keep": "yes"},
					},
				},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled: true,
					Policy:  v1alpha1.MigrateRegionPolicyRotate,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{
						PodTemplateSpec: v1alpha1.PodTemplateSpec{
							MainContainer: &v1alpha1.MainContainerSpec{
								Image: "greptime/greptimedb:temp",
							},
							Annotations: map[string]string{"app": tempDatanodeGroupName},
						},
					},
				},
			},
		},
	}
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhasePrepareTemp,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	temp := autoTempGroupSpec(cluster)
	if temp == nil {
		t.Fatal("autoTempGroupSpec() = nil, want temp group")
	}
	if temp.Template == nil || temp.Template.MainContainer == nil {
		t.Fatal("temp group template is nil")
	}
	if temp.Template.MainContainer.Image != "greptime/greptimedb:temp" {
		t.Fatalf("temp group main image = %q, want temp image", temp.Template.MainContainer.Image)
	}
	if temp.Template.Annotations["app"] != tempDatanodeGroupName {
		t.Fatalf("temp group annotation app = %q, want temp", temp.Template.Annotations["app"])
	}
	if temp.Template.Annotations["keep"] != "yes" {
		t.Fatalf("temp group annotation keep = %q, want yes (inherited from formal template)", temp.Template.Annotations["keep"])
	}
}

func TestAutoTempGroupSpecStorageOverride(t *testing.T) {
	cluster := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				Storage: &v1alpha1.DatanodeStorageSpec{
					DataHome: "/data/greptimedb",
					FileStorage: &v1alpha1.FileStorage{
						Name:                "datanode",
						StorageSize:         "10Gi",
						MountPath:           "/data/greptimedb",
						StorageRetainPolicy: v1alpha1.StorageRetainPolicyTypeRetain,
					},
				},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled: true,
					Policy:  v1alpha1.MigrateRegionPolicyRotate,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{
						FileStorage: &v1alpha1.FileStorage{
							StorageSize: "5Gi",
						},
					},
				},
			},
		},
	}
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhasePrepareTemp,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	temp := autoTempGroupSpec(cluster)
	if temp == nil {
		t.Fatal("autoTempGroupSpec() = nil, want temp group")
	}
	if temp.Storage == nil || temp.Storage.FileStorage == nil {
		t.Fatal("temp group storage is nil")
	}
	if temp.Storage.FileStorage.StorageSize != "5Gi" {
		t.Fatalf("temp group storage size = %q, want 5Gi", temp.Storage.FileStorage.StorageSize)
	}
	if temp.Storage.FileStorage.Name != "datanode" {
		t.Fatalf("temp group storage name = %q, want datanode (inherited from formal storage)", temp.Storage.FileStorage.Name)
	}
	if temp.Storage.DataHome != "/data/greptimedb" {
		t.Fatalf("temp group data home = %q, want /data/greptimedb (inherited from formal storage)", temp.Storage.DataHome)
	}
}

func TestAutoTempGroupSpecStoragePointerOverride(t *testing.T) {
	newCluster := func(formal, temp *v1alpha1.FileStorage) *v1alpha1.GreptimeDBCluster {
		cluster := &v1alpha1.GreptimeDBCluster{
			Spec: v1alpha1.GreptimeDBClusterSpec{
				Datanode: &v1alpha1.DatanodeSpec{
					ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
					Storage: &v1alpha1.DatanodeStorageSpec{
						FileStorage: formal,
					},
					MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
						Enabled: true,
						Policy:  v1alpha1.MigrateRegionPolicyRotate,
						TempGroup: &v1alpha1.TempDatanodeGroupSpec{
							FileStorage: temp,
						},
					},
				},
			},
		}
		cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
			Ordinal: 2,
			Phase:   v1alpha1.DatanodeMigrateRegionPhasePrepareTemp,
			Policy:  v1alpha1.MigrateRegionPolicyRotate,
		}
		return cluster
	}

	t.Run("useEmptyDir false overrides formal true", func(t *testing.T) {
		cluster := newCluster(
			&v1alpha1.FileStorage{Name: "datanode", UseEmptyDir: ptr.To(true)},
			&v1alpha1.FileStorage{UseEmptyDir: ptr.To(false)},
		)
		temp := autoTempGroupSpec(cluster)
		if temp == nil || temp.Storage == nil || temp.Storage.FileStorage == nil {
			t.Fatal("temp group storage is nil")
		}
		if temp.Storage.FileStorage.IsUseEmptyDir() {
			t.Fatal("temp group useEmptyDir = true, want false (explicit override)")
		}
	})

	t.Run("storageClassName empty overrides formal value", func(t *testing.T) {
		cluster := newCluster(
			&v1alpha1.FileStorage{Name: "datanode", StorageClassName: ptr.To("fast")},
			&v1alpha1.FileStorage{StorageClassName: ptr.To("")},
		)
		temp := autoTempGroupSpec(cluster)
		if temp == nil || temp.Storage == nil || temp.Storage.FileStorage == nil {
			t.Fatal("temp group storage is nil")
		}
		if temp.Storage.FileStorage.StorageClassName == nil || *temp.Storage.FileStorage.StorageClassName != "" {
			t.Fatalf("temp group storageClassName = %v, want empty string (explicit override)", temp.Storage.FileStorage.StorageClassName)
		}
	})
}

func TestGeneratePVCsSkipsOnlyDatanodeClaimForEmptyDir(t *testing.T) {
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(1))},
				Storage: &v1alpha1.DatanodeStorageSpec{
					FileStorage: &v1alpha1.FileStorage{
						Name:        "datanode",
						UseEmptyDir: ptr.To(true),
					},
				},
			},
			WALProvider: &v1alpha1.WALProviderSpec{
				RaftEngineWAL: &v1alpha1.RaftEngineWAL{
					FileStorage: &v1alpha1.FileStorage{Name: "wal", StorageSize: "10Gi"},
				},
			},
			ObjectStorageProvider: &v1alpha1.ObjectStorageProviderSpec{
				Cache: &v1alpha1.CacheStorage{
					FileStorage: &v1alpha1.FileStorage{Name: "cache", StorageSize: "10Gi"},
				},
			},
		},
	}

	b := &datanodeBuilder{CommonBuilder: &CommonBuilder{Cluster: cluster}}
	claims := b.generatePVCs(cluster.GetDatanode())

	if len(claims) != 2 {
		t.Fatalf("expected 2 claims (WAL + cache) with emptyDir data, got %d", len(claims))
	}
	names := map[string]bool{}
	for _, c := range claims {
		names[c.Name] = true
	}
	if names["datanode"] {
		t.Fatal("datanode claim should be skipped when useEmptyDir is true")
	}
	if !names["wal"] {
		t.Fatal("WAL claim should still be created when the datanode data uses emptyDir")
	}
	if !names["cache"] {
		t.Fatal("cache claim should still be created when the datanode data uses emptyDir")
	}
}

func TestIsOldPodRestartIgnoresDefaultedFieldRefAPIVersion(t *testing.T) {
	makeSts := func(fieldRefAPIVersion string) *appsv1.StatefulSet {
		return &appsv1.StatefulSet{
			Spec: appsv1.StatefulSetSpec{
				Template: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						InitContainers: []corev1.Container{{Name: "initializer", Image: "init:v1"}},
						Containers: []corev1.Container{{
							Name:  "main",
							Image: "db:v1",
							Env: []corev1.EnvVar{{
								Name: "POD_IP",
								ValueFrom: &corev1.EnvVarSource{
									FieldRef: &corev1.ObjectFieldSelector{
										APIVersion: fieldRefAPIVersion,
										FieldPath:  "status.podIP",
									},
								},
							}},
						}},
					},
				},
			},
		}
	}

	d := &DatanodeDeployer{}
	// The API server defaults FieldRef.APIVersion to "v1" on the persisted old
	// object; the builder now also sets it explicitly, so the two must compare
	// equal (no pod restart).
	if d.isOldPodRestart(*makeSts("v1"), *makeSts("v1")) {
		t.Fatal("isOldPodRestart() = true for matching defaulted env, want false")
	}

	// Regression guard: without the explicit "v1" in the builder, the old
	// defaulted object would always look different and trigger a restart.
	if !d.isOldPodRestart(*makeSts(""), *makeSts("v1")) {
		t.Fatal("isOldPodRestart() = false for missing FieldRef.APIVersion, want true")
	}
}

func TestIsOldPodRestartUsesLastAppliedTemplate(t *testing.T) {
	makeSts := func(template corev1.PodTemplateSpec) *appsv1.StatefulSet {
		spec := appsv1.StatefulSetSpec{Template: template}
		data, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		return &appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{
				Annotations: map[string]string{deployer.LastAppliedResourceSpec: string(data)},
			},
			Spec: spec,
		}
	}

	base := func() corev1.PodTemplateSpec {
		return corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{"e2e.greptime.io/rolling": "v1"}},
			Spec: corev1.PodSpec{
				InitContainers: []corev1.Container{{Name: "initializer", Image: "init:v1"}},
				Containers:     []corev1.Container{{Name: "main", Image: "db:v1"}},
			},
		}
	}

	d := &DatanodeDeployer{}

	t.Run("identical templates do not restart", func(t *testing.T) {
		if d.isOldPodRestart(*makeSts(base()), *makeSts(base())) {
			t.Fatal("isOldPodRestart() = true for identical templates, want false")
		}
	})

	// The following three fields are not compared by the legacy selective
	// fallback; the last-applied-template comparison must catch them.
	t.Run("lifecycle change restarts", func(t *testing.T) {
		new := base()
		new.Spec.Containers[0].Lifecycle = &corev1.Lifecycle{
			PreStop: &corev1.LifecycleHandler{Exec: &corev1.ExecAction{Command: []string{"sleep", "5"}}},
		}
		if !d.isOldPodRestart(*makeSts(new), *makeSts(base())) {
			t.Fatal("isOldPodRestart() = false for lifecycle change, want true")
		}
	})

	t.Run("securityContext change restarts", func(t *testing.T) {
		new := base()
		new.Spec.Containers[0].SecurityContext = &corev1.SecurityContext{RunAsUser: ptr.To(int64(1000))}
		if !d.isOldPodRestart(*makeSts(new), *makeSts(base())) {
			t.Fatal("isOldPodRestart() = false for securityContext change, want true")
		}
	})

	t.Run("volume change restarts", func(t *testing.T) {
		new := base()
		new.Spec.Volumes = append(new.Spec.Volumes, corev1.Volume{
			Name:         "extra",
			VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}},
		})
		if !d.isOldPodRestart(*makeSts(new), *makeSts(base())) {
			t.Fatal("isOldPodRestart() = false for volume change, want true")
		}
	})
}

func TestMigrateRegionPartition(t *testing.T) {
	tests := []struct {
		name string
		ru   *v1alpha1.DatanodeMigrateRegion
		want *int32
	}{
		{name: "no rotation", ru: nil, want: nil},
		{name: "prepare temp ordinal 2", ru: &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhasePrepareTemp}, want: ptr.To(int32(3))},
		{name: "migrate highest ordinal 2", ru: &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhaseMigrate}, want: ptr.To(int32(3))},
		{name: "upgrade ordinal 2", ru: &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhaseUpgrade}, want: ptr.To(int32(2))},
		{name: "migrate ordinal 0", ru: &v1alpha1.DatanodeMigrateRegion{Ordinal: 0, Phase: v1alpha1.DatanodeMigrateRegionPhaseMigrate}, want: ptr.To(int32(1))},
		{name: "temp phase", ru: &v1alpha1.DatanodeMigrateRegion{Ordinal: -1, Phase: v1alpha1.DatanodeMigrateRegionPhaseMigrate}, want: ptr.To(int32(0))},
		{name: "cleanup phase", ru: &v1alpha1.DatanodeMigrateRegion{Ordinal: -1, Phase: v1alpha1.DatanodeMigrateRegionPhaseCleanup}, want: ptr.To(int32(0))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cluster := &v1alpha1.GreptimeDBCluster{}
			cluster.Status.Datanode.MigrateRegion = tt.ru
			got := migrateRegionPartition(cluster)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("migrateRegionPartition() = %v, want nil", *got)
				}
				return
			}
			if got == nil || *got != *tt.want {
				t.Fatalf("migrateRegionPartition() = %v, want %v", got, *tt.want)
			}
		})
	}
}

func TestDatanodeSpecGroups(t *testing.T) {
	withSingle := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
			},
		},
	}

	groups := datanodeSpecGroups(withSingle)
	if len(groups) != 1 || groups[0].spec != withSingle.Spec.Datanode || groups[0].groupID != nil {
		t.Fatalf("datanodeSpecGroups(single) = %#v, want the single spec with nil groupID", groups)
	}

	withRotate := withSingle.DeepCopy()
	withRotate.Spec.Datanode.MigrateRegionBeforeTermination = &v1alpha1.MigrateRegionBeforeTerminationSpec{
		Enabled:   true,
		Policy:    v1alpha1.MigrateRegionPolicyRotate,
		TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
	}
	withRotate.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{Ordinal: 2, Phase: v1alpha1.DatanodeMigrateRegionPhasePrepareTemp, Policy: v1alpha1.MigrateRegionPolicyRotate}

	groups = datanodeSpecGroups(withRotate)
	if len(groups) != 2 {
		t.Fatalf("datanodeSpecGroups(rotate) len = %d, want 2", len(groups))
	}
	if groups[0].spec.GetName() != tempDatanodeGroupName || groups[0].groupID == nil || *groups[0].groupID != tempGroupID {
		t.Fatalf("datanodeSpecGroups(rotate)[0] = %#v, want temp group first", groups[0])
	}
	if groups[1].spec != withRotate.Spec.Datanode || groups[1].groupID != nil {
		t.Fatalf("datanodeSpecGroups(rotate)[1] = %#v, want formal spec with nil groupID", groups[1])
	}

	withGroups := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			DatanodeGroups: []*v1alpha1.DatanodeSpec{
				{Name: "read", ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))}},
				{Name: "write", ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))}},
			},
		},
	}

	groups = datanodeSpecGroups(withGroups)
	if len(groups) != 2 {
		t.Fatalf("datanodeSpecGroups(groups) len = %d, want 2", len(groups))
	}
	for i, group := range groups {
		if group.groupID == nil || *group.groupID != int32(i) {
			t.Fatalf("datanodeSpecGroups(groups)[%d].groupID = %v, want %d", i, group.groupID, i)
		}
	}
}

func TestCleanUpPreservesExplicitTempDatanodeGroupPVC(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			DatanodeGroups: []*v1alpha1.DatanodeSpec{
				{
					Name:          "temp",
					ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(1))},
					Storage: &v1alpha1.DatanodeStorageSpec{
						FileStorage: &v1alpha1.FileStorage{
							Name:                "datanode",
							StorageRetainPolicy: v1alpha1.StorageRetainPolicyTypeRetain,
						},
					},
				},
			},
		},
	}

	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "datanode-c-datanode-temp-0",
			Namespace: "default",
			Labels:    map[string]string{constant.GreptimeDBComponentName: "c-datanode-temp"},
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster, pvc).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	if err := d.CleanUp(context.Background(), cluster); err != nil {
		t.Fatalf("CleanUp() error = %v", err)
	}

	got := new(corev1.PersistentVolumeClaim)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(pvc), got); err != nil {
		t.Fatalf("explicitly configured 'temp' datanode group PVC should survive CleanUp, got error: %v", err)
	}
}

func TestCleanUpWithFormalEmptyDirRetainsTempGroupPVCByDefault(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				Storage: &v1alpha1.DatanodeStorageSpec{
					FileStorage: &v1alpha1.FileStorage{
						Name:        "datanode",
						UseEmptyDir: ptr.To(true),
					},
				},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled:   true,
					Policy:    v1alpha1.MigrateRegionPolicyRotate,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
				},
			},
		},
	}
	// A rotation actually started, so the temp group was created.
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 0,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
	}

	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "datanode-c-datanode-temp-0",
			Namespace: "default",
			Labels:    map[string]string{constant.GreptimeDBComponentName: "c-datanode-temp"},
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster, pvc).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	if err := d.CleanUp(context.Background(), cluster); err != nil {
		t.Fatalf("CleanUp() error = %v", err)
	}

	got := new(corev1.PersistentVolumeClaim)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(pvc), got); err != nil {
		t.Fatalf("temp group PVC should be retained by CleanUp under the default Retain policy, got error: %v", err)
	}
}

func TestAutoTempGroupSpecNilDuringCleanup(t *testing.T) {
	cluster := &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled:   true,
					Policy:    v1alpha1.MigrateRegionPolicyRotate,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
				},
			},
		},
	}

	// Cleanup phase: the temp group must not be generated again so a retried
	// deleteTempGroup cannot be undone by a recreated StatefulSet.
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: -1,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseCleanup,
	}
	if got := autoTempGroupSpec(cluster); got != nil {
		t.Fatalf("autoTempGroupSpec() during Cleanup = %v, want nil", got)
	}

	// Temp migrate phase: the temp group must still be generated.
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: -1,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}
	if got := autoTempGroupSpec(cluster); got == nil {
		t.Fatal("autoTempGroupSpec() during temp migrate = nil, want temp group")
	}
}

func TestCleanUpPreservesFormalTempDatanodePVC(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				Name:          "temp",
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(1))},
				Storage: &v1alpha1.DatanodeStorageSpec{
					FileStorage: &v1alpha1.FileStorage{
						Name:                "datanode",
						StorageRetainPolicy: v1alpha1.StorageRetainPolicyTypeRetain,
					},
				},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled:   true,
					Policy:    v1alpha1.MigrateRegionPolicyRotate,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
				},
			},
		},
	}

	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "datanode-c-datanode-temp-0",
			Namespace: "default",
			Labels:    map[string]string{constant.GreptimeDBComponentName: "c-datanode-temp"},
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster, pvc).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	if err := d.CleanUp(context.Background(), cluster); err != nil {
		t.Fatalf("CleanUp() error = %v", err)
	}

	got := new(corev1.PersistentVolumeClaim)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(pvc), got); err != nil {
		t.Fatalf("formal datanode 'temp' Retain PVC should survive CleanUp when no rotation started, got error: %v", err)
	}
}

func TestCleanUpRetainsTempPVCWhenRotateRemovedMidUpgrade(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				Storage: &v1alpha1.DatanodeStorageSpec{
					FileStorage: &v1alpha1.FileStorage{Name: "datanode"},
				},
			},
		},
	}
	// Rotate was removed from the spec, but the in-progress upgrade is still
	// recorded in status.
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 0,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
	}

	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "datanode-c-datanode-temp-0",
			Namespace: "default",
			Labels:    map[string]string{constant.GreptimeDBComponentName: "c-datanode-temp"},
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster, pvc).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	if err := d.CleanUp(context.Background(), cluster); err != nil {
		t.Fatalf("CleanUp() error = %v", err)
	}

	got := new(corev1.PersistentVolumeClaim)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(pvc), got); err != nil {
		t.Fatalf("temp PVC should be retained by CleanUp under the default Retain policy even if Rotate was removed, got error: %v", err)
	}
}

func TestMigrateRetryDelay(t *testing.T) {
	t.Run("transient grows and caps", func(t *testing.T) {
		want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second}
		for i, w := range want {
			if got := common.MigrateRetryDelay(int32(i+1), common.MigrateErrorTransient); got != w {
				t.Fatalf("MigrateRetryDelay(%d) = %s, want %s", i+1, got, w)
			}
		}
		// 16s*2 = 32s > cap(30s), so the delay is capped.
		if got := common.MigrateRetryDelay(6, common.MigrateErrorTransient); got != common.MigrateRetryTransientCap {
			t.Fatalf("MigrateRetryDelay(6) = %s, want cap %s", got, common.MigrateRetryTransientCap)
		}
	})

	t.Run("failed starts longer and doubles", func(t *testing.T) {
		if got := common.MigrateRetryDelay(1, common.MigrateErrorFailed); got != common.MigrateRetryFailedBase {
			t.Fatalf("MigrateRetryDelay(1) = %s, want %s", got, common.MigrateRetryFailedBase)
		}
		if got := common.MigrateRetryDelay(2, common.MigrateErrorFailed); got != 2*common.MigrateRetryFailedBase {
			t.Fatalf("MigrateRetryDelay(2) = %s, want %s", got, 2*common.MigrateRetryFailedBase)
		}
	})

	t.Run("zero failures uses the base delay", func(t *testing.T) {
		if got := common.MigrateRetryDelay(0, common.MigrateErrorTransient); got != common.MigrateRetryTransientBase {
			t.Fatalf("MigrateRetryDelay(0) = %s, want %s", got, common.MigrateRetryTransientBase)
		}
	})
}

func TestRetryMigrate(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	newCluster := func() *v1alpha1.GreptimeDBCluster {
		return &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}
	}
	newDeployer := func(cluster *v1alpha1.GreptimeDBCluster) *DatanodeDeployer {
		fakeClient := fake.NewClientBuilder().
			WithScheme(scheme).
			WithObjects(cluster).
			WithStatusSubresource(&v1alpha1.GreptimeDBCluster{}).
			Build()
		return &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}
	}

	t.Run("transient error wraps with short backoff", func(t *testing.T) {
		cluster := newCluster()
		d := newDeployer(cluster)
		err := d.retryMigrate(context.Background(), cluster, errors.New("connection reset"))
		var retryErr *deployer.RetryError
		if !errors.As(err, &retryErr) {
			t.Fatalf("retryMigrate() = %v, want *deployer.RetryError", err)
		}
		if retryErr.After != common.MigrateRetryTransientBase {
			t.Fatalf("retryErr.After = %s, want %s", retryErr.After, common.MigrateRetryTransientBase)
		}
	})

	t.Run("failed error wraps with longer backoff", func(t *testing.T) {
		cluster := newCluster()
		d := newDeployer(cluster)
		err := d.retryMigrate(context.Background(), cluster, common.ErrDatanodeMigrateFailed)
		var retryErr *deployer.RetryError
		if !errors.As(err, &retryErr) {
			t.Fatalf("retryMigrate() = %v, want *deployer.RetryError", err)
		}
		if retryErr.After != common.MigrateRetryFailedBase {
			t.Fatalf("retryErr.After = %s, want %s", retryErr.After, common.MigrateRetryFailedBase)
		}
	})

	t.Run("counter and deadline persist across a new deployer (restart-safe)", func(t *testing.T) {
		cluster := newCluster()
		cluster.Status.Datanode.MigrateFailures = 2
		d := newDeployer(cluster)

		err := d.retryMigrate(context.Background(), cluster, common.ErrDatanodeMigrateFailed)
		var retryErr *deployer.RetryError
		if !errors.As(err, &retryErr) {
			t.Fatalf("retryMigrate() = %v, want *deployer.RetryError", err)
		}
		if retryErr.After != common.MigrateRetryDelay(3, common.MigrateErrorFailed) {
			t.Fatalf("retryErr.After = %s, want %s", retryErr.After, common.MigrateRetryDelay(3, common.MigrateErrorFailed))
		}

		// Fetch the persisted state into a fresh object rather than trusting the
		// in-memory cluster.
		got := new(v1alpha1.GreptimeDBCluster)
		if err := d.Get(context.Background(), client.ObjectKeyFromObject(cluster), got); err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if got.Status.Datanode.MigrateFailures != 3 {
			t.Fatalf("persisted MigrateFailures = %d, want 3", got.Status.Datanode.MigrateFailures)
		}
		if got.Status.Datanode.MigrateRetryAt == nil {
			t.Fatal("persisted MigrateRetryAt is nil")
		}

		// A fresh deployer (simulating a restart) must continue from the
		// persisted counter.
		d2 := newDeployer(got)
		err = d2.retryMigrate(context.Background(), got, common.ErrDatanodeMigrateFailed)
		if !errors.As(err, &retryErr) {
			t.Fatalf("retryMigrate() after restart = %v, want *deployer.RetryError", err)
		}
		if retryErr.After != common.MigrateRetryDelay(4, common.MigrateErrorFailed) {
			t.Fatalf("retryErr.After after restart = %s, want %s", retryErr.After, common.MigrateRetryDelay(4, common.MigrateErrorFailed))
		}
	})

	t.Run("retry deadline gates the next attempt", func(t *testing.T) {
		cluster := newCluster()
		cluster.Status.Datanode.MigrateRetryAt = ptr.To(metav1.NewTime(time.Now().Add(time.Minute)))
		d := newDeployer(cluster)
		if got := d.migrateRetryDelay(cluster); got <= 0 {
			t.Fatalf("migrateRetryDelay() = %s, want > 0 before the deadline", got)
		}
		cluster.Status.Datanode.MigrateRetryAt = nil
		if got := d.migrateRetryDelay(cluster); got != 0 {
			t.Fatalf("migrateRetryDelay() = %s, want 0 when no deadline is set", got)
		}
	})

	t.Run("deadline survives a JSON round-trip without shrinking", func(t *testing.T) {
		cluster := newCluster()
		d := newDeployer(cluster)
		before := time.Now()
		if err := d.retryMigrate(context.Background(), cluster, common.ErrDatanodeMigrateFailed); err == nil {
			t.Fatal("retryMigrate() error = nil, want *deployer.RetryError")
		}

		// metav1.Time drops fractional seconds on JSON serialization, so verify
		// the round-tripped deadline is not earlier than before + base delay.
		data, err := json.Marshal(cluster.Status.Datanode)
		if err != nil {
			t.Fatalf("json.Marshal() error = %v", err)
		}
		var roundTripped v1alpha1.DatanodeStatus
		if err := json.Unmarshal(data, &roundTripped); err != nil {
			t.Fatalf("json.Unmarshal() error = %v", err)
		}
		if roundTripped.MigrateRetryAt == nil {
			t.Fatal("round-tripped MigrateRetryAt is nil")
		}
		if want := before.Add(common.MigrateRetryFailedBase); roundTripped.MigrateRetryAt.Time.Before(want) {
			t.Fatalf("round-tripped deadline %v is earlier than %v", roundTripped.MigrateRetryAt.Time, want)
		}
	})

	t.Run("non-retryable errors pass through unchanged", func(t *testing.T) {
		cluster := newCluster()
		d := newDeployer(cluster)
		for _, in := range []error{nil, common.ErrDatanodeMigrateUnsupported, common.ErrDatanodeMigrateRunning, common.ErrDatanodeMigrateRejected, deployer.ErrMigrateInProgress} {
			if got := d.retryMigrate(context.Background(), cluster, in); got != in {
				t.Fatalf("retryMigrate(%v) = %v, want unchanged", in, got)
			}
		}
	})
}

func TestMigrateNodeFailedWrapsRetryError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": "p1", "status": "Failed", "error": "boom"})
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}
	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster).
		WithStatusSubresource(&v1alpha1.GreptimeDBCluster{}).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}
	tracker := &migrateTracker{proc: map[uint64]migrateProc{7: {procedureID: "p1"}}}

	migrated, err := d.migrateNode(context.Background(), cluster, srv.URL, tracker, 7, nil)
	if migrated {
		t.Fatal("migrateNode() migrated = true, want false")
	}
	if !errors.Is(err, common.ErrDatanodeMigrateFailed) {
		t.Fatalf("migrateNode() error = %v, want ErrDatanodeMigrateFailed", err)
	}
	var retryErr *deployer.RetryError
	if !errors.As(err, &retryErr) {
		t.Fatalf("migrateNode() error = %v, want *deployer.RetryError", err)
	}
	if retryErr.After != common.MigrateRetryFailedBase {
		t.Fatalf("retryErr.After = %s, want %s", retryErr.After, common.MigrateRetryFailedBase)
	}
	if proc, ok := tracker.get(7); !ok || proc.status != migrateStatusRestorePending {
		t.Fatalf("tracker entry = %#v (ok=%v), want RestorePending marker", proc, ok)
	}
}

func TestMigrateNodeHonorsDeadlineBeforePolling(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}
	cluster.Status.Datanode.MigrateRetryAt = ptr.To(metav1.NewTime(time.Now().Add(time.Minute)))

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster).
		WithStatusSubresource(&v1alpha1.GreptimeDBCluster{}).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	// A tracked procedure forces the poll path; the deadline must gate it too.
	tracker := &migrateTracker{proc: map[uint64]migrateProc{7: {procedureID: "p1"}}}

	migrated, err := d.migrateNode(context.Background(), cluster, srv.URL, tracker, 7, nil)
	if migrated {
		t.Fatal("migrateNode() migrated = true, want false")
	}
	var retryErr *deployer.RetryError
	if !errors.As(err, &retryErr) {
		t.Fatalf("migrateNode() error = %v, want *deployer.RetryError", err)
	}
	if retryErr.After <= 0 {
		t.Fatalf("retryErr.After = %s, want > 0", retryErr.After)
	}
	if calls != 0 {
		t.Fatalf("metasrv calls = %d, want 0 before the deadline", calls)
	}
}

func TestMigrateNodeSkipsAlreadyMigratedNode(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}
	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster).
		WithStatusSubresource(&v1alpha1.GreptimeDBCluster{}).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	// A node whose migrate completed in a previous reconcile stays in the tracker
	// with a Done status; migrateNode must not resubmit a migrate for it.
	tracker := &migrateTracker{proc: map[uint64]migrateProc{7: {procedureID: "p1", status: common.ProcedureStateDone}}}

	migrated, err := d.migrateNode(context.Background(), cluster, srv.URL, tracker, 7, nil)
	if !migrated {
		t.Fatal("migrateNode() migrated = false, want true for an already-migrated node")
	}
	if err != nil {
		t.Fatalf("migrateNode() error = %v, want nil", err)
	}
	if calls != 0 {
		t.Fatalf("metasrv calls = %d, want 0 for an already-migrated node", calls)
	}
}

func TestIsOldPodRestartIgnoresOutOfBandDrift(t *testing.T) {
	makeSts := func(template, appliedTemplate corev1.PodTemplateSpec) *appsv1.StatefulSet {
		spec := appsv1.StatefulSetSpec{Template: appliedTemplate}
		data, err := json.Marshal(spec)
		if err != nil {
			t.Fatal(err)
		}
		return &appsv1.StatefulSet{
			ObjectMeta: metav1.ObjectMeta{
				Annotations: map[string]string{deployer.LastAppliedResourceSpec: string(data)},
			},
			Spec: appsv1.StatefulSetSpec{Template: template},
		}
	}

	base := func(image string) corev1.PodTemplateSpec {
		return corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{
				InitContainers: []corev1.Container{{Name: "initializer", Image: "init:v1"}},
				Containers:     []corev1.Container{{Name: "main", Image: image}},
			},
		}
	}

	d := &DatanodeDeployer{}

	// The last-applied annotations match (both v1), but the live template image
	// drifted to v2 out-of-band. Apply preserves the live template, so this is
	// not a restart.
	new := makeSts(base("db:v1"), base("db:v1"))
	old := makeSts(base("db:v2"), base("db:v1"))
	if d.isOldPodRestart(*new, *old) {
		t.Fatal("isOldPodRestart() = true for out-of-band drift, want false (drift is preserved)")
	}

	// No drift and no operator change: no restart.
	new = makeSts(base("db:v1"), base("db:v1"))
	old = makeSts(base("db:v1"), base("db:v1"))
	if d.isOldPodRestart(*new, *old) {
		t.Fatal("isOldPodRestart() = true for matching templates, want false")
	}
}

func TestApplyPreservesLiveTemplateOnMetadataOnlyPatch(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec:                  v1alpha1.ComponentSpec{Replicas: ptr.To(int32(1))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{Enabled: true},
			},
		},
	}

	// The operator's intended template (recorded in the last-applied annotation)
	// has no readiness probe. The live template drifted: someone added a probe.
	appliedTemplate := corev1.PodTemplateSpec{
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "initializer", Image: "init:v1"}},
			Containers:     []corev1.Container{{Name: "main", Image: "db:v1"}},
		},
	}
	liveTemplate := *appliedTemplate.DeepCopy()
	liveTemplate.Spec.Containers[0].ReadinessProbe = &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			Exec: &corev1.ExecAction{Command: []string{"cat", "/tmp/healthy"}},
		},
	}

	appliedSpec, err := json.Marshal(appsv1.StatefulSetSpec{Template: appliedTemplate})
	if err != nil {
		t.Fatal(err)
	}

	oldSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Labels:      map[string]string{"drifted": "true"},
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: string(appliedSpec)},
		},
		Spec: appsv1.StatefulSetSpec{
			Replicas: ptr.To(int32(1)),
			Template: liveTemplate,
		},
	}

	newSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: string(appliedSpec)},
		},
		Spec: appsv1.StatefulSetSpec{
			Replicas: ptr.To(int32(1)),
			Template: appliedTemplate,
		},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster, oldSts).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	// Apply patches (the label differs), but it must preserve the drifted live
	// template so the probe is not reverted, which would roll the pod without a
	// migrate.
	err = d.Apply(context.Background(), cluster, []client.Object{newSts})
	if !errors.Is(err, deployer.ErrSyncNotReady) {
		t.Fatalf("Apply() error = %v, want ErrSyncNotReady", err)
	}

	got := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(newSts), got); err != nil {
		t.Fatalf("get statefulset: %v", err)
	}
	if got.Spec.Template.Spec.Containers[0].ReadinessProbe == nil {
		t.Fatal("live readinessProbe drift was reverted, want it preserved")
	}
	if _, ok := got.Labels["drifted"]; ok {
		t.Fatal("drifted label should have been removed by the patch")
	}
}

func TestClearMigrateMarker(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}
	cluster.Status.Datanode.Migrating = []v1alpha1.DatanodeMigrateStatus{
		{NodeID: 7, ProcedureID: "p1", Status: common.ProcedureStateDone},
		{NodeID: 8, ProcedureID: "p2", Status: common.ProcedureStateDone},
	}
	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	d.clearMigrateMarker(cluster, 7)

	if len(cluster.Status.Datanode.Migrating) != 1 || cluster.Status.Datanode.Migrating[0].NodeID != 8 {
		t.Fatalf("Migrating after clearMigrateMarker = %#v, want only node 8", cluster.Status.Datanode.Migrating)
	}
}

func TestEnsureDatanodeScaleSafetyClearsStaleMigrate(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec:                  v1alpha1.ComponentSpec{Replicas: ptr.To(int32(1))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{Enabled: true},
			},
		},
	}
	cluster.Status.Datanode.Migrating = []v1alpha1.DatanodeMigrateStatus{
		{NodeID: 1, ProcedureID: "p1", Status: common.ProcedureStateDone},
		{NodeID: 2, ProcedureID: "p2", Status: common.ProcedureStateDone},
	}

	newSts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "c-datanode", Namespace: "default"},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr.To(int32(1))},
	}
	oldSts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "c-datanode", Namespace: "default"},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr.To(int32(1))},
	}

	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster).
		Build()
	// The fake client's structured-merge-diff validation does not support the
	// uint64 node IDs in DatanodeMigrateStatus, so status updates are no-ops here;
	// the test asserts on the in-memory cluster status instead.
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}

	if err := d.ensureDatanodeScaleSafety(context.Background(), cluster, newSts, oldSts); err != nil {
		t.Fatalf("ensureDatanodeScaleSafety() error = %v", err)
	}

	if len(cluster.Status.Datanode.Migrating) != 0 {
		t.Fatalf("Migrating = %#v, want empty after scale-down took effect", cluster.Status.Datanode.Migrating)
	}
}

// statusNoopClient makes status updates no-ops so unit tests can observe the
// in-memory status without the fake client's structured-merge-diff validation,
// which does not support the uint64 fields in DatanodeMigrateStatus.
type statusNoopClient struct {
	client.Client
}

func (c *statusNoopClient) Status() client.StatusWriter {
	return statusNoopWriter{}
}

type statusNoopWriter struct{}

func (statusNoopWriter) Create(_ context.Context, _ client.Object, _ client.Object, _ ...client.SubResourceCreateOption) error {
	return nil
}

func (statusNoopWriter) Update(_ context.Context, _ client.Object, _ ...client.SubResourceUpdateOption) error {
	return nil
}

func (statusNoopWriter) Patch(_ context.Context, _ client.Object, _ client.Patch, _ ...client.SubResourcePatchOption) error {
	return nil
}

func (statusNoopWriter) Apply(_ context.Context, _ runtime.ApplyConfiguration, _ ...client.SubResourceApplyOption) error {
	return nil
}

// recordingStatusClient records Status().Update payloads instead of applying
// them, so tests can assert that marker removals are persisted even though the
// fake client cannot validate the uint64 node IDs in DatanodeMigrateStatus.
type recordingStatusClient struct {
	client.Client
	mu               sync.Mutex
	migratingUpdates [][]v1alpha1.DatanodeMigrateStatus
	statusOverrides  map[client.ObjectKey][]v1alpha1.DatanodeMigrateStatus
	failUpdateAt     int
}

func (c *recordingStatusClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if err := c.Client.Get(ctx, key, obj, opts...); err != nil {
		return err
	}
	if cluster, ok := obj.(*v1alpha1.GreptimeDBCluster); ok {
		c.mu.Lock()
		if migrating, ok := c.statusOverrides[key]; ok {
			cluster.Status.Datanode.Migrating = append([]v1alpha1.DatanodeMigrateStatus(nil), migrating...)
		}
		c.mu.Unlock()
	}
	return nil
}

func (c *recordingStatusClient) Status() client.StatusWriter {
	return &recordingStatusWriter{client: c}
}

func (c *recordingStatusClient) lastMigratingUpdate() []v1alpha1.DatanodeMigrateStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.migratingUpdates) == 0 {
		return nil
	}
	last := c.migratingUpdates[len(c.migratingUpdates)-1]
	return append([]v1alpha1.DatanodeMigrateStatus(nil), last...)
}

type recordingStatusWriter struct {
	statusNoopWriter
	client *recordingStatusClient
}

func (w *recordingStatusWriter) Update(_ context.Context, obj client.Object, _ ...client.SubResourceUpdateOption) error {
	cluster, ok := obj.(*v1alpha1.GreptimeDBCluster)
	if !ok {
		return nil
	}
	w.client.mu.Lock()
	defer w.client.mu.Unlock()
	attempt := len(w.client.migratingUpdates) + 1
	if w.client.failUpdateAt > 0 && attempt == w.client.failUpdateAt {
		return errors.New("injected status update failure")
	}
	updates := append([]v1alpha1.DatanodeMigrateStatus(nil), cluster.Status.Datanode.Migrating...)
	w.client.migratingUpdates = append(w.client.migratingUpdates, updates)
	if w.client.statusOverrides == nil {
		w.client.statusOverrides = map[client.ObjectKey][]v1alpha1.DatanodeMigrateStatus{}
	}
	w.client.statusOverrides[client.ObjectKeyFromObject(cluster)] = updates
	return nil
}

func TestClearMigrateStateUsesPersistedStatus(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	newClient := func(stored *v1alpha1.GreptimeDBCluster) (client.Client, *DatanodeDeployer) {
		fakeClient := fake.NewClientBuilder().
			WithScheme(scheme).
			WithObjects(stored).
			Build()
		d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}
		return fakeClient, d
	}

	t.Run("persisted marker is cleared even when in-memory list is empty", func(t *testing.T) {
		stored := &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}
		stored.Status.Datanode.Migrating = []v1alpha1.DatanodeMigrateStatus{
			{NodeID: 2, ProcedureID: "p1", Status: common.ProcedureStateDone},
		}
		stored.Status.Datanode.MigrateFailures = 3

		_, d := newClient(stored)

		// Simulate the scale-up path: clearMigrateMarker already removed node 2's
		// marker in memory, but the persisted status still carries it.
		cluster := stored.DeepCopy()
		cluster.Status.Datanode.Migrating = nil

		if err := d.clearMigrateState(context.Background(), cluster); err != nil {
			t.Fatalf("clearMigrateState() error = %v", err)
		}
		if len(cluster.Status.Datanode.Migrating) != 0 {
			t.Fatalf("Migrating = %#v, want empty", cluster.Status.Datanode.Migrating)
		}
		if cluster.Status.Datanode.MigrateFailures != 0 {
			t.Fatalf("MigrateFailures = %d, want 0", cluster.Status.Datanode.MigrateFailures)
		}
	})

	t.Run("clean persisted status is a no-op", func(t *testing.T) {
		stored := &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}

		_, d := newClient(stored)

		cluster := stored.DeepCopy()
		cluster.Status.Datanode.MigrateFailures = 7

		if err := d.clearMigrateState(context.Background(), cluster); err != nil {
			t.Fatalf("clearMigrateState() error = %v", err)
		}
		// The persisted status is already clean, so the in-memory value is left
		// alone (early return).
		if cluster.Status.Datanode.MigrateFailures != 7 {
			t.Fatalf("MigrateFailures = %d, want 7 (no-op when persisted status is clean)", cluster.Status.Datanode.MigrateFailures)
		}
	})
}

func TestMigrateNodeResubmitsWhenProcedureNotFound(t *testing.T) {
	var submitCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			submitCalls++
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": "p-dead"})
		case http.MethodGet:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 1004, "error": "Procedure not found: p-dead"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}
	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster).
		WithStatusSubresource(&v1alpha1.GreptimeDBCluster{}).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	tracker := &migrateTracker{proc: map[uint64]migrateProc{7: {procedureID: "p-dead", status: common.ProcedureStateRunning}}}

	// Polling the dead procedure keeps a RestorePending marker and backs off so a
	// surviving node can still have its scheduling restored later.
	migrated, err := d.migrateNode(context.Background(), cluster, srv.URL, tracker, 7, nil)
	if migrated {
		t.Fatal("migrateNode() migrated = true, want false")
	}
	var retryErr *deployer.RetryError
	if !errors.As(err, &retryErr) {
		t.Fatalf("migrateNode() error = %v, want *deployer.RetryError", err)
	}
	if proc, ok := tracker.get(7); !ok || proc.status != migrateStatusRestorePending {
		t.Fatalf("tracker entry = %#v (ok=%v), want RestorePending marker", proc, ok)
	}
	if submitCalls != 0 {
		t.Fatalf("submit calls = %d, want 0 while polling the dead procedure", submitCalls)
	}

	// The next attempt (deadline cleared) must submit a fresh migrate instead of
	// polling the dead procedure.
	cluster.Status.Datanode.MigrateRetryAt = nil
	cluster.Status.Datanode.MigrateFailures = 0
	_, err = d.migrateNode(context.Background(), cluster, srv.URL, tracker, 7, nil)
	if err == nil {
		t.Fatal("migrateNode() second call error = nil, want error")
	}
	if submitCalls != 1 {
		t.Fatalf("submit calls = %d, want 1 (fresh resubmit)", submitCalls)
	}
}

func TestReplicasChanged(t *testing.T) {
	new := appsv1.StatefulSet{Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3))}}
	old := appsv1.StatefulSet{Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3))}}
	if replicasChanged(new, old) {
		t.Fatal("replicasChanged(3,3) = true, want false")
	}

	old.Spec.Replicas = ptr.To(int32(2))
	if !replicasChanged(new, old) {
		t.Fatal("replicasChanged(3,2) = false, want true")
	}

	new.Spec.Replicas = nil
	if replicasChanged(new, old) {
		t.Fatal("replicasChanged(nil,2) = true, want false")
	}
}

func TestAbortMigrateRegionResetsStatus(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec:                  v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{Enabled: true, Policy: v1alpha1.MigrateRegionPolicyRotate},
			},
		},
	}
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhasePrepareTemp,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}
	cluster.Status.Datanode.Migrating = []v1alpha1.DatanodeMigrateStatus{{NodeID: 2, ProcedureID: "p2", Status: common.ProcedureStateDone}}
	cluster.Status.Datanode.MigrateFailures = 2
	cluster.Status.Datanode.MigrateRetryAt = &metav1.Time{Time: time.Now().Add(time.Hour)}

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}

	if err := d.abortMigrateRegion(context.Background(), cluster); !errors.Is(err, deployer.ErrMigrateInProgress) {
		t.Fatalf("abortMigrateRegion() first call error = %v, want ErrMigrateInProgress", err)
	}
	if cluster.Status.Datanode.MigrateRegion == nil || cluster.Status.Datanode.MigrateRegion.Phase != v1alpha1.DatanodeMigrateRegionPhaseCleanup {
		t.Fatalf("MigrateRegion = %#v, want Cleanup phase after first abort call", cluster.Status.Datanode.MigrateRegion)
	}

	// Second call: the temp group is deleted and the status is cleared.
	if err := d.abortMigrateRegion(context.Background(), cluster); err != nil {
		t.Fatalf("abortMigrateRegion() second call error = %v", err)
	}
	if cluster.Status.Datanode.MigrateRegion != nil {
		t.Fatalf("MigrateRegion = %#v, want nil after abort", cluster.Status.Datanode.MigrateRegion)
	}
	if len(cluster.Status.Datanode.Migrating) != 0 {
		t.Fatalf("Migrating = %#v, want empty after abort", cluster.Status.Datanode.Migrating)
	}
	if cluster.Status.Datanode.MigrateFailures != 0 || cluster.Status.Datanode.MigrateRetryAt != nil {
		t.Fatal("migrate retry state was not reset after abort")
	}
}

func TestEnsureRotateMigrateRegionFinishesCleanupAfterRestart(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec:                  v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{Enabled: true, Policy: v1alpha1.MigrateRegionPolicyRotate},
			},
		},
	}
	// An aborted rollout transitions to Cleanup with its original ordinal (not
	// -1). A fresh deployer (after a restart) must still finish the cleanup.
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseCleanup,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	tempName := common.ResourceName("c", v1alpha1.DatanodeRoleKind, tempDatanodeGroupName)
	tempSts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: "default"}}

	newSts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "c-datanode", Namespace: "default"},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3))},
	}
	oldSts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "c-datanode", Namespace: "default"},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3))},
	}

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, tempSts).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}

	if err := d.ensureRotateMigrateRegion(context.Background(), cluster, newSts, oldSts); err != nil {
		t.Fatalf("ensureRotateMigrateRegion() error = %v", err)
	}
	if cluster.Status.Datanode.MigrateRegion != nil {
		t.Fatalf("MigrateRegion = %#v, want nil after cleanup", cluster.Status.Datanode.MigrateRegion)
	}

	got := new(appsv1.StatefulSet)
	err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(tempSts), got)
	if !apierrors.IsNotFound(err) {
		t.Fatalf("temp statefulset should be deleted after cleanup, got err=%v", err)
	}
}

func TestApplyCancelsRolloutWhenMigrationDisabled(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			// Migration is disabled (no MigrateRegionBeforeTermination), while a
			// rolling upgrade is still recorded in the status.
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))},
			},
		},
	}
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 1,
		Phase:   v1alpha1.DatanodeMigrateRegionPhasePrepareTemp,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	oldSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: `{"replicas":3}`},
		},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3))},
	}
	newSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: `{"replicas":2}`},
		},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(2))},
	}

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, oldSts).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}

	err := d.Apply(context.Background(), cluster, []client.Object{newSts})
	if !errors.Is(err, deployer.ErrSyncNotReady) {
		t.Fatalf("Apply() error = %v, want ErrSyncNotReady", err)
	}
	if cluster.Status.Datanode.MigrateRegion != nil {
		t.Fatalf("MigrateRegion = %#v, want nil after disabling migration", cluster.Status.Datanode.MigrateRegion)
	}

	// The pending scale-down must be applied rather than deferred.
	got := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(newSts), got); err != nil {
		t.Fatalf("get statefulset: %v", err)
	}
	if got.Spec.Replicas == nil || *got.Spec.Replicas != 2 {
		t.Fatalf("statefulset replicas = %v, want 2 (scale applied)", got.Spec.Replicas)
	}
}

func TestApplyCancelsCleanupRolloutWhenMigrationDisabled(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))},
			},
		},
	}
	// The final temp drain already succeeded; cleanup is due.
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: -1,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseCleanup,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	tempName := common.ResourceName("c", v1alpha1.DatanodeRoleKind, tempDatanodeGroupName)
	tempSts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: "default"}}

	oldSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: `{"replicas":3}`},
		},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3))},
	}
	newSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: `{"replicas":2}`},
		},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(2))},
	}

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, oldSts, tempSts).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}

	err := d.Apply(context.Background(), cluster, []client.Object{newSts})
	if !errors.Is(err, deployer.ErrSyncNotReady) {
		t.Fatalf("Apply() error = %v, want ErrSyncNotReady", err)
	}
	if cluster.Status.Datanode.MigrateRegion != nil {
		t.Fatalf("MigrateRegion = %#v, want nil", cluster.Status.Datanode.MigrateRegion)
	}

	// The pending Cleanup must be finished (temp group deleted) before clearing
	// the status, otherwise the temp resources would be orphaned.
	got := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(tempSts), got); !apierrors.IsNotFound(err) {
		t.Fatalf("temp statefulset should be deleted during cleanup, got err=%v", err)
	}
}

func TestApplyDefersTemplateWithoutAdoptingLiveDrift(t *testing.T) {
	const manualDriftValue = "true"

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(2))},
			},
		},
	}

	// Intended v1 template (no drift), recorded in the last-applied annotation.
	appliedTemplate := corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Annotations: map[string]string{"app": "x"}},
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "initializer", Image: "init:v1"}},
			Containers:     []corev1.Container{{Name: "main", Image: "db:v1"}},
		},
	}
	// Live template drifted: someone added a manual annotation.
	liveTemplate := *appliedTemplate.DeepCopy()
	liveTemplate.Annotations["manual-drift"] = manualDriftValue

	appliedSpec, err := json.Marshal(appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3)), Template: appliedTemplate})
	if err != nil {
		t.Fatal(err)
	}

	oldSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: string(appliedSpec)},
		},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(3)), Template: liveTemplate},
	}

	// Intended v2 template.
	v2Template := appliedTemplate.DeepCopy()
	v2Template.Spec.Containers[0].Image = "db:v2"
	v2Spec, err := json.Marshal(appsv1.StatefulSetSpec{Replicas: ptr.To(int32(2)), Template: *v2Template})
	if err != nil {
		t.Fatal(err)
	}
	newSts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{Kind: "StatefulSet", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name:        "c-datanode",
			Namespace:   "default",
			Annotations: map[string]string{deployer.LastAppliedResourceSpec: string(v2Spec)},
		},
		Spec: appsv1.StatefulSetSpec{Replicas: ptr.To(int32(2)), Template: *v2Template},
	}

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, oldSts).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	if err := d.Apply(context.Background(), cluster, []client.Object{newSts}); !errors.Is(err, deployer.ErrSyncNotReady) {
		t.Fatalf("Apply() error = %v, want ErrSyncNotReady", err)
	}

	got := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(newSts), got); err != nil {
		t.Fatalf("get statefulset: %v", err)
	}

	// The scale change must be applied and the live template drift preserved.
	if got.Spec.Replicas == nil || *got.Spec.Replicas != 2 {
		t.Fatalf("replicas = %v, want 2", got.Spec.Replicas)
	}
	if got.Spec.Template.Annotations["manual-drift"] != manualDriftValue {
		t.Fatalf("live template drift should be preserved, got %v", got.Spec.Template.Annotations)
	}

	// The last-applied annotation must record the new replica count with the
	// previous intended template (no drift), so a later rollback is detected.
	var recorded appsv1.StatefulSetSpec
	if err := json.Unmarshal([]byte(got.Annotations[deployer.LastAppliedResourceSpec]), &recorded); err != nil {
		t.Fatalf("unmarshal recorded spec: %v", err)
	}
	if recorded.Replicas == nil || *recorded.Replicas != 2 {
		t.Fatalf("recorded replicas = %v, want 2", recorded.Replicas)
	}
	if recorded.Template.Annotations["manual-drift"] == manualDriftValue {
		t.Fatalf("recorded template should not adopt live drift, got %v", recorded.Template.Annotations)
	}
	if recorded.Template.Spec.Containers[0].Image != "db:v1" {
		t.Fatalf("recorded template image = %s, want db:v1 (deferred)", recorded.Template.Spec.Containers[0].Image)
	}
}

func TestMigrateNodeUnsupportedStatusPollKeepsProcedure(t *testing.T) {
	// Regression test for a metasrv that accepts the drain submission (POST 200
	// with a procedure ID) but then returns a bare 404 for the status poll. The
	// 404 must surface as ErrDatanodeMigrateUnsupported while the accepted
	// procedure stays in the tracker, so the caller preserves the temp group
	// instead of treating it as an empty rejected submission.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			_ = json.NewEncoder(w).Encode(map[string]string{"procedure_id": "p1"})
		case testStatusEndpoint:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "gone"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := &v1alpha1.GreptimeDBCluster{ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"}}
	fakeClient := fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(cluster).
		WithStatusSubresource(&v1alpha1.GreptimeDBCluster{}).
		Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}
	tracker := &migrateTracker{proc: map[uint64]migrateProc{}}

	migrated, err := d.migrateNode(context.Background(), cluster, srv.URL, tracker, 7, nil)
	if migrated {
		t.Fatal("migrateNode() migrated = true, want false")
	}
	if !errors.Is(err, common.ErrDatanodeMigrateUnsupported) {
		t.Fatalf("migrateNode() error = %v, want ErrDatanodeMigrateUnsupported", err)
	}
	proc, ok := tracker.get(7)
	if !ok || proc.procedureID != "p1" {
		t.Fatalf("tracker entry = %#v (ok=%v), want procedure p1 retained as the acceptance signal", proc, ok)
	}
}

func newRotateMigrateTestCluster() *v1alpha1.GreptimeDBCluster {
	return &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "c", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Datanode: &v1alpha1.DatanodeSpec{
				ComponentSpec: v1alpha1.ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &v1alpha1.MigrateRegionBeforeTerminationSpec{
					Enabled:   true,
					Policy:    v1alpha1.MigrateRegionPolicyRotate,
					TempGroup: &v1alpha1.TempDatanodeGroupSpec{},
				},
			},
		},
	}
}

func makeTempGroupTestCluster(formalPolicy, tempPolicy v1alpha1.StorageRetainPolicyType) *v1alpha1.GreptimeDBCluster {
	cluster := newRotateMigrateTestCluster()
	cluster.Spec.Datanode.Storage = &v1alpha1.DatanodeStorageSpec{
		FileStorage: &v1alpha1.FileStorage{StorageRetainPolicy: formalPolicy},
	}
	if tempPolicy != "" {
		cluster.Spec.Datanode.MigrateRegionBeforeTermination.TempGroup = &v1alpha1.TempDatanodeGroupSpec{
			FileStorage: &v1alpha1.FileStorage{StorageRetainPolicy: tempPolicy},
		}
	}
	return cluster
}

func makeTempGroupPVCs(cluster *v1alpha1.GreptimeDBCluster) (*appsv1.StatefulSet, *corev1.PersistentVolumeClaim, *corev1.PersistentVolumeClaim, *corev1.PersistentVolumeClaim) {
	tempName := common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind, tempDatanodeGroupName)
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: cluster.Namespace}}
	labels := func(fsType common.FileStorageType) map[string]string {
		l := map[string]string{constant.GreptimeDBComponentName: tempName}
		if fsType != common.FileStorageTypeDatanode {
			l[common.FileStorageTypeLabelKey] = string(fsType)
		}
		return l
	}
	dataPVC := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{
		Name: "datanode-" + tempName + "-0", Namespace: cluster.Namespace, Labels: labels(common.FileStorageTypeDatanode),
	}}
	walPVC := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{
		Name: "wal-" + tempName + "-0", Namespace: cluster.Namespace, Labels: labels(common.FileStorageTypeWAL),
	}}
	cachePVC := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{
		Name: "cache-" + tempName + "-0", Namespace: cluster.Namespace, Labels: labels(common.FileStorageTypeCache),
	}}
	return sts, dataPVC, walPVC, cachePVC
}

func TestDeleteTempGroupFollowsStorageRetainPolicy(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	t.Run("retains PVCs by default", func(t *testing.T) {
		cluster := makeTempGroupTestCluster(v1alpha1.StorageRetainPolicyTypeRetain, "")
		sts, dataPVC, walPVC, cachePVC := makeTempGroupPVCs(cluster)
		fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, sts, dataPVC, walPVC, cachePVC).Build()
		d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

		if err := d.deleteTempGroup(context.Background(), cluster); err != nil {
			t.Fatalf("deleteTempGroup() error = %v", err)
		}

		gotSts := new(appsv1.StatefulSet)
		if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(sts), gotSts); !apierrors.IsNotFound(err) {
			t.Fatalf("temp statefulset should be deleted, got err=%v", err)
		}
		for _, pvc := range []*corev1.PersistentVolumeClaim{dataPVC, walPVC, cachePVC} {
			got := new(corev1.PersistentVolumeClaim)
			if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(pvc), got); err != nil {
				t.Fatalf("temp PVC %s should be retained by default, got err=%v", pvc.Name, err)
			}
		}
	})

	t.Run("temp override Delete deletes the data PVC", func(t *testing.T) {
		cluster := makeTempGroupTestCluster(v1alpha1.StorageRetainPolicyTypeRetain, v1alpha1.StorageRetainPolicyTypeDelete)
		cluster.Spec.WALProvider = &v1alpha1.WALProviderSpec{
			RaftEngineWAL: &v1alpha1.RaftEngineWAL{
				FileStorage: &v1alpha1.FileStorage{StorageRetainPolicy: v1alpha1.StorageRetainPolicyTypeDelete},
			},
		}
		cluster.Spec.ObjectStorageProvider = &v1alpha1.ObjectStorageProviderSpec{
			Cache: &v1alpha1.CacheStorage{
				FileStorage: &v1alpha1.FileStorage{StorageRetainPolicy: v1alpha1.StorageRetainPolicyTypeDelete},
			},
		}
		sts, dataPVC, walPVC, cachePVC := makeTempGroupPVCs(cluster)
		fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, sts, dataPVC, walPVC, cachePVC).Build()
		d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

		if err := d.deleteTempGroup(context.Background(), cluster); err != nil {
			t.Fatalf("deleteTempGroup() error = %v", err)
		}

		for _, pvc := range []*corev1.PersistentVolumeClaim{dataPVC, walPVC, cachePVC} {
			got := new(corev1.PersistentVolumeClaim)
			if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(pvc), got); !apierrors.IsNotFound(err) {
				t.Fatalf("temp PVC %s should be deleted with Delete policy, got err=%v", pvc.Name, err)
			}
		}
	})
}

func TestCleanUpMidRotationRetainsTempPVCByDefault(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := makeTempGroupTestCluster(v1alpha1.StorageRetainPolicyTypeRetain, "")
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}
	sts, dataPVC, walPVC, cachePVC := makeTempGroupPVCs(cluster)
	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, sts, dataPVC, walPVC, cachePVC).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	if err := d.CleanUp(context.Background(), cluster); err != nil {
		t.Fatalf("CleanUp() error = %v", err)
	}

	gotSts := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(sts), gotSts); !apierrors.IsNotFound(err) {
		t.Fatalf("temp statefulset should be deleted during cleanup, got err=%v", err)
	}
	for _, pvc := range []*corev1.PersistentVolumeClaim{dataPVC, walPVC, cachePVC} {
		got := new(corev1.PersistentVolumeClaim)
		if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(pvc), got); err != nil {
			t.Fatalf("temp PVC %s should survive cluster deletion mid-rotation, got err=%v", pvc.Name, err)
		}
	}
}

func TestRotateMigrateFormalNodeRunningThenUnsupportedPreservesTempGroup(t *testing.T) {
	var drains int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			drains++
			if drains == 1 {
				// The first drain reports an already-running migration (1006).
				w.Header().Set("x-greptime-err-code", "1006")
				w.Header().Set("x-greptime-err-retry-hint", "non_retryable")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"code":1006,"error":"Another drain procedure is running"}`))
				return
			}
			// A later drain reports the migrate API is unsupported (bare 404).
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"unsupported"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := newRotateMigrateTestCluster()
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	tempName := common.ResourceName("c", v1alpha1.DatanodeRoleKind, tempDatanodeGroupName)
	tempSts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: "default"}}
	tempPVC := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: tempName + "-0", Namespace: "default"}}

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, tempSts, tempPVC).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}

	// First reconcile: the drain reports already-running, so MigrateAccepted must
	// be persisted even though no procedure ID is recorded.
	if err := d.rotateMigrateFormalNode(context.Background(), cluster, srv.URL, -1, 0, 3); !errors.Is(err, deployer.ErrMigrateInProgress) {
		t.Fatalf("first rotateMigrateFormalNode() error = %v, want ErrMigrateInProgress", err)
	}
	if !cluster.Status.Datanode.MigrateRegion.MigrateAccepted {
		t.Fatal("MigrateAccepted = false after an already-running drain, want true")
	}

	// Second reconcile: the drain now 404s. The accepted/running signal must
	// preserve the temp group instead of deleting it.
	if err := d.rotateMigrateFormalNode(context.Background(), cluster, srv.URL, -1, 0, 3); err != nil {
		t.Fatalf("second rotateMigrateFormalNode() error = %v", err)
	}
	if cluster.Status.Datanode.MigrateRegion != nil {
		t.Fatalf("MigrateRegion = %#v, want nil", cluster.Status.Datanode.MigrateRegion)
	}

	gotSts := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(tempSts), gotSts); err != nil {
		t.Fatalf("temp StatefulSet should survive, got err=%v", err)
	}
	gotPVC := new(corev1.PersistentVolumeClaim)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(tempPVC), gotPVC); err != nil {
		t.Fatalf("temp PVC should survive, got err=%v", err)
	}
}

func TestRotateMigrateFormalNodeProcedureGoneThenUnsupportedPreservesTempGroup(t *testing.T) {
	var drains int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			drains++
			if drains == 1 {
				_, _ = w.Write([]byte(`{"procedure_id":"p1"}`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"unsupported"}`))
		case testStatusEndpoint:
			w.Header().Set("x-greptime-err-code", "1013")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":1013,"error":"Procedure not found"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := newRotateMigrateTestCluster()
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	tempName := common.ResourceName("c", v1alpha1.DatanodeRoleKind, tempDatanodeGroupName)
	tempSts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: "default"}}
	tempPVC := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: tempName + "-0", Namespace: "default"}}

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, tempSts, tempPVC).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: &statusNoopClient{Client: fakeClient}}}

	// First reconcile: the drain is accepted (200) but the status poll reports
	// ResourceNotFound (1013). The procedure is dropped, but MigrateAccepted must
	// be persisted because the accepted drain may have moved regions.
	if err := d.rotateMigrateFormalNode(context.Background(), cluster, srv.URL, -1, 0, 3); err == nil {
		t.Fatal("first rotateMigrateFormalNode() error = nil, want a retry error")
	}
	if !cluster.Status.Datanode.MigrateRegion.MigrateAccepted {
		t.Fatal("MigrateAccepted = false after an accepted drain whose procedure was dropped, want true")
	}

	// Second reconcile: the retried drain 404s. The accepted signal must preserve
	// the temp group. Clear the backoff first to simulate the retry deadline
	// having passed.
	cluster.Status.Datanode.MigrateRetryAt = nil
	cluster.Status.Datanode.MigrateFailures = 0
	if err := d.rotateMigrateFormalNode(context.Background(), cluster, srv.URL, -1, 0, 3); err != nil {
		t.Fatalf("second rotateMigrateFormalNode() error = %v", err)
	}
	if cluster.Status.Datanode.MigrateRegion != nil {
		t.Fatalf("MigrateRegion = %#v, want nil", cluster.Status.Datanode.MigrateRegion)
	}

	gotSts := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(tempSts), gotSts); err != nil {
		t.Fatalf("temp StatefulSet should survive, got err=%v", err)
	}
	gotPVC := new(corev1.PersistentVolumeClaim)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(tempPVC), gotPVC); err != nil {
		t.Fatalf("temp PVC should survive, got err=%v", err)
	}
}

func TestRotateMigrateFormalNodeAcceptedThenBareStatus404PreservesTempGroup(t *testing.T) {
	// POST /drain returns 200 with a procedure ID, then GET /procedure/status
	// returns a bare 404 (no 1013/1004 code) in the same migrateNode call. The
	// accepted procedure must count as acceptance so the temp group is preserved.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case testDrainEndpoint:
			_, _ = w.Write([]byte(`{"procedure_id":"p1"}`))
		case testStatusEndpoint:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"unsupported"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	_ = monitoringv1.AddToScheme(scheme)

	cluster := newRotateMigrateTestCluster()
	cluster.Status.Datanode.MigrateRegion = &v1alpha1.DatanodeMigrateRegion{
		Ordinal: 2,
		Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
		Policy:  v1alpha1.MigrateRegionPolicyRotate,
	}

	tempName := common.ResourceName("c", v1alpha1.DatanodeRoleKind, tempDatanodeGroupName)
	tempSts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: "default"}}
	tempPVC := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: tempName + "-0", Namespace: "default"}}

	fakeClient := fake.NewClientBuilder().WithScheme(scheme).WithObjects(cluster, tempSts, tempPVC).WithStatusSubresource(&v1alpha1.GreptimeDBCluster{}).Build()
	d := &DatanodeDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: fakeClient}}

	// The drain is accepted but its status poll 404s. The accepted procedure is
	// still in the tracker, so MigrateRegion must be cleared (preserve), not
	// persisted as Cleanup.
	if err := d.rotateMigrateFormalNode(context.Background(), cluster, srv.URL, -1, 0, 3); err != nil {
		t.Fatalf("rotateMigrateFormalNode() error = %v", err)
	}
	if cluster.Status.Datanode.MigrateRegion != nil {
		t.Fatalf("MigrateRegion = %#v, want nil (preserved, not Cleanup)", cluster.Status.Datanode.MigrateRegion)
	}

	// Reload the cluster status like the next reconcile would and confirm the
	// temp resources still exist.
	reloaded := new(v1alpha1.GreptimeDBCluster)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(cluster), reloaded); err != nil {
		t.Fatalf("reload cluster: %v", err)
	}
	if reloaded.Status.Datanode.MigrateRegion != nil {
		t.Fatalf("reloaded MigrateRegion = %#v, want nil", reloaded.Status.Datanode.MigrateRegion)
	}
	gotSts := new(appsv1.StatefulSet)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(tempSts), gotSts); err != nil {
		t.Fatalf("temp StatefulSet should survive, got err=%v", err)
	}
	gotPVC := new(corev1.PersistentVolumeClaim)
	if err := fakeClient.Get(context.Background(), client.ObjectKeyFromObject(tempPVC), gotPVC); err != nil {
		t.Fatalf("temp PVC should survive, got err=%v", err)
	}
}
