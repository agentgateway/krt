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
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/agentgateway/krt"
	"github.com/agentgateway/krt/internal/test/kubetest"
	"github.com/agentgateway/krt/internal/test/util/assert"
	"github.com/agentgateway/krt/kclient"
	"github.com/agentgateway/krt/kclient/clienttest"
)

func TestMapCollection(t *testing.T) {
	for _, discardEqual := range []bool{false, true} {
		name := "default"
		if discardEqual {
			name = "discard equal"
		}
		t.Run(name, func(t *testing.T) {
			mapOpts := []krt.CollectionOption{krt.WithName("SimplePods")}
			if discardEqual {
				mapOpts = append(mapOpts, krt.WithMapDiscardEqual())
			}
			opts := testOptions(t)
			c1 := kubetest.NewFakeClient()
			kpc1 := kclient.New[*corev1.Pod](c1)
			pc1 := clienttest.Wrap(t, kpc1)
			pods := krt.WrapClient[*corev1.Pod](kpc1, opts.WithName("Pods1")...)
			c1.RunAndWait(opts.Stop())
			SimplePods := krt.MapCollection(pods, func(p *corev1.Pod) SimplePod {
				return SimplePod{
					Named: Named{
						Name:      p.Name,
						Namespace: p.Namespace,
					},
					Labeled: Labeled{
						Labels: p.Labels,
					},
					IP: p.Status.PodIP,
				}
			}, opts.With(mapOpts...)...)
			tt := assert.NewTracker[string](t)
			SimplePods.RegisterBatch(func(events []krt.Event[SimplePod]) {
				if len(events) == 0 {
					tt.Record("empty")
				}
				for _, event := range events {
					TrackerHandler[SimplePod](tt)(event)
				}
			}, true)
			// Add a pod and make sure we get the event for it in event handlers from the mapped collection
			pod := pc1.Create(&corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "pod1",
					Namespace: "ns1",
					Labels:    map[string]string{"a": "b"},
				},
				Status: corev1.PodStatus{
					PodIP: "1.2.3.4",
				},
			})
			tt.WaitOrdered("add/ns1/pod1")

			pod.Annotations = map[string]string{"ignored": "change"}
			pod = pc1.Update(pod)
			pod.Status.PodIP = "1.2.3.5"
			pc1.UpdateStatus(pod)
			pc1.Delete(pod.Name, pod.Namespace)
			if discardEqual {
				tt.WaitOrdered("update/ns1/pod1", "delete/ns1/pod1")
			} else {
				tt.WaitOrdered("update/ns1/pod1", "update/ns1/pod1", "delete/ns1/pod1")
			}
		})
	}
}

func TestMapCollectionWithIndex(t *testing.T) {
	opts := testOptions(t)
	c1 := kubetest.NewFakeClient()
	kpc1 := kclient.New[*corev1.Pod](c1)
	pc1 := clienttest.Wrap(t, kpc1)
	pods := krt.WrapClient[*corev1.Pod](kpc1, opts.WithName("Pods1")...)
	c1.RunAndWait(opts.Stop())
	simplePods := krt.MapCollection(pods, func(p *corev1.Pod) SimplePod {
		return SimplePod{
			Named: Named{
				Name:      p.Name,
				Namespace: p.Namespace,
			},
			Labeled: Labeled{
				Labels: p.Labels,
			},
			IP: p.Status.PodIP,
		}
	}, opts.WithName("SimplePods")...)
	spIndex := krt.NewIndex[string, SimplePod](simplePods, "by ip", func(p SimplePod) []string {
		return []string{p.IP}
	})
	pod1 := pc1.Create(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pod1",
			Namespace: "ns1",
			Labels:    map[string]string{"a": "b"},
		},
		Status: corev1.PodStatus{
			PodIP: "1.2.3.4",
		},
	})
	pod2 := pc1.Create(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pod2",
			Namespace: "ns1",
			Labels:    map[string]string{"a": "b"},
		},
		Status: corev1.PodStatus{
			PodIP: "1.2.3.5",
		},
	})
	pod3 := pc1.Create(&corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pod3",
			Namespace: "ns1",
			Labels:    map[string]string{"a": "b"},
		},
		Status: corev1.PodStatus{
			PodIP: "1.2.3.6",
		},
	})
	assert.EventuallyEqual(t, func() SimplePod {
		vals := spIndex.Lookup("1.2.3.4")
		if len(vals) == 0 {
			return SimplePod{}
		}
		return vals[0]
	}, SimplePod{
		Named: Named{
			Name:      pod1.Name,
			Namespace: pod1.Namespace,
		},
		Labeled: Labeled{
			Labels: pod1.Labels,
		},
		IP: pod1.Status.PodIP,
	})
	assert.EventuallyEqual(t, func() SimplePod {
		vals := spIndex.Lookup("1.2.3.5")
		if len(vals) == 0 {
			return SimplePod{}
		}
		return vals[0]
	}, SimplePod{
		Named: Named{
			Name:      pod2.Name,
			Namespace: pod2.Namespace,
		},
		Labeled: Labeled{
			Labels: pod2.Labels,
		},
		IP: pod2.Status.PodIP,
	})
	assert.EventuallyEqual(t, func() SimplePod {
		vals := spIndex.Lookup("1.2.3.6")
		if len(vals) == 0 {
			return SimplePod{}
		}
		return vals[0]
	}, SimplePod{
		Named: Named{
			Name:      pod3.Name,
			Namespace: pod3.Namespace,
		},
		Labeled: Labeled{
			Labels: pod3.Labels,
		},
		IP: pod3.Status.PodIP,
	})
}

func TestMapCollectionMetadata(t *testing.T) {
	tc := []struct {
		name              string
		metadata          krt.Metadata
		useParentMetadata bool
	}{
		{
			name:     "no metadata",
			metadata: nil,
		},
		{
			name:     "empty metadata",
			metadata: krt.Metadata{},
		},
		{
			name:     "non-empty metadata",
			metadata: krt.Metadata{"foo": "bar"},
		},
		{
			name:              "non-empty metadata with parent",
			metadata:          krt.Metadata{"foo": "bar"},
			useParentMetadata: true,
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			opts := testOptions(t)
			c := kubetest.NewFakeClient()
			var parentOptions []krt.CollectionOption
			if tt.useParentMetadata {
				parentOptions = append(parentOptions, krt.WithMetadata(tt.metadata))
			}
			pods := krt.NewInformer[*corev1.Pod](c, append(opts.WithName("Pods"), parentOptions...)...)
			var options []krt.CollectionOption
			if !tt.useParentMetadata {
				options = append(options, krt.WithMetadata(tt.metadata))
			}
			simplePods := krt.MapCollection(pods, func(p *corev1.Pod) SimplePod {
				return SimplePod{
					Named: Named{
						Name:      p.Name,
						Namespace: p.Namespace,
					},
					Labeled: Labeled{
						Labels: p.Labels,
					},
					IP: p.Status.PodIP,
				}
			}, append(opts.WithName("SimplePods"), options...)...)
			assert.Equal(t, simplePods.Metadata(), tt.metadata)
			c.RunAndWait(opts.Stop())
		})
	}
}
