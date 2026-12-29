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

var _ = Describe("GitServer CRD", func() {
	DescribeTable("accepts a GitServer",
		func(spec map[string]any) {
			gitServer := newGitServer(spec)

			Expect(k8sClient.Create(ctx, gitServer)).To(Succeed())
			Expect(k8sClient.Delete(ctx, gitServer)).To(Succeed())
		},
		Entry("url, secretRef and no old field", map[string]any{
			"url": "https://git.example.com", "secretRef": map[string]any{"name": "git-secret"},
		}),
		Entry("the old fields, as the chart of 3.17 writes them", map[string]any{
			"gitHost": "git.example.com", "httpsPort": int64(443),
			"nameSshKeySecret": "git-secret", "gitUser": "git", "sshPort": int64(22),
		}),
		Entry("nameSshKeySecret without the other old fields", map[string]any{
			"nameSshKeySecret": "git-secret",
		}),
		Entry("old fields with empty values", map[string]any{
			"nameSshKeySecret": "", "gitUser": "", "sshPort": int64(0), "gitHost": "", "httpsPort": int64(0),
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
		raw := newGitServer(map[string]any{
			"url": "https://git.example.com", "secretRef": map[string]any{"name": "git-secret"},
		})
		Expect(k8sClient.Create(ctx, raw)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, raw)).To(Succeed()) })

		typed := &codebaseApi.GitServer{
			ObjectMeta: metav1.ObjectMeta{GenerateName: "git-server-", Namespace: "default"},
			Spec: codebaseApi.GitServerSpec{
				URL:       "https://git.example.com",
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
				HaveKeyWithValue("url", "https://git.example.com"),
				HaveKey("secretRef"),
				Not(HaveKey("gitHost")),
				Not(HaveKey("httpsPort")),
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

	DescribeTable("agrees with GitServer.CheckURL",
		func(serverURL, gitProvider string, refused bool) {
			spec := map[string]any{"url": serverURL}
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
		serverURL := "https://" + strings.Repeat("a", 512)

		Expect(k8sClient.Create(ctx, newGitServer(map[string]any{"url": serverURL}), client.DryRunAll)).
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
