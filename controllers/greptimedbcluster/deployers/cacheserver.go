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
	"context"
	"fmt"
	"path"

	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/constant"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/dbconfig"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/deployer"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/util"
	k8sutil "github.com/GreptimeTeam/greptimedb-operator/pkg/util/k8s"
)

// CacheServerDeployer is the deployer for the enterprise cache server component.
type CacheServerDeployer struct {
	*CommonDeployer
}

var _ deployer.Deployer = &CacheServerDeployer{}

func NewCacheServerDeployer(mgr ctrl.Manager) *CacheServerDeployer {
	return &CacheServerDeployer{
		CommonDeployer: NewFromManager(mgr),
	}
}

func (d *CacheServerDeployer) NewBuilder(crdObject client.Object) deployer.Builder {
	return &cacheServerBuilder{
		CommonBuilder: d.NewCommonBuilder(crdObject, v1alpha1.CacheServerRoleKind),
	}
}

// Sync removes previously created cache server resources when spec.cacheServer
// is removed, so disabling the optional component actually tears it down. PVCs
// are intentionally left untouched because the retain policy is no longer in
// the spec; users can remove them explicitly.
func (d *CacheServerDeployer) Sync(ctx context.Context, crdObject client.Object, operator deployer.ComponentOperator) error {
	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return err
	}
	if cluster.GetCacheServer() != nil {
		return d.DefaultDeployer.Sync(ctx, crdObject, operator)
	}

	resourceName := common.ResourceName(cluster.Name, v1alpha1.CacheServerRoleKind)
	objects := []client.Object{
		&appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: cluster.Namespace, Name: resourceName}},
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: cluster.Namespace, Name: resourceName}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: cluster.Namespace, Name: resourceName}},
		&monitoringv1.PodMonitor{ObjectMeta: metav1.ObjectMeta{Namespace: cluster.Namespace, Name: resourceName}},
	}
	for _, obj := range objects {
		if err := d.Delete(ctx, obj); err != nil && !errors.IsNotFound(err) && !meta.IsNoMatchError(err) {
			return err
		}
	}
	if cluster.Status.CacheServer.Replicas != 0 || cluster.Status.CacheServer.ReadyReplicas != 0 {
		cluster.Status.CacheServer = v1alpha1.CacheServerStatus{}
		if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
			return err
		}
	}
	return nil
}

func (d *CacheServerDeployer) Generate(crdObject client.Object) ([]client.Object, error) {
	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return nil, err
	}

	// Cache server is optional and disabled by default. Do not create any
	// resources unless the user explicitly configured spec.cacheServer.
	if cluster.GetCacheServer() == nil {
		return nil, nil
	}

	objects, err := d.NewBuilder(crdObject).
		BuildConfigMap().
		BuildService().
		BuildStatefulSet().
		BuildPodMonitor().
		SetControllerAndAnnotation().
		Generate()

	if err != nil {
		return nil, err
	}

	return objects, nil
}

func (d *CacheServerDeployer) CleanUp(ctx context.Context, crdObject client.Object) error {
	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return err
	}

	spec := cluster.GetCacheServer()
	if spec == nil {
		return nil
	}

	fs := spec.GetFileStorage()
	if fs == nil || fs.IsUseEmptyDir() || fs.GetPolicy() != v1alpha1.StorageRetainPolicyTypeDelete {
		return nil
	}

	return d.deleteStorage(ctx, cluster.Namespace, common.ResourceName(cluster.Name, v1alpha1.CacheServerRoleKind), common.FileStorageTypeCacheServer)
}

func (d *CacheServerDeployer) deleteStorage(ctx context.Context, namespace, resourceName string, fsType common.FileStorageType) error {
	klog.Infof("Deleting cache server storage...")

	claims, err := common.GetPVCs(ctx, d.Client, namespace, resourceName, fsType)
	if err != nil {
		return err
	}

	for _, pvc := range claims {
		klog.Infof("Deleting cache server PVC: %s", pvc.Name)
		if err := d.Delete(ctx, &pvc); err != nil {
			return err
		}
	}

	return nil
}

