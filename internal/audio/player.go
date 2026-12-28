package audio

import (
	"errors"
	"io"
	"log/slog"
	"math"
	"sync"
	"time"
)

// inFlight is how many frames may be between the mixer and the Sink: the
// encoder's input and output buffers and the frames waiting for their
// turn. It bounds how late a volume change or a new source is heard
// (inFlight × 20 ms), and must cover the encoder's own latency, or the
// pacer starves.
const inFlight = 15

// flushFrames is the silence the mixer adds after a source ends, so that the
// end of the source makes it through an encoder that holds on to its last
// few frames until more input comes.
const flushFrames = 10

// lateThreshold is how late a frame may be sent before it counts as late
// in Stats.
const lateThreshold = 5 * time.Millisecond

// PlayerOptions configures a Player.
type PlayerOptions struct {
	// Encoder is the Player's encoder; the Player closes it.
	Encoder Encoder
	// Volume is the gain to start with, 0 to 1.
	Volume float64
	// MaxFrameSize is the largest Opus frame the Voice server takes, in
	// bytes: the Player drops a larger one instead of sending it. 0 means
	// any size.
	MaxFrameSize int
	Log          *slog.Logger
	// OnEnd, if set, is called with a source's tag when the source ends
	// on its own, not through Play, Stop or Close. It runs on a goroutine
	// of its own.
	OnEnd func(tag any)
	// OnSoundEnd, if set, is called with a Sound's tag when the Sound ends
	// on its own, not through PlaySound, StopSound or Close. It runs on a
	// goroutine of its own.
	OnSoundEnd func(tag any)
}

// Stats are what the pacer has sent so far.
type Stats struct {
	// Sent is the number of audio frames sent.
	Sent int
	// Late counts frames sent more than 5 ms after they were due.
	Late int
	// MaxLate is the latest a frame was sent after it was due.
	MaxLate time.Duration
	// Dropped counts frames larger than PlayerOptions.MaxFrameSize, never sent.
	Dropped int
	// Stalls counts the times no frame was ready a frame after it was
	// due while a source played.
	Stalls int
}

// Player plays one source at a time, the music, through its encoder into
// whichever Sink is attached. Over the music it plays at most one Sound, in
// a slot of its own: the two are summed, each at its own gain, so that
// neither touches the other's position, pause or end. While no Sink is
// attached, or the Sink fails, it holds still and later resumes where it
// was.
type Player struct {
	enc        Encoder
	log        *slog.Logger
	maxFrame   int
	onEnd      func(tag any)
	onSoundEnd func(tag any)
	credits    chan struct{}
	frames     chan []byte
	done       chan struct{}
	once       sync.Once
	wg         sync.WaitGroup

	mu   sync.Mutex
	src  io.ReadCloser
	tag  any
	tail int
	// paused holds src where it is: the mixer makes no frames from it.
	paused bool
	// srcFrames counts the frames mixed from src.
	srcFrames int
	// mixedFrames counts every frame mixed, silence included.
	mixedFrames int
	volume      float64
	// sound is the Sound that plays over the music, if any, tagged
	// soundTag, at soundVolume. soundTail is like tail, for the Sound.
	sound       io.ReadCloser
	soundTag    any
	soundTail   int
	soundVolume float64
	// soundStarts counts the Sounds started, so that the mixer starts each
	// at its own gain rather than ramping from the last one's.
	soundStarts int
	// wake has a token when a source was set while the mixer was idle.
	wake chan struct{}
	sink Sink
	// attached is closed while a Sink is attached.
	attached chan struct{}
	stats    Stats
}

// NewPlayer starts a Player with nothing to play and no Sink.
func NewPlayer(o PlayerOptions) *Player {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	p := &Player{
		enc:        o.Encoder,
		log:        log,
		maxFrame:   o.MaxFrameSize,
		onEnd:      o.OnEnd,
		onSoundEnd: o.OnSoundEnd,
		credits:    make(chan struct{}, inFlight),
		frames:     make(chan []byte, inFlight+flushFrames),
		done:       make(chan struct{}),
		volume:     clampVolume(o.Volume),
		wake:       make(chan struct{}, 1),
		attached:   make(chan struct{}),
	}
	for range inFlight {
		p.credits <- struct{}{}
	}
	p.wg.Add(3)
	go p.mix()
	go p.read()
	go p.pace()
	return p
}

