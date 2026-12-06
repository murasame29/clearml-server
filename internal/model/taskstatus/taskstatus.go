// Package taskstatus holds the task status state machine of the Python server (bll/task/utils.py).
package taskstatus

import "slices"

// Task status values stored in the task collection.
const (
	Created    = "created"
	Queued     = "queued"
	InProgress = "in_progress"
	Stopped    = "stopped"
	Publishing = "publishing"
	Published  = "published"
	Closed     = "closed"
	Failed     = "failed"
	Completed  = "completed"
)

var stateMachine = map[string][]string{
	Created:    {Queued, InProgress},
	Queued:     {Created, InProgress, Stopped},
	InProgress: {Stopped, Failed, Created, Completed},
	Stopped:    {Closed, Created, Failed, Queued, InProgress, Published, Publishing, Completed},
	Closed:     {Created, Failed, Published, Publishing, Stopped},
	Failed:     {Created, Stopped, Published, Queued},
	Publishing: {Published},
	Published:  {},
	Completed:  {Published, InProgress, Created},
}

// Next returns the statuses reachable from current; ok is false when current is unknown.
func Next(current string) (next []string, ok bool) {
	next, ok = stateMachine[current]
	return slices.Clone(next), ok
}

// Known reports whether status is part of the state machine.
func Known(status string) bool {
	_, ok := stateMachine[status]
	return ok
}

// CanChange reports whether a task may move from current to next without force.
func CanChange(current, next string) bool {
	return slices.Contains(stateMachine[current], next)
}
