package deployers

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/GreptimeTeam/greptimedb-operator/apis/v1alpha1"
	"github.com/GreptimeTeam/greptimedb-operator/pkg/deployer"
)

func newTestMonitoringBuilder(mainImage, monitoringImage string) *monitoringBuilder {
	cluster := &v1alpha1.GreptimeDBCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test",
			Namespace: "default",
		},
		Spec: v1alpha1.GreptimeDBClusterSpec{
			Base: &v1alpha1.PodTemplateSpec{
				MainContainer: &v1alpha1.MainContainerSpec{Image: mainImage},
			},
			Monitoring: &v1alpha1.MonitoringSpec{
				Enabled: true,
				Standalone: &v1alpha1.GreptimeDBStandaloneSpec{
					Base: &v1alpha1.PodTemplateSpec{
						MainContainer: &v1alpha1.MainContainerSpec{Image: monitoringImage},
					},
				},
			},
		},
	}

	return &monitoringBuilder{
		CommonBuilder: &CommonBuilder{
			Cluster:        cluster,
			DefaultBuilder: &deployer.DefaultBuilder{},
		},
	}
}

func TestMonitoringBuilderStandaloneImage(t *testing.T) {
	t.Run("empty image follows the main image", func(t *testing.T) {
		b := newTestMonitoringBuilder("greptime/greptimedb:v2", "")
		b.BuildGreptimeDBStandalone()

		objs, err := b.Generate()
		if err != nil {
			t.Fatalf("Generate() error = %v", err)
		}
		if len(objs) != 1 {
			t.Fatalf("expected 1 object, got %d", len(objs))
		}

		standalone := objs[0].(*v1alpha1.GreptimeDBStandalone)
		if standalone.Spec.Base == nil || standalone.Spec.Base.MainContainer == nil {
			t.Fatalf("expected standalone base main container")
		}
		if got := standalone.Spec.Base.MainContainer.Image; got != "greptime/greptimedb:v2" {
			t.Fatalf("standalone image = %q, want %q", got, "greptime/greptimedb:v2")
		}
	})

	t.Run("explicit image is preserved", func(t *testing.T) {
		b := newTestMonitoringBuilder("greptime/greptimedb:v2", "greptime/monitoring:v1")
		b.BuildGreptimeDBStandalone()

		objs, err := b.Generate()
		if err != nil {
			t.Fatalf("Generate() error = %v", err)
		}

		standalone := objs[0].(*v1alpha1.GreptimeDBStandalone)
		if got := standalone.Spec.Base.MainContainer.Image; got != "greptime/monitoring:v1" {
			t.Fatalf("standalone image = %q, want %q", got, "greptime/monitoring:v1")
		}
	})
}
