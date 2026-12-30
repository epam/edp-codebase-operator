package webhook

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	admissionv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	ctrlwebhook "sigs.k8s.io/controller-runtime/pkg/webhook"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

var _ = Describe("protected label webhook", Ordered, func() {
	const (
		updateDenied = "resource contains label that protects it from modification"
		deleteDenied = "resource contains label that protects it from deletion"
	)

	meta := func(name, protection string) metav1.ObjectMeta {
		return metav1.ObjectMeta{
			Name: name, Namespace: "default", Labels: map[string]string{protectedLabel: protection},
		}
	}

	newProtectedGitServer := func(name, protection string) client.Object {
		return &codebaseApi.GitServer{
			ObjectMeta: meta(name, protection),
			Spec: codebaseApi.GitServerSpec{
				URL:       "https://git.example.com",
				SecretRef: &codebaseApi.GitServerSecretRef{Name: "git-secret"},
			},
		}
	}

	newProtectedImageStream := func(name, protection string) client.Object {
		return &codebaseApi.CodebaseImageStream{
			ObjectMeta: meta(name, protection),
			Spec:       codebaseApi.CodebaseImageStreamSpec{Codebase: "app", ImageName: "registry.example.com/app"},
		}
	}

	changeSpec := func(obj client.Object) {
		switch o := obj.(type) {
		case *codebaseApi.GitServer:
			o.Spec.URL = "https://git2.example.com"
		case *codebaseApi.CodebaseImageStream:
			o.Spec.ImageName = "registry.example.com/app2"
		default:
			Fail("no spec change for this type")
		}
	}

	BeforeAll(func() {
		options := envtest.WebhookInstallOptions{
			Paths: []string{filepath.Join("..", "..", "config", "webhook", "manifests.yaml")},
		}
		DeferCleanup(options.Cleanup)
		Expect(options.PrepWithoutInstalling()).To(Succeed())
		Expect(options.ValidatingWebhooks).To(HaveLen(1))

		config := options.ValidatingWebhooks[0]
		config.Webhooks = slices.DeleteFunc(config.Webhooks, func(w admissionv1.ValidatingWebhook) bool {
			return w.Name != "gitserver.epam.com" && w.Name != "codebaseimagestream.epam.com"
		})
		Expect(config.Webhooks).To(HaveLen(2))

		for i := range config.Webhooks {
			// Fail makes the API server refuse a request that the handler does not answer.
			Expect(config.Webhooks[i].FailurePolicy).To(HaveValue(Equal(admissionv1.Fail)))
			// The manifest has no CREATE for these types.
			config.Webhooks[i].Rules[0].Operations = []admissionv1.OperationType{
				admissionv1.Create, admissionv1.Update, admissionv1.Delete,
			}
		}

		mgr, err := ctrl.NewManager(cfg, ctrl.Options{
			Scheme:  k8sClient.Scheme(),
			Metrics: metricsserver.Options{BindAddress: "0"},
			WebhookServer: ctrlwebhook.NewServer(ctrlwebhook.Options{
				Host:    options.LocalServingHost,
				Port:    options.LocalServingPort,
				CertDir: options.LocalServingCertDir,
			}),
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(RegisterValidationWebHook(mgr)).To(Succeed())

		mgrCtx, stop := context.WithCancel(ctx)
		stopped := make(chan error, 1)

		go func() { stopped <- mgr.Start(mgrCtx) }()

		DeferCleanup(func() {
			stop()
			Expect(<-stopped).To(Succeed())
		})

		probe := newProtectedGitServer("protected-probe", deleteOperation)
		Expect(k8sClient.Create(ctx, probe)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, probe)).To(Succeed()) })

		Expect(options.Install(cfg)).To(Succeed())
		DeferCleanup(func() {
			Expect(k8sClient.Delete(ctx, config)).To(Succeed())
			// The API server drops the webhooks with a delay.
			Eventually(func() error {
				return k8sClient.Delete(ctx, probe, client.DryRunAll)
			}).WithTimeout(30 * time.Second).Should(Succeed())
		})

		Eventually(func() error {
			return k8sClient.Delete(ctx, probe, client.DryRunAll)
		}).WithTimeout(30 * time.Second).Should(MatchError(ContainSubstring(deleteDenied)))
	})

	DescribeTable("answers a create, an update and a delete",
		func(newObject func(name, protection string) client.Object) {
			By("allowing the requests for an object without protection")

			open := newObject("open", "")
			Expect(k8sClient.Create(ctx, open)).To(Succeed())
			changeSpec(open)
			Expect(k8sClient.Update(ctx, open)).To(Succeed())
			Expect(k8sClient.Delete(ctx, open)).To(Succeed())

			By("refusing the update and the delete of a protected object")

			protected := newObject("protected", updateOperation+"-"+deleteOperation)
			Expect(k8sClient.Create(ctx, protected)).To(Succeed())
			changeSpec(protected)
			Expect(k8sClient.Update(ctx, protected)).To(MatchError(ContainSubstring(updateDenied)))
			Expect(k8sClient.Delete(ctx, protected)).To(MatchError(ContainSubstring(deleteDenied)))

			By("allowing the removal of the protection")

			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(protected), protected)).To(Succeed())
			protected.SetLabels(nil)
			Expect(k8sClient.Update(ctx, protected)).To(Succeed())
			Expect(k8sClient.Delete(ctx, protected)).To(Succeed())
		},
		Entry("GitServer", newProtectedGitServer),
		Entry("CodebaseImageStream", newProtectedImageStream),
	)
})
