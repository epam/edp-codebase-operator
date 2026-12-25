package webhook

import (
	"regexp"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/controllers/gitserver"
)

var _ = Describe("GitServer CRD", func() {
	// The spec is raw, so that an absent field stays absent in the request.
	newGitServer := func(spec map[string]any) *unstructured.Unstructured {
		spec["gitHost"] = "git.example.com"
		spec["httpsPort"] = int64(443)

		gitServer := &unstructured.Unstructured{Object: map[string]any{"spec": spec}}
		gitServer.SetGroupVersionKind(codebaseApi.GroupVersion.WithKind("GitServer"))
		gitServer.SetGenerateName("git-server-")
		gitServer.SetNamespace("default")

		return gitServer
	}

	DescribeTable("accepts a GitServer",
		func(spec map[string]any) {
			gitServer := newGitServer(spec)

			Expect(k8sClient.Create(ctx, gitServer)).To(Succeed())
			Expect(k8sClient.Delete(ctx, gitServer)).To(Succeed())
		},
		Entry("secretRef and no SSH field", map[string]any{
			"secretRef": map[string]any{"name": "git-secret"},
		}),
		Entry("nameSshKeySecret with the SSH fields", map[string]any{
			"nameSshKeySecret": "git-secret", "gitUser": "git", "sshPort": int64(22),
		}),
		Entry("nameSshKeySecret without the other SSH fields", map[string]any{
			"nameSshKeySecret": "git-secret",
		}),
		Entry("secretRef with gitlab", map[string]any{
			"secretRef": map[string]any{"name": "git-secret"}, "gitProvider": "gitlab",
		}),
		Entry("secretRef with gerrit", map[string]any{
			"secretRef": map[string]any{"name": "git-secret"}, "gitProvider": "gerrit",
		}),
		Entry("both secret fields", map[string]any{
			"secretRef": map[string]any{"name": "git-secret"}, "nameSshKeySecret": "git-secret",
		}),
		Entry("neither secret field", map[string]any{}),
	)

	DescribeTable("accepts the patch command of the status error",
		func(provider string) {
			gitServer := newGitServer(map[string]any{"nameSshKeySecret": "git-secret", "gitProvider": provider})
			Expect(k8sClient.Create(ctx, gitServer)).To(Succeed())
			DeferCleanup(func() {
				Expect(k8sClient.Delete(ctx, gitServer)).To(Succeed())
			})

			key := client.ObjectKeyFromObject(gitServer)
			reconcileGitServer := func() *codebaseApi.GitServer {
				_, err := gitserver.NewReconcileGitServer(k8sClient).Reconcile(ctx, reconcile.Request{NamespacedName: key})
				Expect(err).NotTo(HaveOccurred())

				got := &codebaseApi.GitServer{}
				Expect(k8sClient.Get(ctx, key, got)).To(Succeed())

				return got
			}

			statusError := reconcileGitServer().Status.Error
			command := regexp.MustCompile(`(?m)^kubectl patch gitserver (\S+) -n (\S+) --type merge -p '(.+)'$`).
				FindStringSubmatch(statusError)
			Expect(command).NotTo(BeNil(), "no patch command in: %s", statusError)
			Expect(command[1:3]).To(Equal([]string{key.Name, key.Namespace}))

			Expect(k8sClient.Patch(ctx, gitServer, client.RawPatch(types.MergePatchType, []byte(command[3])))).To(Succeed())

			patched := reconcileGitServer()
			Expect(patched.Spec.SecretRef).To(Equal(&codebaseApi.GitServerSecretRef{Name: "git-secret"}))
			Expect(patched.Spec.NameSshKeySecret).To(Equal("git-secret"))
			Expect(patched.Status.Error).To(ContainSubstring("failed to get GitServer secret git-secret"))
		},
		Entry("github", codebaseApi.GitProviderGithub),
		Entry("gerrit", codebaseApi.GitProviderGerrit),
	)

	DescribeTable("rejects a GitServer with an empty secret name",
		func(spec map[string]any, message string) {
			err := k8sClient.Create(ctx, newGitServer(spec))

			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got: %v", err)
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
		Entry("secretRef without name", map[string]any{
			"secretRef": map[string]any{},
		}, "spec.secretRef.name"),
		Entry("secretRef with an empty name", map[string]any{
			"secretRef": map[string]any{"name": ""},
		}, "spec.secretRef.name"),
		Entry("an empty nameSshKeySecret", map[string]any{
			"nameSshKeySecret": "",
		}, "spec.nameSshKeySecret"),
	)
})
