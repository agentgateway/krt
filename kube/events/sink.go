// Package events adapts KRT clients to client-go's event broadcaster.
package events

import (
	"context"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/agentgateway/krt/kube"
)

// Sink implements record.EventSink, routing writes to each event's namespace.
// Register corev1.Event with the client before recording events.
type Sink struct {
	Client kube.ClientGetter
}

func (s Sink) Create(event *corev1.Event) (*corev1.Event, error) {
	events := kube.GetWriteClient[*corev1.Event](s.Client, event.Namespace)
	return events.Create(context.Background(), event, metav1.CreateOptions{})
}

func (s Sink) Update(event *corev1.Event) (*corev1.Event, error) {
	events := kube.GetWriteClient[*corev1.Event](s.Client, event.Namespace)
	return events.Update(context.Background(), event, metav1.UpdateOptions{})
}

func (s Sink) Patch(event *corev1.Event, data []byte) (*corev1.Event, error) {
	events := kube.GetWriteClient[*corev1.Event](s.Client, event.Namespace)
	return events.Patch(context.Background(), event.Name, types.StrategicMergePatchType, data, metav1.PatchOptions{})
}
