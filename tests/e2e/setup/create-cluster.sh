#!/usr/bin/env bash
# Copyright 2024 Greptime Team
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
# http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

set -o errexit
set -o nounset
set -o pipefail

CLUSTER_NAME=${1:-"greptimedb-operator-e2e"}
KUBERNETES_VERSION=${2:-"v1.35.8"}
TEST_NAMESPACE=default

# The argument for deploying local registry.
REGISTRY_NAME=kind-registry
REGISTRY_PORT=5001

# The argument for deploying etcd cluster.
ETCD_NAMESPACE=etcd-cluster
ETCD_CHART_VERSION=12.0.8

# The argument for deploying Kafka cluster.
KAFKA_NAMESPACE=kafka
KAFKA_CHART_VERSION=31.0.0
KAFKA_CLIENT_USER=greptime
KAFKA_CLIENT_PASSWORD=gt-operator-e2e

# The argument for deploying postgresql.
POSTGRESQL_NAMESPACE=postgresql
POSTGRESQL_CHART_VERSION=16.7.4
# The password for the default admin user `postgres`.
POSTGRESQL_ADMIN_PASSWORD=gt-operator-e2e
POSTGRESQL_DATABASE=metasrv

# The argument for deploying mysql.
MYSQL_NAMESPACE=mysql
MYSQL_CHART_VERSION=13.0.0
# The password for the default root user `root`.
MYSQL_ROOT_PASSWORD=gt-operator-e2e
MYSQL_DATABASE=metasrv

# The argument for deploying rustfs (object storage).
RUSTFS_NAMESPACE=rustfs
# The access key and secret key are both the rustfs console credentials and the
# S3 ak/sk (also the root account).
RUSTFS_ACCESS_KEY=admin
RUSTFS_SECRET_KEY=admin
RUSTFS_BUCKET=greptimedb-bucket
RUSTFS_REGION=ap-southeast-1
S3_CREDENTIALS_SECRET=s3-credentials

# The default timeout for waiting for resources to be ready.
DEFAULT_TIMEOUT=300s

# We always use the latest released greptimedb image for testing.
# GREPTIMEDB_IMAGE=greptime/greptimedb:latest
# The greptimedb image that supports datanode migrating (>= v1.4.0).
GREPTIMEDB_IMAGE=greptime/greptimedb:v1.4.0-beta.3

# Whether to pull/run the enterprise cache server e2e test and its image.
E2E_ENABLE_ENTERPRISE=${E2E_ENABLE_ENTERPRISE:-true}

# GreptimeDB Enterprise image. It is pushed to the local registry as
# localhost:${REGISTRY_PORT}/greptime/greptimedb-enterprise:latest for the
# enterprise cache server e2e test.
GREPTIMEDB_ENTERPRISE_IMAGE=${GREPTIMEDB_ENTERPRISE_IMAGE:-greptime-registry.cn-hangzhou.cr.aliyuncs.com/x7etk75s/greptimedb-enterprise:ee-9a1285fa7f-20261230-1798616289}

# We always use the latest released vector image for testing.
VECTOR_IMAGE=timberio/vector:0.49.0-debian

# Define the color for the output.
RED='\033[1;31m'
GREEN='\033[1;32m'
BLUE='\033[1;34m'
RESET='\033[0m'

function check_prerequisites() {
  echo -e "${GREEN}=> Check prerequisites...${RESET}"

  if ! hash docker 2>/dev/null; then
    echo -e "${RED}docker command is not found! You can download docker here: https://docs.docker.com/get-docker/${RESET}"
    exit
  fi

  if ! hash kind 2>/dev/null; then
    echo "${RED}kind command is not found! You can download kind here: https://kind.sigs.k8s.io/docs/user/quick-start/#installing-from-release-binaries${RESET}"
    exit
  fi

  if ! hash kubectl 2>/dev/null; then
    echo "${RED}kubectl command is not found! You can download kubectl here: https://kubernetes.io/docs/tasks/tools/${RESET}"
    exit
  fi

  if ! hash helm 2>/dev/null; then
    echo "${RED}helm command is not found! You can download helm here: https://helm.sh/docs/intro/install/${RESET}"
    exit
  fi

  echo -e "${GREEN}<= All prerequisites are met.${RESET}"
}

function start_local_registry() {
  echo -e "${GREEN}=> Start local registry...${RESET}"
  # create registry container unless it already exists
  if [ "$(docker inspect -f '{{.State.Running}}' "${REGISTRY_NAME}" 2>/dev/null || true)" != 'true' ]; then
    docker run -d --rm \
      -p "127.0.0.1:${REGISTRY_PORT}:5000" \
      --name "${REGISTRY_NAME}" \
      registry:2
  fi
  echo -e "${GREEN}<= Local registry is running.${RESET}"
}

