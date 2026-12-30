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

package dbconfig

import (
	"testing"

	"github.com/pelletier/go-toml"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
)

func TestFromClusterForCacheServerConfig(t *testing.T) {
	defer stubGetSecretsData(t, map[string]map[string]string{
		"default/s3-credentials": {
			"access-key-id":     "test-ak",
			"secret-access-key": "test-sk",
		},
	})()

	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "mycluster", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			ConfigMergeStrategy: v1alpha1.ConfigMergeStrategyOperatorFirst,
			ObjectStorageProvider: &v1alpha1.ObjectStorageProviderSpec{
				S3: &v1alpha1.S3Storage{
					Bucket:     "my-bucket",
					Root:       "my-root",
					Region:     "us-east-1",
					Endpoint:   "http://s3.example.com",
					SecretName: "s3-credentials",
				},
			},
			Meta: &v1alpha1.MetaSpec{
				RPCPort: 3002,
			},
			CacheServer: &v1alpha1.CacheServerSpec{
				ComponentSpec: v1alpha1.ComponentSpec{
					Logging: &v1alpha1.LoggingSpec{
						Level:           v1alpha1.LoggingLevelInfo,
						LogsDir:         "/var/log/cache-server",
						Format:          v1alpha1.LogFormatJSON,
						OnlyLogToStdout: ptr.To(false),
					},
				},
				RPCPort:           4101,
				HTTPPort:          4102,
				AvailabilityZone:  "az-a",
				Weight:            ptr.To(int32(3)),
				HeartbeatInterval: "7s",
				Limits: &v1alpha1.CacheServerLimitsSpec{
					Capacity:             "128GiB",
					IndexCapacity:        "100GiB",
					MaxStaging:           "20GiB",
					MaxObject:            "10GiB",
					MaxConcurrentReaders: ptr.To(int32(32)),
					MaxConcurrentWriters: ptr.To(int32(16)),
					MaxConcurrentFills:   ptr.To(int32(8)),
					WriteIdleTimeout:     "45s",
					ReadIdleTimeout:      "40s",
				},
				Storage: &v1alpha1.CacheServerStorageSpec{
					FileStorage: &v1alpha1.FileStorage{
						MountPath: "/data/greptimedb",
					},
				},
			},
		},
	}

	data, err := FromCluster(cluster, cluster.GetCacheServer())
	if err != nil {
		t.Fatal(err)
	}

	tree, err := toml.Load(string(data))
	if err != nil {
		t.Fatal(err)
	}

	check := func(key string, want interface{}) {
		t.Helper()
		got := tree.Get(key)
		if got != want {
			t.Errorf("%s = %#v, want %#v\nconfig:\n%s", key, got, want, string(data))
		}
	}

	check("availability_zone", "az-a")
	check("weight", int64(3))
	check("heartbeat_interval", "7s")
	check("storage.root", "/data/greptimedb")
	check("object_store.type", "S3")
	check("object_store.bucket", "my-bucket")
	check("object_store.root", "my-root")
	check("object_store.region", "us-east-1")
	check("object_store.endpoint", "http://s3.example.com")
	check("object_store.access_key_id", "test-ak")
	check("object_store.secret_access_key", "test-sk")
	check("object_store.probe_on_startup", false)
	check("limits.capacity", "128GiB")
	check("limits.index_capacity", "100GiB")
	check("limits.max_staging", "20GiB")
	check("limits.max_object", "10GiB")
	check("limits.max_concurrent_readers", int64(32))
	check("limits.max_concurrent_writers", int64(16))
	check("limits.max_concurrent_fills", int64(8))
	check("limits.write_idle_timeout", "45s")
	check("limits.read_idle_timeout", "40s")
	for _, addressKey := range []string{"metasrv_addrs", "grpc.bind_addr", "grpc.server_addr", "http.addr"} {
		if tree.Has(addressKey) {
			t.Errorf("%s should be passed via container args, not ConfigMap config", addressKey)
		}
	}
	check("logging.dir", "/var/log/cache-server")
	check("logging.level", "info")
	check("logging.log_format", "json")
}
