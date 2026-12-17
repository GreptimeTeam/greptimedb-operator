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

package v1alpha1

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"k8s.io/utils/ptr"
	"sigs.k8s.io/yaml"
)

func TestClusterValidation(t *testing.T) {
	const (
		testDir       = "testdata/validation/greptimedbcluster"
		inputFileName = "input.yaml"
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

			var input GreptimeDBCluster

			if err := yaml.Unmarshal(inputData, &input); err != nil {
				t.Fatalf("failed to unmarshal %s: %v", inputFile, err)
			}

			if err := input.Validate(); err != nil && !expectError(input.GetName()) {
				t.Errorf("expected no error, but got %v", err)
			}
		}
	}
}

func TestStandaloneValidation(t *testing.T) {
	const (
		testDir       = "testdata/validation/greptimedbstandalone"
		inputFileName = "input.yaml"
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

			var input GreptimeDBStandalone

			if err := yaml.Unmarshal(inputData, &input); err != nil {
				t.Fatalf("failed to unmarshal %s: %v", inputFile, err)
			}

			if err := input.Validate(); err != nil && !expectError(input.GetName()) {
				t.Errorf("expected no error, but got %v", err)
			}
		}
	}
}

// If the resource name contains the word "error", we expect an error in the validation.
func expectError(name string) bool {
	return strings.Contains(name, "error")
}

func TestDatanodeMigrateRegionRequiresObjectStorage(t *testing.T) {
	newCluster := func(datanode *DatanodeSpec, objectStorage *ObjectStorageProviderSpec) *GreptimeDBCluster {
		return &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode:              datanode,
				ObjectStorageProvider: objectStorage,
			},
		}
	}
	objectStorage := &ObjectStorageProviderSpec{
		S3: &S3Storage{Bucket: "bucket", Region: "region", Root: "/"},
	}

	t.Run("single datanode without object storage", func(t *testing.T) {
		cluster := newCluster(&DatanodeSpec{
			ComponentSpec:                  ComponentSpec{Replicas: ptr.To(int32(3))},
			MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{Enabled: true},
		}, nil)
		if err := cluster.Validate(); err == nil {
			t.Fatal("expected validation error, got nil")
		}
	})

	t.Run("single datanode with object storage", func(t *testing.T) {
		cluster := newCluster(&DatanodeSpec{
			ComponentSpec:                  ComponentSpec{Replicas: ptr.To(int32(3))},
			MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{Enabled: true},
		}, objectStorage)
		if err := cluster.Validate(); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("datanode group rolling update is rejected even with object storage", func(t *testing.T) {
		cluster := newCluster(nil, objectStorage)
		cluster.Spec.DatanodeGroups = []*DatanodeSpec{
			{
				Name:                           "read",
				ComponentSpec:                  ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{Enabled: true},
			},
		}
		if err := cluster.Validate(); err == nil {
			t.Fatal("expected validation error, got nil")
		} else if !strings.Contains(err.Error(), "not supported for datanodeGroups") {
			t.Fatalf("expected 'not supported for datanodeGroups' error, got %v", err)
		}
	})

	t.Run("rolling update disabled without object storage is allowed", func(t *testing.T) {
		cluster := newCluster(&DatanodeSpec{
			ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
		}, nil)
		if err := cluster.Validate(); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}

func TestDatanodeMigrateRegionPolicyRotate(t *testing.T) {
	objectStorage := &ObjectStorageProviderSpec{
		S3: &S3Storage{Bucket: "bucket", Region: "region", Root: "/"},
	}

	base := func() *GreptimeDBCluster {
		return &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				ObjectStorageProvider: objectStorage,
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(3))},
					MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{
						Enabled:   true,
						Policy:    MigrateRegionPolicyRotate,
						TempGroup: &TempDatanodeGroupSpec{},
					},
				},
			},
		}
	}

	t.Run("rotate with temp group and object storage", func(t *testing.T) {
		if err := base().Validate(); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("rotate without temp group is allowed (defaulted later)", func(t *testing.T) {
		cluster := base()
		cluster.Spec.Datanode.MigrateRegionBeforeTermination.TempGroup = nil
		if err := cluster.Validate(); err != nil {
			t.Fatalf("expected no error (temp group is defaulted), got %v", err)
		}
	})

	t.Run("rotate without enabling rolling update", func(t *testing.T) {
		cluster := base()
		cluster.Spec.Datanode.MigrateRegionBeforeTermination.Enabled = false
		if err := cluster.Validate(); err == nil {
			t.Fatal("expected validation error, got nil")
		}
	})

	t.Run("scatter without enabling rolling update", func(t *testing.T) {
		cluster := base()
		cluster.Spec.Datanode.MigrateRegionBeforeTermination.Enabled = false
		cluster.Spec.Datanode.MigrateRegionBeforeTermination.Policy = MigrateRegionPolicyScatter
		if err := cluster.Validate(); err == nil {
			t.Fatal("expected validation error, got nil")
		}
	})
}

func TestDatanodeMigrateRegionDisableAfterDefault(t *testing.T) {
	cluster := &GreptimeDBCluster{
		Spec: GreptimeDBClusterSpec{
			ObjectStorageProvider: &ObjectStorageProviderSpec{
				S3: &S3Storage{Bucket: "bucket", Region: "region", Root: "/"},
			},
			Datanode: &DatanodeSpec{
				ComponentSpec:                  ComponentSpec{Replicas: ptr.To(int32(3))},
				MigrateRegionBeforeTermination: &MigrateRegionBeforeTerminationSpec{Enabled: true},
			},
		},
	}

	// The operator defaults the spec and writes it back to the CR.
	if err := cluster.SetDefaults(); err != nil {
		t.Fatalf("SetDefaults() error = %v", err)
	}

	// Round-trip through the API representation like the API server does.
	data, err := yaml.Marshal(cluster)
	if err != nil {
		t.Fatalf("marshal error = %v", err)
	}
	roundTripped := &GreptimeDBCluster{}
	if err := yaml.Unmarshal(data, roundTripped); err != nil {
		t.Fatalf("unmarshal error = %v", err)
	}

	// A user patches only enabled to false, leaving the defaulted spec intact.
	roundTripped.Spec.Datanode.MigrateRegionBeforeTermination.Enabled = false
	if err := roundTripped.Validate(); err != nil {
		t.Fatalf("Validate() after disabling rolling update = %v, want nil", err)
	}
}

func TestSingleDatanodeNameRejected(t *testing.T) {
	t.Run("single datanode with name is rejected", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode: &DatanodeSpec{
					Name:          "temp",
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(1))},
				},
			},
		}
		if err := cluster.Validate(); err == nil {
			t.Fatal("expected validation error, got nil")
		} else if !strings.Contains(err.Error(), "not supported for the single datanode") {
			t.Fatalf("expected 'not supported for the single datanode' error, got %v", err)
		}
	})

	t.Run("single datanode without name is allowed", func(t *testing.T) {
		cluster := &GreptimeDBCluster{
			Spec: GreptimeDBClusterSpec{
				Datanode: &DatanodeSpec{
					ComponentSpec: ComponentSpec{Replicas: ptr.To(int32(1))},
				},
			},
		}
		if err := cluster.Validate(); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}
