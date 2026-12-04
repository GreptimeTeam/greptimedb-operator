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

package greptimedbstandalone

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

// TestStandaloneS3 verifies that a standalone backed by S3 object storage (the
// e2e rustfs deployment) starts, accepts writes, and flushes its SST files to
// S3. Unlike the cluster mode, the standalone's catalog is local, so the test
// asserts S3 usage directly by listing the bucket instead of recreating the
// instance.
func TestStandaloneS3(ctx context.Context, h *helper.Helper) {
	const (
		testCRFile  = "./testdata/resources/standalone/s3/standalone.yaml"
		testSQLFile = "./testdata/sql/standalone/s3.sql"
		s3Bucket    = "greptimedb-bucket"
	)

	// A per-run root isolates this run's SST files from leftovers of earlier
	// runs, so a new key after flush_table proves this run wrote to S3.
	s3Root := fmt.Sprintf("e2e-standalone-s3-%d", time.Now().UnixNano())

	By(fmt.Sprintf("greptimestandalone S3 test with CR file %s and SQL file %s", testCRFile, testSQLFile))

	testStandalone := new(greptimev1alpha1.GreptimeDBStandalone)
	err := h.LoadCR(testCRFile, testStandalone)
	Expect(err).NotTo(HaveOccurred(), "failed to load greptime crd from file")

	testStandalone.Spec.ObjectStorageProvider.S3.Root = s3Root

	err = h.Create(ctx, testStandalone)
	Expect(err).NotTo(HaveOccurred(), "failed to create greptimedbstandalone")

	By("Check the status of testStandalone")
	Eventually(func() error {
		phase, err := h.GetPhase(ctx, testStandalone.Namespace, testStandalone.Name, new(greptimev1alpha1.GreptimeDBStandalone))
		if err != nil {
			return err
		}
		if phase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("standalone is not running")
		}
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	err = h.Get(ctx, client.ObjectKey{Name: testStandalone.Name, Namespace: testStandalone.Namespace}, testStandalone)
	Expect(err).NotTo(HaveOccurred(), "failed to get standalone")

	By("List the S3 objects before the write")
	before, err := h.ListS3Objects(ctx, s3Bucket, s3Root)
	Expect(err).NotTo(HaveOccurred(), "failed to list S3 objects before the write")
	beforeSet := make(map[string]struct{}, len(before))
	for _, k := range before {
		beforeSet[k] = struct{}{}
	}

	By("Write a partitioned table and flush it to S3")
	frontendAddr, err := h.PortForward(ctx, testStandalone.Namespace, common.ResourceName(testStandalone.Name, greptimev1alpha1.StandaloneRoleKind), int(testStandalone.Spec.PostgreSQLPort))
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

	count, err := h.QuerySQLCount(ctx, frontendAddr, "SELECT count(*) FROM s3_table")
	Expect(err).NotTo(HaveOccurred(), "failed to query s3_table count")
	Expect(count).To(Equal(4), "s3_table should have 4 rows after writing")

	By("Verify that flush_table produced a new SST key in the S3 bucket")
	after, err := h.ListS3Objects(ctx, s3Bucket, s3Root)
	Expect(err).NotTo(HaveOccurred(), "failed to list S3 objects after flush")
	var newKeys []string
	for _, k := range after {
		if _, ok := beforeSet[k]; !ok {
			newKeys = append(newKeys, k)
		}
	}
	Expect(len(newKeys)).To(BeNumerically(">", 0), "flush_table should have produced a new SST key under %s", s3Root)

	By("Kill the port forwarding process")
	h.KillPortForwardProcess()

	By("Delete standalone")
	err = h.Delete(ctx, testStandalone)
	Expect(err).NotTo(HaveOccurred(), "failed to delete standalone")
	Eventually(func() bool {
		err := h.Get(ctx, client.ObjectKey{Name: testStandalone.Name, Namespace: testStandalone.Namespace}, new(greptimev1alpha1.GreptimeDBStandalone))
		return apierrors.IsNotFound(err)
	}, helper.DefaultTimeout, time.Second).Should(BeTrue(), "standalone CR should be deleted")

	By("Remove the PVCs of the standalone")
	for _, fsType := range []common.FileStorageType{common.FileStorageTypeDatanode, common.FileStorageTypeWAL} {
		pvcs, err := h.GetPVCs(ctx, testStandalone.Namespace, common.ResourceName(testStandalone.Name, greptimev1alpha1.StandaloneRoleKind), fsType)
		Expect(err).NotTo(HaveOccurred(), "failed to get PVCs")
		for _, pvc := range pvcs {
			err = h.Delete(ctx, &pvc)
			Expect(err).NotTo(HaveOccurred(), "failed to delete PVC")
		}
	}
}
