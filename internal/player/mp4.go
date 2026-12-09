package player

import (
	"errors"
	"io"
	"sync"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/audio/mp4"

	"netease-music-mygo/internal/player/faadproc"
)

// MyGo's MP4 decoder does not expose its codec or a Close method. Hold this
// lock only until the decoder takes its AAC codec. Fragment discovery may wait
// for the network after that, independently of another song's initialization.
var mp4CodecOpen sync.Mutex

type ownedAACCodec struct {
	mp4.Codec
	close   func() error
	failure *decoderFailure
}

// Decode records a decoder that is gone for good. The MP4 decoder skips a
// packet that fails to decode and carries on, so a song whose decoder stopped
// would otherwise end as if it had finished.
func (c *ownedAACCodec) Decode(dst []float32, packet []byte) ([]float32, error) {
	out, err := c.Codec.Decode(dst, packet)
	if c.failure != nil && errors.Is(err, faadproc.ErrGone) {
		c.failure.record(err)
	}
	return out, err
}

func (c *ownedAACCodec) Close() error {
	if c.close == nil {
		return nil
	}
	err := c.close()
	c.close = nil
	return err
}

func openMP4StreamSpectrum(dl *download, measure bool) (*decoderStream, error) {
	source, err := dl.decoderReader()
	if err != nil {
		return nil, err
	}
	// Metadata and codec creation precede ownership transfer under the lock.
	track, err := mp4.ReadTrack(source, source.Size())
	if err != nil {
		return nil, err
	}
	if track.Codec != "mp4a" {
		dec, err := mp4.NewDecoder(source)
		if err != nil {
			return nil, err
		}
		return newDecoderStream(dl, dec, measure), nil
	}
	codec, err := newAACCodec(track.Config)
	if err != nil {
		return nil, err
	}
	// The stream is made first so that the codec can record into its failure
	// from the moment the decoder is handed over.
	s := &decoderStream{dl: dl}
	owned := &ownedAACCodec{Codec: codec, failure: &s.failure}
	if closer, ok := codec.(io.Closer); ok {
		owned.close = closer.Close
	}
	registerAACCodec()
	mp4CodecOpen.Lock()
	release := sync.OnceFunc(func() {
		aacFactoryMu.Lock()
		aacFactory = newAACCodec
		aacFactoryMu.Unlock()
		mp4CodecOpen.Unlock()
	})
	defer release()
	aacFactoryMu.Lock()
	aacFactory = func(_ []byte) (mp4.Codec, error) {
		release()
		return owned, nil
	}
	aacFactoryMu.Unlock()
	dec, err := mp4.NewDecoder(source)
	if err != nil {
		return nil, errors.Join(err, owned.Close())
	}
	s.dec = dec
	if measure {
		s.spec = newSpectrum(dec.SampleRate())
	}
	s.closer = owned
	return s, nil
}

func newDecoderStream(dl *download, dec audio.Decoder, measure bool) *decoderStream {
	s := &decoderStream{dl: dl, dec: dec}
	if measure {
		s.spec = newSpectrum(dec.SampleRate())
	}
	return s
}
