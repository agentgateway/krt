// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package krt

import (
	"context"
	"log/slog"

	"k8s.io/apimachinery/pkg/types"

	"github.com/agentgateway/krt/controllers"
	"github.com/agentgateway/krt/internal/slices"
)

func FetchOne[T any](ctx HandlerContext, c Collection[T], opts ...FetchOption) *T {
	res := Fetch[T](ctx, c, opts...)
	switch len(res) {
	case 0:
		return nil
	case 1:
		return &res[0]
	default:
		panic("FetchOne found for more than 1 item")
	}
}

// FetchOrList runs a query against the provided collection and subscribes to updates if ctx is set.
// If unset, this will just be a one time list operation.
func FetchOrList[T any](ctx HandlerContext, cc Collection[T], opts ...FetchOption) []T {
	return fetch[T](ctx, cc, true, opts...)
}

// PartialFetch is a wrapper around Fetch + withUnsafeSuppressChange to safely fetch a subset of an object, without trigger
// recomputation when the unused part of the object changes
func PartialFetch[T any, S any](ctx HandlerContext, cc Collection[T], xfm func(T) S, equality func(S, S) bool, opts ...FetchOption) []S {
	t := fetch[T](ctx, cc, false, append(opts, withUnsafeSuppressChange(func(a T, b T) bool {
		return equality(xfm(a), xfm(b))
	}))...)
	return slices.Map(t, xfm)
}

func PartialFetchComparable[T any, S comparable](ctx HandlerContext, cc Collection[T], xfm func(T) S, opts ...FetchOption) []S {
	return PartialFetch(ctx, cc, xfm, func(s S, s2 S) bool {
		return s == s2
	}, opts...)
}

func extractNamespacedName[T controllers.ComparableObject](t T) types.NamespacedName {
	return types.NamespacedName{
		Namespace: t.GetNamespace(),
		Name:      t.GetName(),
	}
}

func ResourceExists[T controllers.ComparableObject](ctx HandlerContext, cc Collection[T], key string) bool {
	return len(PartialFetchComparable(ctx, cc, extractNamespacedName, FilterKey(key))) > 0
}

// Fetch runs a query against the provided collection and subscribes to updates.
func Fetch[T any](ctx HandlerContext, cc Collection[T], opts ...FetchOption) []T {
	return fetch[T](ctx, cc, false, opts...)
}

// FetchSorted runs a query against the provided collection, subscribes to updates, and sorts the result by key.
func FetchSorted[T any](ctx HandlerContext, cc Collection[T], opts ...FetchOption) []T {
	return slices.SortBy(Fetch(ctx, cc, opts...), GetKey)
}

func fetch[T any](ctx HandlerContext, cc Collection[T], allowMissingContext bool, opts ...FetchOption) []T {
	c := cc.internal()
	if dc, ok := c.(interface{ isDisabled() bool }); ok && dc.isDisabled() {
		return nil
	}
	d := &dependency{
		id:             c.uid(),
		collectionName: c.name(),
	}
	for _, o := range opts {
		o(d)
	}
	if ctx != nil {
		h := ctx.(registerDependency)
		// Important: register before we List(), so we cannot miss any events
		h.registerDependency(d, c, func(f erasedEventHandler) HandlerRegistration {
			ff := func(ctx context.Context, o []Event[T]) {
				f(ctx, slices.Map(o, castEvent[T, any]))
			}
			// Skip calling all the existing state for secondary dependencies, otherwise we end up with a deadlock due to
			// rerunning the same collection's recomputation at the same time (once for the initial event, then for the initial registration).
			return c.RegisterBatch(ff, false)
		})
	} else if !allowMissingContext {
		panic("Fetch() requires a valid context")
	}

	// Now we can do the real fetching
	// Compute the matching objects. General scans push filtering into the collection implementation so selective queries
	// don't allocate a full-size intermediate list. Key and index filters use their more specific lookup paths below.
	var list []T
	var matches func(i T) bool
	if d.filter.needsMatching(true) {
		matches = func(i T) bool {
			o := c.augment(i)
			return d.filter.Matches(o, true)
		}
	}
	if !d.filter.keys.IsNil() {
		// If they fetch a set of keys, directly Get these. Usually this is a single resource.
		list = make([]T, 0, d.filter.keys.Len())
		for _, k := range d.filter.keys.List() {
			if i := c.GetKey(k); i != nil && (matches == nil || matches(*i)) {
				list = append(list, *i)
			}
		}
	} else if d.filter.index != nil {
		// Otherwise from an index; fetch from there. Often this is a list of a namespace
		list = d.filter.index.lookup.listFiltered(matches).([]T)
	} else {
		// Otherwise get everything
		list = c.ListFiltered(matches)
	}
	// Removed redundant filtering as it is already handled above.
	if log.Enabled(context.Background(), slog.LevelDebug) {
		var parent string
		if ctx != nil {
			h := ctx.(registerDependency)
			parent = h.name()
		}
		log.Debug("fetch",
			"parent", parent,
			"fetch", c.name(),
			"filter", &d.filter,
			"size", len(list),
		)
	}
	return list
}
