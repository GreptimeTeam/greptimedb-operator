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

package v1alpha1

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"dario.cat/mergo"
	"github.com/sergi/go-diff/diffmatchpatch"
	appsv1 "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"
)

func TestClusterSetDefaults(t *testing.T) {
	const (
		testDir        = "testdata/defaulting/greptimedbcluster/setdefaults"
		inputFileName  = "input.yaml"
		expectFileName = "expect.yaml"
	)

	entries, err := os.ReadDir(testDir)
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			inputFile := filepath.Join(testDir, entry.Name(), inputFileName)
			inputData, err := os.ReadFile(inputFile)
			if err != nil {
				t.Errorf("failed to read %s: %v", inputFile, err)
			}

			expectFile := filepath.Join(testDir, entry.Name(), expectFileName)
			expectData, err := os.ReadFile(expectFile)
			if err != nil {
				t.Fatalf("failed to read %s: %v", expectFile, err)
			}

			var (
				input  GreptimeDBCluster
				expect GreptimeDBCluster
			)
			if err := yaml.Unmarshal(inputData, &input); err != nil {
				t.Fatalf("failed to unmarshal %s: %v", inputFile, err)
			}
			if err := yaml.Unmarshal(expectData, &expect); err != nil {
				t.Fatalf("failed to unmarshal %s: %v", expectFile, err)
			}

			if err := input.SetDefaults(); err != nil {
				t.Fatalf("failed to set defaults: %v", err)
			}

			if !reflect.DeepEqual(input, expect) {
				rawInputData, err := yaml.Marshal(input)
				if err != nil {
					t.Fatalf("failed to marshal: %v", err)
				}

				rawExpectData, err := yaml.Marshal(expect)
				if err != nil {
					t.Fatalf("failed to marshal: %v", err)
				}

				// Use diffmatchpatch to get a human-readable diff.
				dmp := diffmatchpatch.New()
				t.Errorf("unexpected result for %s:\n%s", entry.Name(), dmp.DiffPrettyText(dmp.DiffMain(string(rawExpectData), string(rawInputData), false)))
			}
		}
	}
}

func TestClusterMerge(t *testing.T) {
	const (
		testDir        = "testdata/defaulting/greptimedbcluster/merge"
		inputFileName  = "input.yaml"
		expectFileName = "expect.yaml"
	)

	entries, err := os.ReadDir(testDir)
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			inputFile := filepath.Join(testDir, entry.Name(), inputFileName)
			inputData, err := os.ReadFile(inputFile)
			if err != nil {
				t.Errorf("failed to read %s: %v", inputFile, err)
			}

			expectFile := filepath.Join(testDir, entry.Name(), expectFileName)
			expectData, err := os.ReadFile(expectFile)
			if err != nil {
				t.Fatalf("failed to read %s: %v", expectFile, err)
			}

			var (
				input  GreptimeDBCluster
				expect GreptimeDBCluster
			)
			if err := yaml.Unmarshal(inputData, &input); err != nil {
				t.Fatalf("failed to unmarshal %s: %v", inputFile, err)
			}
			if err := yaml.Unmarshal(expectData, &expect); err != nil {
				t.Fatalf("failed to unmarshal %s: %v", expectFile, err)
			}

			if err := input.SetDefaults(); err != nil {
				t.Fatalf("failed to set defaults: %v", err)
			}

			if err := input.MergeWithBaseTemplate(); err != nil {
				t.Fatalf("failed to merge template: %v", err)
			}

			if err := input.MergeWithGlobalLogging(); err != nil {
				t.Fatalf("failed to merge logging: %v", err)
			}

			if !reflect.DeepEqual(input, expect) {
				rawInputData, err := yaml.Marshal(input)
				if err != nil {
					t.Fatalf("failed to marshal: %v", err)
				}

				rawExpectData, err := yaml.Marshal(expect)
				if err != nil {
					t.Fatalf("failed to marshal: %v", err)
				}

				// Use diffmatchpatch to get a human-readable diff.
				dmp := diffmatchpatch.New()
				t.Errorf("unexpected result for %s:\n%s", entry.Name(), dmp.DiffPrettyText(dmp.DiffMain(string(rawExpectData), string(rawInputData), false)))
			}
		}
	}
}