func (d *CacheServerDeployer) CheckAndUpdateStatus(ctx context.Context, crdObject client.Object) (bool, error) {
	cluster, err := d.GetCluster(crdObject)
	if err != nil {
		return false, err
	}

	if cluster.GetCacheServer() == nil {
		return true, nil
	}

	var (
		sts = new(appsv1.StatefulSet)

		objectKey = client.ObjectKey{
			Namespace: cluster.Namespace,
			Name:      common.ResourceName(cluster.Name, v1alpha1.CacheServerRoleKind),
		}
	)

	err = d.Get(ctx, objectKey, sts)
	if errors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	cluster.Status.CacheServer.Replicas = 0
	if sts.Spec.Replicas != nil {
		cluster.Status.CacheServer.Replicas = *sts.Spec.Replicas
	}
	cluster.Status.CacheServer.ReadyReplicas = sts.Status.ReadyReplicas
	if err := UpdateStatus(ctx, cluster, d.Client); err != nil {
		klog.Errorf("Failed to update status: %s", err)
	}

	return k8sutil.IsStatefulSetReady(sts), nil
}

var _ deployer.Builder = &cacheServerBuilder{}

type cacheServerBuilder struct {
	*CommonBuilder
}

func (b *cacheServerBuilder) BuildService() deployer.Builder {
	if b.Err != nil {
		return b
	}

	if b.Cluster.GetCacheServer() == nil {
		return b
	}

	resourceName := common.ResourceName(b.Cluster.Name, b.RoleKind)
	svc := &corev1.Service{
		TypeMeta: metav1.TypeMeta{
			Kind:       "Service",
			APIVersion: "v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Namespace: b.Cluster.Namespace,
			Name:      resourceName,
			Labels: map[string]string{
				constant.GreptimeDBComponentName: resourceName,
			},
		},
		Spec: corev1.ServiceSpec{
			ClusterIP: corev1.ClusterIPNone,
			Selector: map[string]string{
				constant.GreptimeDBComponentName: resourceName,
			},
			Ports: b.servicePorts(),
		},
	}

	b.Objects = append(b.Objects, svc)

	return b
}

func (b *cacheServerBuilder) BuildConfigMap() deployer.Builder {
	if b.Err != nil {
		return b
	}

	if b.Cluster.GetCacheServer() == nil {
		return b
	}

	cm, err := b.GenerateConfigMap(b.Cluster.GetCacheServer())
	if err != nil {
		b.Err = err
		return b
	}

	b.Objects = append(b.Objects, cm)

	return b
}

func (b *cacheServerBuilder) BuildStatefulSet() deployer.Builder {
	if b.Err != nil {
		return b
	}

	spec := b.Cluster.GetCacheServer()
	if spec == nil {
		return b
	}

	resourceName := common.ResourceName(b.Cluster.Name, b.RoleKind)
	podTemplate := b.generatePodTemplateSpec(spec)
	if b.Err != nil {
		return b
	}

	sts := &appsv1.StatefulSet{
		TypeMeta: metav1.TypeMeta{
			Kind:       "StatefulSet",
			APIVersion: "apps/v1",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name:      resourceName,
			Namespace: b.Cluster.Namespace,
			Labels: map[string]string{
				constant.GreptimeDBComponentName: resourceName,
			},
		},
		Spec: appsv1.StatefulSetSpec{
			PodManagementPolicy: appsv1.ParallelPodManagement,
			ServiceName:         resourceName,
			Replicas:            spec.Replicas,
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					constant.GreptimeDBComponentName: resourceName,
				},
			},
			Template: podTemplate,
			UpdateStrategy: appsv1.StatefulSetUpdateStrategy{
				Type:          appsv1.RollingUpdateStatefulSetStrategyType,
				RollingUpdate: spec.RollingUpdate,
			},
			VolumeClaimTemplates: b.generatePVCs(spec),
		},
	}

	configData, err := dbconfig.FromCluster(b.Cluster, spec)
	if err != nil {
		b.Err = err
		return b
	}

	annotations, err := b.configAnnotations(configData)
	if err != nil {
		b.Err = err
		return b
	}

	sts.Spec.Template.Annotations = util.MergeStringMap(sts.Spec.Template.Annotations, annotations)

	b.Objects = append(b.Objects, sts)

	return b
}

