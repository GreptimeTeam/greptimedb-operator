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
	"strings"
	"testing"

	"github.com/pelletier/go-toml"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
)

func newRemoteCacheTestCluster() *v1alpha1.GreptimeDBCluster {
	return &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "test-cluster", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			ConfigMergeStrategy: v1alpha1.ConfigMergeStrategyInjectedDataFirst,
			CacheServer: &v1alpha1.CacheServerSpec{
				ComponentSpec:    v1alpha1.ComponentSpec{Replicas: ptr.To(int32(1))},
				AvailabilityZone: "az-a",
			},
		},
	}
}

func findRemoteCachePlugin(t *testing.T, data []byte) *toml.Tree {
	t.Helper()
	tree, err := toml.Load(string(data))
	if err != nil {
		t.Fatal(err)
	}
	plugins, ok := tree.Get("plugins").([]*toml.Tree)
	if !ok {
		return nil
	}
	for _, plugin := range plugins {
		if value := plugin.Get("experimental_remote_cache"); value != nil {
			remoteCache, ok := value.(*toml.Tree)
			if !ok {
				t.Fatalf("experimental_remote_cache is not a table: %T", value)
			}
			return remoteCache
		}
	}
	return nil
}

func TestDatanodeRemoteCacheDefaultEnabledWithCacheServer(t *testing.T) {
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{}
	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	plugin := findRemoteCachePlugin(t, data)
	if plugin == nil {
		t.Fatalf("expected experimental_remote_cache plugin, got:\n%s", string(data))
	}
	checks := map[string]interface{}{
		"enable":            true,
		"refresh_interval":  "5s",
		"max_staleness":     "60s",
		"neighborhood_size": int64(3),
		"batch_size":        int64(32),
		"connect_timeout":   "20ms",
		"request_timeout":   "200ms",
	}
	for key, want := range checks {
		if got := plugin.Get(key); got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
	if plugin.Has("read_through") {
		t.Errorf("read_through should be omitted when not configured")
	}
	if plugin.Has("availability_zone") {
		t.Errorf("availability_zone should be omitted when not configured in RemoteCacheSpec")
	}
}

func TestDatanodeRemoteCacheDisabledWithoutCacheServer(t *testing.T) {
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "test-cluster", Namespace: "default"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			ConfigMergeStrategy: v1alpha1.ConfigMergeStrategyInjectedDataFirst,
			Datanode:            &v1alpha1.DatanodeSpec{},
		},
	}
	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}
	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	if plugin := findRemoteCachePlugin(t, data); plugin != nil {
		t.Fatalf("unexpected experimental_remote_cache plugin without cache server:\n%s", string(data))
	}
}

func TestDatanodeRemoteCacheExplicitDisable(t *testing.T) {
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{
		RemoteCache: &v1alpha1.RemoteCacheSpec{Enable: ptr.To(false)},
	}

	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	if plugin := findRemoteCachePlugin(t, data); plugin != nil {
		t.Fatalf("unexpected experimental_remote_cache plugin when explicitly disabled:\n%s", string(data))
	}
}

