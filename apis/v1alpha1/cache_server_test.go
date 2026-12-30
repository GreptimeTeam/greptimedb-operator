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

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

func TestCacheServerDisabledByDefault(t *testing.T) {
	cluster := &GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
		Spec: GreptimeDBClusterSpec{
			Base: &PodTemplateSpec{
				MainContainer: &MainContainerSpec{Image: "greptime/greptimedb:latest"},
			},
		},
	}
	if err := cluster.SetDefaults(); err != nil {
		t.Fatalf("SetDefaults() error = %v", err)
	}
	if cluster.Spec.CacheServer != nil {
		t.Fatalf("cacheServer must stay nil by default, got %+v", cluster.Spec.CacheServer)
	}
}

func TestCacheServerSetDefaults(t *testing.T) {
	cluster := &GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
		Spec: GreptimeDBClusterSpec{
			Base: &PodTemplateSpec{
				MainContainer: &MainContainerSpec{Image: "greptime/greptimedb-enterprise:latest"},
			},
			CacheServer: &CacheServerSpec{
				ComponentSpec: ComponentSpec{
					Replicas: ptr.To(int32(2)),
				},
				AvailabilityZone: "az-a",
				Limits: &CacheServerLimitsSpec{
					Capacity: "128GiB",
				},
				Storage: &CacheServerStorageSpec{
					FileStorage: &FileStorage{
						StorageClassName: ptr.To("local-path"),
					},
				},
			},
		},
	}
	if err := cluster.SetDefaults(); err != nil {
		t.Fatalf("SetDefaults() error = %v", err)
	}
	cs := cluster.Spec.CacheServer
	if cs == nil {
		t.Fatal("cacheServer should be defaulted")
	}
	if *cs.Replicas != 2 {
		t.Fatalf("replicas = %d, want 2", *cs.Replicas)
	}
	if cs.RPCPort != DefaultRPCPort || cs.HTTPPort != DefaultHTTPPort {
		t.Fatalf("ports = %d/%d, want %d/%d", cs.RPCPort, cs.HTTPPort, DefaultRPCPort, DefaultHTTPPort)
	}
	if cs.AvailabilityZone != "az-a" {
		t.Fatalf("availabilityZone = %q, want az-a", cs.AvailabilityZone)
	}
	if cs.Weight == nil || *cs.Weight != DefaultCacheServerWeight {
		t.Fatalf("weight = %v, want %d", cs.Weight, DefaultCacheServerWeight)
	}
	if cs.HeartbeatInterval != DefaultCacheServerHeartbeatInterval {
		t.Fatalf("heartbeatInterval = %q, want %q", cs.HeartbeatInterval, DefaultCacheServerHeartbeatInterval)
	}
	if cs.Limits == nil || cs.Limits.Capacity != "128GiB" {
		t.Fatalf("limits.capacity should keep user value 128GiB, got %+v", cs.Limits)
	}
	if cs.Limits.IndexCapacity != DefaultCacheServerIndexCapacity ||
		cs.Limits.MaxStaging != DefaultCacheServerMaxStaging ||
		cs.Limits.MaxObject != DefaultCacheServerMaxObject {
		t.Fatalf("unexpected default limits: %+v", cs.Limits)
	}
	if cs.Limits.MaxConcurrentReaders == nil || *cs.Limits.MaxConcurrentReaders != DefaultCacheServerMaxConcurrentReaders {
		t.Fatalf("unexpected maxConcurrentReaders: %v", cs.Limits.MaxConcurrentReaders)
	}
	if cs.Limits.MaxConcurrentWriters == nil || *cs.Limits.MaxConcurrentWriters != DefaultCacheServerMaxConcurrentWriters {
		t.Fatalf("unexpected maxConcurrentWriters: %v", cs.Limits.MaxConcurrentWriters)
	}
	if cs.Limits.MaxConcurrentFills == nil || *cs.Limits.MaxConcurrentFills != DefaultCacheServerMaxConcurrentFills {
		t.Fatalf("unexpected maxConcurrentFills: %v", cs.Limits.MaxConcurrentFills)
	}
	if cs.Limits.WriteIdleTimeout != DefaultCacheServerWriteIdleTimeout {
		t.Fatalf("writeIdleTimeout = %q", cs.Limits.WriteIdleTimeout)
	}
	if cs.Limits.ReadIdleTimeout != DefaultCacheServerReadIdleTimeout {
		t.Fatalf("readIdleTimeout = %q", cs.Limits.ReadIdleTimeout)
	}
	fs := cs.GetFileStorage()
	if fs == nil {
		t.Fatal("storage.fs should be defaulted")
	}
	if fs.Name != DefaultCacheServerFileStorageName ||
		fs.StorageSize != DefaultCacheServerFileStorageSize ||
		fs.MountPath != DefaultCacheServerFileStorageMountPath ||
		fs.StorageRetainPolicy != DefaultStorageRetainPolicyType {
		t.Fatalf("unexpected default file storage: %+v", fs)
	}
	if fs.GetStorageClassName() == nil || *fs.GetStorageClassName() != "local-path" {
		t.Fatalf("storageClassName should keep user value, got %v", fs.GetStorageClassName())
	}
	if cs.RollingUpdate == nil {
		t.Fatal("rollingUpdate should be defaulted")
	}
}

