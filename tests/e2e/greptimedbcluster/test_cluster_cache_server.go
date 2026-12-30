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
	"io"
	"net/http"
	"os"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/constant"
	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/helper"
)

// TestClusterWithCacheServer verifies the enterprise cache server component
// end-to-end. Because the cache-server binary is only shipped in the enterprise
// image, this test is skipped unless E2E_ENTERPRISE_IMAGE is provided.
func TestClusterWithCacheServer(ctx context.Context, h *helper.Helper) {
	const (
		testCRFile = "./testdata/resources/cluster/cache-server/cluster.yaml"
	)

	if os.Getenv("E2E_ENTERPRISE_IMAGE") == "" {
		Skip("E2E_ENTERPRISE_IMAGE is not set; skip enterprise cache server e2e test")
	}

	By(fmt.Sprintf("greptimecluster cache server test with CR file %s", testCRFile))

	testCluster := new(greptimev1alpha1.GreptimeDBCluster)
	err := h.LoadCR(testCRFile, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to load greptimedbcluster yaml file")

	err = h.Create(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to create greptimedbcluster")

	By("Wait for the cluster to be running")
	Eventually(func() error {
		clusterPhase, err := h.GetPhase(ctx, testCluster.Namespace, testCluster.Name, new(greptimev1alpha1.GreptimeDBCluster))
		if err != nil {
			return err
		}
		if clusterPhase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("cluster is not running, current phase: %s", clusterPhase)
		}
		return nil
	}, helper.ClusterReadyTimeout, time.Second).ShouldNot(HaveOccurred())

	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")

	cacheServerName := common.ResourceName(testCluster.Name, greptimev1alpha1.CacheServerRoleKind)
	expectedReplicas := *testCluster.Spec.CacheServer.Replicas

	By("Check the cache server status")
	Eventually(func() error {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return err
		}
		if testCluster.Status.CacheServer.Replicas != expectedReplicas || testCluster.Status.CacheServer.ReadyReplicas != expectedReplicas {
			return fmt.Errorf("cache server status not ready: replicas=%d ready=%d", testCluster.Status.CacheServer.Replicas, testCluster.Status.CacheServer.ReadyReplicas)
		}
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	By("Check the cache server StatefulSet, Service, ConfigMap and PodMonitor")
	sts := new(appsv1.StatefulSet)
	Expect(h.Get(ctx, client.ObjectKey{Namespace: testCluster.Namespace, Name: cacheServerName}, sts)).NotTo(HaveOccurred())
	Expect(sts.Spec.Replicas).NotTo(BeNil())
	Expect(*sts.Spec.Replicas).To(Equal(expectedReplicas))
	Expect(sts.Status.ReadyReplicas).To(Equal(expectedReplicas))
	Expect(sts.Spec.ServiceName).To(Equal(cacheServerName))
	Expect(sts.Spec.VolumeClaimTemplates).To(HaveLen(1))
	Expect(sts.Spec.VolumeClaimTemplates[0].Name).To(Equal(greptimev1alpha1.DefaultCacheServerFileStorageName))

	svc := new(corev1.Service)
	Expect(h.Get(ctx, client.ObjectKey{Namespace: testCluster.Namespace, Name: cacheServerName}, svc)).NotTo(HaveOccurred())
	Expect(svc.Spec.ClusterIP).To(Equal(corev1.ClusterIPNone))

	cm := new(corev1.ConfigMap)
	Expect(h.Get(ctx, client.ObjectKey{Namespace: testCluster.Namespace, Name: cacheServerName}, cm)).NotTo(HaveOccurred())
	configData := cm.Data[constant.GreptimeDBConfigFileName]
	Expect(configData).To(ContainSubstring(`root = "/data/greptimedb"`))
	Expect(configData).To(ContainSubstring(`availability_zone = "az-a"`))
	Expect(configData).To(ContainSubstring("[object_store]"))
	Expect(configData).To(ContainSubstring(`type = "S3"`))
	Expect(configData).To(ContainSubstring(`bucket = "greptimedb-bucket"`))
	Expect(configData).To(ContainSubstring(`probe_on_startup = false`))
	Expect(configData).NotTo(ContainSubstring("metasrv_addrs"))
	Expect(configData).NotTo(ContainSubstring("[http]"))
	Expect(configData).NotTo(ContainSubstring("grpc.bind_addr"))

	pm := new(monitoringv1.PodMonitor)
	Expect(h.Get(ctx, client.ObjectKey{Namespace: testCluster.Namespace, Name: cacheServerName}, pm)).NotTo(HaveOccurred())

	By("Check the cache server PVCs")
	pvcs, err := h.GetPVCs(ctx, testCluster.Namespace, cacheServerName, common.FileStorageTypeCacheServer)
	Expect(err).NotTo(HaveOccurred(), "failed to get cache server PVCs")
	Expect(pvcs).To(HaveLen(int(expectedReplicas)))

	By("Check the cache server /health endpoint")
	healthAddr, err := h.PortForward(ctx, testCluster.Namespace, cacheServerName, int(testCluster.Spec.CacheServer.HTTPPort))
	Expect(err).NotTo(HaveOccurred(), "failed to port forward cache server service")
	Eventually(func() error {
		resp, err := http.Get(fmt.Sprintf("http://%s/health", healthAddr))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("unexpected cache server health status: %d", resp.StatusCode)
		}
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	By("Kill the port forwarding process")
	h.KillPortForwardProcess()

	By("Delete cluster and verify cache server PVCs are retained by default")
	Expect(h.Delete(ctx, testCluster)).NotTo(HaveOccurred(), "failed to delete cluster")
	Eventually(func() bool {
		err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, new(greptimev1alpha1.GreptimeDBCluster))
		return k8serrors.IsNotFound(err)
	}, helper.DefaultTimeout, time.Second).Should(BeTrue())

	Eventually(func() error {
		retained, err := h.GetPVCs(ctx, testCluster.Namespace, cacheServerName, common.FileStorageTypeCacheServer)
		if err != nil {
			return err
		}
		if len(retained) != int(expectedReplicas) {
			return fmt.Errorf("cache server PVCs should be retained, got %d", len(retained))
		}
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	By("Clean up the retained cache server PVCs")
	pvcs, err = h.GetPVCs(ctx, testCluster.Namespace, cacheServerName, common.FileStorageTypeCacheServer)
	Expect(err).NotTo(HaveOccurred())
	for i := range pvcs {
		Expect(h.Delete(ctx, &pvcs[i])).NotTo(HaveOccurred())
	}
}
