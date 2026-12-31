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
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ComponentSpec is the common specification for all components(`frontend`/`meta`/`datanode`/`flownode`).
type ComponentSpec struct {
	// The number of replicas of the components.
	// +optional
	// +kubebuilder:validation:Minimum=0
	Replicas *int32 `json:"replicas,omitempty"`

	// The content of the configuration file of the component in TOML format.
	// +optional
	Config string `json:"config,omitempty"`

	// Template defines the pod template for the component, if not specified, the pod template will use the default value.
	// +optional
	Template *PodTemplateSpec `json:"template,omitempty"`

	// Logging defines the logging configuration for the component.
	// +optional
	Logging *LoggingSpec `json:"logging,omitempty"`

	// Tracing defines the tracing configuration for the component.
	// +optional
	Tracing *TracingSpec `json:"tracing,omitempty"`
}

// MetaSpec is the specification for meta component.
type MetaSpec struct {
	ComponentSpec `json:",inline"`

	// RPCPort is the gRPC port of the meta.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	RPCPort int32 `json:"rpcPort,omitempty"`

	// HTTPPort is the HTTP port of the meta.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	HTTPPort int32 `json:"httpPort,omitempty"`

	// BackendStorage is the specification for the backend storage for meta.
	// +optional
	BackendStorage *BackendStorage `json:"backendStorage,omitempty"`

	// EnableRegionFailover indicates whether to enable region failover.
	// +optional
	EnableRegionFailover *bool `json:"enableRegionFailover,omitempty"`

	// RollingUpdate is the rolling update configuration. We always use `RollingUpdate` strategy.
	// +optional
	RollingUpdate *appsv1.RollingUpdateDeployment `json:"rollingUpdate,omitempty"`
}

var _ RoleSpec = &MetaSpec{}

// GetRoleKind returns the role kind.
func (in *MetaSpec) GetRoleKind() RoleKind {
	return MetaRoleKind
}

func (in *MetaSpec) GetName() string {
	return ""
}

func (in *MetaSpec) GetBackendStorage() *BackendStorage {
	if in != nil {
		return in.BackendStorage
	}
	return nil
}

// BackendStorage is the specification for the backend storage for meta.
type BackendStorage struct {
	// EtcdStorage is the specification for etcd storage for meta.
	// +optional
	EtcdStorage *EtcdStorage `json:"etcd,omitempty"`

	// MySQLStorage is the specification for MySQL storage for meta.
	// +optional
	MySQLStorage *MySQLStorage `json:"mysql,omitempty"`

	// PostgreSQLStorage is the specification for PostgreSQL storage for meta.
	// +optional
	PostgreSQLStorage *PostgreSQLStorage `json:"postgresql,omitempty"`
}

func (in *BackendStorage) backendStorageCount() int {
	count := 0
	if in.EtcdStorage != nil {
		count++
	}
	if in.MySQLStorage != nil {
		count++
	}
	if in.PostgreSQLStorage != nil {
		count++
	}
	return count
}

func (in *BackendStorage) GetEtcdStorage() *EtcdStorage {
	if in != nil {
		return in.EtcdStorage
	}
	return nil
}

func (in *BackendStorage) GetMySQLStorage() *MySQLStorage {
	if in != nil {
		return in.MySQLStorage
	}
	return nil
}

func (in *BackendStorage) GetPostgreSQLStorage() *PostgreSQLStorage {
	if in != nil {
		return in.PostgreSQLStorage
	}
	return nil
}

// EtcdStorage is the specification for etcd storage for meta.
type EtcdStorage struct {
	// The endpoints of the etcd cluster.
	// +required
	Endpoints []string `json:"endpoints"`

	// EnableCheckEtcdService indicates whether to check etcd cluster health when starting meta.
	// +optional
	EnableCheckEtcdService bool `json:"enableCheckEtcdService,omitempty"`

	// StoreKeyPrefix is the prefix of the key in the etcd. We can use it to isolate the data of different clusters.
	// +optional
	StoreKeyPrefix string `json:"storeKeyPrefix,omitempty"`
}

func (in *EtcdStorage) GetEndpoints() []string {
	if in != nil {
		return in.Endpoints
	}
	return nil
}

func (in *EtcdStorage) IsEnableCheckEtcdService() bool {
	return in != nil && in.EnableCheckEtcdService
}

func (in *EtcdStorage) GetStoreKeyPrefix() string {
	if in != nil {
		return in.StoreKeyPrefix
	}
	return ""
}

// MySQLStorage is the specification for MySQL storage for meta.
type MySQLStorage struct {
	// Host is the host of the MySQL database.
	// +required
	Host string `json:"host"`

	// Port is the port of the MySQL database.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	Port int32 `json:"port"`

	// CredentialsSecretName is the name of the secret that contains the credentials for the MySQL database.
	// The secret must be in the same namespace with the greptime resource.
	// The secret must contain keys named `username` and `password`.
	// +required
	CredentialsSecretName string `json:"credentialsSecretName"`

	// Database is the name of the MySQL database.
	// +optional
	Database string `json:"database,omitempty"`

	// Table is the name of the MySQL table.
	// +optional
	Table string `json:"table,omitempty"`
}

func (in *MySQLStorage) GetCredentialsSecretName() string {
	if in != nil {
		return in.CredentialsSecretName
	}
	return ""
}

// PostgreSQLStorage is the specification for PostgreSQL storage for meta.
type PostgreSQLStorage struct {
	// Host is the host of the PostgreSQL database.
	// +required
	Host string `json:"host"`

	// Port is the port of the PostgreSQL database.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	Port int32 `json:"port"`

	// CredentialsSecretName is the name of the secret that contains the credentials for the PostgreSQL database.
	// The secret must be in the same namespace with the greptime resource.
	// The secret must contain keys named `username` and `password`.
	// +required
	CredentialsSecretName string `json:"credentialsSecretName"`

	// Database is the name of the PostgreSQL database.
	// +optional
	Database string `json:"database,omitempty"`

	// Table is the name of the PostgreSQL table.
	// +optional
	Table string `json:"table,omitempty"`

	// ElectionLockID it the lock id in PostgreSQL for election.
	ElectionLockID uint64 `json:"electionLockID,omitempty"`
}

