package memregistry

import "context"

// ConsumeApprovalStep registra step como usado sólo si es posterior al último.
func (s *Store) ConsumeApprovalStep(_ context.Context, step int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasApprovalStep && step <= s.lastApprovalStep {
		return false, nil
	}
	s.lastApprovalStep, s.hasApprovalStep = step, true
	return true, nil
}
