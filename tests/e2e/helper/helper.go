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

package helper

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
)

const (
	// MaxRetryTimesForAvailablePort is the maximum retry times to get an available random port for port forwarding.
	MaxRetryTimesForAvailablePort = 100

	// MinPort is the minimum available port for port forwarding.
	MinPort = 10000

	// MaxPort is the maximum available port for port forwarding.
	MaxPort = 30000

	// DefaultTimeout is the default timeout for the e2e tests.
	DefaultTimeout = 2 * time.Minute

	// ClusterReadyTimeout is the timeout to wait for a cluster to reach the
	// Running phase. Parallel test clusters pull images and provision volumes at
	// the same time, so the 2 minute default is too tight for the larger clusters.
	ClusterReadyTimeout = 5 * time.Minute

	// DefaultEtcdNamespace is the default namespace for the etcd cluster.
	DefaultEtcdNamespace = "etcd-cluster"

	// DefaultEtcdPodName is the default pod name for the etcd cluster.
	DefaultEtcdPodName = "etcd-0"
)

// Helper is a helper utility for e2e tests.
type Helper struct {
	client.Client

	// runID is a per-run suffix applied to the etcd storeKeyPrefix and object
	// storage root so repeated runs against a reused kind cluster do not pick up
	// stale metadata.
	runID string

	// portForwardCmds tracks the port-forward processes started by this helper so
	// they can be torn down without affecting parallel test nodes.
	portForwardCmds []*exec.Cmd
}

// New creates a new Helper instance.
func New(client client.Client) *Helper {
	runID := os.Getenv("E2E_RUN_ID")
	if runID == "" {
		runID = fmt.Sprintf("e2e-%d", time.Now().UnixNano())
	}
	return &Helper{
		Client: client,
		runID:  runID,
	}
}

// RunSQLTest runs the SQL test of the given SQL file on the given address by using the pgx driver.
// TODO(zyy17): We need to use sqlness in the future.
func (h *Helper) RunSQLTest(ctx context.Context, addr string, sqlFile string) error {
	// connect public database by default.
	url := fmt.Sprintf("postgres://postgres@%s/public?sslmode=disable", addr)

	fmt.Printf("Connecting to %s\n", url)
	conn, err := pgx.Connect(context.Background(), url)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)

	data, err := os.ReadFile(sqlFile)
	if err != nil {
		return err
	}

	// Run statements one by one: GreptimeDB v1.2.1 fails a multi-statement batch that
	// reads a table and then drops it (GreptimeTeam/greptimedb#9618).
	// The test SQL files don't contain ';' inside literals or comments.
	for _, stmt := range strings.Split(string(data), ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := conn.Exec(context.Background(), stmt); err != nil {
			return fmt.Errorf("failed to execute %q: %w", strings.TrimSpace(stmt), err)
		}
	}

	return nil
}

// QuerySQLCount runs a single aggregate query (e.g. SELECT count(*) ...) and
// returns the integer value of the first column of the first row. Unlike
// RunSQLTest, it actually scans the result so callers can assert on the data.
func (h *Helper) QuerySQLCount(ctx context.Context, addr string, query string) (int, error) {
	url := fmt.Sprintf("postgres://postgres@%s/public?sslmode=disable", addr)

	conn, err := pgx.Connect(context.Background(), url)
	if err != nil {
		return 0, err
	}
	defer conn.Close(ctx)

	var count int
	if err := conn.QueryRow(context.Background(), query).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// RunHTTPTest runs the HTTP request to the specified hostname with the given data.
func (h *Helper) RunHTTPTest(url, data, httpMethod string) error {
	req, err := http.NewRequest(httpMethod, url, strings.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	c := &http.Client{}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("failed to run HTTP request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected HTTP response status: got %v, want %v", resp.StatusCode, http.StatusOK)
	}

	return nil
}

// GetPhase returns the phase of GreptimeDBCluster or GreptimeDBStandalone object.
func (h *Helper) GetPhase(ctx context.Context, namespace, name string, object client.Object) (greptimev1alpha1.Phase, error) {
	if err := h.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, object); err != nil {
		return "", err
	}

	// Check the type of the object and return the phase accordingly.
	switch o := object.(type) {
	case *greptimev1alpha1.GreptimeDBCluster:
		return o.Status.ClusterPhase, nil
	case *greptimev1alpha1.GreptimeDBStandalone:
		return o.Status.StandalonePhase, nil
	default:
		return "", fmt.Errorf("unknown object type")
	}
}

