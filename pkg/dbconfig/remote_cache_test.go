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

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	plugin := findRemoteCachePlugin(t, data)
	if plugin == nil {
		t.Fatalf("expected experimental_remote_cache plugin, got:\n%s", string(data))
	}
	if got := plugin.Get("enable"); got != true {
		t.Fatalf("enable = %#v, want true", got)
	}
	if got := plugin.Get("availability_zone"); got != "az-a" {
		t.Fatalf("availability_zone = %#v, want az-a", got)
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
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{EnableRemoteCache: ptr.To(false)}

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	if plugin := findRemoteCachePlugin(t, data); plugin != nil {
		t.Fatalf("unexpected experimental_remote_cache plugin when explicitly disabled:\n%s", string(data))
	}
}

func TestDatanodeRemoteCachePreservesUserPlugin(t *testing.T) {
	userConfig := `[[plugins]]
[plugins.experimental_remote_cache]
enable = false
availability_zone = "custom-az"
`
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Datanode = &v1alpha1.DatanodeSpec{
		ComponentSpec: v1alpha1.ComponentSpec{Config: userConfig},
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

	data, err := FromCluster(cluster, cluster.GetDatanode())
	if err != nil {
		t.Fatal(err)
	}
	if plugin := findRemoteCachePlugin(t, data); plugin == nil {
		t.Fatalf("expected remote cache plugin alongside user plugin, got:\n%s", string(data))
	}
	if got := string(data); !containsAll(got, []string{"experimental_sketch_index", "experimental_remote_cache"}) {
		t.Fatalf("expected both plugins in generated config:\n%s", got)
	}
}

func TestFrontendRemoteCacheDisabledByDefault(t *testing.T) {
	cluster := newRemoteCacheTestCluster()
	cluster.Spec.Frontend = &v1alpha1.FrontendSpec{}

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
	cluster.Spec.Frontend = &v1alpha1.FrontendSpec{EnableRemoteCache: ptr.To(true)}

	data, err := FromCluster(cluster, cluster.GetFrontend())
	if err != nil {
		t.Fatal(err)
	}
	plugin := findRemoteCachePlugin(t, data)
	if plugin == nil {
		t.Fatalf("expected frontend experimental_remote_cache plugin:\n%s", string(data))
	}
	if got := plugin.Get("enable"); got != true {
		t.Fatalf("enable = %#v, want true", got)
	}
	if got := plugin.Get("availability_zone"); got != "az-a" {
		t.Fatalf("availability_zone = %#v, want az-a", got)
	}
}

func containsAll(s string, substrings []string) bool {
	for _, sub := range substrings {
		if !contains(s, sub) {
			return false
		}
	}
	return true
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
