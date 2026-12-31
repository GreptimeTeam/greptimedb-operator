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
	"strings"
	"testing"

	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/constant"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/deployer"
)

const testCacheServerResourceName = "test-cache-server"

func newTestCacheServerCluster() *v1alpha1.GreptimeDBCluster {
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: "default",
			UID:       "test-uid",
		},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Base: &v1alpha1.PodTemplateSpec{
				MainContainer: &v1alpha1.MainContainerSpec{
					Image: "greptime/greptimedb-enterprise:latest",
				},
			},
			Meta: &v1alpha1.MetaSpec{
				RPCPort: 3002,
			},
			CacheServer: &v1alpha1.CacheServerSpec{
				ComponentSpec: v1alpha1.ComponentSpec{
					Replicas: ptr.To(int32(2)),
				},
				AvailabilityZone: "az-a",
				Weight:           ptr.To(int32(2)),
			},
			PrometheusMonitor: &v1alpha1.PrometheusMonitorSpec{
				Enabled: true,
			},
			ObjectStorageProvider: &v1alpha1.ObjectStorageProviderSpec{
				S3: &v1alpha1.S3Storage{
					Bucket:   "bucket",
					Root:     "s3-root",
					Region:   "us-east-1",
					Endpoint: "http://s3.example.com",
				},
			},
		},
	}
	_ = cluster.SetDefaults()
	_ = cluster.MergeWithBaseTemplate()
	_ = cluster.MergeWithGlobalLogging()
	return cluster
}

func newTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := monitoringv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func TestCacheServerDisabledGeneratesNothing(t *testing.T) {
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default", UID: "test-uid"},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Base: &v1alpha1.PodTemplateSpec{
				MainContainer: &v1alpha1.MainContainerSpec{Image: "greptime/greptimedb-enterprise:latest"},
			},
		},
	}
	_ = cluster.SetDefaults()
	d := &CacheServerDeployer{CommonDeployer: &CommonDeployer{Scheme: newTestScheme(t)}}
	objects, err := d.Generate(cluster)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if len(objects) != 0 {
		t.Fatalf("disabled cacheServer must generate no objects, got %d", len(objects))
	}
}