// Play starts playing src, PCM in the pipeline's format, in place of
// whatever plays now. tag is what Playing reports until src ends. The
// Player closes src.
func (p *Player) Play(src io.ReadCloser, tag any) {
	p.mu.Lock()
	old := p.swapLocked(src, tag)
	p.mu.Unlock()
	p.swapped(old)
}

// Seek is Play, but a paused source's place is taken by src paused: it
// starts once Resume comes. Play otherwise.
func (p *Player) Seek(src io.ReadCloser, tag any) {
	p.mu.Lock()
	paused := p.src != nil && p.paused
	old := p.swapLocked(src, tag)
	p.paused = paused
	p.mu.Unlock()
	p.swapped(old)
}

// swapLocked makes src, tagged tag, the source that plays, from its
// start, and returns the source it took the place of, if any. p.mu is
// held.
func (p *Player) swapLocked(src io.ReadCloser, tag any) (old io.ReadCloser) {
	old = p.src
	p.src, p.tag, p.tail, p.srcFrames, p.paused = src, tag, 0, 0, false
	return old
}

// swapped closes old, the source swapLocked replaced, if any, and wakes
// the mixer for the new one.
func (p *Player) swapped(old io.ReadCloser) {
	if old != nil {
		old.Close()
	}
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// PlaySound plays src, PCM in the pipeline's format, over the music at the
// gain volume, 0 to 1, in place of any Sound that plays now. tag is what
// Sound reports until src ends. The Player closes src.
func (p *Player) PlaySound(src io.ReadCloser, volume float64, tag any) {
	p.mu.Lock()
	old := p.sound
	p.sound, p.soundTag, p.soundTail = src, tag, 0
	p.soundVolume = clampVolume(volume)
	p.soundStarts++
	p.mu.Unlock()
	p.swapped(old)
}

// StopSound ends the Sound that plays now, if any. The music plays on.
func (p *Player) StopSound() {
	p.mu.Lock()
	src := p.sound
	if src != nil {
		p.sound, p.soundTag, p.soundTail = nil, nil, flushFrames
	}
	p.mu.Unlock()
	if src != nil {
		src.Close()
	}
}

// Sound returns the tag of the Sound that plays now, or nil.
func (p *Player) Sound() any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.soundTag
}

// SetSoundVolume sets the Sound's gain, 0 to 1, as SetVolume does the
// music's.
func (p *Player) SetSoundVolume(v float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.soundVolume = clampVolume(v)
}

// Stop ends the source that plays now, if any.
func (p *Player) Stop() {
	p.mu.Lock()
	src := p.src
	if src != nil {
		p.src, p.tag, p.tail, p.srcFrames, p.paused = nil, nil, flushFrames, 0, false
	}
	p.mu.Unlock()
	if src != nil {
		src.Close()
	}
}

// Pause holds the source that plays now where it is, until Resume, Play
// or Stop: the mixer makes no more frames from it, and the encoder keeps
// running. What is already on its way to the Sink still goes out. It
// reports false when nothing plays.
func (p *Player) Pause() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.src == nil {
		return false
	}
	p.paused = true
	return true
}

// Resume plays the paused source on from the very next sample. It reports
// false when nothing is paused.
func (p *Player) Resume() bool {
	p.mu.Lock()
	ok := p.src != nil && p.paused
	p.paused = false
	p.mu.Unlock()
	if ok {
		select {
		case p.wake <- struct{}{}:
		default:
		}
	}
	return ok
}

// Paused reports whether the source that plays now is paused.
func (p *Player) Paused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused
}

// Playing returns the tag of the source that plays now, or nil.
func (p *Player) Playing() any {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tag
}

