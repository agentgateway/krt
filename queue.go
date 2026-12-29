// Copyright Istio Authors. Derived from Istio (https://github.com/istio/istio) under the Apache License 2.0; modified.

package krt

import "sync"

// taskQueue serializes collection updates. The sync marker runs after every
// update queued during the initial snapshot and before subsequent updates.
type taskQueue struct {
	ready   *sync.Cond
	tasks   []func()
	stopped bool
	onSync  func()
}

func newTaskQueue(onSync func()) *taskQueue {
	return &taskQueue{ready: sync.NewCond(&sync.Mutex{}), onSync: onSync}
}

func (q *taskQueue) push(task func()) {
	q.ready.L.Lock()
	defer q.ready.L.Unlock()
	if !q.stopped {
		q.tasks = append(q.tasks, task)
		q.ready.Signal()
	}
}

func (q *taskQueue) run(stop <-chan struct{}) {
	go func() {
		<-stop
		q.ready.L.Lock()
		q.stopped = true
		q.ready.Signal()
		q.ready.L.Unlock()
	}()
	q.push(q.onSync)
	for {
		q.ready.L.Lock()
		for len(q.tasks) == 0 && !q.stopped {
			q.ready.Wait()
		}
		if len(q.tasks) == 0 {
			q.ready.L.Unlock()
			return
		}
		task := q.tasks[0]
		q.tasks[0] = nil
		q.tasks = q.tasks[1:]
		q.ready.L.Unlock()
		task()
	}
}