func TestCacheServerGenerateObjects(t *testing.T) {
	cluster := newTestCacheServerCluster()
	scheme := newTestScheme(t)
	d := &CacheServerDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme}}

	objects, err := d.Generate(cluster)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if len(objects) != 4 {
		t.Fatalf("expected 4 objects (ConfigMap, Service, StatefulSet, PodMonitor), got %d", len(objects))
	}

	var (
		cm  *corev1.ConfigMap
		svc *corev1.Service
		sts *appsv1.StatefulSet
		pm  *monitoringv1.PodMonitor
	)
	for _, obj := range objects {
		switch o := obj.(type) {
		case *corev1.ConfigMap:
			cm = o
		case *corev1.Service:
			svc = o
		case *appsv1.StatefulSet:
			sts = o
		case *monitoringv1.PodMonitor:
			pm = o
		default:
			t.Fatalf("unexpected object type %T", obj)
		}
	}
	if cm == nil || svc == nil || sts == nil || pm == nil {
		t.Fatalf("missing object: cm=%v svc=%v sts=%v pm=%v", cm != nil, svc != nil, sts != nil, pm != nil)
	}

	resourceName := testCacheServerResourceName
	if cm.Name != resourceName || svc.Name != resourceName || sts.Name != resourceName || pm.Name != resourceName {
		t.Fatalf("unexpected resource names: %s %s %s %s", cm.Name, svc.Name, sts.Name, pm.Name)
	}

	cfg := cm.Data[constant.GreptimeDBConfigFileName]
	for _, want := range []string{
		`availability_zone = "az-a"`,
		`weight = 2`,
		`max_concurrent_fills = 4`,
		`read_idle_timeout = "30s"`,
		`[object_store]`,
		`type = "S3"`,
		`bucket = "bucket"`,
		`root = "s3-root"`,
		`[storage]`,
		`root = "/data/greptimedb"`,
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf("config missing %q:\n%s", want, cfg)
		}
	}
	for _, unwanted := range []string{`metasrv_addrs`, `[grpc]`, `bind_addr`, `[http]`, `addr =`} {
		if strings.Contains(cfg, unwanted) {
			t.Errorf("config should not contain %q because it is passed via container args:\n%s", unwanted, cfg)
		}
	}

	if svc.Spec.ClusterIP != corev1.ClusterIPNone {
		t.Errorf("service should be headless, got clusterIP %q", svc.Spec.ClusterIP)
	}
	if len(svc.Spec.Ports) != 2 || svc.Spec.Ports[0].Name != "rpc" || svc.Spec.Ports[1].Name != "http" {
		t.Errorf("unexpected service ports: %+v", svc.Spec.Ports)
	}

	if sts.Spec.Replicas == nil || *sts.Spec.Replicas != 2 {
		t.Errorf("replicas = %v, want 2", sts.Spec.Replicas)
	}
	if sts.Spec.ServiceName != resourceName || sts.Spec.PodManagementPolicy != appsv1.ParallelPodManagement {
		t.Errorf("unexpected sts serviceName/podManagementPolicy: %s / %s", sts.Spec.ServiceName, sts.Spec.PodManagementPolicy)
	}
	if sts.Spec.VolumeClaimTemplates == nil || len(sts.Spec.VolumeClaimTemplates) != 1 {
		t.Fatalf("expected one PVC claim template, got %+v", sts.Spec.VolumeClaimTemplates)
	}
	pvcTemplate := sts.Spec.VolumeClaimTemplates[0]
	if pvcTemplate.Name != v1alpha1.DefaultCacheServerFileStorageName {
		t.Errorf("PVC template name = %q", pvcTemplate.Name)
	}
	if got := pvcTemplate.Spec.Resources.Requests[corev1.ResourceStorage]; got.String() != v1alpha1.DefaultCacheServerFileStorageSize {
		t.Errorf("PVC storage size = %s, want %s", got.String(), v1alpha1.DefaultCacheServerFileStorageSize)
	}

	tpl := sts.Spec.Template
	if tpl.Annotations[deployer.ConfigHash] == "" {
		t.Error("expected config hash annotation")
	}
	if len(tpl.Spec.Containers) == 0 {
		t.Fatal("no main container")
	}
	main := tpl.Spec.Containers[constant.MainContainerIndex]
	if main.Name != "cache-server" {
		t.Errorf("main container name = %q", main.Name)
	}
	if main.Image != "greptime/greptimedb-enterprise:latest" {
		t.Errorf("main container image = %q", main.Image)
	}
	mainArgs := strings.Join(main.Args, " ")
	for _, want := range []string{
		"cache-server start",
		"--config-file /etc/greptimedb/config.toml",
		"--http-addr 0.0.0.0:4000",
		"--rpc-bind-addr 0.0.0.0:4001",
		"--rpc-server-addr $(POD_IP):4001",
		"--metasrv-addrs test-meta.default:3002",
	} {
		if !strings.Contains(mainArgs, want) {
			t.Errorf("main args %q missing %q", mainArgs, want)
		}
	}
	if len(main.Ports) != 2 || main.Ports[0].Name != "rpc" || main.Ports[0].ContainerPort != 4001 ||
		main.Ports[1].Name != "http" || main.Ports[1].ContainerPort != 4000 {
		t.Errorf("unexpected container ports: %+v", main.Ports)
	}
	if len(tpl.Spec.InitContainers) != 0 {
		t.Fatalf("expected no init containers, got %d", len(tpl.Spec.InitContainers))
	}
	// Ensure the storage and config volumes are mounted in the main container.
	mounts := map[string]string{}
	for _, m := range main.VolumeMounts {
		mounts[m.Name] = m.MountPath
	}
	if mounts[constant.ConfigVolumeName] != constant.GreptimeDBConfigDir {
		t.Errorf("config mount missing: %+v", mounts)
	}
	if mounts[v1alpha1.DefaultCacheServerFileStorageName] != v1alpha1.DefaultCacheServerFileStorageMountPath {
		t.Errorf("cache storage mount missing: %+v", mounts)
	}
	foundConfigMapVolume := false
	for _, v := range tpl.Spec.Volumes {
		if v.Name == constant.ConfigVolumeName && v.ConfigMap != nil && v.ConfigMap.Name == resourceName {
			foundConfigMapVolume = true
		}
	}
	if !foundConfigMapVolume {
		t.Errorf("config volume should mount ConfigMap %s directly, got %+v", resourceName, tpl.Spec.Volumes)
	}
}

