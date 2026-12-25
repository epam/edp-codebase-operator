package managercache

import (
	routeApi "github.com/openshift/api/route/v1"
	tektonTriggersApi "github.com/tektoncd/triggers/pkg/apis/triggers/v1beta1"
	corev1 "k8s.io/api/core/v1"
	networkingV1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	cdPipeApi "github.com/epam/edp-cd-pipeline-operator/v2/api/v1"

	codebaseApi "github.com/epam/edp-codebase-operator/v2/api/v1"
)

// No list/watch in the Role for these types, except Secret: its metadata is watched, its data is read live.
// Watch a Secret with builder.OnlyMetadata: a full watch puts the data of each Secret of the namespace into the cache.
//
// client.MatchingFields is served by the cache only. Never field-index a type listed
// here (pkg/codebase/index.go), and never list an indexed type here.
var uncachedTypes = []client.Object{
	&corev1.Secret{},
	&corev1.ConfigMap{},
	&codebaseApi.QuickLink{},
	&cdPipeApi.CDPipeline{},
	&cdPipeApi.Stage{},
	&tektonTriggersApi.TriggerTemplate{},
	&networkingV1.Ingress{},
	&gatewayv1.HTTPRoute{},
	&routeApi.Route{},
}

func Options(namespace string) (cache.Options, client.Options) {
	cacheOptions := cache.Options{
		DefaultNamespaces: map[string]cache.Config{namespace: {}},
		DefaultTransform:  cache.TransformStripManagedFields(),
		ByObject: map[client.Object]cache.ByObject{
			&corev1.Secret{}: {Transform: stripSecretAnnotations},
		},
	}

	return cacheOptions, client.Options{Cache: &client.CacheOptions{DisableFor: uncachedTypes}}
}

// kubectl apply writes the data of a Secret to its last-applied-configuration annotation.
func stripSecretAnnotations(in any) (any, error) {
	if obj, err := meta.Accessor(in); err == nil {
		obj.SetAnnotations(nil)
		obj.SetManagedFields(nil)
	}

	return in, nil
}
