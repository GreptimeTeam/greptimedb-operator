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

	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/helper"
)

// TestMigrateRegionScaleUp scales a migrate-enabled cluster down to one
// datanode (fencing the removed nodes) and then back up, verifying the operator
// restores scheduling and clears the stale migrate state.
func TestMigrateRegionScaleUp(ctx context.Context, h *helper.Helper) {
	const (
		testSQLFile = "./testdata/sql/cluster/migrate.sql"
		crFile      = "./testdata/resources/cluster/migrate-scale-up/cluster.yaml"
	)

	By("greptimecluster migrate scale-up test")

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

	By("Port forward the metasrv HTTP service")
	metaAddr, err := h.PortForward(ctx, testCluster.Namespace, common.ResourceName(testCluster.Name, greptimev1alpha1.MetaRoleKind), int(testCluster.Spec.Meta.HTTPPort))
	Expect(err).NotTo(HaveOccurred(), "failed to port forward metasrv http service")
	metaURL := fmt.Sprintf("http://%s", metaAddr)
	Eventually(func() error {
		conn, err := net.Dial("tcp", metaAddr)
		if err != nil {
			return err
		}
		conn.Close()
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	By("Scale the datanode down from 3 replicas to 1")
	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")
	testCluster.Spec.Datanode.Replicas = ptr.To(int32(1))
	err = h.Update(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to update cluster replicas")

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

	By("Check the removed nodes are fenced after scale-down")
	for _, ordinal := range []int32{1, 2} {
		nodeID := common.DatanodeNodeID(ordinal, -1, 0)
		schedulable, err := common.DatanodeSchedulingStatus(ctx, metaURL, nodeID)
		Expect(err).NotTo(HaveOccurred(), "failed to query scheduling status of datanode %d", nodeID)
		Expect(schedulable).To(BeFalse(), "datanode %d should be fenced after scale-down", nodeID)
	}

	By("Scale the datanode back up from 1 replica to 3")
	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")
	testCluster.Spec.Datanode.Replicas = ptr.To(int32(3))
	err = h.Update(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to update cluster replicas")

	By("Wait for the scale-up to complete")
	Eventually(func() error {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return err
		}
		if testCluster.Status.Datanode.Replicas != 3 || testCluster.Status.Datanode.ReadyReplicas != 3 {
			return fmt.Errorf("datanode is not scaled up yet: replicas=%d ready=%d", testCluster.Status.Datanode.Replicas, testCluster.Status.Datanode.ReadyReplicas)
		}
		if testCluster.Status.ClusterPhase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("cluster is not running")
		}
		return nil
	}, 5*time.Minute, time.Second).ShouldNot(HaveOccurred())

	By("Check the re-added nodes are schedulable again after scale-up")
	for _, ordinal := range []int32{1, 2} {
		nodeID := common.DatanodeNodeID(ordinal, -1, 0)
		schedulable, err := common.DatanodeSchedulingStatus(ctx, metaURL, nodeID)
		Expect(err).NotTo(HaveOccurred(), "failed to query scheduling status of datanode %d", nodeID)
		Expect(schedulable).To(BeTrue(), "datanode %d should be schedulable after scale-up", nodeID)
	}

	By("Verify the data is still readable after scale-down and scale-up")
	count, err := h.QuerySQLCount(ctx, frontendAddr, "SELECT count(*) FROM migrate_table")
	Expect(err).NotTo(HaveOccurred(), "failed to query migrate_table count")
	Expect(count).To(Equal(8), "migrate_table should still have the 8 seeded rows after scale-down and scale-up")

	By("Kill the port forwarding process")
	h.KillPortForwardProcess()

	By("Delete cluster")
	err = h.Delete(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to delete cluster")
	Eventually(func() error {
		return h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	}, helper.DefaultTimeout, time.Second).Should(HaveOccurred())
}
