package deployers

import (
	"io"
	"net/http"
	"path"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/deployer"
)

func newTestMonitoringBuilder(mainImage, monitoringImage string) *monitoringBuilder {
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: "default",
		},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Base: &v1alpha1.PodTemplateSpec{
				MainContainer: &v1alpha1.MainContainerSpec{Image: mainImage},
			},
			Monitoring: &v1alpha1.MonitoringSpec{
				Enabled: true,
				Standalone: &v1alpha1.GreptimeDBStandaloneSpec{
					Base: &v1alpha1.PodTemplateSpec{
						MainContainer: &v1alpha1.MainContainerSpec{Image: monitoringImage},
					},
				},
			},
		},
	}

	return &monitoringBuilder{
		CommonBuilder: &CommonBuilder{
			Cluster:        cluster,
			DefaultBuilder: &deployer.DefaultBuilder{},
		},
	}
}

func TestMonitoringBuilderStandaloneImage(t *testing.T) {
	t.Run("empty image follows the main image", func(t *testing.T) {
		b := newTestMonitoringBuilder("greptime/greptimedb:v2", "")
		b.BuildGreptimeDBStandalone()

		objs, err := b.Generate()
		if err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		if len(objs) != 1 {
			t.Fatalf("expected 1 object, got %d", len(objs))
		}

		standalone := objs[0].(*v1alpha1.GreptimeDBStandalone)
		if standalone.Spec.Base == nil || standalone.Spec.Base.MainContainer == nil {
			t.Fatalf("expected standalone base main container")
		}
		if got := standalone.Spec.Base.MainContainer.Image; got != "greptime/greptimedb:v2" {
			t.Fatalf("standalone image = %q, want %q", got, "greptime/greptimedb:v2")
		}
	})

	t.Run("explicit image is preserved", func(t *testing.T) {
		b := newTestMonitoringBuilder("greptime/greptimedb:v2", "greptime/monitoring:v1")
		b.BuildGreptimeDBStandalone()

		objs, err := b.Generate()
		if err != nil {
			t.Fatalf("Generate() error = %v", err)
		}

		standalone := objs[0].(*v1alpha1.GreptimeDBStandalone)
		if got := standalone.Spec.Base.MainContainer.Image; got != "greptime/monitoring:v1" {
			t.Fatalf("standalone image = %q, want %q", got, "greptime/monitoring:v1")
		}
	})
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// createTestPipelines creates all the pipelines of the cluster and returns the uploaded content by pipeline name.
func createTestPipelines(t *testing.T, cluster *v1alpha1.GreptimeDBCluster) map[string]string {
	t.Helper()

	uploaded := make(map[string]string)
	d := &MonitoringDeployer{
		httpClient: &http.Client{
			Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
				file, _, err := req.FormFile("file")
				if err != nil {
					return nil, err
				}
				defer file.Close()

				data, err := io.ReadAll(file)
				if err != nil {
					return nil, err
				}
				uploaded[path.Base(req.URL.Path)] = string(data)

				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
			}),
		},
	}
	pipelines, err := d.pipelines(cluster)
	if err != nil {
		t.Fatalf("pipelines() error = %v", err)
	}
	for _, p := range pipelines {
		if err := d.createPipeline(cluster, p.data, p.name); err != nil {
			t.Fatalf("createPipeline(%q) error = %v", p.name, err)
		}
	}

	return uploaded
}

