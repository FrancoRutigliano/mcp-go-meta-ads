package memregistry

import (
	"context"
	"time"
)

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

// RecordApprovalFailure guarda un código incorrecto.
func (s *Store) RecordApprovalFailure(_ context.Context, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approvalFailures = append(s.approvalFailures, at)
	return nil
}

// CountApprovalFailures cuenta los códigos incorrectos desde since.
func (s *Store) CountApprovalFailures(_ context.Context, since time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, at := range s.approvalFailures {
		if !at.Before(since) {
			n++
		}
	}
	return n, nil
}
