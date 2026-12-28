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

package greptimedbcluster

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"sigs.k8s.io/controller-runtime/pkg/client"

	greptimev1alpha1 "github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/controllers/common"
	"github.com/GreptimeTeam/greptimedb-operator/tests/e2e/helper"
)

// httpSQLClient executes a single SQL statement against the frontend HTTP SQL
// endpoint.
type httpSQLClient struct {
	httpClient *http.Client
	sqlURL     string
}

func newHTTPSQLClient(httpBaseURL string) *httpSQLClient {
	return &httpSQLClient{
		httpClient: &http.Client{Timeout: 30 * time.Second},
		sqlURL:     fmt.Sprintf("%s/v1/sql?db=public", httpBaseURL),
	}
}

func (c *httpSQLClient) exec(ctx context.Context, sql string) error {
	form := url.Values{}
	form.Set("sql", sql)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.sqlURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		// An HTTP 200 whose body is truncated before Content-Length is read is
		// still an interruption; propagate it instead of counting success.
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d: %s", resp.StatusCode, truncateString(string(body), 200))
	}
	return nil
}

type rwLoadCounters struct {
	writeOK   atomic.Int64
	writeFail atomic.Int64
	readOK    atomic.Int64
	readFail  atomic.Int64

	maxConsecutiveWriteFail atomic.Int64
	maxConsecutiveReadFail  atomic.Int64

	mu           sync.Mutex
	errorSamples []string
}

// recordError keeps a bounded sample of workload errors for failure messages.
func (c *rwLoadCounters) recordError(op string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	const maxSamples = 10
	if len(c.errorSamples) < maxSamples {
		c.errorSamples = append(c.errorSamples, fmt.Sprintf("%s %s: %v", time.Now().UTC().Format(time.RFC3339Nano), op, err))
	}
}

func (c *rwLoadCounters) errorSummary() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.errorSamples) == 0 {
		return "none"
	}
	return strings.Join(c.errorSamples, "; ")
}

func updateMax(target *atomic.Int64, value int64) {
	for {
		current := target.Load()
		if value <= current || target.CompareAndSwap(current, value) {
			return
		}
	}
}

// startRWLoad starts a continuous read/write workload against the frontend HTTP
// SQL endpoint. Writes are distributed across the 120 key ranges of the
// many_regions table so the workload exercises the migrating partitions, and
// reads count the table so any temporary partition unavailability is caught. The
// returned stop function is idempotent.
func startRWLoad(ctx context.Context, client *httpSQLClient, writeInterval, readInterval time.Duration) (func(), *rwLoadCounters) {
	counters := &rwLoadCounters{}

	stop := make(chan struct{})
	var (
		stopOnce sync.Once
		wg       sync.WaitGroup
	)

	// Writes land on one of the 120 partitions with a primary key that never
	// collides with the seed rows (seed keys use a%1000 == 7).
	wg.Add(1)
	go func() {
		defer wg.Done()
		var (
			seq         int64
			consecutive int64
		)
		ticker := time.NewTicker(writeInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				seq++
				partition := seq % 120
				residue := 8 + seq/120
				a := partition*1000 + residue
				if err := client.exec(ctx, fmt.Sprintf("INSERT INTO many_regions VALUES (%d, 'w', NOW())", a)); err != nil {
					counters.writeFail.Add(1)
					consecutive++
					updateMax(&counters.maxConsecutiveWriteFail, consecutive)
					counters.recordError("write", err)
				} else {
					counters.writeOK.Add(1)
					consecutive = 0
				}
			}
		}
	}()

	// Reads scan the whole partitioned table.
	wg.Add(1)
	go func() {
		defer wg.Done()
		var consecutive int64
		ticker := time.NewTicker(readInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				if err := client.exec(ctx, "SELECT count(*) FROM many_regions"); err != nil {
					counters.readFail.Add(1)
					consecutive++
					updateMax(&counters.maxConsecutiveReadFail, consecutive)
					counters.recordError("read", err)
				} else {
					counters.readOK.Add(1)
					consecutive = 0
				}
			}
		}
	}()

	return func() {
		stopOnce.Do(func() {
			close(stop)
			wg.Wait()
		})
	}, counters
}