func TestMonitoringPipelines(t *testing.T) {
	const customPipeline = "transform:\n  - field: custom\n    type: string\n"

	d := &MonitoringDeployer{}
	defaultLogs, err := d.defaultLogsPipeline()
	if err != nil {
		t.Fatalf("defaultLogsPipeline() error = %v", err)
	}
	defaultAuditLogs, err := d.defaultAuditLogsPipeline()
	if err != nil {
		t.Fatalf("defaultAuditLogsPipeline() error = %v", err)
	}

	tests := []struct {
		name           string
		logsCollection *v1alpha1.LogsCollectionSpec
		auditLog       bool
		wantLogs       string
		wantAuditLogs  string
	}{
		{
			name:     "default logs pipeline",
			wantLogs: defaultLogs,
		},
		{
			name:           "empty custom pipeline falls back to the default",
			logsCollection: &v1alpha1.LogsCollectionSpec{Pipeline: &v1alpha1.LogPipeline{}},
			auditLog:       true,
			wantLogs:       defaultLogs,
			wantAuditLogs:  defaultAuditLogs,
		},
		{
			name:           "custom logs pipeline",
			logsCollection: &v1alpha1.LogsCollectionSpec{Pipeline: &v1alpha1.LogPipeline{Data: customPipeline}},
			wantLogs:       customPipeline,
		},
		{
			name:           "custom logs pipeline does not replace the audit logs pipeline",
			logsCollection: &v1alpha1.LogsCollectionSpec{Pipeline: &v1alpha1.LogPipeline{Data: customPipeline}},
			auditLog:       true,
			wantLogs:       customPipeline,
			wantAuditLogs:  defaultAuditLogs,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cluster := newTestMonitoringBuilder("", "").Cluster
			cluster.Spec.Monitoring.LogsCollection = tt.logsCollection
			cluster.Spec.Frontend = &v1alpha1.FrontendSpec{AuditLog: &v1alpha1.AuditLogSpec{Enabled: tt.auditLog}}

			want := map[string]string{common.LogsPipelineName(cluster.Namespace, cluster.Name): tt.wantLogs}
			if tt.auditLog {
				want[common.AuditLogsPipelineName(cluster.Namespace, cluster.Name)] = tt.wantAuditLogs
			}

			got := createTestPipelines(t, cluster)
			if len(got) != len(want) {
				t.Fatalf("created %d pipelines, want %d", len(got), len(want))
			}
			for name, data := range want {
				if got[name] != data {
					t.Errorf("pipeline %q = %q, want %q", name, got[name], data)
				}
			}
		})
	}
}

func TestCreatePipelineRetryPreservesBody(t *testing.T) {
	const wantPipeline = "transform:\n  - field: msg\n    type: string\n"

	tests := []struct {
		name     string
		pipeline string
	}{
		{
			name:     "non-empty pipeline",
			pipeline: wantPipeline,
		},
		{
			name:     "empty pipeline",
			pipeline: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var attempts int
			var received []string

			d := &MonitoringDeployer{
				httpClient: &http.Client{
					Transport: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
						attempts++
						file, _, err := req.FormFile("file")
						if err != nil {
							return &http.Response{
								StatusCode: http.StatusBadRequest,
								Body:       io.NopCloser(strings.NewReader(err.Error())),
								Request:    req,
							}, nil
						}
						defer file.Close()

						data, err := io.ReadAll(file)
						if err != nil {
							return nil, err
						}
						received = append(received, string(data))

						if attempts == 1 {
							return &http.Response{
								StatusCode: http.StatusServiceUnavailable,
								Body:       io.NopCloser(strings.NewReader("server not ready")),
								Request:    req,
							}, nil
						}

						return &http.Response{
							StatusCode: http.StatusOK,
							Body:       io.NopCloser(strings.NewReader("")),
							Request:    req,
						}, nil
					}),
				},
			}

			cluster := newTestMonitoringBuilder("", "").Cluster
			if err := d.createPipeline(cluster, tt.pipeline, "test-pipeline"); err != nil {
				t.Fatalf("createPipeline() error = %v", err)
			}

			if attempts != 2 {
				t.Fatalf("attempts = %d, want 2", attempts)
			}
			if len(received) != 2 {
				t.Fatalf("received %d bodies, want 2", len(received))
			}
			for i, got := range received {
				if got != tt.pipeline {
					t.Errorf("attempt %d body = %q, want %q", i+1, got, tt.pipeline)
				}
			}
		})
	}
}
