// Copyright 2022 Greptime Team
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
	stderrors "errors"
	"fmt"
	"path"
	"reflect"
	"sort"
	"sync"
	"time"

	"dario.cat/mergo"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"k8s.io/klog/v2"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/constant"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/dbconfig"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/deployer"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/util"
	k8sutils "github.com/GreptimeTeam/greptimedb-operator/pkg/util/k8s"
)

// DatanodeDeployer is the deployer for datanode.
type DatanodeDeployer struct {
	*CommonDeployer

	// migrateTrackers tracks in-flight migrate procedure IDs per cluster and per
	// datanode ID. It is keyed by the cluster's NamespacedName and maps to the
	// cluster's migrateTracker. The state is intentionally in-memory: a migrate
	// submission is idempotent, so losing it on an operator restart only causes
	// a re-submit (which metasrv either rejects while a migrate is running or
	// turns into a quick no-op once the node has no leader regions left).
	migrateTrackers sync.Map

	// migrateUnsupported remembers, per cluster, until when the metasrv is assumed
	// not to expose the migrate API (GreptimeDB < v1.4.0). While the entry is
	// valid the migrate orchestration is skipped for that cluster instead of
	// repeatedly hitting 404 endpoints. The entry expires so an operator that
	// upgrades GreptimeDB (or hits a transient 404) re-probes instead of keeping
	// the migrate disabled forever.
	migrateUnsupported sync.Map
}

var _ deployer.Deployer = &DatanodeDeployer{}

func NewDatanodeDeployer(mgr ctrl.Manager) *DatanodeDeployer {
	return &DatanodeDeployer{
		CommonDeployer: NewFromManager(mgr),
	}
}

func (d *DatanodeDeployer) NewBuilder(crdObject client.Object) deployer.Builder {
	return &datanodeBuilder{
		CommonBuilder: d.NewCommonBuilder(crdObject, v1alpha1.DatanodeRoleKind),
	}
}

func (d *DatanodeDeployer) Generate(crdObject client.Object) ([]client.Object, error) {
	objects, err := d.NewBuilder(crdObject).
		BuildService().
		BuildConfigMap().
		BuildStatefulSet().
		BuildPodMonitor().
		SetControllerAndAnnotation().
		Generate()

	if err != nil {
		return nil, err
	}

	return objects, nil
}

func (d *DatanodeDeployer) CleanUp(ctx context.Context, crdObject client.Object) error {
	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return err
	}

	// Skip only the formal datanode data claim when it uses emptyDir; the WAL,
	// cache, and auto-generated temp group cleanup must still run below.
	if fs := cluster.GetDatanode().GetFileStorage(); fs != nil {
		if !fs.IsUseEmptyDir() && fs.GetPolicy() == v1alpha1.StorageRetainPolicyTypeDelete {
			if err := d.deleteStorage(ctx, cluster.Namespace, common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind), common.FileStorageTypeDatanode); err != nil {
				return err
			}
		}
	}

	for _, datanodeGroup := range cluster.GetDatanodeGroups() {
		if fs := datanodeGroup.GetFileStorage(); fs != nil {
			if fs.IsUseEmptyDir() {
				continue
			}

			if fs.GetPolicy() == v1alpha1.StorageRetainPolicyTypeDelete {
				if err := d.deleteStorage(ctx, cluster.Namespace, common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind, datanodeGroup.GetName()), common.FileStorageTypeDatanode); err != nil {
					return err
				}
			}
		}
	}

	if cluster.GetWALProvider().GetRaftEngineWAL().GetFileStorage().GetPolicy() == v1alpha1.StorageRetainPolicyTypeDelete {
		if err := d.deleteStorage(ctx, cluster.Namespace, common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind), common.FileStorageTypeWAL); err != nil {
			return err
		}
	}

	if cluster.GetObjectStorageProvider().GetCacheFileStorage().GetPolicy() == v1alpha1.StorageRetainPolicyTypeDelete {
		if err := d.deleteStorage(ctx, cluster.Namespace, common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind), common.FileStorageTypeCache); err != nil {
			return err
		}
	}

	// The auto-generated temp group may still exist if the cluster is deleted
	// mid-rotation. Gate on the recorded rolling upgrade status rather than the
	// spec: a rotation that actually started implies the temp group was created,
	// while a spec-only Rotate config (or a formal datanode named "temp") never
	// created one and must not have its Retain PVC deleted. Its resources are
	// always disposable.
	if cluster.Status.Datanode.MigrateRegion != nil {
		return d.deleteTempGroup(ctx, cluster)
	}
	return nil
}

func (d *DatanodeDeployer) CheckAndUpdateStatus(ctx context.Context, crdObject client.Object) (bool, error) {
	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return false, err
	}

	if cluster.GetDatanode() != nil {
		return d.checkDatanodeStatus(ctx, cluster.Namespace, common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind), cluster)
	}

	if len(cluster.GetDatanodeGroups()) > 0 {
		return d.checkDatanodeGroupsStatus(ctx, cluster)
	}

	return true, nil
}

// Apply is re-implemented for datanode to handle the maintenance mode.
func (d *DatanodeDeployer) Apply(ctx context.Context, crdObject client.Object, objects []client.Object) error {
	updateObject := false

	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return err
	}

	for _, newObject := range objects {
		oldObject, err := k8sutils.CreateObjectIfNotExist(ctx, d.Client, k8sutils.SourceObject(newObject), newObject)
		if err != nil {
			return err
		}

		if oldObject != nil {
			// Migrate orchestration runs on every reconcile (not only on spec
			// changes) so the Rotate rolling upgrade can advance its partition and
			// migrate one datanode at a time.
			migrateRegionNotReady := false
			var oldSts, newSts *appsv1.StatefulSet
			if sts, ok := newObject.(*appsv1.StatefulSet); ok {
				newSts = sts
				// oldObject is an *unstructured.Unstructured (see SourceObject), so
				// re-fetch the existing StatefulSet as a typed object.
				oldSts = new(appsv1.StatefulSet)
				if err := d.Get(ctx, client.ObjectKeyFromObject(newSts), oldSts); err != nil {
					return err
				}
				// If the migrate feature was disabled on the formal datanode while a
				// rolling upgrade was in progress, cancel the recorded rollout
				// (preserving the temp group so any migrated regions are not lost) so
				// a pending scale change is applied instead of being deferred forever.
				if cluster.Status.Datanode.MigrateRegion != nil {
					if spec, groupID, err := datanodeSpecForStatefulSet(cluster, newSts.Name); err != nil {
						return err
					} else if groupID == -1 && !spec.IsMigrateRegionEnabled() {
						klog.Infof("Cancelling the in-progress rolling upgrade for cluster %s/%s because datanode migration was disabled", cluster.Namespace, cluster.Name)
						// If the final temp drain already completed (Cleanup phase), the
						// temp group is empty; finish the pending deletion before clearing
						// the status so the temp resources are not orphaned. Otherwise
						// preserve the temp group, which may hold migrated regions.
						if cluster.Status.Datanode.MigrateRegion.Phase == v1alpha1.DatanodeMigrateRegionPhaseCleanup {
							if err := d.deleteTempGroup(ctx, cluster); err != nil {
								return err
							}
						}
						cluster.Status.Datanode.MigrateRegion = nil
						cluster.Status.Datanode.Migrating = nil
						cluster.Status.Datanode.MigrateFailures = 0
						cluster.Status.Datanode.MigrateRetryAt = nil
						if err := d.persistMigrateRegion(ctx, cluster, nil); err != nil {
							return err
						}
					}
				}
				// When a rolling upgrade is in progress and the intended replica count
				// changed, defer the scale change: keep the live replica count in the
				// intended object so the rollout can advance its partition with a
				// stable ordinal bookkeeping. The scale change is applied on a later
				// reconcile once the rollout finishes.
				if cluster.Status.Datanode.MigrateRegion != nil && replicasChanged(*newSts, *oldSts) {
					klog.Infof("Deferring datanode scale change for cluster %s/%s until the in-progress rolling upgrade completes", cluster.Namespace, cluster.Name)
					newSts.Spec.Replicas = oldSts.Spec.Replicas
					// Regenerate the last-applied annotation to match the preserved spec,
					// otherwise IsObjectSpecEqual would see the intended replica count in
					// the annotation and believe the scale change was already applied.
					if data, err := json.Marshal(newSts.Spec); err == nil {
						if newSts.Annotations == nil {
							newSts.Annotations = map[string]string{}
						}
						newSts.Annotations[deployer.LastAppliedResourceSpec] = string(data)
					}
				}
				if err := d.ensureDatanodeScaleSafety(ctx, cluster, newSts, oldSts); err != nil {
					return err
				}
				if err := d.ensureMigrateRegion(ctx, cluster, newSts, oldSts); err != nil {
					if stderrors.Is(err, deployer.ErrSyncNotReady) {
						// The Rotate rolling upgrade is waiting for the current pod to
						// restart with the new revision. Fall through and patch the
						// StatefulSet (e.g. lower the rolling update partition) so the
						// pod can actually restart, then requeue.
						migrateRegionNotReady = true
					} else {
						return err
					}
				}
			}

			specEqual, err := k8sutils.IsObjectSpecEqual(oldObject, newObject, deployer.LastAppliedResourceSpec)
			if err != nil {
				return err
			}

			labelsEqual := k8sutils.IsObjectLabelsEqual(oldObject.GetLabels(), newObject.GetLabels())

			// If the spec or labels is not equal, update the object.
			if !specEqual || !labelsEqual {
				// If the operator's intended pod template is unchanged, preserve the
				// live template so this patch (e.g. a metadata-only label update) does
				// not revert out-of-band template drift and trigger a rollout without
				// a migrate. When the replica count also changed, defer the template
				// change as well: apply the scale first, then let the next reconcile
				// detect the template change and run the rolling-upgrade migrate.
				if newSts != nil && oldSts != nil {
					templateChanged := templateIntentChanged(*newSts, *oldSts)
					scaleChanged := replicasChanged(*newSts, *oldSts)
					if !templateChanged || scaleChanged {
						newSts.Spec.Template = oldSts.Spec.Template
						if scaleChanged && templateChanged {
							// Record the newly-applied spec using the previous last-applied
							// template (not the live template, which may include out-of-band
							// drift), so the scale change is recorded without adopting the
							// drift as operator intent.
							if prevTemplate, ok := lastAppliedTemplate(*oldSts); ok {
								spec := newSts.Spec.DeepCopy()
								spec.Template = prevTemplate
								if data, err := json.Marshal(spec); err == nil {
									if newSts.Annotations == nil {
										newSts.Annotations = map[string]string{}
									}
									newSts.Annotations[deployer.LastAppliedResourceSpec] = string(data)
								}
							}
						}
					}
				}

				if sts, ok := newObject.(*appsv1.StatefulSet); ok && d.shouldUseMaintenanceMode(cluster) {
					if err := d.turnOnMaintenanceMode(ctx, sts, cluster); err != nil {
						return err
					}
				}
				if err := d.Patch(ctx, newObject, client.MergeFrom(oldObject)); err != nil {
					return err
				}
				updateObject = true
			}

			if migrateRegionNotReady {
				// The object has been patched above (if needed); requeue and wait for
				// the StatefulSet controller to restart the current pod.
				return deployer.ErrSyncNotReady
			}
		}
	}

	if updateObject {
		// If the object is updated, we need to wait for the object to be ready.
		// When the related object is ready, we will receive the event and enter the next reconcile loop.
		return deployer.ErrSyncNotReady
	}

	return nil
}

// migrateTracker tracks in-flight migrate procedures per datanode node ID for a
// single cluster. The state is mirrored to the cluster's DatanodeStatus.Migrating
// so a restarted operator can resume polling the same procedure IDs.
type migrateTracker struct {
	mu   sync.Mutex
	proc map[uint64]migrateProc
}

type migrateProc struct {
	procedureID string
	status      string
}

// migrateStatusRestorePending marks a retained datanode whose drain procedure
// has settled (or disappeared) and whose scheduling fence still needs to be
// removed. It is distinct from ProcedureStateDone: successful migration has not
// been established for a disappeared/failed procedure, so if the node becomes a
// departing node again it must be drained fresh rather than trusted as Done.
const migrateStatusRestorePending = "RestorePending"

// migrateUnsupportedTTL is how long a cluster is remembered as not supporting the
// migrate API before the operator re-probes it.
const migrateUnsupportedTTL = 30 * time.Minute

func (t *migrateTracker) get(nodeID uint64) (migrateProc, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p, ok := t.proc[nodeID]
	return p, ok
}

func (t *migrateTracker) put(nodeID uint64, p migrateProc) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.proc[nodeID] = p
}

func (t *migrateTracker) delete(nodeID uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.proc, nodeID)
}