func (in *PostgreSQLStorage) GetCredentialsSecretName() string {
	if in != nil {
		return in.CredentialsSecretName
	}
	return ""
}

func (in *MetaSpec) GetReplicas() *int32 {
	if in != nil && in.Replicas != nil {
		return in.Replicas
	}
	return nil
}

func (in *MetaSpec) GetConfig() string {
	if in != nil {
		return in.Config
	}
	return ""
}

func (in *MetaSpec) GetLogging() *LoggingSpec {
	if in != nil {
		return in.Logging
	}
	return nil
}

func (in *MetaSpec) GetTracing() *TracingSpec {
	if in != nil {
		return in.Tracing
	}
	return nil
}

func (in *MetaSpec) IsEnableRegionFailover() bool {
	return in != nil && in.EnableRegionFailover != nil && *in.EnableRegionFailover
}

// RemoteCacheSpec configures the enterprise experimental_remote_cache plugin
// used by datanode and frontend instances to access Cache Servers discovered
// through Metasrv.
type RemoteCacheSpec struct {
	// Enable enables the remote cache client plugin. For datanode it defaults
	// to true when spec.cacheServer is configured and enabled; for frontend it
	// defaults to false.
	// +optional
	Enable *bool `json:"enable,omitempty"`

	// AvailabilityZone selects Cache Servers in this exact availability zone.
	// It defaults to "" and must match spec.cacheServer.availabilityZone.
	// +optional
	AvailabilityZone string `json:"availabilityZone,omitempty"`

	// ReadThrough allows datanode query misses to fetch ranges through the
	// Cache Server and populate the cache asynchronously. It only takes effect
	// on datanodes in GreptimeDB Enterprise versions that support it.
	// +optional
	ReadThrough *bool `json:"readThrough,omitempty"`

	// RefreshInterval is how often the client refreshes the same-zone Cache
	// Server list from Metasrv. Defaults to 5s.
	// +optional
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$"
	RefreshInterval string `json:"refreshInterval,omitempty"`

	// MaxStaleness is the maximum time the old Cache Server list remains usable
	// when refresh fails. It must be greater than RefreshInterval. Defaults to 60s.
	// +optional
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$"
	MaxStaleness string `json:"maxStaleness,omitempty"`

	// NeighborhoodSize is the maximum number of candidate Cache Servers
	// considered for each routing key. Defaults to 3.
	// +optional
	// +kubebuilder:validation:Minimum=1
	NeighborhoodSize *int32 `json:"neighborhoodSize,omitempty"`

	// BatchSize is the maximum number of slices in one GetItems request, in
	// the range 1 to 64. Defaults to 32.
	// +optional
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=64
	BatchSize *int32 `json:"batchSize,omitempty"`

	// ConnectTimeout is the timeout for establishing a connection to a Cache
	// Server. Defaults to 20ms.
	// +optional
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$"
	ConnectTimeout string `json:"connectTimeout,omitempty"`

	// RequestTimeout is the timeout for a unary RPC or each wait for stream
	// progress. Defaults to 200ms.
	// +optional
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$"
	RequestTimeout string `json:"requestTimeout,omitempty"`
}

// FrontendSpec is the specification for frontend component.
type FrontendSpec struct {
	ComponentSpec `json:",inline"`

	// Name is the name of the frontend.
	// +optional
	Name string `json:"name,omitempty"`

	// RPCPort is the gRPC port of the frontend.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	RPCPort int32 `json:"rpcPort,omitempty"`

	// HTTPPort is the HTTP port of the frontend.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	HTTPPort int32 `json:"httpPort,omitempty"`

	// HTTPAPIServerPort is the port of the dedicated HTTP API server of the frontend.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	HTTPAPIServerPort int32 `json:"httpApiServerPort,omitempty"`

	// EnableHTTPAPIServer indicates whether to enable the dedicated HTTP API server of the frontend.
	// +kubebuilder:default=true
	// +optional
	EnableHTTPAPIServer *bool `json:"enableHttpApiServer,omitempty"`

	// MySQLPort is the MySQL port of the frontend.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	MySQLPort int32 `json:"mysqlPort,omitempty"`

	// PostgreSQLPort is the PostgreSQL port of the frontend.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	PostgreSQLPort int32 `json:"postgreSQLPort,omitempty"`

	// InternalPort is the internal gRPC port of the frontend.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	InternalPort int32 `json:"internalPort,omitempty"`

	// Service is the service configuration of the frontend.
	// +optional
	Service *ServiceSpec `json:"service,omitempty"`

	// TLS is the TLS configuration of the frontend.
	// +optional
	TLS *TLSSpec `json:"tls,omitempty"`

	// RollingUpdate is the rolling update configuration. We always use `RollingUpdate` strategy.
	// +optional
	RollingUpdate *appsv1.RollingUpdateDeployment `json:"rollingUpdate,omitempty"`

	// SlowQuery is the slow query configuration.
	// +optional
	SlowQuery *SlowQuery `json:"slowQuery,omitempty"`

	// EnableObjectStorage indicates whether to inject object storage configurations into frontend instances.
	// If true, the object storage configurations from the cluster will be injected into the frontend config.
	// Default to false.
	// +optional
	EnableObjectStorage *bool `json:"enableObjectStorage,omitempty"`

	// RemoteCache configures the enterprise experimental_remote_cache plugin for
	// frontend instances. It is disabled by default.
	// +optional
	RemoteCache *RemoteCacheSpec `json:"remoteCache,omitempty"`

	// AuditLog configures audit logging for the frontend
	// This configuration use for GreptimeDB Enterprise, please do not enable it in OSS versions.
	// +optional
	AuditLog *AuditLogSpec `json:"auditLog,omitempty"`
}

var _ RoleSpec = &FrontendSpec{}

// GetRoleKind returns the role kind.
func (in *FrontendSpec) GetRoleKind() RoleKind {
	return FrontendRoleKind
}

func (in *FrontendSpec) GetReplicas() *int32 {
	if in != nil && in.Replicas != nil {
		return in.Replicas
	}
	return nil
}

func (in *FrontendSpec) GetTLS() *TLSSpec {
	if in != nil {
		return in.TLS
	}
	return nil
}

