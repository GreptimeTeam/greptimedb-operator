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

	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/helper"
)

// runMigrateRegion creates a cluster with datanode migrating enabled, writes
// a partitioned table, triggers a rolling update by changing the pod template
// annotation, and verifies the data survives. When verifyTempGroup is true, it
// also checks that the auto-generated temp group is created during the Rotate
// rolling upgrade and deleted after it completes.
func runMigrateRegion(ctx context.Context, h *helper.Helper, crFile string, verifyTempGroup bool) {
	const (
		testSQLFile = "./testdata/sql/cluster/migrate.sql"
		verifySQL   = "./testdata/sql/cluster/migrate_verify.sql"
	)

	By(fmt.Sprintf("greptimecluster migrate rolling upgrade test with CR file %s", crFile))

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

	tempName := common.ResourceName(testCluster.Name, greptimev1alpha1.DatanodeRoleKind, "temp")
	if verifyTempGroup {
		By("Check that the temp datanode group is not created before a rolling upgrade")
		tempSts := new(appsv1.StatefulSet)
		err = h.Get(ctx, client.ObjectKey{Name: tempName, Namespace: testCluster.Namespace}, tempSts)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "temp datanode statefulset should not exist before a rolling upgrade")

		tempPM := new(monitoringv1.PodMonitor)
		err = h.Get(ctx, client.ObjectKey{Name: tempName, Namespace: testCluster.Namespace}, tempPM)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "temp datanode podmonitor should not exist before a rolling upgrade")
	}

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
	err = retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return err
		}
		if testCluster.Spec.Datanode.Template == nil {
			testCluster.Spec.Datanode.Template = &greptimev1alpha1.PodTemplateSpec{}
		}
		testCluster.Spec.Datanode.Template.Annotations = map[string]string{"e2e.greptime.io/rolling": "v2"}
		return h.Update(ctx, testCluster)
	})
	Expect(err).NotTo(HaveOccurred(), "failed to update cluster")

	By("Wait for the rolling upgrade to start")
	Eventually(func() bool {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return false
		}
		return testCluster.Status.Datanode.MigrateRegion != nil
	}, 2*time.Minute, time.Second).Should(BeTrue())

	if verifyTempGroup {
		By("Check that the temp datanode group is created during the rolling upgrade")
		tempSts := new(appsv1.StatefulSet)
		Eventually(func() error {
			return h.Get(ctx, client.ObjectKey{Name: tempName, Namespace: testCluster.Namespace}, tempSts)
		}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred(), "temp datanode statefulset should exist during the rolling upgrade")

		tempPM := new(monitoringv1.PodMonitor)
		Eventually(func() error {
			return h.Get(ctx, client.ObjectKey{Name: tempName, Namespace: testCluster.Namespace}, tempPM)
		}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred(), "temp datanode podmonitor should exist during the rolling upgrade")
	}

	By("Wait for the rolling upgrade to complete")
	Eventually(func() error {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return err
		}
		if testCluster.Status.Datanode.MigrateRegion != nil {
			return fmt.Errorf("rolling upgrade is still in progress: %v", testCluster.Status.Datanode.MigrateRegion)
		}
		if testCluster.Status.ClusterPhase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("cluster is not running")
		}
		return nil
	}, 10*time.Minute, time.Second).ShouldNot(HaveOccurred())

	if verifyTempGroup {
		By("Check that the temp datanode group is deleted after completion")
		tempSts := new(appsv1.StatefulSet)
		err = h.Get(ctx, client.ObjectKey{Name: tempName, Namespace: testCluster.Namespace}, tempSts)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "temp datanode statefulset should be deleted after the rolling upgrade completes")

		tempPM := new(monitoringv1.PodMonitor)
		err = h.Get(ctx, client.ObjectKey{Name: tempName, Namespace: testCluster.Namespace}, tempPM)
		Expect(apierrors.IsNotFound(err)).To(BeTrue(), "temp datanode podmonitor should be deleted after the rolling upgrade completes")
	}

	By("Verify the data is still readable and writable after the rolling upgrade")
	err = h.RunSQLTest(ctx, frontendAddr, verifySQL)
	Expect(err).NotTo(HaveOccurred(), "failed to run verify sql test")

	count, err := h.QuerySQLCount(ctx, frontendAddr, "SELECT count(*) FROM migrate_table")
	Expect(err).NotTo(HaveOccurred(), "failed to query migrate_table count")
	Expect(count).To(Equal(9), "migrate_table should have the 8 seeded rows plus the one inserted by the verify script")

	By("Kill the port forwarding process")
	h.KillPortForwardProcess()

	By("Delete cluster")
	err = h.Delete(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to delete cluster")
	Eventually(func() error {
		return h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	}, helper.DefaultTimeout, time.Second).Should(HaveOccurred())
}

// TestMigrateRegionScatter tests the Scatter migrate policy during a rolling
// upgrade.
func TestMigrateRegionScatter(ctx context.Context, h *helper.Helper) {
	runMigrateRegion(ctx, h, "./testdata/resources/cluster/migrate-scatter-roll/cluster.yaml", false)
}

// TestMigrateRegionRotate tests the Rotate migrate policy during a rolling
// upgrade.
func TestMigrateRegionRotate(ctx context.Context, h *helper.Helper) {
	runMigrateRegion(ctx, h, "./testdata/resources/cluster/migrate-rotate-roll/cluster.yaml", true)
}