// snapshot returns a copy of the tracked migrates, sorted by node ID for a stable
// status output.
func (t *migrateTracker) snapshot() []v1alpha1.DatanodeMigrateStatus {
	t.mu.Lock()
	defer t.mu.Unlock()

	out := make([]v1alpha1.DatanodeMigrateStatus, 0, len(t.proc))
	for nodeID, p := range t.proc {
		out = append(out, v1alpha1.DatanodeMigrateStatus{
			NodeID:      nodeID,
			ProcedureID: p.procedureID,
			Status:      p.status,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out
}

// reset rebuilds the tracker from persisted migrate state, keeping only the given
// node IDs. This scopes the tracker to the current migrate operation and drops
// stale entries left by an aborted previous operation.
func (t *migrateTracker) reset(migrating []v1alpha1.DatanodeMigrateStatus, keep []uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	keepSet := make(map[uint64]struct{}, len(keep))
	for _, id := range keep {
		keepSet[id] = struct{}{}
	}

	t.proc = make(map[uint64]migrateProc)
	for _, s := range migrating {
		if s.ProcedureID == "" {
			continue
		}
		if _, ok := keepSet[s.NodeID]; ok {
			t.proc[s.NodeID] = migrateProc{procedureID: s.ProcedureID, status: s.Status}
		}
	}
}

func (d *DatanodeDeployer) getMigrateTracker(cluster *v1alpha1.GreptimeDBCluster) *migrateTracker {
	key := client.ObjectKeyFromObject(cluster)
	value, _ := d.migrateTrackers.LoadOrStore(key, &migrateTracker{proc: map[uint64]migrateProc{}})
	return value.(*migrateTracker)
}

// retryMigrate wraps a migrate error with a fine-grained retry delay computed from
// the cluster's persisted MigrateFailures counter. Only transient and failed
// migrate errors are wrapped; every other error (in-progress, unsupported, or a
// non-migrate error) passes through unchanged so the existing handling still
// applies. The incremented counter is persisted to status so the backoff
// survives an operator restart.
func (d *DatanodeDeployer) retryMigrate(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, err error) error {
	if err == nil {
		return nil
	}

	// These are handled by the controller's fixed-requeue paths and must not be
	// treated as a migrate failure.
	if stderrors.Is(err, deployer.ErrMigrateInProgress) || stderrors.Is(err, deployer.ErrSyncNotReady) {
		return err
	}

	class := common.ClassifyMigrateError(err)
	if class != common.MigrateErrorTransient && class != common.MigrateErrorFailed {
		return err
	}

	cluster.Status.Datanode.MigrateFailures++
	after := common.MigrateRetryDelay(cluster.Status.Datanode.MigrateFailures, class)

	// metav1.Time truncates fractional seconds on JSON serialization, so round
	// the deadline up to the next whole second. Otherwise a short delay such as
	// one second could be persisted as almost nothing (e.g. now+.9s -> now).
	retryAt := metav1.NewTime(time.Now().Add(after).Truncate(time.Second).Add(time.Second))
	cluster.Status.Datanode.MigrateRetryAt = &retryAt

	klog.Warningf("Migrate failed for cluster %s/%s; will retry after %s (failures=%d): %v",
		cluster.Namespace, cluster.Name, after, cluster.Status.Datanode.MigrateFailures, err)

	// Persist the counter and deadline even though the caller also persists the
	// migrate tracker, so failure paths that return without a tracker update
	// (e.g. mark-schedulable) still record the backoff before the operator can
	// restart. This write re-enqueues the cluster, but migrateRetryDelay gates the
	// next metasrv call until MigrateRetryAt.
	if perr := d.persistMigrateRetryState(ctx, cluster); perr != nil {
		klog.Errorf("Failed to persist migrate retry state: %s", perr)
	}

	return &deployer.RetryError{After: after, Cause: err}
}

// persistMigrateRetryState persists only the migrate retry fields, preserving the
// current migrating list. Persisting the whole status here would race with
// persistMigrateStatus (which drops the failed procedure) and could resurrect a
// dead procedure in status.datanode.migrating.
func (d *DatanodeDeployer) persistMigrateRetryState(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster) error {
	return retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		latest := new(v1alpha1.GreptimeDBCluster)
		if err := d.Get(ctx, client.ObjectKeyFromObject(cluster), latest); err != nil {
			return err
		}
		latest.Status.Datanode.MigrateFailures = cluster.Status.Datanode.MigrateFailures
		if cluster.Status.Datanode.MigrateRetryAt != nil {
			latest.Status.Datanode.MigrateRetryAt = cluster.Status.Datanode.MigrateRetryAt.DeepCopy()
		} else {
			latest.Status.Datanode.MigrateRetryAt = nil
		}
		return d.Status().Update(ctx, latest)
	})
}

// migrateRetryDelay returns the remaining time until the next migrate retry is
// allowed, or zero when the deadline has passed or is not set.
func (d *DatanodeDeployer) migrateRetryDelay(cluster *v1alpha1.GreptimeDBCluster) time.Duration {
	retryAt := cluster.Status.Datanode.MigrateRetryAt
	if retryAt == nil {
		return 0
	}
	if remaining := time.Until(retryAt.Time); remaining > 0 {
		return remaining
	}
	return 0
}

// markDatanodeSchedulable marks a datanode schedulable, honoring the migrate retry
// deadline and applying the migrate backoff on transient failures.
func (d *DatanodeDeployer) markDatanodeSchedulable(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, nodeID uint64) error {
	return d.markDatanodeSchedulableWithMetaURL(ctx, cluster, common.GetMetaHTTPServiceURL(cluster), nodeID)
}

func (d *DatanodeDeployer) markDatanodeSchedulableWithMetaURL(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, metaURL string, nodeID uint64) error {
	if remaining := d.migrateRetryDelay(cluster); remaining > 0 {
		return &deployer.RetryError{After: remaining}
	}
	if err := common.MarkDatanodeSchedulable(ctx, metaURL, nodeID); err != nil {
		if stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
			d.markMigrateUnsupported(cluster)
			return nil
		}
		return d.retryMigrate(ctx, cluster, err)
	}

	// The node is schedulable again and can own leaders, so a completed-migrate
	// marker recorded for it (e.g. by a previous rolling upgrade) is stale.
	// Clear it so a later migrate operation re-migrates the node instead of trusting
	// the stale marker. The caller persists the status.
	d.clearMigrateMarker(cluster, nodeID)
	return nil
}

// clearMigrateMarker removes the completed-migrate entry for nodeID from the
// in-memory tracker and the in-memory migrating status. The caller persists the
// status (persistMigrateRegion or clearMigrateState), so a failed status write
// retries the whole operation instead of leaving the marker half-cleared.
func (d *DatanodeDeployer) clearMigrateMarker(cluster *v1alpha1.GreptimeDBCluster, nodeID uint64) {
	tracker := d.getMigrateTracker(cluster)
	tracker.delete(nodeID)

	migrating := cluster.Status.Datanode.Migrating
	kept := make([]v1alpha1.DatanodeMigrateStatus, 0, len(migrating))
	for _, s := range migrating {
		if s.NodeID != nodeID {
			kept = append(kept, s)
		}
	}
	cluster.Status.Datanode.Migrating = kept
}

func (d *DatanodeDeployer) isMigrateUnsupported(cluster *v1alpha1.GreptimeDBCluster) bool {
	value, ok := d.migrateUnsupported.Load(client.ObjectKeyFromObject(cluster))
	if !ok {
		return false
	}
	expiresAt, ok := value.(time.Time)
	if !ok {
		return false
	}
	if time.Now().After(expiresAt) {
		d.migrateUnsupported.Delete(client.ObjectKeyFromObject(cluster))
		return false
	}
	return true
}

func (d *DatanodeDeployer) markMigrateUnsupported(cluster *v1alpha1.GreptimeDBCluster) {
	d.migrateUnsupported.Store(client.ObjectKeyFromObject(cluster), time.Now().Add(migrateUnsupportedTTL))
}

// ensureDatanodeScaleSafety migrates datanodes before they are removed by a
// scale-down and restores scheduling for datanodes added by a scale-up.
func (d *DatanodeDeployer) ensureDatanodeScaleSafety(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, newSts, oldSts *appsv1.StatefulSet) error {
	if newSts.Spec.Replicas == nil || oldSts.Spec.Replicas == nil {
		return nil
	}

	spec, _, err := datanodeSpecForStatefulSet(cluster, newSts.Name)
	if err != nil {
		return err
	}
	if !spec.IsMigrateRegionEnabled() {
		return nil
	}

	newReplicas := *newSts.Spec.Replicas
	oldReplicas := *oldSts.Spec.Replicas

	switch {
	case newReplicas < oldReplicas:
		migrated, err := d.migrateScaleDownPods(ctx, cluster, newSts, newReplicas, oldReplicas)
		if err != nil {
			return err
		}
		if !migrated {
			return deployer.ErrMigrateInProgress
		}
	case newReplicas > oldReplicas:
		settled, err := d.settleLiveScaleDownMigrates(ctx, cluster, newSts.Name, oldReplicas)
		if err != nil {
			return err
		}
		if !settled {
			return deployer.ErrMigrateInProgress
		}
		return d.markScaleUpPodsSchedulable(ctx, cluster, newSts, oldReplicas, newReplicas)
	default:
		// Replica counts match. A scale-down that completed on a previous
		// reconcile has now taken effect, so the completed-migrate markers it left
		// in status are stale. Clear them, but only when no rolling upgrade is in
		// progress so an in-flight rolling-upgrade migrate entry is not dropped.
		if cluster.Status.Datanode.MigrateRegion == nil {
			// A scale-down may also have been cancelled (or changed to a larger
			// target) while a drain was in flight. Wait for any live-node drain to
			// settle and restore its scheduling before clearing the state.
			settled, err := d.settleLiveScaleDownMigrates(ctx, cluster, newSts.Name, oldReplicas)
			if err != nil {
				return err
			}
			if !settled {
				return deployer.ErrMigrateInProgress
			}
			return d.clearMigrateState(ctx, cluster)
		}
	}

	return nil
}

// migrateScaleDownPods migrates the datanodes whose StatefulSet ordinals fall in
// [newReplicas, oldReplicas). It returns true only when every node is fully migrated.
func (d *DatanodeDeployer) migrateScaleDownPods(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, sts *appsv1.StatefulSet, newReplicas, oldReplicas int32) (bool, error) {
	return d.migrateScaleDownPodsWithMetaURL(ctx, cluster, sts, newReplicas, oldReplicas, common.GetMetaHTTPServiceURL(cluster))
}

