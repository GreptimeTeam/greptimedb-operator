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
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/helper"
)

// datanodePodRollingAnnotation returns the e2e.greptime.io/rolling annotation of
// the datanode pod at the given ordinal.
func datanodePodRollingAnnotation(ctx context.Context, h *helper.Helper, cluster *greptimev1alpha1.GreptimeDBCluster, ordinal int32) (string, error) {
	podName := fmt.Sprintf("%s-%d", common.ResourceName(cluster.Name, greptimev1alpha1.DatanodeRoleKind), ordinal)
	pod := new(corev1.Pod)
	if err := h.Get(ctx, client.ObjectKey{Name: podName, Namespace: cluster.Namespace}, pod); err != nil {
		return "", err
	}
	return pod.Annotations["e2e.greptime.io/rolling"], nil
}

// TestMigrateRegionScaleAndRoll applies a scale-down and a pod-template change
// in a single update. The operator must apply the scale first with the old
// template, then migrate the surviving pods before restarting them with the new
// template.
func TestMigrateRegionScaleAndRoll(ctx context.Context, h *helper.Helper) {
	const (
		testSQLFile = "./testdata/sql/cluster/migrate.sql"
		verifySQL   = "./testdata/sql/cluster/migrate_verify.sql"
		crFile      = "./testdata/resources/cluster/migrate-scale-and-roll/cluster.yaml"
	)

	By("greptimecluster migrate simultaneous scale-down and rolling upgrade test")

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

	By("Apply a scale-down and a rolling update in a single update")
	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")
	testCluster.Spec.Datanode.Replicas = ptr.To(int32(2))
	if testCluster.Spec.Datanode.Template == nil {
		testCluster.Spec.Datanode.Template = &greptimev1alpha1.PodTemplateSpec{}
	}
	testCluster.Spec.Datanode.Template.Annotations = map[string]string{"e2e.greptime.io/rolling": "v2"}
	err = h.Update(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to update cluster")

	By("Wait for the StatefulSet scale-down to be applied with the old template")
	stsName := common.ResourceName(testCluster.Name, greptimev1alpha1.DatanodeRoleKind)
	Eventually(func() error {
		sts := new(appsv1.StatefulSet)
		if err := h.Get(ctx, client.ObjectKey{Name: stsName, Namespace: testCluster.Namespace}, sts); err != nil {
			return err
		}
		if sts.Spec.Replicas == nil || *sts.Spec.Replicas != 2 {
			return fmt.Errorf("datanode statefulset replicas = %v, want 2", sts.Spec.Replicas)
		}
		// The operator must apply the scale first and defer the template change, so
		// the StatefulSet's intended template must still be v1 when the replica
		// count drops to 2.
		if ann := sts.Spec.Template.Annotations["e2e.greptime.io/rolling"]; ann != "v1" {
			return fmt.Errorf("datanode statefulset template rolling annotation = %q, want v1 (template change must be deferred)", ann)
		}
		return nil
	}, 10*time.Minute, time.Second).ShouldNot(HaveOccurred())

	By("Check the surviving pods still run the old template before the rolling upgrade starts")
	for _, ordinal := range []int32{0, 1} {
		ann, err := datanodePodRollingAnnotation(ctx, h, testCluster, ordinal)
		Expect(err).NotTo(HaveOccurred(), "failed to get datanode-%d rolling annotation", ordinal)
		Expect(ann).To(Equal("v1"), "datanode-%d should still run the old template before the rolling upgrade", ordinal)
	}

	By("Wait for the rolling upgrade to start")
	Eventually(func() bool {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return false
		}
		return testCluster.Status.Datanode.MigrateRegion != nil
	}, 2*time.Minute, time.Second).Should(BeTrue())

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

	By("Check the surviving pods now run the new template")
	for _, ordinal := range []int32{0, 1} {
		ann, err := datanodePodRollingAnnotation(ctx, h, testCluster, ordinal)
		Expect(err).NotTo(HaveOccurred(), "failed to get datanode-%d rolling annotation", ordinal)
		Expect(ann).To(Equal("v2"), "datanode-%d should run the new template after the rolling upgrade", ordinal)
	}

	By("Verify the data is still readable and writable")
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
