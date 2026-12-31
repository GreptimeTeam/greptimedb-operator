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
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	k8sutil "github.com/GreptimeTeam/greptimedb-operator/pkg/util/k8s"
	"k8s.io/klog/v2"
	"k8s.io/utils/ptr"
)

var getSecretsData = k8sutil.GetSecretsData

// StorageConfig is the configuration for the storage.
type StorageConfig struct {
	StorageType            *string `tomlmapping:"storage.type"`
	StorageDataHome        *string `tomlmapping:"storage.data_home"`
	StorageAccessKeyID     *string `tomlmapping:"storage.access_key_id"`
	StorageSecretAccessKey *string `tomlmapping:"storage.secret_access_key"`
	StorageAccessKeySecret *string `tomlmapping:"storage.access_key_secret"`
	StorageBucket          *string `tomlmapping:"storage.bucket"`
	StorageRoot            *string `tomlmapping:"storage.root"`
	StorageRegion          *string `tomlmapping:"storage.region"`
	StorageEndpoint        *string `tomlmapping:"storage.endpoint"`
	StorageScope           *string `tomlmapping:"storage.scope"`
	StorageCredential      *string `tomlmapping:"storage.credential"`
	Container              *string `tomlmapping:"storage.container"`
	AccountName            *string `tomlmapping:"storage.account_name"`
	AccountKey             *string `tomlmapping:"storage.account_key"`
	CacheCapacity          *string `tomlmapping:"storage.cache_capacity"`
	CachePath              *string `tomlmapping:"storage.cache_path"`
	EnableVirtualHostStyle *bool   `tomlmapping:"storage.enable_virtual_host_style"`
}

// ConfigureObjectStorage configures the storage config by the given object storage provider accessor.
func (c *StorageConfig) ConfigureObjectStorage(namespace string, accessor v1alpha1.ObjectStorageProviderAccessor) error {
	if s3 := accessor.GetS3Storage(); s3 != nil {
		if err := c.configureS3(namespace, s3); err != nil {
			return err
		}
	} else if oss := accessor.GetOSSStorage(); oss != nil {
		if err := c.configureOSS(namespace, oss); err != nil {
			return err
		}
	} else if gcs := accessor.GetGCSStorage(); gcs != nil {
		if err := c.configureGCS(namespace, gcs); err != nil {
			return err
		}
	} else if blob := accessor.GetAZBlobStorage(); blob != nil {
		if err := c.configureAZBlob(namespace, blob); err != nil {
			return err
		}
	}

	if cacheStorage := accessor.GetCacheStorage(); cacheStorage != nil {
		c.configureCacheStorage(cacheStorage)
	}

	return nil
}

func (c *StorageConfig) configureCacheStorage(cacheStorage *v1alpha1.CacheStorage) {
	if len(cacheStorage.CacheCapacity) != 0 {
		c.CacheCapacity = ptr.To(cacheStorage.CacheCapacity)
	}

	if mountPath := cacheStorage.GetFileStorage().GetMountPath(); len(mountPath) > 0 {
		c.CachePath = ptr.To(mountPath)
	}
}

func (c *StorageConfig) configureS3(namespace string, s3 *v1alpha1.S3Storage) error {
	c.StorageType = ptr.To("S3")
	c.StorageBucket = ptr.To(s3.Bucket)
	c.StorageRoot = ptr.To(s3.Root)
	c.StorageEndpoint = ptr.To(s3.Endpoint)
	c.StorageRegion = ptr.To(s3.Region)

	if s3.SecretName != "" {
		data, err := getSecretsData(namespace, s3.SecretName, []string{v1alpha1.AccessKeyIDSecretKey, v1alpha1.SecretAccessKeySecretKey})
		if err != nil {
			return err
		}
		c.StorageAccessKeyID = ptr.To(string(data[0]))
		c.StorageSecretAccessKey = ptr.To(string(data[1]))
	}

	if s3.EnableVirtualHostStyle {
		c.EnableVirtualHostStyle = ptr.To(s3.EnableVirtualHostStyle)
	}

	return nil
}

func (c *StorageConfig) configureOSS(namespace string, oss *v1alpha1.OSSStorage) error {
	c.StorageType = ptr.To("Oss")
	c.StorageBucket = ptr.To(oss.Bucket)
	c.StorageRoot = ptr.To(oss.Root)
	c.StorageEndpoint = ptr.To(oss.Endpoint)
	c.StorageRegion = ptr.To(oss.Region)

	if oss.SecretName != "" {
		data, err := getSecretsData(namespace, oss.SecretName, []string{v1alpha1.AccessKeyIDSecretKey, v1alpha1.AccessKeySecretSecretKey})
		if err != nil {
			return err
		}
		c.StorageAccessKeyID = ptr.To(string(data[0]))
		c.StorageAccessKeySecret = ptr.To(string(data[1]))
	}

	return nil
}

