package queue

import "github.com/clearml/clearml-server/internal/model"

// Register registers every queues.* endpoint. Missing repositories fail at call time.
func (s *Service) Register(registry model.Registry) error {
	for _, ep := range s.Endpoints() {
		if err := registry.Register(ep); err != nil {
			return err
		}
	}
	return nil
}