func TestCacheServerMergeWithBaseTemplate(t *testing.T) {
	cluster := &GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
		Spec: GreptimeDBClusterSpec{
			Base: &PodTemplateSpec{
				MainContainer: &MainContainerSpec{
					Image: "greptime/greptimedb-enterprise:latest",
				},
			},
			CacheServer: &CacheServerSpec{},
		},
	}
	if err := cluster.SetDefaults(); err != nil {
		t.Fatalf("SetDefaults() error = %v", err)
	}
	if err := cluster.MergeWithBaseTemplate(); err != nil {
		t.Fatalf("MergeWithBaseTemplate() error = %v", err)
	}
	cs := cluster.Spec.CacheServer
	if cs.Template == nil || cs.Template.MainContainer == nil {
		t.Fatal("cacheServer template should be merged with base")
	}
	if cs.Template.MainContainer.Image != "greptime/greptimedb-enterprise:latest" {
		t.Fatalf("image = %q", cs.Template.MainContainer.Image)
	}
	if cs.Template.MainContainer.StartupProbe == nil || cs.Template.MainContainer.StartupProbe.HTTPGet.Port.IntVal != DefaultHTTPPort {
		t.Fatalf("startup probe port should use cache server HTTP port, got %+v", cs.Template.MainContainer.StartupProbe)
	}
}

