package webhook

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

var _ = Describe("GitServer CRD", func() {
	const exactlyOne = "exactly one of secretRef and nameSshKeySecret must be set"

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

	DescribeTable("accepts a GitServer with exactly one secret field",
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
		Entry("nameSshKeySecret with gerrit", map[string]any{
			"nameSshKeySecret": "git-secret", "gitProvider": "gerrit", "sshPort": int64(29418),
		}),
	)

	It("rejects secretRef with gerrit", func() {
		err := k8sClient.Create(ctx, newGitServer(map[string]any{
			"secretRef": map[string]any{"name": "git-secret"}, "gitProvider": "gerrit",
		}))

		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got: %v", err)
		Expect(err).To(MatchError(ContainSubstring(
			"secretRef is not supported with gitProvider gerrit: use nameSshKeySecret")))
	})

	DescribeTable("rejects a GitServer with an ambiguous or missing secret name",
		func(spec map[string]any, message string) {
			err := k8sClient.Create(ctx, newGitServer(spec))

			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got: %v", err)
			Expect(err).To(MatchError(ContainSubstring(message)))
		},
		Entry("both fields", map[string]any{
			"secretRef": map[string]any{"name": "git-secret"}, "nameSshKeySecret": "git-secret",
		}, exactlyOne),
		Entry("neither field", map[string]any{}, exactlyOne),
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
