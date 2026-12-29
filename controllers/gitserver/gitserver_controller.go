package gitserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	coreV1 "k8s.io/api/core/v1"
	k8sErrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
	"github.com/epam/edp-codebase-operator/v2/pkg/gerrit"
	gitproviderv2 "github.com/epam/edp-codebase-operator/v2/pkg/git"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitaccess"
	"github.com/epam/edp-codebase-operator/v2/pkg/gitprovider"
	codebasepredicate "github.com/epam/edp-codebase-operator/v2/pkg/predicate"
)

const (
	defaultRequeueTime = time.Second * 30
	successRequeueTime = time.Minute * 30
)

func NewReconcileGitServer(c client.Client) *ReconcileGitServer {
	return &ReconcileGitServer{
		client:    c,
		transport: http.DefaultTransport.(*http.Transport),
	}
}

type ReconcileGitServer struct {
	client    client.Client
	transport *http.Transport
}

func (r *ReconcileGitServer) SetupWithManager(mgr ctrl.Manager) error {
	pause := codebasepredicate.NewPause(ctrl.Log.WithName("git-server-pause-predicate"))

	err := ctrl.NewControllerManagedBy(mgr).
		For(&codebaseApi.GitServer{}, builder.WithPredicates(
			pause,
			// A status update must not start a connection check. The annotations hold the pause.
			predicate.Or(predicate.GenerationChangedPredicate{}, predicate.AnnotationChangedPredicate{}),
		)).
		WatchesMetadata(&coreV1.Secret{}, handler.EnqueueRequestsFromMapFunc(
			func(ctx context.Context, secret client.Object) []reconcile.Request {
				return r.gitServersOfSecret(ctx, secret, pause)
			},
		)).
		Complete(r)
	if err != nil {
		return fmt.Errorf("failed to build GitServer controller: %w", err)
	}

	return nil
}

func (r *ReconcileGitServer) gitServersOfSecret(
	ctx context.Context,
	secret client.Object,
	pause *codebasepredicate.Pause,
) []reconcile.Request {
	gitServers, err := r.gitServersWithSecret(ctx, secret.GetNamespace(), secret.GetName())
	if err != nil {
		ctrl.LoggerFrom(ctx).Error(err, "Failed to list GitServers of a changed secret", "secret", secret.GetName())

		return nil
	}

	var requests []reconcile.Request

	for i := range gitServers {
		if pause.Generic(event.GenericEvent{Object: &gitServers[i]}) {
			requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&gitServers[i])})
		}
	}

	return requests
}

func (r *ReconcileGitServer) gitServersWithSecret(
	ctx context.Context,
	namespace, secretName string,
) ([]codebaseApi.GitServer, error) {
	list := &codebaseApi.GitServerList{}
	if err := r.client.List(ctx, list, client.InNamespace(namespace)); err != nil {
		return nil, fmt.Errorf("failed to list GitServers in namespace %s: %w", namespace, err)
	}

	var gitServers []codebaseApi.GitServer

	for i := range list.Items {
		if name, err := list.Items[i].GetSecretName(); err == nil && name == secretName {
			gitServers = append(gitServers, list.Items[i])
		}
	}

	return gitServers, nil
}

// +kubebuilder:rbac:groups=v2.edp.epam.com,namespace=placeholder,resources=gitservers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=v2.edp.epam.com,namespace=placeholder,resources=gitservers/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=v2.edp.epam.com,namespace=placeholder,resources=gitservers/finalizers,verbs=update
// +kubebuilder:rbac:groups="",namespace=placeholder,resources=secrets,verbs=get;list;watch
// +kubebuilder:rbac:groups="networking.k8s.io",namespace=placeholder,resources=ingresses,verbs=get;create
// +kubebuilder:rbac:groups="gateway.networking.k8s.io",namespace=placeholder,resources=httproutes,verbs=get;create
// +kubebuilder:rbac:groups="route.openshift.io",namespace=placeholder,resources=routes,verbs=get;create
// EventListener is unstructured, hence uncached.
// +kubebuilder:rbac:groups="triggers.tekton.dev",namespace=placeholder,resources=eventlisteners,verbs=get;create;patch

// Reconcile reads that state of the cluster for a GitServer object and makes changes based on the state.
func (r *ReconcileGitServer) Reconcile(ctx context.Context, request reconcile.Request) (reconcile.Result, error) {
	log := ctrl.LoggerFrom(ctx)
	log.Info("Reconciling GitServer")

	instance := &codebaseApi.GitServer{}
	if err := r.client.Get(ctx, request.NamespacedName, instance); err != nil {
		if k8sErrors.IsNotFound(err) {
			return reconcile.Result{}, nil
		}

		return reconcile.Result{}, fmt.Errorf("failed to fetch resource %q: %w", request.NamespacedName, err)
	}

	oldStatus := instance.Status

	if err := r.checkGitServer(ctx, instance); err != nil {
		instance.Status.SetFailed(err.Error())
		instance.Status.Connected = false

		if statusErr := r.updateGitServerStatus(ctx, instance, oldStatus); statusErr != nil {
			return reconcile.Result{}, statusErr
		}

		log.Error(err, "GitServer check failed")

		return reconcile.Result{RequeueAfter: defaultRequeueTime}, nil
	}

	instance.Status.Connected = true

	if err := NewCreateEventListener(r.client).ServeRequest(ctx, instance); err != nil {
		log.Error(err, "Failed to create EventListener")

		instance.Status.SetFailed(err.Error())

		if statusErr := r.updateGitServerStatus(ctx, instance, oldStatus); statusErr != nil {
			return reconcile.Result{}, statusErr
		}

		return reconcile.Result{RequeueAfter: defaultRequeueTime}, nil
	}

	instance.Status.SetSuccess()

	if err := r.updateGitServerStatus(ctx, instance, oldStatus); err != nil {
		return reconcile.Result{}, err
	}

	log.Info("Reconciling GitServer has been finished")

	return reconcile.Result{
		RequeueAfter: successRequeueTime,
	}, nil
}

func (r *ReconcileGitServer) checkGitServer(ctx context.Context, gitServer *codebaseApi.GitServer) error {
	// A GitServer from a release before 3.18 has neither field: one status shows both corrections.
	if err := errors.Join(gitServer.CheckURL(), secretRefError(gitServer)); err != nil {
		return err
	}

	ctrl.LoggerFrom(ctx).Info("Checking GitServer", "url", gitServer.Spec.URL)

	access := gitaccess.NewResolver(r.client, gitproviderv2.NewGitProviderFactory).Resolve(gitServer)

	if err := access.CheckSecret(ctx); err != nil {
		return err
	}

	return r.checkConnection(ctx, gitServer, access)
}

func (r *ReconcileGitServer) checkConnection(
	ctx context.Context,
	gitServer *codebaseApi.GitServer,
	access *gitaccess.Access,
) error {
	if gitServer.Spec.GitProvider == codebaseApi.GitProviderGerrit {
		return gerrit.CheckConnection(ctx, access, r.transport)
	}

	creds, err := access.Credentials(ctx)
	if err != nil {
		return err
	}

	return gitprovider.CheckConnection(ctx, gitServer, r.transport, creds.Token)
}

func (r *ReconcileGitServer) updateGitServerStatus(
	ctx context.Context,
	gitServer *codebaseApi.GitServer,
	oldStatus codebaseApi.GitServerStatus,
) error {
	if gitServer.Status == oldStatus {
		return nil
	}

	if err := r.client.Status().Update(ctx, gitServer); err != nil {
		return fmt.Errorf("failed to update GitServer status: %w", err)
	}

	return nil
}