func (in *FrontendSpec) GetService() *ServiceSpec {
	if in != nil {
		return in.Service
	}
	return nil
}

func (in *FrontendSpec) GetConfig() string {
	if in != nil {
		return in.Config
	}
	return ""
}

// ShouldInjectObjectStorage returns whether object storage configurations should be injected into frontend instances.
func (in *FrontendSpec) ShouldInjectObjectStorage() bool {
	return in != nil && in.EnableObjectStorage != nil && *in.EnableObjectStorage
}

// GetRemoteCache returns the remote cache configuration of the frontend.
func (in *FrontendSpec) GetRemoteCache() *RemoteCacheSpec {
	if in != nil {
		return in.RemoteCache
	}
	return nil
}

// IsEnableHTTPAPIServer returns whether the dedicated HTTP API server is enabled.
// It defaults to true when the field is not set.
func (in *FrontendSpec) IsEnableHTTPAPIServer() bool {
	return in == nil || in.EnableHTTPAPIServer == nil || *in.EnableHTTPAPIServer
}

func (in *FrontendSpec) GetName() string {
	if in != nil {
		return in.Name
	}
	return ""
}

func (in *FrontendSpec) GetLogging() *LoggingSpec {
	if in != nil {
		return in.Logging
	}
	return nil
}

func (in *FrontendSpec) GetTracing() *TracingSpec {
	if in != nil {
		return in.Tracing
	}
	return nil
}

func (in *FrontendSpec) GetSlowQuery() *SlowQuery {
	if in != nil {
		return in.SlowQuery
	}
	return nil
}

func (in *FrontendSpec) GetAuditLog() *AuditLogSpec {
	if in != nil {
		return in.AuditLog
	}
	return nil
}

// MigrateRegionPolicy defines how leader regions are placed when migrating
// them off a datanode.
type MigrateRegionPolicy string

const (
	// MigrateRegionPolicyScatter submits the migrate without a pinned target, so
	// metasrv decides where to place the migrated regions.
	MigrateRegionPolicyScatter MigrateRegionPolicy = "scatter"

	// MigrateRegionPolicyRotate pins the migrated regions to the temp datanode
	// group so they can be rotated across nodes during a rolling upgrade. This
	// is the default policy.
	MigrateRegionPolicyRotate MigrateRegionPolicy = "rotate"
)

// MigrateRegionBeforeTerminationSpec configures leader region migration off a
// datanode before it is removed by a scale-down or restarted by a rolling update.
type MigrateRegionBeforeTerminationSpec struct {
	// Enabled indicates whether to migrate leader regions off a datanode before
	// it is removed by a scale-down or before its pod is restarted by a rolling
	// update. It requires GreptimeDB >= v1.4.0 and is disabled by default.
	// +optional
	Enabled bool `json:"enabled,omitempty"`

	// Policy defines how leader regions are placed when migrating. Rotate
	// (default) pins regions to the temp datanode group for a rolling upgrade;
	// Scatter submits the migrate without a pinned target and lets metasrv decide
	// the destination. Rotate deletes the temp group after migrating its leaders,
	// so cleaning up the temp group's follower replicas requires
	// meta.enableRegionFailover.
	// +kubebuilder:validation:Enum=scatter;rotate
	// +optional
	Policy MigrateRegionPolicy `json:"policy,omitempty"`

	// TempGroup configures the temporary datanode group used by the Rotate policy.
	// The operator creates and manages the temp group automatically and there is
	// no need to add it to datanodeGroups. The temp group always runs a single
	// replica. It is optional and may be omitted; its pod template and file
	// storage default to the formal datanode's and can be overridden per-field.
	// +optional
	TempGroup *TempDatanodeGroupSpec `json:"tempGroup,omitempty"`
}

// TempDatanodeGroupSpec configures the temporary datanode group used by the
// Rotate rolling update policy. The group always runs a single replica.
type TempDatanodeGroupSpec struct {
	PodTemplateSpec `json:",inline"`

	// FileStorage configures the file storage of the temporary datanode. If not
	// set, the formal datanode's file storage is reused. The temp group's PVCs
	// follow the resolved storageRetainPolicy (default Retain), inherited from
	// the formal datanode unless overridden here.
	// +optional
	FileStorage *FileStorage `json:"fs,omitempty"`
}

// DatanodeSpec is the specification for datanode component.
type DatanodeSpec struct {
	ComponentSpec `json:",inline"`

	// Name is the name of the datanode.
	// +optional
	Name string `json:"name,omitempty"`

	// RPCPort is the gRPC port of the datanode.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	RPCPort int32 `json:"rpcPort,omitempty"`

	// HTTPPort is the HTTP port of the datanode.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	HTTPPort int32 `json:"httpPort,omitempty"`

	// Storage is the default file storage of the datanode. For example, WAL, cache, index etc.
	// +optional
	Storage *DatanodeStorageSpec `json:"storage,omitempty"`

	// RollingUpdate is the StatefulSet rolling update configuration.
	// We always use the `RollingUpdate` strategy.
	// +optional
	RollingUpdate *appsv1.RollingUpdateStatefulSetStrategy `json:"rollingUpdate,omitempty"`

	// StartNodeID is the start node id of the datanode.
	// +optional
	StartNodeID *int32 `json:"startNodeID,omitempty"`

	// MigrateRegionBeforeTermination configures leader region migration off the
	// datanode before scale-down or rolling update.
	// +optional
	MigrateRegionBeforeTermination *MigrateRegionBeforeTerminationSpec `json:"migrateRegionBeforeTermination,omitempty"`

	// RemoteCache configures the enterprise experimental_remote_cache plugin for
	// datanode instances. It is enabled by default when spec.cacheServer is
	// configured and enabled.
	// +optional
	RemoteCache *RemoteCacheSpec `json:"remoteCache,omitempty"`
}

var _ RoleSpec = &DatanodeSpec{}

// GetRoleKind returns the role kind.
func (in *DatanodeSpec) GetRoleKind() RoleKind {
	return DatanodeRoleKind
}

func (in *DatanodeSpec) GetName() string {
	if in != nil {
		return in.Name
	}
	return ""
}

func (in *DatanodeSpec) GetReplicas() *int32 {
	if in != nil && in.Replicas != nil {
		return in.Replicas
	}
	return nil
}