func (b *cacheServerBuilder) BuildPodMonitor() deployer.Builder {
	if b.Err != nil {
		return b
	}

	if b.Cluster.GetCacheServer() == nil {
		return b
	}

	if b.Cluster.Spec.PrometheusMonitor == nil || !b.Cluster.Spec.PrometheusMonitor.Enabled {
		return b
	}

	pm, err := b.GeneratePodMonitor(b.Cluster.Namespace, common.ResourceName(b.Cluster.Name, b.RoleKind))
	if err != nil {
		b.Err = err
		return b
	}

	b.Objects = append(b.Objects, pm)

	return b
}

func (b *cacheServerBuilder) generateMainContainerArgs() []string {
	return []string{
		"cache-server", "start",
		"--config-file", path.Join(constant.GreptimeDBConfigDir, constant.GreptimeDBConfigFileName),
	}
}

func (b *cacheServerBuilder) rpcPort() int32 {
	spec := b.Cluster.GetCacheServer()
	if spec == nil || spec.RPCPort == 0 {
		return v1alpha1.DefaultCacheServerRPCPort
	}
	return spec.RPCPort
}

func (b *cacheServerBuilder) httpPort() int32 {
	spec := b.Cluster.GetCacheServer()
	if spec == nil || spec.HTTPPort == 0 {
		return v1alpha1.DefaultCacheServerHTTPPort
	}
	return spec.HTTPPort
}

func (b *cacheServerBuilder) generatePodTemplateSpec(spec *v1alpha1.CacheServerSpec) corev1.PodTemplateSpec {
	podTemplateSpec := b.GeneratePodTemplateSpec(spec.Template)

	if len(spec.Template.MainContainer.Args) == 0 {
		// Setup main container args.
		podTemplateSpec.Spec.Containers[constant.MainContainerIndex].Args = append(b.generateMainContainerArgs(), spec.Template.MainContainer.ExtraArgs...)
	}

	podTemplateSpec.Spec.Containers[constant.MainContainerIndex].Ports = b.containerPorts()
	podTemplateSpec.Spec.Containers[constant.MainContainerIndex].Env = append(podTemplateSpec.Spec.Containers[constant.MainContainerIndex].Env, b.env(v1alpha1.CacheServerRoleKind)...)

	b.mountConfigDir(podTemplateSpec)
	b.addStorageMount(podTemplateSpec, spec)
	b.addInitConfigDirVolume(podTemplateSpec)

	if logging := spec.GetLogging(); logging != nil && !logging.IsOnlyLogToStdout() {
		b.AddLogsVolume(podTemplateSpec, logging.GetLogsDir())
	}

	if b.Cluster.GetMonitoring().IsEnabled() && b.Cluster.GetMonitoring().GetVector() != nil {
		cm, err := b.GenerateVectorConfigMap()
		if err != nil {
			b.Err = err
			return *podTemplateSpec
		}
		b.Objects = append(b.Objects, cm)
		b.AddVectorConfigVolume(podTemplateSpec)
		b.AddVectorSidecar(podTemplateSpec, v1alpha1.CacheServerRoleKind)
	}

	podTemplateSpec.Spec.InitContainers = append(podTemplateSpec.Spec.InitContainers, *b.generateInitializer())
	podTemplateSpec.Labels = util.MergeStringMap(podTemplateSpec.Labels, map[string]string{
		constant.GreptimeDBComponentName: common.ResourceName(b.Cluster.Name, b.RoleKind),
	})

	return *podTemplateSpec
}

func (b *cacheServerBuilder) generatePVCs(spec *v1alpha1.CacheServerSpec) []corev1.PersistentVolumeClaim {
	var claims []corev1.PersistentVolumeClaim

	fs := spec.GetFileStorage()
	if fs != nil && !fs.IsUseEmptyDir() {
		claims = append(claims, *common.FileStorageToPVC(b.Cluster.Name, "", fs, common.FileStorageTypeCacheServer, v1alpha1.CacheServerRoleKind))
	}

	return claims
}

