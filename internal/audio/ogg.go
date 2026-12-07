package audio

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
)

// oggReader returns the packets of a single-stream Ogg file, such as
// FFmpeg's Ogg/Opus output. It doesn't check page checksums: its input
// comes from a local pipe.
type oggReader struct {
	r *bufio.Reader
	// segs are the lacing values of the current page not yet read.
	segs []byte
	// partial is a packet that continues in the next segment.
	partial []byte
}

func newOggReader(r io.Reader) *oggReader {
	return &oggReader{r: bufio.NewReaderSize(r, 64<<10)}
}

var errNotOgg = errors.New("not an Ogg stream")

// next returns the next packet.
func (o *oggReader) next() ([]byte, error) {
	for {
		for len(o.segs) > 0 {
			n := int(o.segs[0])
			o.segs = o.segs[1:]
			start := len(o.partial)
			o.partial = append(o.partial, make([]byte, n)...)
			if _, err := io.ReadFull(o.r, o.partial[start:]); err != nil {
				return nil, unexpected(err)
			}
			// A lacing value under 255 ends a packet.
			if n < 255 {
				p := o.partial
				o.partial = nil
				return p, nil
			}
		}
		var hdr [27]byte
		if _, err := io.ReadFull(o.r, hdr[:]); err != nil {
			if errors.Is(err, io.EOF) && len(o.partial) == 0 {
				return nil, io.EOF
			}
			return nil, unexpected(err)
		}
		if !bytes.Equal(hdr[:4], []byte("OggS")) || hdr[4] != 0 {
			return nil, fmt.Errorf("%w: bad page header", errNotOgg)
		}
		o.segs = make([]byte, hdr[26])
		if _, err := io.ReadFull(o.r, o.segs); err != nil {
			return nil, unexpected(err)
		}
	}
}

func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// isOpusHeader reports whether an Ogg/Opus packet is one of the two header
// packets rather than audio.
func isOpusHeader(p []byte) bool {
	return bytes.HasPrefix(p, []byte("OpusHead")) || bytes.HasPrefix(p, []byte("OpusTags"))
}