func (d *DatanodeDeployer) migrateScaleDownPodsWithMetaURL(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, sts *appsv1.StatefulSet, newReplicas, oldReplicas int32, metaURL string) (bool, error) {
	if newReplicas <= 0 {
		// Scaling to zero has no surviving datanode to receive the regions, so a
		// drain cannot make progress. Preserve the legacy direct scale-to-zero
		// behavior instead of retrying forever.
		return true, nil
	}

	groupID, startNodeID, err := d.datanodeNodeIDParams(cluster, sts.Name)
	if err != nil {
		return false, err
	}

	if d.isMigrateUnsupported(cluster) {
		// Older metasrv without the migrate API: fall back to the previous
		// scale-down behavior (rely on region failover).
		return true, nil
	}

	tracker := d.getMigrateTracker(cluster)

	// Keep every persisted entry that still belongs to a live datanode. If the
	// desired replica count changes while a scale-down is in flight, a node that
	// was previously departing can become a survivor (or vice versa); dropping
	// its running procedure here would let another drain start concurrently and
	// break serialization.
	liveNodeIDs := make([]uint64, 0, oldReplicas)
	liveNodeSet := make(map[uint64]struct{}, oldReplicas)
	for ordinal := int32(0); ordinal < oldReplicas; ordinal++ {
		id := common.DatanodeNodeID(ordinal, groupID, startNodeID)
		liveNodeIDs = append(liveNodeIDs, id)
		liveNodeSet[id] = struct{}{}
	}
	tracker.reset(cluster.Status.Datanode.Migrating, liveNodeIDs)

	departing := make(map[uint64]struct{}, oldReplicas-newReplicas)
	nodeIDs := make([]uint64, 0, oldReplicas-newReplicas)
	for ordinal := newReplicas; ordinal < oldReplicas; ordinal++ {
		nodeID := common.DatanodeNodeID(ordinal, groupID, startNodeID)
		nodeIDs = append(nodeIDs, nodeID)
		departing[nodeID] = struct{}{}
	}

	// A previously-drained node may now be a survivor after the desired replica
	// count increased. Wait for its procedure to settle, then lift its fence and
	// clear its marker so it can serve and receive regions again.
	for _, st := range tracker.snapshot() {
		nodeID := st.NodeID
		if _, ok := liveNodeSet[nodeID]; !ok {
			continue
		}
		if _, ok := departing[nodeID]; ok {
			continue
		}
		done, err := d.waitTrackedMigrate(ctx, cluster, metaURL, tracker, nodeID)
		if err != nil {
			if perr := d.persistMigrateStatus(ctx, cluster, tracker); perr != nil {
				klog.Errorf("Failed to update migrate status after waiting for retained datanode %d: %s", nodeID, perr)
			}
			return false, err
		}
		if !done {
			if err := d.persistMigrateStatus(ctx, cluster, tracker); err != nil {
				return false, err
			}
			return false, nil
		}
		if err := d.restoreSchedulingForRetainedNode(ctx, cluster, metaURL, tracker, nodeID); err != nil {
			return false, err
		}
	}

	// A node whose scheduling restoration was pending can become a departing
	// node again if the desired replica count changes back. Its marker is kept
	// until a replacement drain is actually accepted (see migrateNode), so a
	// retry deadline or failed submission cannot erase the outstanding
	// restoration obligation.

	// Poll any already-running drain on a still-departing node before starting a
	// new one. The node list is reconstructed on every reconcile; when the
	// desired replica count changes, a new lower ordinal can appear first while a
	// higher ordinal's drain is still running, and submitting it immediately
	// would run two drains concurrently.
	for _, st := range tracker.snapshot() {
		nodeID := st.NodeID
		if _, ok := departing[nodeID]; !ok || st.Status == common.ProcedureStateDone || st.Status == migrateStatusRestorePending {
			continue
		}
		migrated, err := d.migrateNode(ctx, cluster, metaURL, tracker, nodeID, nil)
		if stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
			klog.Warningf("metasrv %q does not support datanode migrate; skipping migrate and falling back to direct scale-down", metaURL)
			d.markMigrateUnsupported(cluster)
			return true, nil
		}
		if err != nil {
			if perr := d.persistMigrateStatus(ctx, cluster, tracker); perr != nil {
				klog.Errorf("Failed to update migrate status after migrate error: %s", perr)
			}
			return false, err
		}
		if !migrated {
			if err := d.persistMigrateStatus(ctx, cluster, tracker); err != nil {
				return false, err
			}
			return false, nil
		}
	}

	allMigrated := true
	for _, nodeID := range nodeIDs {
		if proc, ok := tracker.get(nodeID); ok && proc.status == common.ProcedureStateDone {
			continue
		}
		// Keep metasrv's per-region placement selection (e.g. to avoid placing a
		// region on a node that already hosts its follower), but serialize the
		// drains. A drain fences its node as unschedulable before migrating, so
		// after the first node completes, later drains will not migrate regions
		// onto it.
		migrated, err := d.migrateNode(ctx, cluster, metaURL, tracker, nodeID, nil)
		if stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
			klog.Warningf("metasrv %q does not support datanode migrate; skipping migrate and falling back to direct scale-down", metaURL)
			d.markMigrateUnsupported(cluster)
			return true, nil
		}
		if err != nil {
			// Persist the tracker (with any failed procedure removed) so the next
			// reconcile resubmits a fresh migrate instead of polling a dead procedure.
			if perr := d.persistMigrateStatus(ctx, cluster, tracker); perr != nil {
				klog.Errorf("Failed to update migrate status after migrate error: %s", perr)
			}
			return false, err
		}
		if !migrated {
			allMigrated = false
			// Wait for this node to finish draining before submitting the next
			// one, so its fence is visible to metasrv's target selection.
			break
		}
	}

	if err := d.persistMigrateStatus(ctx, cluster, tracker); err != nil {
		return false, err
	}
	return allMigrated, nil
}

// waitTrackedMigrate polls an already-submitted migrate procedure without
// submitting a new drain. It returns true once the procedure reaches a terminal
// state (or disappears), so the caller can restore scheduling for a node that is
// no longer being removed.
func (d *DatanodeDeployer) waitTrackedMigrate(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, metaURL string, tracker *migrateTracker, nodeID uint64) (bool, error) {
	proc, ok := tracker.get(nodeID)
	if !ok || proc.status == common.ProcedureStateDone || proc.status == migrateStatusRestorePending {
		return true, nil
	}

	status, procError, err := common.ProcedureStatus(ctx, metaURL, proc.procedureID)
	if err != nil {
		if stderrors.Is(err, common.ErrDatanodeMigrateProcedureNotFound) {
			// Nothing is left to poll, but keep the marker until scheduling is
			// actually restored. A missing procedure does not establish that the
			// drain succeeded, so mark RestorePending instead of Done.
			proc.status = migrateStatusRestorePending
			tracker.put(nodeID, proc)
			return true, nil
		}
		if stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
			d.markMigrateUnsupported(cluster)
			tracker.delete(nodeID)
			return true, nil
		}
		return false, err
	}
	proc.status = status
	tracker.put(nodeID, proc)

	switch status {
	case common.ProcedureStateDone:
		return true, nil
	case common.ProcedureStateFailed, common.ProcedureStatePoisoned:
		klog.Warningf("Scale-down migrate procedure %s for datanode %d ended in state %s: %s; restoring scheduling for the surviving node", proc.procedureID, nodeID, status, procError)
		proc.status = migrateStatusRestorePending
		tracker.put(nodeID, proc)
		return true, nil
	default:
		return false, nil
	}
}

// restoreSchedulingForRetainedNode persists RestorePending before lifting the
// fence, then removes the marker only after both scheduling restoration and the
// marker-removal status write succeed. If any step fails, the persisted state
// stays RestorePending so the next reconcile retries safely instead of leaving a
// stale Done marker that could authorize an unmigrated scale-down.
func (d *DatanodeDeployer) restoreSchedulingForRetainedNode(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, metaURL string, tracker *migrateTracker, nodeID uint64) error {
	proc, ok := tracker.get(nodeID)
	if !ok {
		proc = migrateProc{}
	}
	proc.status = migrateStatusRestorePending
	tracker.put(nodeID, proc)
	if err := d.persistMigrateStatus(ctx, cluster, tracker); err != nil {
		return err
	}
	if err := d.markDatanodeSchedulableWithMetaURL(ctx, cluster, metaURL, nodeID); err != nil {
		return err
	}
	d.clearMigrateMarker(cluster, nodeID)
	return d.persistMigrateStatus(ctx, cluster, tracker)
}

// settleLiveScaleDownMigrates waits for any in-flight scale-down drains on live
// nodes to settle and restores their scheduling. It is used when a scale-down is
// cancelled or turned into a scale-up while a drain is still running.
func (d *DatanodeDeployer) settleLiveScaleDownMigrates(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, stsName string, oldReplicas int32) (bool, error) {
	if len(cluster.Status.Datanode.Migrating) == 0 || d.isMigrateUnsupported(cluster) {
		return true, nil
	}

	groupID, startNodeID, err := d.datanodeNodeIDParams(cluster, stsName)
	if err != nil {
		return false, err
	}

	liveNodeIDs := make([]uint64, 0, oldReplicas)
	for ordinal := int32(0); ordinal < oldReplicas; ordinal++ {
		liveNodeIDs = append(liveNodeIDs, common.DatanodeNodeID(ordinal, groupID, startNodeID))
	}

	tracker := d.getMigrateTracker(cluster)
	tracker.reset(cluster.Status.Datanode.Migrating, liveNodeIDs)
	entries := tracker.snapshot()
	if len(entries) == 0 {
		return true, nil
	}
	metaURL := common.GetMetaHTTPServiceURL(cluster)

	for _, st := range entries {
		done, err := d.waitTrackedMigrate(ctx, cluster, metaURL, tracker, st.NodeID)
		if err != nil {
			if perr := d.persistMigrateStatus(ctx, cluster, tracker); perr != nil {
				klog.Errorf("Failed to update migrate status after waiting for datanode %d: %s", st.NodeID, perr)
			}
			return false, err
		}
		if !done {
			if err := d.persistMigrateStatus(ctx, cluster, tracker); err != nil {
				return false, err
			}
			return false, nil
		}
		if err := d.restoreSchedulingForRetainedNode(ctx, cluster, metaURL, tracker, st.NodeID); err != nil {
			return false, err
		}
	}
	return true, nil
}

// migrateNode ensures the given datanode has no leader regions left. It returns:
//   - (true, nil) when the node is migrated,
//   - (false, nil) when a migrate is still in progress,
//   - (false, err) on failure.
func (d *DatanodeDeployer) migrateNode(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, metaURL string, tracker *migrateTracker, nodeID uint64, targetNodeID *uint64) (bool, error) {
	// Honor the retry deadline before any metasrv call, whether submitting a
	// fresh migrate or polling a tracked procedure. Requeue for the remaining
	// delay rather than polling every fixed interval.
	if remaining := d.migrateRetryDelay(cluster); remaining > 0 {
		return false, &deployer.RetryError{After: remaining}
	}

	proc, ok := tracker.get(nodeID)
	if ok && proc.status == migrateStatusRestorePending {
		// Scheduling restoration was pending; a new drain for this node must
		// start a fresh procedure instead of polling the old one. Keep the
		// marker in the tracker until SubmitDatanodeMigrate succeeds, so a
		// retry deadline or transient failure does not lose the obligation.
		ok = false
	}
	if ok && proc.status == common.ProcedureStateDone {
		// The node was migrated in a previous reconcile. The completed migrate is
		// kept in the tracker so a multi-node scale-down does not resubmit a
		// no-op migrate for this node while another node is still migrating.
		return true, nil
	}
	if !ok || proc.procedureID == "" {
		id, err := common.SubmitDatanodeMigrate(ctx, metaURL, nodeID, targetNodeID)
		if err != nil {
			if stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
				return false, fmt.Errorf("%w: node %d", common.ErrDatanodeMigrateUnsupported, nodeID)
			}
			if stderrors.Is(err, common.ErrDatanodeMigrateRunning) {
				// A migrate submitted by a previous operator instance or a concurrent
				// reconcile is still running; wait and resubmit once it settles.
				klog.V(2).Infof("datanode %d is already being migrated; waiting for it to finish", nodeID)
				return false, nil
			}
			return false, d.retryMigrate(ctx, cluster, err)
		}
		proc = migrateProc{procedureID: id, status: common.ProcedureStateRunning}
		tracker.put(nodeID, proc)
	}

	status, procError, err := common.ProcedureStatus(ctx, metaURL, proc.procedureID)
	if err != nil {
		if stderrors.Is(err, common.ErrDatanodeMigrateProcedureNotFound) {
			// metasrv garbage-collected the procedure after it finished or failed.
			// Keep a RestorePending marker so a node that becomes a survivor still
			// gets its scheduling restored; while it remains departing, migrateNode
			// starts a fresh drain once the retry deadline passes.
			proc.status = migrateStatusRestorePending
			tracker.put(nodeID, proc)
			return false, d.retryMigrate(ctx, cluster, fmt.Errorf("%w: procedure %s no longer exists", common.ErrDatanodeMigrateFailed, proc.procedureID))
		}
		return false, d.retryMigrate(ctx, cluster, err)
	}
	proc.status = status

	switch status {
	case common.ProcedureStateDone:
		// Keep the completed migrate in the tracker with a terminal status instead
		// of deleting it. A multi-node scale-down re-runs migrateNode for every
		// remaining ordinal on each reconcile; without the Done marker it would
		// resubmit a no-op migrate for the already-migrated node while the others
		// are still migrating. The marker is dropped when the tracker is reset
		// for the next operation or cleared on scale-up.
		tracker.put(nodeID, migrateProc{procedureID: proc.procedureID, status: common.ProcedureStateDone})
		// The node migrated, so reset the retry backoff. The caller persists the
		// reset together with the tracker update.
		cluster.Status.Datanode.MigrateFailures = 0
		cluster.Status.Datanode.MigrateRetryAt = nil
		klog.Infof("Migrated datanode %d", nodeID)
		return true, nil
	case common.ProcedureStateFailed, common.ProcedureStatePoisoned:
		// Preserve the obligation as RestorePending: if the target later changes
		// and this node survives, its scheduling fence must still be lifted; if it
		// remains departing, a fresh drain is submitted after the retry backoff.
		proc.status = migrateStatusRestorePending
		tracker.put(nodeID, proc)
		msg := fmt.Sprintf("migrate procedure %s for datanode %d ended in state %s", proc.procedureID, nodeID, status)
		if procError != "" {
			msg = fmt.Sprintf("%s: %s", msg, procError)
		}
		return false, d.retryMigrate(ctx, cluster, fmt.Errorf("%w: %s", common.ErrDatanodeMigrateFailed, msg))
	default:
		// Running, Retrying, PrepareRollback, or RollingBack.
		tracker.put(nodeID, proc)
		return false, nil
	}
}