func (b *cacheServerBuilder) generateInitializer() *corev1.Container {
	return &corev1.Container{
		Name:  "initializer",
		Image: b.Cluster.Spec.Initializer.Image,
		Command: []string{
			"greptimedb-initializer",
		},
		Args: []string{
			"--config-path", path.Join(constant.GreptimeDBConfigDir, constant.GreptimeDBConfigFileName),
			"--init-config-path", path.Join(constant.GreptimeDBInitConfigDir, constant.GreptimeDBConfigFileName),
			"--rpc-port", fmt.Sprintf("%d", b.rpcPort()),
			"--component-kind", string(b.RoleKind),
		},
		VolumeMounts: []corev1.VolumeMount{
			{
				Name:      constant.ConfigVolumeName,
				MountPath: constant.GreptimeDBConfigDir,
			},
			{
				Name:      constant.InitConfigVolumeName,
				MountPath: constant.GreptimeDBInitConfigDir,
			},
		},
		Env: b.env(v1alpha1.CacheServerRoleKind),
	}
}

func (b *cacheServerBuilder) mountConfigDir(template *corev1.PodTemplateSpec) {
	// The empty-dir will be modified by initializer.
	template.Spec.Volumes = append(template.Spec.Volumes, corev1.Volume{
		Name: constant.ConfigVolumeName,
		VolumeSource: corev1.VolumeSource{
			EmptyDir: &corev1.EmptyDirVolumeSource{},
		},
	})

	template.Spec.Containers[constant.MainContainerIndex].VolumeMounts =
		append(template.Spec.Containers[constant.MainContainerIndex].VolumeMounts,
			corev1.VolumeMount{
				Name:      constant.ConfigVolumeName,
				MountPath: constant.GreptimeDBConfigDir,
			},
		)
}

func (b *cacheServerBuilder) addStorageMount(template *corev1.PodTemplateSpec, spec *v1alpha1.CacheServerSpec) {
	fs := spec.GetFileStorage()
	if fs == nil {
		return
	}

	name := fs.GetName()
	if name == "" {
		name = v1alpha1.DefaultCacheServerFileStorageName
	}
	mountPath := fs.GetMountPath()
	if mountPath == "" {
		mountPath = v1alpha1.DefaultCacheServerFileStorageMountPath
	}

	template.Spec.Containers[constant.MainContainerIndex].VolumeMounts =
		append(template.Spec.Containers[constant.MainContainerIndex].VolumeMounts,
			corev1.VolumeMount{
				Name:      name,
				MountPath: mountPath,
			},
		)

	if fs.IsUseEmptyDir() {
		size := fs.GetSize()
		if size == "" {
			size = v1alpha1.DefaultCacheServerFileStorageSize
		}
		storageSize := resource.MustParse(size)
		template.Spec.Volumes = append(template.Spec.Volumes, corev1.Volume{
			Name: name,
			VolumeSource: corev1.VolumeSource{
				EmptyDir: &corev1.EmptyDirVolumeSource{
					SizeLimit: &storageSize,
				},
			},
		})
	}
}

// The init-config volume is used for initializer.
func (b *cacheServerBuilder) addInitConfigDirVolume(template *corev1.PodTemplateSpec) {
	template.Spec.Volumes = append(template.Spec.Volumes, corev1.Volume{
		Name: constant.InitConfigVolumeName,
		VolumeSource: corev1.VolumeSource{
			// Mount the configmap as init-config.
			ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{
					Name: common.ResourceName(b.Cluster.Name, b.RoleKind),
				},
			},
		},
	})
}

func (b *cacheServerBuilder) servicePorts() []corev1.ServicePort {
	return []corev1.ServicePort{
		{
			Name:     "rpc",
			Protocol: corev1.ProtocolTCP,
			Port:     b.rpcPort(),
		},
		{
			Name:     "http",
			Protocol: corev1.ProtocolTCP,
			Port:     b.httpPort(),
		},
	}
}

func (b *cacheServerBuilder) containerPorts() []corev1.ContainerPort {
	return []corev1.ContainerPort{
		{
			Name:          "rpc",
			Protocol:      corev1.ProtocolTCP,
			ContainerPort: b.rpcPort(),
		},
		{
			Name:          "http",
			Protocol:      corev1.ProtocolTCP,
			ContainerPort: b.httpPort(),
		},
	}
}