function build_operator_image() {
  echo -e "${GREEN}=> Build and push operator image...${RESET}"
  make docker-build-operator
  make docker-push-operator
  echo -e "${GREEN}<= Operator image is built and pushed.${RESET}"
}

function build_initializer_image() {
  echo -e "${GREEN}=> Build and push initializer image...${RESET}"
  make docker-build-initializer
  make docker-push-initializer
  echo -e "${GREEN}<= Initializer image is built and pushed.${RESET}"
}

function pull_greptimedb_image() {
  echo -e "${GREEN}=> Pull and push greptimedb image...${RESET}"
  docker pull "$GREPTIMEDB_IMAGE"

  # Note: For testing convenience, we tag the greptimedb image to localhost:5001/greptimedb:latest.
  # After pushing the image to the local registry, we can use the image in the kind cluster as localhost:5001/greptimedb:latest.
  docker tag "$GREPTIMEDB_IMAGE" localhost:${REGISTRY_PORT}/greptime/greptimedb:latest
  docker push localhost:${REGISTRY_PORT}/greptime/greptimedb:latest
  docker rmi "$GREPTIMEDB_IMAGE"
  echo -e "${GREEN}<= Greptimedb image is pulled and pushed.${RESET}"
}

function pull_greptimedb_enterprise_image() {
  if [ "${E2E_ENABLE_ENTERPRISE}" != "true" ] || [ -z "${GREPTIMEDB_ENTERPRISE_IMAGE}" ]; then
    echo -e "${GREEN}=> Skip pulling GreptimeDB Enterprise image (E2E_ENABLE_ENTERPRISE=${E2E_ENABLE_ENTERPRISE}).${RESET}"
    return 0
  fi

  echo -e "${GREEN}=> Pull and push greptimedb enterprise image...${RESET}"
  docker pull "${GREPTIMEDB_ENTERPRISE_IMAGE}"
  docker tag "${GREPTIMEDB_ENTERPRISE_IMAGE}" localhost:${REGISTRY_PORT}/greptime/greptimedb-enterprise:latest
  docker push localhost:${REGISTRY_PORT}/greptime/greptimedb-enterprise:latest
  docker rmi "${GREPTIMEDB_ENTERPRISE_IMAGE}"
  echo -e "${GREEN}<= Greptimedb enterprise image is pulled and pushed.${RESET}"
}

function pull_vector_image() {
  echo -e "${GREEN}=> Pull and push vector image...${RESET}"
  docker pull "$VECTOR_IMAGE"
  docker tag "$VECTOR_IMAGE" localhost:${REGISTRY_PORT}/timberio/vector:0.49.0-debian
  docker push localhost:${REGISTRY_PORT}/timberio/vector:0.49.0-debian
  docker rmi "$VECTOR_IMAGE"
  echo -e "${GREEN}<= Vector image is pulled and pushed.${RESET}"
}

function create_kind_cluster() {
  echo -e "${GREEN}=> Create kind cluster...${RESET}"
  # check cluster
  for cluster in $(kind get clusters); do
    if [ "$cluster" = "${CLUSTER_NAME}" ]; then
      echo "Use the existed cluster $cluster"
      kubectl config use-context kind-"$cluster"
      return
    fi
  done

  # create a cluster with the local registry enabled in containerd
  cat <<EOF | kind create cluster --name "${CLUSTER_NAME}" --image=kindest/node:"${KUBERNETES_VERSION}" --config=-
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
containerdConfigPatches:
- |-
  [plugins."io.containerd.grpc.v1.cri".registry.mirrors."localhost:${REGISTRY_PORT}"]
    endpoint = ["http://${REGISTRY_NAME}:5000"]
networking:
  ipFamily: dual
nodes:
- role: control-plane
- role: worker
- role: worker
- role: worker
EOF

  # connect the registry to the cluster network if not already connected
  if [ "$(docker inspect -f='{{json .NetworkSettings.Networks.kind}}' "${REGISTRY_NAME}")" = 'null' ]; then
    docker network connect "kind" "${REGISTRY_NAME}"
  fi

  # Document the local registry
  # https://github.com/kubernetes/enhancements/tree/master/keps/sig-cluster-lifecycle/generic/1755-communicating-a-local-registry
  cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: ConfigMap
metadata:
  name: local-registry-hosting
  namespace: kube-public
data:
  localRegistryHosting.v1: |
    host: "localhost:${REGISTRY_PORT}"
    help: "https://kind.sigs.k8s.io/docs/user/local-registry/"
EOF

  echo -e "${GREEN}<= Kind cluster is created.${RESET}"
}

