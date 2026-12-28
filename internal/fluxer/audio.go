package fluxer

import "errors"

// errNoRoom refuses audio while the bot is on its way into a room. The caller
// holds the frame and tries again, so that the music goes on where it was.
var errNoRoom = errors.New("not in the voice channel's room yet")

// SendOpus sends the frame to the room of the channel the bot is in.
func (s *session) SendOpus(frame []byte) error {
	if s.ended() {
		return errNotConnected
	}
	room := s.place.currentRoom()
	if room == nil {
		return errNoRoom
	}
	return room.SendOpus(frame)
}
