package webhook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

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
	gitServer := &unstructured.Unstructured{Object: map[string]any{"spec": spec}}
	gitServer.SetGroupVersionKind(codebaseApi.GroupVersion.WithKind("GitServer"))
	gitServer.SetGenerateName("git-server-")
	gitServer.SetNamespace("default")

	return gitServer
}

func validSpec() map[string]any {
	return map[string]any{
		"url": "https://git.example.com", "secretRef": map[string]any{"name": "git-secret"},
	}
}

func legacySpec() map[string]any {
	return map[string]any{
		"gitProvider": "gitlab", "gitHost": "git.example.com", "httpsPort": int64(8443),
		"nameSshKeySecret": "git-secret", "gitUser": "legacy-user", "sshPort": int64(22),
	}
}

var _ = Describe("GitServer CRD", func() {
	DescribeTable("accepts a GitServer",
		func(gitProvider string) {
			spec := validSpec()
			if gitProvider != "" {
				spec["gitProvider"] = gitProvider
			}

			gitServer := newGitServer(spec)

			Expect(k8sClient.Create(ctx, gitServer)).To(Succeed())
			Expect(k8sClient.Delete(ctx, gitServer)).To(Succeed())
		},
		Entry("without gitProvider", ""),
		Entry("gitlab", "gitlab"),
		Entry("gerrit", "gerrit"),
	)

	DescribeTable("refuses a GitServer without url or secretRef",
		func(spec map[string]any, missing ...string) {
			err := k8sClient.Create(ctx, newGitServer(spec))

			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got: %v", err)

			for _, field := range missing {
				Expect(err).To(MatchError(ContainSubstring("spec." + field + ": Required value")))
			}
		},
		Entry("url only", map[string]any{"url": "https://git.example.com"}, "secretRef"),
		Entry("secretRef only", map[string]any{"secretRef": map[string]any{"name": "git-secret"}}, "url"),
		Entry("the spec of the 3.17 chart", legacySpec(), "url", "secretRef"),
	)

	It("refuses a GitServer without spec", func() {
		noSpec := newGitServer(nil)
		unstructured.RemoveNestedField(noSpec.Object, "spec")

		err := k8sClient.Create(ctx, noSpec)

		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got: %v", err)
		Expect(err).To(MatchError(ContainSubstring("spec: Required value")))
	})

	It("does not store the fields of 3.17", func() {
		spec := legacySpec()
		spec["url"] = "https://git.example.com:8443"
		spec["secretRef"] = map[string]any{"name": "git-secret"}
		gitServer := newGitServer(spec)

		strict := client.WithFieldValidation(k8sClient, metav1.FieldValidationStrict)
		err := strict.Create(ctx, gitServer.DeepCopy())
		Expect(apierrors.IsBadRequest(err)).To(BeTrue(), "got: %v", err)
		Expect(err).To(MatchError(ContainSubstring(`strict decoding error: unknown field "spec.gitHost", ` +
			`unknown field "spec.gitUser", unknown field "spec.httpsPort", ` +
			`unknown field "spec.nameSshKeySecret", unknown field "spec.sshPort"`)))

		Expect(k8sClient.Create(ctx, gitServer)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, gitServer)).To(Succeed()) })

		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(gitServer), gitServer)).To(Succeed())
		Expect(gitServer.Object["spec"]).To(Equal(map[string]any{
			"gitProvider": "gitlab",
			"url":         "https://git.example.com:8443",
			"secretRef":   map[string]any{"name": "git-secret"},
		}))
	})

	DescribeTable("rejects a GitServer with an empty secret name",
		func(secretRef map[string]any) {
			spec := validSpec()
			spec["secretRef"] = secretRef

			err := k8sClient.Create(ctx, newGitServer(spec))

			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "got: %v", err)
			Expect(err).To(MatchError(ContainSubstring("spec.secretRef.name")))
		},
		Entry("secretRef without name", map[string]any{}),
		Entry("secretRef with an empty name", map[string]any{"name": ""}),
	)

	DescribeTable("agrees with GitServer.CheckURL",
		func(serverURL, gitProvider string, refused bool) {
			spec := validSpec()
			spec["url"] = serverURL

			if gitProvider != "" {
				spec["gitProvider"] = gitProvider
			}

			typed := &codebaseApi.GitServer{
				Spec: codebaseApi.GitServerSpec{URL: serverURL, GitProvider: gitProvider},
			}
			checkErr := typed.CheckURL()
			createErr := k8sClient.Create(ctx, newGitServer(spec), client.DryRunAll)

			if !refused {
				Expect(checkErr).NotTo(HaveOccurred())
				Expect(createErr).NotTo(HaveOccurred())

				return
			}

			Expect(checkErr).To(HaveOccurred())
			Expect(apierrors.IsInvalid(createErr)).To(BeTrue(), "got: %v", createErr)

			_, rule, found := strings.Cut(checkErr.Error(), "spec.url must be ")
			if !found {
				Expect(serverURL).To(BeEmpty())

				rule = "https://host or https://host:port, "
			}

			Expect(createErr).To(MatchError(And(
				ContainSubstring("spec.url: Invalid value"),
				ContainSubstring("must be "+rule),
			)))
		},
		gitServerURLEntries(),
	)

	It("refuses a url above the length limit", func() {
		spec := validSpec()
		spec["url"] = "https://" + strings.Repeat("a", 512)

		Expect(k8sClient.Create(ctx, newGitServer(spec), client.DryRunAll)).
			To(MatchError(ContainSubstring("spec.url: Too long: may not be more than 512")))
	})
})

func gitServerURLEntries() []TableEntry {
	data, err := os.ReadFile(filepath.Join("..", "..", "api", "v1", "testdata", "gitserver_urls.json"))
	if err != nil {
		panic(err)
	}

	var cases []struct {
		Name        string `json:"name"`
		URL         string `json:"url"`
		GitProvider string `json:"gitProvider"`
		Refused     bool   `json:"refused"`
	}

	if err := json.Unmarshal(data, &cases); err != nil {
		panic(err)
	}

	entries := make([]TableEntry, 0, len(cases))
	for _, c := range cases {
		entries = append(entries, Entry(c.Name, c.URL, c.GitProvider, c.Refused))
	}

	return entries
}