function deploy_greptimedb_operator() {
  echo -e "${GREEN}=> Deploy GreptimeDB operator...${RESET}"
  make deploy
  echo -e "${GREEN}<= GreptimeDB operator is deployed.${RESET}"
}

# Deploy the Prometheus PodMonitor CRD so clusters with prometheusMonitor enabled
# can create PodMonitors. The migrate Rotate test verifies the temp group's
# PodMonitor is cleaned up.
function deploy_podmonitor_crd() {
  echo -e "${GREEN}=> Deploy PodMonitor CRD...${RESET}"
  cat <<EOF | kubectl apply -f -
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: podmonitors.monitoring.coreos.com
spec:
  group: monitoring.coreos.com
  names:
    kind: PodMonitor
    listKind: PodMonitorList
    plural: podmonitors
    singular: podmonitor
  scope: Namespaced
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          properties:
            spec:
              type: object
              x-kubernetes-preserve-unknown-fields: true
      subresources:
        status: {}
EOF
  echo -e "${GREEN}<= PodMonitor CRD is deployed.${RESET}"
}

# Deploy etcd cluster that used for metasrv.
function deploy_etcd_cluster() {
  echo -e "${GREEN}=> Deploy etcd cluster...${RESET}"
  helm upgrade --install etcd oci://registry-1.docker.io/bitnamicharts/etcd \
    --set replicaCount=1 \
    --set auth.rbac.create=false \
    --set auth.rbac.token.enabled=false \
    --namespace "$ETCD_NAMESPACE" \
    --create-namespace \
    --set global.security.allowInsecureImages=true \
    --set image.registry=docker.io \
    --set image.repository=greptime/etcd \
    --set image.tag=3.6.1-debian-12-r3 \
    --version "$ETCD_CHART_VERSION"
  echo -e "${GREEN}<= etcd cluster is deployed.${RESET}"
}

# Deploy postgresql that used for meta backend testing.
function deploy_postgresql() {
  echo -e "${GREEN}=> Deploy postgresql...${RESET}"
  helm upgrade --install pg oci://registry-1.docker.io/bitnamicharts/postgresql \
    --set auth.postgresPassword="$POSTGRESQL_ADMIN_PASSWORD" \
    --set auth.database="$POSTGRESQL_DATABASE" \
    --namespace "$POSTGRESQL_NAMESPACE" \
    --create-namespace \
    --set global.security.allowInsecureImages=true \
    --set image.registry=docker.io \
    --set image.repository=greptime/postgresql \
    --set image.tag=17.5.0-debian-12-r3 \
    --version "$POSTGRESQL_CHART_VERSION"

  # Create postgres-credentials secret.
  kubectl create secret generic postgresql-credentials \
    --namespace "$TEST_NAMESPACE" \
    --from-literal=username=postgres \
    --from-literal=password="$POSTGRESQL_ADMIN_PASSWORD"
}

# Deploy mysql that used for meta backend testing.
function deploy_mysql() {
  echo -e "${GREEN}=> Deploy mysql...${RESET}"
  helm upgrade --install mysql oci://registry-1.docker.io/bitnamicharts/mysql \
    --set auth.rootPassword="$MYSQL_ROOT_PASSWORD" \
    --set auth.database="$MYSQL_DATABASE" \
    --namespace "$MYSQL_NAMESPACE" \
    --create-namespace \
    --set global.security.allowInsecureImages=true \
    --set image.registry=docker.io \
    --set image.repository=greptime/mysql \
    --set image.tag=9.3.0-debian-12-r0 \
    --version "$MYSQL_CHART_VERSION"

  # Create mysql-credentials secret.
  kubectl create secret generic mysql-credentials \
    --namespace "$TEST_NAMESPACE" \
    --from-literal=username=root \
    --from-literal=password="$MYSQL_ROOT_PASSWORD"
}

