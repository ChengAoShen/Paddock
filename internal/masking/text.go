package masking

// MaskText masks the secrets in one text (an export, a transcript) and
// says what it found, by kind. Like MaskJSON it remembers the values in
// memory for Restore; use a throwaway Masker when nothing is restored.
func (m *Masker) MaskText(s string) (string, map[string]int) {
	kinds := map[string]int{}
	m.mu.Lock()
	s = m.maskString(s, kinds)
	m.mu.Unlock()
	if len(kinds) > 0 {
		m.note(kinds)
	}
	return s, kinds
}