func (c *StorageConfig) configureGCS(namespace string, gcs *v1alpha1.GCSStorage) error {
	c.StorageType = ptr.To("Gcs")
	c.StorageBucket = ptr.To(gcs.Bucket)
	c.StorageRoot = ptr.To(gcs.Root)
	c.StorageEndpoint = ptr.To(gcs.Endpoint)
	c.StorageScope = ptr.To(gcs.Scope)

	if gcs.SecretName != "" {
		data, err := getSecretsData(namespace, gcs.SecretName, []string{v1alpha1.ServiceAccountKey})
		if err != nil {
			return err
		}

		serviceAccountKey := data[0]
		if len(serviceAccountKey) != 0 {
			c.StorageCredential = ptr.To(base64.StdEncoding.EncodeToString(serviceAccountKey))
		}
	}

	return nil
}

func (c *StorageConfig) configureAZBlob(namespace string, azblob *v1alpha1.AZBlobStorage) error {
	c.StorageType = ptr.To("Azblob")
	c.Container = ptr.To(azblob.Container)
	c.StorageRoot = ptr.To(azblob.Root)
	c.StorageEndpoint = ptr.To(azblob.Endpoint)

	if azblob.SecretName != "" {
		data, err := getSecretsData(namespace, azblob.SecretName, []string{v1alpha1.AccountName, v1alpha1.AccountKey})
		if err != nil {
			return err
		}
		c.AccountName = ptr.To(string(data[0]))
		c.AccountKey = ptr.To(string(data[1]))
	}

	return nil
}

// WALConfig is the configuration for the WAL.
type WALConfig struct {
	// The wal file directory.
	WalDir *string `tomlmapping:"wal.dir"`

	// The wal provider.
	WalProvider *string `tomlmapping:"wal.provider"`

	// The kafka broker endpoints.
	WalBrokerEndpoints []string `tomlmapping:"wal.broker_endpoints"`

	// The kafka SASL type.
	WalSASLType *string `tomlmapping:"wal.sasl.type"`

	// The kafka SASL username.
	WalSASLUsername *string `tomlmapping:"wal.sasl.username"`

	// The kafka SASL password.
	WalSASLPassword *string `tomlmapping:"wal.sasl.password"`

	// The kafka TLS section.
	WalTLS map[string]string `tomlmapping:"wal.tls"`

	// The kafka TLS server CA certificate path.
	WalTLSServerCACertPath *string `tomlmapping:"wal.tls.server_ca_cert_path"`

	// The kafka TLS client certificate path.
	WalTLSClientCertPath *string `tomlmapping:"wal.tls.client_cert_path"`

	// The kafka TLS client private key path.
	WalTLSClientKeyPath *string `tomlmapping:"wal.tls.client_key_path"`
}

func (c *WALConfig) configureKafka(namespace string, kafka *v1alpha1.KafkaWAL) error {
	c.WalProvider = ptr.To("kafka")
	c.WalBrokerEndpoints = kafka.GetBrokerEndpoints()

	if sasl := kafka.GetSASL(); sasl != nil {
		if sasl.Type != "" {
			c.WalSASLType = ptr.To(sasl.Type)
		}
		if sasl.Username != "" {
			c.WalSASLUsername = ptr.To(sasl.Username)
		}
		if sasl.Password != "" {
			c.WalSASLPassword = ptr.To(sasl.Password)
		}
		if secretRef := sasl.SecretRef; secretRef != nil {
			data, err := getSecretsData(namespace, secretRef.Name, []string{secretRef.UsernameKey, secretRef.PasswordKey})
			if err != nil {
				return err
			}
			c.WalSASLUsername = ptr.To(string(data[0]))
			c.WalSASLPassword = ptr.To(string(data[1]))
		}
	}

	if tls := kafka.GetTLS(); tls != nil {
		c.WalTLS = map[string]string{}
		if tls.ServerCACertPath != "" {
			c.WalTLSServerCACertPath = ptr.To(tls.ServerCACertPath)
		}
		if tls.ClientCertPath != "" {
			c.WalTLSClientCertPath = ptr.To(tls.ClientCertPath)
		}
		if tls.ClientKeyPath != "" {
			c.WalTLSClientKeyPath = ptr.To(tls.ClientKeyPath)
		}
	}

	return nil
}

// PluginConfig is the configuration for the plugins.
type PluginConfig struct {
	// Plugins holds the plugin configuration array.
	// In TOML, this is rendered as [[plugins]] (array of tables).
	Plugins []map[string]interface{} `tomlmapping:"plugins"`
}

