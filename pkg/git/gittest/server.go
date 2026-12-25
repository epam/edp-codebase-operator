// Package gittest runs Git repositories behind a local TLS server for tests.
package gittest

import (
	"crypto/rand"
	"encoding/pem"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

type Request struct {
	Proto string
	Path  string
	User  string
	Token string
}

// Server offers HTTP/2 and HTTP/1.1. The CGI handler rejects chunked bodies: keep each pack under 1 MiB.
type Server struct {
	// URL is the base URL, without a trailing slash.
	URL  string
	Root string

	client   *http.Client
	mu       sync.Mutex
	requests []Request
	mux      *http.ServeMux
}

// authorize returns false to answer a request with 401. Nil: all requests pass.
// pushed runs after each answered pack upload. Nil: not called.
//
// The git binary and go-git trust the server certificate until the end of the test.
// The caller must not be a parallel test.
func NewServer(t *testing.T, authorize func(Request) bool, pushed func()) *Server {
	t.Helper()

	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git binary not available")
	}

	s := &Server{Root: t.TempDir()}
	backend := &cgi.Handler{
		Path: gitBin,
		Args: []string{"http-backend"},
		Env:  []string{"GIT_PROJECT_ROOT=" + s.Root, "GIT_HTTP_EXPORT_ALL=1"},
	}

	s.mux = http.NewServeMux()
	s.mux.Handle("/", backend)

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, token, _ := r.BasicAuth()
		req := Request{Proto: r.Proto, Path: r.URL.Path, User: user, Token: token}

		s.mu.Lock()
		s.requests = append(s.requests, req)
		s.mu.Unlock()

		if authorize != nil && !authorize(req) {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
			w.WriteHeader(http.StatusUnauthorized)

			return
		}

		s.mux.ServeHTTP(w, r)

		if pushed != nil && r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git-receive-pack") {
			pushed()
		}
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)

	s.URL = srv.URL
	s.client = srv.Client()

	caFile := filepath.Join(t.TempDir(), "ca.crt")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})

	if err := os.WriteFile(caFile, caPEM, 0o600); err != nil {
		t.Fatalf("failed to write the server certificate: %v", err)
	}

	t.Setenv("SSL_CERT_FILE", caFile)
	t.Setenv("SSL_CERT_DIR", t.TempDir())

	client.InstallProtocol("https", githttp.NewClient(srv.Client()))
	t.Cleanup(func() { client.InstallProtocol("https", githttp.DefaultClient) })

	return s
}

// Client returns a new client that trusts the server certificate.
func (s *Server) Client() *http.Client {
	return &http.Client{Transport: s.client.Transport}
}

// Handle serves the paths under pathPrefix with h instead of the Git repositories.
// pathPrefix ends with a slash.
func (s *Server) Handle(pathPrefix string, h http.Handler) {
	s.mux.Handle(pathPrefix, h)
}

func (s *Server) Requests(pathPrefix string) []Request {
	s.mu.Lock()
	defer s.mu.Unlock()

	var requests []Request

	for _, r := range s.requests {
		if strings.HasPrefix(r.Path, pathPrefix) {
			requests = append(requests, r)
		}
	}

	return requests
}

// The repository accepts anonymous pushes. maxPackBytes "0" is no limit.
func (s *Server) InitBare(t *testing.T, path, maxPackBytes string) string {
	t.Helper()

	dir := filepath.Join(s.Root, path)

	Run(t, "init", "--quiet", "--bare", "-b", "main", dir)
	Run(t, "-C", dir, "config", "http.receivepack", "true")
	Run(t, "-C", dir, "config", "receive.maxInputSize", maxPackBytes)

	return dir
}

func Run(t *testing.T, args ...string) string {
	t.Helper()

	cmd := exec.Command("git", args...)

	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull,
	)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}

	return strings.TrimSpace(string(out))
}

// The file content is random, so the pack grows by about size bytes.
func CommitBlob(t *testing.T, dir, name string, size int) {
	t.Helper()

	data := make([]byte, size)
	_, _ = rand.Read(data)

	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatalf("failed to write %s: %v", name, err)
	}

	Run(t, "-C", dir, "add", ".")
	Run(t, "-C", dir, "commit", "--quiet", "-m", name)
}

func Refs(t *testing.T, dir string) string {
	t.Helper()

	return Run(t, "-C", dir, "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads", "refs/tags")
}