func TestValidateCacheServer(t *testing.T) {
	objectStorage := &ObjectStorageProviderSpec{
		S3: &S3Storage{
			Bucket:   "bucket",
			Endpoint: "s3.amazonaws.com",
			Region:   "us-west-2",
			Root:     "root",
		},
	}
	newCluster := func(cs *CacheServerSpec, osp *ObjectStorageProviderSpec) *GreptimeDBCluster {
		return &GreptimeDBCluster{
			ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
			Spec: GreptimeDBClusterSpec{
				CacheServer:           cs,
				ObjectStorageProvider: osp,
			},
		}
	}

	if err := newCluster(&CacheServerSpec{}, objectStorage).Validate(); err != nil {
		t.Fatalf("valid cacheServer config rejected: %v", err)
	}
	if err := newCluster(nil, nil).Validate(); err != nil {
		t.Fatalf("cluster without cacheServer must remain valid: %v", err)
	}
	if err := newCluster(&CacheServerSpec{}, nil).Validate(); err == nil {
		t.Fatal("expected error when cacheServer is configured without object storage")
	}
	if err := newCluster(&CacheServerSpec{ComponentSpec: ComponentSpec{Config: "[grpc.tls]\n"}}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for grpc.tls")
	}
	if err := newCluster(&CacheServerSpec{ComponentSpec: ComponentSpec{Config: "invalid = ["}}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for invalid toml")
	}
	if err := newCluster(&CacheServerSpec{AvailabilityZone: " az-a"}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for availabilityZone whitespace")
	}
	if err := newCluster(&CacheServerSpec{Weight: ptr.To(int32(0))}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for zero weight")
	}
	if err := newCluster(&CacheServerSpec{HeartbeatInterval: "0s"}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for zero heartbeatInterval")
	}
	if err := newCluster(&CacheServerSpec{HeartbeatInterval: "not-a-duration"}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for invalid heartbeatInterval")
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "10GiB", IndexCapacity: "8GiB", MaxStaging: "4GiB", MaxObject: "1GiB"},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error when indexCapacity + maxStaging > capacity")
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "64GiB", IndexCapacity: "56GiB", MaxStaging: "8GiB", MaxObject: "9GiB"},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error when maxObject > min(indexCapacity, maxStaging)")
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "50Mi", IndexCapacity: "20Mi", MaxStaging: "20Mi", MaxObject: "6Mi"},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for Kubernetes-style Mi suffix")
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "50MiB", IndexCapacity: "20MiB", MaxStaging: "20MiB", MaxObject: "6MiB"},
	}, objectStorage).Validate(); err != nil {
		t.Fatalf("expected MiB format to be accepted: %v", err)
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "1GB", IndexCapacity: "500KiB", MaxStaging: "500KiB", MaxObject: "1B"},
	}, objectStorage).Validate(); err != nil {
		t.Fatalf("expected supported cache server byte units to be accepted: %v", err)
	}
	// GreptimeDB ReadableSize treats GB as a binary unit: 9GB + 1.5GiB = 10.5GiB.
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "10GiB", IndexCapacity: "9GB", MaxStaging: "1.5GiB", MaxObject: "1GiB"},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected GB to be treated as binary GiB during limit validation")
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "11GiB", IndexCapacity: "9GB", MaxStaging: "1.5GiB", MaxObject: "1GiB"},
	}, objectStorage).Validate(); err != nil {
		t.Fatalf("expected mixed binary units within capacity to be accepted: %v", err)
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "1G", IndexCapacity: "512M", MaxStaging: "512M", MaxObject: "1B"},
	}, objectStorage).Validate(); err != nil {
		t.Fatalf("expected short binary units to be accepted: %v", err)
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{Capacity: "1024", IndexCapacity: "512", MaxStaging: "512", MaxObject: "1"},
	}, objectStorage).Validate(); err != nil {
		t.Fatalf("expected unitless byte sizes to be accepted: %v", err)
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{MaxConcurrentReaders: ptr.To(int32(0))},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for zero maxConcurrentReaders")
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{WriteIdleTimeout: "-1s"},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for negative writeIdleTimeout")
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{ReadIdleTimeout: "-1s"},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for negative readIdleTimeout")
	}
	if err := newCluster(&CacheServerSpec{
		Limits: &CacheServerLimitsSpec{MaxConcurrentFills: ptr.To(int32(0))},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for zero maxConcurrentFills")
	}
	if err := newCluster(&CacheServerSpec{
		Storage: &CacheServerStorageSpec{FileStorage: &FileStorage{UseEmptyDir: ptr.To(true), StorageClassName: ptr.To("local")}},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for useEmptyDir with storageClassName")
	}
	if err := newCluster(&CacheServerSpec{
		Storage: &CacheServerStorageSpec{FileStorage: &FileStorage{StorageSize: "0Gi"}},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for zero storage size")
	}
	if err := newCluster(&CacheServerSpec{
		Storage: &CacheServerStorageSpec{FileStorage: &FileStorage{StorageRetainPolicy: "Invalid"}},
	}, objectStorage).Validate(); err == nil {
		t.Fatal("expected error for invalid storageRetainPolicy")
	}
}
