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

package dbconfig

import (
	"fmt"

	"k8s.io/utils/ptr"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
)

var _ Config = &CacheServerConfig{}

// CacheServerObjectStoreConfig is the object storage configuration used by the
// cache server for fallback reads / fills.
type CacheServerObjectStoreConfig struct {
	Type                   *string `tomlmapping:"object_store.type"`
	Bucket                 *string `tomlmapping:"object_store.bucket"`
	Root                   *string `tomlmapping:"object_store.root"`
	Region                 *string `tomlmapping:"object_store.region"`
	Endpoint               *string `tomlmapping:"object_store.endpoint"`
	AccessKeyID            *string `tomlmapping:"object_store.access_key_id"`
	SecretAccessKey        *string `tomlmapping:"object_store.secret_access_key"`
	AccessKeySecret        *string `tomlmapping:"object_store.access_key_secret"`
	Scope                  *string `tomlmapping:"object_store.scope"`
	Credential             *string `tomlmapping:"object_store.credential"`
	Container              *string `tomlmapping:"object_store.container"`
	AccountName            *string `tomlmapping:"object_store.account_name"`
	AccountKey             *string `tomlmapping:"object_store.account_key"`
	EnableVirtualHostStyle *bool   `tomlmapping:"object_store.enable_virtual_host_style"`
	ProbeOnStartup         *bool   `tomlmapping:"object_store.probe_on_startup"`
}

// CacheServerConfig is the configuration for the enterprise cache server.
type CacheServerConfig struct {
	AvailabilityZone     *string `tomlmapping:"availability_zone"`
	Weight               *int32  `tomlmapping:"weight"`
	HeartbeatInterval    *string `tomlmapping:"heartbeat_interval"`
	StorageRoot          *string `tomlmapping:"storage.root"`
	Capacity             *string `tomlmapping:"limits.capacity"`
	IndexCapacity        *string `tomlmapping:"limits.index_capacity"`
	MaxStaging           *string `tomlmapping:"limits.max_staging"`
	MaxObject            *string `tomlmapping:"limits.max_object"`
	MaxConcurrentReaders *int32  `tomlmapping:"limits.max_concurrent_readers"`
	MaxConcurrentWriters *int32  `tomlmapping:"limits.max_concurrent_writers"`
	MaxConcurrentFills   *int32  `tomlmapping:"limits.max_concurrent_fills"`
	WriteIdleTimeout     *string `tomlmapping:"limits.write_idle_timeout"`
	ReadIdleTimeout      *string `tomlmapping:"limits.read_idle_timeout"`

	CacheServerObjectStoreConfig `tomlmapping:",inline"`

	// LoggingConfig is the configuration for the logging.
	LoggingConfig `tomlmapping:",inline"`

	// InputConfig is from config field of cluster spec.
	InputConfig string
}

func (c *CacheServerConfig) configureObjectStorage(namespace string, accessor v1alpha1.ObjectStorageProviderAccessor) error {
	storage := &StorageConfig{}
	if err := storage.ConfigureObjectStorage(namespace, accessor); err != nil {
		return err
	}

	c.Type = storage.StorageType
	c.Bucket = storage.StorageBucket
	c.Root = storage.StorageRoot
	c.Region = storage.StorageRegion
	c.Endpoint = storage.StorageEndpoint
	c.AccessKeyID = storage.StorageAccessKeyID
	c.SecretAccessKey = storage.StorageSecretAccessKey
	c.AccessKeySecret = storage.StorageAccessKeySecret
	c.Scope = storage.StorageScope
	c.Credential = storage.StorageCredential
	c.Container = storage.Container
	c.AccountName = storage.AccountName
	c.AccountKey = storage.AccountKey
	c.EnableVirtualHostStyle = storage.EnableVirtualHostStyle
	// Cache server is an optional acceleration path; it should not fail to
	// start when object storage is temporarily unavailable.
	c.ProbeOnStartup = ptr.To(false)

	return nil
}

func cacheServerStringOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

