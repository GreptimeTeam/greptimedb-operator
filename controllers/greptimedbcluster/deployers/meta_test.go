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

package deployers

import (
	"context"
	"errors"
	"testing"

	clientv3 "go.etcd.io/etcd/client/v3"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
)

type fakeEtcdMaintenance struct {
	clientv3.Maintenance
	statusResp *clientv3.StatusResponse
	statusErr  error
	closed     bool
}

func (f *fakeEtcdMaintenance) Status(ctx context.Context, endpoint string) (*clientv3.StatusResponse, error) {
	return f.statusResp, f.statusErr
}

func (f *fakeEtcdMaintenance) Close() error {
	f.closed = true
	return nil
}

func newEtcdCheckCluster(enabled bool) *v1alpha1.GreptimeDBCluster {
	return &v1alpha1.GreptimeDBCluster{
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Meta: &v1alpha1.MetaSpec{
				BackendStorage: &v1alpha1.BackendStorage{
					EtcdStorage: &v1alpha1.EtcdStorage{
						Endpoints:              []string{"etcd.default:2379"},
						EnableCheckEtcdService: enabled,
					},
				},
			},
		},
	}
}

func TestCheckEtcdServiceClosesClientOnAllPaths(t *testing.T) {
	tests := []struct {
		name       string
		statusResp *clientv3.StatusResponse
		statusErr  error
		wantErr    bool
	}{
		{
			name:       "healthy status",
			statusResp: &clientv3.StatusResponse{},
			wantErr:    false,
		},
		{
			name:      "status RPC error",
			statusErr: errors.New("connection refused"),
			wantErr:   true,
		},
		{
			name: "status response with errors",
			statusResp: &clientv3.StatusResponse{
				Errors: []string{"etcdserver: no leader"},
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeEtcdMaintenance{
				statusResp: tc.statusResp,
				statusErr:  tc.statusErr,
			}
			d := &MetaDeployer{
				CommonDeployer: &CommonDeployer{},
				etcdMaintenanceBuilder: func([]string) (clientv3.Maintenance, error) {
					return fake, nil
				},
			}

			err := d.checkEtcdService(context.Background(), newEtcdCheckCluster(true))
			if tc.wantErr && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !fake.closed {
				t.Errorf("expected etcd client to be closed")
			}
		})
	}
}

func TestCheckEtcdServiceDisabledDoesNotDial(t *testing.T) {
	called := false
	d := &MetaDeployer{
		CommonDeployer: &CommonDeployer{},
		etcdMaintenanceBuilder: func([]string) (clientv3.Maintenance, error) {
			called = true
			return &fakeEtcdMaintenance{}, nil
		},
	}

	if err := d.checkEtcdService(context.Background(), newEtcdCheckCluster(false)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if called {
		t.Errorf("expected etcdMaintenanceBuilder not to be called when check is disabled")
	}
}