func (in *DatanodeSpec) GetConfig() string {
	if in != nil {
		return in.Config
	}
	return ""
}

func (in *DatanodeSpec) GetLogging() *LoggingSpec {
	if in != nil {
		return in.Logging
	}
	return nil
}

func (in *DatanodeSpec) GetTracing() *TracingSpec {
	if in != nil {
		return in.Tracing
	}
	return nil
}

func (in *DatanodeSpec) GetFileStorage() *FileStorage {
	if in != nil && in.Storage != nil {
		return in.Storage.FileStorage
	}
	return nil
}

func (in *DatanodeSpec) GetDataHome() string {
	if in != nil && in.Storage != nil {
		return in.Storage.DataHome
	}
	return ""
}

func (in *DatanodeSpec) GetStartNodeID() *int32 {
	if in != nil {
		return in.StartNodeID
	}
	return nil
}

// GetRemoteCache returns the remote cache configuration of the datanode.
func (in *DatanodeSpec) GetRemoteCache() *RemoteCacheSpec {
	if in != nil {
		return in.RemoteCache
	}
	return nil
}

// IsMigrateRegionEnabled returns whether to migrate leader regions off the
// datanode before scale-down or rolling update.
func (in *DatanodeSpec) IsMigrateRegionEnabled() bool {
	return in != nil && in.MigrateRegionBeforeTermination != nil && in.MigrateRegionBeforeTermination.Enabled
}

// GetMigrateRegionPolicy returns the migrate-region policy of the datanode.
// It defaults to MigrateRegionPolicyRotate.
func (in *DatanodeSpec) GetMigrateRegionPolicy() MigrateRegionPolicy {
	if in != nil && in.MigrateRegionBeforeTermination != nil && in.MigrateRegionBeforeTermination.Policy != "" {
		return in.MigrateRegionBeforeTermination.Policy
	}
	return MigrateRegionPolicyRotate
}

// FlownodeSpec is the specification for flownode component.
type FlownodeSpec struct {
	ComponentSpec `json:",inline"`

	// The gRPC port of the flownode.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	RPCPort int32 `json:"rpcPort,omitempty"`

	// The HTTP port of the flownode.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	HTTPPort int32 `json:"httpPort,omitempty"`

	// RollingUpdate is the StatefulSet rolling update configuration.
	// We always use the `RollingUpdate` strategy.
	// +optional
	RollingUpdate *appsv1.RollingUpdateStatefulSetStrategy `json:"rollingUpdate,omitempty"`

	// StartNodeID is the start node id of the flownode.
	// +optional
	StartNodeID *int32 `json:"startNodeID,omitempty"`
}

var _ RoleSpec = &FlownodeSpec{}

// GetRoleKind returns the role kind.
func (in *FlownodeSpec) GetRoleKind() RoleKind {
	return FlownodeRoleKind
}

func (in *FlownodeSpec) GetName() string {
	return ""
}

func (in *FlownodeSpec) GetReplicas() *int32 {
	if in != nil && in.Replicas != nil {
		return in.Replicas
	}
	return nil
}

func (in *FlownodeSpec) GetConfig() string {
	if in != nil {
		return in.Config
	}
	return ""
}

func (in *FlownodeSpec) GetLogging() *LoggingSpec {
	if in != nil {
		return in.Logging
	}
	return nil
}

func (in *FlownodeSpec) GetTracing() *TracingSpec {
	if in != nil {
		return in.Tracing
	}
	return nil
}

func (in *FlownodeSpec) GetStartNodeID() *int32 {
	if in != nil {
		return in.StartNodeID
	}
	return nil
}

// CacheServerLimitsSpec configures local disk capacity and concurrent I/O limits
// for the cache server.
type CacheServerLimitsSpec struct {
	// Capacity is the total cache directory budget, including published files,
	// evicted files still being read, and staging data.
	// +optional
	// +kubebuilder:validation:Pattern=`^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?(B|K|KB|KiB|M|MB|MiB|G|GB|GiB|T|TB|TiB|P|PB|PiB)?$`
	Capacity string `json:"capacity,omitempty"`

	// IndexCapacity is the upper bound of indexed cache file bytes.
	// +optional
	// +kubebuilder:validation:Pattern=`^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?(B|K|KB|KiB|M|MB|MiB|G|GB|GiB|T|TB|TiB|P|PB|PiB)?$`
	IndexCapacity string `json:"indexCapacity,omitempty"`

	// MaxStaging is the shared staging limit for all in-progress writes.
	// +optional
	// +kubebuilder:validation:Pattern=`^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?(B|K|KB|KiB|M|MB|MiB|G|GB|GiB|T|TB|TiB|P|PB|PiB)?$`
	MaxStaging string `json:"maxStaging,omitempty"`

	// MaxObject is the maximum size of a single cached object.
	// +optional
	// +kubebuilder:validation:Pattern=`^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?(B|K|KB|KiB|M|MB|MiB|G|GB|GiB|T|TB|TiB|P|PB|PiB)?$`
	MaxObject string `json:"maxObject,omitempty"`

	// MaxConcurrentReaders is the maximum number of concurrent reads.
	// +optional
	// +kubebuilder:validation:Minimum=1
	MaxConcurrentReaders *int32 `json:"maxConcurrentReaders,omitempty"`

	// MaxConcurrentWriters is the maximum number of concurrent writes.
	// +optional
	// +kubebuilder:validation:Minimum=1
	MaxConcurrentWriters *int32 `json:"maxConcurrentWriters,omitempty"`

	// MaxConcurrentFills is the maximum number of concurrent background fills.
	// Fills also consume local write slots and staging space.
	// +optional
	// +kubebuilder:validation:Minimum=1
	MaxConcurrentFills *int32 `json:"maxConcurrentFills,omitempty"`

	// WriteIdleTimeout is the maximum wait time for the next write frame.
	// +optional
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$"
	WriteIdleTimeout string `json:"writeIdleTimeout,omitempty"`

	// ReadIdleTimeout is the maximum wait time for an object storage response
	// or the next data block during reads.
	// +optional
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$"
	ReadIdleTimeout string `json:"readIdleTimeout,omitempty"`
}