// GetPVCs returns the PVC list of the given component.
func (h *Helper) GetPVCs(ctx context.Context, namespace, resourceName string, fsType common.FileStorageType) ([]corev1.PersistentVolumeClaim, error) {
	return common.GetPVCs(ctx, h.Client, namespace, resourceName, fsType)
}

// CleanEtcdData cleans up this run's data in etcd by executing the etcdctl
// command in the given pod. It only deletes keys under this run's prefix so other
// runs or unrelated data on a reused kind cluster are left untouched.
func (h *Helper) CleanEtcdData(ctx context.Context) error {
	var (
		cli  = "kubectl"
		args = []string{"exec", "-n", DefaultEtcdNamespace, DefaultEtcdPodName, "--", "etcdctl", "del", "--prefix", h.runID + "-"}
	)

	cmd := exec.CommandContext(ctx, cli, args...)
	if err := cmd.Run(); err != nil {
		return err
	}

	return nil
}

// ListS3Objects lists the object keys under the given bucket/prefix in the
// rustfs S3-compatible storage. It runs a one-shot aws-cli pod whose AWS
// credentials are referenced from the s3-credentials Secret rather than copied
// into the pod spec. The returned keys have the s3://bucket/ scheme prefix
// stripped.
func (h *Helper) ListS3Objects(ctx context.Context, bucket, prefix string) ([]string, error) {
	const (
		s3CredentialsSecret = "s3-credentials"
		s3Endpoint          = "http://rustfs-svc.rustfs.svc.cluster.local:9000"
		s3Region            = "ap-southeast-1"
		awsCliImage         = "amazon/aws-cli:2.24.0"
	)

	// A unique pod name avoids collisions with a stale pod from a previous run.
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      fmt.Sprintf("aws-cli-list-%d", rand.Int()),
			Namespace: "default",
		},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			Containers: []corev1.Container{{
				Name:  "aws-cli",
				Image: awsCliImage,
				// Run through a shell like the create-rustfs-bucket job. Use JSON output
				// so each key is decoded as a distinct element; a successful response
				// with no Contents yields the literal "null", which is the empty-baseline
				// case. The pod's exit status is preserved so a failed listing is
				// reported with its logs instead of being silently turned into success.
				Command: []string{
					"/bin/sh", "-c",
					"aws --endpoint-url " + s3Endpoint + " s3api list-objects-v2 --bucket " + bucket + " --prefix " + prefix + "/ --query 'Contents[].Key' --output json",
				},
				Env: []corev1.EnvVar{
					{
						Name: "AWS_ACCESS_KEY_ID",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: s3CredentialsSecret},
								Key:                  "access-key-id",
							},
						},
					},
					{
						Name: "AWS_SECRET_ACCESS_KEY",
						ValueFrom: &corev1.EnvVarSource{
							SecretKeyRef: &corev1.SecretKeySelector{
								LocalObjectReference: corev1.LocalObjectReference{Name: s3CredentialsSecret},
								Key:                  "secret-access-key",
							},
						},
					},
					{Name: "AWS_DEFAULT_REGION", Value: s3Region},
					{Name: "AWS_EC2_METADATA_DISABLED", Value: "true"},
				},
			}},
		},
	}

	if err := h.Create(ctx, pod); err != nil {
		return nil, fmt.Errorf("create aws-cli pod: %w", err)
	}
	defer func() {
		_ = h.Delete(ctx, pod)
	}()

	key := client.ObjectKey{Namespace: pod.Namespace, Name: pod.Name}
	deadline := time.Now().Add(DefaultTimeout)
	var phase corev1.PodPhase
	for {
		if err := h.Get(ctx, key, pod); err != nil {
			return nil, fmt.Errorf("get aws-cli pod: %w", err)
		}
		phase = pod.Status.Phase
		if phase == corev1.PodSucceeded || phase == corev1.PodFailed {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for aws-cli pod %s to finish", pod.Name)
		}
		time.Sleep(time.Second)
	}

	out, err := exec.CommandContext(ctx, "kubectl", "logs", "-n", pod.Namespace, pod.Name).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("aws-cli logs: %w: %s", err, string(out))
	}
	if phase != corev1.PodSucceeded {
		return nil, fmt.Errorf("aws-cli pod exited with phase %s: %s", phase, string(out))
	}

	keys, err := parseS3Keys(string(out))
	if err != nil {
		return nil, err
	}
	return keys, nil
}

