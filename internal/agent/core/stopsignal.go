package core

import "sync"

// StopSignal is a restartable, fire-once broadcast stop channel.
//
// Agents used to hold a plain `chan struct{}` and call close() on it in
// Stop. Calling Stop twice, or Start after a Stop, panicked with
// "close of closed channel" - and because agent loops run in bare
// goroutines, that panic took the whole process down.
//
// The zero value is ready to use.
type StopSignal struct {
	mu    sync.Mutex
	ch    chan struct{}
	fired bool
}

// Chan returns the channel to select on. It never returns nil.
func (s *StopSignal) Chan() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensure()
	return s.ch
}

// Arm prepares a fresh signal for a new run, discarding any previous one.
// Call it at the start of Start so a stopped agent can run again.
func (s *StopSignal) Arm() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ch = make(chan struct{})
	s.fired = false
	return s.ch
}

// Fire closes the channel. It is safe to call more than once, and safe on a
// signal that was never armed.
func (s *StopSignal) Fire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensure()
	if s.fired {
		return
	}
	s.fired = true
	close(s.ch)
}

// Fired reports whether the signal has been fired.
func (s *StopSignal) Fired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fired
}

// ensure creates the channel if it does not exist. Caller holds the lock.
func (s *StopSignal) ensure() {
	if s.ch == nil {
		s.ch = make(chan struct{})
	}
}