// persistMigrateStatus mirrors the tracker into the cluster's DatanodeStatus.Migrating.
func (d *DatanodeDeployer) persistMigrateStatus(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, tracker *migrateTracker) error {
	migrating := tracker.snapshot()

	// Compare against the persisted status, not the in-memory status:
	// clearMigrateMarker mutates both the tracker and cluster.Status, so an
	// in-memory comparison can skip persisting a marker removal and leave a
	// stale Done marker in the API server that a later scale-down would trust.
	persisted := new(v1alpha1.GreptimeDBCluster)
	if err := d.Get(ctx, client.ObjectKeyFromObject(cluster), persisted); err != nil {
		klog.Errorf("Failed to get cluster before updating migrate status: %s", err)
		return err
	}
	if reflect.DeepEqual(persisted.Status.Datanode.Migrating, migrating) {
		cluster.Status.Datanode.Migrating = migrating
		return nil
	}

	cluster.Status.Datanode.Migrating = migrating
	if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
		klog.Errorf("Failed to update migrate status: %s", err)
		return err
	}
	return nil
}

// ensureMigrateRegion migrates datanodes before a pod-restarting update (an
// image or config change) so leader regions are migrated away before the
// StatefulSet controller rolls the pods. It dispatches to the Scatter or Rotate
// policy based on the datanode's migrate-region policy.
func (d *DatanodeDeployer) ensureMigrateRegion(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, newSts, oldSts *appsv1.StatefulSet) error {
	if newSts.Spec.Replicas == nil || oldSts.Spec.Replicas == nil {
		return nil
	}
	if *newSts.Spec.Replicas != *oldSts.Spec.Replicas {
		// Scale changes are handled by ensureDatanodeScaleSafety.
		return nil
	}

	spec, _, err := datanodeSpecForStatefulSet(cluster, newSts.Name)
	if err != nil {
		return err
	}
	if !spec.IsMigrateRegionEnabled() {
		return nil
	}
	if d.isMigrateUnsupported(cluster) {
		// The migrate API is unavailable. If a rolling upgrade is already in
		// progress it cannot proceed: reset its state (and drop the temp group
		// while it cannot yet hold migrated regions) so the pods can restart
		// directly and the status does not stay stuck.
		if cluster.Status.Datanode.MigrateRegion != nil {
			return d.abortMigrateRegion(ctx, cluster)
		}
		return nil
	}

	// Continue an in-progress rolling upgrade even after the StatefulSet has been
	// patched (the next pods are not restarted yet), or start a new one on a pod
	// restart. This gate is policy-independent.
	if cluster.Status.Datanode.MigrateRegion == nil && !d.isOldPodRestart(*newSts, *oldSts) {
		return nil
	}

	if migrateRegionPolicy(spec, cluster.Status.Datanode.MigrateRegion) == v1alpha1.MigrateRegionPolicyRotate {
		return d.ensureRotateMigrateRegion(ctx, cluster, newSts, oldSts)
	}
	return d.ensureScatterMigrateRegion(ctx, cluster, newSts, oldSts)
}

// migrateRegionPolicy returns the policy a new or in-flight rolling upgrade
// should use. An in-flight rollout keeps the policy that started it, so it is
// not silently switched when the default changes across an operator upgrade.
// Rollouts started before DatanodeMigrateRegion.Policy existed leave it empty;
// for those, rotate-only phases identify a legacy Rotate rollout, an explicitly
// set Rotate spec policy is honored during the shared Migrate/Upgrade phases, and
// anything else falls back to the previous Scatter default.
func migrateRegionPolicy(spec *v1alpha1.DatanodeSpec, ru *v1alpha1.DatanodeMigrateRegion) v1alpha1.MigrateRegionPolicy {
	if ru == nil {
		return spec.GetMigrateRegionPolicy()
	}
	switch ru.Policy {
	case v1alpha1.MigrateRegionPolicyRotate:
		return v1alpha1.MigrateRegionPolicyRotate
	case v1alpha1.MigrateRegionPolicyScatter:
		return v1alpha1.MigrateRegionPolicyScatter
	}
	// Empty policy: the rollout predates DatanodeMigrateRegion.Policy. Those
	// rollouts defaulted to Scatter and could not reach the Rotate-only phases
	// below, so the PrepareTemp/Cleanup branch is defensive and normally dead.
	// It is kept so a malformed or hand-edited status still resolves to the
	// policy those phases belong to.
	if ru.Phase == v1alpha1.DatanodeMigrateRegionPhasePrepareTemp || ru.Phase == v1alpha1.DatanodeMigrateRegionPhaseCleanup {
		return v1alpha1.MigrateRegionPolicyRotate
	}
	if spec.MigrateRegionBeforeTermination != nil && spec.MigrateRegionBeforeTermination.Policy == v1alpha1.MigrateRegionPolicyRotate {
		return v1alpha1.MigrateRegionPolicyRotate
	}
	return v1alpha1.MigrateRegionPolicyScatter
}

// ensureScatterMigrateRegion implements the Scatter rolling update policy:
// it migrates one datanode at a time with no pinned target (metasrv scatters the
// leader regions to any available node), lowers the StatefulSet partition to
// restart that pod with the new version, and repeats down to ordinal 0. Migrating
// one node at a time guarantees there is always a schedulable target for the
// migrated regions.
func (d *DatanodeDeployer) ensureScatterMigrateRegion(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, newSts, oldSts *appsv1.StatefulSet) error {
	groupID, startNodeID, err := d.datanodeNodeIDParams(cluster, newSts.Name)
	if err != nil {
		return err
	}
	replicas := *oldSts.Spec.Replicas

	ru := cluster.Status.Datanode.MigrateRegion
	if ru == nil {
		ru = &v1alpha1.DatanodeMigrateRegion{
			Ordinal: replicas - 1,
			Phase:   v1alpha1.DatanodeMigrateRegionPhaseMigrate,
			Policy:  v1alpha1.MigrateRegionPolicyScatter,
		}
		cluster.Status.Datanode.MigrateRegion = ru
	}

	if ru.Ordinal < 0 {
		// All formal datanodes have been migrated and restarted. Clear the retry
		// state and the completed-migrate markers so the next unrelated operation
		// starts with a fresh backoff and an empty migrating list.
		cluster.Status.Datanode.MigrateRegion = nil
		cluster.Status.Datanode.Migrating = nil
		cluster.Status.Datanode.MigrateFailures = 0
		cluster.Status.Datanode.MigrateRetryAt = nil
		return d.persistMigrateRegion(ctx, cluster, nil)
	}

	switch ru.Phase {
	case v1alpha1.DatanodeMigrateRegionPhaseMigrate:
		return d.scatterMigrateFormalNode(ctx, cluster, groupID, startNodeID)
	case v1alpha1.DatanodeMigrateRegionPhaseUpgrade:
		return d.scatterUpgradeFormalNode(ctx, cluster, newSts, groupID, startNodeID)
	}
	return nil
}

// scatterMigrateFormalNode migrates the current formal datanode with no target so
// metasrv scatters its leader regions, then advances to the Upgrade phase.
func (d *DatanodeDeployer) scatterMigrateFormalNode(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, groupID, startNodeID int32) error {
	ru := cluster.Status.Datanode.MigrateRegion

	nodeID := common.DatanodeNodeID(ru.Ordinal, groupID, startNodeID)
	metaURL := common.GetMetaHTTPServiceURL(cluster)
	tracker := d.getMigrateTracker(cluster)
	tracker.reset(cluster.Status.Datanode.Migrating, []uint64{nodeID})

	migrated, err := d.migrateNode(ctx, cluster, metaURL, tracker, nodeID, nil)
	if stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
		d.markMigrateUnsupported(cluster)
		// Scatter has no temp group; clear the rollout status directly so it is
		// not left stuck in the in-memory Migrate phase.
		cluster.Status.Datanode.MigrateRegion = nil
		cluster.Status.Datanode.Migrating = nil
		cluster.Status.Datanode.MigrateFailures = 0
		cluster.Status.Datanode.MigrateRetryAt = nil
		return d.persistMigrateRegion(ctx, cluster, nil)
	}
	if err != nil {
		// Persist the tracker (with any failed procedure removed) so the next
		// reconcile resubmits a fresh migrate instead of polling a dead procedure.
		if perr := d.persistMigrateStatus(ctx, cluster, tracker); perr != nil {
			klog.Errorf("Failed to update migrate status after migrate error: %s", perr)
		}
		return err
	}

	if err := d.persistMigrateStatus(ctx, cluster, tracker); err != nil {
		return err
	}

	if !migrated {
		return d.persistMigrateRegion(ctx, cluster, deployer.ErrMigrateInProgress)
	}

	// Migrated: the builder lowers the partition from the rotation state so the
	// current pod is restarted.
	ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseUpgrade
	return d.persistMigrateRegion(ctx, cluster, nil)
}

// scatterUpgradeFormalNode waits for the current pod to be restarted with the new
// revision, marks it schedulable, and advances to the next node.
func (d *DatanodeDeployer) scatterUpgradeFormalNode(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, newSts *appsv1.StatefulSet, groupID, startNodeID int32) error {
	ru := cluster.Status.Datanode.MigrateRegion

	upgraded, err := d.isPodUpgraded(ctx, newSts, ru.Ordinal)
	if err != nil {
		return err
	}
	if !upgraded {
		return deployer.ErrSyncNotReady
	}

	// Mark the upgraded node schedulable so the next node can migrate into it.
	nodeID := common.DatanodeNodeID(ru.Ordinal, groupID, startNodeID)
	if err := d.markDatanodeSchedulable(ctx, cluster, nodeID); err != nil {
		return err
	}

	if ru.Ordinal == 0 {
		ru.Ordinal = -1
	} else {
		ru.Ordinal--
	}
	ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseMigrate
	return d.persistMigrateRegion(ctx, cluster, nil)
}

// ensureRotateMigrateRegion implements the Rotate rolling update policy: it migrates one
// formal datanode at a time into a temp datanode group, lowers the StatefulSet
// partition to restart that pod with the new version, and rotates the regions
// across the nodes (N+1 rounds).
func (d *DatanodeDeployer) ensureRotateMigrateRegion(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, newSts, oldSts *appsv1.StatefulSet) error {
	groupID, startNodeID, err := d.datanodeNodeIDParams(cluster, newSts.Name)
	if err != nil {
		return err
	}
	replicas := *oldSts.Spec.Replicas

	ru := cluster.Status.Datanode.MigrateRegion
	if ru == nil {
		ru = &v1alpha1.DatanodeMigrateRegion{
			Ordinal: replicas - 1,
			Phase:   v1alpha1.DatanodeMigrateRegionPhasePrepareTemp,
			Policy:  v1alpha1.MigrateRegionPolicyRotate,
		}
		cluster.Status.Datanode.MigrateRegion = ru
		// Requeue so the temp datanode group is generated and created before the
		// first migrate targets it.
		return d.persistMigrateRegion(ctx, cluster, deployer.ErrMigrateInProgress)
	}

	// Finish the Cleanup phase regardless of the ordinal: a normal completion
	// reaches Cleanup via ordinal -1, while an aborted rollout transitions to
	// Cleanup with its original ordinal. Handling it here also survives an
	// operator restart that loses the in-memory unsupported-API cache.
	if ru.Phase == v1alpha1.DatanodeMigrateRegionPhaseCleanup {
		return d.rotateTempGroupFinish(ctx, cluster, groupID, startNodeID)
	}

	if ru.Ordinal < 0 {
		return d.rotateTempGroupFinish(ctx, cluster, groupID, startNodeID)
	}

	switch ru.Phase {
	case v1alpha1.DatanodeMigrateRegionPhasePrepareTemp:
		return d.prepareTempGroup(ctx, cluster, groupID, startNodeID, replicas)
	case v1alpha1.DatanodeMigrateRegionPhaseMigrate:
		return d.rotateMigrateFormalNode(ctx, cluster, common.GetMetaHTTPServiceURL(cluster), groupID, startNodeID, replicas)
	case v1alpha1.DatanodeMigrateRegionPhaseUpgrade:
		return d.rotateUpgradeFormalNode(ctx, cluster, newSts, groupID, startNodeID, replicas)
	}
	return nil
}

