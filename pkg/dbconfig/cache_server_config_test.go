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
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "mycluster", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			ConfigMergeStrategy: v1alpha1.ConfigMergeStrategyOperatorFirst,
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
					Capacity:             "128Gi",
					IndexCapacity:        "100Gi",
					MaxStaging:           "20Gi",
					MaxObject:            "10Gi",
					MaxConcurrentReaders: ptr.To(int32(32)),
					MaxConcurrentWriters: ptr.To(int32(16)),
					WriteIdleTimeout:     "45s",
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

	addrs, ok := tree.Get("metasrv_addrs").([]interface{})
	if !ok || len(addrs) != 1 || addrs[0] != "mycluster-meta.default:3002" {
		t.Errorf("metasrv_addrs = %#v, want [mycluster-meta.default:3002]", tree.Get("metasrv_addrs"))
	}
	check("availability_zone", "az-a")
	check("weight", int64(3))
	check("heartbeat_interval", "7s")
	check("grpc.bind_addr", "0.0.0.0:4101")
	check("http.addr", "0.0.0.0:4102")
	check("storage.root", "/data/greptimedb")
	check("limits.capacity", "128Gi")
	check("limits.index_capacity", "100Gi")
	check("limits.max_staging", "20Gi")
	check("limits.max_object", "10Gi")
	check("limits.max_concurrent_readers", int64(32))
	check("limits.max_concurrent_writers", int64(16))
	check("limits.write_idle_timeout", "45s")
	check("logging.dir", "/var/log/cache-server")
	check("logging.level", "info")
	check("logging.log_format", "json")
}

func TestFromClusterForCacheServerConfigIPv6(t *testing.T) {
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "mycluster", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			EnableIPv6: true,
			Meta:       &v1alpha1.MetaSpec{RPCPort: 3002},
			CacheServer: &v1alpha1.CacheServerSpec{
				RPCPort:  4001,
				HTTPPort: 4000,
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
	if got := tree.Get("grpc.bind_addr"); got != "[::]:4001" {
		t.Errorf("grpc.bind_addr = %#v, want [::]:4001", got)
	}
	if got := tree.Get("http.addr"); got != "[::]:4000" {
		t.Errorf("http.addr = %#v, want [::]:4000", got)
	}
	if got := tree.Get("limits.capacity"); got != v1alpha1.DefaultCacheServerCapacity {
		t.Errorf("limits.capacity = %#v, want %s", got, v1alpha1.DefaultCacheServerCapacity)
	}
}
