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
	"context"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/pelletier/go-toml"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Validate checks the GreptimeDBCluster and returns an error if it is invalid.
func (in *GreptimeDBCluster) Validate() error {
	if in == nil {
		return nil
	}

	if err := in.validateFrontend(); err != nil {
		return err
	}

	if err := in.validateFrontendGroups(); err != nil {
		return err
	}

	if err := in.validateMeta(); err != nil {
		return err
	}

	if in.GetDatanode() != nil && len(in.GetDatanodeGroups()) > 0 {
		return fmt.Errorf("datanode and datanodeGroups cannot be set at the same time")
	}

	if err := in.validateDatanode(); err != nil {
		return err
	}

	if err := in.validateDatanodeGroups(); err != nil {
		return err
	}

	if in.GetFlownode() != nil {
		if err := in.validateFlownode(); err != nil {
			return err
		}
	}

	if in.GetCacheServer() != nil {
		if err := in.validateCacheServer(); err != nil {
			return err
		}
	}

	if wal := in.GetWALProvider(); wal != nil {
		if err := validateWALProvider(wal); err != nil {
			return err
		}
	}

	if osp := in.GetObjectStorageProvider(); osp != nil {
		if err := validateObjectStorageProvider(osp); err != nil {
			return err
		}
	}

	return nil
}