// prepareTempGroup waits for the auto-generated temp datanode group to be ready
// before the Rotate rolling upgrade migrates the first formal datanode into it.
func (d *DatanodeDeployer) prepareTempGroup(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, groupID, startNodeID, replicas int32) error {
	ru := cluster.Status.Datanode.MigrateRegion

	tempName := common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind, tempDatanodeGroupName)
	ready, _, err := d.getStatefulSetStatus(ctx, cluster.Namespace, tempName)
	if err != nil {
		return err
	}
	if !ready {
		// The temp StatefulSet has been generated (MigrateRegion != nil) but its
		// pod is not ready yet. Wait without patching the formal StatefulSet.
		return d.persistMigrateRegion(ctx, cluster, deployer.ErrMigrateInProgress)
	}

	// The temp node reuses a fixed node ID (1<<32 | 0) across rolling upgrades.
	// A previous rotation migrated it before deleting the temp group, which leaves
	// it unschedulable in metasrv. Reset it so it can be used as a migrate target.
	tempNodeID, err := d.tempDatanodeNodeID(cluster)
	if err != nil {
		return err
	}
	if err := d.markDatanodeSchedulable(ctx, cluster, tempNodeID); err != nil {
		return err
	}

	// If marking the temp node schedulable revealed the migrate API is
	// unsupported, route straight to Cleanup before the in-memory Migrate phase
	// can be persisted by the controller's Running -> Updating transition, so the
	// empty temp group is dropped instead of leaked.
	if d.isMigrateUnsupported(cluster) {
		ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseCleanup
		return d.persistMigrateRegion(ctx, cluster, deployer.ErrMigrateInProgress)
	}

	ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseMigrate
	return d.rotateMigrateFormalNode(ctx, cluster, common.GetMetaHTTPServiceURL(cluster), groupID, startNodeID, replicas)
}

// rotateMigrateFormalNode migrates the current formal datanode into its rotation
// target, then lowers the StatefulSet partition so the pod restarts with the new
// version.
func (d *DatanodeDeployer) rotateMigrateFormalNode(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, metaURL string, groupID, startNodeID, replicas int32) error {
	ru := cluster.Status.Datanode.MigrateRegion

	target, err := d.rotateTargetNodeID(cluster, ru.Ordinal, replicas, groupID, startNodeID)
	if err != nil {
		return err
	}

	nodeID := common.DatanodeNodeID(ru.Ordinal, groupID, startNodeID)
	tracker := d.getMigrateTracker(cluster)
	tracker.reset(cluster.Status.Datanode.Migrating, []uint64{nodeID})

	migrated, err := d.migrateNode(ctx, cluster, metaURL, tracker, nodeID, target)

	// Once the highest ordinal's drain may have started, the temp group may hold
	// leader regions. Persist that across retries so a later 404 does not trigger
	// a destructive temp-group cleanup while the temp group may still have data.
	// A procedure recorded by migrateNode counts as acceptance even when the
	// subsequent status poll returns a bare 404 in the same call.
	_, acceptedAfter := tracker.get(nodeID)
	migrateAcceptedChanged := false
	if ru.Ordinal == replicas-1 && !ru.MigrateAccepted {
		if acceptedAfter || !stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
			ru.MigrateAccepted = true
			migrateAcceptedChanged = true
		}
	}

	if stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
		d.markMigrateUnsupported(cluster)
		// Only a fresh rejection of the first submission proves the temp group is
		// empty; if a drain may have started (MigrateAccepted) it must be preserved.
		if ru.Ordinal == replicas-1 && !ru.MigrateAccepted {
			ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseCleanup
			return d.persistMigrateRegion(ctx, cluster, deployer.ErrMigrateInProgress)
		}
		// A later drain 404'd, or acceptance is uncertain; an earlier/current
		// migrate may have moved regions into the temp group. Preserve it and
		// clear the rollout status.
		cluster.Status.Datanode.MigrateRegion = nil
		cluster.Status.Datanode.Migrating = nil
		cluster.Status.Datanode.MigrateFailures = 0
		cluster.Status.Datanode.MigrateRetryAt = nil
		return d.persistMigrateRegion(ctx, cluster, nil)
	}
	if err != nil {
		// Persist the tracker (with any failed procedure removed) so the next
		// reconcile resubmits a fresh migrate instead of polling a dead procedure.
		if perr := d.persistMigrateStatus(ctx, cluster, tracker); perr != nil {
			klog.Errorf("Failed to update migrate status after migrate error: %s", perr)
		}
		// MigrateAccepted is part of the rolling-upgrade status and must survive
		// the retry even when the tracker was already empty (e.g. a dropped
		// procedure).
		if migrateAcceptedChanged {
			if perr := d.persistMigrateRegion(ctx, cluster, nil); perr != nil {
				klog.Errorf("Failed to persist migrate acceptance: %s", perr)
			}
		}
		return err
	}

	if err := d.persistMigrateStatus(ctx, cluster, tracker); err != nil {
		return err
	}

	if !migrated {
		return d.persistMigrateRegion(ctx, cluster, deployer.ErrMigrateInProgress)
	}

	// Migrated: the builder lowers the partition from the rotation state so the
	// current pod is restarted.
	ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseUpgrade
	return d.persistMigrateRegion(ctx, cluster, nil)
}

// rotateUpgradeFormalNode waits for the current pod to be restarted with the new
// revision, marks it schedulable, and advances to the next node.
func (d *DatanodeDeployer) rotateUpgradeFormalNode(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, newSts *appsv1.StatefulSet, groupID, startNodeID, replicas int32) error {
	ru := cluster.Status.Datanode.MigrateRegion

	upgraded, err := d.isPodUpgraded(ctx, newSts, ru.Ordinal)
	if err != nil {
		return err
	}
	if !upgraded {
		return deployer.ErrSyncNotReady
	}

	// Mark the upgraded node schedulable so the next node can migrate into it.
	nodeID := common.DatanodeNodeID(ru.Ordinal, groupID, startNodeID)
	if err := d.markDatanodeSchedulable(ctx, cluster, nodeID); err != nil {
		return err
	}

	if ru.Ordinal == 0 {
		ru.Ordinal = -1
	} else {
		ru.Ordinal--
	}
	ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseMigrate
	return d.persistMigrateRegion(ctx, cluster, nil)
}

// rotateMigrateTempGroup migrates the temp group to the last formal node and finishes
// the rotation.
func (d *DatanodeDeployer) rotateMigrateTempGroup(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, groupID, startNodeID int32) error {
	tempNodeID, err := d.tempDatanodeNodeID(cluster)
	if err != nil {
		return err
	}

	target := common.DatanodeNodeID(0, groupID, startNodeID)
	metaURL := common.GetMetaHTTPServiceURL(cluster)
	tracker := d.getMigrateTracker(cluster)
	tracker.reset(cluster.Status.Datanode.Migrating, []uint64{tempNodeID})

	migrated, err := d.migrateNode(ctx, cluster, metaURL, tracker, tempNodeID, &target)
	if stderrors.Is(err, common.ErrDatanodeMigrateUnsupported) {
		d.markMigrateUnsupported(cluster)
		// The temp group holds migrated leader regions at this point; preserve it
		// and clear the rollout status so the cluster does not stay stuck.
		cluster.Status.Datanode.MigrateRegion = nil
		cluster.Status.Datanode.Migrating = nil
		cluster.Status.Datanode.MigrateFailures = 0
		cluster.Status.Datanode.MigrateRetryAt = nil
		return d.persistMigrateRegion(ctx, cluster, nil)
	}
	if err != nil {
		// Persist the tracker (with any failed procedure removed) so the next
		// reconcile resubmits a fresh temp migrate instead of polling a dead
		// procedure.
		if perr := d.persistMigrateStatus(ctx, cluster, tracker); perr != nil {
			klog.Errorf("Failed to update migrate status after migrate error: %s", perr)
		}
		return err
	}

	if err := d.persistMigrateStatus(ctx, cluster, tracker); err != nil {
		return err
	}

	if !migrated {
		return d.persistMigrateRegion(ctx, cluster, deployer.ErrMigrateInProgress)
	}

	// The temp node has been migrated. Move to the cleanup phase and keep
	// MigrateRegion non-nil until deleteTempGroup succeeds, so a transient
	// deletion failure is retried on the next reconcile.
	ru := cluster.Status.Datanode.MigrateRegion
	ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseCleanup
	return d.persistMigrateRegion(ctx, cluster, nil)
}

// rotateTempGroupFinish finishes the Rotate rolling upgrade once the temp node
// has been migrated: it deletes the temp group resources and then clears the
// rolling upgrade status. The cleanup phase is persisted so deletion failures
// are retried.
func (d *DatanodeDeployer) rotateTempGroupFinish(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, groupID, startNodeID int32) error {
	ru := cluster.Status.Datanode.MigrateRegion
	if ru != nil && ru.Phase == v1alpha1.DatanodeMigrateRegionPhaseCleanup {
		if err := d.deleteTempGroup(ctx, cluster); err != nil {
			return err
		}
		cluster.Status.Datanode.MigrateRegion = nil
		cluster.Status.Datanode.Migrating = nil
		cluster.Status.Datanode.MigrateFailures = 0
		cluster.Status.Datanode.MigrateRetryAt = nil
		return d.persistMigrateRegion(ctx, cluster, nil)
	}

	return d.rotateMigrateTempGroup(ctx, cluster, groupID, startNodeID)
}

// deleteTempGroup deletes the auto-generated temp datanode group resources after
// a Rotate rolling upgrade has completed successfully. If the rolling upgrade
// fails, MigrateRegion is left non-nil and this is never called, so the temp
// group is kept for debugging and retrying.
func (d *DatanodeDeployer) deleteTempGroup(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster) error {
	tempName := common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind, tempDatanodeGroupName)

	for _, obj := range []client.Object{
		&appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: cluster.Namespace}},
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: cluster.Namespace}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: cluster.Namespace}},
		&monitoringv1.PodMonitor{ObjectMeta: metav1.ObjectMeta{Name: tempName, Namespace: cluster.Namespace}},
	} {
		if err := d.Delete(ctx, obj); err != nil && !errors.IsNotFound(err) && !meta.IsNoMatchError(err) {
			return err
		}
	}

	// Clean up the temp datanode's PVCs according to storageRetainPolicy, the
	// same way the formal datanode's PVCs are handled during cluster cleanup.
	// Retain (the default) keeps the PVCs, which is important when the cluster
	// is deleted mid-rotation while the temp group may still hold migrated
	// leader regions.
	tempFS := tempDatanodeFileStorage(cluster)
	if tempFS != nil && !tempFS.IsUseEmptyDir() && tempFS.GetPolicy() == v1alpha1.StorageRetainPolicyTypeDelete {
		if err := d.deleteStorage(ctx, cluster.Namespace, tempName, common.FileStorageTypeDatanode); err != nil {
			return err
		}
	}

	if cluster.GetWALProvider().GetRaftEngineWAL().GetFileStorage().GetPolicy() == v1alpha1.StorageRetainPolicyTypeDelete {
		if err := d.deleteStorage(ctx, cluster.Namespace, tempName, common.FileStorageTypeWAL); err != nil {
			return err
		}
	}

	if cluster.GetObjectStorageProvider().GetCacheFileStorage().GetPolicy() == v1alpha1.StorageRetainPolicyTypeDelete {
		if err := d.deleteStorage(ctx, cluster.Namespace, tempName, common.FileStorageTypeCache); err != nil {
			return err
		}
	}
	return nil
}

// tempDatanodeFileStorage returns the effective file storage configuration of
// the auto-generated temp datanode group, applying the temp group's storage
// override over the formal datanode's storage without mutating either spec.
func tempDatanodeFileStorage(cluster *v1alpha1.GreptimeDBCluster) *v1alpha1.FileStorage {
	dn := cluster.GetDatanode()
	if dn == nil {
		return nil
	}

	var fs *v1alpha1.FileStorage
	if formal := dn.GetFileStorage(); formal != nil {
		fs = formal.DeepCopy()
	}
	if migrate := dn.MigrateRegionBeforeTermination; migrate != nil && migrate.TempGroup != nil && migrate.TempGroup.FileStorage != nil {
		if fs == nil {
			fs = &v1alpha1.FileStorage{}
		}
		fs.MergeOverride(migrate.TempGroup.FileStorage)
	}
	return fs
}

// rotateTargetNodeID returns the migrate target for the given formal ordinal. The
// highest ordinal migrates to the temp group; every other ordinal migrates to the
// next, already-upgraded, formal node.
func (d *DatanodeDeployer) rotateTargetNodeID(cluster *v1alpha1.GreptimeDBCluster, ordinal, replicas, groupID, startNodeID int32) (*uint64, error) {
	if ordinal == replicas-1 {
		id, err := d.tempDatanodeNodeID(cluster)
		if err != nil {
			return nil, err
		}
		return &id, nil
	}
	id := common.DatanodeNodeID(ordinal+1, groupID, startNodeID)
	return &id, nil
}

