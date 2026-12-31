# GreptimeDB Operator API References

## Packages
- [greptime.io/v1alpha1](#greptimeiov1alpha1)


## greptime.io/v1alpha1


### Resource Types
- [GreptimeDBCluster](#greptimedbcluster)
- [GreptimeDBClusterList](#greptimedbclusterlist)
- [GreptimeDBStandalone](#greptimedbstandalone)
- [GreptimeDBStandaloneList](#greptimedbstandalonelist)



#### AZBlobStorage



AZBlobStorage defines the Azure Blob storage specification.



_Appears in:_
- [ObjectStorageProviderSpec](#objectstorageproviderspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `container` _string_ | The data will be stored in the container. |  |  |
| `secretName` _string_ | The secret of storing the credentials of account name and account key.<br />The secret should contain keys named `account-name` and `account-key`.<br />The secret must be the same namespace with the GreptimeDBCluster resource. |  |  |
| `root` _string_ | The Blob directory path. |  |  |
| `endpoint` _string_ | The Blob Storage endpoint. |  |  |


#### AuditLogSpec



AuditLogSpec defines the configuration for audit logging



_Appears in:_
- [FrontendSpec](#frontendspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enable indicates whether audit logging is enabled |  |  |
| `dir` _string_ | Dir is the directory where audit log files will be stored |  |  |
| `sources` _string_ | Sources specifies the allowed sources for audit, e.g., "all", "mysql,postgres" |  |  |
| `classes` _string_ | Classes specifies the allowed statement classes, e.g., "ddl,admin" |  |  |
| `commands` _string_ | Commands specifies the allowed commands |  |  |
| `objectTypes` _string_ | ObjectTypes specifies the allowed object types |  |  |
| `maxLogFiles` _integer_ | MaxLogFiles is the maximum number of audit log files to retain |  | Minimum: 0 <br /> |


#### BackendStorage



BackendStorage is the specification for the backend storage for meta.



_Appears in:_
- [MetaSpec](#metaspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `etcd` _[EtcdStorage](#etcdstorage)_ | EtcdStorage is the specification for etcd storage for meta. |  |  |
| `mysql` _[MySQLStorage](#mysqlstorage)_ | MySQLStorage is the specification for MySQL storage for meta. |  |  |
| `postgresql` _[PostgreSQLStorage](#postgresqlstorage)_ | PostgreSQLStorage is the specification for PostgreSQL storage for meta. |  |  |


#### CacheServerLimitsSpec



CacheServerLimitsSpec configures local disk capacity and concurrent I/O limits
for the cache server.



_Appears in:_
- [CacheServerSpec](#cacheserverspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `capacity` _string_ | Capacity is the total cache directory budget, including published files,<br />evicted files still being read, and staging data. |  | Pattern: `^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?(B\|K\|KB\|KiB\|M\|MB\|MiB\|G\|GB\|GiB\|T\|TB\|TiB\|P\|PB\|PiB)?$` <br /> |
| `indexCapacity` _string_ | IndexCapacity is the upper bound of indexed cache file bytes. |  | Pattern: `^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?(B\|K\|KB\|KiB\|M\|MB\|MiB\|G\|GB\|GiB\|T\|TB\|TiB\|P\|PB\|PiB)?$` <br /> |
| `maxStaging` _string_ | MaxStaging is the shared staging limit for all in-progress writes. |  | Pattern: `^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?(B\|K\|KB\|KiB\|M\|MB\|MiB\|G\|GB\|GiB\|T\|TB\|TiB\|P\|PB\|PiB)?$` <br /> |
| `maxObject` _string_ | MaxObject is the maximum size of a single cached object. |  | Pattern: `^[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?(B\|K\|KB\|KiB\|M\|MB\|MiB\|G\|GB\|GiB\|T\|TB\|TiB\|P\|PB\|PiB)?$` <br /> |
| `maxConcurrentReaders` _integer_ | MaxConcurrentReaders is the maximum number of concurrent reads. |  | Minimum: 1 <br /> |
| `maxConcurrentWriters` _integer_ | MaxConcurrentWriters is the maximum number of concurrent writes. |  | Minimum: 1 <br /> |
| `maxConcurrentFills` _integer_ | MaxConcurrentFills is the maximum number of concurrent background fills.<br />Fills also consume local write slots and staging space. |  | Minimum: 1 <br /> |
| `writeIdleTimeout` _string_ | WriteIdleTimeout is the maximum wait time for the next write frame. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h))+$` <br /> |
| `readIdleTimeout` _string_ | ReadIdleTimeout is the maximum wait time for an object storage response<br />or the next data block during reads. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h))+$` <br /> |


#### CacheServerSpec



CacheServerSpec is the specification for the enterprise cache server component.
It is optional and disabled by default. When omitted, no cache server resources
are created.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | The number of replicas of the components. |  | Minimum: 0 <br /> |
| `config` _string_ | The content of the configuration file of the component in TOML format. |  |  |
| `template` _[PodTemplateSpec](#podtemplatespec)_ | Template defines the pod template for the component, if not specified, the pod template will use the default value. |  |  |
| `logging` _[LoggingSpec](#loggingspec)_ | Logging defines the logging configuration for the component. |  |  |
| `tracing` _[TracingSpec](#tracingspec)_ | Tracing defines the tracing configuration for the component. |  |  |
| `rpcPort` _integer_ | RPCPort is the cache server gRPC port. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `httpPort` _integer_ | HTTPPort is the cache server HTTP port for /health and /metrics. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `availabilityZone` _string_ | AvailabilityZone is the cache availability zone. It is case-sensitive and<br />must not contain leading or trailing whitespace. |  |  |
| `weight` _integer_ | Weight is the relative routing weight registered to metasrv. It must be a<br />positive integer. |  | Minimum: 1 <br /> |
| `heartbeatInterval` _string_ | HeartbeatInterval controls the initial heartbeat interval to metasrv. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h))+$` <br /> |
| `limits` _[CacheServerLimitsSpec](#cacheserverlimitsspec)_ | Limits configures local disk capacity and concurrent I/O limits. |  |  |
| `storage` _[CacheServerStorageSpec](#cacheserverstoragespec)_ | Storage configures the local cache directory PVC. |  |  |
| `rollingUpdate` _[RollingUpdateStatefulSetStrategy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#rollingupdatestatefulsetstrategy-v1-apps)_ | RollingUpdate is the StatefulSet rolling update configuration. |  |  |


#### CacheServerStatus



CacheServerStatus is the status of cache server node.



_Appears in:_
- [GreptimeDBClusterStatus](#greptimedbclusterstatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | Replicas is the number of replicas of the cache server. |  |  |
| `readyReplicas` _integer_ | ReadyReplicas is the number of ready replicas of the cache server. |  |  |


#### CacheServerStorageSpec



CacheServerStorageSpec configures the local cache directory of the cache server.



_Appears in:_
- [CacheServerSpec](#cacheserverspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `fs` _[FileStorage](#filestorage)_ | FileStorage configures the cache server PVC. The mount path is also used as<br />storage.root. If useEmptyDir is true, no PVC is created and cache data is<br />lost on pod restart. |  |  |


#### CacheStorage



CacheStorage defines the cache storage specification.



_Appears in:_
- [ObjectStorageProviderSpec](#objectstorageproviderspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `fs` _[FileStorage](#filestorage)_ | Storage is the storage specification for the cache.<br />If the storage is not specified, the cache will use DatanodeStorageSpec. |  |  |
| `cacheCapacity` _string_ | CacheCapacity is the capacity of the cache. |  |  |


#### ComponentSpec



ComponentSpec is the common specification for all components(`frontend`/`meta`/`datanode`/`flownode`).



_Appears in:_
- [CacheServerSpec](#cacheserverspec)
- [DatanodeSpec](#datanodespec)
- [FlownodeSpec](#flownodespec)
- [FrontendSpec](#frontendspec)
- [MetaSpec](#metaspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | The number of replicas of the components. |  | Minimum: 0 <br /> |
| `config` _string_ | The content of the configuration file of the component in TOML format. |  |  |
| `template` _[PodTemplateSpec](#podtemplatespec)_ | Template defines the pod template for the component, if not specified, the pod template will use the default value. |  |  |
| `logging` _[LoggingSpec](#loggingspec)_ | Logging defines the logging configuration for the component. |  |  |
| `tracing` _[TracingSpec](#tracingspec)_ | Tracing defines the tracing configuration for the component. |  |  |


#### Condition



Condition describes the state of a deployment at a certain point.



_Appears in:_
- [GreptimeDBClusterStatus](#greptimedbclusterstatus)
- [GreptimeDBStandaloneStatus](#greptimedbstandalonestatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `type` _[ConditionType](#conditiontype)_ | Type of deployment condition. |  |  |
| `lastUpdateTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#time-v1-meta)_ | The last time this condition was updated. |  |  |
| `lastTransitionTime` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#time-v1-meta)_ | Last time the condition transitioned from one status to another. |  |  |
| `reason` _string_ | The reason for the condition's last transition. |  |  |
| `message` _string_ | A human-readable message indicating details about the transition. |  |  |


#### ConditionType

_Underlying type:_ _string_

ConditionType is the type of the condition.



_Appears in:_
- [Condition](#condition)

| Field | Description |
| --- | --- |
| `Ready` | ConditionTypeReady indicates that the GreptimeDB cluster is ready to serve requests.<br />Every component in the cluster are all ready.<br /> |
| `Progressing` | ConditionTypeProgressing indicates that the GreptimeDB cluster is progressing.<br /> |


#### ConfigMergeStrategy

_Underlying type:_ _string_

ConfigMergeStrategy is the strategy for merging the input config with the config that generated by the operator.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description |
| --- | --- |
| `ConfigMergeStrategyOperatorFirst` | ConfigMergeStrategyOperatorFirst means the config that generated by the operator has higher priority than the input config.<br />If the input config has the same key as the config that generated by the operator, the value of the input config will be ignored.<br /> |
| `ConfigMergeStrategyInjectedDataFirst` | ConfigMergeStrategyInjectedDataFirst means the input config has higher priority than the config that generated by the operator.<br />If the input config has the same key as the config that generated by the operator, the value of the input config will be used.<br />It should be used carefully because it may lead to some conflicts with the other components.<br />It's the default strategy.<br /> |


#### DatanodeMigrateRegion



DatanodeMigrateRegion tracks the progress of a Rotate-policy region migration
during a rolling upgrade.



_Appears in:_
- [DatanodeStatus](#datanodestatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `ordinal` _integer_ | Ordinal is the formal datanode ordinal being processed, counted from<br />replicas-1 down to 0. -1 means the temp group is being migrated to the last<br />formal node. |  |  |
| `phase` _[DatanodeMigrateRegionPhase](#datanodemigrateregionphase)_ | Phase is the current phase of the region migration. |  |  |
| `policy` _[MigrateRegionPolicy](#migrateregionpolicy)_ | Policy records the migrate-region policy that started this rollout, so an<br />in-flight rollout keeps its original strategy even if the default policy<br />changes across operator upgrades. It is empty for rollouts started before<br />this field existed; those used the previous Scatter default. |  |  |
| `migrateAccepted` _boolean_ | MigrateAccepted records that the drain for the highest ordinal may have<br />started (its submission was accepted, or an already-running migration was<br />observed). It is persisted across retries so a later 404 does not trigger a<br />destructive temp-group cleanup while the temp group may hold leader regions. |  |  |


#### DatanodeMigrateRegionPhase

_Underlying type:_ _string_

DatanodeMigrateRegionPhase is the phase of a Rotate-policy region migration.



_Appears in:_
- [DatanodeMigrateRegion](#datanodemigrateregion)

| Field | Description |
| --- | --- |
| `PrepareTemp` | DatanodeMigrateRegionPhasePrepareTemp means the operator is waiting for the<br />auto-generated temp datanode group to become ready before starting the<br />first migrate.<br /> |
| `Migrate` | DatanodeMigrateRegionPhaseMigrate means the current datanode's leader regions are<br />being migrated to the next node.<br /> |
| `Upgrade` | DatanodeMigrateRegionPhaseUpgrade means the current datanode has been migrated and<br />is being restarted with the new version.<br /> |
| `Cleanup` | DatanodeMigrateRegionPhaseCleanup means the temp group has been migrated and its<br />resources are being deleted.<br /> |


#### DatanodeMigrateStatus



DatanodeMigrateStatus is the status of migrating a datanode.



_Appears in:_
- [DatanodeStatus](#datanodestatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `nodeId` _integer_ | NodeID is the GreptimeDB datanode node ID being migrated. |  |  |
| `procedureId` _string_ | ProcedureID is the ID of the migrate procedure submitted to metasrv. |  |  |


#### DatanodeSpec



DatanodeSpec is the specification for datanode component.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | The number of replicas of the components. |  | Minimum: 0 <br /> |
| `config` _string_ | The content of the configuration file of the component in TOML format. |  |  |
| `template` _[PodTemplateSpec](#podtemplatespec)_ | Template defines the pod template for the component, if not specified, the pod template will use the default value. |  |  |
| `logging` _[LoggingSpec](#loggingspec)_ | Logging defines the logging configuration for the component. |  |  |
| `tracing` _[TracingSpec](#tracingspec)_ | Tracing defines the tracing configuration for the component. |  |  |
| `name` _string_ | Name is the name of the datanode. |  |  |
| `rpcPort` _integer_ | RPCPort is the gRPC port of the datanode. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `httpPort` _integer_ | HTTPPort is the HTTP port of the datanode. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `storage` _[DatanodeStorageSpec](#datanodestoragespec)_ | Storage is the default file storage of the datanode. For example, WAL, cache, index etc. |  |  |
| `rollingUpdate` _[RollingUpdateStatefulSetStrategy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#rollingupdatestatefulsetstrategy-v1-apps)_ | RollingUpdate is the StatefulSet rolling update configuration.<br />We always use the `RollingUpdate` strategy. |  |  |
| `startNodeID` _integer_ | StartNodeID is the start node id of the datanode. |  |  |
| `migrateRegionBeforeTermination` _[MigrateRegionBeforeTerminationSpec](#migrateregionbeforeterminationspec)_ | MigrateRegionBeforeTermination configures leader region migration off the<br />datanode before scale-down or rolling update. |  |  |
| `remoteCache` _[RemoteCacheSpec](#remotecachespec)_ | RemoteCache configures the enterprise experimental_remote_cache plugin for<br />datanode instances. It is enabled by default when spec.cacheServer is<br />configured and enabled. |  |  |


#### DatanodeStatus



DatanodeStatus is the status of datanode node.



_Appears in:_
- [GreptimeDBClusterStatus](#greptimedbclusterstatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | Replicas is the number of replicas of the datanode. |  |  |
| `readyReplicas` _integer_ | ReadyReplicas is the number of ready replicas of the datanode. |  |  |
| `migrating` _[DatanodeMigrateStatus](#datanodemigratestatus) array_ | Migrating lists the datanodes that are currently being migrated, plus any<br />nodes whose migrate already completed during the current scale-down. The<br />completed entries (status Done) are kept so a multi-node scale-down does<br />not resubmit a migrate for a node it has already migrated; they are cleared<br />once the operation finishes. |  |  |
| `migrateFailures` _integer_ | MigrateFailures counts consecutive migrate failures for the current migrate<br />operation. It drives the retry backoff and is persisted so the backoff<br />survives an operator restart. It resets to zero once a node migrates. |  |  |
| `migrateRetryAt` _[Time](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#time-v1-meta)_ | MigrateRetryAt is the earliest time the next migrate submission is allowed.<br />It is persisted so the backoff deadline survives an operator restart and<br />holds even when a status write immediately re-enqueues the cluster. |  |  |
| `migrateRegion` _[DatanodeMigrateRegion](#datanodemigrateregion)_ | MigrateRegion is the progress of a Rotate-policy region migration. It is<br />set while a rolling upgrade with a temp datanode group is in progress. |  |  |
| `maintenanceMode` _boolean_ | MaintenanceMode records whether the operator has enabled metasrv<br />maintenance mode for an in-progress datanode rolling update. It is<br />persisted so a restarted operator can turn maintenance mode off again. |  |  |


#### DatanodeStorageSpec



DatanodeStorageSpec defines the storage specification for the datanode.



_Appears in:_
- [DatanodeSpec](#datanodespec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `dataHome` _string_ | DataHome is the home directory of the data. |  |  |
| `fs` _[FileStorage](#filestorage)_ | FileStorage is the file storage configuration. |  |  |


#### EtcdStorage



EtcdStorage is the specification for etcd storage for meta.



_Appears in:_
- [BackendStorage](#backendstorage)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `endpoints` _string array_ | The endpoints of the etcd cluster. |  |  |
| `enableCheckEtcdService` _boolean_ | EnableCheckEtcdService indicates whether to check etcd cluster health when starting meta. |  |  |
| `storeKeyPrefix` _string_ | StoreKeyPrefix is the prefix of the key in the etcd. We can use it to isolate the data of different clusters. |  |  |


#### FileStorage



FileStorage defines the file storage specification. It is used to generate the PVC that will be mounted to the container.



_Appears in:_
- [CacheServerStorageSpec](#cacheserverstoragespec)
- [CacheStorage](#cachestorage)
- [DatanodeStorageSpec](#datanodestoragespec)
- [RaftEngineWAL](#raftenginewal)
- [TempDatanodeGroupSpec](#tempdatanodegroupspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `name` _string_ | Name is the name of the PVC that will be created. |  |  |
| `useEmptyDir` _boolean_ | UseEmptyDir is a flag to indicate whether to use an empty dir. If true, the PVC will not be created and the whole storage of datanode will be cleaned up when the datanode restarts. |  |  |
| `storageClassName` _string_ | StorageClassName is the name of the StorageClass to use for the PVC. |  |  |
| `storageSize` _string_ | StorageSize is the size of the storage. |  | Pattern: `(^([+-]?[0-9.]+)([eEinumkKMGTP]*[-+]?[0-9]*)$)` <br /> |
| `mountPath` _string_ | MountPath is the path where the storage will be mounted in the container. |  |  |
| `storageRetainPolicy` _[StorageRetainPolicyType](#storageretainpolicytype)_ | StorageRetainPolicy is the policy of the storage. It can be `Retain` or `Delete`. |  | Enum: [Retain Delete] <br /> |
| `labels` _object (keys:string, values:string)_ | Labels is the labels for the PVC. |  |  |
| `annotations` _object (keys:string, values:string)_ | Annotations is the annotations for the PVC. |  |  |




#### FlownodeSpec



FlownodeSpec is the specification for flownode component.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | The number of replicas of the components. |  | Minimum: 0 <br /> |
| `config` _string_ | The content of the configuration file of the component in TOML format. |  |  |
| `template` _[PodTemplateSpec](#podtemplatespec)_ | Template defines the pod template for the component, if not specified, the pod template will use the default value. |  |  |
| `logging` _[LoggingSpec](#loggingspec)_ | Logging defines the logging configuration for the component. |  |  |
| `tracing` _[TracingSpec](#tracingspec)_ | Tracing defines the tracing configuration for the component. |  |  |
| `rpcPort` _integer_ | The gRPC port of the flownode. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `httpPort` _integer_ | The HTTP port of the flownode. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `rollingUpdate` _[RollingUpdateStatefulSetStrategy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#rollingupdatestatefulsetstrategy-v1-apps)_ | RollingUpdate is the StatefulSet rolling update configuration.<br />We always use the `RollingUpdate` strategy. |  |  |
| `startNodeID` _integer_ | StartNodeID is the start node id of the flownode. |  |  |


#### FlownodeStatus



FlownodeStatus is the status of flownode node.



_Appears in:_
- [GreptimeDBClusterStatus](#greptimedbclusterstatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | Replicas is the number of replicas of the flownode. |  |  |
| `readyReplicas` _integer_ | ReadyReplicas is the number of ready replicas of the flownode. |  |  |


#### FrontendSpec



FrontendSpec is the specification for frontend component.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | The number of replicas of the components. |  | Minimum: 0 <br /> |
| `config` _string_ | The content of the configuration file of the component in TOML format. |  |  |
| `template` _[PodTemplateSpec](#podtemplatespec)_ | Template defines the pod template for the component, if not specified, the pod template will use the default value. |  |  |
| `logging` _[LoggingSpec](#loggingspec)_ | Logging defines the logging configuration for the component. |  |  |
| `tracing` _[TracingSpec](#tracingspec)_ | Tracing defines the tracing configuration for the component. |  |  |
| `name` _string_ | Name is the name of the frontend. |  |  |
| `rpcPort` _integer_ | RPCPort is the gRPC port of the frontend. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `httpPort` _integer_ | HTTPPort is the HTTP port of the frontend. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `httpApiServerPort` _integer_ | HTTPAPIServerPort is the port of the dedicated HTTP API server of the frontend. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `enableHttpApiServer` _boolean_ | EnableHTTPAPIServer indicates whether to enable the dedicated HTTP API server of the frontend. | true |  |
| `mysqlPort` _integer_ | MySQLPort is the MySQL port of the frontend. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `postgreSQLPort` _integer_ | PostgreSQLPort is the PostgreSQL port of the frontend. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `internalPort` _integer_ | InternalPort is the internal gRPC port of the frontend. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `service` _[ServiceSpec](#servicespec)_ | Service is the service configuration of the frontend. |  |  |
| `tls` _[TLSSpec](#tlsspec)_ | TLS is the TLS configuration of the frontend. |  |  |
| `rollingUpdate` _[RollingUpdateDeployment](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#rollingupdatedeployment-v1-apps)_ | RollingUpdate is the rolling update configuration. We always use `RollingUpdate` strategy. |  |  |
| `slowQuery` _[SlowQuery](#slowquery)_ | SlowQuery is the slow query configuration. |  |  |
| `enableObjectStorage` _boolean_ | EnableObjectStorage indicates whether to inject object storage configurations into frontend instances.<br />If true, the object storage configurations from the cluster will be injected into the frontend config.<br />Default to false. |  |  |
| `remoteCache` _[RemoteCacheSpec](#remotecachespec)_ | RemoteCache configures the enterprise experimental_remote_cache plugin for<br />frontend instances. It is disabled by default. |  |  |
| `auditLog` _[AuditLogSpec](#auditlogspec)_ | AuditLog configures audit logging for the frontend<br />This configuration use for GreptimeDB Enterprise, please do not enable it in OSS versions. |  |  |


#### FrontendStatus



FrontendStatus is the status of frontend node.



_Appears in:_
- [GreptimeDBClusterStatus](#greptimedbclusterstatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | Replicas is the number of replicas of the frontend. |  |  |
| `readyReplicas` _integer_ | ReadyReplicas is the number of ready replicas of the frontend. |  |  |


#### GCSStorage



GCSStorage defines the Google GCS storage specification.



_Appears in:_
- [ObjectStorageProviderSpec](#objectstorageproviderspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `bucket` _string_ | The data will be stored in the bucket. |  |  |
| `root` _string_ | The gcs directory path. |  |  |
| `secretName` _string_ | The secret of storing Credentials for gcs service OAuth2 authentication.<br />The secret should contain keys named `service-account-key`.<br />The secret must be the same namespace with the GreptimeDBCluster resource. |  |  |
| `scope` _string_ | The scope for gcs. |  |  |
| `endpoint` _string_ | The endpoint URI of gcs service. |  |  |


#### GreptimeDBCluster



GreptimeDBCluster is the Schema for the greptimedbclusters API



_Appears in:_
- [GreptimeDBClusterList](#greptimedbclusterlist)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `greptime.io/v1alpha1` | | |
| `kind` _string_ | `GreptimeDBCluster` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `spec` _[GreptimeDBClusterSpec](#greptimedbclusterspec)_ | Spec is the specification of the desired state of the GreptimeDBCluster. |  |  |


#### GreptimeDBClusterList



GreptimeDBClusterList contains a list of GreptimeDBCluster





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `greptime.io/v1alpha1` | | |
| `kind` _string_ | `GreptimeDBClusterList` | | |
| `metadata` _[ListMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#listmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `items` _[GreptimeDBCluster](#greptimedbcluster) array_ |  |  |  |


#### GreptimeDBClusterSpec



GreptimeDBClusterSpec defines the desired state of GreptimeDBCluster



_Appears in:_
- [GreptimeDBCluster](#greptimedbcluster)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `base` _[PodTemplateSpec](#podtemplatespec)_ | Base is the base pod template for all components and can be overridden by template of individual component. |  |  |
| `frontend` _[FrontendSpec](#frontendspec)_ | Frontend is the specification of frontend node. |  |  |
| `meta` _[MetaSpec](#metaspec)_ | Meta is the specification of meta node. |  |  |
| `datanode` _[DatanodeSpec](#datanodespec)_ | Datanode is the specification of datanode node. |  |  |
| `datanodeGroups` _[DatanodeSpec](#datanodespec) array_ | DatanodeGroups is a group of datanode statefulsets. |  |  |
| `flownode` _[FlownodeSpec](#flownodespec)_ | Flownode is the specification of flownode node. |  |  |
| `cacheServer` _[CacheServerSpec](#cacheserverspec)_ | CacheServer is the specification of the enterprise cache server component.<br />It is optional and disabled by default; when omitted no cache server<br />resources are created. Configuring it requires spec.objectStorage. |  |  |
| `frontendGroups` _[FrontendSpec](#frontendspec) array_ | FrontendGroups is groups of frontend node. |  |  |
| `httpPort` _integer_ | HTTPPort is the HTTP port of the greptimedb cluster. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `rpcPort` _integer_ | RPCPort is the RPC port of the greptimedb cluster. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `mysqlPort` _integer_ | MySQLPort is the MySQL port of the greptimedb cluster. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `postgreSQLPort` _integer_ | PostgreSQLPort is the PostgreSQL port of the greptimedb cluster. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `prometheusMonitor` _[PrometheusMonitorSpec](#prometheusmonitorspec)_ | PrometheusMonitor is the specification for creating PodMonitor or ServiceMonitor. |  |  |
| `version` _string_ | Version is the version of greptimedb. |  |  |
| `initializer` _[InitializerSpec](#initializerspec)_ | Initializer is the init container to set up components configurations before running the container. |  |  |
| `objectStorage` _[ObjectStorageProviderSpec](#objectstorageproviderspec)_ | ObjectStorageProvider is the storage provider for the greptimedb cluster. |  |  |
| `wal` _[WALProviderSpec](#walproviderspec)_ | WALProvider is the WAL provider for the greptimedb cluster. |  |  |
| `logging` _[LoggingSpec](#loggingspec)_ | The global logging configuration for all components. It can be overridden by the logging configuration of individual component. |  |  |
| `monitoring` _[MonitoringSpec](#monitoringspec)_ | Monitoring is the specification for monitor bootstrapping. It will create a standalone greptimedb instance to monitor the cluster. |  |  |
| `tracing` _[TracingSpec](#tracingspec)_ | The global tracing configuration for all components. It can be overridden by the tracing configuration of individual component. |  |  |
| `configMergeStrategy` _[ConfigMergeStrategy](#configmergestrategy)_ | ConfigMergeStrategy is the strategy for merging the input config with the config that generated by the operator. |  |  |
| `enableIPv6` _boolean_ | EnableIPv6 enables IPv6 support for all components in the cluster.<br />When true, all components will use "[::]:port" as the bind address.<br />When false or omitted, they will use "0.0.0.0:port". | false |  |




#### GreptimeDBStandalone



GreptimeDBStandalone is the Schema for the greptimedbstandalones API



_Appears in:_
- [GreptimeDBStandaloneList](#greptimedbstandalonelist)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `greptime.io/v1alpha1` | | |
| `kind` _string_ | `GreptimeDBStandalone` | | |
| `metadata` _[ObjectMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#objectmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `spec` _[GreptimeDBStandaloneSpec](#greptimedbstandalonespec)_ | Spec is the specification of the desired state of the GreptimeDBStandalone. |  |  |


#### GreptimeDBStandaloneList



GreptimeDBStandaloneList contains a list of GreptimeDBStandalone





| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `apiVersion` _string_ | `greptime.io/v1alpha1` | | |
| `kind` _string_ | `GreptimeDBStandaloneList` | | |
| `metadata` _[ListMeta](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#listmeta-v1-meta)_ | Refer to Kubernetes API documentation for fields of `metadata`. |  |  |
| `items` _[GreptimeDBStandalone](#greptimedbstandalone) array_ |  |  |  |


#### GreptimeDBStandaloneSpec



GreptimeDBStandaloneSpec defines the desired state of GreptimeDBStandalone



_Appears in:_
- [GreptimeDBStandalone](#greptimedbstandalone)
- [MonitoringSpec](#monitoringspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `base` _[PodTemplateSpec](#podtemplatespec)_ | Base is the base pod template for all components and can be overridden by template of individual component. |  |  |
| `service` _[ServiceSpec](#servicespec)_ | Service is the service configuration of greptimedb. |  |  |
| `tls` _[TLSSpec](#tlsspec)_ | The TLS configurations of the greptimedb. |  |  |
| `httpPort` _integer_ | HTTPPort is the port of the greptimedb http service. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `httpApiServerPort` _integer_ | HTTPAPIServerPort is the port of the dedicated HTTP API server of the greptimedb. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `enableHttpApiServer` _boolean_ | EnableHTTPAPIServer indicates whether to enable the dedicated HTTP API server of the greptimedb. | true |  |
| `rpcPort` _integer_ | RPCPort is the port of the greptimedb rpc service. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `mysqlPort` _integer_ | MySQLPort is the port of the greptimedb mysql service. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `postgreSQLPort` _integer_ | PostgreSQLPort is the port of the greptimedb postgresql service. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `prometheusMonitor` _[PrometheusMonitorSpec](#prometheusmonitorspec)_ | PrometheusMonitor is the specification for creating PodMonitor or ServiceMonitor. |  |  |
| `version` _string_ | Version is the version of the greptimedb. |  |  |
| `replicas` _integer_ | The number of replicas of the standalone. |  | Enum: [0 1] <br /> |
| `initializer` _[InitializerSpec](#initializerspec)_ | Initializer is the init container to set up components configurations before running the container. |  |  |
| `objectStorage` _[ObjectStorageProviderSpec](#objectstorageproviderspec)_ | ObjectStorageProvider is the storage provider for the greptimedb cluster. |  |  |
| `datanodeStorage` _[DatanodeStorageSpec](#datanodestoragespec)_ | DatanodeStorage is the default file storage of the datanode. For example, WAL, cache, index etc. |  |  |
| `wal` _[WALProviderSpec](#walproviderspec)_ | WALProvider is the WAL provider for the greptimedb cluster. |  |  |
| `config` _string_ | The content of the configuration file of the component in TOML format. |  |  |
| `logging` _[LoggingSpec](#loggingspec)_ | Logging defines the logging configuration for the component. |  |  |
| `rollingUpdate` _[RollingUpdateStatefulSetStrategy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#rollingupdatestatefulsetstrategy-v1-apps)_ | RollingUpdate is the rolling update configuration. We always use `RollingUpdate` strategy. |  |  |
| `slowQuery` _[SlowQuery](#slowquery)_ | SlowQuery is the slow query configuration. |  |  |
| `tracing` _[TracingSpec](#tracingspec)_ | Tracing defines the tracing configuration for the component. |  |  |
| `configMergeStrategy` _[ConfigMergeStrategy](#configmergestrategy)_ | ConfigMergeStrategy is the strategy for merging the input config with the config that generated by the operator. |  |  |
| `enableIPv6` _boolean_ | EnableIPv6 enables IPv6 support for the standalone instance.<br />When true, all components will use "[::]:port" as the bind address.<br />When false or omitted, they will use "0.0.0.0:port". | false |  |




#### InitializerSpec



InitializerSpec is the init container to set up components configurations before running the container.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `image` _string_ | The image of the initializer. |  |  |


#### KafkaSASL



KafkaSASL is the SASL authentication configuration for Kafka remote WAL.



_Appears in:_
- [KafkaWAL](#kafkawal)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `type` _string_ | Type is the SASL mechanism, such as PLAIN, SCRAM-SHA-256, or SCRAM-SHA-512. |  | Enum: [PLAIN SCRAM-SHA-256 SCRAM-SHA-512] <br /> |
| `username` _string_ | Username is the SASL username. If SecretRef is set, the username from the Secret is used instead. |  |  |
| `password` _string_ | Password is the SASL password. If SecretRef is set, the password from the Secret is used instead. |  |  |
| `secretRef` _[KafkaSASLSecretRef](#kafkasaslsecretref)_ | SecretRef is the reference to the Secret that stores the SASL username and password. |  |  |


#### KafkaSASLSecretRef



KafkaSASLSecretRef is the reference to the Secret that stores Kafka SASL credentials.



_Appears in:_
- [KafkaSASL](#kafkasasl)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `name` _string_ | Name is the name of the Secret. |  |  |
| `usernameKey` _string_ | UsernameKey is the key of the SASL username in the Secret. |  |  |
| `passwordKey` _string_ | PasswordKey is the key of the SASL password in the Secret. |  |  |


#### KafkaTLS



KafkaTLS is the TLS configuration for Kafka remote WAL.



_Appears in:_
- [KafkaWAL](#kafkawal)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `serverCaCertPath` _string_ | ServerCACertPath is the path to the server CA certificate. |  |  |
| `clientCertPath` _string_ | ClientCertPath is the path to the client certificate for mTLS. |  |  |
| `clientKeyPath` _string_ | ClientKeyPath is the path to the client private key for mTLS. |  |  |


#### KafkaWAL



KafkaWAL is the specification for Kafka remote WAL.



_Appears in:_
- [WALProviderSpec](#walproviderspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `brokerEndpoints` _string array_ | BrokerEndpoints is the list of Kafka broker endpoints. |  |  |
| `sasl` _[KafkaSASL](#kafkasasl)_ | SASL is the SASL authentication configuration for Kafka remote WAL. |  |  |
| `tls` _[KafkaTLS](#kafkatls)_ | TLS is the TLS configuration for Kafka remote WAL. |  |  |


#### LogFormat

_Underlying type:_ _string_





_Appears in:_
- [LoggingSpec](#loggingspec)

| Field | Description |
| --- | --- |
| `json` | LogFormatJSON is the `json` format of the logging.<br /> |
| `text` | LogFormatText is the `text` format of the logging.<br /> |


#### LogPipeline



LogPipeline is the specification for log pipeline.



_Appears in:_
- [LogsCollectionSpec](#logscollectionspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `data` _string_ | The content of the pipeline configuration file in YAML format. |  |  |


#### LoggingLevel

_Underlying type:_ _string_

LoggingLevel is the level of the logging.



_Appears in:_
- [LoggingSpec](#loggingspec)

| Field | Description |
| --- | --- |
| `info` | LoggingLevelInfo is the `info` level of the logging.<br /> |
| `error` | LoggingLevelError is the `error` level of the logging.<br /> |
| `warn` | LoggingLevelWarn is the `warn` level of the logging.<br /> |
| `debug` | LoggingLevelDebug is the `debug` level of the logging.<br /> |


#### LoggingSpec



LoggingSpec defines the logging configuration for the component.



_Appears in:_
- [CacheServerSpec](#cacheserverspec)
- [ComponentSpec](#componentspec)
- [DatanodeSpec](#datanodespec)
- [FlownodeSpec](#flownodespec)
- [FrontendSpec](#frontendspec)
- [GreptimeDBClusterSpec](#greptimedbclusterspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)
- [MetaSpec](#metaspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `level` _[LoggingLevel](#logginglevel)_ | Level is the level of the logging. |  | Enum: [info error warn debug] <br /> |
| `filters` _string array_ | Filters is the filters of the logging.<br />User can use [EnvFilter](https://docs.rs/tracing-subscriber/latest/tracing_subscriber/filter/struct.EnvFilter.html) to filter the logging.<br />We can use `target[span\{field=value\}]=level` to filter the logging by target and span field.<br />For example, "mito2=debug" will filter the logging of target `mito2` to `debug` level. |  |  |
| `logsDir` _string_ | LogsDir is the directory path of the logs. |  |  |
| `persistentWithData` _boolean_ | PersistentWithData indicates whether to persist the log with the datanode data storage. It **ONLY** works for the datanode component.<br />If false, the log will be stored in ephemeral storage. |  |  |
| `onlyLogToStdout` _boolean_ | OnlyLogToStdout indicates whether to only log to stdout. If true, file logging is<br />disabled (mapped to `enable_file_logging = false`) even if logsDir/storage is configured. |  |  |
| `format` _[LogFormat](#logformat)_ | Format is the format of the logging. |  | Enum: [json text] <br /> |
| `maxLogFiles` _integer_ | MaxLogFiles is the maximum number of log files to retain. |  | Minimum: 0 <br /> |
| `maxLogDirSize` _string_ | MaxLogDirSize is the maximum total size of managed log files in the log directory.<br />Old closed log files are removed before writing when necessary. Set to `0B` to disable. |  | Pattern: `^[0-9]+(\.[0-9]+)?(B\|[KMGTP](B\|iB)?)?$` <br /> |


#### LogsCollectionSpec



LogsCollectionSpec is the specification for cluster logs collection.



_Appears in:_
- [MonitoringSpec](#monitoringspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `pipeline` _[LogPipeline](#logpipeline)_ | The specification of the log pipeline. |  |  |


#### MainContainerSpec



MainContainerSpec describes the specification of the main container of a pod.
Most of the fields of MainContainerSpec are from 'corev1.Container'.



_Appears in:_
- [PodTemplateSpec](#podtemplatespec)
- [TempDatanodeGroupSpec](#tempdatanodegroupspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `image` _string_ | The main container image name of the component. |  |  |
| `resources` _[ResourceRequirements](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#resourcerequirements-v1-core)_ | The resource requirements of the main container. |  |  |
| `command` _string array_ | Entrypoint array. Not executed within a shell.<br />The container image's ENTRYPOINT is used if this is not provided.<br />Variable references `$(VAR_NAME)` are expanded using the container's environment. If a variable<br />cannot be resolved, the reference in the input string will be unchanged. Double `$$` are reduced<br />to a single `$`, which allows for escaping the `$(VAR_NAME)` syntax: i.e. `$$(VAR_NAME)` will<br />produce the string literal `$(VAR_NAME)`. Escaped references will never be expanded, regardless<br />of whether the variable exists or not. Cannot be updated.<br />More info: `https://kubernetes.io/docs/tasks/inject-data-application/define-command-argument-container/#running-a-command-in-a-shell`<br />Command field is from `corev1.Container.Command`. |  |  |
| `args` _string array_ | Arguments to the entrypoint.<br />The container image's CMD is used if this is not provided.<br />Variable references `$(VAR_NAME)` are expanded using the container's environment. If a variable<br />cannot be resolved, the reference in the input string will be unchanged. Double `$$` are reduced<br />to a single `$`, which allows for escaping the `$(VAR_NAME)` syntax: i.e. `$$(VAR_NAME)` will<br />produce the string literal `$(VAR_NAME)`. Escaped references will never be expanded, regardless<br />of whether the variable exists or not. Cannot be updated.<br />More info: `https://kubernetes.io/docs/tasks/inject-data-application/define-command-argument-container/#running-a-command-in-a-shell`<br />Args field is from `corev1.Container.Args`. |  |  |
| `extraArgs` _string array_ | ExtraArgs specifies additional command-line arguments for the container entrypoint.<br />These arguments will be appended to the default command line. |  |  |
| `workingDir` _string_ | Container's working directory.<br />If not specified, the container runtime's default will be used, which<br />might be configured in the container image.<br />Cannot be updated.<br />WorkingDir field is from `corev1.Container.WorkingDir`. |  |  |
| `env` _[EnvVar](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#envvar-v1-core) array_ | List of environment variables to set in the container.<br />Cannot be updated.<br />Env field is from `corev1.Container.Env`. |  |  |
| `envFrom` _[EnvFromSource](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#envfromsource-v1-core) array_ | EnvFromSource represents the source of a set of ConfigMaps or Secrets.<br />EnvFrom field is from `corev1.Container.EnvFrom`. |  |  |
| `livenessProbe` _[Probe](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#probe-v1-core)_ | Periodic probe of container liveness.<br />Container will be restarted if the probe fails.<br />More info: `https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle#container-probes`<br />LivenessProbe field is from `corev1.Container.LivenessProbe`. |  |  |
| `readinessProbe` _[Probe](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#probe-v1-core)_ | Periodic probe of container service readiness.<br />Container will be removed from service endpoints if the probe fails.<br />ReadinessProbe field is from `corev1.Container.LivenessProbe`.<br />More info: `https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle#container-probes` |  |  |
| `startupProbe` _[Probe](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#probe-v1-core)_ | StartupProbe indicates that the Pod has successfully initialized.<br />If specified, no other probes are executed until this completes successfully.<br />If this probe fails, the Pod will be restarted, just as if the livenessProbe failed.<br />This can be used to provide different probe parameters at the beginning of a Pod's lifecycle,<br />when it might take a long time to load data or warm a cache, than during steady-state operation.<br />This cannot be updated.<br />More info: https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle#container-probes |  |  |
| `lifecycle` _[Lifecycle](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#lifecycle-v1-core)_ | Actions that the management system should take in response to container lifecycle events.<br />Cannot be updated.<br />Lifecycle field is from `corev1.Container.Lifecycle`. |  |  |
| `imagePullPolicy` _[PullPolicy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#pullpolicy-v1-core)_ | Image pull policy.<br />One of `Always`, `Never`, `IfNotPresent`.<br />Defaults to `Always` if `:latest` tag is specified, or IfNotPresent otherwise.<br />Cannot be updated.<br />More info: `https://kubernetes.io/docs/concepts/containers/images#updating-images`<br />ImagePullPolicy field is from `corev1.Container.ImagePullPolicy`. |  |  |
| `volumeMounts` _[VolumeMount](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#volumemount-v1-core) array_ | Pod volumes to mount into the container's filesystem.<br />Cannot be updated. |  |  |
| `securityContext` _[SecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#securitycontext-v1-core)_ | SecurityContext holds container-level security attributes and common settings. |  |  |


#### MetaSpec



MetaSpec is the specification for meta component.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | The number of replicas of the components. |  | Minimum: 0 <br /> |
| `config` _string_ | The content of the configuration file of the component in TOML format. |  |  |
| `template` _[PodTemplateSpec](#podtemplatespec)_ | Template defines the pod template for the component, if not specified, the pod template will use the default value. |  |  |
| `logging` _[LoggingSpec](#loggingspec)_ | Logging defines the logging configuration for the component. |  |  |
| `tracing` _[TracingSpec](#tracingspec)_ | Tracing defines the tracing configuration for the component. |  |  |
| `rpcPort` _integer_ | RPCPort is the gRPC port of the meta. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `httpPort` _integer_ | HTTPPort is the HTTP port of the meta. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `backendStorage` _[BackendStorage](#backendstorage)_ | BackendStorage is the specification for the backend storage for meta. |  |  |
| `enableRegionFailover` _boolean_ | EnableRegionFailover indicates whether to enable region failover. |  |  |
| `rollingUpdate` _[RollingUpdateDeployment](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#rollingupdatedeployment-v1-apps)_ | RollingUpdate is the rolling update configuration. We always use `RollingUpdate` strategy. |  |  |


#### MetaStatus



MetaStatus is the status of meta node.



_Appears in:_
- [GreptimeDBClusterStatus](#greptimedbclusterstatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `replicas` _integer_ | Replicas is the number of replicas of the meta. |  |  |
| `readyReplicas` _integer_ | ReadyReplicas is the number of ready replicas of the meta. |  |  |
| `maintenanceMode` _boolean_ | MaintenanceMode is the maintenance mode of the meta. |  |  |


#### MigrateRegionBeforeTerminationSpec



MigrateRegionBeforeTerminationSpec configures leader region migration off a
datanode before it is removed by a scale-down or restarted by a rolling update.



_Appears in:_
- [DatanodeSpec](#datanodespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled indicates whether to migrate leader regions off a datanode before<br />it is removed by a scale-down or before its pod is restarted by a rolling<br />update. It requires GreptimeDB >= v1.4.0 and is disabled by default. |  |  |
| `policy` _[MigrateRegionPolicy](#migrateregionpolicy)_ | Policy defines how leader regions are placed when migrating. Rotate<br />(default) pins regions to the temp datanode group for a rolling upgrade;<br />Scatter submits the migrate without a pinned target and lets metasrv decide<br />the destination. Rotate deletes the temp group after migrating its leaders,<br />so cleaning up the temp group's follower replicas requires<br />meta.enableRegionFailover. |  | Enum: [scatter rotate] <br /> |
| `tempGroup` _[TempDatanodeGroupSpec](#tempdatanodegroupspec)_ | TempGroup configures the temporary datanode group used by the Rotate policy.<br />The operator creates and manages the temp group automatically and there is<br />no need to add it to datanodeGroups. The temp group always runs a single<br />replica. It is optional and may be omitted; its pod template and file<br />storage default to the formal datanode's and can be overridden per-field. |  |  |


#### MigrateRegionPolicy

_Underlying type:_ _string_

MigrateRegionPolicy defines how leader regions are placed when migrating
them off a datanode.



_Appears in:_
- [DatanodeMigrateRegion](#datanodemigrateregion)
- [MigrateRegionBeforeTerminationSpec](#migrateregionbeforeterminationspec)

| Field | Description |
| --- | --- |
| `scatter` | MigrateRegionPolicyScatter submits the migrate without a pinned target, so<br />metasrv decides where to place the migrated regions.<br /> |
| `rotate` | MigrateRegionPolicyRotate pins the migrated regions to the temp datanode<br />group so they can be rotated across nodes during a rolling upgrade. This<br />is the default policy.<br /> |


#### MonitoringSpec



MonitoringSpec is the specification for monitor bootstrapping. It will create a standalone greptimedb instance to monitor the cluster.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled indicates whether to enable the monitoring service. |  |  |
| `ttl` _string_ | TTL is the default retention time for monitoring data, default to `30d`. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h\|d))+$` <br /> |
| `standalone` _[GreptimeDBStandaloneSpec](#greptimedbstandalonespec)_ | The specification of the standalone greptimedb instance. |  |  |
| `logsCollection` _[LogsCollectionSpec](#logscollectionspec)_ | The specification of cluster logs collection. |  |  |
| `vector` _[VectorSpec](#vectorspec)_ | The specification of the vector instance. |  |  |


#### MonitoringStatus



MonitoringStatus is the status of the monitoring service.



_Appears in:_
- [GreptimeDBClusterStatus](#greptimedbclusterstatus)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `internalDNSName` _string_ | InternalDNSName is the internal DNS name of the monitoring service. For example, 'mycluster-standalone-monitor.default.svc.cluster.local'. |  |  |


#### MySQLStorage



MySQLStorage is the specification for MySQL storage for meta.



_Appears in:_
- [BackendStorage](#backendstorage)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `host` _string_ | Host is the host of the MySQL database. |  |  |
| `port` _integer_ | Port is the port of the MySQL database. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `credentialsSecretName` _string_ | CredentialsSecretName is the name of the secret that contains the credentials for the MySQL database.<br />The secret must be in the same namespace with the greptime resource.<br />The secret must contain keys named `username` and `password`. |  |  |
| `database` _string_ | Database is the name of the MySQL database. |  |  |
| `table` _string_ | Table is the name of the MySQL table. |  |  |


#### OSSStorage



OSSStorage defines the Aliyun OSS storage specification.



_Appears in:_
- [ObjectStorageProviderSpec](#objectstorageproviderspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `bucket` _string_ | The data will be stored in the bucket. |  |  |
| `region` _string_ | The region of the bucket. |  |  |
| `secretName` _string_ | The secret of storing the credentials of access key id and access key secret.<br />The secret should contain keys named `access-key-id` and `access-key-secret`.<br />The secret must be the same namespace with the GreptimeDBCluster resource. |  |  |
| `root` _string_ | The OSS directory path. |  |  |
| `endpoint` _string_ | The endpoint of the bucket. |  |  |




#### ObjectStorageProviderSpec



ObjectStorageProviderSpec defines the object storage provider for the cluster. The data will be stored in the storage.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `s3` _[S3Storage](#s3storage)_ | S3 is the AWS S3 storage configuration. |  |  |
| `oss` _[OSSStorage](#ossstorage)_ | OSS is the Aliyun OSS storage configuration. |  |  |
| `gcs` _[GCSStorage](#gcsstorage)_ | GCS is the Google cloud storage configuration. |  |  |
| `azblob` _[AZBlobStorage](#azblobstorage)_ | AZBlob is the Azure Blob storage configuration. |  |  |
| `cache` _[CacheStorage](#cachestorage)_ | Cache is the cache storage configuration for object storage. |  |  |


#### Phase

_Underlying type:_ _string_

Phase define the phase of the cluster or standalone.



_Appears in:_
- [GreptimeDBClusterStatus](#greptimedbclusterstatus)
- [GreptimeDBStandaloneStatus](#greptimedbstandalonestatus)

| Field | Description |
| --- | --- |
| `Starting` | PhaseStarting means the controller start to create cluster or standalone.<br /> |
| `Running` | PhaseRunning means all the components of cluster or standalone is ready.<br /> |
| `Updating` | PhaseUpdating means the cluster or standalone is updating.<br /> |
| `Error` | PhaseError means some kind of error happen in reconcile.<br /> |
| `Terminating` | PhaseTerminating means the cluster or standalone is terminating.<br /> |


#### PodTemplateSpec



PodTemplateSpec defines the template for a pod of cluster.



_Appears in:_
- [CacheServerSpec](#cacheserverspec)
- [ComponentSpec](#componentspec)
- [DatanodeSpec](#datanodespec)
- [FlownodeSpec](#flownodespec)
- [FrontendSpec](#frontendspec)
- [GreptimeDBClusterSpec](#greptimedbclusterspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)
- [MetaSpec](#metaspec)
- [TempDatanodeGroupSpec](#tempdatanodegroupspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `annotations` _object (keys:string, values:string)_ | The annotations to be created to the pod. |  |  |
| `labels` _object (keys:string, values:string)_ | The labels to be created to the pod. |  |  |
| `main` _[MainContainerSpec](#maincontainerspec)_ | MainContainer defines the specification of the main container of the pod. |  |  |
| `nodeSelector` _object (keys:string, values:string)_ | NodeSelector is a selector which must be true for the pod to fit on a node.<br />Selector which must match a node's labels for the pod to be scheduled on that node.<br />More info: `https://kubernetes.io/docs/concepts/configuration/assign-pod-node/`<br />NodeSelector field is from `corev1.PodSpec.NodeSelector`. |  |  |
| `initContainers` _[Container](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#container-v1-core) array_ | List of initialization containers belonging to the pod.<br />Init containers are executed in order prior to containers being started. If any<br />init container fails, the pod is considered to have failed and is handled according<br />to its restartPolicy. The name for an init container or normal container must be<br />unique among all containers.<br />Init containers may not have Lifecycle actions, Readiness probes, Liveness probes, or Startup probes.<br />The resourceRequirements of an init container are taken into account during scheduling<br />by finding the highest request/limit for each resource type, and then using the max of<br />that value or the sum of the normal containers. Limits are applied to init containers<br />in a similar fashion.<br />Init containers cannot currently be added or removed.<br />Cannot be updated.<br />More info: `https://kubernetes.io/docs/concepts/workloads/pods/init-containers/`<br />InitContainers field is from `corev1.PodSpec.InitContainers`. |  |  |
| `restartPolicy` _[RestartPolicy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#restartpolicy-v1-core)_ | Restart policy for all containers within the pod.<br />One of `Always`, `OnFailure`, `Never`.<br />Default to `Always`.<br />More info: `https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#restart-policy`<br />RestartPolicy field is from `corev1.PodSpec.RestartPolicy`. |  |  |
| `terminationGracePeriodSeconds` _integer_ | Optional duration in seconds the pod needs to terminate gracefully. May be decreased in delete request.<br />Value must be non-negative integer. The value zero indicates stop immediately via<br />the kill signal (no opportunity to shut down).<br />If this value is nil, the default grace period will be used instead.<br />The grace period is the duration in seconds after the processes running in the pod are sent<br />a termination signal and the time when the processes are forcibly halted with a kill signal.<br />Set this value longer than the expected cleanup time for your process.<br />Defaults to 30 seconds.<br />TerminationGracePeriodSeconds field is from `corev1.PodSpec.TerminationGracePeriodSeconds`. |  |  |
| `activeDeadlineSeconds` _integer_ | Optional duration in seconds the pod may be active on the node relative to<br />StartTime before the system will actively try to mark it failed and kill associated containers.<br />Value must be a positive integer.<br />ActiveDeadlineSeconds field is from `corev1.PodSpec.ActiveDeadlineSeconds`. |  |  |
| `dnsPolicy` _[DNSPolicy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#dnspolicy-v1-core)_ | Set DNS policy for the pod.<br />Defaults to `ClusterFirst`.<br />Valid values are `ClusterFirstWithHostNet`, `ClusterFirst`, `Default` or `None`.<br />DNS parameters given in DNSConfig will be merged with the policy selected with DNSPolicy.<br />To have DNS options set along with hostNetwork, you have to specify DNS policy<br />explicitly to `ClusterFirstWithHostNet`.<br />DNSPolicy field is from `corev1.PodSpec.DNSPolicy`. |  |  |
| `serviceAccountName` _string_ | ServiceAccountName is the name of the ServiceAccount to use to run this pod.<br />More info: `https://kubernetes.io/docs/tasks/configure-pod-container/configure-service-account/`<br />ServiceAccountName field is from `corev1.PodSpec.ServiceAccountName`. |  |  |
| `hostNetwork` _boolean_ | Host networking requested for this pod. Use the host's network namespace.<br />If this option is set, the ports that will be used must be specified.<br />Default to `false`.<br />HostNetwork field is from `corev1.PodSpec.HostNetwork`. |  |  |
| `imagePullSecrets` _[LocalObjectReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#localobjectreference-v1-core) array_ | ImagePullSecrets is an optional list of references to secrets in the same namespace to use for pulling any of the images used by this PodSpec.<br />If specified, these secrets will be passed to individual puller implementations for them to use.<br />More info: `https://kubernetes.io/docs/concepts/containers/images#specifying-imagepullsecrets-on-a-pod`<br />ImagePullSecrets field is from `corev1.PodSpec.ImagePullSecrets`. |  |  |
| `affinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#affinity-v1-core)_ | If specified, the pod's scheduling constraints<br />Affinity field is from `corev1.PodSpec.Affinity`. |  |  |
| `tolerations` _[Toleration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#toleration-v1-core) array_ | If specified, the pod's tolerations. |  |  |
| `schedulerName` _string_ | If specified, the pod will be dispatched by specified scheduler.<br />If not specified, the pod will be dispatched by default scheduler.<br />SchedulerName field is from `corev1.PodSpec.SchedulerName`. |  |  |
| `additionalContainers` _[Container](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#container-v1-core) array_ | For most time, there is one main container in a pod(`frontend`/`meta`/`datanode`/`flownode`).<br />If specified, additional containers will be added to the pod as sidecar containers. |  |  |
| `volumes` _[Volume](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#volume-v1-core) array_ | List of volumes that can be mounted by containers belonging to the pod. |  |  |
| `securityContext` _[PodSecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#podsecuritycontext-v1-core)_ | SecurityContext holds pod-level security attributes and common container settings. |  |  |


#### PostgreSQLStorage



PostgreSQLStorage is the specification for PostgreSQL storage for meta.



_Appears in:_
- [BackendStorage](#backendstorage)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `host` _string_ | Host is the host of the PostgreSQL database. |  |  |
| `port` _integer_ | Port is the port of the PostgreSQL database. |  | Maximum: 65535 <br />Minimum: 0 <br /> |
| `credentialsSecretName` _string_ | CredentialsSecretName is the name of the secret that contains the credentials for the PostgreSQL database.<br />The secret must be in the same namespace with the greptime resource.<br />The secret must contain keys named `username` and `password`. |  |  |
| `database` _string_ | Database is the name of the PostgreSQL database. |  |  |
| `table` _string_ | Table is the name of the PostgreSQL table. |  |  |
| `electionLockID` _integer_ | ElectionLockID it the lock id in PostgreSQL for election. |  |  |


#### PrometheusMonitorSpec



PrometheusMonitorSpec defines the PodMonitor configuration.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled indicates whether the PodMonitor is enabled. |  |  |
| `labels` _object (keys:string, values:string)_ | Labels is the labels for the PodMonitor. |  |  |
| `interval` _string_ | Interval is the scape interval for the PodMonitor. |  |  |


#### RaftEngineWAL



RaftEngineWAL is the specification for local WAL that uses raft-engine.



_Appears in:_
- [WALProviderSpec](#walproviderspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `fs` _[FileStorage](#filestorage)_ | FileStorage is the file storage configuration for the raft-engine WAL.<br />If the file storage is not specified, WAL will use DatanodeStorageSpec. |  |  |


#### RemoteCacheSpec



RemoteCacheSpec configures the enterprise experimental_remote_cache plugin
used by datanode and frontend instances to access Cache Servers discovered
through Metasrv.



_Appears in:_
- [DatanodeSpec](#datanodespec)
- [FrontendSpec](#frontendspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enable` _boolean_ | Enable enables the remote cache client plugin. For datanode it defaults<br />to true when spec.cacheServer is configured and enabled; for frontend it<br />defaults to false. |  |  |
| `availabilityZone` _string_ | AvailabilityZone selects Cache Servers in this exact availability zone.<br />It defaults to "" and must match spec.cacheServer.availabilityZone. |  |  |
| `readThrough` _boolean_ | ReadThrough allows datanode query misses to fetch ranges through the<br />Cache Server and populate the cache asynchronously. It only takes effect<br />on datanodes in GreptimeDB Enterprise versions that support it. |  |  |
| `refreshInterval` _string_ | RefreshInterval is how often the client refreshes the same-zone Cache<br />Server list from Metasrv. Defaults to 5s. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h))+$` <br /> |
| `maxStaleness` _string_ | MaxStaleness is the maximum time the old Cache Server list remains usable<br />when refresh fails. It must be greater than RefreshInterval. Defaults to 60s. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h))+$` <br /> |
| `neighborhoodSize` _integer_ | NeighborhoodSize is the maximum number of candidate Cache Servers<br />considered for each routing key. Defaults to 3. |  | Minimum: 1 <br /> |
| `batchSize` _integer_ | BatchSize is the maximum number of slices in one GetItems request, in<br />the range 1 to 64. Defaults to 32. |  | Maximum: 64 <br />Minimum: 1 <br /> |
| `connectTimeout` _string_ | ConnectTimeout is the timeout for establishing a connection to a Cache<br />Server. Defaults to 20ms. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h))+$` <br /> |
| `requestTimeout` _string_ | RequestTimeout is the timeout for a unary RPC or each wait for stream<br />progress. Defaults to 200ms. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h))+$` <br /> |






#### S3Storage



S3Storage defines the S3 storage specification.



_Appears in:_
- [ObjectStorageProviderSpec](#objectstorageproviderspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `bucket` _string_ | The data will be stored in the bucket. |  |  |
| `region` _string_ | The region of the bucket. |  |  |
| `secretName` _string_ | The secret of storing the credentials of access key id and secret access key.<br />The secret should contain keys named `access-key-id` and `secret-access-key`.<br />The secret must be the same namespace with the GreptimeDBCluster resource. |  |  |
| `root` _string_ | The S3 directory path. |  |  |
| `endpoint` _string_ | The endpoint of the bucket. |  |  |
| `enableVirtualHostStyle` _boolean_ | Enable virtual host style so that OpenDAL will send API requests in virtual host style instead of path style.<br />By default, OpenDAL will send API to 'https://s3.us-east-1.amazonaws.com/$\{BUCKET_NAME\}'.<br />If EnableVirtualHostStyle is true, OpenDAL will send API to 'https://$\{BUCKET_NAME\}.s3.us-east-1.amazonaws.com'. |  |  |


#### ServiceSpec



ServiceSpec defines the service configuration for the component.



_Appears in:_
- [FrontendSpec](#frontendspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `type` _[ServiceType](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#servicetype-v1-core)_ | Type is the type of the service. |  |  |
| `annotations` _object (keys:string, values:string)_ | Annotations is the annotations for the service. |  |  |
| `labels` _object (keys:string, values:string)_ | Labels is the labels for the service. |  |  |
| `loadBalancerClass` _string_ | LoadBalancerClass is the class of the load balancer. |  |  |
| `ports` _[ServicePort](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#serviceport-v1-core) array_ | Ports is the list of ports exposed by the service. If not set, the<br />operator generates the default ports based on the component configuration.<br />If set, it completely replaces the default ports, and you need to ensure<br />that targetPort corresponds to the container port. |  |  |


#### SlimPodSpec



SlimPodSpec is a slimmed down version of corev1.PodSpec.
Most of the fields in SlimPodSpec are copied from `corev1.PodSpec`.



_Appears in:_
- [PodTemplateSpec](#podtemplatespec)
- [TempDatanodeGroupSpec](#tempdatanodegroupspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `nodeSelector` _object (keys:string, values:string)_ | NodeSelector is a selector which must be true for the pod to fit on a node.<br />Selector which must match a node's labels for the pod to be scheduled on that node.<br />More info: `https://kubernetes.io/docs/concepts/configuration/assign-pod-node/`<br />NodeSelector field is from `corev1.PodSpec.NodeSelector`. |  |  |
| `initContainers` _[Container](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#container-v1-core) array_ | List of initialization containers belonging to the pod.<br />Init containers are executed in order prior to containers being started. If any<br />init container fails, the pod is considered to have failed and is handled according<br />to its restartPolicy. The name for an init container or normal container must be<br />unique among all containers.<br />Init containers may not have Lifecycle actions, Readiness probes, Liveness probes, or Startup probes.<br />The resourceRequirements of an init container are taken into account during scheduling<br />by finding the highest request/limit for each resource type, and then using the max of<br />that value or the sum of the normal containers. Limits are applied to init containers<br />in a similar fashion.<br />Init containers cannot currently be added or removed.<br />Cannot be updated.<br />More info: `https://kubernetes.io/docs/concepts/workloads/pods/init-containers/`<br />InitContainers field is from `corev1.PodSpec.InitContainers`. |  |  |
| `restartPolicy` _[RestartPolicy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#restartpolicy-v1-core)_ | Restart policy for all containers within the pod.<br />One of `Always`, `OnFailure`, `Never`.<br />Default to `Always`.<br />More info: `https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#restart-policy`<br />RestartPolicy field is from `corev1.PodSpec.RestartPolicy`. |  |  |
| `terminationGracePeriodSeconds` _integer_ | Optional duration in seconds the pod needs to terminate gracefully. May be decreased in delete request.<br />Value must be non-negative integer. The value zero indicates stop immediately via<br />the kill signal (no opportunity to shut down).<br />If this value is nil, the default grace period will be used instead.<br />The grace period is the duration in seconds after the processes running in the pod are sent<br />a termination signal and the time when the processes are forcibly halted with a kill signal.<br />Set this value longer than the expected cleanup time for your process.<br />Defaults to 30 seconds.<br />TerminationGracePeriodSeconds field is from `corev1.PodSpec.TerminationGracePeriodSeconds`. |  |  |
| `activeDeadlineSeconds` _integer_ | Optional duration in seconds the pod may be active on the node relative to<br />StartTime before the system will actively try to mark it failed and kill associated containers.<br />Value must be a positive integer.<br />ActiveDeadlineSeconds field is from `corev1.PodSpec.ActiveDeadlineSeconds`. |  |  |
| `dnsPolicy` _[DNSPolicy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#dnspolicy-v1-core)_ | Set DNS policy for the pod.<br />Defaults to `ClusterFirst`.<br />Valid values are `ClusterFirstWithHostNet`, `ClusterFirst`, `Default` or `None`.<br />DNS parameters given in DNSConfig will be merged with the policy selected with DNSPolicy.<br />To have DNS options set along with hostNetwork, you have to specify DNS policy<br />explicitly to `ClusterFirstWithHostNet`.<br />DNSPolicy field is from `corev1.PodSpec.DNSPolicy`. |  |  |
| `serviceAccountName` _string_ | ServiceAccountName is the name of the ServiceAccount to use to run this pod.<br />More info: `https://kubernetes.io/docs/tasks/configure-pod-container/configure-service-account/`<br />ServiceAccountName field is from `corev1.PodSpec.ServiceAccountName`. |  |  |
| `hostNetwork` _boolean_ | Host networking requested for this pod. Use the host's network namespace.<br />If this option is set, the ports that will be used must be specified.<br />Default to `false`.<br />HostNetwork field is from `corev1.PodSpec.HostNetwork`. |  |  |
| `imagePullSecrets` _[LocalObjectReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#localobjectreference-v1-core) array_ | ImagePullSecrets is an optional list of references to secrets in the same namespace to use for pulling any of the images used by this PodSpec.<br />If specified, these secrets will be passed to individual puller implementations for them to use.<br />More info: `https://kubernetes.io/docs/concepts/containers/images#specifying-imagepullsecrets-on-a-pod`<br />ImagePullSecrets field is from `corev1.PodSpec.ImagePullSecrets`. |  |  |
| `affinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#affinity-v1-core)_ | If specified, the pod's scheduling constraints<br />Affinity field is from `corev1.PodSpec.Affinity`. |  |  |
| `tolerations` _[Toleration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#toleration-v1-core) array_ | If specified, the pod's tolerations. |  |  |
| `schedulerName` _string_ | If specified, the pod will be dispatched by specified scheduler.<br />If not specified, the pod will be dispatched by default scheduler.<br />SchedulerName field is from `corev1.PodSpec.SchedulerName`. |  |  |
| `additionalContainers` _[Container](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#container-v1-core) array_ | For most time, there is one main container in a pod(`frontend`/`meta`/`datanode`/`flownode`).<br />If specified, additional containers will be added to the pod as sidecar containers. |  |  |
| `volumes` _[Volume](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#volume-v1-core) array_ | List of volumes that can be mounted by containers belonging to the pod. |  |  |
| `securityContext` _[PodSecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#podsecuritycontext-v1-core)_ | SecurityContext holds pod-level security attributes and common container settings. |  |  |


#### SlowQuery



SlowQuery defines the slow query configuration.



_Appears in:_
- [FrontendSpec](#frontendspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled indicates whether the slow query is enabled. |  |  |
| `recordType` _[SlowQueryRecordType](#slowqueryrecordtype)_ | RecordType is the type of the slow query record. Default to `system_table`. |  |  |
| `threshold` _string_ | Threshold is the threshold of the slow query. Default to `30s`. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h))+$` <br /> |
| `sampleRatio` _string_ | SampleRatio is the sampling ratio of slow query log. The value should be in the range of (0, 1]. Default to `1.0`. |  | Pattern: `^(0?\.\d+\|1(\.0+)?)$` <br />Type: string <br /> |
| `ttl` _string_ | TTL is the TTL of the slow query log. Default to `90d`. |  | Pattern: `^([0-9]+(\.[0-9]+)?(ns\|us\|µs\|ms\|s\|m\|h\|d))+$` <br /> |


#### SlowQueryRecordType

_Underlying type:_ _string_





_Appears in:_
- [SlowQuery](#slowquery)

| Field | Description |
| --- | --- |
| `system_table` | SlowQueryRecordTypeSystemTable is the type of the slow query record.<br /> |
| `log` | SlowQueryRecordTypeLog is the type of the slow query record.<br /> |


#### StorageRetainPolicyType

_Underlying type:_ _string_

StorageRetainPolicyType is the type of the storage retain policy.



_Appears in:_
- [FileStorage](#filestorage)

| Field | Description |
| --- | --- |
| `Retain` | StorageRetainPolicyTypeRetain is the default options.<br />The storage(PVCs) will be retained when the cluster is deleted.<br /> |
| `Delete` | StorageRetainPolicyTypeDelete specify that the storage will be deleted when the associated StatefulSet delete.<br /> |


#### TLSSpec



TLSSpec defines the TLS configurations for the component.



_Appears in:_
- [FrontendSpec](#frontendspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `secretName` _string_ | SecretName is the name of the secret that contains the TLS certificates.<br />The secret must be in the same namespace with the greptime resource.<br />The secret must contain keys named `tls.crt` and `tls.key`. |  |  |


#### TempDatanodeGroupSpec



TempDatanodeGroupSpec configures the temporary datanode group used by the
Rotate rolling update policy. The group always runs a single replica.



_Appears in:_
- [MigrateRegionBeforeTerminationSpec](#migrateregionbeforeterminationspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `annotations` _object (keys:string, values:string)_ | The annotations to be created to the pod. |  |  |
| `labels` _object (keys:string, values:string)_ | The labels to be created to the pod. |  |  |
| `main` _[MainContainerSpec](#maincontainerspec)_ | MainContainer defines the specification of the main container of the pod. |  |  |
| `nodeSelector` _object (keys:string, values:string)_ | NodeSelector is a selector which must be true for the pod to fit on a node.<br />Selector which must match a node's labels for the pod to be scheduled on that node.<br />More info: `https://kubernetes.io/docs/concepts/configuration/assign-pod-node/`<br />NodeSelector field is from `corev1.PodSpec.NodeSelector`. |  |  |
| `initContainers` _[Container](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#container-v1-core) array_ | List of initialization containers belonging to the pod.<br />Init containers are executed in order prior to containers being started. If any<br />init container fails, the pod is considered to have failed and is handled according<br />to its restartPolicy. The name for an init container or normal container must be<br />unique among all containers.<br />Init containers may not have Lifecycle actions, Readiness probes, Liveness probes, or Startup probes.<br />The resourceRequirements of an init container are taken into account during scheduling<br />by finding the highest request/limit for each resource type, and then using the max of<br />that value or the sum of the normal containers. Limits are applied to init containers<br />in a similar fashion.<br />Init containers cannot currently be added or removed.<br />Cannot be updated.<br />More info: `https://kubernetes.io/docs/concepts/workloads/pods/init-containers/`<br />InitContainers field is from `corev1.PodSpec.InitContainers`. |  |  |
| `restartPolicy` _[RestartPolicy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#restartpolicy-v1-core)_ | Restart policy for all containers within the pod.<br />One of `Always`, `OnFailure`, `Never`.<br />Default to `Always`.<br />More info: `https://kubernetes.io/docs/concepts/workloads/pods/pod-lifecycle/#restart-policy`<br />RestartPolicy field is from `corev1.PodSpec.RestartPolicy`. |  |  |
| `terminationGracePeriodSeconds` _integer_ | Optional duration in seconds the pod needs to terminate gracefully. May be decreased in delete request.<br />Value must be non-negative integer. The value zero indicates stop immediately via<br />the kill signal (no opportunity to shut down).<br />If this value is nil, the default grace period will be used instead.<br />The grace period is the duration in seconds after the processes running in the pod are sent<br />a termination signal and the time when the processes are forcibly halted with a kill signal.<br />Set this value longer than the expected cleanup time for your process.<br />Defaults to 30 seconds.<br />TerminationGracePeriodSeconds field is from `corev1.PodSpec.TerminationGracePeriodSeconds`. |  |  |
| `activeDeadlineSeconds` _integer_ | Optional duration in seconds the pod may be active on the node relative to<br />StartTime before the system will actively try to mark it failed and kill associated containers.<br />Value must be a positive integer.<br />ActiveDeadlineSeconds field is from `corev1.PodSpec.ActiveDeadlineSeconds`. |  |  |
| `dnsPolicy` _[DNSPolicy](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#dnspolicy-v1-core)_ | Set DNS policy for the pod.<br />Defaults to `ClusterFirst`.<br />Valid values are `ClusterFirstWithHostNet`, `ClusterFirst`, `Default` or `None`.<br />DNS parameters given in DNSConfig will be merged with the policy selected with DNSPolicy.<br />To have DNS options set along with hostNetwork, you have to specify DNS policy<br />explicitly to `ClusterFirstWithHostNet`.<br />DNSPolicy field is from `corev1.PodSpec.DNSPolicy`. |  |  |
| `serviceAccountName` _string_ | ServiceAccountName is the name of the ServiceAccount to use to run this pod.<br />More info: `https://kubernetes.io/docs/tasks/configure-pod-container/configure-service-account/`<br />ServiceAccountName field is from `corev1.PodSpec.ServiceAccountName`. |  |  |
| `hostNetwork` _boolean_ | Host networking requested for this pod. Use the host's network namespace.<br />If this option is set, the ports that will be used must be specified.<br />Default to `false`.<br />HostNetwork field is from `corev1.PodSpec.HostNetwork`. |  |  |
| `imagePullSecrets` _[LocalObjectReference](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#localobjectreference-v1-core) array_ | ImagePullSecrets is an optional list of references to secrets in the same namespace to use for pulling any of the images used by this PodSpec.<br />If specified, these secrets will be passed to individual puller implementations for them to use.<br />More info: `https://kubernetes.io/docs/concepts/containers/images#specifying-imagepullsecrets-on-a-pod`<br />ImagePullSecrets field is from `corev1.PodSpec.ImagePullSecrets`. |  |  |
| `affinity` _[Affinity](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#affinity-v1-core)_ | If specified, the pod's scheduling constraints<br />Affinity field is from `corev1.PodSpec.Affinity`. |  |  |
| `tolerations` _[Toleration](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#toleration-v1-core) array_ | If specified, the pod's tolerations. |  |  |
| `schedulerName` _string_ | If specified, the pod will be dispatched by specified scheduler.<br />If not specified, the pod will be dispatched by default scheduler.<br />SchedulerName field is from `corev1.PodSpec.SchedulerName`. |  |  |
| `additionalContainers` _[Container](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#container-v1-core) array_ | For most time, there is one main container in a pod(`frontend`/`meta`/`datanode`/`flownode`).<br />If specified, additional containers will be added to the pod as sidecar containers. |  |  |
| `volumes` _[Volume](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#volume-v1-core) array_ | List of volumes that can be mounted by containers belonging to the pod. |  |  |
| `securityContext` _[PodSecurityContext](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#podsecuritycontext-v1-core)_ | SecurityContext holds pod-level security attributes and common container settings. |  |  |
| `fs` _[FileStorage](#filestorage)_ | FileStorage configures the file storage of the temporary datanode. If not<br />set, the formal datanode's file storage is reused. The temp group's PVCs<br />follow the resolved storageRetainPolicy (default Retain), inherited from<br />the formal datanode unless overridden here. |  |  |


#### TracingSpec



TracingSpec defines the tracing configuration for the component.



_Appears in:_
- [CacheServerSpec](#cacheserverspec)
- [ComponentSpec](#componentspec)
- [DatanodeSpec](#datanodespec)
- [FlownodeSpec](#flownodespec)
- [FrontendSpec](#frontendspec)
- [GreptimeDBClusterSpec](#greptimedbclusterspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)
- [MetaSpec](#metaspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `enabled` _boolean_ | Enabled indicates whether to enable OTLP tracing. |  |  |
| `endpoint` _string_ | Endpoint it the OTLP tracing endpoint. |  |  |
| `sampleRatio` _string_ | SampleRatio is the percentage of tracing will be sampled and exported.<br />Valid range `[0, 1]`, 1 means all traces are sampled, 0 means all traces are not sampled, the default value is 1. |  |  |
| `headers` _object (keys:string, values:string)_ | Headers are additional HTTP headers to add to OTLP HTTP requests.<br />Only used when protocol is HTTP. |  |  |
| `exportProtocol` _string_ | ExportProtocol is the OTLP tracing export protocol. Can be `grpc`/`http`. |  | Enum: [grpc http] <br /> |


#### VectorSpec



VectorSpec is the specification for vector instance.



_Appears in:_
- [MonitoringSpec](#monitoringspec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `image` _string_ | The image of the vector instance. |  |  |
| `resources` _[ResourceRequirements](https://kubernetes.io/docs/reference/generated/kubernetes-api/v/#resourcerequirements-v1-core)_ | The resources of the vector instance. |  |  |
| `maxReadBytes` _integer_ | MaxReadBytes is the maximum number of bytes to read from a single log file<br />before switching to the next file. Defaults to 1 MiB. |  | Minimum: 1 <br /> |


#### WALProviderSpec



WALProviderSpec defines the WAL provider for the cluster.



_Appears in:_
- [GreptimeDBClusterSpec](#greptimedbclusterspec)
- [GreptimeDBStandaloneSpec](#greptimedbstandalonespec)

| Field | Description | Default | Validation |
| --- | --- | --- | --- |
| `raftEngine` _[RaftEngineWAL](#raftenginewal)_ | RaftEngineWAL is the specification for local WAL that uses raft-engine. |  |  |
| `kafka` _[KafkaWAL](#kafkawal)_ | KafkaWAL is the specification for remote WAL that uses Kafka. |  |  |