// CacheServerStorageSpec configures the local cache directory of the cache server.
type CacheServerStorageSpec struct {
	// FileStorage configures the cache server PVC. The mount path is also used as
	// storage.root. If useEmptyDir is true, no PVC is created and cache data is
	// lost on pod restart.
	// +optional
	FileStorage *FileStorage `json:"fs,omitempty"`
}

// CacheServerSpec is the specification for the enterprise cache server component.
// It is optional and disabled by default. When omitted, no cache server resources
// are created.
type CacheServerSpec struct {
	ComponentSpec `json:",inline"`

	// RPCPort is the cache server gRPC port.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	RPCPort int32 `json:"rpcPort,omitempty"`

	// HTTPPort is the cache server HTTP port for /health and /metrics.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	HTTPPort int32 `json:"httpPort,omitempty"`

	// AvailabilityZone is the cache availability zone. It is case-sensitive and
	// must not contain leading or trailing whitespace.
	// +optional
	AvailabilityZone string `json:"availabilityZone,omitempty"`

	// Weight is the relative routing weight registered to metasrv. It must be a
	// positive integer.
	// +optional
	// +kubebuilder:validation:Minimum=1
	Weight *int32 `json:"weight,omitempty"`

	// HeartbeatInterval controls the initial heartbeat interval to metasrv.
	// +optional
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$"
	HeartbeatInterval string `json:"heartbeatInterval,omitempty"`

	// Limits configures local disk capacity and concurrent I/O limits.
	// +optional
	Limits *CacheServerLimitsSpec `json:"limits,omitempty"`

	// Storage configures the local cache directory PVC.
	// +optional
	Storage *CacheServerStorageSpec `json:"storage,omitempty"`

	// RollingUpdate is the StatefulSet rolling update configuration.
	// +optional
	RollingUpdate *appsv1.RollingUpdateStatefulSetStrategy `json:"rollingUpdate,omitempty"`
}

var _ RoleSpec = &CacheServerSpec{}

// GetRoleKind returns the role kind.
func (in *CacheServerSpec) GetRoleKind() RoleKind {
	return CacheServerRoleKind
}

func (in *CacheServerSpec) GetName() string {
	return ""
}

func (in *CacheServerSpec) GetReplicas() *int32 {
	if in != nil && in.Replicas != nil {
		return in.Replicas
	}
	return nil
}

func (in *CacheServerSpec) GetConfig() string {
	if in != nil {
		return in.Config
	}
	return ""
}

func (in *CacheServerSpec) GetLogging() *LoggingSpec {
	if in != nil {
		return in.Logging
	}
	return nil
}

func (in *CacheServerSpec) GetTracing() *TracingSpec {
	if in != nil {
		return in.Tracing
	}
	return nil
}

func (in *CacheServerSpec) GetFileStorage() *FileStorage {
	if in != nil && in.Storage != nil {
		return in.Storage.FileStorage
	}
	return nil
}

// InitializerSpec is the init container to set up components configurations before running the container.
type InitializerSpec struct {
	// The image of the initializer.
	// +optional
	Image string `json:"image,omitempty"`
}

// GreptimeDBClusterSpec defines the desired state of GreptimeDBCluster
type GreptimeDBClusterSpec struct {
	// Base is the base pod template for all components and can be overridden by template of individual component.
	// +optional
	Base *PodTemplateSpec `json:"base,omitempty"`

	// Frontend is the specification of frontend node.
	// +optional
	Frontend *FrontendSpec `json:"frontend,omitempty"`

	// Meta is the specification of meta node.
	// +optional
	Meta *MetaSpec `json:"meta,omitempty"`

	// Datanode is the specification of datanode node.
	// +optional
	Datanode *DatanodeSpec `json:"datanode,omitempty"`

	// DatanodeGroups is a group of datanode statefulsets.
	// +optional
	DatanodeGroups []*DatanodeSpec `json:"datanodeGroups,omitempty"`

	// Flownode is the specification of flownode node.
	// +optional
	Flownode *FlownodeSpec `json:"flownode,omitempty"`

	// CacheServer is the specification of the enterprise cache server component.
	// It is optional and disabled by default; when omitted no cache server
	// resources are created. Configuring it requires spec.objectStorage.
	// +optional
	CacheServer *CacheServerSpec `json:"cacheServer,omitempty"`

	// FrontendGroups is groups of frontend node.
	// +optional
	FrontendGroups []*FrontendSpec `json:"frontendGroups,omitempty"`

	// HTTPPort is the HTTP port of the greptimedb cluster.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	HTTPPort int32 `json:"httpPort,omitempty"`

	// RPCPort is the RPC port of the greptimedb cluster.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	RPCPort int32 `json:"rpcPort,omitempty"`

	// MySQLPort is the MySQL port of the greptimedb cluster.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	MySQLPort int32 `json:"mysqlPort,omitempty"`

	// PostgreSQLPort is the PostgreSQL port of the greptimedb cluster.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=65535
	// +optional
	PostgreSQLPort int32 `json:"postgreSQLPort,omitempty"`

	// PrometheusMonitor is the specification for creating PodMonitor or ServiceMonitor.
	// +optional
	PrometheusMonitor *PrometheusMonitorSpec `json:"prometheusMonitor,omitempty"`

	// Version is the version of greptimedb.
	// +optional
	Version string `json:"version,omitempty"`

	// Initializer is the init container to set up components configurations before running the container.
	// +optional
	Initializer *InitializerSpec `json:"initializer,omitempty"`

	// ObjectStorageProvider is the storage provider for the greptimedb cluster.
	// +optional
	ObjectStorageProvider *ObjectStorageProviderSpec `json:"objectStorage,omitempty"`

	// WALProvider is the WAL provider for the greptimedb cluster.
	// +optional
	WALProvider *WALProviderSpec `json:"wal,omitempty"`

	// The global logging configuration for all components. It can be overridden by the logging configuration of individual component.
	// +optional
	Logging *LoggingSpec `json:"logging,omitempty"`

	// Monitoring is the specification for monitor bootstrapping. It will create a standalone greptimedb instance to monitor the cluster.
	// +optional
	Monitoring *MonitoringSpec `json:"monitoring,omitempty"`

	// The global tracing configuration for all components. It can be overridden by the tracing configuration of individual component.
	// +optional
	Tracing *TracingSpec `json:"tracing,omitempty"`

	// ConfigMergeStrategy is the strategy for merging the input config with the config that generated by the operator.
	// +optional
	ConfigMergeStrategy ConfigMergeStrategy `json:"configMergeStrategy,omitempty"`

	// EnableIPv6 enables IPv6 support for all components in the cluster.
	// When true, all components will use "[::]:port" as the bind address.
	// When false or omitted, they will use "0.0.0.0:port".
	// +optional
	// +kubebuilder:default=false
	EnableIPv6 bool `json:"enableIPv6,omitempty"`
}