// parseS3Keys decodes the JSON array produced by
// `aws s3api list-objects-v2 --query 'Contents[].Key' --output json`. An empty
// prefix produces the literal "null", which is decoded as no keys.
func parseS3Keys(out string) ([]string, error) {
	out = strings.TrimSpace(out)
	if out == "" || out == "null" {
		return nil, nil
	}
	var keys []string
	if err := json.Unmarshal([]byte(out), &keys); err != nil {
		return nil, fmt.Errorf("decode list-objects-v2 keys: %w", err)
	}
	return keys, nil
}

// FilterSSTKeys returns the keys in after that are not in before and that are
// SST data files (.parquet). Manifest or metadata objects written during table
// creation are excluded, so a non-empty result means the flush uploaded actual
// SST data rather than just a manifest.
func FilterSSTKeys(before, after []string) []string {
	beforeSet := make(map[string]struct{}, len(before))
	for _, k := range before {
		beforeSet[k] = struct{}{}
	}

	var newKeys []string
	for _, k := range after {
		if _, ok := beforeSet[k]; ok {
			continue
		}
		if strings.HasSuffix(k, ".parquet") {
			newKeys = append(newKeys, k)
		}
	}
	return newKeys
}

// LoadCR loads the CR from the input yaml file, scopes its etcd storeKeyPrefix
// and object storage root to this run, and unmarshals it into the given object.
func (h *Helper) LoadCR(inputFile string, dstObject client.Object) error {
	data, err := os.ReadFile(inputFile)
	if err != nil {
		return err
	}

	if err := yaml.Unmarshal(data, dstObject); err != nil {
		return err
	}

	h.applyRunPrefix(dstObject)
	return nil
}

// applyRunPrefix scopes the etcd storeKeyPrefix and object storage root to this
// run so a reused kind cluster does not collide with a previous run's metadata.
func (h *Helper) applyRunPrefix(obj client.Object) {
	scope := func(s string) string {
		if s == "" {
			return h.runID
		}
		return fmt.Sprintf("%s-%s", h.runID, s)
	}

	switch v := obj.(type) {
	case *greptimev1alpha1.GreptimeDBCluster:
		if etcd := v.GetMeta().GetBackendStorage().GetEtcdStorage(); etcd != nil {
			etcd.StoreKeyPrefix = scope(etcd.StoreKeyPrefix)
		}
		if s3 := v.GetObjectStorageProvider().GetS3Storage(); s3 != nil {
			s3.Root = scope(s3.Root)
		}
	case *greptimev1alpha1.GreptimeDBStandalone:
		if s3 := v.GetObjectStorageProvider().GetS3Storage(); s3 != nil {
			s3.Root = scope(s3.Root)
		}
	}
}

// PortForward uses kubectl to port forward the service to a local random available port.
func (h *Helper) PortForward(ctx context.Context, namespace, svc string, srcPort int) (string, error) {
	randomPort, err := h.getRandomAvailablePort(MinPort, MaxPort, MaxRetryTimesForAvailablePort)
	if err != nil {
		return "", err
	}

	var (
		cli  = "kubectl"
		args = []string{"port-forward", "-n", namespace, fmt.Sprintf("svc/%s", svc), fmt.Sprintf("%d:%d", randomPort, srcPort)}
	)

	fmt.Printf("Use kubectl to port forwarding %s/%s:%d to %d\n", namespace, svc, srcPort, randomPort)
	cmd := exec.CommandContext(ctx, cli, args...)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	h.portForwardCmds = append(h.portForwardCmds, cmd)

	// Reap the process in the background so it is not left as a zombie.
	go func() {
		_ = cmd.Wait()
	}()

	return fmt.Sprintf("localhost:%d", randomPort), nil
}

// KillPortForwardProcess kills the port forwarding processes started by this
// helper instance. It only kills its own processes so parallel test nodes do not
// interfere with each other.
func (h *Helper) KillPortForwardProcess() {
	for _, cmd := range h.portForwardCmds {
		if cmd != nil && cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	h.portForwardCmds = nil
}

// TimestampInMillisecond returns the current timestamp in milliseconds.
func (h *Helper) TimestampInMillisecond() int64 {
	now := time.Now()
	return now.Unix()*1000 + int64(now.Nanosecond())/1e6
}

// getRandomAvailablePort returns a random available port in the [minPort, maxPort] range.
func (h *Helper) getRandomAvailablePort(minPort, maxPort, retryTimes int) (int, error) {
	// Try 100 times to get a random available port.
	for i := 0; i < retryTimes; i++ {
		port := rand.Intn(maxPort-minPort+1) + minPort
		listener, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err != nil {
			continue
		}
		listener.Close()
		return port, nil
	}

	return 0, fmt.Errorf("failed to get a random available port")
}