# Deploy RustFS that is used as object storage for the datanode migrate e2e test.
function deploy_rustfs() {
  echo -e "${GREEN}=> Deploy rustfs...${RESET}"

  helm repo add rustfs https://charts.rustfs.com --force-update >/dev/null 2>&1 || true
  helm repo update rustfs >/dev/null

  helm upgrade --install rustfs rustfs/rustfs \
    --namespace "$RUSTFS_NAMESPACE" \
    --create-namespace \
    --version 1.0.4 \
    --set replicaCount=3 \
    --set image.rustfs.repository=rustfs/rustfs \
    --set image.rustfs.tag=1.0.4 \
    --set image.initImage.repository=busybox \
    --set image.initImage.tag=stable \
    --set config.rustfs.region="$RUSTFS_REGION" \
    --set config.rustfs.obs_log_directory="" \
    --set storageclass.name=null \
    --set storageclass.dataStorageSize=5Gi \
    --set secret.rustfs.access_key="$RUSTFS_ACCESS_KEY" \
    --set secret.rustfs.secret_key="$RUSTFS_SECRET_KEY" \
    --set ingress.enabled=false

  # Create the S3 credentials secret used by the test cluster.
  kubectl create secret generic "$S3_CREDENTIALS_SECRET" \
    --namespace "$TEST_NAMESPACE" \
    --from-literal=access-key-id="$RUSTFS_ACCESS_KEY" \
    --from-literal=secret-access-key="$RUSTFS_SECRET_KEY"

  echo -e "${GREEN}<= rustfs is deployed.${RESET}"
}

# Create the bucket used by the migrate e2e test. RustFS does not auto-create
# buckets, so a one-shot job uses the aws-cli client against the rustfs S3
# endpoint.
function create_rustfs_bucket() {
  echo -e "${GREEN}=> Create rustfs bucket...${RESET}"

  kubectl delete job create-rustfs-bucket -n "$RUSTFS_NAMESPACE" --ignore-not-found >/dev/null 2>&1

  cat <<EOF | kubectl apply -f -
apiVersion: batch/v1
kind: Job
metadata:
  name: create-rustfs-bucket
  namespace: $RUSTFS_NAMESPACE
spec:
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: aws-cli
          image: amazon/aws-cli:2.24.0
          env:
            - name: AWS_ACCESS_KEY_ID
              value: "$RUSTFS_ACCESS_KEY"
            - name: AWS_SECRET_ACCESS_KEY
              value: "$RUSTFS_SECRET_KEY"
            - name: AWS_DEFAULT_REGION
              value: "$RUSTFS_REGION"
            - name: AWS_EC2_METADATA_DISABLED
              value: "true"
            - name: AWS_MAX_ATTEMPTS
              value: "3"
          command:
            - /bin/sh
            - -c
            - |
              if ! aws --endpoint-url "http://rustfs-svc.$RUSTFS_NAMESPACE.svc.cluster.local:9000" s3api head-bucket --bucket "$RUSTFS_BUCKET" 2>/dev/null; then
                aws --endpoint-url "http://rustfs-svc.$RUSTFS_NAMESPACE.svc.cluster.local:9000" s3 mb "s3://$RUSTFS_BUCKET" --region "$RUSTFS_REGION"
              fi
EOF

  kubectl wait --for=condition=Complete job/create-rustfs-bucket -n "$RUSTFS_NAMESPACE" --timeout="$DEFAULT_TIMEOUT"

  kubectl delete job create-rustfs-bucket -n "$RUSTFS_NAMESPACE" --ignore-not-found >/dev/null 2>&1

  echo -e "${GREEN}<= rustfs bucket is created.${RESET}"
}

# Deploy Kafka cluster used for remote WAL testing.
function deploy_kafka_cluster() {
  echo -e "${GREEN}=> Deploy Kafka cluster...${RESET}"
  helm upgrade --install kafka oci://registry-1.docker.io/bitnamicharts/kafka \
      --namespace "$KAFKA_NAMESPACE" \
      --set controller.replicaCount=1 \
      --set broker.replicaCount=1 \
      --set listeners.client.protocol=SASL_PLAINTEXT \
      --set sasl.client.users[0]="$KAFKA_CLIENT_USER" \
      --set sasl.client.passwords[0]="$KAFKA_CLIENT_PASSWORD" \
      --create-namespace \
      --set image.registry=docker.io \
      --set image.repository=greptime/kafka \
      --set image.tag=3.9.0-debian-12-r1 \
      --version "$KAFKA_CHART_VERSION"
  echo -e "${GREEN}<= Kafka cluster is deployed.${RESET}"
}