// MonitoringSpec is the specification for monitor bootstrapping. It will create a standalone greptimedb instance to monitor the cluster.
type MonitoringSpec struct {
	// Enabled indicates whether to enable the monitoring service.
	// +required
	Enabled bool `json:"enabled"`

	// TTL is the default retention time for monitoring data, default to `30d`.
	// +optional
	// +kubebuilder:validation:Pattern="^([0-9]+(\\.[0-9]+)?(ns|us|µs|ms|s|m|h|d))+$"
	TTL string `json:"ttl,omitempty"`

	// The specification of the standalone greptimedb instance.
	// +optional
	Standalone *GreptimeDBStandaloneSpec `json:"standalone,omitempty"`

	// The specification of cluster logs collection.
	// +optional
	LogsCollection *LogsCollectionSpec `json:"logsCollection,omitempty"`

	// The specification of the vector instance.
	// +optional
	Vector *VectorSpec `json:"vector,omitempty"`
}

// LogsCollectionSpec is the specification for cluster logs collection.
type LogsCollectionSpec struct {
	// The specification of the log pipeline.
	// +optional
	Pipeline *LogPipeline `json:"pipeline,omitempty"`
}

func (in *LogsCollectionSpec) GetPipeline() *LogPipeline {
	if in != nil {
		return in.Pipeline
	}
	return nil
}

// LogPipeline is the specification for log pipeline.
type LogPipeline struct {
	// The content of the pipeline configuration file in YAML format.
	// +optional
	Data string `json:"data,omitempty"`
}

func (in *LogPipeline) GetData() string {
	if in != nil {
		return in.Data
	}
	return ""
}

// VectorSpec is the specification for vector instance.
type VectorSpec struct {
	// The image of the vector instance.
	// +optional
	Image string `json:"image,omitempty"`

	// The resources of the vector instance.
	// +optional
	Resources corev1.ResourceRequirements `json:"resources,omitempty"`

	// MaxReadBytes is the maximum number of bytes to read from a single log file
	// before switching to the next file. Defaults to 1 MiB.
	// +optional
	// +kubebuilder:validation:Minimum=1
	MaxReadBytes int64 `json:"maxReadBytes,omitempty"`
}

// GetMaxReadBytes returns the max read bytes for the vector instance,
// defaulting to DefaultVectorMaxReadBytes if unset.
func (in *VectorSpec) GetMaxReadBytes() int64 {
	if in != nil && in.MaxReadBytes > 0 {
		return in.MaxReadBytes
	}
	return DefaultVectorMaxReadBytes
}

func (in *MonitoringSpec) IsEnabled() bool {
	return in != nil && in.Enabled
}

func (in *MonitoringSpec) GetStandalone() *GreptimeDBStandaloneSpec {
	if in != nil {
		return in.Standalone
	}
	return nil
}

func (in *MonitoringSpec) GetLogsCollection() *LogsCollectionSpec {
	if in != nil {
		return in.LogsCollection
	}
	return nil
}

func (in *MonitoringSpec) GetVector() *VectorSpec {
	if in != nil {
		return in.Vector
	}
	return nil
}

func (in *GreptimeDBCluster) GetBaseMainContainer() *MainContainerSpec {
	if in != nil && in.Spec.Base != nil {
		return in.Spec.Base.MainContainer
	}
	return nil
}

func (in *GreptimeDBCluster) GetVersion() string {
	if in != nil {
		return in.Spec.Version
	}
	return ""
}

func (in *GreptimeDBCluster) GetLogging() *LoggingSpec {
	if in != nil {
		return in.Spec.Logging
	}
	return nil
}

func (in *GreptimeDBCluster) GetTracing() *TracingSpec {
	if in != nil {
		return in.Spec.Tracing
	}
	return nil
}

func (in *GreptimeDBCluster) GetFrontend() *FrontendSpec {
	if in != nil {
		return in.Spec.Frontend
	}
	return nil
}

func (in *GreptimeDBCluster) GetFrontendGroups() []*FrontendSpec {
	if in != nil {
		return in.Spec.FrontendGroups
	}
	return nil
}

func (in *GreptimeDBCluster) GetMeta() *MetaSpec {
	if in != nil {
		return in.Spec.Meta
	}
	return nil
}

func (in *GreptimeDBCluster) GetDatanode() *DatanodeSpec {
	if in != nil {
		return in.Spec.Datanode
	}
	return nil
}

func (in *GreptimeDBCluster) GetDatanodeGroups() []*DatanodeSpec {
	if in != nil {
		return in.Spec.DatanodeGroups
	}
	return nil
}

func (in *GreptimeDBCluster) GetFlownode() *FlownodeSpec {
	return in.Spec.Flownode
}

func (in *GreptimeDBCluster) GetCacheServer() *CacheServerSpec {
	if in != nil {
		return in.Spec.CacheServer
	}
	return nil
}

func (in *GreptimeDBCluster) GetWALProvider() *WALProviderSpec {
	if in != nil {
		return in.Spec.WALProvider
	}
	return nil
}

func (in *GreptimeDBCluster) GetWALDir() string {
	if in == nil {
		return ""
	}

	if in.Spec.WALProvider != nil && in.Spec.WALProvider.RaftEngineWAL != nil {
		return in.Spec.WALProvider.RaftEngineWAL.FileStorage.MountPath
	}

	if in.Spec.Datanode != nil &&
		in.Spec.Datanode.Storage != nil &&
		in.Spec.Datanode.Storage.DataHome != "" {
		return in.Spec.Datanode.Storage.DataHome + "/wal"
	}

	return ""
}

