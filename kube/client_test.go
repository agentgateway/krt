package kube_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	authenticationv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/record"

	"github.com/agentgateway/krt/kube"
	"github.com/agentgateway/krt/kube/events"
)

func TestServesResource(t *testing.T) {
	mux := http.NewServeMux()
	for path, name := range map[string]string{"/api/v1": "pods", "/apis/apps/v1": "deployments"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"kind":"APIResourceList","apiVersion":"v1","resources":[{"name":%q}]}`, name)
		})
	}
	mux.HandleFunc("GET /apis/private/v1", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c, err := kube.NewClient(&rest.Config{Host: server.URL}, kube.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		group, resource string
		want            bool
	}{
		{"", "pods", true},
		{"apps", "deployments", true},
		{"apps", "replicasets", false},
		{"absent", "deployments", false},
	} {
		gvr := schema.GroupVersionResource{Group: tt.group, Version: "v1", Resource: tt.resource}
		if got, err := kube.ServesResource(t.Context(), c, gvr); err != nil || got != tt.want {
			t.Errorf("ServesResource(%v) = %v, %v, want %v, nil", gvr, got, err, tt.want)
		}
	}
	if _, err := kube.ServesResource(t.Context(), c, schema.GroupVersionResource{Group: "private", Version: "v1", Resource: "pods"}); !apierrors.IsForbidden(err) {
		t.Errorf("expected forbidden, got %v", err)
	}
}

func TestServesResourceCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("discovery request was not canceled")
		}
	}))
	defer server.Close()
	c, err := kube.NewClient(&rest.Config{Host: server.URL}, kube.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kube.ServesResource(ctx, c, corev1.SchemeGroupVersion.WithResource("pods")); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestWriteOnlyResource(t *testing.T) {
	reg := kube.NewRegistry()
	gvr := authenticationv1.SchemeGroupVersion.WithResource("tokenreviews")
	kube.RegisterWriteOnly[authenticationv1.TokenReview](reg, gvr, kube.ClusterScoped)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /apis/authentication.k8s.io/v1/tokenreviews", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"kind":"TokenReview","apiVersion":"authentication.k8s.io/v1","status":{"authenticated":true}}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	c, err := kube.NewClient(&rest.Config{Host: server.URL}, reg)
	if err != nil {
		t.Fatal(err)
	}
	review := &authenticationv1.TokenReview{Spec: authenticationv1.TokenReviewSpec{Token: "example"}}
	result, err := kube.GetWriteClient[*authenticationv1.TokenReview](c, "ignored").Create(t.Context(), review, metav1.CreateOptions{})
	if err != nil || !result.Status.Authenticated {
		t.Fatalf("TokenReview = %v, %v", result, err)
	}

	fake := kube.NewFakeClient(reg)
	if ok, err := kube.ServesResource(t.Context(), fake, gvr); !ok || err != nil {
		t.Fatalf("fake discovery = %v, %v", ok, err)
	}
	if _, err := kube.GetWriteClient[*authenticationv1.TokenReview](fake, "ignored").Create(t.Context(), review, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if action := fake.Fake().Actions()[0]; action.GetNamespace() != "" || action.GetResource() != gvr {
		t.Fatalf("unexpected fake action: %v", action)
	}
}

func TestEventSink(t *testing.T) {
	reg := kube.NewRegistry()
	kube.Register[corev1.Event, corev1.EventList](reg, corev1.SchemeGroupVersion.WithResource("events"))
	c := kube.NewFakeClient(reg)
	var sink record.EventSink = events.Sink{Client: c}
	for _, ns := range []string{"one", "two"} {
		event, err := sink.Create(&corev1.Event{Name: "hello", Namespace: ns})
		if err != nil {
			t.Fatal(err)
		}
		event.Message = ns
		if _, err := sink.Update(event); err != nil {
			t.Fatal(err)
		}
		if _, err := sink.Patch(event, []byte(`{"count":2}`)); err != nil {
			t.Fatal(err)
		}
		got, err := kube.GetClient[*corev1.Event, *corev1.EventList](c, ns).Get(t.Context(), event.Name, metav1.GetOptions{})
		if err != nil || got.Message != ns || got.Count != 2 {
			t.Fatalf("event in %s = %v, %v", ns, got, err)
		}
	}
}
