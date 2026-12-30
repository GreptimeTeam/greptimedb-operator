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

package deployers

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/avast/retry-go"
	"github.com/go-sql-driver/mysql"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/greptimedbcluster/deployers/config"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/deployer"
)

type MonitoringDeployer struct {
	*CommonDeployer
	httpClient *http.Client
}

func (d *MonitoringDeployer) client() *http.Client {
	if d.httpClient != nil {
		return d.httpClient
	}
	return &http.Client{
		Timeout: 5 * time.Second,
	}
}

type pipeline struct {
	name string
	data string
}

var _ deployer.Deployer = &MonitoringDeployer{}

func NewMonitoringDeployer(mgr ctrl.Manager) *MonitoringDeployer {
	return &MonitoringDeployer{
		CommonDeployer: NewFromManager(mgr),
	}
}

func (d *MonitoringDeployer) NewBuilder(crdObject client.Object) deployer.Builder {
	return &monitoringBuilder{CommonBuilder: d.NewCommonBuilder(crdObject, v1alpha1.StandaloneRoleKind)}
}

func (d *MonitoringDeployer) Generate(crdObject client.Object) ([]client.Object, error) {
	objects, err := d.NewBuilder(crdObject).
		BuildGreptimeDBStandalone().
		SetControllerAndAnnotation().
		Generate()

	if err != nil {
		return nil, err
	}

	return objects, nil
}

func (d *MonitoringDeployer) CheckAndUpdateStatus(ctx context.Context, crdObject client.Object) (bool, error) {
	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return false, err
	}

	if !cluster.GetMonitoring().IsEnabled() || cluster.GetMonitoring().GetStandalone() == nil {
		return true, nil
	}

	var (
		standalone = new(v1alpha1.GreptimeDBStandalone)

		objectKey = client.ObjectKey{
			Namespace: cluster.Namespace,
			Name:      common.MonitoringServiceName(cluster.Name),
		}
	)

	err = d.Get(ctx, objectKey, standalone)
	if errors.IsNotFound(err) {
		return false, nil
	}

	if cluster.GetMonitoring().IsEnabled() && standalone.Status.StandalonePhase == v1alpha1.PhaseRunning {
		pipelines, err := d.pipelines(cluster)
		if err != nil {
			klog.Errorf("Failed to get pipelines for standalone, err: '%v'", err)
			return false, err
		}

		for _, p := range pipelines {
			pipeline, err := d.getPipeline(ctx, cluster, p.name)
			if err != nil {
				klog.Errorf("Failed to get pipeline for standalone, err: '%v'", err)
				return false, err
			}

			if pipeline == "" {
				klog.Infof("Create pipeline '%s' for standalone monitoring", p.name)
				if err := d.createPipeline(cluster, p.data, p.name); err != nil {
					klog.Errorf("Failed to create pipeline '%s' for standalone, err: '%v'", p.name, err)
					return false, err
				}
			}

			cluster.Status.Monitoring.InternalDNSName = fmt.Sprintf("%s.%s.svc.cluster.local", common.ResourceName(common.MonitoringServiceName(cluster.Name), v1alpha1.StandaloneRoleKind), cluster.Namespace)
			if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
				klog.Errorf("Failed to update status: %s", err)
			}
		}

		return true, nil
	}

	return false, nil
}

func (d *MonitoringDeployer) createPipeline(cluster *v1alpha1.GreptimeDBCluster, pipeline string, pipelineName string) error {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)

	fw, err := w.CreateFormFile("file", "pipeline.yaml")
	if err != nil {
		return err
	}

	_, err = io.Copy(fw, strings.NewReader(pipeline))
	if err != nil {
		return err
	}
	w.Close()

	payload := b.Bytes()
	standaloneName := common.ResourceName(common.MonitoringServiceName(cluster.Name), v1alpha1.StandaloneRoleKind)
	svc := fmt.Sprintf("%s.%s.svc.cluster.local:%d", standaloneName, cluster.Namespace, cluster.Spec.Monitoring.Standalone.HTTPPort)
	hc := d.client()

	operation := func() error {
		req, err := http.NewRequest("POST", fmt.Sprintf("http://%s/v1/events/pipelines/%s", svc, pipelineName), bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", w.FormDataContentType())

		resp, err := hc.Do(req)
		if err != nil {
			klog.Warningf("failed to create pipeline: %v", err)
			return err
		}
		defer resp.Body.Close()

		responseBody, err := io.ReadAll(resp.Body)
		if err != nil {
			return err
		}

		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("failed to create pipeline: '%s'", string(responseBody))
		}

		return nil
	}

	// The server may not be ready to accept the request, so we retry a few times.
	if err = retry.Do(
		operation,
		retry.Attempts(10),
		retry.Delay(500*time.Millisecond),
		retry.DelayType(retry.FixedDelay),
	); err != nil {
		return err
	}

	return nil
}

