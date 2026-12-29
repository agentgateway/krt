package kube

import (
	"context"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// ServesResource checks the API server's discovery endpoint for a resource.
// Fake clients serve the resources registered in their registry.
func ServesResource(ctx context.Context, c Client, gvr schema.GroupVersionResource) (bool, error) {
	rc := c.RawRESTClient()
	if rc == nil {
		_, ok := c.Registry().resources[gvr]
		return ok, nil
	}
	path := "/apis/" + gvr.GroupVersion().String()
	if gvr.Group == "" {
		path = "/api/" + gvr.Version
	}
	var resources metav1.APIResourceList
	err := rc.Get().AbsPath(path).Do(ctx).Into(&resources)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(resources.APIResources, func(r metav1.APIResource) bool {
		return r.Name == gvr.Resource
	}), nil
}