// isPodUpgraded reports whether the pod at the given ordinal has been restarted
// with the StatefulSet's current update revision and is ready.
func (d *DatanodeDeployer) isPodUpgraded(ctx context.Context, sts *appsv1.StatefulSet, ordinal int32) (bool, error) {
	current := new(appsv1.StatefulSet)
	if err := d.Get(ctx, client.ObjectKeyFromObject(sts), current); err != nil {
		return false, err
	}
	if current.Status.UpdateRevision == "" {
		return false, nil
	}

	pod := new(corev1.Pod)
	podName := fmt.Sprintf("%s-%d", sts.Name, ordinal)
	if err := d.Get(ctx, client.ObjectKey{Namespace: sts.Namespace, Name: podName}, pod); err != nil {
		if errors.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}

	if pod.Labels[appsv1.StatefulSetRevisionLabel] != current.Status.UpdateRevision {
		return false, nil
	}
	for _, cond := range pod.Status.Conditions {
		if cond.Type == corev1.PodReady && cond.Status == corev1.ConditionTrue {
			return true, nil
		}
	}
	return false, nil
}

// migrateRegionPartition returns the StatefulSet partition for a rolling
// upgrade (Scatter or Rotate), or nil when no rolling upgrade is in progress.
// During the Migrate phase the current pod is kept from updating (partition =
// ordinal+1); during the Upgrade phase the current pod is being restarted
// (partition = ordinal).
func migrateRegionPartition(cluster *v1alpha1.GreptimeDBCluster) *int32 {
	ru := cluster.Status.Datanode.MigrateRegion
	if ru == nil {
		return nil
	}
	if ru.Ordinal < 0 {
		// The temp group phase: the formal StatefulSet is fully upgraded.
		return ptr.To(int32(0))
	}
	if ru.Phase == v1alpha1.DatanodeMigrateRegionPhasePrepareTemp || ru.Phase == v1alpha1.DatanodeMigrateRegionPhaseMigrate {
		return ptr.To(ru.Ordinal + 1)
	}
	return ptr.To(ru.Ordinal)
}

// persistMigrateRegion persists the rolling upgrade progress to the cluster
// status and returns the given result (if any).
func (d *DatanodeDeployer) persistMigrateRegion(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, result error) error {
	if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
		klog.Errorf("Failed to update rolling upgrade status: %s", err)
		return err
	}
	return result
}

// markScaleUpPodsSchedulable restores scheduling for datanodes whose ordinals fall
// in [oldReplicas, newReplicas), removing any fence left by a previous migrate.
func (d *DatanodeDeployer) markScaleUpPodsSchedulable(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, sts *appsv1.StatefulSet, oldReplicas, newReplicas int32) error {
	if d.isMigrateUnsupported(cluster) {
		return nil
	}

	groupID, startNodeID, err := d.datanodeNodeIDParams(cluster, sts.Name)
	if err != nil {
		return err
	}

	for ordinal := oldReplicas; ordinal < newReplicas; ordinal++ {
		nodeID := common.DatanodeNodeID(ordinal, groupID, startNodeID)
		if err := d.markDatanodeSchedulable(ctx, cluster, nodeID); err != nil {
			return err
		}
		klog.Infof("Marked datanode %d schedulable after scale-up", nodeID)
	}

	// Scaling up aborts any in-flight scale-down migrate: the nodes being added
	// back must not remain fenced. Clear the stale migrate state.
	return d.clearMigrateState(ctx, cluster)
}

// clearMigrateState drops the in-memory tracker and persisted Migrating status for
// the cluster.
func (d *DatanodeDeployer) clearMigrateState(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster) error {
	tracker := d.getMigrateTracker(cluster)
	tracker.reset(nil, nil)

	// Check the persisted status rather than the in-memory one: clearMigrateMarker
	// may have already removed the last Done marker in memory without persisting
	// it, so the in-memory list can be empty while the status still carries a
	// stale marker. Clearing must not be skipped in that case, otherwise a later
	// scale-down trusts the stale marker and skips the migrate.
	latest := new(v1alpha1.GreptimeDBCluster)
	if err := d.Get(ctx, client.ObjectKeyFromObject(cluster), latest); err != nil {
		return err
	}
	if len(latest.Status.Datanode.Migrating) == 0 && latest.Status.Datanode.MigrateFailures == 0 && latest.Status.Datanode.MigrateRetryAt == nil {
		return nil
	}

	cluster.Status.Datanode.Migrating = nil
	cluster.Status.Datanode.MigrateFailures = 0
	cluster.Status.Datanode.MigrateRetryAt = nil
	if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
		klog.Errorf("Failed to clear migrate status: %s", err)
		return err
	}
	return nil
}

// abortMigrateRegion cancels an in-progress rolling upgrade whose migrate API is
// no longer available. It preserves the temp group when the rollout is past the
// PrepareTemp phase, since it may already hold migrated leader regions; otherwise
// it deletes the temp group in two steps so the deletion cannot be undone by a
// later temp object in the same Apply loop.
func (d *DatanodeDeployer) abortMigrateRegion(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster) error {
	ru := cluster.Status.Datanode.MigrateRegion
	if ru == nil {
		return nil
	}

	// The migrate API is unavailable, so no migrate could have succeeded. The
	// temp group can therefore only hold regions if the API became unavailable
	// mid-rollout (e.g. a downgrade); in that rare case preserve the temp group
	// and only clear the rollout status.
	if ru.Phase != v1alpha1.DatanodeMigrateRegionPhasePrepareTemp && ru.Phase != v1alpha1.DatanodeMigrateRegionPhaseCleanup {
		cluster.Status.Datanode.MigrateRegion = nil
		cluster.Status.Datanode.Migrating = nil
		cluster.Status.Datanode.MigrateFailures = 0
		cluster.Status.Datanode.MigrateRetryAt = nil
		return d.persistMigrateRegion(ctx, cluster, nil)
	}

	// Two-step cleanup for PrepareTemp: first move to Cleanup so the next
	// Generate stops emitting the temp resources, then delete them on the
	// following reconcile (otherwise the remaining temp objects in this Apply
	// loop would recreate them).
	if ru.Phase == v1alpha1.DatanodeMigrateRegionPhasePrepareTemp {
		ru.Phase = v1alpha1.DatanodeMigrateRegionPhaseCleanup
		return d.persistMigrateRegion(ctx, cluster, deployer.ErrMigrateInProgress)
	}

	if err := d.deleteTempGroup(ctx, cluster); err != nil {
		return err
	}
	cluster.Status.Datanode.MigrateRegion = nil
	cluster.Status.Datanode.Migrating = nil
	cluster.Status.Datanode.MigrateFailures = 0
	cluster.Status.Datanode.MigrateRetryAt = nil
	return d.persistMigrateRegion(ctx, cluster, nil)
}

// datanodeNodeIDParams resolves the group ID and start node ID used to compute
// datanode node IDs for the given StatefulSet.
func (d *DatanodeDeployer) datanodeNodeIDParams(cluster *v1alpha1.GreptimeDBCluster, stsName string) (groupID, startNodeID int32, err error) {
	spec, groupID, err := datanodeSpecForStatefulSet(cluster, stsName)
	if err != nil {
		return 0, 0, err
	}
	if snid := spec.GetStartNodeID(); snid != nil {
		startNodeID = *snid
	}
	return groupID, startNodeID, nil
}

// tempGroupID is the fixed datanode group ID assigned to the auto-generated temp
// group. The formal datanode uses group ID -1 (the low 32 bits of the node ID),
// so group ID 1 keeps the temp node ID in the high 32 bits and avoids collisions.
const tempGroupID int32 = 1

// tempDatanodeGroupName is the name of the auto-generated temp datanode group.
const tempDatanodeGroupName = "temp"

// datanodeSpecGroup pairs a datanode spec with the StatefulSet group ID it was
// generated for. A nil groupID means the single (non-group) datanode, which uses
// group ID -1 when computing node IDs.
type datanodeSpecGroup struct {
	spec    *v1alpha1.DatanodeSpec
	groupID *int32
}

// datanodeSpecGroups returns the datanode specs the builders must generate
// resources for, in the order they should be applied. For a single datanode the
// auto-generated temp group (if any) comes first so the Rotate orchestration can
// wait on it without a chicken-and-egg deadlock; for datanodeGroups each group
// keeps its declared index as its group ID.
func datanodeSpecGroups(cluster *v1alpha1.GreptimeDBCluster) []datanodeSpecGroup {
	if cluster.GetDatanode() != nil {
		groups := make([]datanodeSpecGroup, 0, 2)
		if temp := autoTempGroupSpec(cluster); temp != nil {
			groupID := tempGroupID
			groups = append(groups, datanodeSpecGroup{spec: temp, groupID: &groupID})
		}
		groups = append(groups, datanodeSpecGroup{spec: cluster.GetDatanode()})
		return groups
	}

	groups := make([]datanodeSpecGroup, 0, len(cluster.GetDatanodeGroups()))
	for i, group := range cluster.GetDatanodeGroups() {
		groupID := int32(i)
		groups = append(groups, datanodeSpecGroup{spec: group, groupID: &groupID})
	}
	return groups
}

// datanodeSpecForStatefulSet resolves the datanode spec and group ID that a
// StatefulSet was generated from. The single datanode has group ID -1, the
// auto-generated temp group has group ID tempGroupID, and each datanode group
// uses its index in DatanodeGroups.
func datanodeSpecForStatefulSet(cluster *v1alpha1.GreptimeDBCluster, stsName string) (*v1alpha1.DatanodeSpec, int32, error) {
	for _, group := range datanodeSpecGroups(cluster) {
		if common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind, group.spec.GetName()) == stsName {
			groupID := int32(-1)
			if group.groupID != nil {
				groupID = *group.groupID
			}
			return group.spec, groupID, nil
		}
	}

	return nil, 0, fmt.Errorf("no datanode spec matches statefulset %s", stsName)
}

// autoTempGroupSpec returns the spec of the auto-generated temp datanode group,
// or nil when the temp group is not configured, no Rotate rolling upgrade is in
// progress, or the upgrade is in the Cleanup phase. The temp group is only
// generated while a Rotate rolling upgrade needs it, and is removed once the
// upgrade completes.
func autoTempGroupSpec(cluster *v1alpha1.GreptimeDBCluster) *v1alpha1.DatanodeSpec {
	dn := cluster.GetDatanode()
	if dn == nil || dn.MigrateRegionBeforeTermination == nil || !dn.MigrateRegionBeforeTermination.Enabled || dn.MigrateRegionBeforeTermination.TempGroup == nil {
		return nil
	}
	ru := cluster.Status.Datanode.MigrateRegion
	if ru == nil || ru.Phase == v1alpha1.DatanodeMigrateRegionPhaseCleanup {
		return nil
	}
	// Use the same policy decision as the migrate dispatch so the temp group stays
	// available to an active rotation even if the spec policy was changed
	// mid-rollout, and a legacy Scatter rollout never generates one.
	if migrateRegionPolicy(dn, ru) != v1alpha1.MigrateRegionPolicyRotate {
		return nil
	}

	spec := dn.DeepCopy()
	spec.Name = tempDatanodeGroupName
	// The temp group always runs a single replica.
	spec.Replicas = ptr.To(int32(1))
	// The temp group does not migrate its own regions and uses the group ID for
	// its node ID.
	spec.MigrateRegionBeforeTermination = nil
	spec.StartNodeID = nil

	if tempGroup := dn.MigrateRegionBeforeTermination.TempGroup; tempGroup != nil {
		if spec.Template == nil {
			spec.Template = &v1alpha1.PodTemplateSpec{}
		}
		if spec.Template.MainContainer == nil {
			spec.Template.MainContainer = &v1alpha1.MainContainerSpec{}
		}
		// Merge the temp group template over the formal datanode template so only
		// the fields to override (e.g. image, resources, annotations) need to be set.
		_ = mergo.Merge(spec.Template, &tempGroup.PodTemplateSpec, mergo.WithOverride)

		if tempGroup.FileStorage != nil {
			if spec.Storage == nil {
				spec.Storage = &v1alpha1.DatanodeStorageSpec{}
			}
			if spec.Storage.FileStorage == nil {
				spec.Storage.FileStorage = &v1alpha1.FileStorage{}
			}
			// Merge the temp group file storage over the formal datanode file
			// storage. MergeOverride (unlike mergo) honors non-nil zero values such
			// as useEmptyDir=false and storageClassName="".
			spec.Storage.FileStorage.MergeOverride(tempGroup.FileStorage)
		}
	}
	return spec
}

// tempDatanodeNodeID returns the node ID of the first datanode in the
// auto-generated temp group, used as the migrate target for the Rotate policy.
func (d *DatanodeDeployer) tempDatanodeNodeID(cluster *v1alpha1.GreptimeDBCluster) (uint64, error) {
	if autoTempGroupSpec(cluster) == nil {
		return 0, fmt.Errorf("no temp datanode group configured")
	}
	return common.DatanodeNodeID(0, tempGroupID, 0), nil
}

