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

package e2e

import (
	"context"

	. "github.com/onsi/ginkgo/v2"

	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/greptimedbcluster"
)

var _ = Describe("Test GreptimeDBCluster", func() {
	var (
		ctx = context.Background()
	)

	It("Test a basic cluster", func() {
		greptimedbcluster.TestBasicCluster(ctx, h)
	})

	It("Test a cluster that enables remote wal", func() {
		greptimedbcluster.TestClusterEnableRemoteWal(ctx, h)
	})

	It("Test a cluster that enables flow", func() {
		greptimedbcluster.TestClusterEnableFlow(ctx, h)
	})

	It("Test scaling a cluster up and down", func() {
		greptimedbcluster.TestScaleCluster(ctx, h)
	})

	It("Test migrate region scatter during rolling upgrade", func() {
		greptimedbcluster.TestMigrateRegionScatter(ctx, h)
	})

	It("Test migrate region rotate during rolling upgrade", func() {
		greptimedbcluster.TestMigrateRegionRotate(ctx, h)
	})

	It("Test migrate region scale-down", func() {
		greptimedbcluster.TestMigrateRegionScaleDown(ctx, h)
	})

	It("Test migrate region scale-up", func() {
		greptimedbcluster.TestMigrateRegionScaleUp(ctx, h)
	})

	It("Test migrate region with simultaneous scale-down and rolling upgrade", func() {
		greptimedbcluster.TestMigrateRegionScaleAndRoll(ctx, h)
	})

	It("Test migrate region scale-down during rolling upgrade", func() {
		greptimedbcluster.TestMigrateRegionScaleDownDuringRoll(ctx, h)
	})

	It("Test migrate region read/write interruption", func() {
		greptimedbcluster.TestMigrateRegionReadWrite(ctx, h)
	})

	It("Test a cluster with dedicated WAL", func() {
		greptimedbcluster.TestClusterDedicatedWAL(ctx, h)
	})

	It("Test a cluster that enables monitoring", func() {
		greptimedbcluster.TestClusterEnableMonitoring(ctx, h)
	})

	It("Test a cluster with frontend groups", func() {
		greptimedbcluster.TestClusterFrontendGroups(ctx, h)
	})

	It("Test a cluster with mysql as the meta backend", func() {
		greptimedbcluster.TestMySQLMetaBackend(ctx, h)
	})

	It("Test a cluster with postgresql as the meta backend", func() {
		greptimedbcluster.TestPostgreSQLMetaBackend(ctx, h)
	})

	It("Test a cluster with read write groups", func() {
		greptimedbcluster.TestClusterReadWriteGroups(ctx, h)
	})

	It("Test a cluster with empty dir", func() {
		greptimedbcluster.TestClusterWithEmptyDir(ctx, h)
	})

	It("Test a cluster with S3 object storage", func() {
		greptimedbcluster.TestS3ObjectStorage(ctx, h)
	})

	It("Test a cluster with enable ipv6", func() {
		greptimedbcluster.TestClusterWithEnableIPv6(ctx, h)
	})

	It("Test a cluster with HTTP API server", func() {
		greptimedbcluster.TestClusterHTTPAPIServer(ctx, h)
	})

	It("Test a cluster with enterprise cache server", func() {
		greptimedbcluster.TestClusterWithCacheServer(ctx, h)
	})
})
