// Copyright Istio Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package kubetest provides a shared resource registry and fake client for tests. It stands in for istio's
// global schema (kube.NewFakeClient, gvr.*, kube.EnsureTypeMeta), which this module does not have.
package kubetest

import (
	"reflect"
	"sync"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/agentgateway/krt/kclient"
	"github.com/agentgateway/krt/kube"
)

// Well known resources registered in Registry.
var (
	ConfigMap      = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "configmaps"}
	Namespace      = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "namespaces"}
	Node           = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "nodes"}
	Pod            = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "pods"}
	Secret         = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}
	Service        = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "services"}
	ServiceAccount = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "serviceaccounts"}
	Endpoints      = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "endpoints"}
	Deployment     = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}
	EndpointSlice  = schema.GroupVersionResource{Group: "discovery.k8s.io", Version: "v1", Resource: "endpointslices"}
	Ingress        = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}
	IngressClass   = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingressclasses"}
	NetworkPolicy  = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"}
)

// Registry returns a registry, shared by all tests, holding the common Kubernetes types.
var Registry = sync.OnceValue(func() *kube.Registry {
	r := kube.NewRegistry()
	kube.Register[corev1.ConfigMap, corev1.ConfigMapList](r, ConfigMap)
	kube.Register[corev1.Namespace, corev1.NamespaceList](r, Namespace, kube.ClusterScoped)
	kube.Register[corev1.Node, corev1.NodeList](r, Node, kube.ClusterScoped)
	kube.Register[corev1.Pod, corev1.PodList](r, Pod)
	kube.Register[corev1.Secret, corev1.SecretList](r, Secret)
	kube.Register[corev1.Service, corev1.ServiceList](r, Service)
	kube.Register[corev1.ServiceAccount, corev1.ServiceAccountList](r, ServiceAccount)
	kube.Register[corev1.Endpoints, corev1.EndpointsList](r, Endpoints) //nolint:staticcheck // test type
	kube.Register[appsv1.Deployment, appsv1.DeploymentList](r, Deployment)
	kube.Register[discoveryv1.EndpointSlice, discoveryv1.EndpointSliceList](r, EndpointSlice)
	kube.Register[networkingv1.Ingress, networkingv1.IngressList](r, Ingress)
	kube.Register[networkingv1.IngressClass, networkingv1.IngressClassList](r, IngressClass, kube.ClusterScoped)
	kube.Register[networkingv1.NetworkPolicy, networkingv1.NetworkPolicyList](r, NetworkPolicy)
	return r
})

// NewFakeClient is the equivalent of istio's kube.NewFakeClient: a fake client over Registry, with a CRD watcher
// enabled (istio enables one whenever the kclient package is linked in).
func NewFakeClient(objects ...runtime.Object) kube.Client {
	c := kube.NewFakeClient(Registry(), objects...)
	c.SetCrdWatcher(kclient.NewCrdWatcher(c, nil))
	return c
}

// NewFakeClientWithoutCrdWatcher is NewFakeClient without a CRD watcher.
func NewFakeClientWithoutCrdWatcher(objects ...runtime.Object) kube.Client {
	return kube.NewFakeClient(Registry(), objects...)
}

// EnsureTypeMeta is the equivalent of istio's kube.EnsureTypeMeta: it sets the GVK of t, if unset, from Registry.
func EnsureTypeMeta[T interface {
	runtime.Object
	SetGroupVersionKind(gvk schema.GroupVersionKind)
}](t T) T {
	if t.GetObjectKind().GroupVersionKind().Empty() {
		_, gvk := Registry().ResourceFor(reflect.TypeFor[T]())
		t.SetGroupVersionKind(gvk)
	}
	return t
}