func TestCacheServerUseEmptyDirSkipsPVC(t *testing.T) {
	cluster := newTestCacheServerCluster()
	cluster.Spec.PrometheusMonitor = nil
	cluster.Spec.CacheServer.Storage = &v1alpha1.CacheServerStorageSpec{
		FileStorage: &v1alpha1.FileStorage{
			Name:        "cache-data",
			UseEmptyDir: ptr.To(true),
			StorageSize: "20Gi",
			MountPath:   "/cache",
		},
	}
	d := &CacheServerDeployer{CommonDeployer: &CommonDeployer{Scheme: newTestScheme(t)}}
	objects, err := d.Generate(cluster)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	var sts *appsv1.StatefulSet
	for _, obj := range objects {
		if s, ok := obj.(*appsv1.StatefulSet); ok {
			sts = s
		}
	}
	if sts == nil {
		t.Fatal("no statefulset generated")
	}
	if len(sts.Spec.VolumeClaimTemplates) != 0 {
		t.Fatalf("useEmptyDir should not create PVC templates, got %+v", sts.Spec.VolumeClaimTemplates)
	}
	main := sts.Spec.Template.Spec.Containers[constant.MainContainerIndex]
	foundMount := false
	for _, m := range main.VolumeMounts {
		if m.Name == "cache-data" && m.MountPath == "/cache" {
			foundMount = true
		}
	}
	if !foundMount {
		t.Errorf("cache-data mount not found: %+v", main.VolumeMounts)
	}
	foundEmptyDir := false
	for _, v := range sts.Spec.Template.Spec.Volumes {
		if v.Name == "cache-data" && v.EmptyDir != nil && v.EmptyDir.SizeLimit != nil && v.EmptyDir.SizeLimit.String() == "20Gi" {
			foundEmptyDir = true
		}
	}
	if !foundEmptyDir {
		t.Errorf("cache-data emptyDir volume not found: %+v", sts.Spec.Template.Spec.Volumes)
	}
}

func TestCacheServerCleanUpRetainPolicy(t *testing.T) {
	newCluster := func(policy v1alpha1.StorageRetainPolicyType) *v1alpha1.GreptimeDBCluster {
		return &v1alpha1.GreptimeDBCluster{
			ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default"},
			Spec: v1alpha1.GreptimeDBClusterSpec{
				CacheServer: &v1alpha1.CacheServerSpec{
					Storage: &v1alpha1.CacheServerStorageSpec{
						FileStorage: &v1alpha1.FileStorage{
							Name:                v1alpha1.DefaultCacheServerFileStorageName,
							StorageSize:         v1alpha1.DefaultCacheServerFileStorageSize,
							MountPath:           v1alpha1.DefaultCacheServerFileStorageMountPath,
							StorageRetainPolicy: policy,
						},
					},
				},
			},
		}
	}

	makePVC := func(name string) *corev1.PersistentVolumeClaim {
		return &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "default",
				Labels: map[string]string{
					constant.GreptimeDBComponentName: testCacheServerResourceName,
					common.FileStorageTypeLabelKey:   string(common.FileStorageTypeCacheServer),
				},
			},
		}
	}

	t.Run("Retain", func(t *testing.T) {
		scheme := newTestScheme(t)
		pvc := makePVC("cache-server-test-cache-server-0")
		cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(pvc).Build()
		d := &CacheServerDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: cl}}
		if err := d.CleanUp(context.Background(), newCluster(v1alpha1.StorageRetainPolicyTypeRetain)); err != nil {
			t.Fatalf("CleanUp() error = %v", err)
		}
		got := new(corev1.PersistentVolumeClaim)
		if err := cl.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: pvc.Name}, got); err != nil {
			t.Fatalf("PVC should be retained: %v", err)
		}
	})

	t.Run("Delete", func(t *testing.T) {
		scheme := newTestScheme(t)
		pvc := makePVC("cache-server-test-cache-server-0")
		cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(pvc).Build()
		d := &CacheServerDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: cl}}
		if err := d.CleanUp(context.Background(), newCluster(v1alpha1.StorageRetainPolicyTypeDelete)); err != nil {
			t.Fatalf("CleanUp() error = %v", err)
		}
		got := new(corev1.PersistentVolumeClaim)
		err := cl.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: pvc.Name}, got)
		if !k8serrors.IsNotFound(err) {
			t.Fatalf("PVC should be deleted, got error: %v", err)
		}
	})
}

func cacheServerOwnerRef(cluster *v1alpha1.GreptimeDBCluster) metav1.OwnerReference {
	return metav1.OwnerReference{
		APIVersion: "greptime.io/v1alpha1",
		Kind:       "GreptimeDBCluster",
		Name:       cluster.Name,
		UID:        cluster.UID,
		Controller: ptr.To(true),
	}
}