// Retag replaces the tag of the source that plays now with what f returns
// for it, so that Playing and the end report the new one. With nothing
// playing, f isn't called. f runs with the Player locked: it must not
// call the Player.
func (p *Player) Retag(f func(tag any) any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.src != nil {
		p.tag = f(p.tag)
	}
}

// Position returns how much of the source that plays now has been sent
// to the Sink: the frames mixed from it, less those still on their way
// through the encoder. It is negative while audio from before the source
// is still on its way, by how much; it holds still while no Sink is
// attached, and is 0 while nothing plays. While paused it is where the
// source resumes: what is still on its way goes out before then.
func (p *Player) Position() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.src == nil {
		return 0
	}
	if p.paused {
		return time.Duration(p.srcFrames) * FrameDuration
	}
	inFlight := p.mixedFrames - p.stats.Sent - p.stats.Dropped
	return time.Duration(p.srcFrames-inFlight) * FrameDuration
}

// SetVolume sets the music's gain, 0 to 1. It applies from the next frame the
// mixer makes, ramped over that frame so that it doesn't click.
func (p *Player) SetVolume(v float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volume = clampVolume(v)
}

// SetBitrate sets the Opus bitrate, in bit/s, of the audio mixed from now on.
func (p *Player) SetBitrate(bitrate int) { p.enc.SetBitrate(bitrate) }

// Attach makes s the Sink, in place of any other.
func (p *Player) Attach(s Sink) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sink == nil {
		close(p.attached)
	}
	p.sink = s
}

// Detach removes the Sink. Playback holds still until the next Attach.
func (p *Player) Detach() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sink != nil {
		p.sink = nil
		p.attached = make(chan struct{})
	}
}

// Stats returns what the pacer has sent so far.
func (p *Player) Stats() Stats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// Close stops the Player and its encoder and closes the source.
func (p *Player) Close() {
	p.once.Do(func() {
		close(p.done)
		p.enc.Close()
		p.mu.Lock()
		src, sound := p.src, p.sound
		p.src, p.tag, p.sound, p.soundTag = nil, nil, nil, nil
		p.mu.Unlock()
		for _, s := range []io.ReadCloser{src, sound} {
			if s != nil {
				s.Close()
			}
		}
		p.wg.Wait()
	})
}

func (p *Player) closed() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// mix makes one frame of PCM per credit, the music and the Sound summed,
// and hands it to the encoder.
func (p *Player) mix() {
	defer p.wg.Done()
	buf := make([]byte, FrameBytes)
	sbuf := make([]byte, FrameBytes)
	g := p.gains()
	for {
		select {
		case <-p.credits:
		case <-p.done:
			return
		}
		sound, ok := p.fillBoth(buf, sbuf)
		if !ok {
			return
		}
		target := p.gains()
		if target.soundStarts != g.soundStarts {
			// A new Sound starts at its own gain.
			g.sound = target.sound
		}
		applyGain(buf, g.music, target.music)
		if sound {
			applyGain(sbuf, g.sound, target.sound)
			addSaturating(buf, sbuf)
		}
		g = target
		if err := p.enc.Write(buf); err != nil {
			if !p.closed() {
				p.log.Error("the audio encoder stopped taking audio", "err", err)
			}
			return
		}
	}
}

// fill reads the next frame of the source into buf, or makes it silence
// after a source ended. It reports false when there is nothing to play,
// or the source is paused.
func (p *Player) fill(buf []byte) bool {
	for {
		p.mu.Lock()
		src := p.src
		if src != nil && p.paused {
			p.mu.Unlock()
			return false
		}
		if src == nil {
			defer p.mu.Unlock()
			if p.tail == 0 {
				return false
			}
			p.tail--
			p.mixedFrames++
			clear(buf)
			return true
		}
		p.mu.Unlock()

		n, err := io.ReadFull(src, buf)
		p.mu.Lock()
		replaced := p.src != src
		var ended any
		if err != nil && !replaced {
			ended = p.tag
			p.src, p.tag, p.tail, p.srcFrames, p.paused = nil, nil, flushFrames, 0, false
		}
		if !replaced && n > 0 {
			p.mixedFrames++
			if err == nil {
				p.srcFrames++
			}
		}
		p.mu.Unlock()
		if ended != nil && p.onEnd != nil {
			go p.onEnd(ended)
		}
		if replaced {
			// Play or Stop came while reading; this frame is stale.
			continue
		}
		if err != nil {
			src.Close()
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				p.log.Warn("a source failed while playing", "err", err)
			}
			if n == 0 {
				continue
			}
			clear(buf[n:])
		}
		return true
	}
}