func truncateString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// TestMigrateRegionReadWrite runs a continuous read/write workload against a
// 120-partition cluster while a Rotate rolling upgrade drains the datanodes,
// asserting the workload is not interrupted and the data survives.
func TestMigrateRegionReadWrite(ctx context.Context, h *helper.Helper) {
	const (
		testSQLFile = "./testdata/sql/cluster/many_regions.sql"
		crFile      = "./testdata/resources/cluster/migrate-rw/cluster.yaml"
	)

	By("greptimecluster migrate read/write interruption test")

	testCluster := new(greptimev1alpha1.GreptimeDBCluster)
	err := h.LoadCR(crFile, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to load greptimedbcluster yaml file")

	err = h.Create(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to create greptimedbcluster")

	By("Check the status of testCluster")
	Eventually(func() error {
		clusterPhase, err := h.GetPhase(ctx, testCluster.Namespace, testCluster.Name, new(greptimev1alpha1.GreptimeDBCluster))
		if err != nil {
			return err
		}
		if clusterPhase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("cluster is not running")
		}
		return nil
	}, 5*time.Minute, time.Second).ShouldNot(HaveOccurred())

	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")

	By("Port forward the frontend HTTP service")
	frontendName := common.ResourceName(testCluster.Name, greptimev1alpha1.FrontendRoleKind)
	httpAddr, err := h.PortForward(ctx, testCluster.Namespace, frontendName, int(testCluster.Spec.HTTPPort))
	Expect(err).NotTo(HaveOccurred(), "failed to port forward frontend http service")
	Eventually(func() error {
		conn, err := net.Dial("tcp", httpAddr)
		if err != nil {
			return err
		}
		conn.Close()
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	httpClient := newHTTPSQLClient(fmt.Sprintf("http://%s", httpAddr))

	By("Create the 120-partition table and seed data")
	data, err := os.ReadFile(testSQLFile)
	Expect(err).NotTo(HaveOccurred(), "failed to read sql file")
	for _, stmt := range strings.Split(string(data), ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		err = httpClient.exec(ctx, stmt)
		Expect(err).NotTo(HaveOccurred(), "failed to execute %q", strings.TrimSpace(stmt))
	}

	By("Start the continuous read/write workload")
	stopRW, counters := startRWLoad(ctx, httpClient, 200*time.Millisecond, time.Second)
	Expect(counters).NotTo(BeNil(), "failed to start read/write workload")
	// Ensure the workload is torn down even if a later assertion fails.
	DeferCleanup(stopRW)

	By("Trigger a rolling update by changing the pod template annotation")
	err = h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to get cluster")
	if testCluster.Spec.Datanode.Template == nil {
		testCluster.Spec.Datanode.Template = &greptimev1alpha1.PodTemplateSpec{}
	}
	testCluster.Spec.Datanode.Template.Annotations = map[string]string{"e2e.greptime.io/rolling": "v2"}
	err = h.Update(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to update cluster")

	By("Wait for the rolling upgrade to start")
	Eventually(func() bool {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return false
		}
		return testCluster.Status.Datanode.MigrateRegion != nil
	}, 2*time.Minute, time.Second).Should(BeTrue())

	By("Wait for the rolling upgrade to complete")
	Eventually(func() error {
		if err := h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster); err != nil {
			return err
		}
		if testCluster.Status.Datanode.MigrateRegion != nil {
			return fmt.Errorf("rolling upgrade is still in progress: %v", testCluster.Status.Datanode.MigrateRegion)
		}
		if testCluster.Status.ClusterPhase != greptimev1alpha1.PhaseRunning {
			return fmt.Errorf("cluster is not running")
		}
		return nil
	}, 10*time.Minute, time.Second).ShouldNot(HaveOccurred())

	By("Stop the read/write workload")
	stopRW()

	By("Assert the read/write workload was not interrupted")
	const (
		// During online region migration the frontend can briefly route a query
		// with a stale table route until the cache invalidation arrives, so allow
		// a small number of transient errors. A real outage (e.g. a datanode
		// restarting without draining) produces a sustained burst and fails the
		// failure-rate or consecutive-failure checks below.
		maxTransientFailureRatio    = 0.05
		maxConsecutiveWriteFailures = 10 // 2s at the 200ms write interval
		maxConsecutiveReadFailures  = 3  // 3s at the 1s read interval
	)

	writeTotal := counters.writeOK.Load() + counters.writeFail.Load()
	readTotal := counters.readOK.Load() + counters.readFail.Load()
	Expect(writeTotal).To(BeNumerically(">", 0), "at least one write should have been attempted")
	Expect(readTotal).To(BeNumerically(">", 0), "at least one read should have been attempted")
	Expect(counters.writeOK.Load()).To(BeNumerically(">", 0), "some writes should have succeeded")
	Expect(counters.readOK.Load()).To(BeNumerically(">", 0), "some reads should have succeeded")

	Expect(float64(counters.writeFail.Load())/float64(writeTotal)).To(BeNumerically("<=", maxTransientFailureRatio),
		"writes failed too often during the rolling upgrade: %d/%d failed; errors: %s",
		counters.writeFail.Load(), writeTotal, counters.errorSummary())
	Expect(float64(counters.readFail.Load())/float64(readTotal)).To(BeNumerically("<=", maxTransientFailureRatio),
		"reads failed too often during the rolling upgrade: %d/%d failed; errors: %s",
		counters.readFail.Load(), readTotal, counters.errorSummary())
	Expect(counters.maxConsecutiveWriteFail.Load()).To(BeNumerically("<=", int64(maxConsecutiveWriteFailures)),
		"writes were interrupted for a sustained period: %d consecutive failures; errors: %s",
		counters.maxConsecutiveWriteFail.Load(), counters.errorSummary())
	Expect(counters.maxConsecutiveReadFail.Load()).To(BeNumerically("<=", int64(maxConsecutiveReadFailures)),
		"reads were interrupted for a sustained period: %d consecutive failures; errors: %s",
		counters.maxConsecutiveReadFail.Load(), counters.errorSummary())

	By("Verify the 120-partition data survives")
	postgresAddr, err := h.PortForward(ctx, testCluster.Namespace, frontendName, int(testCluster.Spec.PostgreSQLPort))
	Expect(err).NotTo(HaveOccurred(), "failed to port forward frontend postgres service")
	Eventually(func() error {
		conn, err := net.Dial("tcp", postgresAddr)
		if err != nil {
			return err
		}
		conn.Close()
		return nil
	}, helper.DefaultTimeout, time.Second).ShouldNot(HaveOccurred())

	// The 120 seed rows (b = 'p0'..'p119') must all survive, and the workload
	// writes (b = 'w') must have landed.
	seedCount, err := h.QuerySQLCount(ctx, postgresAddr, "SELECT count(*) FROM many_regions WHERE b LIKE 'p%'")
	Expect(err).NotTo(HaveOccurred(), "failed to query seed row count")
	Expect(seedCount).To(Equal(120), "many_regions should still have the 120 seeded rows")

	writeCount, err := h.QuerySQLCount(ctx, postgresAddr, "SELECT count(*) FROM many_regions WHERE b = 'w'")
	Expect(err).NotTo(HaveOccurred(), "failed to query workload write count")
	Expect(writeCount).To(BeNumerically(">", 0), "the workload writes should have landed")

	By("Kill the port forwarding process")
	h.KillPortForwardProcess()

	By("Delete cluster")
	err = h.Delete(ctx, testCluster)
	Expect(err).NotTo(HaveOccurred(), "failed to delete cluster")
	Eventually(func() error {
		return h.Get(ctx, client.ObjectKey{Name: testCluster.Name, Namespace: testCluster.Namespace}, testCluster)
	}, helper.DefaultTimeout, time.Second).Should(HaveOccurred())
}