func (d *DatanodeDeployer) PostSyncHooks() []deployer.Hook {
	return []deployer.Hook{
		d.turnOffMaintenanceMode,
	}
}

func (d *DatanodeDeployer) checkDatanodeGroupsStatus(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster) (bool, error) {
	var (
		readyCount         int32
		totalReadyReplicas int32
	)

	for _, spec := range cluster.GetDatanodeGroups() {
		resourceName := common.ResourceName(cluster.Name, v1alpha1.DatanodeRoleKind, spec.GetName())

		ready, readyReplicas, err := d.getStatefulSetStatus(ctx, cluster.Namespace, resourceName)
		if err != nil {
			return false, err
		}

		totalReadyReplicas += readyReplicas
		if ready {
			readyCount++
		}
	}

	// Update the status if the cluster is not nil.
	if cluster != nil {
		cluster.Status.Datanode.Replicas = cluster.GetDatanodeReplicas()
		cluster.Status.Datanode.ReadyReplicas = totalReadyReplicas
		if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
			klog.Errorf("Failed to update status: %s", err)
		}
	}

	if readyCount == int32(len(cluster.GetDatanodeGroups())) {
		return true, nil
	}

	return false, nil
}

func (d *DatanodeDeployer) checkDatanodeStatus(ctx context.Context, namespace, resourceName string, cluster *v1alpha1.GreptimeDBCluster) (bool, error) {
	ready, readyReplicas, err := d.getStatefulSetStatus(ctx, namespace, resourceName)
	if err != nil {
		return false, err
	}

	// Update the status if the cluster is not nil.
	if cluster != nil {
		cluster.Status.Datanode.Replicas = cluster.GetDatanodeReplicas()
		cluster.Status.Datanode.ReadyReplicas = readyReplicas
		if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
			klog.Errorf("Failed to update status: %s", err)
		}
	}

	return ready, nil
}

func (d *DatanodeDeployer) getStatefulSetStatus(ctx context.Context, namespace, resourceName string) (bool, int32, error) {
	var (
		sts = new(appsv1.StatefulSet)

		objectKey = client.ObjectKey{
			Namespace: namespace,
			Name:      resourceName,
		}
	)

	err := d.Get(ctx, objectKey, sts)
	if errors.IsNotFound(err) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}

	return k8sutils.IsStatefulSetReady(sts), sts.Status.ReadyReplicas, nil
}

func (d *DatanodeDeployer) turnOnMaintenanceMode(ctx context.Context, newSts *appsv1.StatefulSet, cluster *v1alpha1.GreptimeDBCluster) error {
	oldSts := new(appsv1.StatefulSet)
	// The oldSts must exist since we have checked it before.
	if err := d.Get(ctx, client.ObjectKeyFromObject(newSts), oldSts); err != nil {
		return err
	}

	if !d.isOldPodRestart(*newSts, *oldSts) {
		return nil
	}

	// Persist the intended transition before calling metasrv. If the status
	// write fails, maintenance mode has not been enabled yet; if the user later
	// cancels the rollout the operator does not need to clean up an orphaned
	// external state. If the HTTP call fails after the intent is persisted, the
	// next reconcile retries enable while the rollout is pending, and a
	// cancelled rollout disables it through turnOffMaintenanceMode.
	if !cluster.Status.Datanode.MaintenanceMode {
		cluster.Status.Datanode.MaintenanceMode = true
		if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
			cluster.Status.Datanode.MaintenanceMode = false
			klog.Errorf("Failed to persist datanode maintenance mode enable intent: %s", err)
			return err
		}
	}

	klog.Infof("Turn on maintenance mode for datanode, cluster: %s, statefulset: %s", cluster.Name, newSts.Name)
	// Always call enable when a pod-restarting update is being applied, even if
	// the persisted intent is already true: a previous disable may have succeeded
	// while its status write failed, leaving the persisted intent stale.
	if err := common.SetMaintenanceMode(common.GetMetaHTTPServiceURL(cluster), true); err != nil {
		return err
	}
	return nil
}

func (d *DatanodeDeployer) turnOffMaintenanceMode(ctx context.Context, crdObject client.Object) error {
	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return err
	}

	if !cluster.Status.Datanode.MaintenanceMode {
		return nil
	}

	klog.Infof("Turn off maintenance mode for datanode, cluster: %s", cluster.Name)
	if err := common.SetMaintenanceMode(common.GetMetaHTTPServiceURL(cluster), false); err != nil {
		return err
	}
	cluster.Status.Datanode.MaintenanceMode = false
	if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
		// The disable call succeeded; keep the persisted flag set so the next
		// reconcile/idempotent disable attempts to clear it again.
		cluster.Status.Datanode.MaintenanceMode = true
		klog.Errorf("Failed to persist datanode maintenance mode disable: %s", err)
		return err
	}
	return nil
}

func (d *DatanodeDeployer) deleteStorage(ctx context.Context, namespace, resourceName string, fsType common.FileStorageType) error {
	klog.Infof("Deleting datanode storage...")

	claims, err := common.GetPVCs(ctx, d.Client, namespace, resourceName, fsType)
	if err != nil {
		return err
	}

	for _, pvc := range claims {
		klog.Infof("Deleting datanode PVC: %s", pvc.Name)
		if err := d.Delete(ctx, &pvc); err != nil {
			return err
		}
	}

	return nil
}

// isOldPodRestart reports whether the existing pods must be restarted because
// the operator changed the pod template. It compares the templates recorded in
// the operator's last-applied spec annotation — the templates exactly as the
// operator generated them — with a full DeepEqual, which catches every
// pod-restarting change without false positives from API-server defaulting.
// Out-of-band drift of the live template is preserved by Apply and does not
// count as a restart.
func (d *DatanodeDeployer) isOldPodRestart(new, old appsv1.StatefulSet) bool {
	if oldTemplate, ok := lastAppliedTemplate(old); ok {
		if newTemplate, ok := lastAppliedTemplate(new); ok {
			return !reflect.DeepEqual(newTemplate, oldTemplate)
		}
	}
	return isOldPodRestartSelective(new, old)
}

// templateIntentChanged reports whether the operator's intended pod template
// changed between the old and new StatefulSets.
func templateIntentChanged(new, old appsv1.StatefulSet) bool {
	oldTemplate, oldOK := lastAppliedTemplate(old)
	newTemplate, newOK := lastAppliedTemplate(new)
	if oldOK && newOK {
		return !reflect.DeepEqual(newTemplate, oldTemplate)
	}
	return false
}

// replicasChanged reports whether the StatefulSet replica count changed between
// the old and new objects.
func replicasChanged(new, old appsv1.StatefulSet) bool {
	if new.Spec.Replicas == nil || old.Spec.Replicas == nil {
		return false
	}
	return *new.Spec.Replicas != *old.Spec.Replicas
}

// isOldPodRestartSelective is the fallback for objects created before the
// last-applied spec annotation existed. It compares only the fields the builder
// sets explicitly so API-server defaults do not trigger a spurious restart, at
// the cost of missing a few pod-restarting changes.
func isOldPodRestartSelective(new, old appsv1.StatefulSet) bool {
	var (
		newPodTemplate = new.Spec.Template
		oldPodTemplate = old.Spec.Template
	)

	if !reflect.DeepEqual(newPodTemplate.GetObjectMeta().GetAnnotations(), oldPodTemplate.GetObjectMeta().GetAnnotations()) {
		return true
	}

	if len(newPodTemplate.Spec.InitContainers) > 0 && len(oldPodTemplate.Spec.InitContainers) > 0 &&
		newPodTemplate.Spec.InitContainers[0].Image != oldPodTemplate.Spec.InitContainers[0].Image {
		return true
	}

	// If the tolerations, affinity, nodeSelector are changed, the original Pod may need to be restarted for re-scheduling.
	if !reflect.DeepEqual(newPodTemplate.Spec.Tolerations, oldPodTemplate.Spec.Tolerations) ||
		!reflect.DeepEqual(newPodTemplate.Spec.Affinity, oldPodTemplate.Spec.Affinity) ||
		!reflect.DeepEqual(newPodTemplate.Spec.NodeSelector, oldPodTemplate.Spec.NodeSelector) {
		return true
	}

	// Compare the main container settings. Guard against a malformed template
	// without a main container so the fallback never panics on an out-of-range
	// index.
	if len(newPodTemplate.Spec.Containers) <= constant.MainContainerIndex || len(oldPodTemplate.Spec.Containers) <= constant.MainContainerIndex {
		return false
	}
	newMainContainer := newPodTemplate.Spec.Containers[constant.MainContainerIndex]
	oldMainContainer := oldPodTemplate.Spec.Containers[constant.MainContainerIndex]
	if newMainContainer.Image != oldMainContainer.Image {
		return true
	}

	if !reflect.DeepEqual(newMainContainer.Command, oldMainContainer.Command) ||
		!reflect.DeepEqual(newMainContainer.Args, oldMainContainer.Args) ||
		!reflect.DeepEqual(newMainContainer.Env, oldMainContainer.Env) ||
		!reflect.DeepEqual(newMainContainer.VolumeMounts, oldMainContainer.VolumeMounts) ||
		!reflect.DeepEqual(newMainContainer.Ports, oldMainContainer.Ports) ||
		!reflect.DeepEqual(newMainContainer.Resources, oldMainContainer.Resources) {
		return true
	}

	return false
}

// lastAppliedTemplate returns the pod template recorded in the operator's
// last-applied spec annotation, and whether the annotation was present and
// parseable.
func lastAppliedTemplate(sts appsv1.StatefulSet) (corev1.PodTemplateSpec, bool) {
	specStr := sts.Annotations[deployer.LastAppliedResourceSpec]
	if specStr == "" {
		return corev1.PodTemplateSpec{}, false
	}

	var spec appsv1.StatefulSetSpec
	if err := json.Unmarshal([]byte(specStr), &spec); err != nil {
		return corev1.PodTemplateSpec{}, false
	}
	return spec.Template, true
}

func (d *DatanodeDeployer) shouldUseMaintenanceMode(cluster *v1alpha1.GreptimeDBCluster) bool {
	return cluster.GetMeta().IsEnableRegionFailover()
}

var _ deployer.Builder = &datanodeBuilder{}

type datanodeBuilder struct {
	*CommonBuilder
}

func (b *datanodeBuilder) BuildService() deployer.Builder {
	if b.Err != nil {
		return b
	}

	if b.Cluster.GetDatanode() == nil && len(b.Cluster.GetDatanodeGroups()) == 0 {
		return b
	}

	for _, group := range datanodeSpecGroups(b.Cluster) {
		svc, err := b.generateDatanodeService(group.spec)
		if err != nil {
			b.Err = err
			return b
		}
		b.Objects = append(b.Objects, svc)
	}

	return b
}

func (b *datanodeBuilder) BuildConfigMap() deployer.Builder {
	if b.Err != nil {
		return b
	}

	if b.Cluster.GetDatanode() == nil && len(b.Cluster.GetDatanodeGroups()) == 0 {
		return b
	}

	for _, group := range datanodeSpecGroups(b.Cluster) {
		cm, err := b.GenerateConfigMap(group.spec)
		if err != nil {
			b.Err = err
			return b
		}
		b.Objects = append(b.Objects, cm)
	}

	return b
}

func (b *datanodeBuilder) BuildStatefulSet() deployer.Builder {
	if b.Err != nil {
		return b
	}

	if b.Cluster.GetDatanode() == nil && len(b.Cluster.GetDatanodeGroups()) == 0 {
		return b
	}

	if b.Cluster.GetMonitoring().IsEnabled() && b.Cluster.GetMonitoring().GetVector() != nil {
		cm, err := b.GenerateVectorConfigMap()
		if err != nil {
			b.Err = err
			return b
		}
		b.Objects = append(b.Objects, cm)
	}

	// datanodeSpecGroups returns the auto-generated temp group first so the
	// formal StatefulSet's Apply (which runs the Rotate migrate orchestration and
	// waits for the temp group to be ready) never deadlocks on the first
	// reconcile.
	for _, group := range datanodeSpecGroups(b.Cluster) {
		sts, err := b.generateDatanodeStatefulSet(group.groupID, group.spec)
		if err != nil {
			b.Err = err
			return b
		}
		b.Objects = append(b.Objects, sts)
	}

	return b
}

