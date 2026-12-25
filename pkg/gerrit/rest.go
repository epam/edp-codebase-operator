package gerrit

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"

	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
)

const (
	restTimeout     = 30 * time.Second
	maxAnswerBytes  = 1 << 20
	maxErrorAnswer  = 1024
	projectEndpoint = "/a/projects/{project}"

	// Gerrit starts each JSON answer with this line.
	jsonGuard = ")]}'\n"
)

// RESTClient manages Gerrit projects of a GitServer with secretRef.
//   - Each request reads the GitServer secret.
//   - An unexpected answer is an error with the HTTP status and the answer, without the credentials.
type RESTClient struct {
	http *resty.Client
}

// NewRESTClient changes the redirect policy, the cookie jar, the timeout and the response size limit of httpClient.
func NewRESTClient(httpClient *resty.Client) *RESTClient {
	// net/http follows a 301, 302 or 303 of a PUT with a GET: a login page would count as success.
	httpClient.SetRedirectPolicy(resty.RedirectPolicyFunc(func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}))
	// GitServers with different users can share a host.
	httpClient.SetCookieJar(nil)
	httpClient.SetTimeout(restTimeout)
	httpClient.SetResponseBodyLimit(maxAnswerBytes)

	return &RESTClient{http: httpClient}
}

func CheckConnection(ctx context.Context, access *gitaccess.Access, transport *http.Transport) error {
	server, err := access.HTTPS(ctx)
	if err != nil {
		return err
	}

	return gitprovider.ConnectionCheck{
		Provider: "Gerrit",
		URL:      server.URL + "/a/accounts/self",
		Authorize: func(_ context.Context, req *http.Request) error {
			req.SetBasicAuth(server.Username, server.Token)

			return nil
		},
		IsAnswer: isAPIAnswer,
	}.Run(ctx, transport)
}

func (c *RESTClient) ProjectExists(ctx context.Context, access *gitaccess.Access, project string) (bool, error) {
	status, err := c.send(ctx, access, http.MethodGet, projectEndpoint, project, nil, http.StatusOK)
	if status == http.StatusNotFound {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("failed to get Gerrit project %s: %w", project, err)
	}

	return true, nil
}

// CreateProject creates a project without commits. A project that exists is not an error.
func (c *RESTClient) CreateProject(ctx context.Context, access *gitaccess.Access, project string) error {
	status, err := c.send(ctx, access, http.MethodPut, projectEndpoint, project, struct{}{}, http.StatusCreated)

	// Gerrit also answers 409 when the name of another project differs only in letter case.
	if status == http.StatusConflict {
		exists, existsErr := c.ProjectExists(ctx, access, project)
		if existsErr != nil {
			return fmt.Errorf("failed to create Gerrit project %s: %w: %w", project, err, existsErr)
		}

		if exists {
			return nil
		}
	}

	if err != nil {
		return fmt.Errorf("failed to create Gerrit project %s: %w", project, err)
	}

	return nil
}

// SetHead needs a branch that exists.
func (c *RESTClient) SetHead(ctx context.Context, access *gitaccess.Access, project, branch string) error {
	_, err := c.send(ctx, access, http.MethodPut, projectEndpoint+"/HEAD", project,
		map[string]string{"ref": "refs/heads/" + branch},
		http.StatusOK)
	if err != nil {
		return fmt.Errorf("failed to set HEAD of Gerrit project %s: %w", project, err)
	}

	return nil
}

// send returns the HTTP status also with the error of an unexpected answer. The status is 0 without a complete answer.
func (c *RESTClient) send(
	ctx context.Context,
	access *gitaccess.Access,
	method, endpoint, project string,
	body any,
	wantStatus int,
) (int, error) {
	server, err := access.HTTPS(ctx)
	if err != nil {
		return 0, err
	}

	resp, err := c.http.
		R().
		SetContext(ctx).
		SetBasicAuth(server.Username, server.Token).
		// Gerrit decodes a plus sign in a project name as a space.
		SetRawPathParam("project", url.QueryEscape(project)).
		SetBody(body).
		Execute(method, server.URL+endpoint)
	if errors.Is(err, resty.ErrResponseBodyTooLarge) {
		return 0, fmt.Errorf("HTTP status %s: %w", resp.Status(), err)
	}

	if err != nil {
		return 0, err
	}

	// A login page of a proxy can have a success status.
	if resp.StatusCode() != wantStatus || !isAPIAnswer(resp.Body()) {
		return resp.StatusCode(), fmt.Errorf(
			"unexpected answer, HTTP status %s: %s", resp.Status(), errorAnswer(resp.String(), server),
		)
	}

	return resp.StatusCode(), nil
}

func isAPIAnswer(body []byte) bool {
	return bytes.HasPrefix(body, []byte(jsonGuard))
}

// errorAnswer keeps the credentials out of the error: a proxy can repeat the request in its answer.
func errorAnswer(answer string, server gitaccess.HTTPS) string {
	basic := base64.StdEncoding.EncodeToString([]byte(server.Username + ":" + server.Token))
	answer = strings.NewReplacer(basic, "[REDACTED]", server.Token, "[REDACTED]").Replace(answer)
	answer = strings.TrimSpace(answer)

	if len(answer) > maxErrorAnswer {
		answer = answer[:maxErrorAnswer] + "..."
	}

	return strings.ToValidUTF8(answer, "")
}