func TestCacheServerDisableRemovesResources(t *testing.T) {
	scheme := newTestScheme(t)
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default", UID: "test-uid"},
		Spec:       v1alpha1.GreptimeDBClusterSpec{},
	}
	resourceName := testCacheServerResourceName
	ownerRefs := []metav1.OwnerReference{cacheServerOwnerRef(cluster)}
	existing := []client.Object{
		&appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: resourceName, Namespace: "default", UID: "sts-uid", OwnerReferences: ownerRefs}},
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: resourceName, Namespace: "default", UID: "svc-uid", OwnerReferences: ownerRefs}},
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: resourceName, Namespace: "default", UID: "cm-uid", OwnerReferences: ownerRefs}},
		&monitoringv1.PodMonitor{ObjectMeta: metav1.ObjectMeta{Name: resourceName, Namespace: "default", UID: "pm-uid", OwnerReferences: ownerRefs}},
	}
	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing...).Build()
	d := &CacheServerDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: cl}}
	if err := d.Sync(context.Background(), cluster, d); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	for _, obj := range existing {
		err := cl.Get(context.Background(), client.ObjectKeyFromObject(obj), obj)
		if !k8serrors.IsNotFound(err) {
			t.Fatalf("%T %s should be deleted, got error: %v", obj, obj.GetName(), err)
		}
	}
}

func TestCacheServerDisablePreservesUnownedAndForeignResources(t *testing.T) {
	scheme := newTestScheme(t)
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default", UID: "test-uid"},
		Spec:       v1alpha1.GreptimeDBClusterSpec{},
	}
	resourceName := testCacheServerResourceName
	foreignOwner := metav1.OwnerReference{
		APIVersion: "apps/v1",
		Kind:       "Deployment",
		Name:       "other-owner",
		UID:        "other-uid",
		Controller: ptr.To(true),
	}
	ownedSts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{
		Name: resourceName, Namespace: "default", UID: "sts-uid",
		OwnerReferences: []metav1.OwnerReference{cacheServerOwnerRef(cluster)},
	}}
	foreignSvc := &corev1.Service{ObjectMeta: metav1.ObjectMeta{
		Name: resourceName, Namespace: "default", UID: "svc-uid",
		OwnerReferences: []metav1.OwnerReference{foreignOwner},
	}}
	unownedCM := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{
		Name: resourceName, Namespace: "default", UID: "cm-uid",
	}}
	foreignPM := &monitoringv1.PodMonitor{ObjectMeta: metav1.ObjectMeta{
		Name: resourceName, Namespace: "default", UID: "pm-uid",
		OwnerReferences: []metav1.OwnerReference{foreignOwner},
	}}
	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ownedSts, foreignSvc, unownedCM, foreignPM).Build()
	d := &CacheServerDeployer{CommonDeployer: &CommonDeployer{Scheme: scheme, Client: cl}}
	if err := d.Sync(context.Background(), cluster, d); err != nil {
		t.Fatalf("Sync() error = %v", err)
	}

	if err := cl.Get(context.Background(), client.ObjectKeyFromObject(ownedSts), new(appsv1.StatefulSet)); !k8serrors.IsNotFound(err) {
		t.Fatalf("owned StatefulSet should be deleted, got error: %v", err)
	}
	for _, obj := range []client.Object{foreignSvc, unownedCM, foreignPM} {
		got := obj.DeepCopyObject().(client.Object)
		if err := cl.Get(context.Background(), client.ObjectKeyFromObject(obj), got); err != nil {
			t.Fatalf("unrelated %T %s should be preserved, got error: %v", obj, obj.GetName(), err)
		}
	}
}

func TestCacheServerDisableMonitoringRemovesOwnedPodMonitor(t *testing.T) {
	scheme := newTestScheme(t)
	cluster := newTestCacheServerCluster()
	cluster.Spec.PrometheusMonitor.Enabled = false

	resourceName := testCacheServerResourceName
	pm := &monitoringv1.PodMonitor{ObjectMeta: metav1.ObjectMeta{
		Name: resourceName, Namespace: "default", UID: "pm-uid",
		OwnerReferences: []metav1.OwnerReference{cacheServerOwnerRef(cluster)},
	}}
	cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(pm).WithStatusSubresource(&v1alpha1.GreptimeDBCluster{}).Build()
	d := &CacheServerDeployer{CommonDeployer: &CommonDeployer{
		Scheme:          scheme,
		Client:          cl,
		DefaultDeployer: deployer.DefaultDeployer{Client: cl},
	}}
	err := d.Sync(context.Background(), cluster, d)
	if err != nil && !errors.Is(err, deployer.ErrSyncNotReady) {
		t.Fatalf("Sync() error = %v", err)
	}
	if err := cl.Get(context.Background(), client.ObjectKeyFromObject(pm), new(monitoringv1.PodMonitor)); !k8serrors.IsNotFound(err) {
		t.Fatalf("owned PodMonitor should be deleted when monitoring is disabled, got error: %v", err)
	}
}