// ConfigureRemoteCache appends the enterprise remote cache client plugin when
// enabled in the given RemoteCacheSpec. Optional fields use the documented
// defaults when not set on the spec.
func (c *PluginConfig) ConfigureRemoteCache(spec *v1alpha1.RemoteCacheSpec) {
	if spec == nil || spec.Enable == nil || !*spec.Enable {
		return
	}

	refreshInterval := v1alpha1.DefaultRemoteCacheRefreshInterval
	if spec.RefreshInterval != "" {
		refreshInterval = spec.RefreshInterval
	}
	maxStaleness := v1alpha1.DefaultRemoteCacheMaxStaleness
	if spec.MaxStaleness != "" {
		maxStaleness = spec.MaxStaleness
	}
	neighborhoodSize := v1alpha1.DefaultRemoteCacheNeighborhoodSize
	if spec.NeighborhoodSize != nil {
		neighborhoodSize = *spec.NeighborhoodSize
	}
	batchSize := v1alpha1.DefaultRemoteCacheBatchSize
	if spec.BatchSize != nil {
		batchSize = *spec.BatchSize
	}
	connectTimeout := v1alpha1.DefaultRemoteCacheConnectTimeout
	if spec.ConnectTimeout != "" {
		connectTimeout = spec.ConnectTimeout
	}
	requestTimeout := v1alpha1.DefaultRemoteCacheRequestTimeout
	if spec.RequestTimeout != "" {
		requestTimeout = spec.RequestTimeout
	}

	remoteCache := map[string]interface{}{
		"enable":            true,
		"refresh_interval":  refreshInterval,
		"max_staleness":     maxStaleness,
		"neighborhood_size": int64(neighborhoodSize),
		"batch_size":        int64(batchSize),
		"connect_timeout":   connectTimeout,
		"request_timeout":   requestTimeout,
	}
	if spec.AvailabilityZone != "" {
		remoteCache["availability_zone"] = spec.AvailabilityZone
	}
	if spec.ReadThrough != nil {
		remoteCache["read_through"] = *spec.ReadThrough
	}

	c.Plugins = append(c.Plugins, map[string]interface{}{
		"experimental_remote_cache": remoteCache,
	})
}

// resolveRemoteCacheSpec fills defaults into a copy of the configured
// RemoteCacheSpec. AvailabilityZone defaults to the Cache Server's zone when
// not set; enable defaults to defaultEnable.
func resolveRemoteCacheSpec(cluster *v1alpha1.GreptimeDBCluster, spec *v1alpha1.RemoteCacheSpec, defaultEnable bool) *v1alpha1.RemoteCacheSpec {
	enable := defaultEnable
	if spec != nil && spec.Enable != nil {
		enable = *spec.Enable
	}
	if !enable {
		return nil
	}

	if spec == nil {
		spec = &v1alpha1.RemoteCacheSpec{}
	} else {
		spec = spec.DeepCopy()
	}
	spec.Enable = ptr.To(true)
	if spec.AvailabilityZone == "" {
		spec.AvailabilityZone = cacheServerAvailabilityZone(cluster)
	}
	return spec
}

func (c *PluginConfig) ConfigureAuditLog(spec *v1alpha1.AuditLogSpec) {
	if spec == nil {
		return
	}

	auditLog := map[string]interface{}{
		"enable": spec.Enabled,
	}

	if spec.Dir != "" {
		auditLog["dir"] = spec.Dir
	}

	if spec.Sources != "" {
		auditLog["sources"] = spec.Sources
	}

	if spec.Classes != "" {
		auditLog["classes"] = spec.Classes
	}

	if spec.Commands != "" {
		auditLog["commands"] = spec.Commands
	}

	if spec.ObjectTypes != "" {
		auditLog["object_types"] = spec.ObjectTypes
	}

	if spec.MaxLogFiles != nil {
		auditLog["max_log_files"] = *spec.MaxLogFiles
	}

	plugin := map[string]interface{}{
		"audit_log": auditLog,
	}

	c.Plugins = append(c.Plugins, plugin)
}

// LoggingConfig is the configuration for the logging.
type LoggingConfig struct {
	// The directory to store the log files. If set to empty, logs will not be written to files.
	Dir *string `tomlmapping:"logging.dir"`

	// The log level. Can be `info`/`debug`/`warn`/`error`.
	Level *string `tomlmapping:"logging.level"`

	// The log format. Can be `text`/`json`.
	LogFormat *string `tomlmapping:"logging.log_format"`

	// Whether to write logs to files in `Dir`.
	EnableFileLogging *bool `tomlmapping:"logging.enable_file_logging"`

	// The maximum amount of log files.
	MaxLogFiles *int32 `tomlmapping:"logging.max_log_files"`

	// The maximum total size of managed log files in `Dir`.
	MaxLogDirSize *string `tomlmapping:"logging.max_log_dir_size"`
}

