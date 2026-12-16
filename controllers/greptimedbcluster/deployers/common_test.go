// Copyright 2025 Greptime Team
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

package deployers

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/deployer"
)

func TestCommonBuilderVectorConfigHash(t *testing.T) {
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: "default",
		},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Monitoring: &v1alpha1.MonitoringSpec{
				Enabled: true,
				TTL:     "30d",
				Vector:  &v1alpha1.VectorSpec{},
			},
		},
	}

	builder := &CommonBuilder{Cluster: cluster}

	t.Run("vector config hash is set when monitoring and vector are enabled", func(t *testing.T) {
		annotations, err := builder.configAnnotations([]byte("config"))
		if err != nil {
			t.Fatalf("configAnnotations() error = %v", err)
		}
		if annotations[deployer.VectorConfigHash] == "" {
			t.Fatalf("expected vector config hash to be set, got %v", annotations)
		}
	})

	t.Run("vector config hash is absent when monitoring is disabled", func(t *testing.T) {
		cluster.Spec.Monitoring.Enabled = false
		defer func() { cluster.Spec.Monitoring.Enabled = true }()

		annotations, err := builder.configAnnotations([]byte("config"))
		if err != nil {
			t.Fatalf("configAnnotations() error = %v", err)
		}
		if _, ok := annotations[deployer.VectorConfigHash]; ok {
			t.Fatalf("expected vector config hash to be absent, got %v", annotations)
		}
	})
}
