package webhook

import (
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/discovery"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/controllers/gitserver"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

var _ = Describe("GitServer CRD upgrade from 3.17", Ordered, func() {
	const finalizer = "example.com/finalizer"

	var (
		upgradeClient client.Client
		key           = client.ObjectKey{Namespace: "default", Name: "legacy-git-server"}
		deletedKey    = client.ObjectKey{Namespace: "default", Name: "deleted-git-server"}
	)

	get := func(key client.ObjectKey) *unstructured.Unstructured {
		gitServer := newGitServer(nil)
		Expect(upgradeClient.Get(ctx, key, gitServer)).To(Succeed())

		return gitServer
	}

	patch := func(key client.ObjectKey, body string) error {
		return upgradeClient.Patch(ctx, get(key), client.RawPatch(types.MergePatchType, []byte(body)))
	}

	BeforeAll(func() {
		// A separate API server: the CRD of the suite must stay unchanged.
		env := &envtest.Environment{
			// The variable USE_EXISTING_CLUSTER must not select a real cluster: the test replaces the CRD.
			UseExistingCluster: ptr.To(false),
			// Operator v2.38.0 is the release of platform 3.17.
			CRDDirectoryPaths:     []string{filepath.Join("testdata", "gitserver_crd_v2.38.0.yaml")},
			ErrorIfCRDPathMissing: true,
			BinaryAssetsDirectory: testutils.GetFirstFoundEnvTestBinaryDir(),
		}

		DeferCleanup(env.Stop)

		config, err := env.Start()
		Expect(err).NotTo(HaveOccurred())

		discoveryClient, err := discovery.NewDiscoveryClientForConfig(config)
		Expect(err).NotTo(HaveOccurred())
		serverVersion, err := discoveryClient.ServerVersion()
		Expect(err).NotTo(HaveOccurred())
		AddReportEntry("kube-apiserver", serverVersion.GitVersion)

		upgradeClient, err = client.New(config, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())

		for _, k := range []client.ObjectKey{key, deletedKey} {
			legacy := newGitServer(legacySpec())
			legacy.SetName(k.Name)
			legacy.SetFinalizers([]string{finalizer})
			Expect(upgradeClient.Create(ctx, legacy)).To(Succeed())
			Expect(legacy.Object["spec"]).To(Equal(legacySpec()))
		}

		_, err = envtest.InstallCRDs(config, envtest.CRDInstallOptions{
			Paths: []string{
				filepath.Join("..", "..", "config", "crd", "bases", "v2.edp.epam.com_gitservers.yaml"),
			},
			ErrorIfPathMissing: true,
		})
		Expect(err).NotTo(HaveOccurred())

		// The API server serves the new schema some time after the CRD update.
		// The 3.17 schema refuses a GitServer without gitHost, httpsPort and nameSshKeySecret.
		Eventually(func() error {
			return upgradeClient.Create(ctx, newGitServer(validSpec()), client.DryRunAll)
		}).WithTimeout(30 * time.Second).WithPolling(200 * time.Millisecond).Should(Succeed())
	})

	It("reads the legacy GitServer without the fields of 3.17", func() {
		Expect(get(key).Object["spec"]).To(Equal(map[string]any{"gitProvider": "gitlab"}))
	})

	It("accepts the status error of the operator", func() {
		_, err := gitserver.NewReconcileGitServer(upgradeClient).
			Reconcile(ctx, reconcile.Request{NamespacedName: key})
		Expect(err).NotTo(HaveOccurred())

		got := &codebaseApi.GitServer{}
		Expect(upgradeClient.Get(ctx, key, got)).To(Succeed())
		Expect(got.Status).To(Equal(codebaseApi.GitServerStatus{
			Status: "failed",
			Error: "GitServer legacy-git-server has no url: set spec.url, " +
				"for example https://git.example.com or https://git.example.com:8443\n" +
				"GitServer legacy-git-server has no secretRef: set spec.secretRef.name",
		}))
	})

	It("accepts a label change", func() {
		Expect(patch(key, `{"metadata":{"labels":{"team":"platform"}}}`)).To(Succeed())
		Expect(get(key).GetLabels()).To(HaveKeyWithValue("team", "platform"))
	})

	It("accepts the delete of a legacy GitServer with a finalizer", func() {
		Expect(upgradeClient.Delete(ctx, get(deletedKey))).To(Succeed())
		Expect(get(deletedKey).GetDeletionTimestamp()).NotTo(BeNil())

		Expect(patch(deletedKey, `{"metadata":{"finalizers":null}}`)).To(Succeed())
		Expect(apierrors.IsNotFound(upgradeClient.Get(ctx, deletedKey, newGitServer(nil)))).To(BeTrue())
	})

	DescribeTable("refuses a spec patch that sets only one of url and secretRef",
		func(body, missing string) {
			err := patch(key, body)

			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got: %v", err)
			Expect(err).To(MatchError(ContainSubstring("spec." + missing + ": Required value")))
		},
		Entry("url", `{"spec":{"url":"https://git.example.com:8443"}}`, "secretRef"),
		Entry("secretRef", `{"spec":{"secretRef":{"name":"git-secret"}}}`, "url"),
	)

	It("accepts one patch that sets url and secretRef, and a status write after it", func() {
		Expect(patch(key, `{"spec":{"url":"https://git.example.com:8443","secretRef":{"name":"git-secret"}}}`)).
			To(Succeed())
		Expect(get(key).Object["spec"]).To(Equal(map[string]any{
			"gitProvider": "gitlab",
			"url":         "https://git.example.com:8443",
			"secretRef":   map[string]any{"name": "git-secret"},
		}))

		got := &codebaseApi.GitServer{}
		Expect(upgradeClient.Get(ctx, key, got)).To(Succeed())

		got.Status = codebaseApi.GitServerStatus{Status: "ok", Connected: true}
		Expect(upgradeClient.Status().Update(ctx, got)).To(Succeed())
	})
})
