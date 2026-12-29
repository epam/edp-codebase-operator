package webhook

import (
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/discovery"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/testutils"
)

var _ = Describe("GitServer CRD upgrade from 3.17", Ordered, func() {
	var (
		upgradeClient client.Client
		key           = client.ObjectKey{Namespace: "default", Name: "legacy-git-server"}
	)

	get := func() *codebaseApi.GitServer {
		gitServer := &codebaseApi.GitServer{}
		Expect(upgradeClient.Get(ctx, key, gitServer)).To(Succeed())

		return gitServer
	}

	writeStatus := func(status codebaseApi.GitServerStatus) {
		gitServer := get()
		gitServer.Status = status

		Expect(upgradeClient.Status().Update(ctx, gitServer)).To(Succeed())
		Expect(get().Status).To(Equal(status))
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

		legacy := newGitServer(map[string]any{
			"gitProvider": "gitlab", "gitHost": "git.example.com", "httpsPort": int64(8443),
			"nameSshKeySecret": "git-secret", "gitUser": "legacy-user", "sshPort": int64(22),
		})
		legacy.SetName(key.Name)
		Expect(upgradeClient.Create(ctx, legacy)).To(Succeed())

		writeStatus(codebaseApi.GitServerStatus{Status: "ok", Connected: true})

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
			probe := newGitServer(map[string]any{
				"url": "https://git.example.com", "secretRef": map[string]any{"name": "git-secret"},
			})

			return upgradeClient.Create(ctx, probe, client.DryRunAll)
		}).WithTimeout(30 * time.Second).WithPolling(200 * time.Millisecond).Should(Succeed())
	})

	It("reads the legacy GitServer", func() {
		gitServer := get()

		Expect(gitServer.Spec.GitProvider).To(Equal(codebaseApi.GitProviderGitlab))
		Expect(gitServer.Spec.URL).To(BeEmpty())
		Expect(gitServer.Spec.GitHost).To(Equal("git.example.com"))
		Expect(gitServer.Spec.HttpsPort).To(Equal(int32(8443)))
		Expect(gitServer.Spec.NameSshKeySecret).To(Equal("git-secret"))
		Expect(gitServer.Spec.GitUser).To(Equal("legacy-user"))
		Expect(gitServer.Spec.SshPort).To(Equal(int32(22)))
		Expect(gitServer.Spec.SecretRef).To(BeNil())
		Expect(gitServer.Status.Connected).To(BeTrue())
	})

	It("accepts a status write", func() {
		writeStatus(codebaseApi.GitServerStatus{Status: "failed", Error: "status of 3.18"})
	})

	It("accepts a label change", func() {
		patch := client.RawPatch(types.MergePatchType, []byte(`{"metadata":{"labels":{"team":"platform"}}}`))

		Expect(upgradeClient.Patch(ctx, get(), patch)).To(Succeed())
		Expect(get().Labels).To(HaveKeyWithValue("team", "platform"))
	})

	It("accepts the patch that only adds url and secretRef, and a status write after it", func() {
		want := get().Spec
		want.URL = "https://git.example.com:8443"
		want.SecretRef = &codebaseApi.GitServerSecretRef{Name: "git-secret"}
		patch := client.RawPatch(types.MergePatchType, []byte(
			`{"spec":{"url":"https://git.example.com:8443","secretRef":{"name":"git-secret"}}}`))

		Expect(upgradeClient.Patch(ctx, get(), patch)).To(Succeed())
		Expect(get().Spec).To(Equal(want))

		writeStatus(codebaseApi.GitServerStatus{Status: "failed", Error: "status after the move"})
	})

	It("accepts the GitServer of the 3.17 chart after the move", func() {
		want := get().Spec
		want.URL = ""
		want.SecretRef = nil
		patch := client.RawPatch(types.MergePatchType, []byte(
			`{"spec":{"url":null,"secretRef":null,"nameSshKeySecret":"git-secret","gitUser":"legacy-user","sshPort":22}}`))

		Expect(upgradeClient.Patch(ctx, get(), patch)).To(Succeed())
		Expect(get().Spec).To(Equal(want))
	})
})