func (d *MonitoringDeployer) pipelines(cluster *v1alpha1.GreptimeDBCluster) ([]*pipeline, error) {
	logsPipeline, err := d.defaultLogsPipeline()
	if err != nil {
		return nil, err
	}

	// If the logs pipeline is specified in the CR, use that instead.
	if p := cluster.GetMonitoring().GetLogsCollection().GetPipeline().GetData(); p != "" {
		logsPipeline = p
	}

	pipelines := []*pipeline{
		{
			name: common.LogsPipelineName(cluster.Namespace, cluster.Name),
			data: logsPipeline,
		},
	}

	// Only create audit logs pipeline if audit logging is enabled.
	if IsAuditLogEnabled(cluster) {
		auditLogsPipeline, err := d.defaultAuditLogsPipeline()
		if err != nil {
			return nil, err
		}
		pipelines = append(pipelines, &pipeline{
			name: common.AuditLogsPipelineName(cluster.Namespace, cluster.Name),
			data: auditLogsPipeline,
		})
	}

	return pipelines, nil
}

// defaultLogsPipeline returns the default pipeline that will be used by the standalone greptimedb instance to collect greptimedb logs.
func (d *MonitoringDeployer) defaultLogsPipeline() (string, error) {
	data, err := fs.ReadFile(config.DefaultLogsPipeline, "logs-pipeline.yaml")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// defaultAuditLogsPipeline returns the default pipeline that will be used by the standalone greptimedb instance to collect greptimedb audit logs.
func (d *MonitoringDeployer) defaultAuditLogsPipeline() (string, error) {
	data, err := fs.ReadFile(config.DefaultAuditLogsPipeline, "audit-logs-pipeline.yaml")
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (d *MonitoringDeployer) getPipeline(ctx context.Context, cluster *v1alpha1.GreptimeDBCluster, pipelineName string) (string, error) {
	cfg := mysql.Config{
		Net:                  "tcp",
		Addr:                 fmt.Sprintf("%s.%s.svc.cluster.local:%d", common.ResourceName(common.MonitoringServiceName(cluster.Name), v1alpha1.StandaloneRoleKind), cluster.Namespace, cluster.Spec.Monitoring.Standalone.MySQLPort),
		DBName:               "greptime_private",
		AllowNativePasswords: true,
		Timeout:              5 * time.Second,
	}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return "", err
	}
	defer db.Close()

	// Check if the `greptime_private.pipelines` table exists.
	rows, err := db.QueryContext(ctx, "SELECT 1 FROM pipelines LIMIT 1")
	if err != nil {
		if strings.Contains(err.Error(), "TableNotFound") {
			return "", nil
		}
		return "", err
	}
	defer rows.Close()

	rows, err = db.QueryContext(ctx, "SELECT pipeline FROM pipelines WHERE name = ? LIMIT 1", pipelineName)
	if err != nil {
		return "", err
	}

	if rows.Next() {
		var pipeline string
		if err := rows.Scan(&pipeline); err != nil {
			return "", err
		}
		return pipeline, nil
	}
	defer rows.Close()

	return "", nil
}

var _ deployer.Builder = &monitoringBuilder{}

type monitoringBuilder struct {
	*CommonBuilder
}

func (b *monitoringBuilder) BuildGreptimeDBStandalone() deployer.Builder {
	if !b.Cluster.GetMonitoring().IsEnabled() || b.Cluster.GetMonitoring().GetStandalone() == nil {
		return b
	}

	if b.Err != nil {
		return b
	}

	standalone := &v1alpha1.GreptimeDBStandalone{
		TypeMeta: metav1.TypeMeta{
			Kind:       "GreptimeDBStandalone",
			APIVersion: "greptime.io/v1alpha1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      common.MonitoringServiceName(b.Cluster.Name),
			Namespace: b.Cluster.Namespace,
		},
		Spec: *b.Cluster.GetMonitoring().GetStandalone().DeepCopy(),
	}

	// The monitoring standalone follows the cluster's main container image when
	// its image has not been explicitly set.
	if standalone.Spec.Base == nil {
		standalone.Spec.Base = &v1alpha1.PodTemplateSpec{}
	}
	if standalone.Spec.Base.MainContainer == nil {
		standalone.Spec.Base.MainContainer = &v1alpha1.MainContainerSpec{}
	}
	if standalone.Spec.Base.MainContainer.Image == "" {
		image := b.Cluster.GetBaseMainContainer().GetImage()
		if image == "" {
			image = v1alpha1.DefaultGreptimeDBImage
		}
		standalone.Spec.Base.MainContainer.Image = image
	}

	b.Objects = append(b.Objects, standalone)

	return b
}

func (b *monitoringBuilder) Generate() ([]client.Object, error) {
	return b.Objects, b.Err
}