// ConfigureLogging configures the logging config with the given logging spec.
func (c *LoggingConfig) ConfigureLogging(spec *v1alpha1.LoggingSpec) {
	if spec == nil {
		return
	}

	// Default to empty string.
	c.Dir = ptr.To("")

	// If logsDir is set, use it as the log directory.
	if len(spec.LogsDir) > 0 {
		c.Dir = ptr.To(spec.LogsDir)
	}

	// If only log to stdout, disable log to file even if logsDir is set.
	if spec.IsOnlyLogToStdout() {
		c.Dir = ptr.To("")
	}

	c.Level = ptr.To(c.levelWithFilters(string(spec.Level), spec.Filters))
	c.LogFormat = ptr.To(string(spec.Format))

	// OnlyLogToStdout maps to `enable_file_logging = false`.
	c.EnableFileLogging = ptr.To(!spec.IsOnlyLogToStdout())
	if spec.GetMaxLogFiles() != nil {
		c.MaxLogFiles = spec.GetMaxLogFiles()
	}
	if len(spec.GetMaxLogDirSize()) > 0 {
		c.MaxLogDirSize = ptr.To(spec.GetMaxLogDirSize())
	}
}

// levelWithFilters returns the level with filters. For example, it will output "info,mito2=debug" if the level is "info" and the filters are ["mito2=debug"].
func (c *LoggingConfig) levelWithFilters(level string, filters []string) string {
	if len(filters) > 0 {
		return fmt.Sprintf("%s,%s", level, strings.Join(filters, ","))
	}
	return level
}

// TracingConfig is the configuration for the tracing.
type TracingConfig struct {
	// Enable OTLP tracing.
	Enabled *bool `tomlmapping:"logging.enable_otlp_tracing"`

	// The OTLP tracing endpoint.
	Endpoint *string `tomlmapping:"logging.otlp_endpoint"`

	// The percentage of tracing will be sampled and exported.
	SampleRatio *float64 `tomlmapping:"logging.tracing_sample_ratio.default_ratio"`

	// The OTLP headers, only valid when using OTLP HTTP protocol.
	Headers *map[string]string `tomlmapping:"logging.otlp_headers"`

	// The OTLP tracing export protocol. Can be `grpc`/`http`.
	ExportProtocol *string `tomlmapping:"logging.otlp_export_protocol"`
}

// ConfigureTracing configures the tracing config with the given tracing spec.
func (c *TracingConfig) ConfigureTracing(spec *v1alpha1.TracingSpec) {
	if spec == nil {
		return
	}

	if spec.Enabled != nil && *spec.Enabled {
		c.Enabled = spec.Enabled
		c.Endpoint = ptr.To(spec.Endpoint)
		sampleRatio, err := strconv.ParseFloat(spec.SampleRatio, 64)
		if err != nil {
			klog.Warningf("Failed to parse OTLP tracing sample ratio '%s', use the default value 1.0", spec.SampleRatio)
			sampleRatio = 1.0
		}
		c.SampleRatio = ptr.To(sampleRatio)
		if len(spec.Headers) > 0 {
			c.Headers = &spec.Headers
		}
		if len(spec.ExportProtocol) > 0 {
			c.ExportProtocol = ptr.To(spec.ExportProtocol)
		}
	}
}

// SlowQueryConfig is the configuration for the slow query.
type SlowQueryConfig struct {
	// The slow query enabled.
	Enabled *bool `tomlmapping:"slow_query.enable"`

	// The slow query record type.
	RecordType *string `tomlmapping:"slow_query.record_type"`

	// The slow query threshold.
	Threshold *string `tomlmapping:"slow_query.threshold"`

	// The slow query sample ratio.
	SampleRatio *float64 `tomlmapping:"slow_query.sample_ratio"`

	// The TTL of the `slow_queries` system table.
	TTL *string `tomlmapping:"slow_query.ttl"`
}

func (c *SlowQueryConfig) ConfigureSlowQuery(spec *v1alpha1.SlowQuery) {
	if spec == nil {
		return
	}

	c.Enabled = ptr.To(spec.IsEnabled())
	c.RecordType = ptr.To(string(spec.RecordType))
	c.Threshold = ptr.To(spec.Threshold)
	// Turn string to float64
	sampleRatio, err := strconv.ParseFloat(spec.SampleRatio, 64)
	if err != nil {
		klog.Warningf("Failed to parse slow query sample ratio '%s', use the default value 1.0", spec.SampleRatio)
		sampleRatio = 1.0
	}
	c.SampleRatio = ptr.To(sampleRatio)
	c.TTL = ptr.To(spec.TTL)
}
