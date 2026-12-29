package kube

import (
	"fmt"
	"reflect"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/gentype"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/testing"
	"k8s.io/client-go/tools/cache"

	"github.com/agentgateway/krt/kube/informerfactory"
	"github.com/agentgateway/krt/kube/kubetypes"
	"github.com/agentgateway/krt/kube/object"
)

type ClientGetter interface {
	Registry() *Registry
	RESTClientFor(schema.GroupVersion) rest.Interface
	Dynamic() dynamic.Interface
	Metadata() metadata.Interface
	Informers() informerfactory.InformerFactory
	IsWatchListSemanticsUnSupported() bool
	Fake() *testing.Fake
}

type resource struct {
	clusterScoped bool
	kind          schema.GroupVersionKind
	newClient     func(ClientGetter, string) any
	listWatch     func(ClientGetter, kubetypes.InformerOptions) cache.ListerWatcher
}

// Registry describes the resources available to a group of clients.
// Register all resources before constructing clients. A registry may be
// shared by multiple clusters and is read-only once clients are running.
type Registry struct {
	Scheme         *runtime.Scheme
	Codecs         serializer.CodecFactory
	parameterCodec runtime.ParameterCodec
	resources      map[schema.GroupVersionResource]resource
	byKind         map[schema.GroupVersionKind]schema.GroupVersionResource
	byType         map[reflect.Type]schema.GroupVersionResource
}

func NewRegistry() *Registry {
	scheme := runtime.NewScheme()
	return &Registry{
		Scheme:         scheme,
		Codecs:         serializer.NewCodecFactory(scheme),
		parameterCodec: runtime.NewParameterCodec(scheme),
		resources:      make(map[schema.GroupVersionResource]resource),
		byKind:         make(map[schema.GroupVersionKind]schema.GroupVersionResource),
		byType:         make(map[reflect.Type]schema.GroupVersionResource),
	}
}

// ResourceOption customizes one resource registration.
type ResourceOption func(*ResourceOptions)

// ResourceOptions configures the resource scope.
type ResourceOptions struct{ ClusterScoped bool }

// ClusterScoped registers a resource without a namespace.
func ClusterScoped(r *ResourceOptions) { r.ClusterScoped = true }

func (reg *Registry) IsClusterScoped(gvr schema.GroupVersionResource) bool {
	return reg.resources[gvr].clusterScoped
}

func registerResource[T any, P interface {
	*T
	object.Object
}](reg *Registry, r schema.GroupVersionResource, opts []ResourceOption) resource {
	gv := r.GroupVersion()
	kind := gv.WithKind(reflect.TypeFor[T]().Name())
	if _, ok := reg.resources[r]; ok {
		panic(fmt.Sprintf("duplicate resource %s", r))
	}
	if _, ok := reg.byKind[kind]; ok {
		panic(fmt.Sprintf("duplicate kind %s", kind))
	}
	if _, ok := reg.byType[reflect.TypeFor[P]()]; ok {
		panic(fmt.Sprintf("duplicate resource type %T", new(T)))
	}
	options := ResourceOptions{}
	for _, opt := range opts {
		opt(&options)
	}
	reg.Scheme.AddKnownTypes(gv, P(new(T)))
	metav1.AddToGroupVersion(reg.Scheme, gv)
	reg.byKind[kind] = r
	reg.byType[reflect.TypeFor[P]()] = r
	return resource{kind: kind, clusterScoped: options.ClusterScoped}
}

// RegisterWriteOnly registers a resource without a list type, such as TokenReview.
// Use GetWriteClient to access it. Scope and duplicate checks match Register.
func RegisterWriteOnly[T any, P interface {
	*T
	object.Object
}](reg *Registry, r schema.GroupVersionResource, opts ...ResourceOption) {
	res := registerResource[T, P](reg, r, opts)
	create := func() P { return new(T) }
	res.newClient = func(c ClientGetter, ns string) any {
		if res.clusterScoped {
			ns = ""
		}
		if f := c.Fake(); f != nil {
			return gentype.NewFakeClient(f, ns, r, res.kind, create)
		}
		return gentype.NewClient(r.Resource, c.RESTClientFor(r.GroupVersion()), reg.parameterCodec, ns, create)
	}
	reg.resources[r] = res
}

// Register binds the non-pointer resource and list types to a REST resource.
// The Go type name supplies the Kubernetes kind. Resources are namespaced
// by default. Pass ClusterScoped for resources such as nodes.
func Register[T, L any, P interface {
	*T
	object.Object
}, PL interface {
	*L
	runtime.Object
	metav1.ListInterface
}](reg *Registry, r schema.GroupVersionResource, opts ...ResourceOption) {
	res := registerResource[T, P](reg, r, opts)
	gv := r.GroupVersion()
	create := func() P { return new(T) }
	createList := func() PL { return new(L) }
	reg.Scheme.AddKnownTypes(gv, createList())

	client := func(c ClientGetter, ns string) kubetypes.ReadWriteAPI[P, PL] {
		if res.clusterScoped {
			ns = ""
		}
		if f := c.Fake(); f != nil {
			return gentype.NewFakeClientWithList(f, ns, r, res.kind, create, createList,
				func(dst, src PL) {
					dst.SetResourceVersion(src.GetResourceVersion())
					dst.SetContinue(src.GetContinue())
					dst.SetRemainingItemCount(src.GetRemainingItemCount())
				},
				func(list PL) []P {
					items, err := meta.ExtractList(list)
					if err != nil {
						panic(err)
					}
					out := make([]P, len(items))
					for i := range items {
						out[i] = items[i].(P)
					}
					return out
				},
				func(list PL, items []P) {
					out := make([]runtime.Object, len(items))
					for i := range items {
						out[i] = items[i]
					}
					if err := meta.SetList(list, out); err != nil {
						panic(err)
					}
				})
		}
		return gentype.NewClientWithList(r.Resource, c.RESTClientFor(gv), reg.parameterCodec, ns, create, createList)
	}
	res.newClient = func(c ClientGetter, ns string) any { return client(c, ns) }
	res.listWatch = func(c ClientGetter, opts kubetypes.InformerOptions) cache.ListerWatcher {
		return newListWatch[PL](c, opts, client(c, opts.Namespace))
	}
	reg.resources[r] = res
}

func (reg *Registry) GVRFor(kind schema.GroupVersionKind) (schema.GroupVersionResource, bool) {
	r, ok := reg.byKind[kind]
	return r, ok
}

func (reg *Registry) ResourceFor(t reflect.Type) (schema.GroupVersionResource, schema.GroupVersionKind) {
	r, ok := reg.byType[t]
	if !ok {
		panic(fmt.Sprintf("unregistered Kubernetes type %v", t))
	}
	return r, reg.resources[r].kind
}

func GetWriteClient[T runtime.Object](c ClientGetter, namespace string) kubetypes.WriteAPI[T] {
	r, _ := c.Registry().ResourceFor(reflect.TypeFor[T]())
	return c.Registry().resources[r].newClient(c, namespace).(kubetypes.WriteAPI[T])
}

func GetClient[T, L runtime.Object](c ClientGetter, namespace string) kubetypes.ReadWriteAPI[T, L] {
	r, _ := c.Registry().ResourceFor(reflect.TypeFor[T]())
	res := c.Registry().resources[r]
	if res.listWatch == nil {
		panic("cannot read write-only resource: " + r.String())
	}
	return res.newClient(c, namespace).(kubetypes.ReadWriteAPI[T, L])
}
