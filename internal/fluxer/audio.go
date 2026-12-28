package fluxer

// SendOpus drops the frame: a Fluxer Instance is still silent.
func (s *session) SendOpus([]byte) error {
	if s.ended() {
		return errNotConnected
	}
	return nil
}