func TestStandaloneSetDefaults(t *testing.T) {
	const (
		testDir        = "testdata/defaulting/greptimedbstandalone"
		inputFileName  = "input.yaml"
		expectFileName = "expect.yaml"
	)

	entries, err := os.ReadDir(testDir)
	if err != nil {
		t.Fatal(err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			inputFile := filepath.Join(testDir, entry.Name(), inputFileName)
			inputData, err := os.ReadFile(inputFile)
			if err != nil {
				t.Errorf("failed to read %s: %v", inputFile, err)
			}

			expectFile := filepath.Join(testDir, entry.Name(), expectFileName)
			expectData, err := os.ReadFile(expectFile)
			if err != nil {
				t.Fatalf("failed to read %s: %v", expectFile, err)
			}

			var (
				input  GreptimeDBStandalone
				expect GreptimeDBStandalone
			)
			if err := yaml.Unmarshal(inputData, &input); err != nil {
				t.Fatalf("failed to unmarshal %s: %v", inputFile, err)
			}
			if err := yaml.Unmarshal(expectData, &expect); err != nil {
				t.Fatalf("failed to unmarshal %s: %v", expectFile, err)
			}

			if err := input.SetDefaults(); err != nil {
				t.Fatalf("failed to set defaults: %v", err)
			}

			if !reflect.DeepEqual(input, expect) {
				rawInputData, err := yaml.Marshal(input)
				if err != nil {
					t.Fatalf("failed to marshal: %v", err)
				}

				rawExpectData, err := yaml.Marshal(expect)
				if err != nil {
					t.Fatalf("failed to marshal: %v", err)
				}

				// Use diffmatchpatch to get a human-readable diff.
				dmp := diffmatchpatch.New()
				t.Errorf("unexpected result for %s:\n%s", entry.Name(), dmp.DiffPrettyText(dmp.DiffMain(string(rawExpectData), string(rawInputData), false)))
			}
		}
	}
}

func TestIntOrStringTransformer(t *testing.T) {
	type foo struct {
		Val *intstr.IntOrString
	}
	type testStruct struct {
		Src    foo
		Dst    foo
		Expect foo
	}

	tests := []testStruct{
		{
			Src:    foo{Val: &intstr.IntOrString{Type: intstr.String, StrVal: "1"}},
			Dst:    foo{Val: &intstr.IntOrString{Type: intstr.Int, IntVal: 10}},
			Expect: foo{Val: &intstr.IntOrString{Type: intstr.Int, IntVal: 10}},
		},
		{
			Src:    foo{Val: &intstr.IntOrString{Type: intstr.String, StrVal: "25%"}},
			Dst:    foo{Val: &intstr.IntOrString{Type: intstr.String, StrVal: "75%"}},
			Expect: foo{Val: &intstr.IntOrString{Type: intstr.String, StrVal: "75%"}},
		},
		{
			Src:    foo{Val: &intstr.IntOrString{Type: intstr.String, StrVal: "25%"}},
			Dst:    foo{},
			Expect: foo{Val: &intstr.IntOrString{Type: intstr.String, StrVal: "25%"}},
		},
		{
			Src:    foo{Val: &intstr.IntOrString{Type: intstr.Int, IntVal: 10}},
			Dst:    foo{},
			Expect: foo{Val: &intstr.IntOrString{Type: intstr.Int, IntVal: 10}},
		},
	}

	for i, tt := range tests {
		if err := mergo.Merge(&tt.Dst, &tt.Src, mergo.WithTransformers(intOrStringTransformer{})); err != nil {
			t.Errorf("test [%d] failed: %v", i, err)
		}

		if !reflect.DeepEqual(tt.Dst, tt.Expect) {
			t.Errorf("test [%d] failed: expected '%v', got '%v'", i, tt.Expect, tt.Dst)
		}
	}
}

func TestClusterSetDefaultsPreservesHTTPAPIServerDisabled(t *testing.T) {
	input := GreptimeDBCluster{
		Spec: GreptimeDBClusterSpec{
			Frontend: &FrontendSpec{
				EnableHTTPAPIServer: ptr.To(false),
			},
		},
	}

	if err := input.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	if input.Spec.Frontend.EnableHTTPAPIServer == nil || *input.Spec.Frontend.EnableHTTPAPIServer {
		t.Fatalf("enableHttpApiServer should remain false, got %v", input.Spec.Frontend.EnableHTTPAPIServer)
	}
	if input.Spec.Frontend.IsEnableHTTPAPIServer() {
		t.Fatal("IsEnableHTTPAPIServer should return false when disabled")
	}
}

