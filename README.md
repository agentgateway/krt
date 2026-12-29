# `krt`: **K**ubernetes Declarative Controller **R**un**t**ime

`krt` provides a framework for building _declarative_ controllers.
You write simple functions that transform inputs to outputs; `krt` tracks what each function depends on, and re-runs exactly what is needed when something changes.

The framework aims to solve a few problems with writing controllers:
* Operate on any types, from any source. Kubernetes provides informers, but these only work on Kubernetes types read from Kubernetes objects.
  * `krt` can accept any object type, from any source, and handle them the same.
* Provide high level abstractions.
  * Controller authors can write simple transformation functions from `Input` -> `Output` (with dependencies); the framework handles all the state automatically.

`krt` was originally built as part of [Istio](https://github.com/istio/istio), and this repository is a fork of it as a standalone module.
See [Relationship to Istio](#relationship-to-istio) for what is different.
The original [design doc](https://docs.google.com/document/d/1-ywpCnOfubqg7WAXSPf4YgbaFDBEU9HIqMWcxZLhzwE/edit#heading=h.ffjmk8byb9gt) and [KubeCon talk](https://sched.co/1R2oY) have more background.

## Getting started

```shell
go get github.com/agentgateway/krt
```

This example derives a `SimplePod` from each `Pod` in a cluster, and prints each change:

```go
package main

import (
	"fmt"
	"log"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/agentgateway/krt"
	"github.com/agentgateway/krt/kube"
)

type SimplePod struct {
	krt.Named
	IP string
}

func main() {
	stop := make(chan struct{})

	// Register the Kubernetes types we will use, then build a client for them.
	registry := kube.NewRegistry()
	kube.Register[corev1.Pod, corev1.PodList](registry, corev1.SchemeGroupVersion.WithResource("pods"))
	config, err := clientcmd.BuildConfigFromFlags("", clientcmd.RecommendedHomeFile)
	if err != nil {
		log.Fatal(err)
	}
	client, err := kube.NewClient(config, registry)
	if err != nil {
		log.Fatal(err)
	}

	// Build our collections.
	opts := krt.NewOptionsBuilder(stop, "example", nil)
	pods := krt.NewInformer[*corev1.Pod](client, opts.WithName("Pods")...)
	simplePods := krt.NewCollection(pods, func(ctx krt.HandlerContext, pod *corev1.Pod) *SimplePod {
		if pod.Status.PodIP == "" {
			return nil // No output for this input
		}
		return &SimplePod{Named: krt.NewNamed(pod), IP: pod.Status.PodIP}
	}, opts.WithName("SimplePods")...)

	simplePods.Register(func(e krt.Event[SimplePod]) {
		fmt.Println(e.Event, e.Latest().ResourceName(), e.Latest().IP)
	})

	// Start the informers, and wait for the initial state to be computed.
	client.RunAndWait(stop)
	simplePods.WaitUntilSynced(stop)
	fmt.Println("synced", len(simplePods.List()), "pods")
	<-stop
}
```

If a `Pod` changes in a way that does not impact the `SimplePod` (for example, an annotation is added), no event is sent.

## Key Primitives

The most important primitive provided is the `Collection` interface.
This is basically an `Informer`, but not tied to Kubernetes.

Currently, there are three ways to build a `Collection`:
* Built from Kubernetes objects with `NewInformer` or `NewFilteredInformer`, or from an existing client with `WrapClient`.
* Held in memory, with `NewStatic` (a single value), `NewStaticCollection` (a fixed list), or `NewMutableCollection` (a list you can update).
* Derived from other collections (more information on this below).

Unlike `Informers`, these primitives work on arbitrary objects.
However, these objects are expected to have some properties, depending on their usage.
These are *not* expressed as generic constraints due to limitations in Go's type system.

* Each object `T` must have a unique `Key[T]` (which is just a typed wrapper around `string`) that uniquely identifies the object.
  Default implementations exist for Kubernetes objects, `string`s, and types with a `ResourceName() string` method. Embedding `krt.Named` is an easy way to get one.
* `Equals(k K) bool` may be implemented to provide custom implementations to compare objects. Comparison is done to detect if changes were made.
  By default, protobuf objects are compared with `proto.Equal`, and everything else falls back to `reflect.DeepEqual`.
* A `Name`, `Namespace`, `Labels`, and `LabelSelector` may optionally be included, for use with filters (see below).

## Derived Collections

The core of the framework is in the ability to derive collections from others.

In general, these are built by providing some `func(inputs...) outputs...` (called "transformation" functions).

* `func() *O` via `NewSingleton`
  * This generates a collection that has a single value. An example would be some global configuration.
* `func(input I) *O` via `NewCollection`
  * This generates a one-to-one mapping of input to output. An example would be a transformation from a `Pod` type to a generic `Workload` type.
* `func(input I) []O` via `NewManyCollection`
  * This generates a one-to-many mapping of input to output. An example would be a transformation from a `Service` to a _set_ of `Endpoint` types.
  * The order of the response does not matter. Each response must have a unique key.

The form used and input type only represent the _primary dependencies_, indicating the cardinality.
Each transformation can additionally include an arbitrary number of dependencies, fetching data from other collections.

For example, a simple `Singleton` that keeps track of the number of `ConfigMap`s in the cluster:

```go
ConfigMapCount := krt.NewSingleton(func(ctx krt.HandlerContext) *int {
	cms := krt.Fetch(ctx, ConfigMaps)
	return new(len(cms))
}, opts.WithName("ConfigMapCount")...)
```

The `Fetch` operation enables querying against other collections.
If the result of the `Fetch` operation changes, the collection will automatically be recomputed; the framework handles the state and event detection.
In the above example, the provided function will be called (at least) every time there is a change to a configmap.
The `ConfigMapCount` collection will produce events only when the count changes.

Collections of the same type can also be combined, with `JoinCollection`, or `JoinWithMergeCollection` to merge objects that share a key.

### Picking a collection type

There are a variety of collection types available.
Picking these is about simplicity, usability, and performance.

The `NewSingleton` form (`func() *O`), in theory, could be used universally.
Consider a transformation from `Pod` to `SimplePod`:

```go
SimplePods := krt.NewSingleton(func(ctx krt.HandlerContext) *[]SimplePod {
	res := []SimplePod{}
	for _, pod := range krt.Fetch(ctx, Pods) {
		res = append(res, SimplePod{Named: krt.NewNamed(pod)})
	}
	return &res
}, opts.WithName("SimplePods")...) // Results in a Singleton[[]SimplePod]
```

While this *works*, it is inefficient and complex to write.
Consumers of `SimplePods` can only query the entire list at once.
Anytime *any* `Pod` changes, *all* `SimplePod`s must be recomputed.

A better approach would be to lift `Pod` into a primary dependency:

```go
SimplePods := krt.NewCollection(Pods, func(ctx krt.HandlerContext, pod *corev1.Pod) *SimplePod {
	return &SimplePod{Named: krt.NewNamed(pod)}
}, opts.WithName("SimplePods")...) // Results in a Collection[SimplePod]
```

Not only is this simpler to write, it is far more efficient.
Consumers can more efficiently query for `SimplePod`s using label selectors, filters, etc.
Additionally, if a single `Pod` changes we only recompute one `SimplePod`.

Above we have a one-to-one mapping of input and output.
For one-to-many mappings, usually it is best to use `NewManyCollection`.
For example, computing a list of service endpoints, similar to the Kubernetes core endpoints controller:

```go
Endpoints := krt.NewManyCollection(Services, func(ctx krt.HandlerContext, svc *corev1.Service) []Endpoint {
	var res []Endpoint
	pods := krt.Fetch(ctx, Pods, krt.FilterIndex(PodsByNamespace, svc.Namespace), krt.FilterLabel(svc.Spec.Selector))
	for _, pod := range pods {
		res = append(res, Endpoint{Service: krt.NewNamed(svc), Pod: pod.Name, IP: pod.Status.PodIP})
	}
	return res
}, opts.WithName("Endpoints")...) // Results in a Collection[Endpoint]
```

As a rule of thumb, if your `Collection` type is a list, you most likely should be using a different type to flatten the list.
An exception to this would be if the list represents an atomic set of items that are never queried independently;
in these cases, however, it is probably best to wrap it in a struct.
For example, to represent the set of containers in a pod, we may make a `type PodContainers struct { Name string; Containers []string }` and have a
`Collection[PodContainers]` rather than a `Collection[[]string]`.

### Transformation constraints

In order for the framework to properly handle dependencies and events, transformation functions must adhere to a few properties.

Basically, transformations must be stateless and idempotent.
* Any querying of other `Collection`s _must_ be done through `krt.Fetch`.
* Querying other data stores that may change is not permitted.
* Querying external state (e.g. making HTTP calls) is not permitted.
* Transformations _may_ be called at any time, including many times for the same inputs. Transformation functions should not make any assumptions about calling patterns.

Violation of these properties will result in undefined behavior (which would likely manifest as stale data).

### Fetch details

In addition to simply fetching _all_ resources from a collection, a filter can be provided.
This is more efficient than filtering outside of `Fetch`, as the framework can filter un-matched objects earlier, skipping redundant work.
The following filters are provided:

* `FilterObjectName(name)`: filters to the object with this name and namespace.
* `FilterKey(key)` and `FilterKeys(keys...)`: filters to the objects with these keys.
* `FilterIndex(index, key)`: filters to the objects that have this key in an index (see below).
* `FilterLabel(labels)`: filters to only objects that match these labels.
* `FilterSelects(labels)`: filters to only objects that **select** these labels. An empty selector matches everything.
* `FilterSelectsNonEmpty(labels)`: filters to only objects that **select** these labels. An empty selector matches nothing.
* `FilterGeneric(func(any) bool)`: filters by an arbitrary function.

Note that most filters may only be used if the objects being `Fetch`ed implement appropriate functions to extract the fields filtered against.
Failures to meet this requirement will result in a `panic`.

An index avoids scanning an entire collection to find the objects you need:

```go
PodsByNamespace := krt.NewNamespaceIndex(Pods)
PodsByNode := krt.NewIndex(Pods, "node", func(pod *corev1.Pod) []string {
	return []string{pod.Spec.NodeName}
})
```

## Relationship to Istio

This code is derived from Istio, starting from commit [`8d87d816`](https://github.com/istio/istio/tree/8d87d816100bf6fd4cb8b38c3bf8e022d2d6b6ec/pkg/kube/krt).
The core concepts and APIs are the same. The main differences are:

* It is a standalone module, and does not depend on Istio.
* Kubernetes types are registered explicitly in a `kube.Registry`, rather than in a global schema.
* Logging uses `log/slog`.
* Internal invariant checks are enabled with the `assert` build tag (`go test -tags=assert ./...`), rather than an environment variable. This is recommended for tests.
* Metrics, file-based collections (`krt/files`), and `NestedJoinWithMergeCollection` are removed.

## Library Status

There is no stable release yet, and the API may change.

## Performance

Compared to a perfectly optimized hand-written controller, `krt` adds some overhead.
However, writing a perfectly optimized controller is hard, and often not done.
As a result, for many scenarios it is expected that `krt` will perform on-par or better.

`BenchmarkControllers` puts this to the test, comparing an *ideal* hand-written controller to one written in `krt`:

```shell
go test -run='^$' -bench=BenchmarkControllers -benchmem .
```

## License

Apache License 2.0; see [LICENSE](LICENSE). Derived from [Istio](https://github.com/istio/istio), Copyright Istio Authors.