// ConfigureByCluster configures the cache server config by the given cluster.
func (c *CacheServerConfig) ConfigureByCluster(cluster *v1alpha1.GreptimeDBCluster, roleSpec v1alpha1.RoleSpec) error {
	if roleSpec.GetRoleKind() != v1alpha1.CacheServerRoleKind {
		return fmt.Errorf("invalid role kind: %s", roleSpec.GetRoleKind())
	}

	cacheServerSpec, ok := roleSpec.(*v1alpha1.CacheServerSpec)
	if !ok {
		return fmt.Errorf("invalid role spec type: %T", roleSpec)
	}

	if cfg := cacheServerSpec.GetConfig(); cfg != "" {
		if err := c.SetInputConfig(cfg); err != nil {
			return err
		}
	}

	if cacheServerSpec.AvailabilityZone != "" {
		c.AvailabilityZone = ptr.To(cacheServerSpec.AvailabilityZone)
	}

	weight := v1alpha1.DefaultCacheServerWeight
	if cacheServerSpec.Weight != nil {
		weight = *cacheServerSpec.Weight
	}
	c.Weight = ptr.To(weight)

	c.HeartbeatInterval = ptr.To(cacheServerStringOr(cacheServerSpec.HeartbeatInterval, v1alpha1.DefaultCacheServerHeartbeatInterval))

	storageRoot := cacheServerSpec.GetFileStorage().GetMountPath()
	if storageRoot == "" {
		storageRoot = v1alpha1.DefaultDataHome
	}
	c.StorageRoot = ptr.To(storageRoot)

	if objectStorage := cluster.GetObjectStorageProvider(); objectStorage != nil {
		if err := c.configureObjectStorage(cluster.GetNamespace(), objectStorage); err != nil {
			return err
		}
	}

	limits := cacheServerSpec.Limits
	if limits == nil {
		limits = &v1alpha1.CacheServerLimitsSpec{}
	}
	c.Capacity = ptr.To(cacheServerStringOr(limits.Capacity, v1alpha1.DefaultCacheServerCapacity))
	c.IndexCapacity = ptr.To(cacheServerStringOr(limits.IndexCapacity, v1alpha1.DefaultCacheServerIndexCapacity))
	c.MaxStaging = ptr.To(cacheServerStringOr(limits.MaxStaging, v1alpha1.DefaultCacheServerMaxStaging))
	c.MaxObject = ptr.To(cacheServerStringOr(limits.MaxObject, v1alpha1.DefaultCacheServerMaxObject))

	maxReaders := v1alpha1.DefaultCacheServerMaxConcurrentReaders
	if limits.MaxConcurrentReaders != nil {
		maxReaders = *limits.MaxConcurrentReaders
	}
	c.MaxConcurrentReaders = ptr.To(maxReaders)
	maxWriters := v1alpha1.DefaultCacheServerMaxConcurrentWriters
	if limits.MaxConcurrentWriters != nil {
		maxWriters = *limits.MaxConcurrentWriters
	}
	c.MaxConcurrentWriters = ptr.To(maxWriters)
	maxFills := v1alpha1.DefaultCacheServerMaxConcurrentFills
	if limits.MaxConcurrentFills != nil {
		maxFills = *limits.MaxConcurrentFills
	}
	c.MaxConcurrentFills = ptr.To(maxFills)
	c.WriteIdleTimeout = ptr.To(cacheServerStringOr(limits.WriteIdleTimeout, v1alpha1.DefaultCacheServerWriteIdleTimeout))
	c.ReadIdleTimeout = ptr.To(cacheServerStringOr(limits.ReadIdleTimeout, v1alpha1.DefaultCacheServerReadIdleTimeout))

	c.ConfigureLogging(cacheServerSpec.GetLogging())

	return nil
}

// ConfigureByStandalone is not needed to implement in cluster mode.
func (c *CacheServerConfig) ConfigureByStandalone(_ *v1alpha1.GreptimeDBStandalone) error {
	return nil
}

// Kind returns the component kind of the cache server.
func (c *CacheServerConfig) Kind() v1alpha1.RoleKind {
	return v1alpha1.CacheServerRoleKind
}

// GetInputConfig returns the input config.
func (c *CacheServerConfig) GetInputConfig() string {
	return c.InputConfig
}

// SetInputConfig sets the input config.
func (c *CacheServerConfig) SetInputConfig(input string) error {
	c.InputConfig = input
	return nil
}