func TestStandaloneSetDefaultsPreservesHTTPAPIServerDisabled(t *testing.T) {
	input := GreptimeDBStandalone{
		Spec: GreptimeDBStandaloneSpec{
			EnableHTTPAPIServer: ptr.To(false),
		},
	}

	if err := input.SetDefaults(); err != nil {
		t.Fatal(err)
	}

	if input.Spec.EnableHTTPAPIServer == nil || *input.Spec.EnableHTTPAPIServer {
		t.Fatalf("enableHttpApiServer should remain false, got %v", input.Spec.EnableHTTPAPIServer)
	}
	if input.Spec.IsEnableHTTPAPIServer() {
		t.Fatal("IsEnableHTTPAPIServer should return false when disabled")
	}
}

func TestFrontendSpecIsEnableHTTPAPIServer(t *testing.T) {
	var nilSpec *FrontendSpec
	if !nilSpec.IsEnableHTTPAPIServer() {
		t.Fatal("nil FrontendSpec should default to enabled")
	}
	if !(&FrontendSpec{}).IsEnableHTTPAPIServer() {
		t.Fatal("unset EnableHTTPAPIServer should default to enabled")
	}
	if (&FrontendSpec{EnableHTTPAPIServer: ptr.To(true)}).IsEnableHTTPAPIServer() {
		// expected true
	} else {
		t.Fatal("explicit true should be enabled")
	}
	if (&FrontendSpec{EnableHTTPAPIServer: ptr.To(false)}).IsEnableHTTPAPIServer() {
		t.Fatal("explicit false should be disabled")
	}
}

func TestStandaloneSpecIsEnableHTTPAPIServer(t *testing.T) {
	var nilSpec *GreptimeDBStandaloneSpec
	if !nilSpec.IsEnableHTTPAPIServer() {
		t.Fatal("nil standalone spec should default to enabled")
	}
	if !(&GreptimeDBStandaloneSpec{}).IsEnableHTTPAPIServer() {
		t.Fatal("unset EnableHTTPAPIServer should default to enabled")
	}
	if !(&GreptimeDBStandaloneSpec{EnableHTTPAPIServer: ptr.To(true)}).IsEnableHTTPAPIServer() {
		t.Fatal("explicit true should be enabled")
	}
	if (&GreptimeDBStandaloneSpec{EnableHTTPAPIServer: ptr.To(false)}).IsEnableHTTPAPIServer() {
		t.Fatal("explicit false should be disabled")
	}
}

