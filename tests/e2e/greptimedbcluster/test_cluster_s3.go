// Copyright 2024 Greptime Team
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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/helper"
)

// TestS3ObjectStorage verifies that a cluster backed by S3 object storage (the
// e2e rustfs deployment) survives losing all of its local datanode data. It
// creates a cluster, writes a partitioned table, flushes it to S3, deletes the
// cluster (removing the datanode data and WAL PVCs), recreates it from the same
// S3 root, and asserts the data is recovered.
func TestS3ObjectStorage(ctx context.Context, h *helper.Helper) {
	const (
		testCRFile  = "./testdata/resources/cluster/s3/cluster.yaml"
		testSQLFile = "./testdata/sql/cluster/s3.sql"
	)

	loadCluster := func() *greptimev1alpha1.GreptimeDBCluster {
		c := new(greptimev1alpha1.GreptimeDBCluster)
		err := h.LoadCR(testCRFile, c)
		Expect(err).NotTo(HaveOccurred(), "failed to load greptimedbcluster yaml file")
		return c
	}

	waitRunning := func(c *greptimev1alpha1.GreptimeDBCluster) {
		Eventually(func() error {
			// Re-fetch c so it carries the API-server defaulted fields (e.g.
			// PostgreSQLPort) needed by portForward below.
			if err := h.Get(ctx, client.ObjectKeyFromObject(c), c); err != nil {
				return err
			}
			if c.Status.ClusterPhase != greptimev1alpha1.PhaseRunning {
				return fmt.Errorf("cluster is not running, current phase: %s", c.Status.ClusterPhase)
			}
			return nil
		}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())
	}

	portForward := func(c *greptimev1alpha1.GreptimeDBCluster) string {
		addr, err := h.PortForward(ctx, c.Namespace, common.ResourceName(c.Name, greptimev1alpha1.FrontendRoleKind), int(c.Spec.PostgreSQLPort))
		Expect(err).NotTo(HaveOccurred(), "failed to port forward frontend service")
		Eventually(func() error {
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				return err
			}
			conn.Close()
			return nil
		}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())
		return addr
	}

	By("Create the cluster, write a partitioned table, and flush it to S3")
	cluster := loadCluster()
	Expect(h.Create(ctx, cluster)).NotTo(HaveOccurred(), "failed to create greptimedbcluster")
	waitRunning(cluster)

	addr := portForward(cluster)
	Expect(h.RunSQLTest(ctx, addr, testSQLFile)).NotTo(HaveOccurred(), "failed to run sql test")
	count, err := h.QuerySQLCount(ctx, addr, "SELECT count(*) FROM s3_table")
	Expect(err).NotTo(HaveOccurred(), "failed to query s3_table count")
	Expect(count).To(Equal(4), "s3_table should have 4 rows after writing")
	h.KillPortForwardProcess()

	By("Check the datanode data and WAL PVCs exist before deletion")
	dataPVCs, err := h.GetPVCs(ctx, cluster.Namespace, common.ResourceName(cluster.Name, greptimev1alpha1.DatanodeRoleKind), common.FileStorageTypeDatanode)
	Expect(err).NotTo(HaveOccurred(), "failed to get datanode PVCs")
	Expect(len(dataPVCs)).To(Equal(1), "datanode should have 1 data PVC before deletion")
	walPVCs, err := h.GetPVCs(ctx, cluster.Namespace, common.ResourceName(cluster.Name, greptimev1alpha1.DatanodeRoleKind), common.FileStorageTypeWAL)
	Expect(err).NotTo(HaveOccurred(), "failed to get WAL PVCs")
	Expect(len(walPVCs)).To(Equal(1), "datanode should have 1 WAL PVC before deletion")

	By("Delete the cluster; its datanode data and WAL PVCs are removed")
	Expect(h.Delete(ctx, cluster)).NotTo(HaveOccurred(), "failed to delete cluster")
	Eventually(func() bool {
		err := h.Get(ctx, client.ObjectKey{Name: cluster.Name, Namespace: cluster.Namespace}, new(greptimev1alpha1.GreptimeDBCluster))
		return apierrors.IsNotFound(err)
	}, helper.DefaultTimeout, time.Second).Should(BeTrue(), "cluster CR should be deleted")

	Eventually(func() error {
		for _, fsType := range []common.FileStorageType{common.FileStorageTypeDatanode, common.FileStorageTypeWAL} {
			pvcs, err := h.GetPVCs(ctx, cluster.Namespace, common.ResourceName(cluster.Name, greptimev1alpha1.DatanodeRoleKind), fsType)
			if err != nil {
				return err
			}
			if len(pvcs) != 0 {
				return fmt.Errorf("%s PVCs should be deleted with the cluster, got %d", fsType, len(pvcs))
			}
		}
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	By("Recreate the cluster from the same S3 root and verify the data is recovered")
	cluster = loadCluster()
	Expect(h.Create(ctx, cluster)).NotTo(HaveOccurred(), "failed to recreate greptimedbcluster")
	waitRunning(cluster)

	addr = portForward(cluster)
	count, err = h.QuerySQLCount(ctx, addr, "SELECT count(*) FROM s3_table")
	Expect(err).NotTo(HaveOccurred(), "failed to query s3_table count after recovery")
	Expect(count).To(Equal(4), "s3_table should have 4 rows recovered from S3")
	h.KillPortForwardProcess()

	By("Delete the cluster")
	Expect(h.Delete(ctx, cluster)).NotTo(HaveOccurred(), "failed to delete cluster")
	Eventually(func() bool {
		err := h.Get(ctx, client.ObjectKey{Name: cluster.Name, Namespace: cluster.Namespace}, new(greptimev1alpha1.GreptimeDBCluster))
		return apierrors.IsNotFound(err)
	}, helper.DefaultTimeout, time.Second).Should(BeTrue(), "cluster CR should be deleted")
}