func TestDatanodeRemoteCacheFullConfiguration(t *testing.T) {
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{
		RemoteCache: &v1alpha1.RemoteCacheSpec{
			Enable:           ptr.To(true),
			AvailabilityZone: "az-b",
			ReadThrough:      ptr.To(true),
			RefreshInterval:  "2s",
			MaxStaleness:     "30s",
			NeighborhoodSize: ptr.To(int32(2)),
			BatchSize:        ptr.To(int32(16)),
			ConnectTimeout:   "75ms",
			RequestTimeout:   "1s",
		},
	}

	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	plugin := findRemoteCachePlugin(t, data)
	if plugin == nil {
		t.Fatalf("expected experimental_remote_cache plugin, got:\n%s", string(data))
	}
	checks := map[string]interface{}{
		"enable":            true,
		"availability_zone": "az-b",
		"read_through":      true,
		"refresh_interval":  "2s",
		"max_staleness":     "30s",
		"neighborhood_size": int64(2),
		"batch_size":        int64(16),
		"connect_timeout":   "75ms",
		"request_timeout":   "1s",
	}
	for key, want := range checks {
		if got := plugin.Get(key); got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
}

func TestDatanodeRemoteCachePreservesUserPlugin(t *testing.T) {
	userConfig := `[[plugins]]
[plugins.experimental_remote_cache]
enable = false
availability_zone = "custom-az"
read_through = true
`
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{
		ComponentSpec: v1alpha1.ComponentSpec{Config: userConfig},
	}

	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	plugin := findRemoteCachePlugin(t, data)
	if plugin == nil {
		t.Fatalf("expected user remote cache plugin, got:\n%s", string(data))
	}
	if got := plugin.Get("enable"); got != false {
		t.Fatalf("enable = %#v, want user value false", got)
	}
	if got := plugin.Get("availability_zone"); got != "custom-az" {
		t.Fatalf("availability_zone = %#v, want custom-az", got)
	}
	if got := plugin.Get("read_through"); got != true {
		t.Fatalf("read_through = %#v, want user value true", got)
	}
	tree, err := toml.Load(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if plugins := tree.Get("plugins").([]*toml.Tree); len(plugins) != 1 {
		t.Fatalf("expected exactly 1 plugin, got %d:\n%s", len(plugins), string(data))
	}
}

func TestDatanodeRemoteCacheMergesWithUserPlugins(t *testing.T) {
	userConfig := `[[plugins]]
[plugins.experimental_sketch_index]
mem_threshold_on_create = "unlimited"
`
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{
		ComponentSpec: v1alpha1.ComponentSpec{Config: userConfig},
	}

	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	if plugin := findRemoteCachePlugin(t, data); plugin == nil {
		t.Fatalf("expected remote cache plugin alongside user plugin, got:\n%s", string(data))
	}
	got := string(data)
	if !strings.Contains(got, "experimental_sketch_index") || !strings.Contains(got, "experimental_remote_cache") {
		t.Fatalf("expected both plugins in generated config:\n%s", got)
	}
}

func TestDatanodeRemoteCacheMergesPartialUserOverride(t *testing.T) {
	userConfig := `[[plugins]]
[plugins.experimental_remote_cache]
request_timeout = "400ms"
`
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{
		ComponentSpec: v1alpha1.ComponentSpec{Config: userConfig},
		RemoteCache: &v1alpha1.RemoteCacheSpec{
			Enable:           ptr.To(true),
			AvailabilityZone: "az-a",
			RefreshInterval:  "2s",
		},
	}
	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	plugin := findRemoteCachePlugin(t, data)
	if plugin == nil {
		t.Fatalf("expected experimental_remote_cache plugin, got:\n%s", string(data))
	}
	checks := map[string]interface{}{
		"enable":            true,
		"availability_zone": "az-a",
		"refresh_interval":  "2s",
		"max_staleness":     "60s",
		"neighborhood_size": int64(3),
		"batch_size":        int64(32),
		"connect_timeout":   "20ms",
		"request_timeout":   "400ms",
	}
	for key, want := range checks {
		if got := plugin.Get(key); got != want {
			t.Errorf("%s = %#v, want %#v\nconfig:\n%s", key, got, want, string(data))
		}
	}
	tree, err := toml.Load(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if plugins := tree.Get("plugins").([]*toml.Tree); len(plugins) != 1 {
		t.Fatalf("expected exactly 1 plugin, got %d:\n%s", len(plugins), string(data))
	}
}

func TestDatanodeRemoteCacheMergesPartialUserOverrideOperatorFirst(t *testing.T) {
	userConfig := `[[plugins]]
[plugins.experimental_remote_cache]
request_timeout = "400ms"
`
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{
		ComponentSpec: v1alpha1.ComponentSpec{Config: userConfig},
		RemoteCache: &v1alpha1.RemoteCacheSpec{
			Enable:           ptr.To(true),
			AvailabilityZone: "az-a",
			RequestTimeout:   "1s",
		},
	}
	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}
	cluster.Spec.ConfigMergeStrategy = v1alpha1.ConfigMergeStrategyOperatorFirst

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	plugin := findRemoteCachePlugin(t, data)
	if plugin == nil {
		t.Fatalf("expected experimental_remote_cache plugin, got:\n%s", string(data))
	}
	if got := plugin.Get("request_timeout"); got != "1s" {
		t.Fatalf("request_timeout = %#v, want operator value 1s", got)
	}
	if got := plugin.Get("enable"); got != true {
		t.Fatalf("enable = %#v, want true", got)
	}
	if got := plugin.Get("availability_zone"); got != "az-a" {
		t.Fatalf("availability_zone = %#v, want az-a", got)
	}
}

func TestFrontendRemoteCacheDisabledByDefault(t *testing.T) {
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Frontend = &v1alpha1.FrontendSpec{}

	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	data, err := FromCluster(cluster, cluster.GetFrontend())
	if err != nil {
		t.Fatal(err)
	}
	if plugin := findRemoteCachePlugin(t, data); plugin != nil {
		t.Fatalf("unexpected frontend experimental_remote_cache plugin by default:\n%s", string(data))
	}
}

func TestFrontendRemoteCacheCanBeEnabled(t *testing.T) {
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Frontend = &v1alpha1.FrontendSpec{
		RemoteCache: &v1alpha1.RemoteCacheSpec{
			Enable:           ptr.To(true),
			AvailabilityZone: "az-a",
			RefreshInterval:  "2s",
			MaxStaleness:     "30s",
			NeighborhoodSize: ptr.To(int32(2)),
			BatchSize:        ptr.To(int32(16)),
		},
	}

	if err := cluster.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	data, err := FromCluster(cluster, cluster.GetFrontend())
	if err != nil {
		t.Fatal(err)
	}
	plugin := findRemoteCachePlugin(t, data)
	if plugin == nil {
		t.Fatalf("expected frontend experimental_remote_cache plugin:\n%s", string(data))
	}
	checks := map[string]interface{}{
		"enable":            true,
		"availability_zone": "az-a",
		"refresh_interval":  "2s",
		"max_staleness":     "30s",
		"neighborhood_size": int64(2),
		"batch_size":        int64(16),
		"connect_timeout":   "20ms",
		"request_timeout":   "200ms",
	}
	for key, want := range checks {
		if got := plugin.Get(key); got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
}