func TestDefaultMigrateRegionBeforeTermination(t *testing.T) {
	objectStorage := &ObjectStorageProviderSpec{
		S3: &S3Storage{Bucket: "bucket", Region: "region", Root: "/"},
	}

	t.Run("object storage enables migrate region by default", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				ObjectStorageProvider: objectStorage.DeepCopy(),
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		migrate := cluster.Spec.Datanode.MigrateRegionBeforeTermination
		if migrate == nil || !migrate.Enabled {
			t.Fatalf("migrateRegionBeforeTermination = %#v, want enabled by default", migrate)
		}
		if !cluster.Spec.Datanode.IsMigrateRegionEnabled() {
			t.Fatal("IsMigrateRegionEnabled() = false, want true")
		}
		if migrate.TempGroup == nil {
			t.Fatal("expected default Rotate temp group, got nil")
		}
		if migrate.Policy != "" {
			t.Fatalf("expected raw policy to stay empty, got %q", migrate.Policy)
		}
		if err := cluster.Validate(); err != nil {
			t.Fatalf("Validate() error = %v, want nil", err)
		}
	})

	t.Run("explicit nonzero rollingUpdate partition disables default enable", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				ObjectStorageProvider: objectStorage.DeepCopy(),
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
					RollingUpdate: &appsv1.RollingUpdateStatefulSetStrategy{
						Partition: ptr.To(int32(3)),
					},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		if cluster.Spec.Datanode.MigrateRegionBeforeTermination != nil {
			t.Fatalf("migrateRegionBeforeTermination = %#v, want nil with explicit nonzero partition", cluster.Spec.Datanode.MigrateRegionBeforeTermination)
		}
		if cluster.Spec.Datanode.RollingUpdate == nil || cluster.Spec.Datanode.RollingUpdate.Partition == nil || *cluster.Spec.Datanode.RollingUpdate.Partition != 3 {
			t.Fatalf("rollingUpdate partition = %#v, want 3 preserved", cluster.Spec.Datanode.RollingUpdate)
		}
	})

	t.Run("explicit disable is preserved", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				ObjectStorageProvider: objectStorage.DeepCopy(),
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
					MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{
						Enabled: false,
					},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		migrate := cluster.Spec.Datanode.MigrateRegionBeforeTermination
		if migrate == nil || migrate.Enabled {
			t.Fatalf("migrateRegionBeforeTermination = %#v, want explicit disabled preserved", migrate)
		}
		if migrate.TempGroup != nil {
			t.Fatalf("expected disabled migration to leave TempGroup nil, got %v", migrate.TempGroup)
		}
	})

	t.Run("no object storage leaves migration disabled", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		if cluster.Spec.Datanode.MigrateRegionBeforeTermination != nil {
			t.Fatalf("migrateRegionBeforeTermination = %#v, want nil without object storage", cluster.Spec.Datanode.MigrateRegionBeforeTermination)
		}
		if cluster.Spec.Datanode.IsMigrateRegionEnabled() {
			t.Fatal("IsMigrateRegionEnabled() = true, want false without object storage")
		}
		if err := cluster.Validate(); err != nil {
			t.Fatalf("Validate() error = %v, want nil", err)
		}
	})

	t.Run("datanode groups are not defaulted", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				ObjectStorageProvider: objectStorage.DeepCopy(),
				DatanodeGroups: []*DatanodeSpec{
					{
						Name:          "group0",
						ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
					},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		if cluster.Spec.DatanodeGroups[0].MigrateRegionBeforeTermination != nil {
			t.Fatalf("datanode group migration = %#v, want nil (not supported for datanodeGroups)", cluster.Spec.DatanodeGroups[0].MigrateRegionBeforeTermination)
		}
	})
}

func TestDefaultMigrateRegionTempGroup(t *testing.T) {
	t.Run("rotate defaults an empty temp group", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
					MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{
						Enabled: true,
						Policy:  MigrateRegionPolicyRotate,
					},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		if cluster.Spec.Datanode.MigrateRegionBeforeTermination.TempGroup == nil {
			t.Fatal("expected rotate policy to default TempGroup, got nil")
		}
	})

	t.Run("empty policy keeps the field empty, defaults rotate via getter and a temp group", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
					MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{
						Enabled: true,
					},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		// The raw policy field must stay empty so disabling rolling update later
		// does not trip the "policy requires enabled" validation.
		if cluster.Spec.Datanode.MigrateRegionBeforeTermination.Policy != "" {
			t.Fatalf("expected raw policy to stay empty, got %q", cluster.Spec.Datanode.MigrateRegionBeforeTermination.Policy)
		}
		if got := cluster.Spec.Datanode.GetMigrateRegionPolicy(); got != MigrateRegionPolicyRotate {
			t.Fatalf("expected getter to default to rotate, got %q", got)
		}
		if cluster.Spec.Datanode.MigrateRegionBeforeTermination.TempGroup == nil {
			t.Fatal("expected rotate policy to default TempGroup, got nil")
		}
	})

	t.Run("scatter does not default a temp group", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
					MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{
						Enabled: true,
						Policy:  MigrateRegionPolicyScatter,
					},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		if cluster.Spec.Datanode.MigrateRegionBeforeTermination.TempGroup != nil {
			t.Fatalf("expected scatter policy to leave TempGroup nil, got %v", cluster.Spec.Datanode.MigrateRegionBeforeTermination.TempGroup)
		}
	})

	t.Run("rotate but disabled does not default a temp group", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
					MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{
						Enabled: false,
						Policy:  MigrateRegionPolicyRotate,
					},
				},
			},
		}
		if err := cluster.SetDefaults(); err != nil {
			t.Fatalf("SetDefaults() error = %v", err)
		}
		if cluster.Spec.Datanode.MigrateRegionBeforeTermination.TempGroup != nil {
			t.Fatalf("expected disabled rotate to leave TempGroup nil, got %v", cluster.Spec.Datanode.MigrateRegionBeforeTermination.TempGroup)
		}
	})
}
