package watch

// Owner-scoped reads and removal (MIK-11359). The owner is compared exactly; ""
// is the local subject.

// ListFor returns the active watches that owner created.
func (s *Store) ListFor(owner string) []Watch {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]Watch, 0, len(s.watches))
	for _, w := range s.watches {
		if w.Owner == owner {
			out = append(out, w)
		}
	}
	return out
}

// GetFor is Get for one owner. Another owner's watch is reported as not found.
func (s *Store) GetFor(owner, id string) (Watch, bool) {
	w, ok := s.Get(id)
	if !ok || w.Owner != owner {
		return Watch{}, false
	}
	return w, true
}

// RemoveFor is Remove for one owner. Another owner's watch gets the answer an
// id that does not exist gets.
func (s *Store) RemoveFor(owner, id string) (bool, error) {
	return s.remove(id, owner, true)
}
