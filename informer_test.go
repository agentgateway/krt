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

package krt_test

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/agentgateway/krt"
	"github.com/agentgateway/krt/internal/slices"
	"github.com/agentgateway/krt/internal/test"
	"github.com/agentgateway/krt/internal/test/kubetest"
	"github.com/agentgateway/krt/internal/test/util/assert"
	"github.com/agentgateway/krt/kclient/clienttest"
	"github.com/agentgateway/krt/kube"
)

func TestNewInformer(t *testing.T) {
	stop := test.NewStop(t)
	opts := testOptions(t)
	c := kubetest.NewFakeClient()
	ConfigMaps := krt.NewInformer[*corev1.ConfigMap](c, opts.WithName("ConfigMaps")...)
	c.RunAndWait(stop)
	cmt := clienttest.NewWriter[*corev1.ConfigMap](t, c)
	tt := assert.NewTracker[string](t)
	ConfigMaps.Register(TrackerHandler[*corev1.ConfigMap](tt))

	assert.Equal(t, ConfigMaps.List(), nil)

	cmA := kubetest.EnsureTypeMeta(&corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "a",
			Namespace: "ns",
		},
	})
	cmA2 := kubetest.EnsureTypeMeta(&corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "a",
			Namespace: "ns",
		},
		Data: map[string]string{"foo": "bar"},
	})
	cmB := kubetest.EnsureTypeMeta(&corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "b",
			Namespace: "ns",
		},
	})
	cmt.Create(cmA)
	tt.WaitOrdered("add/ns/a")
	assert.Equal(t, ConfigMaps.List(), []*corev1.ConfigMap{cmA})

	cmt.Update(cmA2)
	tt.WaitOrdered("update/ns/a")
	assert.Equal(t, ConfigMaps.List(), []*corev1.ConfigMap{cmA2})

	cmt.Create(cmB)
	tt.WaitOrdered("add/ns/b")
	assert.Equal(t, slices.SortBy(ConfigMaps.List(), func(a *corev1.ConfigMap) string { return a.Name }), []*corev1.ConfigMap{cmA2, cmB})

	assert.Equal(t, ConfigMaps.GetKey("ns/b"), &cmB)
	assert.Equal(t, ConfigMaps.GetKey("ns/a"), &cmA2)

	tt2 := assert.NewTracker[string](t)
	ConfigMaps.Register(TrackerHandler[*corev1.ConfigMap](tt2))
	tt2.WaitUnordered("add/ns/a", "add/ns/b")

	cmt.Delete(cmB.Name, cmB.Namespace)
	tt.WaitOrdered("delete/ns/b")
}

func TestUnregisteredTypeCollection(t *testing.T) {
	t.Skip("TODO(port): fork fake client (kube/fake.go) does not populate TypeMeta on informer objects, istio's does")
	opts := testOptions(t)
	np := &v1.NetworkPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "netpol",
			Namespace: "default",
		},
	}
	// NetworkPolicy is registered on its own registry, rather than istio's global kubeclient.Register.
	registry := kube.NewRegistry()
	kube.Register[v1.NetworkPolicy, v1.NetworkPolicyList](registry, v1.SchemeGroupVersion.WithResource("networkpolicies"))
	c := kube.NewFakeClient(registry, np)
	npcoll := krt.NewInformer[*v1.NetworkPolicy](c, opts.WithName("NetworkPolicies")...)
	c.RunAndWait(test.NewStop(t))
	assert.Equal(t, npcoll.List(), []*v1.NetworkPolicy{kubetest.EnsureTypeMeta(np)})
}

func TestInformerCollectionMetadata(t *testing.T) {
	opts := testOptions(t)
	c := kubetest.NewFakeClient()
	meta := krt.Metadata{
		"key1": "value1",
	}
	ConfigMaps := krt.NewInformer[*corev1.ConfigMap](c, opts.With(
		krt.WithName("ConfigMaps"),
		krt.WithMetadata(meta),
	)...)
	c.RunAndWait(opts.Stop())

	assert.Equal(t, ConfigMaps.Metadata(), meta)
}

// Register the same Go type at two unrelated endpoints. Each informer must
// continue reading and writing its own resource after the second registration.
func TestIndependentRegistries(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	first := kube.NewRegistry()
	second := kube.NewRegistry()
	gv := schema.GroupVersion{Group: "example.org", Version: "v1"}
	kube.Register[metav1.PartialObjectMetadata, metav1.PartialObjectMetadataList](first, gv.WithResource("people"))
	kube.Register[metav1.PartialObjectMetadata, metav1.PartialObjectMetadataList](second, gv.WithResource("devices"), kube.ClusterScoped)
	for _, tc := range []struct {
		registry          *kube.Registry
		resource, ns, key string
	}{{first, "people", "team", "team/one"}, {second, "devices", "", "one"}} {
		t.Run(tc.resource, func(t *testing.T) {
			ctx, cancel := context.WithCancel(ctx)
			c := kube.NewFakeClient(tc.registry, &metav1.PartialObjectMetadata{Name: "one", Namespace: tc.ns})
			defer c.Shutdown()
			defer cancel()
			inputs := krt.NewInformer[*metav1.PartialObjectMetadata](c, krt.WithStop(ctx.Done()))
			names := krt.NewCollection(inputs, func(_ krt.HandlerContext, item *metav1.PartialObjectMetadata) *string {
				return new(krt.GetKey(item))
			}, krt.WithStop(ctx.Done()))
			if !c.RunAndWait(ctx.Done()) || !names.WaitUntilSynced(ctx.Done()) || names.GetKey(tc.key) == nil {
				t.Fatalf("missing initial object %s: %v inputs %v", tc.key, names.List(), inputs.List())
			}
			if err := kube.GetWriteClient[*metav1.PartialObjectMetadata](c, "team").Delete(ctx, "one", metav1.DeleteOptions{}); err != nil {
				t.Fatal(err)
			}
			if !kube.WaitForCacheSync("deletion", ctx.Done(), func() bool { return len(names.List()) == 0 }) {
				t.Fatal("deletion did not reach derived collection")
			}
			for _, a := range c.Fake().Actions() {
				if a.GetResource().Resource != tc.resource || a.GetVerb() == "delete" && a.GetNamespace() != tc.ns {
					t.Fatalf("wrong resource or scope for %v", a)
				}
			}
		})
	}
}