func (in *GreptimeDBCluster) GetObjectStorageProvider() *ObjectStorageProviderSpec {
	if in != nil {
		return in.Spec.ObjectStorageProvider
	}
	return nil
}

func (in *GreptimeDBCluster) GetPrometheusMonitor() *PrometheusMonitorSpec {
	if in != nil {
		return in.Spec.PrometheusMonitor
	}
	return nil
}

func (in *GreptimeDBCluster) GetMonitoring() *MonitoringSpec {
	if in != nil {
		return in.Spec.Monitoring
	}
	return nil
}

func (in *GreptimeDBCluster) getAllLoggingSpecs() []*LoggingSpec {
	var specs []*LoggingSpec

	if logging := in.GetMeta().GetLogging(); logging != nil {
		specs = append(specs, logging)
	}

	if logging := in.GetFlownode().GetLogging(); logging != nil {
		specs = append(specs, logging)
	}

	if logging := in.GetCacheServer().GetLogging(); logging != nil {
		specs = append(specs, logging)
	}

	if logging := in.GetDatanode().GetLogging(); logging != nil {
		specs = append(specs, logging)
	}
	for _, datanode := range in.GetDatanodeGroups() {
		if logging := datanode.GetLogging(); logging != nil {
			specs = append(specs, logging)
		}
	}

	if logging := in.GetFrontend().GetLogging(); logging != nil {
		specs = append(specs, logging)
	}
	for _, frontend := range in.GetFrontendGroups() {
		if logging := frontend.GetLogging(); logging != nil {
			specs = append(specs, logging)
		}
	}

	return specs
}

func (in *GreptimeDBCluster) getAllTracingSpecs() []*TracingSpec {
	var specs []*TracingSpec

	if tracing := in.GetMeta().GetTracing(); tracing != nil {
		specs = append(specs, tracing)
	}

	if tracing := in.GetFlownode().GetTracing(); tracing != nil {
		specs = append(specs, tracing)
	}

	if tracing := in.GetDatanode().GetTracing(); tracing != nil {
		specs = append(specs, tracing)
	}

	for _, datanode := range in.GetDatanodeGroups() {
		if tracing := datanode.GetTracing(); tracing != nil {
			specs = append(specs, tracing)
		}
	}

	if tracing := in.GetFrontend().GetTracing(); tracing != nil {
		specs = append(specs, tracing)
	}

	for _, frontend := range in.GetFrontendGroups() {
		if tracing := frontend.GetTracing(); tracing != nil {
			specs = append(specs, tracing)
		}
	}

	return specs
}

// GreptimeDBClusterStatus defines the observed state of GreptimeDBCluster
type GreptimeDBClusterStatus struct {
	// Frontend is the status of frontend node.
	// +optional
	Frontend FrontendStatus `json:"frontend,omitempty"`

	// Meta is the status of meta node.
	// +optional
	Meta MetaStatus `json:"meta,omitempty"`

	// Datanode is the status of datanode node.
	// +optional
	Datanode DatanodeStatus `json:"datanode,omitempty"`

	// Flownode is the status of flownode node.
	// +optional
	Flownode FlownodeStatus `json:"flownode,omitempty"`

	// CacheServer is the status of cache server node.
	// +optional
	CacheServer CacheServerStatus `json:"cacheServer,omitempty"`

	// The status of the monitoring service.
	// +optional
	Monitoring MonitoringStatus `json:"monitoring,omitempty"`

	// Version is the version of greptimedb.
	// +optional
	Version string `json:"version,omitempty"`

	// ClusterPhase is the phase of the greptimedb cluster.
	// +optional
	ClusterPhase Phase `json:"clusterPhase,omitempty"`

	// Conditions is an array of current conditions.
	// +optional
	Conditions []Condition `json:"conditions,omitempty"`

	// ObservedGeneration is the last observed generation.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
}

// FrontendStatus is the status of frontend node.
type FrontendStatus struct {
	// Replicas is the number of replicas of the frontend.
	Replicas int32 `json:"replicas"`

	// ReadyReplicas is the number of ready replicas of the frontend.
	ReadyReplicas int32 `json:"readyReplicas"`
}

// MetaStatus is the status of meta node.
type MetaStatus struct {
	// Replicas is the number of replicas of the meta.
	Replicas int32 `json:"replicas"`

	// ReadyReplicas is the number of ready replicas of the meta.
	ReadyReplicas int32 `json:"readyReplicas"`

	// MaintenanceMode is the maintenance mode of the meta.
	MaintenanceMode bool `json:"maintenanceMode"`
}

// DatanodeMigrateStatus is the status of migrating a datanode.
type DatanodeMigrateStatus struct {
	// NodeID is the GreptimeDB datanode node ID being migrated.
	NodeID uint64 `json:"nodeId"`

	// ProcedureID is the ID of the migrate procedure submitted to metasrv.
	// +optional
	ProcedureID string `json:"procedureId,omitempty"`

	// Status is the current state of the migrate procedure, e.g. Running, Done, Failed.
	// +optional
	Status string `json:"status,omitempty"`
}

// DatanodeMigrateRegionPhase is the phase of a Rotate-policy region migration.
type DatanodeMigrateRegionPhase string

const (
	// DatanodeMigrateRegionPhasePrepareTemp means the operator is waiting for the
	// auto-generated temp datanode group to become ready before starting the
	// first migrate.
	DatanodeMigrateRegionPhasePrepareTemp DatanodeMigrateRegionPhase = "PrepareTemp"

	// DatanodeMigrateRegionPhaseMigrate means the current datanode's leader regions are
	// being migrated to the next node.
	DatanodeMigrateRegionPhaseMigrate DatanodeMigrateRegionPhase = "Migrate"

	// DatanodeMigrateRegionPhaseUpgrade means the current datanode has been migrated and
	// is being restarted with the new version.
	DatanodeMigrateRegionPhaseUpgrade DatanodeMigrateRegionPhase = "Upgrade"

	// DatanodeMigrateRegionPhaseCleanup means the temp group has been migrated and its
	// resources are being deleted.
	DatanodeMigrateRegionPhaseCleanup DatanodeMigrateRegionPhase = "Cleanup"
)

