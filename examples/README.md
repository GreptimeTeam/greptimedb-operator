# Examples of Using the GreptimeDB Operator

## OSS Version

### Cluster

The following examples suppose that you have installed the etcd cluster in the `etcd` namespace with the service endpoint `etcd.etcd-cluster.svc.cluster.local:2379`.

- [Basic](./cluster/basic/cluster.yaml): Create a basic GreptimeDB cluster.
- [S3](./cluster/s3/cluster.yaml): Create a GreptimeDB cluster with S3 storage.
- [GCS](./cluster/gcs/cluster.yaml): Create a GreptimeDB cluster with Google GCS storage.
- [OSS](./cluster/oss/cluster.yaml): Create a GreptimeDB cluster with Aliyun OSS storage.
- [AZBlob](./cluster/azblob/cluster.yaml): Create a GreptimeDB cluster with Azure Blob storage.
- [Flownode](./cluster/flownode/cluster.yaml): Create a GreptimeDB cluster with `flownode` enabled. By adding the `flownode` configuration, you can use [continuous aggregation](https://docs.greptime.com/user-guide/flow-computation/overview) in the GreptimeDB cluster.
- [TLS Service](./cluster/tls-service/cluster.yaml): Create a GreptimeDB cluster with TLS service.
- [Prometheus Monitoring](./cluster/prometheus-monitor/cluster.yaml): Create a GreptimeDB cluster with Prometheus monitoring. Please ensure you have already installed prometheus-operator and created a Prometheus instance with the label `release=prometheus`.
- [Kafka Remote WAL](./cluster/kafka-remote-wal/cluster.yaml): Create a GreptimeDB cluster with Kafka remote WAL. Please ensure you have installed the Kafka cluster in the `kafka` namespace with the service endpoint `kafka-bootstrap.kafka.svc.cluster.local:9092`.
- [Add Custom Config](./cluster/add-custom-config/cluster.yaml): Create a GreptimeDB cluster with custom configuration by using the `config` field.
- [AWS NLB](./cluster/aws-nlb/cluster.yaml): Create a GreptimeDB cluster with the AWS NLB service. Please ensure you have already configured it.
- [Dedicated WAL](./cluster/dedicated-wal/cluster.yaml): Create a GreptimeDB cluster with dedicated storage for WAL.
- [Configure Logging](./cluster/configure-logging/cluster.yaml): Create a GreptimeDB cluster with custom logging configuration.
- [Enable Monitoring Bootstrap](./cluster/enable-monitoring/cluster.yaml): Create a GreptimeDB cluster with monitoring enabled.
- [Configure FrontendGroups](./cluster/configure-frontend-groups/cluster.yaml): Create a GreptimeDB cluster with custom frontend groups.
- [MySQL Meta Backend](./cluster/mysql-meta-backend/cluster.yaml): Create a GreptimeDB cluster with MySQL as the meta backend.
- [PostgreSQL Meta Backend](./cluster/postgresql-meta-backend/cluster.yaml): Create a GreptimeDB cluster with PostgreSQL as the meta backend.
- [Datanode Groups](./cluster/datanode-groups/cluster.yaml): Create a GreptimeDB cluster with datanode groups.
- [Datanode Region Migration (Scatter)](./cluster/migrate-scatter/cluster.yaml): Create a GreptimeDB cluster that migrates leader regions off a datanode before it is removed or restarted (`migrateRegionBeforeTermination` with the Scatter policy).
- [Datanode Region Migration (Rotate)](./cluster/migrate-rotate/cluster.yaml): Create a GreptimeDB cluster that rotates leader regions through an auto-generated temp datanode group during a rolling upgrade (`migrateRegionBeforeTermination` with the Rotate policy).
- [Dedicated Cache Volume](./cluster/dedicated-cache-volume/cluster.yaml): Create a GreptimeDB cluster with dedicated cache volume.
- [Configure Tracing](./cluster/configure-tracing/cluster.yaml): Create a GreptimeDB cluster with custom tracing configuration.
- [Enable IPv6](./cluster/enable-ipv6/cluster.yaml): Create a GreptimeDB cluster with IPv6 support enabled.

### Standalone

- [Basic](./standalone/basic/standalone.yaml): Create a basic GreptimeDB standalone.
- [S3](./standalone/s3/standalone.yaml): Create a GreptimeDB standalone with S3 storage.
- [GCS](./standalone/gcs/standalone.yaml): Create a GreptimeDB standalone with Google GCS storage.
- [OSS](./standalone/oss/standalone.yaml): Create a GreptimeDB standalone with Aliyun OSS storage.
- [AZBlob](./standalone/azblob/standalone.yaml): Create a GreptimeDB standalone with Azure Blob storage.
- [Configure Tracing](./standalone/configure-tracing/standalone.yaml): Create a GreptimeDB standalone with custom tracing configuration.
- [Prometheus Monitoring](./standalone/prometheus-monitor/standalone.yaml): Create a GreptimeDB standalone with Prometheus monitoring. Please ensure you have already installed prometheus-operator and created a Prometheus instance with the label `release=prometheus`.
- [Enable IPv6](./standalone/enable-ipv6/standalone.yaml): Create a GreptimeDB standalone instance with IPv6 support enabled.

## Enterprise Version

> The following examples require a GreptimeDB Enterprise image (`greptime/greptimedb-enterprise` or your organization's enterprise image). Please replace the image with the one available in your environment.

### Cluster

- [Audit Logs](./cluster/audit-logs/cluster.yaml): Create a GreptimeDB cluster with frontend audit logging enabled.
- [Cache Server](./cluster/cache-server/cluster.yaml): Create a GreptimeDB cluster with the enterprise cache server component. It requires object storage to be configured; datanode remote cache clients are enabled by default and frontend remote cache is opt-in via `remoteCache.enable`.
