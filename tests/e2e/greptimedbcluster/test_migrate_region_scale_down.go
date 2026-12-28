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

package greptimedbcluster

import (
	"context"
	"fmt"
	"net"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/client-go/util/retry"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/helper"
)

// TestMigrateRegionScaleDown creates a cluster with datanode migrating enabled, writes a
// partitioned table, scales the datanode down from 3 replicas to 1, and verifies
// that the migrate status is populated while the scale-down waits for leader
// regions to migrate and is cleared afterwards, and that the data survives.
func TestMigrateRegionScaleDown(ctx context.Context, h *helper.Helper) {
	const (
		testSQLFile = "./testdata/sql/cluster/migrate.sql"
		crFile      = "./testdata/resources/cluster/migrate-scale-down/cluster.yaml"
	)

	By("greptimecluster migrate scale-down test")

	testCluster := new(greptimev1alpha1.GreptimeDBCluster)
	err := h.LoadCR(crFile, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to load greptimedbcluster yaml file")

	err = h.Create(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to create greptimedbcluster")

	By("Check the status of testCluster")
	Eventually(func() error {
		clusterPhase, err := h.GetPhase(ctx, testCluster.Namespace, testCluster.Name, new(greptimev1alpha1.GreptimeDBCluster))
		if err != nil {
			return err
		}
		if clusterPhase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("cluster is not running")
		}
		return nil
	}, 5*time.Minute, time.Second).ShouldNot(HaveOccurred())

	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")

	By("Execute distributed SQL test")
	frontendAddr, err := h.PortForward(ctx, testCluster.Namespace, common.ResourceName(testCluster.Name, greptimev1alpha1.FrontendRoleKind), int(testCluster.Spec.PostgreSQLPort))
	Expect(err).NotTo(HaveOccurred(), "failed to port forward frontend service")
	Eventually(func() error {
		conn, err := net.Dial("tcp", frontendAddr)
		if err != nil {
			return err
		}
		conn.Close()
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	err = h.RunSQLTest(ctx, frontendAddr, testSQLFile)
	Expect(err).NotTo(HaveOccurred(), "failed to run sql test")

	By("Scale the datanode down from 3 replicas to 1")
	err = retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return err
		}
		testCluster.Spec.Datanode.Replicas = ptr.To(int32(1))
		return h.Update(ctx, testCluster)
	})
	Expect(err).NotTo(HaveOccurred(), "failed to update cluster replicas")

	By("Check that migrating is populated while the scale-down is in progress")
	Eventually(func() int {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return -1
		}
		return len(testCluster.Status.Datanode.Migrating)
	}, 5*time.Minute, time.Second).Should(BeNumerically(">", 0), "expected migrating status to be populated during scale-down")

	By("Wait for the scale-down to complete and the migrate status to be cleared")
	Eventually(func() error {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return err
		}
		if testCluster.Status.Datanode.Replicas != 1 || testCluster.Status.Datanode.ReadyReplicas != 1 {
			return fmt.Errorf("datanode is not scaled down yet: replicas=%d ready=%d", testCluster.Status.Datanode.Replicas, testCluster.Status.Datanode.ReadyReplicas)
		}
		if len(testCluster.Status.Datanode.Migrating) != 0 {
			return fmt.Errorf("migrate status should be cleared after scale-down")
		}
		if testCluster.Status.ClusterPhase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("cluster is not running")
		}
		return nil
	}, 10*time.Minute, time.Second).ShouldNot(HaveOccurred())

	By("Verify the data is still readable after the scale-down")
	// The frontend refreshes its table route cache asynchronously after the
	// migration updates the route, so retry briefly while it converges.
	Eventually(func() error {
		count, err := h.QuerySQLCount(ctx, frontendAddr, "SELECT count(*) FROM migrate_table")
		if err != nil {
			return err
		}
		if count != 8 {
			return fmt.Errorf("migrate_table count = %d, want 8", count)
		}
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred(), "migrate_table should still have the 8 seeded rows after scale-down")

	By("Kill the port forwarding process")
	h.KillPortForwardProcess()

	By("Delete cluster")
	err = h.Delete(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to delete cluster")
	Eventually(func() error {
		return h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	}, helper.DefaultTimeout, time.Second).Should(HaveOccurred())
}
