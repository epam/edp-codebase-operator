package util

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/yaml"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/epam/edp-codebase-operator/v2/pkg/model"
	"github.com/epam/edp-codebase-operator/v2/pkg/platform"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

func TestCopyTemplate_HelmTemplates_ValidOnKubernetes(t *testing.T) {
	t.Parallel()

	helm, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm is not installed")
	}

	k8sClient, _ := testutils.StartEnvTest(t, nil, "", nil, nil)
	k8sClient = client.WithFieldValidation(k8sClient, metav1.FieldValidationStrict)

	tests := []struct {
		platformType string
		ingressClass string
	}{
		{platformType: platform.K8S, ingressClass: "ingress.className=nginx"},
		{platformType: platform.Openshift, ingressClass: "ingress.ingressClassName=nginx"},
	}

	for _, tt := range tests {
		t.Run(tt.platformType, func(t *testing.T) {
			t.Parallel()

			testDir := t.TempDir()

			require.NoError(t, CopyTemplate(
				ctrl.LoggerInto(context.Background(), logr.Discard()),
				HelmChartDeploymentScriptType,
				testDir,
				"../../build",
				&model.ConfigGoTemplating{
					Name:         "c-name",
					PlatformType: tt.platformType,
					Lang:         "go",
					DnsWildcard:  "mydomain.example.com",
					GitURL:       "https://example.com",
				},
			))

			var stderr bytes.Buffer

			cmd := exec.Command(helm, "template", "c-name", filepath.Join(testDir, "deploy-templates"),
				"--namespace", "default",
				"--kube-version", "1.34.0",
				"--set", "ingress.enabled=true",
				"--set", tt.ingressClass,
				"--set", "autoscaling.enabled=true",
				"--set", "autoscaling.targetMemoryUtilizationPercentage=80",
			)
			cmd.Stderr = &stderr

			manifests, err := cmd.Output()
			require.NoError(t, err, stderr.String())

			var kinds []string

			decoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(manifests), 4096)

			for {
				obj := &unstructured.Unstructured{}

				err := decoder.Decode(&obj.Object)
				if errors.Is(err, io.EOF) {
					break
				}

				require.NoError(t, err)

				if len(obj.Object) == 0 {
					continue
				}

				obj.SetNamespace("default")
				kinds = append(kinds, obj.GetKind())

				assert.NoError(t, k8sClient.Create(context.Background(), obj, client.DryRunAll), obj.GetKind())

				// The API accepts both objects without these optional fields.
				switch obj.GetKind() {
				case "Ingress":
					class, _, err := unstructured.NestedString(obj.Object, "spec", "ingressClassName")
					require.NoError(t, err)
					assert.Equal(t, "nginx", class)
				case "HorizontalPodAutoscaler":
					metrics, _, err := unstructured.NestedSlice(obj.Object, "spec", "metrics")
					require.NoError(t, err)
					assert.Len(t, metrics, 2)
				}
			}

			assert.Subset(t, kinds, []string{"Deployment", "Ingress", "HorizontalPodAutoscaler"})
		})
	}
}
