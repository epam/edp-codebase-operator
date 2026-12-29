package webhook

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

// The spec is raw, so that an absent field stays absent in the request.
func newGitServer(spec map[string]any) *unstructured.Unstructured {
	spec["gitHost"] = "git.example.com"
	spec["httpsPort"] = int64(443)

	gitServer := &unstructured.Unstructured{Object: map[string]any{"spec": spec}}
	gitServer.SetGroupVersionKind(codebaseApi.GroupVersion.WithKind("GitServer"))
	gitServer.SetGenerateName("git-server-")
	gitServer.SetNamespace("default")

	return gitServer
}

var _ = Describe("GitServer CRD", func() {
	DescribeTable("accepts a GitServer",
		func(spec map[string]any) {
			gitServer := newGitServer(spec)

			Expect(k8sClient.Create(ctx, gitServer)).To(Succeed())
			Expect(k8sClient.Delete(ctx, gitServer)).To(Succeed())
		},
		Entry("secretRef and no old field", map[string]any{
			"secretRef": map[string]any{"name": "git-secret"},
		}),
		Entry("the old fields, as the chart of 3.17 writes them", map[string]any{
			"nameSshKeySecret": "git-secret", "gitUser": "git", "sshPort": int64(22),
		}),
		Entry("nameSshKeySecret without the other old fields", map[string]any{
			"nameSshKeySecret": "git-secret",
		}),
		Entry("old fields with empty values", map[string]any{
			"nameSshKeySecret": "", "gitUser": "", "sshPort": int64(0),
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

	It("adds no old field to a new GitServer", func() {
		raw := newGitServer(map[string]any{"secretRef": map[string]any{"name": "git-secret"}})
		Expect(k8sClient.Create(ctx, raw)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, raw)).To(Succeed()) })

		typed := &codebaseApi.GitServer{
			ObjectMeta: metav1.ObjectMeta{GenerateName: "git-server-", Namespace: "default"},
			Spec: codebaseApi.GitServerSpec{
				GitHost:   "git.example.com",
				HttpsPort: 443,
				SecretRef: &codebaseApi.GitServerSecretRef{Name: "git-secret"},
			},
		}
		Expect(k8sClient.Create(ctx, typed)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, typed)).To(Succeed()) })

		for _, name := range []string{raw.GetName(), typed.Name} {
			got := &unstructured.Unstructured{}
			got.SetGroupVersionKind(codebaseApi.GroupVersion.WithKind("GitServer"))
			Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: "default", Name: name}, got)).To(Succeed())

			Expect(got.Object["spec"]).To(And(
				HaveKey("secretRef"),
				Not(HaveKey("gitUser")),
				Not(HaveKey("sshPort")),
				Not(HaveKey("nameSshKeySecret")),
			))
		}
	})

	DescribeTable("rejects a GitServer with an empty secret name",
		func(secretRef map[string]any) {
			err := k8sClient.Create(ctx, newGitServer(map[string]any{"secretRef": secretRef}))

			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got: %v", err)
			Expect(err).To(MatchError(ContainSubstring("spec.secretRef.name")))
		},
		Entry("secretRef without name", map[string]any{}),
		Entry("secretRef with an empty name", map[string]any{"name": ""}),
	)
})