func (b *datanodeBuilder) BuildPodMonitor() deployer.Builder {
	if b.Err != nil {
		return b
	}

	if b.Cluster.GetDatanode() == nil && len(b.Cluster.GetDatanodeGroups()) == 0 {
		return b
	}

	if b.Cluster.Spec.PrometheusMonitor == nil || !b.Cluster.Spec.PrometheusMonitor.Enabled {
		return b
	}

	for _, group := range datanodeSpecGroups(b.Cluster) {
		pm, err := b.GeneratePodMonitor(b.Cluster.Namespace, common.ResourceName(b.Cluster.Name, b.RoleKind, group.spec.GetName()))
		if err != nil {
			b.Err = err
			return b
		}
		b.Objects = append(b.Objects, pm)
	}

	return b
}

func (b *datanodeBuilder) generateDatanodeStatefulSet(groupID *int32, spec *v1alpha1.DatanodeSpec) (*appsv1.StatefulSet, error) {
	resourceName := common.ResourceName(b.Cluster.Name, b.RoleKind, spec.GetName())

	sts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{
			Kind:       "StatefulSet",
			APIVersion: "apps/v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      resourceName,
			Namespace: b.Cluster.Namespace,
			Labels: map[string]string{
				constant.GreptimeDBComponentName: resourceName,
			},
		},
		Spec: appsv1.StatefulSetSpec{
			PodManagementPolicy: appsv1.ParallelPodManagement,
			ServiceName:         resourceName,
			Replicas:            spec.Replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					constant.GreptimeDBComponentName: resourceName,
				},
			},
			Template: b.generatePodTemplateSpec(spec, groupID),
			UpdateStrategy: appsv1.StatefulSetUpdateStrategy{
				Type:          appsv1.RollingUpdateStatefulSetStrategyType,
				RollingUpdate: spec.RollingUpdate,
			},
		},
	}

	sts.Spec.VolumeClaimTemplates = b.generatePVCs(spec)

	// During a Rotate rolling upgrade, the formal StatefulSet partition is driven
	// by the rolling upgrade progress so one pod is restarted at a time.
	if groupID == nil {
		if partition := migrateRegionPartition(b.Cluster); partition != nil {
			if sts.Spec.UpdateStrategy.RollingUpdate == nil {
				sts.Spec.UpdateStrategy.RollingUpdate = &appsv1.RollingUpdateStatefulSetStrategy{}
			}
			sts.Spec.UpdateStrategy.RollingUpdate.Partition = partition
		}
	}

	configData, err := dbconfig.FromCluster(b.Cluster, spec)
	if err != nil {
		return nil, err
	}

	annotations, err := b.configAnnotations(configData)
	if err != nil {
		return nil, err
	}

	sts.Spec.Template.Annotations = util.MergeStringMap(sts.Spec.Template.Annotations, annotations)

	return sts, nil
}

func (b *datanodeBuilder) generateDatanodeService(spec *v1alpha1.DatanodeSpec) (*corev1.Service, error) {
	resourceName := common.ResourceName(b.Cluster.Name, b.RoleKind, spec.GetName())

	svc := &corev1.Service{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Service",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Namespace: b.Cluster.Namespace,
			Name:      resourceName,
			Labels: map[string]string{
				constant.GreptimeDBComponentName: resourceName,
			},
		},
		Spec: corev1.ServiceSpec{
			ClusterIP: corev1.ClusterIPNone,
			Selector: map[string]string{
				constant.GreptimeDBComponentName: resourceName,
			},
			Ports: b.servicePorts(spec),
		},
	}

	return svc, nil
}

func (b *datanodeBuilder) generateMainContainerArgs(spec *v1alpha1.DatanodeSpec) []string {
	return []string{
		"datanode", "start",
		"--metasrv-addrs", fmt.Sprintf("%s.%s:%d", common.ResourceName(b.Cluster.Name, v1alpha1.MetaRoleKind),
			b.Cluster.Namespace, b.Cluster.Spec.Meta.RPCPort),
		"--http-addr", common.GetBindAddress(b.Cluster.Spec.EnableIPv6, spec.HTTPPort),
		"--config-file", path.Join(constant.GreptimeDBConfigDir, constant.GreptimeDBConfigFileName),
	}
}

func (b *datanodeBuilder) generatePodTemplateSpec(spec *v1alpha1.DatanodeSpec, groupID *int32) corev1.PodTemplateSpec {
	podTemplateSpec := b.GeneratePodTemplateSpec(spec.Template)

	if len(spec.Template.MainContainer.Args) == 0 {
		// Setup main container args.
		podTemplateSpec.Spec.Containers[constant.MainContainerIndex].Args = append(b.generateMainContainerArgs(spec), spec.Template.MainContainer.ExtraArgs...)
	}

	podTemplateSpec.Spec.Containers[constant.MainContainerIndex].Ports = b.containerPorts(spec)
	podTemplateSpec.Spec.Containers[constant.MainContainerIndex].Env = append(podTemplateSpec.Spec.Containers[constant.MainContainerIndex].Env, b.env(v1alpha1.DatanodeRoleKind)...)

	b.mountConfigDir(podTemplateSpec)
	b.addVolumeMounts(podTemplateSpec, spec)
	b.addInitConfigDirVolume(podTemplateSpec, common.ResourceName(b.Cluster.Name, b.RoleKind, spec.GetName()))

	if spec.GetFileStorage().IsUseEmptyDir() {
		b.addEmptyDirAsStorage(podTemplateSpec, spec)
	}

	if logging := spec.GetLogging(); logging != nil &&
		!logging.IsOnlyLogToStdout() && !logging.IsPersistentWithData() {
		b.AddLogsVolume(podTemplateSpec, logging.GetLogsDir())
	}

	if b.Cluster.GetMonitoring().IsEnabled() && b.Cluster.GetMonitoring().GetVector() != nil {
		b.AddVectorConfigVolume(podTemplateSpec)
		b.AddAuditLogsVolumeForVector(podTemplateSpec)
		b.AddVectorSidecar(podTemplateSpec, v1alpha1.DatanodeRoleKind)
	}

	podTemplateSpec.Spec.InitContainers = append(podTemplateSpec.Spec.InitContainers, *b.generateInitializer(spec, groupID))
	podTemplateSpec.Labels = util.MergeStringMap(podTemplateSpec.Labels, map[string]string{
		constant.GreptimeDBComponentName: common.ResourceName(b.Cluster.Name, b.RoleKind, spec.GetName()),
	})

	return *podTemplateSpec
}

func (b *datanodeBuilder) generatePVCs(spec *v1alpha1.DatanodeSpec) []corev1.PersistentVolumeClaim {
	var claims []corev1.PersistentVolumeClaim

	// The datanode data claim is skipped when emptyDir is requested; the WAL and
	// cache claims are independent and must still be created so their volume
	// mounts have a backing claim template.
	if fs := spec.GetFileStorage(); fs != nil && !fs.IsUseEmptyDir() {
		claims = append(claims, *common.FileStorageToPVC(b.Cluster.Name, spec.GetName(), fs, common.FileStorageTypeDatanode, v1alpha1.DatanodeRoleKind))
	}

	// Allocate the standalone WAL storage for the raft-engine.
	if fs := b.Cluster.GetWALProvider().GetRaftEngineWAL().GetFileStorage(); fs != nil {
		claims = append(claims, *common.FileStorageToPVC(b.Cluster.Name, spec.GetName(), fs, common.FileStorageTypeWAL, v1alpha1.DatanodeRoleKind))
	}

	// Allocate the standalone cache file storage for the datanode.
	if fs := b.Cluster.GetObjectStorageProvider().GetCacheFileStorage(); fs != nil {
		claims = append(claims, *common.FileStorageToPVC(b.Cluster.Name, spec.GetName(), fs, common.FileStorageTypeCache, v1alpha1.DatanodeRoleKind))
	}

	return claims
}

func (b *datanodeBuilder) generateInitializer(spec *v1alpha1.DatanodeSpec, groupID *int32) *corev1.Container {
	initializer := &corev1.Container{
		Name:  "initializer",
		Image: b.Cluster.Spec.Initializer.Image,
		Command: []string{
			"greptimedb-initializer",
		},
		Args: []string{
			"--config-path", path.Join(constant.GreptimeDBConfigDir, constant.GreptimeDBConfigFileName),
			"--init-config-path", path.Join(constant.GreptimeDBInitConfigDir, constant.GreptimeDBConfigFileName),
			"--rpc-port", fmt.Sprintf("%d", spec.RPCPort),
			"--component-kind", string(b.RoleKind),
		},
		VolumeMounts: []corev1.VolumeMount{
			{
				Name:      constant.ConfigVolumeName,
				MountPath: constant.GreptimeDBConfigDir,
			},
			{
				Name:      constant.InitConfigVolumeName,
				MountPath: constant.GreptimeDBInitConfigDir,
			},
		},

		// TODO(zyy17): the datanode don't support to accept hostname.
		Env: b.env(v1alpha1.DatanodeRoleKind),
	}

	if groupID != nil {
		initializer.Args = append(initializer.Args, "--datanode-group-id", fmt.Sprintf("%d", *groupID))
	}

	if spec.GetStartNodeID() != nil {
		initializer.Args = append(initializer.Args, "--start-node-id", fmt.Sprintf("%d", *spec.GetStartNodeID()))
	}

	return initializer
}

func (b *datanodeBuilder) mountConfigDir(template *corev1.PodTemplateSpec) {
	// The empty-dir will be modified by initializer.
	template.Spec.Volumes = append(template.Spec.Volumes, corev1.Volume{
		Name: constant.ConfigVolumeName,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{},
		},
	})

	template.Spec.Containers[constant.MainContainerIndex].VolumeMounts =
		append(template.Spec.Containers[constant.MainContainerIndex].VolumeMounts,
			corev1.VolumeMount{
				Name:      constant.ConfigVolumeName,
				MountPath: constant.GreptimeDBConfigDir,
			},
		)
}

func (b *datanodeBuilder) addVolumeMounts(template *corev1.PodTemplateSpec, spec *v1alpha1.DatanodeSpec) {
	if fs := spec.GetFileStorage(); fs != nil {
		template.Spec.Containers[constant.MainContainerIndex].VolumeMounts =
			append(template.Spec.Containers[constant.MainContainerIndex].VolumeMounts,
				corev1.VolumeMount{
					Name:      fs.GetName(),
					MountPath: fs.GetMountPath(),
				},
			)
	}

	if fs := b.Cluster.GetWALProvider().GetRaftEngineWAL().GetFileStorage(); fs != nil {
		template.Spec.Containers[constant.MainContainerIndex].VolumeMounts =
			append(template.Spec.Containers[constant.MainContainerIndex].VolumeMounts,
				corev1.VolumeMount{
					Name:      fs.GetName(),
					MountPath: fs.GetMountPath(),
				},
			)
	}

	if fs := b.Cluster.GetObjectStorageProvider().GetCacheFileStorage(); fs != nil {
		template.Spec.Containers[constant.MainContainerIndex].VolumeMounts =
			append(template.Spec.Containers[constant.MainContainerIndex].VolumeMounts,
				corev1.VolumeMount{
					Name:      fs.GetName(),
					MountPath: fs.GetMountPath(),
				},
			)
	}
}

// The init-config volume is used for initializer.
func (b *datanodeBuilder) addInitConfigDirVolume(template *corev1.PodTemplateSpec, configMapName string) {
	template.Spec.Volumes = append(template.Spec.Volumes, corev1.Volume{
		Name: constant.InitConfigVolumeName,
		VolumeSource: corev1.VolumeSource{
			// Mount the configmap as init-config.
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: configMapName,
				},
			},
		},
	})
}

func (b *datanodeBuilder) addEmptyDirAsStorage(template *corev1.PodTemplateSpec, spec *v1alpha1.DatanodeSpec) {
	storageSize := resource.MustParse(spec.GetFileStorage().GetSize())
	template.Spec.Volumes = append(template.Spec.Volumes, corev1.Volume{
		Name: spec.GetFileStorage().GetName(),
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{
				SizeLimit: &storageSize,
			},
		},
	})
}

func (b *datanodeBuilder) servicePorts(spec *v1alpha1.DatanodeSpec) []corev1.ServicePort {
	return []corev1.ServicePort{
		{
			Name:     "rpc",
			Protocol: corev1.ProtocolTCP,
			Port:     spec.RPCPort,
		},
		{
			Name:     "http",
			Protocol: corev1.ProtocolTCP,
			Port:     spec.HTTPPort,
		},
	}
}

func (b *datanodeBuilder) containerPorts(spec *v1alpha1.DatanodeSpec) []corev1.ContainerPort {
	return []corev1.ContainerPort{
		{
			Name:          "rpc",
			Protocol:      corev1.ProtocolTCP,
			ContainerPort: spec.RPCPort,
		},
		{
			Name:          "http",
			Protocol:      corev1.ProtocolTCP,
			ContainerPort: spec.HTTPPort,
		},
	}
}