// fillBoth reads the next frame of the music into buf, silence when it has
// none, and of the Sound into sbuf, waiting while neither has anything to
// play. It reports whether sbuf has a frame of the Sound, and false for ok
// when the Player closes first.
func (p *Player) fillBoth(buf, sbuf []byte) (sound, ok bool) {
	for {
		music := p.fill(buf)
		sound = p.fillSound(sbuf)
		if music || sound {
			if !music {
				// fill counts the frames it makes; this one is the Sound's.
				clear(buf)
				p.mu.Lock()
				p.mixedFrames++
				p.mu.Unlock()
			}
			return sound, true
		}
		select {
		case <-p.wake:
		case <-p.done:
			return false, false
		}
	}
}

// fillSound reads the next frame of the Sound into buf, or makes it
// silence after a Sound ended. It reports false when no Sound plays.
func (p *Player) fillSound(buf []byte) bool {
	for {
		p.mu.Lock()
		src := p.sound
		if src == nil {
			defer p.mu.Unlock()
			if p.soundTail == 0 {
				return false
			}
			p.soundTail--
			clear(buf)
			return true
		}
		p.mu.Unlock()

		n, err := io.ReadFull(src, buf)
		p.mu.Lock()
		replaced := p.sound != src
		ended, tag := false, any(nil)
		if err != nil && !replaced {
			ended, tag = true, p.soundTag
			p.sound, p.soundTag, p.soundTail = nil, nil, flushFrames
		}
		p.mu.Unlock()
		if ended && p.onSoundEnd != nil {
			go p.onSoundEnd(tag)
		}
		if replaced {
			// PlaySound or StopSound came while reading; this frame is
			// stale.
			continue
		}
		if err != nil {
			src.Close()
			if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				p.log.Warn("a Sound failed while playing", "err", err)
			}
			if n == 0 {
				continue
			}
			clear(buf[n:])
		}
		return true
	}
}

// gains are the music's and the Sound's gains, and how many Sounds had
// started when they were read.
type gains struct {
	music, sound float64
	soundStarts  int
}

func (p *Player) gains() gains {
	p.mu.Lock()
	defer p.mu.Unlock()
	return gains{music: p.volume, sound: p.soundVolume, soundStarts: p.soundStarts}
}

// read takes the encoder's frames to the pacer.
func (p *Player) read() {
	defer p.wg.Done()
	for {
		f, err := p.enc.ReadFrame()
		if err != nil {
			if !p.closed() {
				p.log.Error("the audio encoder stopped", "err", err)
			}
			return
		}
		if p.maxFrame > 0 && len(f) > p.maxFrame {
			p.mu.Lock()
			p.stats.Dropped++
			p.mu.Unlock()
			p.log.Warn("dropped an Opus frame too large for the Voice server", "bytes", len(f))
			p.credit()
			continue
		}
		select {
		case p.frames <- f:
		case <-p.done:
			return
		}
	}
}

// credit lets the mixer make one more frame.
func (p *Player) credit() {
	select {
	case p.credits <- struct{}{}:
	default:
	}
}

// pace sends each frame when it is due: frame n of a run of audio at its
// start plus n × 20 ms, however late the one before it went out. A run
// ends, with an end marker, when no frame comes for one frame's time.
func (p *Player) pace() {
	defer p.wg.Done()
	var next time.Time // zero: the next frame starts a new run
	for {
		var f []byte
		if next.IsZero() {
			select {
			case f = <-p.frames:
			case <-p.done:
				return
			}
		} else {
			t := time.NewTimer(time.Until(next) + FrameDuration)
			select {
			case f = <-p.frames:
				t.Stop()
			case <-t.C:
				p.mu.Lock()
				if (p.src != nil && !p.paused) || p.tail > 0 || p.sound != nil || p.soundTail > 0 {
					// The encoder fell behind while there was audio.
					p.stats.Stalls++
				}
				p.mu.Unlock()
				p.endRun()
				next = time.Time{}
				continue
			case <-p.done:
				t.Stop()
				return
			}
		}
		var ok bool
		if next, ok = p.send(f, next); !ok {
			return
		}
		p.credit()
	}
}

