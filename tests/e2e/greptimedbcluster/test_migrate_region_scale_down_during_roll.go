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

	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/helper"
)

// TestMigrateRegionScaleDownDuringRoll starts a rolling upgrade and then scales
// the datanode down while it is in flight. The scale-down must be deferred until
// the rolling upgrade completes.
func TestMigrateRegionScaleDownDuringRoll(ctx context.Context, h *helper.Helper) {
	const (
		testSQLFile = "./testdata/sql/cluster/migrate.sql"
		crFile      = "./testdata/resources/cluster/migrate-scale-during-roll/cluster.yaml"
	)

	By("greptimecluster migrate scale-down during rolling upgrade test")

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

	By("Trigger a rolling update by changing the pod template annotation")
	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")
	if testCluster.Spec.Datanode.Template == nil {
		testCluster.Spec.Datanode.Template = &greptimev1alpha1.PodTemplateSpec{}
	}
	testCluster.Spec.Datanode.Template.Annotations = map[string]string{"e2e.greptime.io/rolling": "v2"}
	err = h.Update(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to update cluster")

	By("Wait for the rolling upgrade to start")
	Eventually(func() bool {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return false
		}
		return testCluster.Status.Datanode.MigrateRegion != nil
	}, 2*time.Minute, time.Second).Should(BeTrue())

	By("Scale the datanode down while the rolling upgrade is in progress")
	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")
	testCluster.Spec.Datanode.Replicas = ptr.To(int32(2))
	err = h.Update(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to update cluster replicas")

	By("The StatefulSet replica count must stay at 3 while the rolling upgrade is in progress")
	stsName := common.ResourceName(testCluster.Name, greptimev1alpha1.DatanodeRoleKind)
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			Expect(err).NotTo(HaveOccurred(), "failed to get cluster")
		}
		if testCluster.Status.Datanode.MigrateRegion == nil {
			break
		}
		sts := new(appsv1.StatefulSet)
		if err := h.Get(ctx, client.ObjectKey{Name: stsName, Namespace: testCluster.Namespace}, sts); err != nil {
			Expect(err).NotTo(HaveOccurred(), "failed to get datanode statefulset")
		}
		Expect(sts.Spec.Replicas).NotTo(BeNil(), "datanode statefulset replicas should be set")
		Expect(*sts.Spec.Replicas).To(Equal(int32(3)), "scale-down must be deferred while the rolling upgrade is active")
		time.Sleep(time.Second)
	}
	Expect(testCluster.Status.Datanode.MigrateRegion).To(BeNil(), "rolling upgrade should have completed within the timeout")

	By("Wait for the rolling upgrade to complete and the deferred scale-down to be applied")
	Eventually(func() error {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return err
		}
		if testCluster.Status.Datanode.MigrateRegion != nil {
			return fmt.Errorf("rolling upgrade is still in progress: %v", testCluster.Status.Datanode.MigrateRegion)
		}
		if testCluster.Status.Datanode.Replicas != 2 || testCluster.Status.Datanode.ReadyReplicas != 2 {
			return fmt.Errorf("datanode is not scaled down yet: replicas=%d ready=%d", testCluster.Status.Datanode.Replicas, testCluster.Status.Datanode.ReadyReplicas)
		}
		if testCluster.Status.ClusterPhase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("cluster is not running")
		}
		return nil
	}, 10*time.Minute, time.Second).ShouldNot(HaveOccurred())

	By("Verify the data is still readable")
	count, err := h.QuerySQLCount(ctx, frontendAddr, "SELECT count(*) FROM migrate_table")
	Expect(err).NotTo(HaveOccurred(), "failed to query migrate_table count")
	Expect(count).To(Equal(8), "migrate_table should still have the 8 seeded rows")

	By("Kill the port forwarding process")
	h.KillPortForwardProcess()

	By("Delete cluster")
	err = h.Delete(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to delete cluster")
	Eventually(func() error {
		return h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	}, helper.DefaultTimeout, time.Second).Should(HaveOccurred())
}
