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

package krt

import (
	"context"
	"fmt"
	"testing"

	"github.com/agentgateway/krt/internal/test"
	"github.com/agentgateway/krt/internal/test/util/assert"
)

type ctxMarker struct{}

func withMarker(v string) context.Context {
	return context.WithValue(context.Background(), ctxMarker{}, v)
}

// markerHandler records "<event>/<key>=<marker>" for each event, where marker is the ctxMarker value of the batch.
func markerHandler[T any](tracker *assert.Tracker[string]) func(context.Context, []Event[T]) {
	return func(ctx context.Context, events []Event[T]) {
		marker, _ := ctx.Value(ctxMarker{}).(string)
		for _, ev := range events {
			tracker.Record(fmt.Sprintf("%v/%v=%v", ev.Event, GetKey(ev.Latest()), marker))
		}
	}
}

// ctxOut keeps its key stable while Dep changes, so a dependency write is an update.
type ctxOut struct {
	Named
	Dep bool
}

// TestContextPropagation checks that the ctx of a source write reaches handlers through every kind of edge:
// primary inputs, Fetch dependencies, maps, joins, merge joins and indexes.
func TestContextPropagation(t *testing.T) {
	stop := test.NewStop(t)
	opt := WithStop(stop)

	src := NewMutableCollection[Named](alwaysSynced{}, nil, opt, WithName("src"))
	dep := NewMutableCollection[Named](alwaysSynced{}, nil, opt, WithName("dep"))

	// Dep records whether the Fetch dependency exists, so a dep write changes the output.
	derived := NewCollection(src.AsCollection(), func(ctx HandlerContext, n Named) *ctxOut {
		return &ctxOut{Named: n, Dep: FetchOne(ctx, dep.AsCollection(), FilterKey(n.ResourceName())) != nil}
	}, opt, WithName("derived"))
	mapped := MapCollection(derived, func(n ctxOut) ctxOut { return n }, opt, WithName("mapped"))
	empty := NewStaticCollection[ctxOut](alwaysSynced{}, nil, opt, WithName("empty"))
	joined := JoinCollection([]Collection[ctxOut]{mapped, empty}, opt, WithName("joined"))
	joinedUnchecked := JoinCollection([]Collection[ctxOut]{mapped, empty}, opt, WithName("joinedUnchecked"), WithJoinUnchecked())
	merged := JoinWithMergeCollection([]Collection[ctxOut]{derived}, func(ts []ctxOut) *ctxOut { return &ts[0] }, opt, WithName("merged"))
	indexed := NewIndex(derived, "namespace", func(n ctxOut) []string { return []string{n.Namespace} }).AsCollection(opt)

	type target struct {
		name     string
		register func(*assert.Tracker[string]) HandlerRegistration
	}
	targets := []target{
		{"derived", func(tt *assert.Tracker[string]) HandlerRegistration {
			return derived.RegisterBatch(markerHandler[ctxOut](tt), true)
		}},
		{"mapped", func(tt *assert.Tracker[string]) HandlerRegistration {
			return mapped.RegisterBatch(markerHandler[ctxOut](tt), true)
		}},
		{"joined", func(tt *assert.Tracker[string]) HandlerRegistration {
			return joined.RegisterBatch(markerHandler[ctxOut](tt), true)
		}},
		{"joinedUnchecked", func(tt *assert.Tracker[string]) HandlerRegistration {
			return joinedUnchecked.RegisterBatch(markerHandler[ctxOut](tt), true)
		}},
		{"merged", func(tt *assert.Tracker[string]) HandlerRegistration {
			return merged.RegisterBatch(markerHandler[ctxOut](tt), true)
		}},
		{"indexed", func(tt *assert.Tracker[string]) HandlerRegistration {
			// Index events are approximate (an update may be reported as an add), so only record key and marker.
			return indexed.RegisterBatch(func(ctx context.Context, events []Event[IndexObject[string, ctxOut]]) {
				marker, _ := ctx.Value(ctxMarker{}).(string)
				for _, ev := range events {
					tt.Record(fmt.Sprintf("%v=%v", GetKey(ev.Latest()), marker))
				}
			}, true)
		}},
		{"register", func(tt *assert.Tracker[string]) HandlerRegistration {
			return derived.Register(func(ctx context.Context, ev Event[ctxOut]) {
				markerHandler[ctxOut](tt)(ctx, []Event[ctxOut]{ev})
			})
		}},
	}
	trackers := make([]*assert.Tracker[string], len(targets))
	for i, tg := range targets {
		trackers[i] = assert.NewTracker[string](t)
		reg := tg.register(trackers[i])
		if !reg.WaitUntilSynced(stop) {
			t.Fatalf("%s: handler did not sync", tg.name)
		}
	}

	wait := func(want map[string]string) {
		for i, tg := range targets {
			t.Run(tg.name, func(t *testing.T) {
				trackers[i].WaitOrdered(want[tg.name])
			})
		}
	}

	// Primary input write.
	src.updateObject(withMarker("add"), Named{Namespace: "ns", Name: "a"}, false)
	wait(map[string]string{
		"derived":         "add/ns/a=add",
		"mapped":          "add/ns/a=add",
		"joined":          "add/ns/a=add",
		"joinedUnchecked": "add/ns/a=add",
		"merged":          "add/ns/a=add",
		"indexed":         "ns=add",
		"register":        "add/ns/a=add",
	})

	// Fetch dependency write: recomputes derived through the secondary dependency path.
	dep.updateObject(withMarker("dep"), Named{Namespace: "ns", Name: "a"}, false)
	wait(map[string]string{
		"derived":         "update/ns/a=dep",
		"mapped":          "update/ns/a=dep",
		"joined":          "update/ns/a=dep",
		"joinedUnchecked": "update/ns/a=dep",
		"merged":          "update/ns/a=dep",
		"indexed":         "ns=dep",
		"register":        "update/ns/a=dep",
	})

	// Replaying existing state has no originating write, so it carries no marker.
	late := assert.NewTracker[string](t)
	derived.RegisterBatch(markerHandler[ctxOut](late), true)
	late.WaitOrdered("add/ns/a=")
}

// TestSingletonContextPropagation checks a static singleton's ctx reaches a collection computed from it.
func TestSingletonContextPropagation(t *testing.T) {
	stop := test.NewStop(t)
	opt := WithStop(stop)

	s := NewStatic[Named](nil, true, opt)
	derived := NewSingleton(func(ctx HandlerContext) *Named {
		v := FetchOne(ctx, s.AsCollection())
		if v == nil {
			return nil
		}
		return &Named{Namespace: v.Namespace, Name: v.Name + "-d"}
	}, opt)

	tt := assert.NewTracker[string](t)
	reg := derived.AsCollection().RegisterBatch(markerHandler[Named](tt), true)
	if !reg.WaitUntilSynced(stop) {
		t.Fatal("handler did not sync")
	}
	s.(collectionAdapter[Named]).c.internal().(*static[Named]).set(withMarker("set"), &Named{Namespace: "ns", Name: "a"})
	tt.WaitOrdered("add/ns/a-d=set")
}
