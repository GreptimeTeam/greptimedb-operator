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

package v1alpha1

import (
	"testing"

	"k8s.io/utils/ptr"
)

func TestValidateRemoteCache(t *testing.T) {
	newCluster := func(rc *RemoteCacheSpec) *GreptimeDBCluster {
		return &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode: &DatanodeSpec{RemoteCache: rc},
			},
		}
	}

	if err := newCluster(&RemoteCacheSpec{
		Enable:           ptr.To(true),
		AvailabilityZone: "az-a",
		ReadThrough:      ptr.To(true),
		RefreshInterval:  "2s",
		MaxStaleness:     "30s",
		NeighborhoodSize: ptr.To(int32(2)),
		BatchSize:        ptr.To(int32(16)),
		ConnectTimeout:   "75ms",
		RequestTimeout:   "1s",
	}).Validate(); err != nil {
		t.Fatalf("valid remote cache config rejected: %v", err)
	}

	if err := newCluster(&RemoteCacheSpec{AvailabilityZone: " az-a"}).Validate(); err == nil {
		t.Fatal("expected error for availabilityZone whitespace")
	}
	if err := newCluster(&RemoteCacheSpec{RefreshInterval: "not-a-duration"}).Validate(); err == nil {
		t.Fatal("expected error for invalid refreshInterval")
	}
	if err := newCluster(&RemoteCacheSpec{RefreshInterval: "5s", MaxStaleness: "5s"}).Validate(); err == nil {
		t.Fatal("expected error when maxStaleness <= refreshInterval")
	}
	if err := newCluster(&RemoteCacheSpec{ConnectTimeout: "-1s"}).Validate(); err == nil {
		t.Fatal("expected error for negative connectTimeout")
	}
	if err := newCluster(&RemoteCacheSpec{RequestTimeout: "0s"}).Validate(); err == nil {
		t.Fatal("expected error for zero requestTimeout")
	}
	if err := newCluster(&RemoteCacheSpec{NeighborhoodSize: ptr.To(int32(0))}).Validate(); err == nil {
		t.Fatal("expected error for zero neighborhoodSize")
	}
	if err := newCluster(&RemoteCacheSpec{BatchSize: ptr.To(int32(65))}).Validate(); err == nil {
		t.Fatal("expected error for batchSize > 64")
	}

	frontendCluster := &GreptimeDBCluster{
		Spec: GreptimeDBClusterSpec{
			Frontend: &FrontendSpec{
				RemoteCache: &RemoteCacheSpec{BatchSize: ptr.To(int32(0))},
			},
		},
	}
	if err := frontendCluster.Validate(); err == nil {
		t.Fatal("expected error for invalid frontend remote cache batchSize")
	}
}
