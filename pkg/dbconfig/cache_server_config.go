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

// CacheServerConfig is the configuration for the enterprise cache server.
type CacheServerConfig struct {
	MetasrvAddrs         []string `tomlmapping:"metasrv_addrs"`
	AvailabilityZone     *string  `tomlmapping:"availability_zone"`
	Weight               *int32   `tomlmapping:"weight"`
	HeartbeatInterval    *string  `tomlmapping:"heartbeat_interval"`
	GRPCBindAddr         *string  `tomlmapping:"grpc.bind_addr"`
	GRPCServerAddr       *string  `tomlmapping:"grpc.server_addr"`
	HTTPAddr             *string  `tomlmapping:"http.addr"`
	StorageRoot          *string  `tomlmapping:"storage.root"`
	Capacity             *string  `tomlmapping:"limits.capacity"`
	IndexCapacity        *string  `tomlmapping:"limits.index_capacity"`
	MaxStaging           *string  `tomlmapping:"limits.max_staging"`
	MaxObject            *string  `tomlmapping:"limits.max_object"`
	MaxConcurrentReaders *int32   `tomlmapping:"limits.max_concurrent_readers"`
	MaxConcurrentWriters *int32   `tomlmapping:"limits.max_concurrent_writers"`
	WriteIdleTimeout     *string  `tomlmapping:"limits.write_idle_timeout"`

	// LoggingConfig is the configuration for the logging.
	LoggingConfig `tomlmapping:",inline"`

	// InputConfig is from config field of cluster spec.
	InputConfig string
}

func cacheServerBindAddress(enableIPv6 bool, port int32) string {
	if enableIPv6 {
		return fmt.Sprintf("[::]:%d", port)
	}
	return fmt.Sprintf("0.0.0.0:%d", port)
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

	metaRPCPort := v1alpha1.DefaultMetaRPCPort
	if cluster.Spec.Meta != nil && cluster.Spec.Meta.RPCPort != 0 {
		metaRPCPort = cluster.Spec.Meta.RPCPort
	}
	metaServiceName := cluster.Name + "-" + string(v1alpha1.MetaRoleKind)
	c.MetasrvAddrs = []string{fmt.Sprintf("%s.%s:%d", metaServiceName, cluster.Namespace, metaRPCPort)}

	rpcPort := cacheServerSpec.RPCPort
	if rpcPort == 0 {
		rpcPort = v1alpha1.DefaultCacheServerRPCPort
	}
	httpPort := cacheServerSpec.HTTPPort
	if httpPort == 0 {
		httpPort = v1alpha1.DefaultCacheServerHTTPPort
	}

	c.GRPCBindAddr = ptr.To(cacheServerBindAddress(cluster.Spec.EnableIPv6, rpcPort))
	c.HTTPAddr = ptr.To(cacheServerBindAddress(cluster.Spec.EnableIPv6, httpPort))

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
	c.WriteIdleTimeout = ptr.To(cacheServerStringOr(limits.WriteIdleTimeout, v1alpha1.DefaultCacheServerWriteIdleTimeout))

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
