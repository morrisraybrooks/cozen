package core

import "testing"

func TestStopSignalFireTwice(t *testing.T) {
	var s StopSignal
	s.Fire()
	s.Fire() // must not panic
	select {
	case <-s.Chan():
	default:
		t.Fatal("channel should be closed after Fire")
	}
}

func TestStopSignalRearm(t *testing.T) {
	var s StopSignal
	s.Fire()
	ch := s.Arm()
	select {
	case <-ch:
		t.Fatal("re-armed channel should be open")
	default:
	}
	if s.Fired() {
		t.Fatal("Fired() should be false after Arm")
	}
	s.Fire()
	<-ch
}

func TestStopSignalZeroValueChan(t *testing.T) {
	var s StopSignal
	if s.Chan() == nil {
		t.Fatal("Chan() must never be nil")
	}
}