// DatanodeMigrateRegion tracks the progress of a Rotate-policy region migration
// during a rolling upgrade.
type DatanodeMigrateRegion struct {
	// Ordinal is the formal datanode ordinal being processed, counted from
	// replicas-1 down to 0. -1 means the temp group is being migrated to the last
	// formal node.
	Ordinal int32 `json:"ordinal"`

	// Phase is the current phase of the region migration.
	// +optional
	Phase DatanodeMigrateRegionPhase `json:"phase,omitempty"`

	// Policy records the migrate-region policy that started this rollout, so an
	// in-flight rollout keeps its original strategy even if the default policy
	// changes across operator upgrades. It is empty for rollouts started before
	// this field existed; those used the previous Scatter default.
	// +optional
	Policy MigrateRegionPolicy `json:"policy,omitempty"`

	// MigrateAccepted records that the drain for the highest ordinal may have
	// started (its submission was accepted, or an already-running migration was
	// observed). It is persisted across retries so a later 404 does not trigger a
	// destructive temp-group cleanup while the temp group may hold leader regions.
	// +optional
	MigrateAccepted bool `json:"migrateAccepted,omitempty"`
}

// DatanodeStatus is the status of datanode node.
type DatanodeStatus struct {
	// Replicas is the number of replicas of the datanode.
	Replicas int32 `json:"replicas"`

	// ReadyReplicas is the number of ready replicas of the datanode.
	ReadyReplicas int32 `json:"readyReplicas"`

	// Migrating lists the datanodes that are currently being migrated, plus any
	// nodes whose migrate already completed during the current scale-down. The
	// completed entries (status Done) are kept so a multi-node scale-down does
	// not resubmit a migrate for a node it has already migrated; they are cleared
	// once the operation finishes.
	// +optional
	Migrating []DatanodeMigrateStatus `json:"migrating,omitempty"`

	// MigrateFailures counts consecutive migrate failures for the current migrate
	// operation. It drives the retry backoff and is persisted so the backoff
	// survives an operator restart. It resets to zero once a node migrates.
	// +optional
	MigrateFailures int32 `json:"migrateFailures,omitempty"`

	// MigrateRetryAt is the earliest time the next migrate submission is allowed.
	// It is persisted so the backoff deadline survives an operator restart and
	// holds even when a status write immediately re-enqueues the cluster.
	// +optional
	MigrateRetryAt *metav1.Time `json:"migrateRetryAt,omitempty"`

	// MigrateRegion is the progress of a Rotate-policy region migration. It is
	// set while a rolling upgrade with a temp datanode group is in progress.
	// +optional
	MigrateRegion *DatanodeMigrateRegion `json:"migrateRegion,omitempty"`

	// MaintenanceMode records whether the operator has enabled metasrv
	// maintenance mode for an in-progress datanode rolling update. It is
	// persisted so a restarted operator can turn maintenance mode off again.
	// +optional
	MaintenanceMode bool `json:"maintenanceMode,omitempty"`
}

// FlownodeStatus is the status of flownode node.
type FlownodeStatus struct {
	// Replicas is the number of replicas of the flownode.
	Replicas int32 `json:"replicas"`

	// ReadyReplicas is the number of ready replicas of the flownode.
	ReadyReplicas int32 `json:"readyReplicas"`
}

// CacheServerStatus is the status of cache server node.
type CacheServerStatus struct {
	// Replicas is the number of replicas of the cache server.
	Replicas int32 `json:"replicas"`

	// ReadyReplicas is the number of ready replicas of the cache server.
	ReadyReplicas int32 `json:"readyReplicas"`
}

// MonitoringStatus is the status of the monitoring service.
type MonitoringStatus struct {
	// InternalDNSName is the internal DNS name of the monitoring service. For example, 'mycluster-standalone-monitor.default.svc.cluster.local'.
	// +optional
	InternalDNSName string `json:"internalDNSName,omitempty"`
}

func (in *GreptimeDBClusterStatus) GetCondition(conditionType ConditionType) *Condition {
	return GetCondition(in.Conditions, conditionType)
}

func (in *GreptimeDBClusterStatus) SetCondition(condition Condition) {
	in.Conditions = SetCondition(in.Conditions, condition)
}

// +genclient
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=gtc
// +kubebuilder:printcolumn:name="FRONTEND",type="integer",JSONPath=".status.frontend.readyReplicas"
// +kubebuilder:printcolumn:name="DATANODE",type="integer",JSONPath=".status.datanode.readyReplicas"
// +kubebuilder:printcolumn:name="META",type="integer",JSONPath=".status.meta.readyReplicas"
// +kubebuilder:printcolumn:name="FLOWNODE",type="integer",JSONPath=".status.flownode.readyReplicas"
// +kubebuilder:printcolumn:name="MIGRATING",type="string",JSONPath=".status.datanode.migrating[*].nodeId"
// +kubebuilder:printcolumn:name="PHASE",type=string,JSONPath=".status.clusterPhase"
// +kubebuilder:printcolumn:name="VERSION",type=string,JSONPath=".status.version"
// +kubebuilder:printcolumn:name="AGE",type=date,JSONPath=".metadata.creationTimestamp"

// GreptimeDBCluster is the Schema for the greptimedbclusters API
type GreptimeDBCluster struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// Spec is the specification of the desired state of the GreptimeDBCluster.
	Spec GreptimeDBClusterSpec `json:"spec,omitempty"`

	// Status is the most recently observed status of the GreptimeDBCluster.
	Status GreptimeDBClusterStatus `json:"status,omitempty"`
}

func (in *GreptimeDBCluster) GetDatanodeReplicas() int32 {
	var count int32

	if replicas := in.GetDatanode().GetReplicas(); replicas != nil {
		return *replicas
	}

	for _, datanodeGroup := range in.GetDatanodeGroups() {
		if replicas := datanodeGroup.GetReplicas(); replicas != nil {
			count += *replicas
		}
	}

	return count
}

// +kubebuilder:object:root=true

// GreptimeDBClusterList contains a list of GreptimeDBCluster
type GreptimeDBClusterList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []GreptimeDBCluster `json:"items"`
}

func init() {
	SchemeBuilder.Register(&GreptimeDBCluster{}, &GreptimeDBClusterList{})
}