// Check checks the GreptimeDBCluster with other resources and returns an error if it is invalid.
func (in *GreptimeDBCluster) Check(ctx context.Context, client client.Client) error {
	// Check if the TLS secret exists and contains the required keys.
	if secretName := in.GetFrontend().GetTLS().GetSecretName(); secretName != "" {
		if err := checkTLSSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	// Check if the PodMonitor CRD exists.
	if in.GetPrometheusMonitor().IsEnablePrometheusMonitor() {
		if err := checkPodMonitorExists(ctx, client); err != nil {
			return err
		}
	}

	if secretName := in.GetObjectStorageProvider().GetS3Storage().GetSecretName(); secretName != "" {
		if err := checkS3CredentialsSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	if secretName := in.GetObjectStorageProvider().GetOSSStorage().GetSecretName(); secretName != "" {
		if err := checkOSSCredentialsSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	if secretName := in.GetObjectStorageProvider().GetGCSStorage().GetSecretName(); secretName != "" {
		if err := checkGCSCredentialsSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	if secretName := in.GetObjectStorageProvider().GetAZBlobStorage().GetSecretName(); secretName != "" {
		if err := checkAZBlobCredentialsSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	if secretName := in.GetMeta().GetBackendStorage().GetMySQLStorage().GetCredentialsSecretName(); secretName != "" {
		if err := checkSecretData(ctx, client, in.GetNamespace(), secretName, []string{MetaDatabaseUsernameKey, MetaDatabasePasswordKey}); err != nil {
			return err
		}
	}

	if secretName := in.GetMeta().GetBackendStorage().GetPostgreSQLStorage().GetCredentialsSecretName(); secretName != "" {
		if err := checkSecretData(ctx, client, in.GetNamespace(), secretName, []string{MetaDatabaseUsernameKey, MetaDatabasePasswordKey}); err != nil {
			return err
		}
	}

	return nil
}

func (in *GreptimeDBCluster) validateFrontend() error {
	if err := validateTomlConfig(in.GetFrontend().GetConfig()); err != nil {
		return fmt.Errorf("invalid frontend toml config: '%v'", err)
	}

	if err := validateRemoteCache("frontend.remoteCache", in.GetFrontend().GetRemoteCache()); err != nil {
		return err
	}

	return nil
}

func (in *GreptimeDBCluster) validateFrontendGroups() error {
	for _, frontend := range in.GetFrontendGroups() {
		if len(frontend.GetName()) == 0 {
			return fmt.Errorf("the frontend name must be specified")
		}

		if err := validateTomlConfig(frontend.GetConfig()); err != nil {
			return fmt.Errorf("invalid frontend toml config: '%v'", err)
		}

		if err := validateRemoteCache(fmt.Sprintf("frontendGroups[%s].remoteCache", frontend.GetName()), frontend.GetRemoteCache()); err != nil {
			return err
		}
	}

	return nil
}

func (in *GreptimeDBCluster) validateDatanodeGroups() error {
	for _, datanode := range in.GetDatanodeGroups() {
		if len(datanode.GetName()) == 0 {
			return fmt.Errorf("the datanode group name must be specified")
		}

		if datanode.IsMigrateRegionEnabled() {
			return fmt.Errorf("datanode group %q: migrateRegionBeforeTermination.enabled is not supported for datanodeGroups yet", datanode.GetName())
		}

		if err := validateTomlConfig(datanode.GetConfig()); err != nil {
			return fmt.Errorf("invalid datanode toml config: '%v'", err)
		}

		if err := validateRemoteCache("datanodeGroups[].remoteCache", datanode.GetRemoteCache()); err != nil {
			return err
		}
	}

	return nil
}

func (in *GreptimeDBCluster) validateMeta() error {
	if err := validateTomlConfig(in.GetMeta().GetConfig()); err != nil {
		return fmt.Errorf("invalid meta toml config: '%v'", err)
	}

	if err := in.validateMetaBackendStorage(); err != nil {
		return err
	}

	return nil
}

func (in *GreptimeDBCluster) validateMetaBackendStorage() error {
	backendStorage := in.GetMeta().GetBackendStorage()
	if backendStorage == nil {
		return nil
	}

	// Only one of the backend storage can be set.
	if backendStorage.backendStorageCount() > 1 {
		return fmt.Errorf("only one of the backend storage can be set")
	}

	return nil
}

func (in *GreptimeDBCluster) validateDatanode() error {
	// The single datanode does not support a name: its resources are always
	// named <cluster>-datanode, and a non-empty name would collide with the
	// auto-generated temp group ("temp") used by the Rotate rolling update
	// policy, as well as with CleanUp which looks up the formal datanode's
	// claims without a name suffix.
	if name := in.GetDatanode().GetName(); name != "" {
		return fmt.Errorf("datanode name %q is not supported for the single datanode; use datanodeGroups for named datanode groups", name)
	}

	if fs := in.GetDatanode().GetFileStorage(); fs != nil {
		if fs.IsUseEmptyDir() && fs.GetStorageClassName() != nil {
			return fmt.Errorf("cannot set storageClassName when useEmptyDir is true")
		}
	}

	// Both scatter and rotate migrate leader regions and therefore require object
	// storage.
	if in.GetDatanode().IsMigrateRegionEnabled() && !in.hasObjectStorage() {
		return fmt.Errorf("datanode.migrateRegionBeforeTermination.enabled requires object storage (spec.objectStorage) to migrate regions")
	}

	if dn := in.GetDatanode(); dn != nil && dn.MigrateRegionBeforeTermination != nil && dn.MigrateRegionBeforeTermination.Policy != "" && !dn.MigrateRegionBeforeTermination.Enabled {
		return fmt.Errorf("datanode.migrateRegionBeforeTermination.policy %s requires migrateRegionBeforeTermination.enabled to be true", dn.MigrateRegionBeforeTermination.Policy)
	}

	if err := validateTomlConfig(in.GetDatanode().GetConfig()); err != nil {
		return fmt.Errorf("invalid datanode toml config: '%v'", err)
	}

	if err := validateRemoteCache("datanode.remoteCache", in.GetDatanode().GetRemoteCache()); err != nil {
		return err
	}
	return nil
}

func validateRemoteCache(field string, spec *RemoteCacheSpec) error {
	if spec == nil {
		return nil
	}

	if strings.TrimSpace(spec.AvailabilityZone) != spec.AvailabilityZone {
		return fmt.Errorf("%s.availabilityZone must not have leading or trailing whitespace", field)
	}

	refreshInterval := spec.RefreshInterval
	if refreshInterval == "" {
		refreshInterval = DefaultRemoteCacheRefreshInterval
	}
	maxStaleness := spec.MaxStaleness
	if maxStaleness == "" {
		maxStaleness = DefaultRemoteCacheMaxStaleness
	}
	connectTimeout := spec.ConnectTimeout
	if connectTimeout == "" {
		connectTimeout = DefaultRemoteCacheConnectTimeout
	}
	requestTimeout := spec.RequestTimeout
	if requestTimeout == "" {
		requestTimeout = DefaultRemoteCacheRequestTimeout
	}

	for _, item := range []struct {
		name  string
		value string
	}{
		{"refreshInterval", refreshInterval},
		{"maxStaleness", maxStaleness},
		{"connectTimeout", connectTimeout},
		{"requestTimeout", requestTimeout},
	} {
		if err := validatePositiveDuration(field+"."+item.name, item.value); err != nil {
			return err
		}
	}
	refreshDuration, _ := time.ParseDuration(refreshInterval)
	maxStalenessDuration, _ := time.ParseDuration(maxStaleness)
	if maxStalenessDuration <= refreshDuration {
		return fmt.Errorf("%s.maxStaleness must be greater than refreshInterval", field)
	}

	if spec.NeighborhoodSize != nil && *spec.NeighborhoodSize <= 0 {
		return fmt.Errorf("%s.neighborhoodSize must be greater than zero", field)
	}
	if spec.BatchSize != nil && (*spec.BatchSize < 1 || *spec.BatchSize > 64) {
		return fmt.Errorf("%s.batchSize must be between 1 and 64", field)
	}

	return nil
}

// hasObjectStorage reports whether the cluster is configured with an object
// storage provider (S3/OSS/GCS/AZBlob). Region migration requires object storage
// so the target datanode can access region data.
func (in *GreptimeDBCluster) hasObjectStorage() bool {
	osp := in.GetObjectStorageProvider()
	return osp != nil && osp.getSetObjectStorageCount() > 0
}

func (in *GreptimeDBCluster) validateFlownode() error {
	if err := validateTomlConfig(in.GetFlownode().GetConfig()); err != nil {
		return fmt.Errorf("invalid flownode toml config: '%v'", err)
	}
	return nil
}

func validatePositiveDuration(name, value string) error {
	if value == "" {
		return nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return fmt.Errorf("%s is not a valid duration: %v", name, err)
	}
	if d <= 0 {
		return fmt.Errorf("%s must be greater than zero", name)
	}
	return nil
}

func validatePositiveQuantity(name, value string) (resource.Quantity, error) {
	if value == "" {
		return resource.Quantity{}, fmt.Errorf("%s must not be empty", name)
	}
	q, err := resource.ParseQuantity(value)
	if err != nil {
		return resource.Quantity{}, fmt.Errorf("%s is not a valid quantity: %v", name, err)
	}
	if q.Sign() <= 0 {
		return resource.Quantity{}, fmt.Errorf("%s must be greater than zero", name)
	}
	return q, nil
}

var (
	cacheServerQuantityPattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?)(B|K|KB|KiB|M|MB|MiB|G|GB|GiB|T|TB|TiB|P|PB|PiB)?$`)
	cacheServerQuantityUnits   = map[string]*big.Int{
		"":    big.NewInt(1),
		"B":   big.NewInt(1),
		"K":   big.NewInt(1024),
		"KB":  big.NewInt(1024),
		"KiB": big.NewInt(1024),
		"M":   big.NewInt(1024 * 1024),
		"MB":  big.NewInt(1024 * 1024),
		"MiB": big.NewInt(1024 * 1024),
		"G":   big.NewInt(1024 * 1024 * 1024),
		"GB":  big.NewInt(1024 * 1024 * 1024),
		"GiB": big.NewInt(1024 * 1024 * 1024),
		"T":   big.NewInt(1024 * 1024 * 1024 * 1024),
		"TB":  big.NewInt(1024 * 1024 * 1024 * 1024),
		"TiB": big.NewInt(1024 * 1024 * 1024 * 1024),
		"P":   big.NewInt(1024 * 1024 * 1024 * 1024 * 1024),
		"PB":  big.NewInt(1024 * 1024 * 1024 * 1024 * 1024),
		"PiB": big.NewInt(1024 * 1024 * 1024 * 1024 * 1024),
	}
)

// validateCacheServerByteSize matches GreptimeDB ReadableSize parsing: all
// suffixes are binary units (K/KB/KiB = 1024, M/MB/MiB = 1024^2, ...), decimal
// values are truncated to whole bytes, and an omitted unit means bytes.
func validateCacheServerByteSize(name, value string) (*big.Int, error) {
	if value == "" {
		return nil, fmt.Errorf("%s must not be empty", name)
	}
	matches := cacheServerQuantityPattern.FindStringSubmatch(value)
	if matches == nil {
		return nil, fmt.Errorf("%s is not a valid quantity", name)
	}
	size, ok := new(big.Rat).SetString(matches[1])
	if !ok {
		return nil, fmt.Errorf("%s is not a valid quantity", name)
	}
	unit, ok := cacheServerQuantityUnits[matches[2]]
	if !ok {
		return nil, fmt.Errorf("%s uses an unsupported unit %q", name, matches[2])
	}
	size.Mul(size, new(big.Rat).SetInt(unit))
	bytes := new(big.Int).Quo(size.Num(), size.Denom())
	if bytes.Sign() <= 0 {
		return nil, fmt.Errorf("%s must be greater than zero", name)
	}
	return bytes, nil
}

func validateCacheServerTomlConfig(input string) error {
	if len(input) == 0 {
		return nil
	}
	data := make(map[string]interface{})
	if err := toml.Unmarshal([]byte(input), &data); err != nil {
		return err
	}
	if grpc, ok := data["grpc"].(map[string]interface{}); ok {
		if _, ok := grpc["tls"]; ok {
			return fmt.Errorf("grpc.tls is not supported by cache server")
		}
	}
	return nil
}

func (in *GreptimeDBCluster) validateCacheServer() error {
	spec := in.GetCacheServer()
	if spec == nil {
		return nil
	}

	// Cache server is an enterprise remote cache for object storage reads. It
	// only makes sense (and is only supported) when object storage is enabled.
	if !in.hasObjectStorage() {
		return fmt.Errorf("cacheServer requires object storage (spec.objectStorage) to be configured")
	}

	if err := validateCacheServerTomlConfig(spec.GetConfig()); err != nil {
		return fmt.Errorf("invalid cacheServer toml config: '%v'", err)
	}

	if strings.TrimSpace(spec.AvailabilityZone) != spec.AvailabilityZone {
		return fmt.Errorf("cacheServer.availabilityZone must not have leading or trailing whitespace")
	}

	if spec.Weight != nil && *spec.Weight <= 0 {
		return fmt.Errorf("cacheServer.weight must be greater than zero")
	}

	if err := validatePositiveDuration("cacheServer.heartbeatInterval", spec.HeartbeatInterval); err != nil {
		return err
	}

	if spec.RPCPort < 0 || spec.RPCPort > 65535 {
		return fmt.Errorf("cacheServer.rpcPort must be between 0 and 65535")
	}
	if spec.HTTPPort < 0 || spec.HTTPPort > 65535 {
		return fmt.Errorf("cacheServer.httpPort must be between 0 and 65535")
	}

	limits := spec.Limits
	if limits == nil {
		limits = &CacheServerLimitsSpec{}
	}
	capacityRaw := limits.Capacity
	if capacityRaw == "" {
		capacityRaw = DefaultCacheServerCapacity
	}
	indexRaw := limits.IndexCapacity
	if indexRaw == "" {
		indexRaw = DefaultCacheServerIndexCapacity
	}
	stagingRaw := limits.MaxStaging
	if stagingRaw == "" {
		stagingRaw = DefaultCacheServerMaxStaging
	}
	maxObjectRaw := limits.MaxObject
	if maxObjectRaw == "" {
		maxObjectRaw = DefaultCacheServerMaxObject
	}

	capacity, err := validateCacheServerByteSize("cacheServer.limits.capacity", capacityRaw)
	if err != nil {
		return err
	}
	indexCapacity, err := validateCacheServerByteSize("cacheServer.limits.indexCapacity", indexRaw)
	if err != nil {
		return err
	}
	maxStaging, err := validateCacheServerByteSize("cacheServer.limits.maxStaging", stagingRaw)
	if err != nil {
		return err
	}
	maxObject, err := validateCacheServerByteSize("cacheServer.limits.maxObject", maxObjectRaw)
	if err != nil {
		return err
	}

	indexAndStaging := new(big.Int).Add(indexCapacity, maxStaging)
	if indexAndStaging.Cmp(capacity) > 0 {
		return fmt.Errorf("cacheServer.limits.indexCapacity + maxStaging must be less than or equal to capacity")
	}
	minBudget := new(big.Int).Set(indexCapacity)
	if maxStaging.Cmp(minBudget) < 0 {
		minBudget.Set(maxStaging)
	}
	if maxObject.Cmp(minBudget) > 0 {
		return fmt.Errorf("cacheServer.limits.maxObject must be less than or equal to min(indexCapacity, maxStaging)")
	}

	if limits.MaxConcurrentReaders != nil && *limits.MaxConcurrentReaders <= 0 {
		return fmt.Errorf("cacheServer.limits.maxConcurrentReaders must be greater than zero")
	}
	if limits.MaxConcurrentWriters != nil && *limits.MaxConcurrentWriters <= 0 {
		return fmt.Errorf("cacheServer.limits.maxConcurrentWriters must be greater than zero")
	}
	if limits.MaxConcurrentFills != nil && *limits.MaxConcurrentFills <= 0 {
		return fmt.Errorf("cacheServer.limits.maxConcurrentFills must be greater than zero")
	}
	if err := validatePositiveDuration("cacheServer.limits.writeIdleTimeout", limits.WriteIdleTimeout); err != nil {
		return err
	}
	if err := validatePositiveDuration("cacheServer.limits.readIdleTimeout", limits.ReadIdleTimeout); err != nil {
		return err
	}

	if fs := spec.GetFileStorage(); fs != nil {
		if fs.IsUseEmptyDir() && fs.GetStorageClassName() != nil {
			return fmt.Errorf("cannot set storageClassName when useEmptyDir is true")
		}
		size := fs.GetSize()
		if size == "" {
			size = DefaultCacheServerFileStorageSize
		}
		if _, err := validatePositiveQuantity("cacheServer.storage.fs.storageSize", size); err != nil {
			return err
		}
		policy := fs.GetPolicy()
		if policy != "" && policy != StorageRetainPolicyTypeRetain && policy != StorageRetainPolicyTypeDelete {
			return fmt.Errorf("cacheServer.storage.fs.storageRetainPolicy must be Retain or Delete")
		}
	}

	return nil
}

// Validate checks the GreptimeDBStandalone and returns an error if it is invalid.
func (in *GreptimeDBStandalone) Validate() error {
	if in == nil {
		return nil
	}

	if err := validateTomlConfig(in.GetConfig()); err != nil {
		return fmt.Errorf("invalid standalone toml config: '%v'", err)
	}

	if wal := in.GetWALProvider(); wal != nil {
		if err := validateWALProvider(wal); err != nil {
			return err
		}
	}

	if osp := in.GetObjectStorageProvider(); osp != nil {
		if err := validateObjectStorageProvider(osp); err != nil {
			return err
		}
	}

	return nil
}

// Check checks the GreptimeDBStandalone with other resources and returns an error if it is invalid.
func (in *GreptimeDBStandalone) Check(ctx context.Context, client client.Client) error {
	// Check if the TLS secret exists and contains the required keys.
	if secretName := in.GetTLS().GetSecretName(); secretName != "" {
		if err := checkTLSSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	// Check if the PodMonitor CRD exists.
	if in.GetPrometheusMonitor().IsEnablePrometheusMonitor() {
		if err := checkPodMonitorExists(ctx, client); err != nil {
			return err
		}
	}

	if secretName := in.GetObjectStorageProvider().GetS3Storage().GetSecretName(); secretName != "" {
		if err := checkS3CredentialsSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	if secretName := in.GetObjectStorageProvider().GetOSSStorage().GetSecretName(); secretName != "" {
		if err := checkOSSCredentialsSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	if secretName := in.GetObjectStorageProvider().GetGCSStorage().GetSecretName(); secretName != "" {
		if err := checkGCSCredentialsSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	if secretName := in.GetObjectStorageProvider().GetAZBlobStorage().GetSecretName(); secretName != "" {
		if err := checkAZBlobCredentialsSecret(ctx, client, in.GetNamespace(), secretName); err != nil {
			return err
		}
	}

	return nil
}

func validateTomlConfig(input string) error {
	if len(input) > 0 {
		data := make(map[string]interface{})
		err := toml.Unmarshal([]byte(input), &data)
		if err != nil {
			return err
		}
	}
	return nil
}

func validateWALProvider(input *WALProviderSpec) error {
	if input == nil {
		return nil
	}

	if input.GetRaftEngineWAL() != nil && input.GetKafkaWAL() != nil {
		return fmt.Errorf("only one of 'raftEngine' or 'kafka' can be set")
	}

	if fs := input.GetRaftEngineWAL().GetFileStorage(); fs != nil {
		if err := validateFileStorage(fs); err != nil {
			return err
		}
	}

	return nil
}

func validateObjectStorageProvider(input *ObjectStorageProviderSpec) error {
	if input == nil {
		return nil
	}

	if input.getSetObjectStorageCount() > 1 {
		return fmt.Errorf("only one storage provider can be set")
	}

	if fs := input.GetCacheFileStorage(); fs != nil {
		if err := validateFileStorage(fs); err != nil {
			return err
		}
	}

	return nil
}

func validateFileStorage(input *FileStorage) error {
	if input == nil {
		return nil
	}

	if input.GetName() == "" {
		return fmt.Errorf("name is required in file storage")
	}

	if input.GetMountPath() == "" {
		return fmt.Errorf("mountPath is required in file storage")
	}

	if input.GetSize() == "" {
		return fmt.Errorf("storageSize is required in file storage")
	}

	return nil
}

// checkTLSSecret checks if the secret exists and contains the required keys.
func checkTLSSecret(ctx context.Context, client client.Client, namespace, name string) error {
	return checkSecretData(ctx, client, namespace, name, []string{TLSCrtSecretKey, TLSKeySecretKey})
}

func checkGCSCredentialsSecret(ctx context.Context, client client.Client, namespace, name string) error {
	return checkSecretData(ctx, client, namespace, name, []string{ServiceAccountKey})
}

func checkOSSCredentialsSecret(ctx context.Context, client client.Client, namespace, name string) error {
	return checkSecretData(ctx, client, namespace, name, []string{AccessKeyIDSecretKey, AccessKeySecretSecretKey})
}

func checkS3CredentialsSecret(ctx context.Context, client client.Client, namespace, name string) error {
	return checkSecretData(ctx, client, namespace, name, []string{AccessKeyIDSecretKey, SecretAccessKeySecretKey})
}

func checkAZBlobCredentialsSecret(ctx context.Context, client client.Client, namespace, name string) error {
	return checkSecretData(ctx, client, namespace, name, []string{AccountName, AccountKey})
}

// checkPodMonitorExists checks if the PodMonitor CRD exists.
func checkPodMonitorExists(ctx context.Context, client client.Client) error {
	const (
		kind  = "podmonitors"
		group = "monitoring.coreos.com"
	)

	var crd apiextensionsv1.CustomResourceDefinition
	if err := client.Get(ctx, types.NamespacedName{Name: fmt.Sprintf("%s.%s", kind, group)}, &crd); err != nil {
		return err
	}

	return nil
}

// checkSecretData checks if the secret exists and contains the required keys.
func checkSecretData(ctx context.Context, client client.Client, namespace, name string, keys []string) error {
	var secret corev1.Secret
	if err := client.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, &secret); err != nil {
		return err
	}

	if secret.Data == nil {
		return fmt.Errorf("the data of secret '%s/%s' is empty", namespace, name)
	}

	for _, key := range keys {
		if _, ok := secret.Data[key]; !ok {
			return fmt.Errorf("secret '%s/%s' does not have key '%s'", namespace, name, key)
		}
	}

	return nil
}
