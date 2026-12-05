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

package e2e

import (
	"context"

	. "github.com/onsi/ginkgo/v2"

	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/greptimedbstandalone"
)

var _ = Describe("Test GreptimeDBStandalone", func() {
	var (
		ctx = context.Background()
	)

	It("Test a basic standalone", func() {
		greptimedbstandalone.TestBasicStandalone(ctx, h)
	})
	It("Test a standalone with empty dir", func() {
		greptimedbstandalone.TestStandaloneWithEmptyDir(ctx, h)
	})
	It("Test a standalone enable ipv6", func() {
		greptimedbstandalone.TestStandaloneWithEnableIPv6(ctx, h)
	})

	It("Test a standalone with HTTP API server", func() {
		greptimedbstandalone.TestStandaloneHTTPAPIServer(ctx, h)
	})

	It("Test a standalone with S3 object storage", func() {
		greptimedbstandalone.TestStandaloneS3(ctx, h)
	})
})
