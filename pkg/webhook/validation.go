package webhook

import (
	"fmt"
	"strings"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

var allowedCodebaseSettings = map[string][]string{
	"add_repo_strategy": {
		"clone",
		"create",
		"import",
	},
	"language": {
		"c",
		"container",
		"cpp",
		"csharp",
		"dotnet",
		"go",
		"hcl",
		"helm",
		"java",
		"javascript",
		"other",
		"python",
		"rego",
		"terraform",
	},
}

func IsCodebaseValid(codebase *codebaseApi.Codebase) error {
	if !containSettings(allowedCodebaseSettings["add_repo_strategy"], string(codebase.Spec.Strategy)) {
		return fmt.Errorf("provided unsupported repository strategy: %s", string(codebase.Spec.Strategy))
	}

	if codebase.Spec.Versioning.Type != codebaseApi.VersioningTypDefault &&
		(codebase.Spec.Versioning.StartFrom == nil || *codebase.Spec.Versioning.StartFrom == "") {
		return fmt.Errorf("versioning start from is required when versioning type is not default")
	}

	if strings.HasSuffix(codebase.Spec.GitUrlPath, " ") {
		return fmt.Errorf("gitUrlPath should not end with space")
	}

	return nil
}

func checkLanguage(codebase *codebaseApi.Codebase) error {
	if !containSettings(allowedCodebaseSettings["language"], codebase.Spec.Lang) {
		return fmt.Errorf("provided unsupported language: %s", codebase.Spec.Lang)
	}

	return nil
}

func validateCodBaseName(name string) error {
	if strings.Contains(name, "--") {
		return fmt.Errorf("codebase name shouldn't contain '--' symbol")
	}

	return nil
}

func containSettings(slice []string, value string) bool {
	for _, element := range slice {
		if strings.EqualFold(element, value) {
			return true
		}
	}

	return false
}