// send sends f at next, or at once when next is zero, and returns when the
// frame after it is due. Without a Sink, or while the Sink fails, it holds
// f and starts a new run once f goes out. It reports false when the Player
// closes.
func (p *Player) send(f []byte, next time.Time) (time.Time, bool) {
	failing := false
	for {
		if !next.IsZero() {
			if !p.sleep(time.Until(next)) {
				return next, false
			}
		}
		sink, waited := p.waitSink()
		if sink == nil {
			return next, false
		}
		// How late f is, against the schedule it was due on. A frame too
		// late to catch up starts a new run, but still counts as late.
		var late time.Duration
		if !waited && !next.IsZero() {
			late = time.Since(next)
		}
		if waited || next.IsZero() || late > FrameDuration {
			next = time.Now()
		}
		if err := sink.SendOpus(f); err != nil {
			if !failing {
				p.log.Warn("couldn't send audio; holding it", "err", err)
				failing = true
			}
			if !p.sleep(FrameDuration) {
				return next, false
			}
			next = time.Time{}
			continue
		}
		late = max(late, time.Since(next))
		p.mu.Lock()
		p.stats.Sent++
		if late > lateThreshold {
			p.stats.Late++
		}
		p.stats.MaxLate = max(p.stats.MaxLate, late)
		p.mu.Unlock()
		return next.Add(FrameDuration), true
	}
}

// endRun tells the Sink the audio stopped for now.
func (p *Player) endRun() {
	p.mu.Lock()
	sink := p.sink
	p.mu.Unlock()
	if sink != nil {
		_ = sink.SendOpus(nil)
	}
}

// waitSink returns the Sink, waiting for one if none is attached, and
// whether it waited. It returns nil when the Player closes.
func (p *Player) waitSink() (Sink, bool) {
	waited := false
	for {
		p.mu.Lock()
		s, attached := p.sink, p.attached
		p.mu.Unlock()
		if s != nil {
			return s, waited
		}
		waited = true
		select {
		case <-attached:
		case <-p.done:
			return nil, waited
		}
	}
}

// sleep waits for d; it reports false if the Player closes first.
func (p *Player) sleep(d time.Duration) bool {
	if d <= 0 {
		return !p.closed()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-p.done:
		return false
	}
}

func clampVolume(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	return min(max(v, 0), 1)
}

// addSaturating adds the PCM in src to that in dst, sample by sample,
// clipping at full scale rather than wrapping.
func addSaturating(dst, src []byte) {
	for j := 0; j+1 < len(dst); j += 2 {
		a := int32(int16(uint16(dst[j]) | uint16(dst[j+1])<<8))
		b := int32(int16(uint16(src[j]) | uint16(src[j+1])<<8))
		v := int16(min(max(a+b, math.MinInt16), math.MaxInt16))
		dst[j], dst[j+1] = byte(v), byte(uint16(v)>>8)
	}
}

// applyGain scales the PCM in buf, ramping the gain from `from` to `to`
// across the frame.
func applyGain(buf []byte, from, to float64) {
	if from == 1 && to == 1 {
		return
	}
	n := len(buf) / (2 * Channels)
	for i := range n {
		g := from + (to-from)*float64(i)/float64(n)
		for c := range Channels {
			j := (i*Channels + c) * 2
			s := float64(int16(uint16(buf[j]) | uint16(buf[j+1])<<8))
			v := int16(min(max(math.Round(s*g), math.MinInt16), math.MaxInt16))
			buf[j], buf[j+1] = byte(v), byte(uint16(v)>>8)
		}
	}
}