# Deploy cloud-provider-kind for using LoadBalancer service type.
function deploy_cloud_provider_kind() {
  # Get GOBIN path or default to GOPATH/bin
  if [ -z "$(go env GOBIN)" ]; then
    GOBIN_PATH="$(go env GOPATH)/bin"
  else
    GOBIN_PATH="$(go env GOBIN)"
  fi

  # Install cloud-provider-kind if not found in PATH or GOBIN
  if ! hash cloud-provider-kind 2>/dev/null && [ ! -f "$GOBIN_PATH/cloud-provider-kind" ]; then
    go install sigs.k8s.io/cloud-provider-kind@latest
  fi

  echo -e "${GREEN}=> Deploy cloud-provider-kind...${RESET}"
  kubectl label node "${CLUSTER_NAME}-control-plane" node.kubernetes.io/exclude-from-external-load-balancers-

  # Use cloud-provider-kind from PATH if available, otherwise use GOBIN path
  if hash cloud-provider-kind 2>/dev/null; then
    CLOUD_PROVIDER_KIND_CMD="cloud-provider-kind"
  else
    CLOUD_PROVIDER_KIND_CMD="$GOBIN_PATH/cloud-provider-kind"
  fi

  # Check if the os is darwin or linux.
  # If the os is darwin, we need to use sudo to run cloud-provider-kind.
  nohup "$CLOUD_PROVIDER_KIND_CMD" > /tmp/cloud-provider-kind-logs 2>&1 &
  echo -e "${GREEN}<= cloud-provider-kind is deployed.${RESET}"
}

function wait_for() {
  local command="$1"
  local timeout="$2"
  local interval=1
  local elapsed_time=0

  while true; do
    # Turn off the exit-on-error flag to avoid exiting the script.
    set +e
    eval "$command" &> /dev/null
    local status=$?
    set -e

    # Check if command was successful.
    if [[ $status -eq 0 ]]; then
      return 0
    fi

    # Update elapsed time.
    ((elapsed_time += interval))

    # Check if the timeout has been reached.
    if [[ $elapsed_time -ge $timeout ]]; then
      echo "Timeout reached. Command failed."
      return 1
    fi

    # Wait for a specified interval before retrying.
    sleep $interval
  done
}

function wait_all_service_ready() {
  echo -e "${GREEN}=> Wait for all services to be ready...${RESET}"

  # Wait for etcd to be ready.
  kubectl wait \
    --for=condition=Ready \
    pod -l app.kubernetes.io/instance=etcd \
    -n "$ETCD_NAMESPACE" \
    --timeout="$DEFAULT_TIMEOUT"

  # Wait for postgresql to be ready.
  kubectl wait \
    --for=condition=Ready \
    pod -l app.kubernetes.io/instance=pg \
    -n "$POSTGRESQL_NAMESPACE" \
    --timeout="$DEFAULT_TIMEOUT"

  # Wait for mysql to be ready.
  kubectl wait \
    --for=condition=Ready \
    pod -l app.kubernetes.io/instance=mysql \
    -n "$MYSQL_NAMESPACE" \
    --timeout="$DEFAULT_TIMEOUT"

  # Wait for kafka to be ready.
  kubectl wait \
      --for=condition=Ready \
      pod -l app.kubernetes.io/instance=kafka \
      -n "$KAFKA_NAMESPACE" \
      --timeout="$DEFAULT_TIMEOUT"

  # Wait for rustfs to be ready.
  kubectl wait \
    --for=condition=Ready \
    pod -l app.kubernetes.io/name=rustfs \
    -n "$RUSTFS_NAMESPACE" \
    --timeout="$DEFAULT_TIMEOUT"

  # Wait for greptimedb-operator to be ready.
  kubectl rollout \
    status deployment/greptimedb-operator \
    -n greptimedb-admin \
    --timeout="$DEFAULT_TIMEOUT"

  echo -e "${GREEN}<= All services are ready.${RESET}"
}

function main() {
  echo -e "${GREEN}=> Start setting up the e2e environment${RESET}"
  echo -e "${BLUE}Cluster: ${CLUSTER_NAME}${RESET}"
  echo -e "${BLUE}Kubernetes: ${KUBERNETES_VERSION}${RESET}"
  echo -e "${BLUE}GreptimeDB: ${GREPTIMEDB_IMAGE}${RESET}"
  if [ "${E2E_ENABLE_ENTERPRISE}" = "true" ]; then
    echo -e "${BLUE}GreptimeDB Enterprise: ${GREPTIMEDB_ENTERPRISE_IMAGE}${RESET}"
  fi

  check_prerequisites
  start_local_registry
  build_operator_image
  build_initializer_image
  pull_greptimedb_image
  pull_greptimedb_enterprise_image
  pull_vector_image
  create_kind_cluster
  deploy_cloud_provider_kind
  deploy_greptimedb_operator
  deploy_podmonitor_crd
  deploy_etcd_cluster
  deploy_postgresql
  deploy_mysql
  deploy_kafka_cluster
  deploy_rustfs
  wait_all_service_ready
  create_rustfs_bucket
}

main "$@"
